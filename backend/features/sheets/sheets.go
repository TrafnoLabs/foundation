// Package sheets lets an app's records stand in a spreadsheet as a table
// (forge 80b-1, documentation/Sheets.md › Linked tables). The app names a
// Table: a live query that answers with Data, read as the person who has the
// sheet open, and a command that takes a Write, what one gesture typed, put
// in and took out. The browser draws it and keeps it in its place
// (frontend/common/src/sheets/linked.ts, whose types these mirror), and no
// value of it is ever in the workbook, its file or its room.
package sheets

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/decimal"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

const source = "sheets"

// Query lists the tables there are for the caller's tenant.
const Query = "sheets.tables"

// Tables is where an app registers the tables it gives.
var Tables = extensions.NewPoint[Table]("sheets.table", "Tables of an app's records that can stand in a spreadsheet: the live query they are read with and the command that takes what is typed in them")

// Table is one kind of table an app gives; which of the app's things it
// shows (a budget, a project) is in the params a sheet keeps with it.
type Table struct {
	extensions.Descriptor
	Title       string
	Description string
	// Query answers with Data for the params, or with null when there is no
	// such thing. What it gives must be the same for everyone who may read
	// it: a sheet's formulas are worked out from it in each browser.
	Query string
	// Command takes the params with a Write beside them, all of it or
	// nothing, and names what it refuses with ChangePath and the like. A
	// table without one is only read.
	Command string
	// Choices is a query without params that gives Choices: what a person
	// may put in a sheet. A table without one is put in by its app.
	Choices string
	// ForModel gives Data for a table's params to an AI model that reads the
	// spreadsheet for the caller (forge 80b-3), or an error whose words tell
	// a person why not. Without it no model is given anything of the table,
	// so an app says yes here, and only where its own switch does. It checks
	// what the caller may read, as the Query does.
	ForModel func(args features.ServiceArgs, params json.RawMessage) (*Data, error) `json:"-"`
	// App is the application it belongs to; tenants without it are not
	// offered it.
	App string
}

// The kinds of a row; a line when empty.
const (
	Line  = "line"
	Total = "total"
	New   = "new" // what is typed in it is a new line
)

// The kinds of a cell; plain when empty.
const (
	Typed   = "typed"   // somebody typed it
	Worked  = "worked"  // the app worked it out
	Changed = "changed" // worked out, and typed over: Base is what it goes back to
	Fixed   = "fixed"   // cannot be typed in, though its column can
)

// Data is what a table's query answers. Ids are of letters, digits, - and
// _, at most 80 long; a value is a string, number, bool or nil, an exact
// number such as money as text, a date as 2027-01-31.
type Data struct {
	Title    string   `json:"title,omitempty"`
	Columns  []Column `json:"columns"`
	Rows     []Row    `json:"rows"`
	Removes  bool     `json:"removes,omitempty"`  // lines may be taken out in a sheet
	Restores bool     `json:"restores,omitempty"` // and one taken out brought back by its id
}

// Column is one of a table's columns.
type Column struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type,omitempty"`   // text, number, date or bool; what is typed is read as one
	Format   string `json:"format,omitempty"` // how it is shown, as a sheet's own: #,##0.00
	Editable bool   `json:"editable,omitempty"`
	Width    int    `json:"width,omitempty"` // in pixels, when it is put in
}

// Row is one line of a table.
type Row struct {
	ID    string          `json:"id"`
	Name  string          `json:"name,omitempty"` // for formulas, when its first cell is not it
	Kind  string          `json:"kind,omitempty"`
	Needs []string        `json:"needs,omitempty"` // of a new row: the columns typed in before it is sent
	Cells map[string]Cell `json:"cells"`
}

// Cell is one value of a table.
type Cell struct {
	V    any    `json:"v"`
	K    string `json:"k,omitempty"`
	Base any    `json:"base,omitempty"`
	Note string `json:"note,omitempty"`
}

// Write is what one gesture did to a table. Embed it in a command's
// arguments, beside the table's params, with WriteSchema in its schema.
type Write struct {
	Changes []Change `json:"changes,omitempty"`
	Add     []Add    `json:"add,omitempty"`
	Remove  []string `json:"remove,omitempty"`  // rows' ids
	Restore []string `json:"restore,omitempty"` // of rows taken out before
}

// Change is what was typed in a cell: Value nil empties it, or puts a
// changed one back to what is worked out. Seen is what stood there; refuse
// the change when Same says that something else does now.
type Change struct {
	Row    string `json:"row"`
	Column string `json:"column"`
	Value  any    `json:"value"`
	Seen   any    `json:"seen"`
}

// Add is a new line, to have Key as its id, typed in the new row Row.
type Add struct {
	Key   string         `json:"key"`
	Row   string         `json:"row"`
	Cells map[string]any `json:"cells"`
}

// WriteSchema is the JSON Schema of a Write's properties, to put among a
// command's own.
const WriteSchema = `"changes":{"type":"array","maxItems":5000,"description":"Cells typed in: seen is what stood there, and a change over anything else is refused; a null value empties the cell or puts it back to what is worked out","items":{"type":"object","properties":{
    "row":{"type":"string","description":"The line's id"},"column":{"type":"string","description":"The column's id"},
    "value":{"description":"What was typed: text, a number (exact ones as text), true or false, a date as 2027-01-31, or null"},"seen":{"description":"What stood there"}},"required":["row","column","value"]}},
  "add":{"type":"array","maxItems":500,"description":"New lines","items":{"type":"object","properties":{
    "key":{"type":"string","description":"The new line's id"},"row":{"type":"string","description":"The new row it was typed in"},"cells":{"type":"object","description":"Its values by column id"}},"required":["key","cells"]}},
  "remove":{"type":"array","maxItems":500,"description":"Ids of lines to take out","items":{"type":"string"}},
  "restore":{"type":"array","maxItems":500,"description":"Ids of lines taken out before, to bring back","items":{"type":"string"}}`

// ChangePath, AddPath and RemovePath are the paths of a command's problems
// that a sheet shows at the cells they are about.
func ChangePath(i int) string { return fmt.Sprintf("changes.%d", i) }

// AddPath is the path of a new line's problem, or of one of its cells'.
func AddPath(i int, column string) string {
	if column == "" {
		return fmt.Sprintf("add.%d", i)
	}
	return fmt.Sprintf("add.%d.cells.%s", i, column)
}

// RemovePath is the path of the problem with taking a line out.
func RemovePath(i int) string { return fmt.Sprintf("remove.%d", i) }

// Same tells whether two values are one to a person: 1200, "1200" and
// "1200.00" are, and so are nothing and an empty text.
func Same(a, b any) bool {
	a, b = plain(a), plain(b)
	if a == b {
		return true
	}
	if _, is := a.(bool); is {
		return false
	}
	if _, is := b.(bool); is {
		return false
	}
	if a == "" || b == "" {
		return false
	}
	x, err := decimal.Parse(a)
	if err != nil {
		return false
	}
	y, err := decimal.Parse(b)
	return err == nil && x.Cmp(y) == 0
}

func plain(v any) any {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(v)
	case bool:
		return v
	default:
		return fmt.Sprint(v)
	}
}

var idOK = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

// Check tells what a sheet could not draw of d, for the tests of the app
// that gives it.
func (d Data) Check() error {
	columns := map[string]bool{}
	for i, c := range d.Columns {
		switch {
		case !idOK.MatchString(c.ID):
			return fmt.Errorf("columns.%d: the id %q is not of letters, digits, - and _", i, c.ID)
		case columns[c.ID]:
			return fmt.Errorf("columns.%d: the id %q is there twice", i, c.ID)
		case strings.TrimSpace(c.Name) == "":
			return fmt.Errorf("columns.%d: %s has no name", i, c.ID)
		}
		switch c.Type {
		case "", "text", "number", "date", "bool":
		default:
			return fmt.Errorf("columns.%d: %q is no type of a column", i, c.Type)
		}
		columns[c.ID] = true
	}
	if len(columns) == 0 {
		return fmt.Errorf("columns: there are none")
	}
	rows := map[string]bool{}
	for i, r := range d.Rows {
		switch {
		case !idOK.MatchString(r.ID):
			return fmt.Errorf("rows.%d: the id %q is not of letters, digits, - and _", i, r.ID)
		case r.ID == "_head":
			return fmt.Errorf("rows.%d: _head is the row of the names", i)
		case rows[r.ID]:
			return fmt.Errorf("rows.%d: the id %q is there twice", i, r.ID)
		}
		rows[r.ID] = true
		switch r.Kind {
		case "", Line, Total, New:
		default:
			return fmt.Errorf("rows.%d: %q is no kind of a row", i, r.Kind)
		}
		for _, c := range r.Needs {
			if !columns[c] {
				return fmt.Errorf("rows.%d: it needs %q, which is no column", i, c)
			}
		}
		for id, c := range r.Cells {
			if !columns[id] {
				return fmt.Errorf("rows.%d: %q is no column", i, id)
			}
			switch c.K {
			case "", Typed, Worked, Changed, Fixed:
			default:
				return fmt.Errorf("rows.%d.%s: %q is no kind of a cell", i, id, c.K)
			}
			for _, v := range []any{c.V, c.Base} {
				switch v.(type) {
				case nil, string, bool, int, int64, float64, json.Number:
				default:
					return fmt.Errorf("rows.%d.%s: %T is no value of a cell", i, id, v)
				}
			}
		}
	}
	return nil
}

// ForModel gives a table standing in a spreadsheet to a model, for the
// caller, or says why it is not given.
func ForModel(reg *extensions.Registry, args features.ServiceArgs, table string, params json.RawMessage) (*Data, error) {
	for _, t := range Tables.All(reg) {
		if t.ID != table || !authz.HasApp(args.Principal.TenantID, t.App) {
			continue
		}
		if t.ForModel == nil {
			return nil, errors.New("its application does not let AI read it")
		}
		d, err := t.ForModel(args, params)
		if err == nil && d == nil {
			err = errors.New("it is not there any more")
		}
		return d, err
	}
	return nil, errors.New("its application is not installed")
}

// Choices is what a table's Choices query answers.
type Choices struct {
	Tables []Choice `json:"tables"`
}

// Choice is one table a person may put in a sheet.
type Choice struct {
	Name   string          `json:"name"`
	Params json.RawMessage `json:"params"`
}

// Kind is a table as the browser is told of it.
type Kind struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Query       string `json:"query"`
	Command     string `json:"command,omitempty"`
	Choices     string `json:"choices,omitempty"`
}

// Contribute registers the query of the tables there are.
func Contribute(reg *extensions.Registry) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: Query, Source: source}, Title: "Tables for spreadsheets",
		Description: "The kinds of table the tenant's applications can show in a spreadsheet: {tables: [{id, title, description, query, command, choices}]}. query reads one, choices lists which there are, and command takes what is typed in it.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		// It says what applications there are and nothing of what is in
		// them. Without an action: each table's own query decides
		Guests: true,
		Model:  live.ModelMay,
		Run: func(f live.Feed) error {
			// It runs again when what the caller may do changes, which an
			// application put in or taken out does (authz.AppsChanged)
			out := []Kind{}
			for _, t := range Tables.All(reg) {
				if authz.HasApp(f.Args().Principal.TenantID, t.App) {
					out = append(out, Kind{ID: t.ID, Title: t.Title, Description: t.Description, Query: t.Query, Command: t.Command, Choices: t.Choices})
				}
			}
			f.Snapshot(map[string]any{"tables": out}, live.Position{})
			<-f.Context().Done()
			return nil
		},
	})
}
