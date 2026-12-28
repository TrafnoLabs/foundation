package updates

import (
	"slices"
	"testing"
)

// Changes that share a clash are decided about as one, also those that
// share it only through another; one alone stays alone.
func TestClashesNameEveryChangeBoundUp(t *testing.T) {
	mine := []Mine{{ID: "card"}, {ID: "order"}, {ID: "labels"}, {ID: "alone"}, {ID: "untouched"}}
	clashes := []Clash{
		{Path: "a", Changes: []string{"card", "order"}},
		{Path: "b", Changes: []string{"order", "labels"}},
		{Path: "c", Changes: []string{"alone"}},
		{Path: "d", Changes: []string{}},
	}
	together(clashes, mine)
	for i, want := range []struct {
		change  string
		changes []string
	}{
		{"labels", []string{"card", "order", "labels"}},
		{"labels", []string{"card", "order", "labels"}},
		{"alone", []string{"alone"}},
		{"", []string{}},
	} {
		if c := clashes[i]; c.Change != want.change || !slices.Equal(c.Changes, want.changes) {
			t.Errorf("%s: %q of %v, want %q of %v", c.Path, c.Change, c.Changes, want.change, want.changes)
		}
	}
}
