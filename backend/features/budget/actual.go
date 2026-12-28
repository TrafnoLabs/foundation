package budget

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// What really happened, beside the plan (forge 83b-2). The lines are a
// connected bank's; what a person said of one is two words on it, the
// category and what it was planned as. All else is worked out here each time
// and kept nowhere: the category a rule or the bank's own word gives, which
// lines are money moved between accounts of one's own, what looks like which
// planned payment, and the balance on days gone by.

// Actual is what the banks of a budget gave.
type Actual struct {
	// AsOf is the last day the banks were read on: what came by its end is
	// the banks', what comes after it is the plan's.
	AsOf       string          `json:"asOf"`
	Accounts   []ActualAccount `json:"accounts"`
	Lines      []ActualLine    `json:"lines"`
	Rules      []Rule          `json:"rules"`
	Categories []Category      `json:"categories"`
}

// ActualAccount is an account at a bank. The money of the everyday ones,
// cards with what is owed on them among them, is what the plan spends; one
// apart, such as savings, is where money is put aside.
type ActualAccount struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Balance any    `json:"balance"`
	Apart   *bool  `json:"apart"` // as somebody said; by its kind when nobody did
	Skipped bool   `json:"skipped"`
}

// Everyday tells whether an account's money is what the plan spends.
func (a ActualAccount) Everyday() bool {
	if a.Apart != nil {
		return !*a.Apart
	}
	return a.Kind != "savings" && a.Kind != "loan" && a.Kind != "investment"
}

// ActualLine is a line of an account: money in above zero, out below.
type ActualLine struct {
	ID          string `json:"id"`
	Account     string `json:"account"`
	Day         string `json:"day"`
	Amount      any    `json:"amount"`
	Description string `json:"description"`
	Merchant    string `json:"merchant"`
	Category    string `json:"category"` // what the bank's service takes it for
	Pending     bool   `json:"pending"`
	// Said is the category a person gave it, or NotCounted.
	Said string `json:"said"`
	// Planned is what a person said it was planned as: a payday's
	// (pay:<id>), a payment's (line:<line>_<day>), or NotPlanned.
	Planned string `json:"planned"`
}

// Said of a line that is money moved and neither earned nor spent, and
// planned of one that is none of what was planned.
const (
	NotCounted = "-"
	NotPlanned = "-"
)

// Rule puts what says something in a category.
type Rule struct {
	ID       string `json:"id"`
	Says     string `json:"says"` // in the merchant's name or the description
	Category string `json:"category"`
	Since    string `json:"since"` // lines before this day are left alone
}

// Category is one of the budget's.
type Category struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Colour string `json:"colour"`
}

// How a line came to its category, or to what it was planned as.
const (
	ByPerson = "you"
	ByPlan   = "plan"  // it is a planned payment, which has a category
	ByRule   = "rule"  // of the person's
	ByBank   = "bank"  // the bank's own word for it
	ByAgain  = "again" // the last one from there was, as a person said
)

// How near a line must be to what was planned, in days before and after,
// and how long something planned that was not seen is still awaited.
const (
	early     = 7
	late      = 10
	offerDays = 35 // no older line is asked about
)

// happening is a line with all that is known of it.
type happening struct {
	ActualLine
	day      time.Time
	cents    int64
	everyday bool
	moved    bool // between two everyday accounts
	aside    bool // to an account apart, or back
	category string
	by       string
	planned  *expected
	how      string // ByPerson or ByAgain
	offer    *expected
	key      string
}

// expected is one planned movement of money.
type expected struct {
	ref, kind, name, source, category string
	day                               time.Time
	cents                             int64
	lines                             []*happening
	offered                           bool
}

func (e *expected) came() (sum int64, last string) {
	for _, l := range e.lines {
		sum += l.cents
		last = max(last, l.Day)
	}
	return
}

// books are the lines beside the plan.
type books struct {
	asOf     time.Time
	first    time.Time    // the first line's day
	balance  int64        // of the everyday accounts at the end of asOf
	lines    []*happening // in order of their days
	expected []*expected
	byRef    map[string]*expected
	names    map[string]Category
}

// books reads what the banks gave; nil when no everyday account has a
// balance, so that the plan stands alone.
func (m *maker) books() (*books, error) {
	a := m.plan.Actual
	if a == nil || a.AsOf == "" {
		return nil, nil
	}
	b := &books{byRef: map[string]*expected{}, names: map[string]Category{}}
	var err error
	if b.asOf, err = ParseDay(a.AsOf); err != nil {
		return nil, err
	}
	accounts, known := map[string]ActualAccount{}, false
	for _, ac := range a.Accounts {
		if ac.Skipped {
			continue
		}
		accounts[ac.ID] = ac
		if !ac.Everyday() || blank(ac.Balance) {
			continue
		}
		c, err := m.cents(ac.Balance)
		if err != nil {
			return nil, fmt.Errorf("a bank's balance: %w", err)
		}
		b.balance, known = b.balance+c, true
	}
	if !known {
		return nil, nil
	}
	for _, c := range a.Categories {
		b.names[c.ID] = c
	}
	for _, l := range a.Lines {
		ac, ok := accounts[l.Account]
		if !ok {
			continue
		}
		r := &happening{ActualLine: l, everyday: ac.Everyday(), key: key(l)}
		if r.day, err = ParseDay(l.Day); err != nil {
			return nil, err
		}
		if r.cents, err = m.cents(l.Amount); err != nil {
			return nil, fmt.Errorf("a bank's line: %w", err)
		}
		if r.day.After(b.asOf) { // a day ahead of ours, by the bank's clock
			r.day, r.Day = b.asOf, day(b.asOf)
		}
		if l.Pending && r.everyday {
			b.balance += r.cents // on its way, and not in the balance yet
		}
		b.lines = append(b.lines, r)
	}
	slices.SortStableFunc(b.lines, func(x, y *happening) int { return x.day.Compare(y.day) })
	b.first = b.asOf
	if len(b.lines) > 0 {
		b.first = b.lines[0].day
	}
	b.transfers()
	if err := m.expect(b); err != nil {
		return nil, err
	}
	b.match()
	b.sort(a.Rules)
	return b, nil
}

// key is what lines from the same place have in common.
func key(l ActualLine) string {
	if s := words(l.Merchant); s != "" {
		return s
	}
	f := strings.Fields(words(l.Description))
	return strings.Join(f[:min(4, len(f))], " ")
}

// words is a text's words in lower case, without its numbers and marks.
func words(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r > 127)
	}), " ")
}

// transfers finds the money moved between accounts of one's own: the same
// amount out of one and into another within five days.
func (b *books) transfers() {
	taken := map[*happening]bool{}
	for _, out := range b.lines {
		if out.cents >= 0 || out.Said != "" || taken[out] {
			continue
		}
		var best *happening
		for _, in := range b.lines {
			if in.cents != -out.cents || in.Account == out.Account || in.Said != "" || taken[in] || !out.everyday && !in.everyday || apart(in.day, out.day) > 5 {
				continue
			}
			if best == nil || apart(in.day, out.day) < apart(best.day, out.day) {
				best = in
			}
		}
		if best == nil {
			continue
		}
		taken[out], taken[best] = true, true
		both := out.everyday && best.everyday
		out.moved, best.moved, out.aside, best.aside = both, both, !both, !both
	}
}

func apart(a, b time.Time) int { return max(days(a, b), days(b, a)) }

// expect lists what was planned over the days of the lines.
func (m *maker) expect(b *books) error {
	from, to := b.first.AddDate(0, 0, -late), b.asOf.AddDate(0, 0, early)
	add := func(e *expected) {
		if e.cents != 0 {
			b.expected, b.byRef[e.ref] = append(b.expected, e), e
		}
	}
	pays, err := m.paydays(from, to)
	if err != nil {
		return err
	}
	for _, pd := range pays {
		add(&expected{ref: payRef(pd.ID), kind: "pay", name: pd.Name, source: pd.Income, day: pd.day, cents: pd.cents})
	}
	for _, l := range m.plan.Lines {
		if err := m.line(l, from, to, func(d time.Time, c int64, paid bool) {
			if paid {
				add(&expected{ref: lineRef(l.ID, d), kind: l.Kind, name: l.Name, source: l.ID, category: l.Category, day: d, cents: -c})
			}
		}, func(string, LineMonth) {}); err != nil {
			return fmt.Errorf("%s: %w", l.Name, err)
		}
	}
	slices.SortStableFunc(b.expected, func(x, y *expected) int { return x.day.Compare(y.day) })
	return nil
}

func payRef(id string) string                 { return "pay:" + id }
func lineRef(line string, d time.Time) string { return "line:" + line + "_" + day(d) }

// match brings lines and what was planned together: first as a person said,
// then what comes from where a person said so before, and what is left over
// is offered to them when it is near.
func (b *books) match() {
	learned := map[string]string{}
	for _, l := range b.lines {
		if e := b.byRef[l.Planned]; e != nil && l.everyday {
			l.planned, l.how = e, ByPerson
			e.lines = append(e.lines, l)
			learned[l.key+"\n"+direction(l.cents)] = e.source
		}
	}
	type pair struct {
		l     *happening
		e     *expected
		score float64
	}
	best := func(near func(*happening, *expected) (float64, bool), take func(*happening, *expected)) {
		var all []pair
		for _, l := range b.lines {
			if !l.everyday || l.moved || l.Planned == NotPlanned || l.Said == NotCounted || l.planned != nil || l.offer != nil {
				continue
			}
			for _, e := range b.expected {
				if len(e.lines) > 0 || (e.cents < 0) != (l.cents < 0) {
					continue
				}
				if d := days(e.day, l.day); d < -early || d > late {
					continue
				}
				if s, ok := near(l, e); ok {
					all = append(all, pair{l, e, s})
				}
			}
		}
		slices.SortStableFunc(all, func(x, y pair) int {
			switch {
			case x.score < y.score:
				return -1
			case x.score > y.score:
				return 1
			}
			return 0
		})
		done := map[any]bool{}
		for _, p := range all {
			if !done[p.l] && !done[p.e] {
				done[p.l], done[p.e] = true, true
				take(p.l, p.e)
			}
		}
	}
	best(func(l *happening, e *expected) (float64, bool) {
		off := differ(l.cents, e.cents)
		return off*20 + float64(apart(l.day, e.day)), l.key != "" && learned[l.key+"\n"+direction(l.cents)] == e.source && off <= 1
	}, func(l *happening, e *expected) {
		l.planned, l.how = e, ByAgain
		e.lines = append(e.lines, l)
	})
	since := b.asOf.AddDate(0, 0, -offerDays)
	best(func(l *happening, e *expected) (float64, bool) {
		if l.day.Before(since) || l.Said != "" && l.Said != e.category {
			return 0, false
		}
		off, named := differ(l.cents, e.cents), named(e.name, l)
		limit := 0.02
		if e.kind == "pay" {
			limit = 0.1
		}
		if named {
			limit = 0.5
		}
		score := off*20 + float64(apart(l.day, e.day))
		if named {
			score -= 10
		}
		return score, off <= limit
	}, func(l *happening, e *expected) { l.offer, e.offered = e, true })
}

func direction(c int64) string {
	if c < 0 {
		return "out"
	}
	return "in"
}

// differ is how far an amount is from the one planned, as a part of it.
func differ(c, plan int64) float64 {
	d := c - plan
	if d < 0 {
		d = -d
	}
	if plan < 0 {
		plan = -plan
	}
	return float64(d) / float64(max(plan, 1))
}

// named tells whether a line says a word of what was planned.
func named(name string, l *happening) bool {
	said := " " + words(l.Merchant) + " " + words(l.Description) + " "
	for _, w := range strings.Fields(words(name)) {
		if len(w) >= 4 && strings.Contains(said, " "+w) {
			return true
		}
	}
	return false
}

// bankWords are the categories a budget may have for what the bank's
// service takes a line for, by a word of their name, the nearest first.
var bankWords = map[string][]string{
	"rent and utilities":        {"utilit", "rent", "home", "hous"},
	"food and drink":            {"food", "grocer", "eating"},
	"transportation":            {"getting around", "transport", "car", "travel"},
	"travel":                    {"travel", "getting around", "fun"},
	"medical":                   {"health", "medic"},
	"personal care":             {"personal", "health", "care"},
	"loan payments":             {"debt", "loan"},
	"entertainment":             {"entertain", "fun"},
	"home improvement":          {"home", "hous"},
	"bank fees":                 {"fee", "bank", "other"},
	"general merchandise":       {"shopping", "other"},
	"general services":          {"service", "other"},
	"government and non profit": {"tax", "other"},
}

// sort gives every line its category: what a person said, the planned
// payment's, a rule's, and else the bank's own word for it.
func (b *books) sort(rules []Rule) {
	for _, l := range b.lines {
		switch {
		case l.Said == NotCounted:
			l.category, l.by = NotCounted, ByPerson
		case l.Said != "" && b.names[l.Said].ID != "":
			l.category, l.by = l.Said, ByPerson
		case l.moved || l.aside:
			l.category = NotCounted
		case l.planned != nil && l.planned.kind == "pay":
			l.by = ByPlan
		case l.planned != nil && b.names[l.planned.category].ID != "":
			l.category, l.by = l.planned.category, ByPlan
		default:
			if r := ruled(l, rules); r != nil && (r.Category == NotCounted || b.names[r.Category].ID != "") {
				l.category, l.by = r.Category, ByRule
			} else if id := b.guess(l.Category); id != "" {
				l.category, l.by = id, ByBank
			}
		}
	}
}

// Fits tells whether a rule is for a line that says this: its words, one
// after the other and whole, whatever numbers and marks stand between.
func (r Rule) Fits(merchant, description string) bool {
	says := words(r.Says)
	return says != "" && (strings.Contains(" "+words(merchant)+" ", " "+says+" ") || strings.Contains(" "+words(description)+" ", " "+says+" "))
}

// ruled is the rule for a line: the one that says most.
func ruled(l *happening, rules []Rule) *Rule {
	var best *Rule
	for i, r := range rules {
		if r.Fits(l.Merchant, l.Description) && (r.Since == "" || l.Day >= r.Since) && (best == nil || len(r.Says) > len(best.Says)) {
			best = &rules[i]
		}
	}
	return best
}

func (b *books) guess(word string) string {
	word = strings.ToLower(strings.TrimSpace(word))
	if word == "" {
		return ""
	}
	ids := make([]string, 0, len(b.names))
	for id, c := range b.names {
		if strings.ToLower(c.Name) == word {
			return id
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	list := bankWords[word]
	if list == nil { // a service with words of its own
		list = []string{word}
	}
	for _, w := range list {
		for _, id := range ids {
			if strings.Contains(strings.ToLower(b.names[id].Name), w) {
				return id
			}
		}
	}
	return ""
}

// The parts of a month a line counts to.
const (
	partIn = iota
	partOut
	partSaved
	partMoved
)

// part tells where a line counts and how much: spending and saving above
// zero, a refund taking from what was spent.
func (l *happening) part() (int, int64) {
	switch {
	case l.moved || l.category == NotCounted && !l.aside:
		return partMoved, l.cents
	case l.aside:
		return partSaved, -l.cents
	case l.planned != nil && l.planned.kind == Saving:
		return partSaved, -l.cents
	case l.cents > 0 && (l.category == "" || l.planned != nil && l.planned.kind == "pay"):
		return partIn, l.cents
	}
	return partOut, -l.cents
}

// ends is the everyday balance at the end of each day from first to asOf.
func (b *books) ends(first time.Time) []int64 {
	out := make([]int64, max(0, days(first, b.asOf)+1))
	at, left := len(b.lines)-1, b.balance
	for i := len(out) - 1; i >= 0; i-- {
		out[i] = left
		for d := first.AddDate(0, 0, i); at >= 0 && !b.lines[at].day.Before(d); at-- {
			if b.lines[at].everyday {
				left -= b.lines[at].cents
			}
		}
	}
	return out
}

// spent is what went out in each category of a month up to asOf, but for
// what was planned on a day, or looks like it.
func (b *books) spent(month string) map[string]int64 {
	out := map[string]int64{}
	for _, l := range b.lines {
		if p, c := l.part(); l.everyday && l.Day[:7] == month && p == partOut && l.planned == nil && l.offer == nil {
			out[l.category] += c
		}
	}
	return out
}

// awaited tells whether something planned was due and is still likely to
// come: not seen, nothing offered for it, and not long ago.
func (b *books) awaited(e *expected) bool {
	return len(b.lines) > 0 && len(e.lines) == 0 && !e.offered && !e.day.After(b.asOf) && !e.day.Before(b.first) && days(e.day, b.asOf) <= late
}

// has tells whether a planned part of a line is the bank's to say: it came
// or a line looks like it (so that nothing is counted twice while somebody
// has yet to say so), its day is over, or it is what is left to spend in the month under way.
func (b *books) has(l Line, d time.Time, paid bool) bool {
	if !d.After(b.asOf) {
		return true
	}
	if paid {
		e := b.byRef[lineRef(l.ID, d)]
		return e != nil && (len(e.lines) > 0 || e.offered)
	}
	return l.Category != "" && day(d)[:7] == day(b.asOf)[:7]
}

// happened gives a forecast what the bank knows, each on its day: its lines,
// what was planned and is still awaited (on the first day ahead), and what
// is left to spend this month in each category, over the days left of it.
func (m *maker) happened(b *books, from, to time.Time, add func(d time.Time, part int, cents int64, mv *Move)) error {
	for _, l := range b.lines {
		if l.everyday && !l.day.Before(from) && !l.day.After(to) {
			part, c := l.part()
			add(l.day, part, c, nil)
		}
	}
	next := b.asOf.AddDate(0, 0, 1)
	if next.Before(from) || next.After(to) {
		return nil
	}
	for _, e := range b.expected {
		if !b.awaited(e) {
			continue
		}
		mv := &Move{Day: day(next), Kind: e.kind, ID: e.source, Name: e.name, cents: e.cents}
		switch e.kind {
		case "pay":
			mv.ID = strings.TrimPrefix(e.ref, "pay:")
			add(next, partIn, e.cents, mv)
		case Saving:
			add(next, partSaved, -e.cents, mv)
		default:
			add(next, partOut, -e.cents, mv)
		}
	}
	month := day(b.asOf)[:7]
	if day(next)[:7] != month {
		return nil
	}
	planned, err := m.spendingOf(month)
	if err != nil {
		return err
	}
	spent, size := b.spent(month), monthEnd(next).Day()-b.asOf.Day()
	for category, c := range planned {
		if category == "" {
			continue // spread as it was planned
		}
		rest := c - max(0, spent[category])
		for i := range size {
			if d := next.AddDate(0, 0, i); rest > 0 && !d.After(to) {
				add(d, partOut, share(rest, i, size), nil)
			}
		}
	}
	return nil
}

// spendingOf is what a month plans to spend from day to day, by category.
func (m *maker) spendingOf(month string) (map[string]int64, error) {
	first, err := ParseDay(month + "-01")
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, l := range m.plan.Lines {
		if l.Kind != Spending || l.Every == "once" {
			continue
		}
		if err := m.line(l, first, monthEnd(first), func(_ time.Time, c int64, _ bool) { out[l.Category] += c }, func(string, LineMonth) {}); err != nil {
			return nil, fmt.Errorf("%s: %w", l.Name, err)
		}
	}
	return out, nil
}
