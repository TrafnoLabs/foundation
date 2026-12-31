package xlsx

import (
	"fmt"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/text/sheet"
)

func book(rows ...[]any) *Book {
	s := Sheet{Name: "Board"}
	for r, row := range rows {
		for c, v := range row {
			if v == nil {
				continue
			}
			look := -1
			if _, date := v.(float64); date {
				look = 0
			}
			s.Cells = append(s.Cells, Cell{Row: r, Col: c, Look: look, Value: v})
		}
	}
	return &Book{Looks: []sheet.Look{{Pattern: "yyyy-mm-dd"}}, Sheets: []Sheet{{Name: "Notes"}, {Name: "Old", Hidden: true, Cells: []Cell{{Value: "x"}}}, s}}
}

// Forge 30p-4: a plain sheet is its table; one in groups, with a title and
// the headings again for each, is one table with the group beside each row.
func TestTable(t *testing.T) {
	for name, c := range map[string]struct {
		in   *Book
		want string
	}{
		"plain":  {book([]any{"Name", "Due"}, []any{"Ada", 46391.0}, nil, []any{"Bob"}), "[[Name Due] [Ada 2027-01-04] [Bob ]] true"},
		"titled": {book([]any{"My sheet"}, nil, []any{"Name", "Due"}, []any{"Ada", "soon"}), "[[Name Due] [Ada soon]] true"},
		"groups": {book([]any{"Launch board"}, []any{"This week"}, []any{"Name", "Status"}, []any{"Page", "Done"}, []any{nil, "sum"}, nil, []any{"Later"}, []any{"Name", "Status"}, []any{"Mail"}),
			"[[Name Status Group] [Page Done This week] [ sum This week] [Mail  Later]] true"},
		"one group":  {book([]any{"Launch board"}, []any{"This week"}, []any{"Name", "Group"}, []any{"Page", "A"}), "[[Name Group Group name] [Page A This week]] true"},
		"one column": {book([]any{"Milk"}, []any{"Eggs"}), "[[Milk] [Eggs]] false"},
		"empty":      {&Book{}, "[] false"},
	} {
		rows, header := c.in.Table()
		if got := fmt.Sprint(rows, header); got != c.want {
			t.Errorf("%s: %s, not %s", name, got, c.want)
		}
	}
}
