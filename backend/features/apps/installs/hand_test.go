package installs_test

import (
	"encoding/json"
	"strings"
	"testing"

	appchanges "github.com/SgtFlame/foundation/backend/features/apps/changes"
	"github.com/SgtFlame/foundation/backend/features/apps/updates"
)

func (f *fixture) byHand(named ...appchanges.Named) []appchanges.Hand {
	f.t.Helper()
	hand, err := appchanges.ByHand(args(), f.changeDeps(), "tasks", named)
	if err != nil {
		f.t.Fatal(err)
	}
	return hand
}

func named(id string, c appchanges.Change) appchanges.Named {
	raw, _ := json.Marshal(c.Did)
	n := appchanges.Named{ID: id}
	_ = json.Unmarshal(raw, &n.Did)
	return n
}

// What somebody changed in an editor is told apart from what a change with
// its sentence did (forge 97h-2): it is named once, in words, with who did
// it and its operations, for as long as it differs, and an update leaves it.
func TestChangedByHand(t *testing.T) {
	f := setup(t)
	f.ship()
	if hand := f.byHand(); len(hand) != 0 {
		t.Fatalf("nobody changed anything: %+v", hand)
	}

	// A change with its sentence, in use, and a text changed in the editor
	said := f.made("c1", "title", "My work")
	if r := f.land(said); r.Status != appchanges.Used {
		t.Fatalf("landing: %+v", r)
	}
	if hand := f.byHand(named("c1", said)); len(hand) != 0 {
		t.Fatalf("what a change in use did is not by hand: %+v", hand)
	}
	if hand := f.byHand(); len(hand) != 1 {
		t.Fatalf("with no change named it is all by hand: %+v", hand)
	}
	f.say("note", "Remember")
	hand := f.byHand(named("c1", said))
	if len(hand) != 1 {
		t.Fatalf("one thing was changed by hand: %+v", hand)
	}
	h := hand[0]
	if h.Pointed == "" || !strings.HasPrefix(h.Pointed, "myTasks:") {
		t.Fatalf("pointed = %q", h.Pointed)
	}
	if h.Type != "prefab" || h.Part != "myTasks" || !strings.Contains(h.Thing, "note") || len(h.Lines) != 1 || !strings.Contains(h.Lines[0], "Remember") {
		t.Fatalf("it is the note's text, in words: %+v", h)
	}
	if h.By != "1" || h.At.IsZero() || len(h.Did.Ops) != 1 || h.Did.Ops[0].Command != "prefab.updateNode" || h.Data || h.Removes {
		t.Fatalf("who did it, when and how: %+v", h)
	}

	// An update's review says the same: what has its sentence is not among
	// what was changed with none
	a, _, err := updates.Changed(served(), f.updateDeps(), "tasks")
	if err != nil {
		t.Fatal(err)
	}
	rev, err := updates.ReviewOf(served(), f.updateDeps(), a, f.packaged("one", nil), nil, []updates.Mine{{ID: "c1", Did: said.Did}})
	if err != nil || len(rev.Yours) != 1 || len(rev.Yours[0].Lines) != 1 || !strings.Contains(rev.Yours[0].Lines[0], "Remember") {
		t.Fatalf("the review's own changes: %+v %v", rev.Yours, err)
	}

	// Going on with it is the same thing, holding something else
	f.say("note", "Remember this")
	again := f.byHand(named("c1", said))
	if len(again) != 1 || again[0].ID != h.ID || again[0].Hash == h.Hash || len(again[0].Did.Ops) != 2 {
		t.Fatalf("the same thing, changed again: %+v", again)
	}
	// Once it has its sentence it is by hand no more
	if hand := f.byHand(named("c1", said), appchanges.Named{ID: "h", Did: again[0].Did}); len(hand) != 0 {
		t.Fatalf("named, nothing is by hand: %+v", hand)
	}
	// Put back as it was, nothing is left
	f.say("note", "note")
	if hand := f.byHand(named("c1", said)); len(hand) != 0 {
		t.Fatalf("put back, nothing is by hand: %+v", hand)
	}
}
