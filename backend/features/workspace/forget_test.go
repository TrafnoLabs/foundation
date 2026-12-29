package workspace_test

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features/workspace"
)

// A person's workspaces go with their account, deleted ones too, and
// nobody else's.
func TestForget(t *testing.T) {
	pr := setup(t, 1)[0]
	list(t, pr, ana)
	list(t, pr, bo)
	made := cmd(pr, ana, "workspace.create", "", map[string]any{"name": "Bread"})
	if made.Common.Code >= 300 {
		t.Fatal(made.Common.Message)
	}
	other := cmd(pr, ana, "workspace.create", "", map[string]any{"name": "Rye"})
	if got := cmd(pr, ana, "workspace.delete", other.Target, map[string]any{}); got.Common.Code >= 300 {
		t.Fatal(got.Common.Message)
	}
	if got, err := workspace.Kept(t.Context(), pr.p, 1, 7); err != nil || len(got) < 2 {
		t.Fatalf("before: %v %v", got, err)
	}
	for range 2 {
		if err := workspace.Forget(t.Context(), pr.p, 1, 7); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := workspace.Kept(t.Context(), pr.p, 1, 7); err != nil || len(got) != 0 {
		t.Errorf("left: %v %v", got, err)
	}
	if got := names(list(t, pr, bo)); got != "Default" {
		t.Errorf("bo has %s", got)
	}
}
