package ideasapp_test

import (
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Where none of the other apps is installed an idea can become nothing, and
// says so; what one became is kept for its owner alone, and stays, said to
// be gone, when the thing itself is not there. (Making the things is tested
// with every app installed, in forge's starter/crm TestIdeaBecomes.)
func TestBecomesNothingHere(t *testing.T) {
	s := newStack(t)
	var ts struct{ Targets []map[string]any }
	s.ask(ana, "targets", map[string]any{}, &ts)
	if len(ts.Targets) != 0 {
		t.Errorf("offered without the apps: %v", ts.Targets)
	}
	idea := s.idea(ana, map[string]any{"title": "A lamp library"})
	if out := s.callAs(person(ana), "fn-ideas-makeInto", cognition.Values{"idea": idea, "what": "project"}); out["done"] != false || !strings.Contains(out["summary"].(string), "none of the apps") {
		t.Errorf("made a project without Tasks: %v", out)
	}

	args := map[string]any{"idea": idea, "what": "project", "entity": "tasksProject", "of": "p1", "title": "A lamp library"}
	if r := s.tryAs(person(bo), "ideas.idea.became", idea+"_project", args); r.Common.Code < 300 {
		t.Error("someone else says what an idea became")
	}
	if r := s.tryAs(person(ana), "ideas.idea.became", "other_project", args); r.Common.Code < 300 {
		t.Error("the target is not the idea's own")
	}
	if r := s.tryAs(person(ana), "ideas.idea.became", idea+"_project", args); r.Common.Code >= 300 {
		t.Fatalf("became: %s %v", r.Common.Message, r.Problems)
	}
	var got struct {
		State  string
		Became []struct {
			What, Kind, Title, Link string
			Gone                    bool
		}
		Asked struct{ Total int }
	}
	until(t, "it became something", func() bool {
		s.ask(ana, "idea", map[string]any{"id": idea}, &got)
		return got.State == "became" && len(got.Became) == 1
	})
	if b := got.Became[0]; b.What != "project" || b.Kind != "A project" || !b.Gone || b.Title != "A lamp library" || b.Link != "workbench:tasksProject/p1" {
		t.Errorf("what it became: %+v", b)
	}
	if r := s.tryAs(person(ana), "record.create", "x1", map[string]any{"entity": "ideaAnswer", "values": map[string]any{"idea": idea, "owner": me(ana), "answer": "yes"}}); r.Common.Code < 300 {
		t.Error("an answer made without the form")
	}

	// Purged with the idea, a month after it was deleted
	s.as(ana, "idea.delete", idea, map[string]any{})
	s.night(time.Now().Add(31 * 24 * time.Hour))
	until(t, "purged with its idea", func() bool {
		found, err := data.Find(person(ana), s.data, data.Query{Entity: "ideaBecame"})
		return err == nil && len(found.Records) == 0
	})
}
