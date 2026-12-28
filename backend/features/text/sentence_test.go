package text

import (
	"strings"
	"testing"
)

// A sentence is said another way and put back, whatever it was, and one that
// somebody else changed is left alone.
func TestReword(t *testing.T) {
	board := "# Cards\n\n## Priority\n\n- A card shows its due date.\n- A card shows its priority.\n- A card is grey. It has a border.\n\n## Order\n\nLate ones come first.\n\n1. By date.\n2. By name.\n"
	priority := []string{"Cards", "Priority"}
	for _, c := range []struct {
		name string
		w    Rewording
		want string // the piece of the text that says so; "" when it is not found
	}{
		{"changed", Rewording{HeadingPath: priority, Before: "A card shows its priority.", After: "A card shows a priority only when it has one."}, "due date.\n- A card shows a priority only when it has one.\n- A card is"},
		{"removed with its line", Rewording{HeadingPath: priority, Before: "A card shows its priority."}, "due date.\n- A card is grey."},
		{"removed from a line", Rewording{HeadingPath: priority, Before: "A card is grey."}, "- It has a border.\n"},
		{"the last of a line", Rewording{HeadingPath: priority, Before: "It has a border."}, "- A card is grey.\n"},
		{"numbered", Rewording{HeadingPath: []string{"Cards", "Order"}, Before: "By name."}, "1. By date.\n"},
		{"added to a list", Rewording{HeadingPath: priority, After: "A card says who it waits for."}, "border.\n- A card says who it waits for.\n\n## Order"},
		{"added at the end", Rewording{After: "Done ones leave."}, "2. By name.\n\nDone ones leave.\n"},
		{"changed meanwhile", Rewording{HeadingPath: priority, Before: "A card shows the priority."}, ""},
		{"no such section", Rewording{HeadingPath: []string{"Cards", "Colour"}, After: "Blue."}, ""},
		{"nothing said", Rewording{}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := Reword(board, c.w)
			if r.Found != (c.want != "") {
				t.Fatalf("found %v: %+v", r.Found, r)
			}
			if !r.Found {
				if r.Text != board {
					t.Fatal("the text changed")
				}
				return
			}
			if !strings.Contains(r.Text, c.want) {
				t.Fatalf("got\n%s", r.Text)
			}
			if back := Reword(r.Text, r.Undo); !back.Found || back.Text != board {
				t.Fatalf("taken back:\n%s", back.Text)
			}
		})
	}
	// Under its own headings where it stands twice, in characters rather than bytes
	twice := "# Añadir\n\n- Sí.\n\n# Quitar\n\n- Sí.\n"
	if r := Reword(twice, Rewording{HeadingPath: []string{"Quitar"}, Before: "Sí.", After: "No."}); r.Text != "# Añadir\n\n- Sí.\n\n# Quitar\n\n- No.\n" {
		t.Fatalf("got\n%s", r.Text)
	}
}
