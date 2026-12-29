package manuscriptapp_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
)

// What the pages of the writing app start keeps to the workspace it was
// started in (forge 16e-3): a model is told nothing of an entry switched off
// there, while whoever reads the pages still sees it.
func TestPagesKeepToTheWorkspace(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	book := s.made("createBook", cognition.Values{"title": "Salt", "volume": volumeID})
	s.made("createSection", cognition.Values{"parent": book, "title": "One", "markdown": "Ada had grey eyes. Quill had none."})
	s.entry(book, "character", "Ada", `{"appearance":"Green eyes"}`)
	quill := s.entry(book, "character", "Quill", `{"appearance":"Violet eyes"}`)
	harbour := s.entry(book, "place", "the harbour", `{}`)
	id, err := strconv.ParseUint(quill, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	chronicle.SetSwitched(func(args features.ServiceArgs) (map[uint64]bool, error) {
		if args.Meta.Workspace.ID == "spring" {
			return map[uint64]bool{id: true}, nil
		}
		return nil, nil
	})
	defer chronicle.SetSwitched(nil)
	spring := s.args()
	spring.Meta.Workspace = features.WorkspaceRef{UserID: spring.Principal.UserID, ID: "spring"}
	start := func(tool string, in cognition.Values) {
		t.Helper()
		if out := s.callAs(spring, "fn-manuscript-"+tool, in); out["error"] != nil && out["error"] != "" {
			t.Fatalf("%s: %v", tool, out["error"])
		}
	}
	told := func() string {
		t.Helper()
		calls := s.chat.calls()
		if len(calls) != 1 {
			t.Fatalf("asked %d times", len(calls))
		}
		return calls[0].System + "\n" + calls[0].Messages[0].Content
	}
	findings := func(as features.ServiceArgs) *story.FindingsView {
		return readStory[story.FindingsView](s, as, story.FindingsQuery, map[string]any{"page": book})
	}

	// A check: the scene names Quill, and nothing else says who that is
	s.chat.answers = finds(map[string]string{"grey eyes": "traits"})
	start("checkStory", cognition.Values{"book": book})
	until(t, "it was checked", func() bool { return s.checked(book)["state"] == "done" })
	wants(t, "a check there", told(), []string{"Green eyes", "Quill had none"}, []string{"Violet eyes"})
	if v := findings(spring); v.Run.Scenes != 1 || v.Run.Read != 0 {
		t.Errorf("checked there, it would read %+v", v.Run)
	}
	if v := findings(s.args()); v.Run.Read != 1 {
		t.Errorf("elsewhere it was never read with Quill: %+v", v.Run)
	}

	s.chat.answers = nil
	// Looking for new people: one switched off is not told, nor taken for new
	s.chat.plays(says(`{"entries":[{"name":"Quill","also":[],"type":"character","summary":"Has no eyes."}]}`))
	start("findInStory", cognition.Values{"book": book})
	until(t, "it was read", func() bool { return looked(s, book)["state"] == "done" })
	wants(t, "looking there", told(), []string{"- Ada (character)"}, []string{"- Quill"})
	if n := looked(s, book)["found"]; n != 0.0 {
		t.Errorf("it found %v", n)
	}

	// Names: Quill is taken, and the model is not told
	s.chat.plays(says(`{"names":[{"name":"Quill","why":"It is short."},{"name":"Saltmouth","why":"The salt boats."}]}`))
	start("suggestNames", cognition.Values{"project": book, "entry": harbour})
	until(t, "names came", func() bool { return s.names(harbour, nil).Asked.State != "working" })
	if a := s.names(harbour, nil).Asked; a.State != "done" {
		t.Fatalf("no names came: %+v", a)
	}
	wants(t, "naming there", told(), []string{"- Ada"}, []string{"- Quill", "Violet"})
	if got := s.names(harbour, nil).Asked.Names; len(got) != 1 || got[0].Name != "Saltmouth" {
		t.Errorf("names %+v", got)
	}
	s.chat.plays()
	start("suggestNames", cognition.Values{"project": book, "entry": quill})
	until(t, "it says why not", func() bool { return s.names(quill, nil).Asked.State == "failed" })
	if e := s.names(quill, nil).Asked.Error; !strings.Contains(e, "switched off for AI in this workspace") {
		t.Errorf("it says %q", e)
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(s.chat.calls()); n != 0 {
		t.Errorf("a model was asked %d times about one switched off", n)
	}

	// The pages show all of it
	cast := readStory[story.CastView](s, spring, story.CastQuery, map[string]any{"project": book})
	if len(cast.Entries) != 3 {
		t.Errorf("the bible lists %d entries there", len(cast.Entries))
	}
}
