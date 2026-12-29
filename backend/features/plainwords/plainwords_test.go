package plainwords

import (
	"flag"
	"testing"
)

var fix = flag.Bool("fix", false, "take out the plan's numbers where that leaves a sentence")

// Nothing a server ships names the slice of the plan that built it.
func TestTextNamesNoPlan(t *testing.T) {
	var found []string
	for _, root := range []string{"../..", "../../../frontend/common/src", "../../../frontend/example/src", "../../../frontend/engine/src"} {
		more, err := Check(root, *fix, func(path string) bool {
			return path == "features/services/gen" // writes Go code, whose comments may
		})
		if err != nil {
			t.Fatal(err)
		}
		found = append(found, more...)
	}
	for _, f := range found {
		t.Error(f)
	}
	if found != nil {
		t.Log("say what the thing does, and keep the plan's number in a comment (go test ./features/plainwords -fix takes out the plain ones)")
	}
}

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"The Planner mode (forge 46e): plans the day.":               "The Planner mode: plans the day.",
		"Checks a time (forge 28n-1, 28n-2 and part 30h).":           "Checks a time.",
		"An id (forge 07j: an agent's), or none":                     "An id (an agent's), or none",
		"Its files (at most 10; forge 68v-1)":                        "Its files (at most 10)",
		"Forge 68c-2: how many guests":                               "How many guests",
		"It is private. Since forge 68k-1 nobody writes there.":      "It is private. Nobody writes there.",
		"Posts it; since forge 66g-3 it also mails it":               "Posts it; it also mails it",
		"Kept as it was (a list since forge 26f-2, so it is served)": "Kept as it was (a list, so it is served)",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
		if Find(in) == nil {
			t.Errorf("Find(%q) found nothing", in)
		}
	}
	for _, s := range []string{"minmax(240px,1fr)", "an interval (every: 5m)", "a class (status: 2xx, 3xx, 5xx)", "how far back (1h)"} {
		if got := Clean(s); got != s {
			t.Errorf("Clean(%q) = %q, want it left alone", s, got)
		}
	}
	for _, s := range []string{"Part 1 of 3", "Plan 45 minutes", "every 30m, or 2h", "Parts 1/3", "at most 200k tokens", "2026-12-24"} {
		if got := Find(s); got != nil {
			t.Errorf("Find(%q) = %v, want nothing", s, got)
		}
	}
}
