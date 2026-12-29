package manuscriptapp_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
)

// lookCall makes one of the calls of how something looks, and gives its
// result or its failure's code.
func (s *stack) lookCall(as features.ServiceArgs, id string, args map[string]any) (json.RawMessage, string) {
	s.t.Helper()
	raw, _ := json.Marshal(args)
	for _, c := range live.Calls.All(s.reg) {
		if c.ID != id {
			continue
		}
		var out json.RawMessage
		if fail := c.Run(live.CallRun{ServiceArgs: as, Args: raw, Emit: func(_ string, data any) { out, _ = json.Marshal(data) }}); fail != nil {
			return nil, fail.ErrorCode
		}
		return out, ""
	}
	s.t.Fatalf("there is no call %s", id)
	return nil, ""
}

// look says how something looks, from what it says now.
func (s *stack) look(entry string, args map[string]any) {
	s.t.Helper()
	args["entry"] = entry
	if v := s.lookAt(s.args(), entry); v != nil {
		args["seen"] = v.Seen
	}
	if _, failed := s.lookCall(s.args(), story.LookSetCall, args); failed != "" {
		s.t.Fatalf("how %s looks: %s", entry, failed)
	}
}

func (s *stack) lookAt(as features.ServiceArgs, entry string) *story.LookView {
	s.t.Helper()
	return readStory[story.LookView](s, as, story.LookQuery, map[string]any{"entry": entry})
}

func lineStates(v *story.LookView) string {
	var out []string
	for _, l := range v.Lines {
		out = append(out, strings.TrimSpace(l.Text+" "+l.State+" "+l.Now))
	}
	return strings.Join(out, "|")
}

// How something looks is found in the sentences that name it, by a person or
// by a model that answers with their numbers, is an entry under what it
// describes, and says when its scenes no longer do (forge 394f-1).
func TestHowSomethingLooks(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	s.rooms()
	book := s.made("createBook", cognition.Values{"title": "Salt", "volume": volumeID})
	one := s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "Fog lay on the water. The Heron was flat-bottomed and tarred black. Its rope ran along the left side. Ada paid. Nobody spoke."})
	s.made("createSection", cognition.Values{"parent": book, "title": "Two", "markdown": "Ada wore a grey coat that had been her father's. She waited."})
	three := s.made("createSection", cognition.Values{"parent": book, "title": "Three", "markdown": "They burned the Heron at dawn."})
	ferry := s.entry(book, "object", "The Heron", `{"also_called":"Heron"}`)
	ada := s.entry(book, "character", "Ada", `{}`)
	rule := s.entry(book, chronicle.TypeWorldRule, "The dead", `{}`)

	v := s.lookAt(s.args(), ferry)
	var got []string
	for _, p := range v.Passages {
		for _, x := range p.Sentences {
			got = append(got, fmt.Sprint(p.In.Title, " ", x.N, " ", x.Named, " ", x.Text))
		}
	}
	if want := "One 1 false Fog lay on the water.|One 2 true The Heron was flat-bottomed and tarred black.|One 3 false Its rope ran along the left side.|Three 4 true They burned the Heron at dawn."; strings.Join(got, "|") != want {
		t.Errorf("the sentences of the Heron:\n%s", strings.Join(got, "\n"))
	}
	if v.Total != 4 || v.Person || !v.Write || !v.AI || v.Seen != "" || len(v.Lines) != 0 {
		t.Errorf("before anything is said: %+v", v)
	}
	if s.lookAt(s.args(), rule) != nil {
		t.Error("a rule of the world has a look")
	}

	// The model names a sentence that is not there, and a line with none
	s.chat.plays(says(`{"lines":[{"n":2,"line":"flat-bottomed,  tarred black","of":"look"},{"n":3,"line":"the rope runs along the left side","of":"size"},{"n":9,"line":"sails of red silk"},{"line":"a carved prow"},{"n":4,"line":""}],"unsaid":"how long it is"}`))
	raw, failed := s.lookCall(s.args(), story.LookFindCall, map[string]any{"entry": ferry})
	var found struct {
		Lines  []story.FoundLine
		Unsaid string
		Left   int
	}
	_ = json.Unmarshal(raw, &found)
	if failed != "" || len(found.Lines) != 2 || found.Lines[0].Quote != "The Heron was flat-bottomed and tarred black." || found.Lines[0].Scene != one || found.Lines[0].Text != "flat-bottomed, tarred black" || found.Lines[0].Of != "" || found.Lines[1].Of != "size" || found.Unsaid != "how long it is" || found.Left != 0 {
		t.Fatalf("found %q %+v", failed, found)
	}
	if v = s.lookAt(s.args(), ferry); len(v.Lines) != 0 {
		t.Error("what a model found was kept before anybody said so")
	}
	lines := []any{map[string]any{"text": found.Lines[0].Text, "quote": found.Lines[0].Quote, "scene": one}, map[string]any{"text": found.Lines[1].Text, "quote": found.Lines[1].Quote, "scene": one}, map[string]any{"text": "a brass bell at the stern"}}
	s.look(ferry, map[string]any{"lines": lines, "unsaid": found.Unsaid})
	v = s.lookAt(s.args(), ferry)
	if lineStates(v) != "flat-bottomed, tarred black|the rope runs along the left side|a brass bell at the stern" || v.Lines[0].In.Title != "One" || v.Lines[2].In != nil || v.Unsaid != "how long it is" || v.Seen == "" || v.Passages[0].Sentences[1].Line != v.Lines[0].ID {
		t.Errorf("what is kept: %+v", v)
	}

	// It is an entry under the Heron that search finds, and nobody writes
	id, _ := strconv.ParseUint(ferry, 10, 64)
	kept := func(of uint64) (out []chronicle.Entry) {
		for _, e := range s.entries.Bible(chronicleservice.BibleArgs{ServiceArgs: s.args(), Scope: chronicle.ScopeProject + book}).Entries {
			if e.Type == chronicle.TypeLook && e.ParentID == of {
				out = append(out, e)
			}
		}
		return out
	}
	e := kept(id)
	if len(e) != 1 || e[0].Title != "How The Heron looks" || !strings.Contains(e[0].FullSummary, "tarred black") || strings.Contains(e[0].FullSummary, "The Heron was flat") {
		t.Fatalf("its entry: %+v", e)
	}
	if c := s.entries.Update(chronicleservice.UpdateArgs{ServiceArgs: s.args(), ID: e[0].ID, EntryInput: chronicleservice.EntryInput{Type: e[0].Type, Title: "Mine", Scope: e[0].Scope}}).Common; c.ErrorCode != "entry_kept" || !strings.Contains(c.Message, "How it looks") {
		t.Errorf("changed by hand: %+v", c)
	}

	// A line needs a sentence that is there, and nobody writes over what they
	// did not see
	for want, args := range map[string]map[string]any{
		"quote_not_found": {"seen": v.Seen, "lines": []any{map[string]any{"text": "red", "quote": "The Heron was red.", "scene": one}}},
		"look_changed":    {"seen": "", "lines": lines},
		"invalid_line":    {"seen": v.Seen, "lines": []any{map[string]any{"text": " "}}},
	} {
		args["entry"] = ferry
		if _, failed := s.lookCall(s.args(), story.LookSetCall, args); failed != want {
			t.Errorf("wanted %s: %q", want, failed)
		}
	}

	// A sentence that was changed, one that is in another scene, one deleted
	s.save(one, paragraphs("Fog lay on the water. The Heron was flat-bottomed and tarred brown. Ada paid."))
	s.save(three, paragraphs("They burned the Heron at dawn. Its rope ran along the left side."))
	if v = s.lookAt(s.args(), ferry); lineStates(v) != "flat-bottomed, tarred black changed The Heron was flat-bottomed and tarred brown.|the rope runs along the left side moved|a brass bell at the stern" || v.Lines[1].In.Title != "Three" {
		t.Errorf("after the scenes were changed: %s", lineStates(v))
	}
	s.save(one, paragraphs("Fog lay on the water."))
	if v = s.lookAt(s.args(), ferry); !strings.HasPrefix(lineStates(v), "flat-bottomed, tarred black gone|") {
		t.Errorf("after the sentence was deleted: %s", lineStates(v))
	}

	// Who may only read sees it and changes nothing; who may not sees nothing
	cem, dee := person(78), person(79)
	s.share(78, docs.RoleGuest, book)
	until(t, "Cem reads it", func() bool { v := s.lookAt(cem, ferry); return v != nil && len(v.Lines) == 3 && !v.Write })
	if _, failed := s.lookCall(cem, story.LookSetCall, map[string]any{"entry": ferry, "seen": v.Seen}); failed != "access_denied" {
		t.Errorf("a reader changed it: %q", failed)
	}
	if s.lookAt(dee, ferry) != nil {
		t.Error("somebody without the story sees how it looks")
	}

	// Somebody renamed, then deleted: the look goes with them
	s.look(ada, map[string]any{"lines": []any{map[string]any{"text": "grey eyes", "of": "face"}}})
	aid, _ := strconv.ParseUint(ada, 10, 64)
	if v = s.lookAt(s.args(), ada); !v.Person || v.Lines[0].Of != "face" {
		t.Errorf("Ada: %+v", v)
	}
	if c := s.entries.Update(chronicleservice.UpdateArgs{ServiceArgs: s.args(), ID: aid, EntryInput: chronicleservice.EntryInput{Type: "character", Title: "Ida", Scope: chronicle.ScopeProject + book}}).Common; c.Code != 200 {
		t.Fatal(c)
	}
	if err := story.KeepLooks(s.args(), s.story(), book); err != nil || kept(aid)[0].Title != "How Ida looks" {
		t.Errorf("after the rename: %v %+v", err, kept(aid))
	}
	if c := s.entries.Delete(chronicleservice.DeleteArgs{ServiceArgs: s.args(), ID: aid}).Common; c.Code != 200 || len(kept(aid)) != 0 || len(kept(0)) != 0 {
		t.Errorf("after deleting her: %+v, %d looks", c, len(kept(0)))
	}
	s.look(ferry, map[string]any{"lines": []any{}})
	if len(kept(id)) != 0 {
		t.Error("a look with nothing in it is still there")
	}
}

// Somebody switched off in the workspace is asked about there by no model,
// and so is their look alone.
func TestLooksKeepToTheWorkspace(t *testing.T) {
	s := newStack(t)
	book := s.made("createBook", cognition.Values{"title": "Salt", "volume": volumeID})
	s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "Ada had grey eyes."})
	ada := s.entry(book, "character", "Ada", `{}`)
	s.look(ada, map[string]any{"lines": []any{map[string]any{"text": "a scar on her chin"}}})
	id, _ := strconv.ParseUint(ada, 10, 64)
	var off uint64
	chronicle.SetSwitched(func(args features.ServiceArgs) (map[uint64]bool, error) {
		return map[uint64]bool{off: args.Meta.Workspace.ID == "spring"}, nil
	})
	defer chronicle.SetSwitched(nil)
	spring := s.args()
	spring.Meta.Workspace = features.WorkspaceRef{UserID: spring.Principal.UserID, ID: "spring"}
	off = id
	if _, failed := s.lookCall(spring, story.LookFindCall, map[string]any{"entry": ada}); failed != "switched_off" || len(s.chat.calls()) != 0 {
		t.Errorf("asked about somebody switched off: %q", failed)
	}
	if v := s.lookAt(spring, ada); v == nil || len(v.Lines) != 1 {
		t.Error("a person does not see the look of somebody switched off")
	}
	for _, e := range s.entries.Bible(chronicleservice.BibleArgs{ServiceArgs: s.args(), Scope: chronicle.ScopeProject + book}).Entries {
		if e.Type == chronicle.TypeLook {
			off = e.ID
		}
	}
	s.chat.plays(says(`{"lines":[],"unsaid":""}`), says(`{"lines":[],"unsaid":""}`))
	for _, as := range []features.ServiceArgs{spring, s.args()} {
		if _, failed := s.lookCall(as, story.LookFindCall, map[string]any{"entry": ada}); failed != "" {
			t.Fatal(failed)
		}
	}
	if c := s.chat.calls(); strings.Contains(c[0].Messages[0].Content, "a scar") || !strings.Contains(c[1].Messages[0].Content, "a scar") {
		t.Errorf("told of a look switched off:\n%s\n%s", c[0].Messages[0].Content, c[1].Messages[0].Content)
	}
}

// With AI off the sentences are there to tick, and no model is asked.
func TestLooksWithoutAI(t *testing.T) {
	s := newStack(t)
	book := s.made("createBook", cognition.Values{"title": "Salt", "ai": "off"})
	s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "The Heron was tarred black."})
	ferry := s.entry(book, "object", "The Heron", `{}`)
	s.chat.answers = func(chatservice.CompleteArgs) (string, bool) { t.Error("a model was asked"); return "", false }
	if v := s.lookAt(s.args(), ferry); v == nil || v.AI || v.Total != 1 {
		t.Errorf("with AI off: %+v", v)
	}
	if _, failed := s.lookCall(s.args(), story.LookFindCall, map[string]any{"entry": ferry}); failed != "closed_to_ai" {
		t.Errorf("asked with AI off: %q", failed)
	}
}
