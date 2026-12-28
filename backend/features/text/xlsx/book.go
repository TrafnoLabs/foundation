// Package xlsx reads and writes Excel files (.xlsx; forge 80a-4). What it
// gives and takes is a Book, whose cells and formulas are named as Excel
// names them (A1): the browser, which knows what formulas mean, makes a
// workbook of one and one of a workbook (frontend/common/src/sheets/book.ts).
//
// A file comes from a stranger, so a server reads one, and writes one, only
// in a child process with limits (child.go).
package xlsx

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/SgtFlame/foundation/backend/features/text/sheet"
)

// Limits on a file.
const (
	// MaxBytes is the largest .xlsx read.
	MaxBytes = 10 << 20
	// MaxUnzipped is what one may unpack to.
	MaxUnzipped = 160 << 20
	// MaxBook is the largest Book taken to be written, as JSON.
	MaxBook = 48 << 20
	// maxPlaces is how many cells one Left names.
	maxPlaces = 20
)

// ErrTooLarge is a file over MaxBytes.
var ErrTooLarge = errors.New("this file is larger than the 10 MB that can be read")

// Book is a workbook as Excel tells it.
type Book struct {
	Sheets []Sheet      `json:"sheets"`
	Looks  []sheet.Look `json:"looks,omitempty"`
	// Names are the workbook's own names for places (Rent for Costs!$B$2)
	Names []Name `json:"names,omitempty"`
	// From1904 is a workbook whose days count from 1904, as old Macs did
	From1904 bool `json:"from1904,omitempty"`
	// Left is what there was in the file that a Book does not hold
	Left []Left `json:"left,omitempty"`
}

// Sheet is one sheet of a Book. Rows and columns count from 0.
type Sheet struct {
	Name       string `json:"name"`
	Hidden     bool   `json:"hidden,omitempty"`
	FreezeRows int    `json:"freezeRows,omitempty"`
	FreezeCols int    `json:"freezeCols,omitempty"`
	Rows       []Lane `json:"rows,omitempty"`
	Cols       []Lane `json:"cols,omitempty"`
	Cells      []Cell `json:"cells"`
}

// Lane is a run of rows or columns that are not as usual.
type Lane struct {
	From   int     `json:"from"`
	To     int     `json:"to"` // the last one
	Size   float64 `json:"size,omitempty"`
	Hidden bool    `json:"hidden,omitempty"`
	Look   *int    `json:"look,omitempty"`
}

// Cell is written [row, column, look or -1, value, formula], shorter where
// there is no formula or no value. An error is {"e": "#N/A"}.
type Cell struct {
	Row, Col int
	Look     int // in the Book's looks; -1 for none
	Value    any // float64, string, bool, or nil
	Error    string
	Formula  string // as Excel writes it, without the =
}

type cellError struct {
	E string `json:"e"`
}

func (c Cell) MarshalJSON() ([]byte, error) {
	out := []any{c.Row, c.Col, c.Look}
	var v any = c.Value
	if c.Error != "" {
		v = cellError{c.Error}
	}
	if v != nil || c.Formula != "" {
		out = append(out, v)
	}
	if c.Formula != "" {
		out = append(out, c.Formula)
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	err := e.Encode(out)
	return bytes.TrimSpace(b.Bytes()), err
}

func (c *Cell) UnmarshalJSON(raw []byte) error {
	var parts []json.RawMessage
	if err := json.Unmarshal(raw, &parts); err != nil {
		return err
	}
	if len(parts) < 3 || len(parts) > 5 {
		return errors.New("a cell is [row, column, look, value, formula]")
	}
	*c = Cell{}
	for i, to := range []*int{&c.Row, &c.Col, &c.Look} {
		if err := json.Unmarshal(parts[i], to); err != nil {
			return err
		}
	}
	if len(parts) > 3 {
		if v := bytes.TrimSpace(parts[3]); len(v) > 0 && v[0] == '{' {
			var e cellError
			if err := json.Unmarshal(v, &e); err != nil {
				return err
			}
			c.Error = e.E
		} else if err := json.Unmarshal(v, &c.Value); err != nil {
			return err
		}
		switch c.Value.(type) {
		case nil, float64, string, bool:
		default:
			return errors.New("a cell holds what no cell can")
		}
	}
	if len(parts) > 4 {
		return json.Unmarshal(parts[4], &c.Formula)
	}
	return nil
}

// Name is a name for a place or a value.
type Name struct {
	Name  string `json:"name"`
	Means string `json:"means"`           // Costs!$B$2
	Sheet string `json:"sheet,omitempty"` // the one sheet it is known on
}

// What a file held that a Book does not (Left.What).
const (
	LeftMacros     = "macros"
	LeftChart      = "chart"
	LeftPicture    = "picture"
	LeftPivot      = "pivot" // its figures came
	LeftMerged     = "merged"
	LeftNote       = "note"
	LeftRule       = "rule"   // colours by a rule
	LeftChoice     = "choice" // what may be typed in a cell
	LeftChartSheet = "chartSheet"
	LeftLocked     = "locked" // it was protected, and is not here
)

// Left is one thing that did not come through, and where it was.
type Left struct {
	What  string   `json:"what"`
	Sheet string   `json:"sheet,omitempty"`
	Cells []string `json:"cells,omitempty"` // the first of them, or their blocks
	Count int      `json:"count,omitempty"`
}
