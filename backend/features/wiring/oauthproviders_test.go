package wiring

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features/connectors"
)

// A page of the documentation is shown without what only the vault needs.
func TestGuideOf(t *testing.T) {
	for page, want := range map[string]connectors.SignInGuide{
		"# Administration: Sign in with Google\n\nPart of the guide [Administration](../administration.md).\n\nOnce.\n\n## Steps\n": {Title: "Sign in with Google", Text: "Once.\n\n## Steps"},
		"# Google\n\nOnce.": {Title: "Google", Text: "Once."},
		"Once.":             {Title: "Documentation", Text: "Once."},
	} {
		if got := guideOf(page); got != want {
			t.Errorf("%q is shown as %+v", page, got)
		}
	}
}
