package statement

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The nodes' type ids.
const (
	ReadID  = "billing.readStatement"
	MatchID = "billing.matchStatement"
	CheckID = "billing.checkStatement"
)

func to[T any](v any) (T, error) {
	var out T
	raw, err := json.Marshal(v)
	if err == nil && string(raw) != "null" {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}

// Contribute registers the nodes. They are pure: a graph gives them the
// file's rows and the records.
func Contribute(reg *extensions.Registry) {
	in := func(id, name, typ, what string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: typ, Optional: true, Description: what}
	}
	node := func(order int, id, title, about, example string, tags []string, pins cognition.Pins, run func(cognition.Values) (cognition.Values, error)) {
		cognition.Nodes.Register(reg, cognition.NodeType{
			Descriptor: extensions.Descriptor{ID: id, Source: "billing", Order: order}, Title: title, Category: "Billing",
			Description: about, Example: example, Tags: append([]string{"billing", "bank", "statement"}, tags...), Pins: pins,
			Run: func(_ *cognition.Exec, v cognition.Values) (cognition.Values, string, error) {
				out, err := run(v)
				return out, "", err
			},
		})
	}
	node(1211, ReadID, "Read bank statement",
		"Reads the rows of a file downloaded from a bank or a card company into statement lines: finds where the lines begin and which columns hold the date, the description and the amount (or takes the map a person chose), reads dates and amounts however they are written, and gives each line an id made from the account, day, amount, description and its place among identical lines that day, so a file read twice, or one that overlaps another, gives the same ids. Money in is above zero, money out below. When the file has a balance that follows from line to line, it also gives what the account held at the end of each whole month. Give it the rows of Parse CSV set to text values and no header row.",
		"Parse CSV as text with no header, then Read bank statement for account 1000 and show its columns and lines before keeping them",
		[]string{"csv", "import", "card"},
		cognition.Pins{In: []cognition.Pin{
			in("columns", "Columns", "json", "Parse CSV's columns, in order"), in("rows", "Rows", "json", "Parse CSV's rows, each value as text"),
			in("account", "Account", "string", "The ledger account the file is of, such as 1000"),
			in("card", "Card", "bool", "Whether it is an account that is owed on, such as a credit card, whose files often write what was spent as above zero"),
			in("map", "Map", "json", "Which columns hold what: {date, description, amount | in, out, sign?, balance?, dates: monthFirst|dayFirst, flip, since?}; guessed when left out"),
		}, Out: []cognition.Pin{cognition.DataPin("file", "File", "json", "{columns: [{name, examples}], map, missing: what the map still needs, unsure: the dates read both ways, lines: [{id, account, date, amount, description, place, balance?}], problems: [{row, why}], early, from, to, in, out, closings: [{month, balance}], opening: what it held before the oldest line, empty when not known}")}},
		func(v cognition.Values) (cognition.Values, error) {
			cols, err := to[[]struct{ Name string }](v["columns"])
			if err != nil {
				return nil, fmt.Errorf("columns: %w", err)
			}
			raw, err := to[[]map[string]any](v["rows"])
			if err != nil {
				return nil, fmt.Errorf("rows: %w", err)
			}
			m, err := to[*Map](v["map"])
			if err != nil {
				return nil, fmt.Errorf("map: %w", err)
			}
			rows := make([][]string, len(raw))
			for i, r := range raw {
				rows[i] = make([]string, len(cols))
				for c, col := range cols {
					if x := r[col.Name]; x != nil {
						rows[i][c] = fmt.Sprint(x)
					}
				}
			}
			account, _ := v["account"].(string)
			card, _ := v["card"].(bool)
			out, err := to[any](Read(account, card, rows, m))
			return cognition.Values{"file": out}, err
		})
	node(1212, MatchID, "Match bank statement",
		"Finds what each open line of a bank statement may be in the books, by the exact amount and without a model: an entry not matched yet or a draft within five days, or an open invoice whose whole balance it pays. An entry is suggested only when line and entry have no other to go to, or when as many lines as entries share the amount. A line's rule is the one whose text its description holds, the longest first. It changes nothing: a person says what is matched.",
		"Query the open lines, the account's entries around them, drafts, open invoices and rules, then Match bank statement and list each line with its candidates",
		[]string{"reconcile", "match", "rule"},
		cognition.Pins{In: []cognition.Pin{
			in("lines", "Lines", "json", "The open lines: [{id, date, amount, description, …}]"),
			in("entries", "Entries", "json", "What entries not matched yet did to the account: [{id, date, net (above zero for money in), label, kind}]"),
			in("drafts", "Drafts", "json", "Expenses and income not posted yet: [{id, kind, date, net, label, ready}]"),
			in("invoices", "Invoices", "json", "Open invoices: [{id, date, balance, label}]"),
			in("rules", "Rules", "json", "[{id, words, category, name}]"),
		}, Out: []cognition.Pin{cognition.DataPin("lines", "Lines", "json", "Each line with candidates: [{kind: entry|draft|invoice, id, of, date, label, days, ready}], suggest: an entry's id or empty, and rule or null")}},
		func(v cognition.Values) (cognition.Values, error) {
			lines, err := to[[]Line](v["lines"])
			if err != nil {
				return nil, fmt.Errorf("lines: %w", err)
			}
			entries, err := to[[]Entry](v["entries"])
			if err != nil {
				return nil, fmt.Errorf("entries: %w", err)
			}
			drafts, err := to[[]Draft](v["drafts"])
			if err != nil {
				return nil, fmt.Errorf("drafts: %w", err)
			}
			invoices, err := to[[]Invoice](v["invoices"])
			if err != nil {
				return nil, fmt.Errorf("invoices: %w", err)
			}
			rules, err := to[[]Rule](v["rules"])
			if err != nil {
				return nil, fmt.Errorf("rules: %w", err)
			}
			found, err := Match(lines, entries, drafts, invoices, rules)
			if err != nil {
				return nil, err
			}
			out, err := to[[]any](found)
			return cognition.Values{"lines": out}, err
		})
	node(1213, CheckID, "Check bank statement",
		"Compares what a bank says an account held at the end of a month with the books, and says what every cent of the difference is: lines not matched, lines left out, entries on no line, what clears in another month, what the account held before the first line, and lines the file is missing. The difference is always the sum of those parts.",
		"Sum the account's ledger and lines with Aggregate, then Check bank statement and show the difference",
		[]string{"reconcile", "balance", "month"},
		cognition.Pins{In: []cognition.Pin{in("sums", "Sums", "json", "Sums, above zero for money in: {ledger, lines, open, ignored, later, earlier (to the end of the month), month, before, beforeMatched, closing, known, knownLines}; closing and known are null when nobody has said")},
			Out: []cognition.Pin{cognition.DataPin("check", "Check", "json", "{known, opening, lines, closing, worked, ledger, difference, agrees, start, missing, open, ignored, later, earlier, extra}")}},
		func(v cognition.Values) (cognition.Values, error) {
			s, err := to[Sums](v["sums"])
			if err != nil {
				return nil, fmt.Errorf("sums: %w", err)
			}
			r, err := Check(s)
			if err != nil {
				return nil, err
			}
			out, err := to[any](r)
			return cognition.Values{"check": out}, err
		})
}
