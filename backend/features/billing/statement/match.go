package statement

import (
	"cmp"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/decimal"
)

// Window is how many days may lie between a line and what it is in the
// books: a transfer or a check takes some to arrive.
const Window = 5

// Entry is what a journal entry did to the account: Net is above zero when
// it put money in.
type Entry struct {
	ID    string `json:"id"`
	Date  string `json:"date"`
	Net   any    `json:"net"`
	Label string `json:"label"`
	Kind  string `json:"kind"` // what made it: payment, expense, transfer …
}

// Draft is an expense or income not posted yet, from the account or into it.
type Draft struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"` // expense or income
	Date  string `json:"date"`
	Net   any    `json:"net"`
	Label string `json:"label"`
	Ready bool   `json:"ready"` // it has its category, so it can be posted
}

// Invoice is one still owed.
type Invoice struct {
	ID      string `json:"id"`
	Date    string `json:"date"`
	Balance any    `json:"balance"`
	Label   string `json:"label"`
}

// Rule is what a person said a description means.
type Rule struct {
	ID       string `json:"id"`
	Contains string `json:"contains"`
	Category string `json:"category"`
	Name     string `json:"name"`
}

// The kinds of a Candidate, in the order they are offered.
const (
	InBooks   = "entry"
	IsDraft   = "draft"
	IsInvoice = "invoice"
)

// Candidate is what a line may be.
type Candidate struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Of    string `json:"of"` // what made the entry, or expense or income for a draft
	Date  string `json:"date"`
	Label string `json:"label"`
	Days  int    `json:"days"` // between the two
	Ready bool   `json:"ready"`
	named bool
}

// Matched is a line with what it may be.
type Matched struct {
	Line
	Candidates []Candidate `json:"candidates"`
	Suggest    string      `json:"suggest"` // the entry it surely is, for Match all suggested; empty for none
	Rule       *Rule       `json:"rule"`
}

// Match finds what each open line may be, by the exact amount: an entry of
// the books not matched yet or a draft, within Window days, or an invoice
// whose whole balance it pays. A line is suggested an entry only when they
// have no other to go to, or when as many lines as entries share the
// amount, which are then paired in the order of their days.
func Match(lines []Line, entries []Entry, drafts []Draft, invoices []Invoice, rules []Rule) ([]Matched, error) {
	byNet := map[string][]Entry{}
	for _, e := range entries {
		k, err := cents(e.Net)
		if err != nil {
			return nil, err
		}
		byNet[k] = append(byNet[k], e)
	}
	draftsBy := map[string][]Draft{}
	for _, d := range drafts {
		k, err := cents(d.Net)
		if err != nil {
			return nil, err
		}
		draftsBy[k] = append(draftsBy[k], d)
	}
	owed := map[string][]Invoice{}
	for _, i := range invoices {
		k, err := cents(i.Balance)
		if err != nil {
			return nil, err
		}
		owed[k] = append(owed[k], i)
	}
	out := make([]Matched, len(lines))
	byAmount := map[string][]int{}
	for i, l := range lines {
		k, err := cents(l.Amount)
		if err != nil {
			return nil, err
		}
		m := Matched{Line: l, Candidates: []Candidate{}}
		for _, e := range byNet[k] {
			if n, ok := apart(l.Date, e.Date); ok && n <= Window {
				m.Candidates = append(m.Candidates, Candidate{Kind: InBooks, ID: e.ID, Of: e.Kind, Date: e.Date, Label: e.Label, Days: n, Ready: true, named: names(l.Description, e.Label)})
			}
		}
		for _, d := range draftsBy[k] {
			if n, ok := apart(l.Date, d.Date); ok && n <= Window {
				m.Candidates = append(m.Candidates, Candidate{Kind: IsDraft, ID: d.ID, Of: d.Kind, Date: d.Date, Label: d.Label, Days: n, Ready: d.Ready, named: names(l.Description, d.Label)})
			}
		}
		if !strings.HasPrefix(k, "-") {
			for _, v := range owed[k] {
				// It may have been paid early, never before it was sent
				if n, ok := apart(l.Date, v.Date); ok && v.Date <= l.Date {
					m.Candidates = append(m.Candidates, Candidate{Kind: IsInvoice, ID: v.ID, Of: IsInvoice, Date: v.Date, Label: v.Label, Days: n, Ready: true, named: names(l.Description, v.Label)})
				}
			}
		}
		slices.SortStableFunc(m.Candidates, func(a, b Candidate) int {
			return cmp.Or(cmp.Compare(place(a.Kind), place(b.Kind)), cmp.Compare(yes(b.named), yes(a.named)), cmp.Compare(a.Days, b.Days), cmp.Compare(a.Date, b.Date), cmp.Compare(a.ID, b.ID))
		})
		m.Rule = ruleFor(l.Description, rules)
		out[i] = m
		byAmount[k] = append(byAmount[k], i)
	}
	for k, at := range byAmount {
		suggest(out, at, byNet[k])
	}
	return out, nil
}

// suggest pairs the lines of one amount with its entries. Those that can
// reach each other through the window are a group; a group with as many
// lines as entries is paired in the order of the days, if each pair is
// within the window.
func suggest(out []Matched, at []int, entries []Entry) {
	slices.SortFunc(at, func(a, b int) int {
		return cmp.Or(cmp.Compare(out[a].Date, out[b].Date), cmp.Compare(out[a].ID, out[b].ID))
	})
	reach := map[string][]int{} // entry → lines
	for _, i := range at {
		for _, c := range out[i].Candidates {
			if c.Kind == InBooks {
				reach[c.ID] = append(reach[c.ID], i)
			}
		}
	}
	seen := map[int]bool{}
	for _, start := range at {
		if seen[start] {
			continue
		}
		seen[start] = true
		lines, group, todo := []int{}, map[string]bool{}, []int{start}
		for len(todo) > 0 {
			i := todo[0]
			todo = todo[1:]
			lines = append(lines, i)
			for _, c := range out[i].Candidates {
				if c.Kind != InBooks || group[c.ID] {
					continue
				}
				group[c.ID] = true
				for _, j := range reach[c.ID] {
					if !seen[j] {
						seen[j] = true
						todo = append(todo, j)
					}
				}
			}
		}
		if len(group) == 0 || len(group) != len(lines) {
			continue
		}
		var es []Entry
		for _, e := range entries {
			if group[e.ID] {
				es = append(es, e)
			}
		}
		slices.SortFunc(es, func(a, b Entry) int { return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.ID, b.ID)) })
		slices.SortFunc(lines, func(a, b int) int {
			return cmp.Or(cmp.Compare(out[a].Date, out[b].Date), cmp.Compare(out[a].ID, out[b].ID))
		})
		fits := len(es) == len(lines)
		for n := 0; fits && n < len(lines); n++ {
			d, ok := apart(out[lines[n]].Date, es[n].Date)
			fits = ok && d <= Window
		}
		for n := 0; fits && n < len(lines); n++ {
			out[lines[n]].Suggest = es[n].ID
		}
	}
}

func place(kind string) int { return slices.Index([]string{InBooks, IsDraft, IsInvoice}, kind) }

func yes(b bool) int {
	if b {
		return 1
	}
	return 0
}

func cents(v any) (string, error) {
	r, err := decimal.Parse(v)
	if err != nil {
		return "", err
	}
	if r.Sign() == 0 {
		r = new(big.Rat)
	}
	return decimal.String(r, 2), nil
}

func apart(a, b string) (int, bool) {
	x, errX := time.Parse(dayLayout, a)
	y, errY := time.Parse(dayLayout, b)
	if errX != nil || errY != nil {
		return 0, false
	}
	d := int(x.Sub(y).Hours() / 24)
	return max(d, -d), true
}

// names says whether a word of the label, four letters or longer, is in
// the bank's description.
func names(description, label string) bool {
	d := strings.ToLower(description)
	for _, w := range strings.FieldsFunc(strings.ToLower(label), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127)
	}) {
		if len([]rune(w)) >= 4 && strings.Contains(d, w) {
			return true
		}
	}
	return false
}

// ruleFor is the rule with the longest text the description holds.
func ruleFor(description string, rules []Rule) *Rule {
	d := plainText(description)
	var best *Rule
	for i, r := range rules {
		c := plainText(r.Contains)
		if c == "" || !strings.Contains(d, c) {
			continue
		}
		if best == nil || len(c) > len(plainText(best.Contains)) || len(c) == len(plainText(best.Contains)) && r.ID < best.ID {
			best = &rules[i]
		}
	}
	return best
}

func plainText(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
