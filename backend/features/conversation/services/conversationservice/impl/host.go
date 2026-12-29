package impl

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	retrievalcontext "github.com/SgtFlame/foundation/backend/features/retrieval/context"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/SgtFlame/foundation/backend/features/tools/settings"
	"github.com/SgtFlame/foundation/backend/features/usage"
)

// host is the round a mode graph runs for (conversation.Host): its nodes
// stream the reply, store the citations, name the conversation and report
// follow-ups through it.
type host struct {
	s      *service
	args   conversationservice.SendArgs
	r      *round
	events chan<- conversationservice.SendEvent

	mu       sync.Mutex
	said     strings.Builder // text said before the reply, or instead of one
	replying bool
	finished bool
}

func newHost(s *service, args conversationservice.SendArgs, r *round, events chan<- conversationservice.SendEvent) *host {
	return &host{s: s, args: args, r: r, events: events}
}

// emit sends an event unless the browser has gone.
func (h *host) emit(e conversationservice.SendEvent) {
	select {
	case h.events <- e:
	case <-h.args.Context().Done():
	}
}

func (h *host) Turn() conversation.Turn {
	return conversation.Turn{Conversation: h.r.conversation, Round: h.r.round, Window: h.r.history, Workbench: h.args.Workbench,
		Activity: h.r.activity, Level: h.r.level.ID, ContextWindow: h.r.model.ContextWindow}
}

func (h *host) Settings(provider string) json.RawMessage {
	var defaults json.RawMessage
	for _, p := range conversation.ContextProviders.All(h.s.registry) {
		if p.ID == provider {
			defaults = p.Defaults
		}
	}
	return h.s.settingsOf(h.args, h.r, provider, defaults)
}

func (h *host) Gather(providers []string) []conversation.ContextItem {
	if h.r.google != nil {
		return nil // Google's answer rests on the web and the conversation alone
	}
	return h.s.gather(h.args, h.r, providers)
}

func (h *host) AddContext(system string, items []conversation.ContextItem, header, cite string) (string, []retrieval.RoundSegment) {
	if h.r.google != nil {
		items = nil
	}
	h.mu.Lock()
	start := len(h.r.segments)
	h.mu.Unlock()
	n := start
	out, cited := conversation.Prompt(withPerson(system, h.s.aboutPerson(h.args.ServiceArgs)), items, header, cite, func(retrieval.Scored) int { n++; return n })
	retrieval.Hold(h.args.Context(), cited) // forge 64f-2
	segments := h.s.storeSegments(h.args, h.r, cited)
	if len(segments) > 0 {
		h.mu.Lock()
		h.r.segments = append(h.r.segments, segments...)
		all := append([]retrieval.RoundSegment(nil), h.r.segments...)
		h.mu.Unlock()
		h.emit(conversationservice.SendEvent{Kind: conversationservice.EventSources, Segments: all})
	}
	return out, segments
}

func (h *host) ServerTools() []tools.Tool {
	if h.r.google != nil {
		return nil // forge 67d: nothing found on Google reaches a tool
	}
	return tools.Available(h.s.registry, h.args.ServiceArgs)
}

func (h *host) ClientTools() []tools.Tool {
	if h.r.google != nil {
		return nil
	}
	return h.args.ClientTools
}

var errReplied = errors.New("the round has already replied: a mode graph streams one reply")

func (h *host) Say(text string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.finished || h.replying {
		return errReplied
	}
	h.said.WriteString(text)
	h.emit(conversationservice.SendEvent{Kind: conversationservice.EventDelta, Text: text})
	return nil
}

func (h *host) SetTitle(title string) {
	persist := context.WithoutCancel(h.args.Context())
	// A name the person gave stays, one given while this round ran too
	// (forge 15m)
	res := h.s.db.WithContext(persist).Model(&conversation.Conversation{}).Where("id = ? AND renamed = ?", h.r.conversation.ID, false).Update("title", title)
	switch {
	case res.Error != nil:
		log.With("conversationId", h.r.conversation.ID).Error(persist, res.Error, "cannot store the title of conversation %d", h.r.conversation.ID)
	case res.RowsAffected == 0:
		return
	}
	h.r.conversation.Title = title
	h.s.changed(h.args.ServiceArgs, h.r.conversation.ID)
	titled := h.r.conversation
	h.emit(conversationservice.SendEvent{Kind: conversationservice.EventTitle, Conversation: &titled})
}

func (h *host) Followed(follower string, f conversation.Followed) {
	h.emit(conversationservice.SendEvent{Kind: conversationservice.EventFollowed, Follower: follower, Followed: &f})
}

// Reply runs the tool loop, streamed, and completes the round.
func (h *host) Reply(a conversation.ReplyArgs) (conversation.ReplyOutcome, error) {
	h.mu.Lock()
	if h.finished || h.replying {
		h.mu.Unlock()
		return conversation.ReplyOutcome{}, errReplied
	}
	h.replying = true
	said := h.said.String()
	h.mu.Unlock()

	r, args := h.r, h.args
	level, model := r.level, r.model
	if a.Level != "" && a.Level != level.ID {
		l, ok := r.levels.Find(a.Level)
		if !ok {
			return conversation.ReplyOutcome{}, log.Code("unknown_level").With("level", a.Level).Errorf("there is no chat level %q", a.Level)
		}
		m, ok := r.models.ByID(l.ModelRef)
		if !ok {
			return conversation.ReplyOutcome{}, log.Code("unknown_model").With("level", l.ID).Errorf("level %q uses %q, which is not in the model catalog", l.ID, l.ModelRef)
		}
		level, model = l, m
		r.round.Level, r.round.ModelName = l.ID, m.Model
	}
	if a.ModelRef != "" {
		m, ok := r.models.ByID(a.ModelRef)
		if !ok {
			return conversation.ReplyOutcome{}, log.Code("unknown_model").With("model", a.ModelRef).Errorf("%q is not in the model catalog", a.ModelRef)
		}
		model = m
		r.round.ModelName = m.Model
	}
	messages, window := a.Messages, r.history
	if r.google != nil {
		// The graph never saw the earlier replies from Google; this one may
		messages, window, a.Tools = nil, r.whole, nil
	}
	if len(messages) == 0 {
		for _, w := range window {
			messages = append(messages, chatservice.Message{Role: chatservice.RoleUser, Content: w.Text}, chatservice.Message{Role: chatservice.RoleAssistant, Content: w.Reply})
		}
		messages = append(messages, chatservice.Message{Role: chatservice.RoleUser, Content: r.round.Text})
	}
	settings, err := config.Read[toolssettings.Tools](h.s.config, args.ServiceArgs, toolssettings.ID)
	if err != nil {
		settings = toolssettings.Defaults
	}
	if a.MaxSteps > 0 {
		settings.MaxSteps = a.MaxSteps
	}
	call := args.ServiceArgs
	call.Meta = features.Meta{Feature: "chat", Level: level.ID, ConversationID: r.conversation.ID, RoundID: r.round.ID, RunID: a.RunID, NodeID: a.NodeID, Debug: r.debug, Workspace: r.workspaceRef(call.Principal)}
	// kb.search searches as the round's RAG Search does (forge 15a)
	call.Ctx = retrieval.WithOptions(call.Context(), retrievalcontext.OptionsOf(h.Settings(retrievalcontext.ID)))
	// A tool the conversation has used is sent again without being found
	// again (forge 15k)
	used := h.s.usedTools(args.ServiceArgs, r)
	offered := slices.Clone(a.Tools)
	for i, t := range offered {
		offered[i].Deferred = t.Deferred && !slices.Contains(used, t.ID)
	}
	start := time.Now()
	c := &citer{s: h.s, args: args, r: r, emit: h.emit}
	out := tools.Loop{Calls: conversation.CallsIn(h.s.db), Chat: h.s.chat}.Run(tools.RunArgs{
		CompleteArgs: chatservice.CompleteArgs{ServiceArgs: call, Level: level.ID, System: a.System, Messages: messages,
			ModelRef: a.ModelRef, Temperature: a.Temperature, MaxTokens: a.MaxTokens, ThinkingBudget: a.ThinkingBudget, GoogleSearch: r.google != nil},
		Tools:    offered,
		Settings: settings,
		Allowed:  allowed(r),
		Gate:     gate{s: h.s, args: args, r: r},
		Stream:   true,
		OnDelta: func(text string) {
			h.emit(conversationservice.SendEvent{Kind: conversationservice.EventDelta, Text: text})
		},
		OnCall: func(tc tools.ToolCall) {
			if tc.Status == tools.StatusAwaiting || tc.Status == tools.StatusClient {
				h.s.expect(args.Principal, tc.RoundID, tc.CallID)
			}
			h.emit(conversationservice.SendEvent{Kind: conversationservice.EventTool, ToolCall: &tc})
		},
		Cite: c.cite,
		OnRetry: func(try int, wait time.Duration, status int) {
			h.emit(conversationservice.SendEvent{Kind: conversationservice.EventRetry, Retry: &conversationservice.Retry{Try: try, WaitMs: wait.Milliseconds(), Status: status}})
		},
	})
	resp := out.Response

	done := &r.round
	done.LatencyMs = time.Since(start).Milliseconds()
	done.Reply = said + out.Reply
	if r.google != nil {
		h.fromGoogle(done, said, out)
	}
	// Every step is priced as usage.Recorder prices its record
	var tokens aisettings.Tokens
	for _, u := range out.Usage {
		t := aisettings.Tokens{Input: u.InputTokens, Cached: u.CachedTokens, Output: u.OutputTokens, Thinking: u.ThinkingTokens, Searches: u.Searches}
		micros, currency := usage.Cost(model.Pricing, t, u.ChargedMicros, u.Currency)
		done.CostMicros, done.Currency = done.CostMicros+micros, currency
		tokens.Input, tokens.Cached, tokens.Output, tokens.Thinking = tokens.Input+t.Input, tokens.Cached+t.Cached, tokens.Output+t.Output, tokens.Thinking+t.Thinking
	}
	done.InputTokens, done.CachedTokens, done.OutputTokens, done.ThinkingTokens = tokens.Input, tokens.Cached, tokens.Output, tokens.Thinking
	if done.Currency == "" {
		done.Currency = "USD"
	}
	switch {
	case args.Context().Err() != nil:
		done.Status, done.FinishReason = conversation.StatusStopped, "stopped"
	case resp.Common.Code >= 300:
		done.Status, done.Error = resp.Common.Code, resp.Common.Message
	default:
		done.Status, done.FinishReason, done.ModelName = http.StatusOK, resp.FinishReason, resp.Model
	}
	h.mu.Lock()
	h.finished = true
	segments := append([]retrieval.RoundSegment{}, r.segments...)
	h.mu.Unlock()
	done.Drew, done.Classes = drew(args.ServiceArgs, r), uint8(dataclass.HeldAll(args.Context()))
	h.s.complete(args, done, h.emit)
	if done.Grounded != "" {
		segments = nil
	}
	return conversation.ReplyOutcome{Round: done.Kept(), OK: done.Status == http.StatusOK, Calls: out.Calls, Segments: segments}, nil
}

// fromGoogle completes a round whose model may have searched Google (forge
// 67d): the pages it rests on as the round's sources, a mark after the words
// that rest on them, and Google's Search Suggestions. Only the person's chat
// holds them (Round.Kept).
func (h *host) fromGoogle(done *conversation.Round, said string, out tools.Outcome) {
	g := out.Response.Grounding
	if g != nil {
		h.r.google(g.Queries)
	}
	if g == nil && out.Response.Common.Code < 300 && h.args.Context().Err() == nil &&
		!slices.ContainsFunc(h.r.whole, func(w conversation.Round) bool { return w.Grounded != "" }) {
		return // it answered without searching, from nothing Google gave
	}
	done.Grounded = conversation.GroundedGoogle
	if g == nil {
		return
	}
	done.Suggestions, done.Reply = g.Suggestions, said+marked(out.Reply, g.Marks)
	cited := make([]retrieval.Scored, len(g.Sources))
	for i, src := range g.Sources {
		cited[i] = retrieval.Scored{Number: i + 1, Reason: "Google Search", Pinned: true, Segment: retrieval.Segment{
			SourceID: conversation.GroundedGoogle, ID: src.URL, Key: src.URL, Title: src.Title, Location: retrieval.Location{Link: src.URL}}}
	}
	segments := h.s.storeSegments(h.args, h.r, cited)
	h.mu.Lock()
	h.r.segments = segments
	h.mu.Unlock()
	if len(segments) > 0 {
		h.emit(conversationservice.SendEvent{Kind: conversationservice.EventSources, Segments: segments})
	}
}

// marked is a reply with [n] after the words each mark is about.
func marked(reply string, marks []chatservice.GroundingMark) string {
	var b strings.Builder
	at := 0
	for _, m := range marks {
		if m.End < at || m.End > len(reply) || m.End < len(reply) && !utf8.RuneStart(reply[m.End]) {
			continue
		}
		b.WriteString(reply[at:m.End])
		at = m.End
		for _, s := range m.Sources {
			b.WriteString("[" + strconv.Itoa(s+1) + "]")
		}
	}
	return b.String() + reply[at:]
}

// finish completes a round the mode graph did not reply to: with what it
// said, else as failed with the graph's error, or stopped.
func (h *host) finish(err error) {
	h.mu.Lock()
	if h.finished || h.replying {
		h.mu.Unlock()
		return
	}
	h.finished = true
	said := h.said.String()
	h.mu.Unlock()
	done := &h.r.round
	done.Reply = said
	switch {
	case h.args.Context().Err() != nil:
		done.Status, done.FinishReason = conversation.StatusStopped, "stopped"
	case errors.As(err, new(*told)):
		done.Status, done.Error = http.StatusForbidden, err.Error()
	case err != nil:
		done.Status, done.Error = http.StatusInternalServerError, clip("The chat mode failed: "+err.Error(), 2000)
	case said == "":
		done.Status, done.Error = http.StatusInternalServerError, "The chat mode "+h.r.mode.Label+" ended without a reply."
	default:
		done.Status, done.FinishReason = http.StatusOK, "said"
	}
	done.Drew, done.Classes = drew(h.args.ServiceArgs, h.r), uint8(dataclass.HeldAll(h.args.Context()))
	h.s.complete(h.args, done, h.emit)
}
