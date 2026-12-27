package workbenchcontext

import (
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass/things"
)

// forge 81c-1: a chat is told that something closed to AI is open, and
// neither its name nor where the person is in it.
func TestClosedTabsAreNotNamed(t *testing.T) {
	things.SetClosed(func(_ features.ServiceArgs, open []things.Thing) []bool {
		out := make([]bool, len(open))
		for i, o := range open {
			out[i] = o.Type == "docsPage" && o.ID == "7" || o.Type == "chronicle" && o.ID == "9" || o.Path == "/Books/secret.md"
		}
		return out
	})
	t.Cleanup(func() { things.SetClosed(nil) })
	scene := Subject{Type: "document", ID: "f1", Label: "The harbour burns", Details: map[string]string{"page": "7"}}
	ada := Subject{Label: "Ada Okafor", Details: map[string]string{"entry": "9"}}
	note := Subject{Type: "markdown", ID: "f2", Label: "secret.md", Summary: "/Books/secret.md"}
	plan := Subject{Type: "markdown", ID: "f3", Label: "Plan.md", Summary: "/projects/Plan.md"}
	got := Render(withoutClosed(features.ServiceArgs{}, Snapshot{
		Surface: "main", Focused: "chat:main", Previous: "richtext:f1",
		Editors: []Editor{
			{Tab: "richtext:f1", Kind: "richtext", Title: "The harbour burns", Subject: &scene, Selection: &Selection{Lines: []int{3, 5}}},
			{Tab: "app:manuscriptapp:entry:9", Kind: "app:manuscriptapp:entry", Title: "Ada Okafor", Subject: &ada},
			{Tab: "markdown:f2", Kind: "markdown", Title: "secret.md", Subject: &note},
			{Tab: "markdown:f3", Kind: "markdown", Title: "Plan.md", Subject: &plan},
		},
		Recent: []Recent{{Subject: scene, Event: "edited"}, {Subject: plan, Event: "viewed"}},
	}))
	for _, not := range []string{"harbour", "Ada", "secret", "lines 3"} {
		if strings.Contains(got, not) {
			t.Errorf("%q is told:\n%s", not, got)
		}
	}
	if !strings.Contains(got, "something closed to AI") || strings.Count(got, `"Plan.md"`) != 2 {
		t.Errorf("rendered:\n%s", got)
	}
}
