// Package sheet reads a workbook's file (<name>.sheet.json, forge 80a-1):
// its cells' last values, and its text for search and for models. It works
// out no formula: whoever last had the workbook open left each formula's
// value beside it. The browser's side, which writes the file and works the
// formulas out, is frontend/common/src/sheets/workbook.ts.
package sheet

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// What a workbook may hold; the browser's limits are the same.
const (
	MaxSheets = 200
	MaxRows   = 100_000
	MaxCols   = 2_000
	MaxCells  = 500_000
)

// Look is how a cell is drawn; Pattern is how its number is shown, as Excel
// writes it.
type Look struct {
	Pattern string `json:"n,omitempty"`
	Bold    bool   `json:"b,omitempty"`
	Italic  bool   `json:"i,omitempty"`
	Under   bool   `json:"u,omitempty"`
	Struck  bool   `json:"s,omitempty"`
	Colour  string `json:"c,omitempty"`
	Fill    string `json:"bg,omitempty"`
	Align   string `json:"al,omitempty"`
	Wrap    bool   `json:"wrap,omitempty"`
	Line    string `json:"line,omitempty"`
}

// Cell is a number, a text or a truth, or a formula with what it last came
// to.
type Cell struct {
	Value   any    // float64, string, bool, or nil
	Formula string // as kept: its names are ids in braces
	Error   string // #REF! and the like, in place of a value
	Lent    bool   // reads an app's table: its value is not kept here
}

// cellJSON is a formula as the file has it.
type cellJSON struct {
	F    string `json:"f"`
	V    any    `json:"v,omitempty"`
	E    string `json:"e,omitempty"`
	Lent bool   `json:"lent,omitempty"`
}

func (c *Cell) UnmarshalJSON(raw []byte) error {
	if raw = bytes.TrimSpace(raw); len(raw) > 0 && raw[0] == '{' {
		var f cellJSON
		if err := json.Unmarshal(raw, &f); err != nil {
			return err
		}
		if f.F == "" {
			return errors.New("a cell is neither a value nor a formula")
		}
		*c = Cell{Value: f.V, Formula: f.F, Error: f.E, Lent: f.Lent}
	} else if err := json.Unmarshal(raw, &c.Value); err != nil {
		return err
	}
	switch c.Value.(type) {
	case nil:
		if c.Formula == "" {
			return errors.New("a cell holds nothing")
		}
	case float64, string, bool:
	default:
		return errors.New("a cell holds what no cell can")
	}
	return nil
}

func (c Cell) MarshalJSON() ([]byte, error) {
	if c.Formula == "" {
		return json.Marshal(c.Value)
	}
	return json.Marshal(cellJSON{F: c.Formula, V: c.Value, E: c.Error, Lent: c.Lent})
}

// Lane is a row's height or a column's width, and its look.
type Lane struct {
	Size   float64 `json:"size,omitempty"`
	Hidden bool    `json:"hidden,omitempty"`
	Look   *int    `json:"look,omitempty"`
}

// Lanes are a sheet's rows and columns that are not as usual, by id.
type Lanes struct {
	Rows map[string]Lane `json:"rows,omitempty"`
	Cols map[string]Lane `json:"cols,omitempty"`
}

// IDs are rows and columns.
type IDs struct {
	Rows []string `json:"rows,omitempty"`
	Cols []string `json:"cols,omitempty"`
}

// Freeze is how many rows and columns stay in view.
type Freeze struct {
	Rows int `json:"rows,omitempty"`
	Cols int `json:"cols,omitempty"`
}

// Sheet is one sheet. Its cells are by row, then column, under ids that
// never change; Cols and Rows give their order.
type Sheet struct {
	ID        string                     `json:"id"`
	Name      string                     `json:"name"`
	Freeze    *Freeze                    `json:"freeze,omitempty"`
	Cols      []string                   `json:"cols"`
	Rows      []string                   `json:"rows"`
	Gone      *IDs                       `json:"gone,omitempty"` // of those, the ones taken out that a formula still names
	Lanes     *Lanes                     `json:"lanes,omitempty"`
	Cells     map[string]map[string]Cell `json:"cells"`
	CellLooks map[string]map[string]int  `json:"cellLooks,omitempty"`
	Extras    map[string]json.RawMessage `json:"extras,omitempty"` // linked tables and charts
}

// File is a workbook.
type File struct {
	Format int     `json:"format"`
	Sheets []Sheet `json:"sheets"`
	Looks  []Look  `json:"looks,omitempty"`
}

var idOK = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// Parse reads a workbook's file and refuses one the browser would not open.
func Parse(raw []byte) (*File, error) {
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("this is no spreadsheet: %w", err)
	}
	if f.Format != 1 || len(f.Sheets) == 0 {
		return nil, errors.New("this is no spreadsheet: a spreadsheet is {format: 1, sheets: […]}")
	}
	if len(f.Sheets) > MaxSheets {
		return nil, fmt.Errorf("the spreadsheet has %d sheets, more than the %d allowed", len(f.Sheets), MaxSheets)
	}
	seen := map[string]bool{}
	cells := 0
	for _, s := range f.Sheets {
		if !idOK.MatchString(s.ID) || seen[s.ID] {
			return nil, fmt.Errorf("the sheet %q has no id of its own", s.Name)
		}
		seen[s.ID] = true
		gone := s.gone()
		for _, k := range []struct {
			what string
			ids  []string
			gone int
			max  int
		}{{"rows", s.Rows, len(gone.Rows), MaxRows}, {"columns", s.Cols, len(gone.Cols), MaxCols}} {
			if len(k.ids) <= k.gone {
				return nil, fmt.Errorf("the sheet %q has no %s", s.Name, k.what)
			}
			if len(k.ids) > k.max {
				return nil, fmt.Errorf("the sheet %q has %d %s, more than the %d allowed", s.Name, len(k.ids), k.what, k.max)
			}
			once := make(map[string]bool, len(k.ids))
			for _, id := range k.ids {
				if once[id] || !idOK.MatchString(id) {
					return nil, fmt.Errorf("the sheet %q has %s without an id of their own", s.Name, k.what)
				}
				once[id] = true
			}
		}
		for _, row := range s.Cells {
			cells += len(row)
		}
	}
	if cells > MaxCells {
		return nil, fmt.Errorf("the spreadsheet has %d cells, more than the %d allowed", cells, MaxCells)
	}
	return &f, nil
}

func (s Sheet) gone() IDs {
	if s.Gone == nil {
		return IDs{}
	}
	return *s.Gone
}

// Live are the rows and columns there are, in order.
func (s Sheet) Live() (rows, cols []string) {
	left := func(ids, gone []string) []string {
		if len(gone) == 0 {
			return ids
		}
		out := make([]string, 0, len(ids))
		off := map[string]bool{}
		for _, id := range gone {
			off[id] = true
		}
		for _, id := range ids {
			if !off[id] {
				out = append(out, id)
			}
		}
		return out
	}
	g := s.gone()
	return left(s.Rows, g.Rows), left(s.Cols, g.Cols)
}

// Look is a cell's own look over its row's over its column's, of which only
// the pattern is told apart here.
func (f *File) Look(s Sheet, row, col string) Look {
	at := func(i int) (Look, bool) {
		if i < 0 || i >= len(f.Looks) {
			return Look{}, false
		}
		return f.Looks[i], true
	}
	lane := func(l map[string]Lane, id string) (Look, bool) {
		if v := l[id]; v.Look != nil {
			return at(*v.Look)
		}
		return Look{}, false
	}
	if i, ok := s.CellLooks[row][col]; ok {
		if l, ok := at(i); ok && l.Pattern != "" {
			return l
		}
	}
	if s.Lanes != nil {
		if l, ok := lane(s.Lanes.Rows, row); ok && l.Pattern != "" {
			return l
		}
		if l, ok := lane(s.Lanes.Cols, col); ok && l.Pattern != "" {
			return l
		}
	}
	return Look{}
}

// ColumnName is A for 0, AA for 26.
func ColumnName(i int) string {
	name := ""
	for n := i + 1; n > 0; n = (n - 1) / 26 {
		name = string(rune('A'+(n-1)%26)) + name
	}
	return name
}

// Place is where a line of a workbook's text comes from.
type Place struct {
	Sheet string // its id
	Name  string
	Row   int // from 1; 0 for a line that is no row
}

var quoted = regexp.MustCompile(`"[^"]*"|\\.|\[[^\]]*\]`)

// Text is a value as it is told to a reader who does not see the sheet: a
// date as 2027-01-05, a share as 12%, any other number plainly.
func Text(c Cell, l Look) string {
	switch {
	case c.Lent:
		return ""
	case c.Error != "":
		return c.Error
	}
	switch v := c.Value.(type) {
	case string:
		return v
	case bool:
		return strings.ToUpper(strconv.FormatBool(v))
	case float64:
		p := strings.ToLower(quoted.ReplaceAllString(l.Pattern, ""))
		switch {
		case strings.Contains(p, "%"):
			return number(v*100) + "%"
		case strings.Contains(p, "yy") || strings.Contains(p, "d"):
			if v >= 0 && v < 2_958_466 {
				t := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(v)).Add(time.Duration(math.Round((v-math.Floor(v))*86400)) * time.Second)
				if v == math.Floor(v) {
					return t.Format(time.DateOnly)
				}
				return t.Format("2006-01-02 15:04")
			}
		}
		return number(v)
	}
	return ""
}

func number(v float64) string {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 15, 64), 64)
	return strconv.FormatFloat(r, 'f', -1, 64)
}

var oneLine = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "|", `\|`)

// Markdown is the workbook's text, a table for each sheet with the columns'
// letters over it and each row's number before it, and where each of its
// lines comes from. A cell that reads an app's table is left empty.
func (f *File) Markdown() (string, []Place) {
	var b strings.Builder
	var places []Place
	line := func(p Place, text string) {
		b.WriteString(text)
		b.WriteByte('\n')
		places = append(places, p)
	}
	for _, s := range f.Sheets {
		rows, cols := s.Live()
		if len(places) > 0 {
			line(Place{}, "")
		}
		here := Place{Sheet: s.ID, Name: s.Name}
		line(here, "## "+oneLine.Replace(s.Name))
		last := -1
		texts := map[string][]string{}
		for _, row := range rows {
			cells := s.Cells[row]
			if len(cells) == 0 {
				continue
			}
			t := make([]string, len(cols))
			some := false
			for i, col := range cols {
				if c, ok := cells[col]; ok {
					if t[i] = strings.TrimSpace(oneLine.Replace(Text(c, f.Look(s, row, col)))); t[i] != "" {
						some = true
						last = max(last, i)
					}
				}
			}
			if some {
				texts[row] = t
			}
		}
		if last < 0 {
			continue
		}
		head, rule := "|  |", "|---|"
		for i := 0; i <= last; i++ {
			head += " " + ColumnName(i) + " |"
			rule += "---|"
		}
		line(here, "")
		line(here, head)
		line(here, rule)
		for i, row := range rows {
			if t := texts[row]; t != nil {
				line(Place{Sheet: s.ID, Name: s.Name, Row: i + 1}, "| "+strconv.Itoa(i+1)+" | "+strings.Join(t[:last+1], " | ")+" |")
			}
		}
	}
	return b.String(), places
}

// Empty is a new workbook with one sheet.
func Empty(id string) []byte {
	ids := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = strconv.Itoa(i + 1)
		}
		return out
	}
	raw, _ := json.Marshal(File{Format: 1, Sheets: []Sheet{{ID: id, Name: "Sheet1", Cols: ids(26), Rows: ids(200), Cells: map[string]map[string]Cell{}}}})
	return raw
}
