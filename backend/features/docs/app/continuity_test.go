package docsapp_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/docs"
	docstools "github.com/SgtFlame/foundation/backend/features/docs/tools"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
)

// bible is a retrieval service holding a story bible's entries.
type bible struct {
	retrievalservice.Service
	got []retrievalservice.RetrieveArgs
}

func (b *bible) Retrieve(args retrievalservice.RetrieveArgs) retrievalservice.RetrieveResponse {
	b.got = append(b.got, args)
	if !slices.Contains(args.Sources, "chronicle") {
		return retrievalservice.RetrieveResponse{Common: features.OK()}
	}
	return retrievalservice.RetrieveResponse{Common: features.OK(), Segments: []retrieval.Scored{
		{Segment: retrieval.Segment{SourceID: "chronicle", Title: "Wenlan (Characters)", Text: "Age: 19. Status: Alive. Appearance: green eyes, a scar on her chin."}},
		{Segment: retrieval.Segment{SourceID: "chronicle", Title: "Blood binding (Magic rules)", Text: "Cost: a drop of the caster's blood."}},
	}}
}

// The fantasy writer's continuity check (forge 35f-3): Check continuity on
// a chapter of a fantasy project runs the built-in checks with the bible
// the chapter touches, and comments on the finding whose quote is in the
// page; the project's checks narrow it to one; the 🐉 mode's prompt has its
// instructions.
func TestContinuity(t *testing.T) {
	s := newStack(t)
	lib := &bible{}
	s.retrieval = lib
	book := s.create("", "The Salt Road")
	chapter := s.create(book, "Chapter One")
	s.page(chapter) // settled, so Check continuity reads it
	s.write(chapter, "Wenlan looked up at the stars, her grey eyes bright. She worked the binding without a cut.")
	s.do("docs.project.set", "bookProject", map[string]any{"page": book, "kind": "fantasy", "tense": "past", "pointOfView": "third limited"})
	if docstools.ModeForKind("fantasy") != "docsFantasyWriter" {
		t.Fatal("no mode for fantasy projects")
	}

	chat := &scriptedChat{}
	toolsnodes.Contribute(s.reg, func() toolsnodes.Deps { return toolsnodes.Deps{Calls: noCalls{}, Chat: chat, Registry: s.reg} })
	answer := func(findings ...map[string]any) chatservice.Message {
		raw, _ := json.Marshal(map[string]any{"findings": findings})
		return chatservice.Message{Role: chatservice.RoleAssistant, Content: string(raw)}
	}
	none := answer()
	chat.script = []chatservice.Message{
		answer(map[string]any{"quote": "her grey eyes", "entry": "Wenlan", "message": "The bible gives Wenlan green eyes.", "severity": "error"},
			map[string]any{"quote": "her violet hair", "message": "Not in the chapter."}),
		none, none,
		answer(map[string]any{"quote": "worked the binding without a cut", "entry": "Blood binding", "message": "A binding costs a drop of blood.", "severity": "error"}),
		none, none,
	}
	g := s.graphs["fn-docs-checkContinuity"]
	res, err := s.eng.Run(engine.RunArgs{ServiceArgs: s.args(), Graph: &g, Event: "event.call", Inputs: cognition.Values{"page": chapter}, Steps: true})
	out := res.Outputs
	if err != nil || fmt.Sprint(out["comments"]) != "2" {
		for _, st := range res.Steps {
			t.Logf("%s %s in %s out %s pin %s err %s", st.NodeID, st.NodeType, st.Inputs, st.Outputs, st.ExecPin, st.Error)
		}
		t.Fatalf("Check continuity: %v (calls %d)", out, len(chat.systems))
	}
	if len(chat.systems) != len(docstools.CheckIDs(docs.Project{Kind: "fantasy"})) || !strings.Contains(chat.systems[0], "physical facts") {
		t.Fatalf("the checks' prompts: %d %v", len(chat.systems), chat.systems)
	}
	if len(lib.got) == 0 || !slices.Contains(lib.got[0].Sources, "chronicle") {
		t.Fatalf("the bible was not searched: %+v", lib.got)
	}
	findings, _ := out["findings"].([]any)
	if len(findings) != 3 {
		t.Fatalf("findings: %v", findings)
	}
	var commented []string
	for _, f := range findings {
		m := f.(map[string]any)
		if m["found"] == true {
			commented = append(commented, fmt.Sprint(m["comment"]))
		} else if m["quote"] != "her violet hair" {
			t.Fatalf("a quote in the page was not found: %v", m)
		}
	}
	for _, id := range commented {
		r, _, err := data.Get(s.args(), s.data, "docsComment", id)
		if err != nil || r == nil {
			t.Fatalf("comment %s: %v", id, err)
		}
		var body string
		_ = json.Unmarshal(r["body"], &body)
		if !strings.Contains(body, "Continuity (") {
			t.Fatalf("the comment's body: %s", body)
		}
	}

	// The project's checks narrow it to one
	s.do("docs.project.set", "bookProject", map[string]any{"checks": []string{"docsCheckTraits"}})
	chat.systems, chat.script = nil, []chatservice.Message{none}
	out = s.call("fn-docs-checkContinuity", cognition.Values{"page": chapter})
	if len(chat.systems) != 1 || fmt.Sprint(out["comments"]) != "0" {
		t.Fatalf("narrowed: %d calls, %v", len(chat.systems), out)
	}

	// The 🐉 mode reads its own instructions
	eng := s.writer()
	workbench := json.RawMessage(`{"focused":"t1","editors":[{"tab":"t1","kind":"app:docsapp:page","subject":{"type":"docsPage","id":"` + chapter + `"}}]}`)
	_, systems := s.runMode(eng, "docsFantasyWriter", features.LocalPrincipal(), "Does this chapter fit the bible?", workbench,
		chatservice.Message{Role: chatservice.RoleAssistant, Content: "Run Check continuity to see."})
	if len(systems) == 0 || !strings.Contains(systems[0], "# Mode: 🐉 Fantasy writer") || !strings.Contains(systems[0], "## Fantasy writing") {
		t.Fatalf("the prompt lacks the mode: %v", systems)
	}
}
