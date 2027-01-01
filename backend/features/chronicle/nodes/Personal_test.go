package chroniclenodes

import (
	"context"
	"encoding/json"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"gorm.io/gorm"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/steps"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/conversation/nodes"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/SgtFlame/foundation/backend/features/tools/nodes"
)

// fakeChat answers each feature with its canned reply, or fails it.
type fakeChat struct {
	replies map[string]string
	got     []chatservice.CompleteArgs
}

func (f *fakeChat) Complete(args chatservice.CompleteArgs) chatservice.CompleteResponse {
	f.got = append(f.got, args)
	reply, ok := f.replies[args.Meta.Feature]
	if !ok {
		return chatservice.CompleteResponse{Common: features.ServiceResponse{Code: http.StatusServiceUnavailable, Message: "no key"}}
	}
	return chatservice.CompleteResponse{Common: features.OK(), Message: chatservice.Message{Role: chatservice.RoleAssistant, Content: reply}}
}

func (f *fakeChat) Stream(chatservice.StreamArgs) *chatservice.StreamRequest { panic("not used") }

type sections map[string]string

func (s sections) Resolved(_ features.ServiceArgs, section string) (json.RawMessage, error) {
	if v, ok := s[section]; ok {
		return json.RawMessage(v), nil
	}
	return nil, context.Canceled
}

type fakeRetriever struct{ ids []uint64 }

func (f *fakeRetriever) Retrieve(retrievalservice.RetrieveArgs) retrievalservice.RetrieveResponse {
	resp := retrievalservice.RetrieveResponse{Common: features.OK()}
	for i, id := range f.ids {
		key := strconv.FormatUint(id, 10)
		resp.Segments = append(resp.Segments, retrieval.Scored{Segment: retrieval.Segment{SourceID: chroniclesteps.SourceID, ID: key, Key: key}, Score: 1 / float64(i+1), RRF: 0.1})
	}
	return resp
}

type fixture struct {
	db      *gorm.DB
	steps   chroniclesteps.Steps
	chat    *fakeChat
	engine  *engine.Engine
	entries map[string]chronicle.Entry
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, append(append(append(chronicle.Models(), conversation.Models()...), retrieval.Models()...), cognition.Models()...)...); err != nil {
		t.Fatal(err)
	}
	f := &fixture{chat: &fakeChat{replies: map[string]string{}}, entries: map[string]chronicle.Entry{}}
	p := features.LocalPrincipal()
	for _, name := range []string{"Ada", "Byron", "Engine"} {
		e := chronicle.Entry{Tenanted: db.TenantOf(p), Owned: db.OwnedBy(p), Type: "entity", Title: name, ShortSummary: "About " + name + ".",
			FullSummary: name + " facts.", Fields: "{}", Status: chronicle.StatusActive}
		if err := gdb.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
		f.entries[name] = e
	}
	retriever := &fakeRetriever{ids: []uint64{f.entries["Engine"].ID, f.entries["Byron"].ID}}
	f.db = gdb
	f.steps = chroniclesteps.Steps{Memory: chronicle.MemoryIn(gdb, nil), Chat: f.chat, Retriever: func() retrievalservice.Service { return retriever },
		Config: sections{
			aisettings.StagesID: `{"match": "fast", "memory": "fast"}`,
			aisettings.LevelsID: `{"levels": [{"id": "fast"}, {"id": "standard", "default": true}]}`,
		}}
	reg := extensions.NewRegistry()
	cognitionnodes.Contribute(reg)
	conversationnodes.Contribute(reg)
	toolsnodes.Contribute(reg, func() toolsnodes.Deps { return toolsnodes.Deps{Chat: f.chat, Registry: reg} })
	Contribute(reg, func() Deps { return Deps{Steps: f.steps} })
	f.engine = engine.New(traces.In(gdb), reg, sections{"chat": `{"systemPrompt": "Be kind.", "titleLevel": "fast"}`})
	return f
}

func (f *fixture) args() features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal(), Meta: features.Meta{ConversationID: 7, RoundID: 8}}
}

func TestPersonalIsValid(t *testing.T) {
	f := newFixture(t)
	g, ok := f.engine.Graph(f.args(), PersonalID)
	if !ok {
		t.Fatal("Default is not registered")
	}
	if res := f.engine.Resolve(g); len(res.Problems) > 0 {
		t.Errorf("Default has problems: %+v", res.Problems)
	}
	if b, _ := f.engine.BuiltIn(PersonalID); !b.Editable {
		t.Error("Default is not an editable built-in")
	}
}

// The seed's prompts are the steps' defaults, so editing either is seen.
func TestPersonalSeedsTheDefaultPrompts(t *testing.T) {
	f := newFixture(t)
	g, _ := f.engine.Graph(f.args(), PersonalID)
	for id, want := range map[string][2]string{"match": {chroniclesteps.MatchSystem, chroniclesteps.MatchPrompt}, "update": {chroniclesteps.UpdateSystem, chroniclesteps.UpdatePrompt}} {
		n, _ := g.NodeByID(id)
		var c chroniclesteps.Prompts
		_ = json.Unmarshal(n.Config, &c)
		if c.System != want[0] || c.Prompt != want[1] {
			t.Errorf("%s's prompts are not the defaults", id)
		}
	}
}

// host is a chat round as Default's chat nodes see it.
type host struct {
	turn      conversation.Turn
	settings  map[string]string
	replied   conversation.ReplyArgs
	reply     string
	segments  []retrieval.RoundSegment
	gathered  [][]string
	title     string
	followed  []conversation.Followed
	providers []string
}

func (h *host) Turn() conversation.Turn           { return h.turn }
func (h *host) Settings(p string) json.RawMessage { return json.RawMessage(h.settings[p]) }
func (h *host) ServerTools() []tools.Tool {
	return []tools.Tool{{Descriptor: extensions.Descriptor{ID: "kb.search"}, Effect: tools.EffectRead}}
}
func (h *host) ClientTools() []tools.Tool                  { return nil }
func (h *host) Say(string) error                           { return nil }
func (h *host) SetTitle(title string)                      { h.title = title }
func (h *host) Followed(_ string, f conversation.Followed) { h.followed = append(h.followed, f) }
func (h *host) Gather(providers []string) []conversation.ContextItem {
	h.gathered = append(h.gathered, providers)
	return []conversation.ContextItem{{Kind: "workbench", Title: "Workspace", Text: "a note is open", Score: 1}}
}
func (h *host) AddContext(system string, items []conversation.ContextItem, header, cite string) (string, []retrieval.RoundSegment) {
	var b strings.Builder
	b.WriteString(system + "\n\n" + header + "\n")
	for _, item := range items {
		if item.Segment != nil {
			seg := *item.Segment
			seg.Number = len(h.segments) + 1
			h.segments = append(h.segments, retrieval.RoundSegmentFrom(h.turn.Round.ID, h.turn.Round.Tenanted, seg))
		}
		b.WriteString("## " + item.Title + "\n" + item.Text + "\n")
	}
	return b.String(), h.segments
}
func (h *host) Reply(args conversation.ReplyArgs) (conversation.ReplyOutcome, error) {
	h.replied = args
	r := h.turn.Round
	r.Reply, r.Status = h.reply, 200
	return conversation.ReplyOutcome{Round: r, OK: true, Segments: h.segments}, nil
}

func (f *fixture) round(t *testing.T, h *host) engine.Result {
	t.Helper()
	all := map[string]json.RawMessage{}
	for k, v := range h.settings {
		all[k] = json.RawMessage(v)
	}
	res, err := f.engine.Run(engine.RunArgs{ServiceArgs: f.args(), GraphID: PersonalID, Event: conversationnodes.EventUserMessage, Trigger: "chat", Host: h,
		Inputs: cognition.Values{conversationnodes.PinText: h.turn.Round.Text, conversationnodes.PinWindow: h.turn.Window, conversationnodes.PinSettings: all,
			conversationnodes.PinTitle: h.turn.Conversation.Title, conversationnodes.PinRound: h.turn.Round}})
	if err != nil {
		t.Fatalf("Default failed on %s: %v", res.FailedNode, err)
	}
	return res
}

// A round in Default chooses entries as the steps do, adds them with the
// workbench to the chat's system prompt, replies with the tools, names the
// conversation and updates the entries it used.
func TestPersonalRunsARound(t *testing.T) {
	f := newFixture(t)
	ada, engineID := strconv.FormatUint(f.entries["Ada"].ID, 10), strconv.FormatUint(f.entries["Engine"].ID, 10)
	f.chat.replies["chronicle-match"] = `{"shift": false, "entries": [{"id": "` + engineID + `", "rank": 1}]}`
	f.chat.replies["chat-title"] = `"The Analytical Engine."`
	f.chat.replies["chronicle-memory"] = `{"updates": [{"id": "` + engineID + `", "shortSummary": "Babbage's.", "fullSummary": "Engine facts. Babbage's."}], "proposals": []}`
	window := []conversation.Round{{Model: db.Model{ID: 40}, Text: "Hi", Reply: "Hello"}}
	h := &host{
		turn:     conversation.Turn{Round: conversation.Round{Model: db.Model{ID: 8}, ConversationID: 7, Text: "the engine?"}, Window: window},
		settings: map[string]string{"chronicle": `{"topK": 2, "checked": ["` + ada + `"]}`, "tools": `{"enabled": true}`},
		reply:    "Babbage designed it.",
	}

	candidates, err := f.steps.Candidates(chroniclesteps.CandidatesIn{ServiceArgs: f.args(), Text: "the engine?", Window: window, Checked: []uint64{f.entries["Ada"].ID}, Retrieve: 10})
	if err != nil {
		t.Fatal(err)
	}
	want := ContextItems(f.steps.Match(chroniclesteps.MatchIn{ServiceArgs: f.args(), Text: "the engine?", Window: window, Candidates: candidates, TopK: 2}))
	f.chat.got = nil

	res := f.round(t, h)
	system := h.replied.System
	if !strings.HasPrefix(system, "Be kind.") || !strings.Contains(system, "# Tools\nYou can call tools") || !strings.Contains(system, "# Context\n") {
		t.Errorf("system prompt:\n%s", system)
	}
	for _, item := range append(want, conversation.ContextItem{Title: "Workspace"}) {
		if !strings.Contains(system, "## "+item.Title+"\n") {
			t.Errorf("the prompt lacks %s", item.Title)
		}
	}
	if len(h.gathered) != 1 || strings.Join(h.gathered[0], ",") != "workbench,activity,rag" {
		t.Errorf("gathered %v", h.gathered)
	}
	if len(h.replied.Tools) != 1 || h.replied.Tools[0].ID != "kb.search" || len(h.replied.Messages) != 3 || h.replied.Messages[2].Content != "the engine?" {
		t.Errorf("reply args %+v", h.replied)
	}
	features := []string{}
	for _, c := range f.chat.got {
		features = append(features, c.Meta.Feature)
	}
	if strings.Join(features, ",") != "chronicle-match,chat-title,chronicle-memory" {
		t.Fatalf("model calls %v", features)
	}
	// Each call is attributed to the run and its node
	if call := f.chat.got[0]; call.Meta.RunID != res.RunID || call.Meta.NodeID != "match" || call.Meta.RoundID != 8 {
		t.Errorf("stage 1 meta %+v", call.Meta)
	}
	if call := f.chat.got[1]; call.Level != "fast" || !strings.Contains(call.Messages[0].Content, "Assistant: Babbage designed it.") {
		t.Errorf("title call %+v", call)
	}
	if h.title != "The Analytical Engine" {
		t.Errorf("title %q", h.title)
	}
	if call := f.chat.got[2]; call.Meta.NodeID != "update" || !strings.Contains(call.Messages[0].Content, "## id "+engineID) {
		t.Errorf("memory update call %+v", call)
	}
	if len(h.followed) != 1 || h.followed[0].Summary != "Memory: updated *Engine*" || !strings.Contains(string(h.followed[0].Data), `"title":"Engine"`) {
		t.Errorf("followed %+v", h.followed)
	}
}

// With memory and tools off, a named conversation's round only replies.
func TestPersonalWithMemoryOff(t *testing.T) {
	f := newFixture(t)
	h := &host{
		turn:     conversation.Turn{Conversation: conversation.Conversation{Title: "Named"}, Round: conversation.Round{Model: db.Model{ID: 8}, Text: "hi"}},
		settings: map[string]string{"chronicle": `{"enabled": false}`, "tools": `{"enabled": false}`},
		reply:    "Hello.",
	}
	f.round(t, h)
	if len(f.chat.got) != 0 || h.title != "" || len(h.followed) != 0 {
		t.Errorf("calls %+v, title %q, followed %+v", f.chat.got, h.title, h.followed)
	}
	if len(h.replied.Tools) != 0 || strings.Contains(h.replied.System, "# Tools") {
		t.Errorf("reply args %+v", h.replied)
	}
}

// Forge 15b: Run mode runs Default inside a function graph on a headless
// host: it gives the reply and the passages it numbered, stores no round
// and changes no memory entry.
func TestRunModeRunsPersonalHeadless(t *testing.T) {
	f := newFixture(t)
	gdb := f.db
	if err := db.Migrate(gdb, tools.Models()...); err != nil {
		t.Fatal(err)
	}
	f.chat.replies["run-mode"] = "Ada and Byron built the Engine [1]."
	cfg := sections{
		"chat":              `{"systemPrompt": "Be kind.", "titleLevel": "fast"}`,
		"chat.modes":        `{"modes": [{"id": "personal", "label": "Default", "graphRef": "personal", "default": true}]}`,
		aisettings.LevelsID: `{"levels": [{"id": "fast"}, {"id": "standard", "default": true}]}`,
		aisettings.ModelsID: `{"models": []}`,
	}
	reg := extensions.NewRegistry()
	cognitionnodes.Contribute(reg)
	conversationnodes.Contribute(reg)
	deps := func() toolsnodes.Deps {
		return toolsnodes.Deps{Chat: f.chat, Registry: reg, Config: cfg, Calls: conversation.CallsIn(gdb)}
	}
	toolsnodes.Contribute(reg, deps)
	conversationnodes.ContributeRunMode(reg, deps)
	Contribute(reg, func() Deps { return Deps{Steps: f.steps} })
	e := engine.New(traces.In(gdb), reg, cfg)

	g := cognition.Graph{ID: "ask", Kind: cognition.KindFunction,
		Nodes: []cognition.Node{
			{ID: "on", Type: cognition.EventCall, Config: json.RawMessage(`{"outputs": [{"id": "message", "type": "string", "description": "what to ask"}]}`)},
			{ID: "mode", Type: conversationnodes.RunModeID, Config: json.RawMessage(`{"mode": "personal", "temperature": 0.2}`)},
			{ID: "ret", Type: "flow.return", Config: json.RawMessage(`{"outputs": [{"id": "reply", "type": "string", "description": "r"}, {"id": "segments", "type": "RoundSegment[]", "description": "s"}]}`)},
		},
		Edges: []cognition.Edge{
			{From: cognition.PinRef{Node: "on", Pin: "then"}, To: cognition.PinRef{Node: "mode", Pin: "then"}},
			{From: cognition.PinRef{Node: "on", Pin: "message"}, To: cognition.PinRef{Node: "mode", Pin: "message"}},
			{From: cognition.PinRef{Node: "mode", Pin: "then"}, To: cognition.PinRef{Node: "ret", Pin: "then"}},
			{From: cognition.PinRef{Node: "mode", Pin: "reply"}, To: cognition.PinRef{Node: "ret", Pin: "reply"}},
			{From: cognition.PinRef{Node: "mode", Pin: "segments"}, To: cognition.PinRef{Node: "ret", Pin: "segments"}},
		},
	}
	if res := e.Resolve(g); res.Errors() {
		t.Fatalf("the graph has problems: %+v", res.Problems)
	}
	before := map[uint64]string{}
	for _, entry := range f.entries {
		before[entry.ID] = entry.FullSummary
	}
	res, err := e.Run(engine.RunArgs{ServiceArgs: f.args(), Graph: &g, Event: cognition.EventCall, Inputs: cognition.Values{"message": "Who built the Engine?"}})
	if err != nil {
		t.Fatalf("the run failed on %s: %v", res.FailedNode, err)
	}
	if res.Outputs["reply"] != "Ada and Byron built the Engine [1]." {
		t.Fatalf("reply = %v", res.Outputs["reply"])
	}
	segments, _ := res.Outputs["segments"].([]retrieval.RoundSegment)
	if len(segments) == 0 || segments[0].Number != 1 || segments[0].SourceID != chroniclesteps.SourceID {
		t.Fatalf("segments = %+v", res.Outputs["segments"])
	}
	var reply *chatservice.CompleteArgs
	for i, c := range f.chat.got {
		if c.Meta.Feature == "chronicle-memory" {
			t.Errorf("the memory update asked the model: %+v", c.Meta)
		}
		if c.Meta.Feature == "run-mode" {
			reply = &f.chat.got[i]
		}
	}
	if reply == nil || reply.Temperature == nil || *reply.Temperature != float32(0.2) {
		t.Fatalf("the reply did not take Run mode's temperature: %+v", reply)
	}
	var rounds int64
	gdb.Model(&conversation.Round{}).Count(&rounds)
	if rounds != 0 {
		t.Errorf("%d rounds were stored", rounds)
	}
	var after []chronicle.Entry
	gdb.Find(&after)
	for _, entry := range after {
		if before[entry.ID] != entry.FullSummary || entry.Status != chronicle.StatusActive {
			t.Errorf("entry %s changed: %+v", entry.Title, entry)
		}
	}
	if len(after) != len(before) {
		t.Errorf("%d entries, want %d: Run mode proposed some", len(after), len(before))
	}
}

func (f *fakeRetriever) VoteOnce(retrievalservice.VoteOnceArgs) retrievalservice.VoteOnceResponse {
	return retrievalservice.VoteOnceResponse{}
}
