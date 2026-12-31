package recordsnodes

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// FormatCSVID is Format CSV's node type id (forge 45e).
const FormatCSVID = "records.formatCsv"

// csvColumn is one column of Format CSV: the value at path (dotted, such as
// answers.email) under the heading title. options name a choice field's
// values, id → name.
type csvColumn struct {
	path, title string
	options     map[string]string
}

// named is a choice, or a list of them, by name; anything else as it is.
func (c csvColumn) named(v any) any {
	switch v := v.(type) {
	case string:
		if n, ok := c.options[v]; ok {
			return n
		}
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = c.named(x)
		}
		return out
	}
	return v
}

// FormatCSV writes rows as CSV text: a header of the columns' titles, then a
// line per row. Cells a spreadsheet would take as a formula (starting with =,
// +, -, @, a tab or a carriage return) are prefixed with ' so opening the
// file runs nothing.
func FormatCSV(rows []any, columns []any, delimiter rune) (string, error) {
	cols := csvColumns(rows, columns)
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	if delimiter != 0 {
		w.Comma = delimiter
	}
	head := make([]string, len(cols))
	for i, c := range cols {
		head[i] = csvSafe(c.title)
	}
	if err := w.Write(head); err != nil {
		return "", err
	}
	for _, r := range rows {
		m, _ := r.(map[string]any)
		line := make([]string, len(cols))
		for i, c := range cols {
			line[i] = csvSafe(csvCell(c.named(lookup(m, c.path))))
		}
		if err := w.Write(line); err != nil {
			return "", err
		}
	}
	w.Flush()
	return b.String(), w.Error()
}

// csvColumns reads the columns given ({id or field, title or name,
// options?}, or a path), else every key of the rows but bookkeeping ones (_…), sorted.
func csvColumns(rows []any, columns []any) []csvColumn {
	var out []csvColumn
	for _, c := range columns {
		switch c := c.(type) {
		case string:
			out = append(out, csvColumn{path: c, title: c})
		case map[string]any:
			path := firstString(c, "id", "field", "path")
			if path == "" {
				continue
			}
			title := firstString(c, "title", "name", "label")
			if title == "" {
				title = path
			}
			col := csvColumn{path: path, title: title}
			if opts, _ := c["options"].([]any); len(opts) > 0 {
				col.options = map[string]string{}
				for _, o := range opts {
					if o, ok := o.(map[string]any); ok {
						if id, name := firstString(o, "id"), firstString(o, "name"); id != "" && name != "" {
							col.options[id] = name
						}
					}
				}
			}
			out = append(out, col)
		}
	}
	if len(columns) > 0 {
		return out
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if m, ok := r.(map[string]any); ok {
			for k := range m {
				if !strings.HasPrefix(k, "_") && !seen[k] {
					seen[k] = true
					out = append(out, csvColumn{path: k, title: k})
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// lookup reads a dotted path in a row: the whole path as a key first, then
// step by step.
func lookup(m map[string]any, path string) any {
	if m == nil {
		return nil
	}
	if v, ok := m[path]; ok {
		return v
	}
	var cur any = m
	for _, p := range strings.Split(path, ".") {
		next, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = next[p]
	}
	return cur
}

// csvCell is a value as one cell: lists joined by "; ", objects as JSON (a
// file or relation by its name or title).
func csvCell(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		if v {
			return "Yes"
		}
		return "No"
	case float64:
		if v == math.Trunc(v) && math.Abs(v) < 1e15 {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int, int64, uint64:
		return fmt.Sprint(v)
	case []any:
		parts := make([]string, len(v))
		for i, x := range v {
			parts[i] = csvCell(x)
		}
		return strings.Join(parts, "; ")
	case map[string]any:
		if s := firstString(v, "name", "_title", "title"); s != "" {
			return s
		}
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

// CSVCell is a value as one cell of a CSV file, in which a spreadsheet runs
// nothing.
func CSVCell(v any) string { return csvSafe(csvCell(v)) }

// plainNumber is a number and nothing else, which no spreadsheet runs.
var plainNumber = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

// csvSafe prefixes a cell a spreadsheet would run as a formula. An amount
// below zero is a number, which a spreadsheet must still add up (forge 55l-2).
func csvSafe(s string) string {
	if s != "" && !plainNumber.MatchString(s) && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// contributeFormatCSV registers Format CSV.
func contributeFormatCSV(reg *extensions.Registry) {
	node(reg, 693, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: FormatCSVID}, Title: "Format CSV",
		Description: "Writes rows (records, or any objects) as CSV text for an export: a header of the columns' titles, then a line per row. Columns are [{id, title}] (id a field or a dotted path such as answers.email) or plain paths, with options [{id, name}] for a choice field whose names are written in place of its ids; without them every key of the rows but _bookkeeping ones, sorted. " +
			"Lists are joined by \"; \", yes/no as Yes and No, a file or related record by its name or title, other objects as JSON. A cell starting with =, +, -, @, a tab or a carriage return is prefixed with ' so a spreadsheet opening the file runs no formula; a plain number such as -12.50 stays one. Give the text to Download to save it.",
		Example:  "Format CSV of the form's submissions with a column per question, then Download it as responses.csv",
		Examples: cognition.ConfigExample(FormatCSVID, `{"delimiter":","}`),
		Tags:     []string{"csv", "export", "spreadsheet", "download", "rows", "columns", "format"},
		Config: json.RawMessage(`{"type":"object","properties":{` +
			`"delimiter":{"type":"string","enum":["",",",";","\t"],"title":"Delimiter","description":"A comma when left empty"}}}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "rows", Name: "Rows", Type: "json", Description: "The rows: records or objects"},
				{ID: "columns", Name: "Columns", Type: "json", Optional: true, Description: "The columns in order: [{id, title, options?}] or paths; every key when empty"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("text", "Text", "string", "The CSV text, with a header line"),
				cognition.DataPin("count", "Count", "number", "How many rows it holds"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Delimiter string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			var d rune
			if c.Delimiter != "" {
				d = rune(c.Delimiter[0])
			}
			rows, _ := plain(in["rows"]).([]any)
			cols, _ := plain(in["columns"]).([]any)
			text, err := FormatCSV(rows, cols, d)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"text": text, "count": len(rows)}, "", nil
		},
	})
}
