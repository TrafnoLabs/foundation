package xlsx

import (
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/text/sheet"
)

// maxTableCols is how many columns of a sheet a table takes.
const maxTableCols = 500

// Table is the first sheet that is not hidden and holds something, as a
// table of what its cells say, for an import that reads rows (forge 30p-4):
// blank rows are left out, and so are the lines above the headings, such as
// a title, the headings being the first row with more than one cell. A sheet
// in groups, each under its own name and with the headings again, as boards
// are exported from project tools, is one table, with the group's name in a
// column Group. Header tells whether headings were found.
func (b *Book) Table() (rows [][]string, header bool) {
	for _, s := range b.Sheets {
		if s.Hidden {
			continue
		}
		if rows = s.lines(b.Looks); len(rows) > 0 {
			break
		}
	}
	head := slices.IndexFunc(rows, func(r []string) bool { return filled(r) > 1 })
	if head < 0 {
		return rows, false
	}
	same := func(r []string) bool { return slices.Equal(r, rows[head]) }
	group, grouped := "", false
	// Two lines over the headings are the sheet's title and its first group
	if again := slices.ContainsFunc(rows[head+1:], same); head > 0 && (again || head > 1) {
		group, grouped = first(rows[head-1]), true
	}
	out := [][]string{rows[head]}
	groups := []string{""}
	for i := head + 1; i < len(rows); i++ {
		r := rows[i]
		if same(r) {
			continue
		}
		if filled(r) == 1 && i+1 < len(rows) && same(rows[i+1]) {
			group, grouped = first(r), true
			continue
		}
		out, groups = append(out, r), append(groups, group)
	}
	if grouped {
		name := "Group"
		for slices.Contains(out[0], name) {
			name += " name"
		}
		groups[0] = name
		for i := range out {
			out[i] = append(slices.Clone(out[i]), groups[i])
		}
	}
	return out, true
}

// lines are the sheet's rows that hold something, each as wide as the widest.
func (s Sheet) lines(looks []sheet.Look) [][]string {
	at := map[int][]string{}
	width := 0
	var order []int
	for _, c := range s.Cells {
		if c.Col >= maxTableCols {
			continue
		}
		l := sheet.Look{}
		if c.Look >= 0 && c.Look < len(looks) {
			l = looks[c.Look]
		}
		text := strings.TrimSpace(sheet.Text(sheet.Cell{Value: c.Value, Error: c.Error}, l))
		if text == "" {
			continue
		}
		r, ok := at[c.Row]
		if !ok {
			order = append(order, c.Row)
		}
		for len(r) <= c.Col {
			r = append(r, "")
		}
		r[c.Col] = text
		at[c.Row] = r
		width = max(width, len(r))
	}
	slices.Sort(order)
	out := make([][]string, len(order))
	for i, n := range order {
		out[i] = append(at[n], make([]string, width-len(at[n]))...)
	}
	return out
}

func filled(r []string) int {
	n := 0
	for _, v := range r {
		if v != "" {
			n++
		}
	}
	return n
}

func first(r []string) string {
	for _, v := range r {
		if v != "" {
			return v
		}
	}
	return ""
}
