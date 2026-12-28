package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/metrics"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/tools/settings"
)

// ErrTimeout is what a Gate returns when a client tool's result did not
// arrive in time.
var ErrTimeout = errors.New("the browser did not answer in time")

// Gate is where a paused call waits: a chat round asks its user to approve
// a write and its browser to run a client tool. A run without one (an
// Agent node) denies writes and has no client tools.
type Gate interface {
	// Approve blocks until the user decides on call; an error (the round
	// was stopped) denies it.
	Approve(call ToolCall) (Approval, error)
	// RunClient has the browser run call and blocks for its result, at most
	// wait, or until the round is stopped for WaitForUser; ErrTimeout when
	// it does not come.
	RunClient(call ToolCall, wait time.Duration) (json.RawMessage, error)
}

// Loop is the tool loop (seam 4 in documentation/BuildHistory.md): chat's
// Send runs it, and Cognition's Agent node wraps it. Each call is a
// ToolCall record, saved in Calls when it ends (none when nil).
type Loop struct {
	Calls CallStore
	Chat  chatservice.Service
}

// RunArgs is one round of the loop. CompleteArgs is the first model call:
// its ServiceArgs (whose Meta names the round or run), Level, System and
// Messages; Tools and ToolChoice are the loop's.
type RunArgs struct {
	chatservice.CompleteArgs
	// Tools are what the model may call, already filtered by policy. The
	// Deferred ones are not sent until it finds them with tools.find, which
	// the loop then adds (forge 15k).
	Tools    []Tool
	Settings toolssettings.Tools
	// Allowed are the write tools allowed without asking (the
	// conversation's "Always allow"); an "always" approval adds to it.
	Allowed map[string]bool
	Gate    Gate
	// Plan makes the run a plan (forge 26j-3b): a call that would ask is
	// not made but held, its status planned, and the model is told so and
	// carries on, so the planned calls are the plan's writes for a person
	// to confirm. It wins over Allowed, an agent's own roles and Gate.
	Plan bool
	// PlanExcept are tools a plan still makes (forge 49b-2): names, or
	// prefixes ending in "." (assignments. for an assignment's own turn
	// tools), so a run whose writes are held can still keep its own state.
	PlanExcept []string
	// Stream streams each model call, sending its text to OnDelta; steps
	// after one that said something start with a blank line.
	Stream  bool
	OnDelta func(text string)
	// OnCall hears every change of a call's status, from running (or
	// awaiting, or client) to how it ended.
	OnCall func(call ToolCall)
	// OnModelCall hears each model call once it has answered (forge 49a-3:
	// an assignment's transcript): the step, the request as sent (its
	// messages are the whole history so far), the response and how long
	// it took, busy tries included.
	OnModelCall func(ModelCall)
	// OnRetry hears that a model call the provider refused as busy will be
	// tried again after wait (try counts from 1).
	OnRetry func(try int, wait time.Duration, status int)
	// Cite numbers a result's segments as the round's next citations; nil
	// leaves them unnumbered.
	Cite func(segments []retrieval.Scored) []retrieval.Scored
}

// ModelCall is one model call of a loop, as OnModelCall hears it.
type ModelCall struct {
	Step     int
	Request  chatservice.CompleteArgs
	Response chatservice.CompleteResponse
	Started  time.Time
	Took     time.Duration
}

// Outcome is how the loop ended.
type Outcome struct {
	// Response is the last model call's; a failure's Common, else OK with
	// the last FinishReason and Model.
	Response chatservice.CompleteResponse
	Reply    string // every step's text, in order
	Calls    []ToolCall
	Usage    []chatservice.Usage // one per model call, to price each
	Steps    int                 // model calls made
}

type grantedKey struct{}

// WithGranted lets the runs a tool starts on ctx call the named tools
// without asking (forge 67e): what the person agreed to by approving the
// tool itself, which says it makes those calls. Each still checks the
// principal's rights, and a plan still holds them. Only a tool's own code
// gives it, never a graph.
func WithGranted(ctx context.Context, tools ...string) context.Context {
	return context.WithValue(ctx, grantedKey{}, tools)
}

func grantedFrom(ctx context.Context) []string {
	granted, _ := ctx.Value(grantedKey{}).([]string)
	return granted
}

// Run calls the model, runs the tools it asks for, and calls it again with
// their results, until it answers without calls. After Settings.MaxSteps
// steps with calls it must answer.
func (l Loop) Run(args RunArgs) Outcome {
	ctx := args.Context()
	offer := offer(args.Tools)
	if args.Allowed == nil {
		args.Allowed = map[string]bool{}
	}
	if granted := grantedFrom(ctx); len(granted) > 0 {
		args.Allowed = maps.Clone(args.Allowed) // a run's leave is not the conversation's
		for _, id := range granted {
			args.Allowed[id] = true
		}
	}
	maxSteps := args.Settings.MaxSteps
	if maxSteps <= 0 {
		maxSteps = toolssettings.Defaults.MaxSteps
	}

	messages := slices.Clone(args.Messages)
	var out Outcome
	var texts []string
	for step := 1; ; step++ {
		req := args.CompleteArgs
		req.Messages = messages
		if specs := offer.specs(); len(specs) > 0 {
			req.Tools = specs
		}
		final := step > maxSteps
		if final {
			req.ToolChoice = chatservice.ToolChoiceNone
		}
		started := time.Now()
		resp := l.completeRetrying(args, req, len(texts) > 0, &out)
		if args.OnModelCall != nil {
			args.OnModelCall(ModelCall{Step: step, Request: req, Response: resp, Started: started, Took: time.Since(started)})
		}
		out.Steps++
		out.Usage = append(out.Usage, resp.Usage)
		out.Response = resp
		if strings.TrimSpace(resp.Message.Content) != "" {
			texts = append(texts, resp.Message.Content)
		}
		if resp.Common.Code >= 300 {
			break
		}
		if len(resp.Message.ToolCalls) == 0 || final || ctx.Err() != nil {
			break
		}
		results := l.runCalls(args, step, resp.Message.ToolCalls, offer, &out)
		messages = append(messages, resp.Message, chatservice.Message{Role: chatservice.RoleTool, Results: results})
		if ctx.Err() != nil {
			break
		}
	}
	out.Reply = strings.Join(texts, "\n\n")
	return out
}

// RetryWait is the wait before a busy provider's call is tried again the
// n-th time (from 1): 2, 4, 8… seconds. Tests shorten it.
var RetryWait = func(n int) time.Duration { return time.Second << n }

var busyRetries = metrics.Counter("axiom_model_retries_total", "Calls to AI models tried again because the provider was busy.")

// busy reports whether a failed call is worth trying again: the provider
// was too busy (503) or the quota's rate was passed (429), not a missing
// key (also 503).
func busy(c features.ServiceResponse) bool { return c.ErrorCode == providers.BusyCode }

// completeRetrying makes one model call, trying it again, after a wait,
// while the provider answers busy and Settings.Retries allows (forge 06g;
// the Backlog's "no retry when the provider is busy"). A call that had
// already streamed text is not tried again, so no text is repeated; the
// failed tries' usage is counted.
func (l Loop) completeRetrying(args RunArgs, req chatservice.CompleteArgs, said bool, out *Outcome) chatservice.CompleteResponse {
	ctx := args.Context()
	for try := 1; ; try++ {
		resp := l.complete(args, req, said)
		if !busy(resp.Common) || resp.Message.Content != "" || try > args.Settings.Retries || ctx.Err() != nil {
			return resp
		}
		out.Usage = append(out.Usage, resp.Usage)
		wait := RetryWait(try)
		busyRetries.Inc()
		Log.With("status", resp.Common.Code, "try", try).Warn(ctx, "the provider is busy (%d); trying again in %s", resp.Common.Code, wait)
		if args.OnRetry != nil {
			args.OnRetry(try, wait, int(resp.Common.Code))
		}
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return resp
		}
	}
}

// complete makes one model call, streamed when asked. A streamed call
// that fails (or is stopped) keeps the text it streamed as its Content.
func (l Loop) complete(args RunArgs, req chatservice.CompleteArgs, said bool) chatservice.CompleteResponse {
	if !args.Stream {
		return l.Chat.Complete(req)
	}
	stream := l.Chat.Stream(req)
	var text strings.Builder
	for d := range stream.Deltas {
		if d.Text == "" {
			continue
		}
		if text.Len() == 0 && said && args.OnDelta != nil {
			args.OnDelta("\n\n")
		}
		text.WriteString(d.Text)
		if args.OnDelta != nil {
			args.OnDelta(d.Text)
		}
	}
	resp := *<-stream.Response
	if resp.Common.Code >= 300 || resp.Message.Content == "" {
		resp.Message.Content = text.String()
	}
	return resp
}

// runCalls runs one step's calls and returns their results in order. Runs
// of calls that neither ask nor run in the browser go in parallel; the
// rest one at a time, so the user is asked one thing at once.
func (l Loop) runCalls(args RunArgs, step int, calls []chatservice.ToolCall, offer *offered, out *Outcome) []chatservice.ToolResult {
	results := make([]chatservice.ToolResult, len(calls))
	records := make([]ToolCall, len(calls))
	quiet := func(c chatservice.ToolCall) bool {
		t, ok := offer.byWire[c.Name]
		return !ok || (!t.Effect.Asks() && !t.Client())
	}
	for i := 0; i < len(calls); {
		j := i + 1
		if quiet(calls[i]) {
			for j < len(calls) && quiet(calls[j]) {
				j++
			}
		}
		var wg sync.WaitGroup
		for k := i; k < j; k++ {
			wg.Go(func() {
				records[k], results[k] = l.call(args, step, k+1, calls[k], offer)
			})
		}
		wg.Wait()
		i = j
	}
	out.Calls = append(out.Calls, records...)
	return results
}

// call runs one call and records it.
func (l Loop) call(args RunArgs, step, n int, c chatservice.ToolCall, offer *offered) (ToolCall, chatservice.ToolResult) {
	start := time.Now()
	meta := args.Meta
	tool, found := offer.byWire[c.Name]
	rec := ToolCall{
		Tenanted: db.TenantOf(args.Principal), Owned: db.OwnedBy(args.Principal),
		ConversationID: meta.ConversationID, RoundID: meta.RoundID, RunID: meta.RunID, NodeID: meta.NodeID,
		Step: step, CallID: "s" + strconv.Itoa(step) + "-" + strconv.Itoa(n), Name: c.Name, Args: string(argsOf(c.Args)),
	}
	if found {
		rec.Name, rec.Title, rec.Effect, rec.Location = tool.ID, tool.Title, tool.Effect, tool.Location
		if rec.Location == "" {
			rec.Location = LocationServer
		}
	}
	notify := func() {
		if args.OnCall != nil {
			args.OnCall(rec)
		}
	}
	var foundTools []string // what a search loaded
	end := func(status Status, content map[string]any, failure string) (ToolCall, chatservice.ToolResult) {
		if failure != "" {
			// What a failed tool returns beside its error (a command's
			// problems, with their paths and fixes) is for the model too
			content = maps.Clone(content)
			if content == nil {
				content = map[string]any{}
			}
			content["error"] = failure
		}
		body, size := l.cap(args.Settings, content)
		rec.Status, rec.Error, rec.Result, rec.ResultBytes = status, failure, string(body), size
		rec.DurationMs = time.Since(start).Milliseconds()
		if l.Calls != nil {
			persist := context.WithoutCancel(args.Context())
			if rec.ID == 0 {
				rec.ID = features.NewTSID()
			}
			sa := args.ServiceArgs
			sa.Ctx = persist
			kept := &rec
			if cognition.IsPrivate(persist) && rec.RoundID == 0 {
				// A private graph's run keeps that a tool was called, not with
				// what. A chat round's calls are part of its conversation, which
				// only its owner reads, as its text is (forge 73c-1)
				bare := rec
				bare.Args, bare.Result, bare.Error = "", "", ""
				kept = &bare
			}
			if err := l.Calls.SaveCall(sa, kept); err != nil {
				Log.With("tool", rec.Name, "roundId", rec.RoundID).Error(persist, err, "cannot store the call of %s", rec.Name)
			}
		}
		notify()
		return rec, chatservice.ToolResult{CallID: c.ID, Name: c.Name, Result: body, Found: foundTools}
	}

	if !found {
		return end(StatusFailed, nil, fmt.Sprintf("There is no tool named %q.", c.Name))
	}
	// Called by its name without being found first: it is sent from the next
	// step on, and a call that does not match is answered with its schema
	unseen := offer.load(tool)
	if err := CheckArgs(tool.Input, c.Args); err != nil {
		var content map[string]any
		if unseen && len(tool.Input) > 0 {
			content = map[string]any{"inputSchema": tool.Input}
		}
		return end(StatusFailed, content, "The call does not match the tool's input schema: "+err.Error()+". Correct the arguments and call it again.")
	}

	rec.Approval = ApprovalAuto
	if tool.AsksFor(c.Args) {
		switch {
		case args.Plan && !PlanExempt(args.PlanExcept, tool.ID):
			rec.Approval = ApprovalPlanned
			return end(StatusPlanned, map[string]any{"planned": "Not made yet: this change is a step of your plan, made only once the person confirms it. Do not call it again; carry on, then tell them the plan in a few lines."}, "")
		case args.Allowed[tool.ID]:
			rec.Approval = ApprovalAlways
		case args.Gate == nil && args.Principal.Kind == features.PrincipalAgent:
			rec.Approval = ApprovalAgent
		case args.Gate == nil:
			rec.Approval = ApprovalDenied
			return end(StatusDenied, nil, "This tool changes the user's data and needs their approval, which this run cannot ask for.")
		default:
			rec.Status = StatusAwaiting
			notify()
			approval, err := args.Gate.Approve(rec)
			if err != nil || approval == ApprovalDenied || approval == "" {
				rec.Approval = ApprovalDenied
				return end(StatusDenied, nil, "The user denied this call. Do not try it again; ask what they would like instead.")
			}
			rec.Approval = approval
			if approval == ApprovalAlways {
				args.Allowed[tool.ID] = true
			}
		}
	}

	if tool.Client() {
		if args.Gate == nil {
			return end(StatusFailed, nil, "This tool runs in the user's browser, which this run does not have.")
		}
		wait := tool.Wait
		if wait == 0 {
			wait = args.Settings.ClientTimeout()
		}
		rec.Status = StatusClient
		notify()
		raw, err := args.Gate.RunClient(rec, wait)
		switch {
		case errors.Is(err, ErrTimeout):
			return end(StatusTimeout, nil, "The user's browser did not answer in time.")
		case err != nil:
			return end(StatusFailed, nil, err.Error())
		}
		return end(StatusDone, objectOf(raw), "")
	}

	if tool.Run == nil {
		return end(StatusFailed, nil, "This tool cannot be run.")
	}
	rec.Status = StatusRunning
	notify()
	timeout := args.Settings.Timeout()
	if tool.Timeout > 0 {
		timeout = tool.Timeout
	}
	ctx, cancel := context.WithTimeout(args.Context(), timeout)
	defer cancel()
	// What a tool read is held by the run only once it is given to the
	// model: what is closed to AI never is (forge 81c-1), and the run goes on
	held, read := dataclass.With(dataclass.Around(ctx, dataclass.Held(ctx)))
	sa := args.ServiceArgs
	sa.Ctx = held
	sa.Meta.Feature = "tool." + tool.ID
	res, err := run(tool, Call{ServiceArgs: sa, ID: rec.CallID, Name: tool.ID, Args: argsOf(c.Args)})
	retrieval.Hold(held, res.Segments)
	if read.Set().Has(dataclass.Closed) {
		why := dataclass.ErrClosed.Error()
		if err == nil && tool.Effect != EffectRead && tool.Effect != EffectNone {
			why = "It was done, and what came of it is not shown: " + why
		}
		return end(StatusFailed, nil, why)
	}
	dataclass.Note(ctx, read.Set().Classes()...)
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return end(StatusTimeout, nil, fmt.Sprintf("The tool did not finish within %s.", timeout))
	case err != nil:
		return end(StatusFailed, res.Content, err.Error())
	}
	rec.Summary = res.Summary
	foundTools = res.found
	content := res.Content
	if len(res.Segments) > 0 {
		segments := res.Segments
		if args.Cite != nil {
			segments = args.Cite(segments)
			numbers := make([]int, 0, len(segments))
			for _, s := range segments {
				numbers = append(numbers, s.Number)
			}
			cited, _ := json.Marshal(numbers)
			rec.Cited = string(cited)
		}
		content = withPassages(content, segments)
	}
	return end(StatusDone, content, "")
}

// run runs a server tool, turning a panic into its failure.
func run(tool Tool, call Call) (res Result, err error) {
	defer func() {
		if p := recover(); p != nil {
			metrics.Panicked(call.Context(), "tool", tool.ID, p)
			res, err = Result{}, errors.New("the tool failed unexpectedly")
		}
	}()
	ctx, step := metrics.Step(call.Context(), metrics.KindTool, tool.ID)
	defer func() {
		if err != nil {
			step.End("failed")
		} else {
			step.End("ok")
		}
	}()
	call.Ctx = ctx
	return tool.Run(call)
}

// cap is content as JSON, cut to the settings' maxResultKB with a note to
// the model; size is its length before.
func (l Loop) cap(settings toolssettings.Tools, content map[string]any) (json.RawMessage, int) {
	if content == nil {
		content = map[string]any{}
	}
	body, err := json.Marshal(content)
	if err != nil {
		body, _ = json.Marshal(map[string]any{"error": "the tool's result could not be encoded"})
	}
	limit := settings.MaxResultKB
	if limit <= 0 {
		limit = toolssettings.Defaults.MaxResultKB
	}
	size := len(body)
	if size <= limit<<10 {
		return body, size
	}
	cut, _ := json.Marshal(map[string]any{
		"truncated": true,
		"note":      fmt.Sprintf("The result was %d KB, more than the %d KB you may see, so only its start is here. Ask for less: fewer results or a line range.", size>>10, limit),
		"partial":   string(body[:limit<<10]),
	})
	return cut, size
}

// withPassages adds the segments to content as "passages", each with its
// citation when it has one, and (forge 15a) what a chat round's segment
// has: its source, feedback key, Volume, lines, memory entry and the scores
// that chose it, so a host can keep them as a round keeps its segments.
func withPassages(content map[string]any, segments []retrieval.Scored) map[string]any {
	if content == nil {
		content = map[string]any{}
	}
	passages := make([]map[string]any, 0, len(segments))
	for _, s := range segments {
		p := map[string]any{"title": s.Title, "text": s.Text}
		if s.SourceID != "" {
			p["source"] = s.SourceID
			p["sourceId"] = s.SourceID
		}
		if s.Key != "" {
			p["key"] = s.Key
		}
		if s.Number > 0 {
			p["cite"] = "[" + strconv.Itoa(s.Number) + "]"
		}
		if s.Location.VolumeID != 0 {
			p["volumeId"] = strconv.FormatUint(s.Location.VolumeID, 10)
		}
		if s.Location.Path != "" {
			p["path"] = s.Location.Path
		}
		if s.Location.StartLine > 0 {
			p["lines"] = fmt.Sprintf("%d-%d", s.Location.StartLine, s.Location.EndLine)
			p["startLine"], p["endLine"] = s.Location.StartLine, s.Location.EndLine
		}
		if s.Location.Page > 0 { // of a PDF (forge 84b-3)
			p["page"], p["pageEnd"] = s.Location.Page, s.Location.PageEnd
			if s.Location.Scan {
				p["scan"] = true
			}
		}
		if s.Location.EntryID != 0 {
			p["entryId"] = strconv.FormatUint(s.Location.EntryID, 10)
		}
		if s.Score != 0 {
			p["score"] = round4(s.Score)
			p["rrf"], p["axisMult"], p["grounding"] = round4(s.RRF), round4(s.AxisMult), round4(s.Grounding)
		}
		passages = append(passages, p)
	}
	content["passages"] = passages
	return content
}

func round4(f float64) float64 {
	return math.Round(f*1e4) / 1e4
}

// argsOf is a call's arguments, {} when it has none.
func argsOf(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage("{}")
	}
	return raw
}

// objectOf is a client tool's JSON result as an object.
func objectOf(raw json.RawMessage) map[string]any {
	var out map[string]any
	if json.Unmarshal(raw, &out) == nil && out != nil {
		return out
	}
	var v any
	_ = json.Unmarshal(raw, &v)
	return map[string]any{"result": v}
}

// Enabled is the tools offered: every registered and client tool not
// turned off in the settings, client tools only when the run has a
// browser. A client tool never shadows a server tool's name.
func Enabled(server []Tool, client []Tool, settings toolssettings.Tools) []Tool {
	var out []Tool
	seen := map[string]bool{}
	for _, t := range slices.Concat(server, client) {
		if seen[t.ID] || slices.Contains(settings.Disabled, t.ID) {
			continue
		}
		seen[t.ID] = true
		out = append(out, t)
	}
	return out
}

// PlanExempt tells whether a plan still makes tool (RunArgs.PlanExcept):
// it is named, or starts with a prefix ending in ".".
func PlanExempt(except []string, tool string) bool {
	for _, e := range except {
		if e == tool || (strings.HasSuffix(e, ".") && strings.HasPrefix(tool, e)) {
			return true
		}
	}
	return false
}
