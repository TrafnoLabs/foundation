package sheet

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Linked is an app's table standing in a sheet (forge 80b-1): the file says
// which and where, never what it holds. The browser's side is
// frontend/common/src/sheets/linked.ts.
type Linked struct {
	ID     string // of its entry, which its rows' ids begin with
	Table  string // its kind, a sheets.Table's id
	Name   string // as formulas call it
	Params json.RawMessage
	Cols   map[string]string // the sheet's column of each of the table's
}

var linkedID = regexp.MustCompile(`^[A-Za-z0-9]+$`)

// Linked are the tables of apps' that stand in s, in the order of their ids.
func (s Sheet) Linked() []Linked {
	var out []Linked
	for id, raw := range s.Extras {
		if !linkedID.MatchString(id) {
			continue
		}
		var e struct {
			Table  string            `json:"table"`
			Name   string            `json:"name"`
			Params json.RawMessage   `json:"params"`
			Cols   map[string]string `json:"cols"`
		}
		if json.Unmarshal(raw, &e) != nil || e.Table == "" || e.Name == "" {
			continue
		}
		l := Linked{ID: id, Table: e.Table, Name: e.Name, Params: e.Params, Cols: map[string]string{}}
		for k, v := range e.Cols {
			l.Cols[k] = v
		}
		var more map[string]string
		if json.Unmarshal(s.Extras[id+"/cols"], &more) == nil {
			for k, v := range more {
				l.Cols[k] = v
			}
		}
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b Linked) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// Head is the id in a table of the row of its columns' names.
const Head = "_head"

// Lane is the id in the sheet of a table's row.
func (l Linked) Lane(id string) string {
	plain := l.ID + "-" + id
	if len(plain) <= 40 {
		return plain
	}
	a, b := uint32(0x811c9dc5), uint32(0xc9dc5118)
	for i := range len(id) {
		a = (a ^ uint32(id[i])) * 0x01000193
		b = (b ^ uint32(id[len(id)-1-i])) * 0x01000193
	}
	return l.ID + "-_" + strconv.FormatUint(uint64(a), 36) + "_" + strconv.FormatUint(uint64(b), 36)
}

// Holds tells whether the cell is the table's.
func (l Linked) Holds(row, col string) bool {
	if !strings.HasPrefix(row, l.ID+"-") {
		return false
	}
	for _, c := range l.Cols {
		if c == col {
			return true
		}
	}
	return false
}

// Proposed is a cell's new content as a tool gives it (forge 80b-3): as
// typed, for the browser to read (sheets/proposals.ts).
type Proposed struct {
	Text   string    `json:"text"`
	From   [2]string `json:"from"` // the column and row of the cell its formula was written for
	Format string    `json:"n,omitempty"`
	By     string    `json:"by"`
	Ask    string    `json:"ask"` // the same for all of one answer
}

// ProposedKey is a cell's proposal among its sheet's extras.
func ProposedKey(col, row string) string { return "~" + col + "." + row }

// Proposals counts the cells of f that have one waiting.
func (f *File) Proposals() int {
	n := 0
	for _, s := range f.Sheets {
		for k := range s.Extras {
			if strings.HasPrefix(k, "~") {
				n++
			}
		}
	}
	return n
}

// Propose puts them in a workbook's file, by sheet and ProposedKey, and
// leaves every cell and everything else of it as it is.
func Propose(raw []byte, version string, cells map[string]map[string]Proposed) ([]byte, error) {
	f, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	if f.Version() != version {
		return nil, ErrMoved
	}
	var file map[string]json.RawMessage
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(file["sheets"], &list); err != nil {
		return nil, err
	}
	for i, s := range f.Sheets {
		if len(cells[s.ID]) == 0 {
			continue
		}
		extras := map[string]any{}
		for k, v := range s.Extras {
			extras[k] = v
		}
		for k, p := range cells[s.ID] {
			extras[k] = p
		}
		if list[i]["extras"], err = json.Marshal(extras); err != nil {
			return nil, err
		}
	}
	if file["sheets"], err = json.Marshal(list); err != nil {
		return nil, err
	}
	return json.Marshal(file)
}

// ErrMoved is why nothing is written by letter and number read before.
var ErrMoved = fmt.Errorf("rows, columns or sheets were put in, moved or taken out since the spreadsheet was read; read it again")
