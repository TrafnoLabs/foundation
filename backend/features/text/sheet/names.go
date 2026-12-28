package sheet

import (
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Cells as people name them (forge 80b-3): a kept formula names rows and
// columns by ids in braces ({c.r}, {s!c.r:c.r}, {c:c}, {.r:.r}, {#x|col|row}),
// and is told with the letters and numbers it has now. The browser's side is
// frontend/common/src/sheets/formula.ts.

// Version tells in short which rows and columns stand where, so that what
// was read by letter and number is not written to another cell. The
// browser's is versionOf in sheets/proposals.ts.
func (f *File) Version() string {
	h := fnv.New32a()
	add := func(s string) { _, _ = h.Write([]byte(s + "\n")) }
	for _, s := range f.Sheets {
		rows, cols := s.Live()
		add("#" + s.ID)
		for _, id := range cols {
			add(id)
		}
		add("|")
		for _, id := range rows {
			add(id)
		}
	}
	return fmt.Sprintf("%08x", h.Sum32())
}

// lanes are a sheet's rows or columns by id.
type lanes struct {
	at   map[string]int // of those there are, where it stands
	all  map[string]int // of all, where it stood
	live []int          // where each there is stood
}

func lanesOf(all, live []string) lanes {
	l := lanes{at: make(map[string]int, len(live)), all: make(map[string]int, len(all))}
	for i, id := range live {
		l.at[id] = i
	}
	for i, id := range all {
		l.all[id] = i
		if _, ok := l.at[id]; ok {
			l.live = append(l.live, i)
		}
	}
	return l
}

// reach is a block's first and last as they stand; one taken out ends it at
// the nearest there is within it.
func (l lanes) reach(from, to string) (a, b int, ok bool) {
	if from == "" || to == "" {
		return 0, len(l.live) - 1, len(l.live) > 0
	}
	x, okX := l.all[from]
	y, okY := l.all[to]
	if !okX || !okY {
		return 0, 0, false
	}
	if x > y {
		x, y = y, x
	}
	a, _ = slices.BinarySearch(l.live, x)
	b, found := slices.BinarySearch(l.live, y)
	if !found {
		b--
	}
	return a, b, a <= b
}

// Names tells what a workbook's formulas say in the names of now.
type Names struct {
	sheets map[string]named
}

type named struct {
	name       string
	rows, cols lanes
	tables     map[string]string // linked tables' names by their entry
}

// Names reads f once for all its formulas.
func (f *File) Names() Names {
	n := Names{sheets: map[string]named{}}
	for _, s := range f.Sheets {
		rows, cols := s.Live()
		t := map[string]string{}
		for _, l := range s.Linked() {
			t[l.ID] = l.Name
		}
		n.sheets[s.ID] = named{name: s.Name, rows: lanesOf(s.Rows, rows), cols: lanesOf(s.Cols, cols), tables: t}
	}
	return n
}

const idPart = `[A-Za-z0-9_-]+`

var (
	// texts are passed over, since one may hold a brace
	keptOrText = regexp.MustCompile(`"(?:[^"]|"")*"|\{[^{}"]*\}`)
	keptRef    = regexp.MustCompile(`^\{(?:(` + idPart + `)!)?(\$?)(` + idPart + `)?(?:\.(\$?)(` + idPart + `))?(:(\$?)(` + idPart + `)?(?:\.(\$?)(` + idPart + `))?)?\}$`)
	keptTable  = regexp.MustCompile(`^\{#(` + idPart + `)(?:\|(` + idPart + `)?)?(?:\|(` + idPart + `))?\}$`)
	plainName  = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_]*$`)
	likeACell  = regexp.MustCompile(`(?i)^([A-Z]{1,3}\d+|r\d*c?\d*|c\d*|true|false)$`)
)

// SheetPrefix is how a sheet's name is written before the ! of a formula.
func SheetPrefix(name string) string {
	if plainName.MatchString(name) && !likeACell.MatchString(name) {
		return name + "!"
	}
	return "'" + strings.ReplaceAll(name, "'", "''") + "'!"
}

// Formula is a kept formula of the sheet own as a person would type it.
func (n Names) Formula(kept, own string) string {
	return "=" + n.rewrite(kept, own, func(fixed bool, i int, col bool) string {
		mark := ""
		if fixed {
			mark = "$"
		}
		if col {
			return mark + ColumnName(i)
		}
		return mark + strconv.Itoa(i+1)
	})
}

// Alike is the same for two cells of the sheet own when one's formula is the
// other's copied there.
func (n Names) Alike(kept, own string, col, row int) string {
	return n.rewrite(kept, own, func(fixed bool, i int, isCol bool) string {
		what, from := "R", row
		if isCol {
			what, from = "C", col
		}
		if fixed {
			return what + strconv.Itoa(i)
		}
		return what + "[" + strconv.Itoa(i-from) + "]"
	})
}

func (n Names) rewrite(kept, own string, lane func(fixed bool, i int, col bool) string) string {
	return keptOrText.ReplaceAllStringFunc(kept, func(t string) string {
		if t[0] == '"' {
			return t
		}
		if m := keptTable.FindStringSubmatch(t); m != nil {
			for _, s := range n.sheets {
				if name, ok := s.tables[m[1]]; ok {
					if inside := strings.Trim(m[3]+", "+m[2], ", "); inside != "" {
						return name + "[" + inside + "]"
					}
					return name + "[]"
				}
			}
			return "#REF!"
		}
		m := keptRef.FindStringSubmatch(t)
		if m == nil {
			return "#REF!"
		}
		prefix, on := "", own
		if m[1] != "" {
			on = m[1]
		}
		s, ok := n.sheets[on]
		if !ok {
			return "#REF!"
		}
		if m[1] != "" {
			prefix = SheetPrefix(s.name)
		}
		if m[6] == "" {
			x, okX := s.cols.at[m[3]]
			y, okY := s.rows.at[m[5]]
			if !okX || !okY {
				return "#REF!"
			}
			return prefix + lane(m[2] != "", x, true) + lane(m[4] != "", y, false)
		}
		x0, x1, okX := s.cols.reach(m[3], m[8])
		y0, y1, okY := s.rows.reach(m[5], m[10])
		if !okX || !okY || m[3] == "" && m[5] == "" {
			return "#REF!"
		}
		from, to := "", ""
		if m[3] != "" {
			from, to = lane(m[2] != "", x0, true), lane(m[7] != "", x1, true)
		}
		if m[5] != "" {
			from += lane(m[4] != "", y0, false)
			to += lane(m[9] != "", y1, false)
		}
		return prefix + from + ":" + to
	})
}

// Block is a run of cells of one sheet, counted from 0.
type Block struct {
	Sheet                  *Sheet
	Col0, Row0, Col1, Row1 int
}

var blockName = regexp.MustCompile(`^\$?([A-Za-z]{1,3})?\$?([1-9]\d{0,6})?(?::\$?([A-Za-z]{1,3})?\$?([1-9]\d{0,6})?)?$`)

// Block reads a name such as B2, B2:D9, B:B, 3:5 or 'My year'!B2 (the first
// sheet, when none is named).
func (f *File) Block(name string) (Block, error) {
	name = strings.TrimSpace(name)
	s := &f.Sheets[0]
	if i := strings.LastIndex(name, "!"); i >= 0 {
		on := strings.TrimSpace(name[:i])
		if len(on) > 1 && on[0] == '\'' && on[len(on)-1] == '\'' {
			on = strings.ReplaceAll(on[1:len(on)-1], "''", "'")
		}
		at := slices.IndexFunc(f.Sheets, func(s Sheet) bool { return strings.EqualFold(s.Name, on) })
		if at < 0 {
			names := make([]string, len(f.Sheets))
			for i, s := range f.Sheets {
				names[i] = s.Name
			}
			return Block{}, fmt.Errorf("there is no sheet %q; there are %s", on, strings.Join(names, ", "))
		}
		s, name = &f.Sheets[at], strings.TrimSpace(name[i+1:])
	}
	rows, cols := s.Live()
	m := blockName.FindStringSubmatch(name)
	ranged := strings.Contains(name, ":")
	if m == nil || !ranged && (m[1] == "" || m[2] == "") || ranged && ((m[1] == "") != (m[3] == "") || (m[2] == "") != (m[4] == "") || m[1] == "" && m[2] == "") {
		return Block{}, fmt.Errorf("%q names no cells: name them as B2, B2:D9, B:B or 'My sheet'!B2", name)
	}
	if !ranged {
		m[3], m[4] = m[1], m[2]
	}
	b := Block{Sheet: s, Col1: len(cols) - 1, Row1: len(rows) - 1}
	if m[1] != "" {
		b.Col0, b.Col1 = order(columnIndex(m[1]), columnIndex(m[3]))
	}
	if m[2] != "" {
		x, _ := strconv.Atoi(m[2])
		y, _ := strconv.Atoi(m[4])
		b.Row0, b.Row1 = order(x-1, y-1)
	}
	if b.Col1 >= len(cols) || b.Row1 >= len(rows) {
		return Block{}, fmt.Errorf("%s is past the end of the sheet %q, which goes to %s%d", name, s.Name, ColumnName(len(cols)-1), len(rows))
	}
	return b, nil
}

func order(a, b int) (int, int) { return min(a, b), max(a, b) }

func columnIndex(name string) int {
	n := 0
	for _, c := range strings.ToUpper(name) {
		n = n*26 + int(c-'A') + 1
	}
	return n - 1
}

// CellName is B2 for 1, 1.
func CellName(col, row int) string { return ColumnName(col) + strconv.Itoa(row+1) }

// BlockName is B2:B9, or B2 for one cell.
func BlockName(col0, row0, col1, row1 int) string {
	if col0 == col1 && row0 == row1 {
		return CellName(col0, row0)
	}
	return CellName(col0, row0) + ":" + CellName(col1, row1)
}
