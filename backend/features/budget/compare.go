package budget

import (
	"slices"
	"strings"
	"time"
)

// Comparison is one month as it was planned beside what happened.
type Comparison struct {
	Month string `json:"month"`
	AsOf  string `json:"asOf"`
	// Beside is the month what is planned is taken from when nothing of the
	// plan had begun in this one: its first. Empty when it is this month's.
	Beside     string          `json:"beside,omitempty"`
	Categories []CategoryMonth `json:"categories"`
	Planned    string          `json:"planned"` // to go out, saving apart
	Spent      string          `json:"spent"`
	Expected   string          `json:"expected"` // to come in
	Came       string          `json:"came"`
	Items      []Item          `json:"items"` // what was planned on a day
	// Waiting is what a line of the month may still be: planned near it
	// and with no line yet.
	Waiting []Item     `json:"waiting"`
	Lines   []LineSeen `json:"lines"` // newest first
	Offers  []Offer    `json:"offers"`
}

// CategoryMonth is a category's month; the one with no id is what is in
// none.
type CategoryMonth struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Colour  string `json:"colour"`
	Planned string `json:"planned"`
	Spent   string `json:"spent"`
	Left    string `json:"left"` // below zero when more was spent
	Over    bool   `json:"over"`
}

// Item is one thing planned on a day.
type Item struct {
	Ref    string `json:"ref"`
	Kind   string `json:"kind"` // pay, bill, spending or saving
	Name   string `json:"name"`
	Day    string `json:"day"`
	Amount string `json:"amount"` // below zero for money out
	Came   string `json:"came,omitempty"`
	On     string `json:"on,omitempty"`
	// State is came, offered (a line looks like it), late (due and not
	// seen), missed (due long ago) or ahead.
	State string `json:"state"`
}

// LineSeen is a bank's line with what is known of it.
type LineSeen struct {
	ID       string `json:"id"`
	Day      string `json:"day"`
	Name     string `json:"name"`
	Amount   string `json:"amount"`
	Pending  bool   `json:"pending"`
	Category string `json:"category"` // an id, NotCounted or empty
	By       string `json:"by"`       // you, plan, rule or bank
	// Planned is what it was planned as, a person's word (you) or as the
	// one before it was (again).
	Planned     string `json:"planned"`
	PlannedName string `json:"plannedName"`
	PlannedDay  string `json:"plannedDay"`
	How         string `json:"how"`
	Moved       bool   `json:"moved"` // between accounts of one's own
	Apart       bool   `json:"apart"` // of an account that is not everyday
	Said        string `json:"said"`
	// Like is what a rule for lines such as this one would say.
	Like string `json:"like"`
}

// Offer is a line that looks like something planned.
type Offer struct {
	Line     string `json:"line"`
	Name     string `json:"name"`
	Day      string `json:"day"`
	Amount   string `json:"amount"`
	Ref      string `json:"ref"`
	Kind     string `json:"kind"`
	As       string `json:"as"`
	Due      string `json:"due"`
	Expected string `json:"expected"`
}

// Compare lays one month of the plan beside what the banks gave of it; nil
// when no bank has given a balance.
func Compare(p Plan, month string) (*Comparison, error) {
	first, err := ParseDay(month + "-01")
	if err != nil {
		return nil, err
	}
	last := monthEnd(first)
	m := newMaker(p)
	b, err := m.books()
	if b == nil || err != nil {
		return nil, err
	}
	c := &Comparison{Month: month, AsOf: day(b.asOf), Categories: []CategoryMonth{}, Items: []Item{}, Waiting: []Item{}, Lines: []LineSeen{}, Offers: []Offer{}}

	// The plan's month
	plan := map[string]int64{}
	var planned, spent, expects, came int64
	made := func(ref, kind, name string, d time.Time, cents int64) Item {
		it := Item{Ref: ref, Kind: kind, Name: name, Day: day(d), Amount: m.text(cents), State: "ahead"}
		e := b.byRef[ref]
		switch {
		case e != nil && len(e.lines) > 0:
			sum, on := e.came()
			it.State, it.Came, it.On = "came", m.text(sum), on
		case e != nil && e.offered:
			it.State = "offered"
		case e != nil && b.awaited(e):
			it.State = "late"
		case !d.After(b.asOf):
			it.State = "missed"
		}
		return it
	}
	item := func(ref, kind, name string, d time.Time, cents int64) {
		c.Items = append(c.Items, made(ref, kind, name, d, cents))
	}
	for _, e := range b.expected {
		if len(e.lines) == 0 && !e.day.Before(first.AddDate(0, 0, -late)) && !e.day.After(last.AddDate(0, 0, early)) {
			c.Waiting = append(c.Waiting, made(e.ref, e.kind, e.name, e.day, e.cents))
		}
	}
	pays, err := m.paydays(first, last)
	if err != nil {
		return nil, err
	}
	for _, pd := range pays {
		expects += pd.cents
		item(payRef(pd.ID), "pay", pd.Name, pd.day, pd.cents)
	}
	from, to := first, last
	if begins, err := begin(p.Lines); err != nil {
		return nil, err
	} else if begins.After(last) {
		from, to = monthStart(begins), monthEnd(begins)
		c.Beside = day(from)[:7]
	}
	for _, l := range p.Lines {
		category := l.Category
		if b.names[category].ID == "" {
			category = ""
		}
		if err := m.line(l, from, to, func(d time.Time, cents int64, paid bool) {
			if l.Kind != Saving {
				plan[category] += cents
				planned += cents
			}
			if paid && c.Beside == "" {
				item(lineRef(l.ID, d), l.Kind, l.Name, d, -cents)
			}
		}, func(string, LineMonth) {}); err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(c.Items, func(x, y Item) int { return strings.Compare(x.Day, y.Day) })

	// What happened in it
	seen := map[string]int64{}
	for i := len(b.lines) - 1; i >= 0; i-- {
		l := b.lines[i]
		if l.offer != nil {
			c.Offers = append(c.Offers, Offer{Line: l.ID, Name: l.name(), Day: l.Day, Amount: m.text(l.cents), Ref: l.offer.ref, Kind: l.offer.kind, As: l.offer.name, Due: day(l.offer.day), Expected: m.text(l.offer.cents)})
		}
		if l.Day[:7] != month {
			continue
		}
		s := LineSeen{ID: l.ID, Day: l.Day, Name: l.name(), Amount: m.text(l.cents), Pending: l.Pending, Category: l.category, By: l.by, How: l.how, Moved: l.moved || l.aside, Apart: !l.everyday, Said: l.Said, Like: l.like()}
		if l.planned != nil {
			s.Planned, s.PlannedName, s.PlannedDay = l.planned.ref, l.planned.name, day(l.planned.day)
		}
		c.Lines = append(c.Lines, s)
		if !l.everyday {
			continue
		}
		switch part, cents := l.part(); part {
		case partIn:
			came += cents
		case partOut:
			seen[l.category] += cents
			spent += cents
		}
	}
	for _, k := range append(slices.Clone(p.Actual.Categories), Category{}) {
		pl, sp := plan[k.ID], seen[k.ID]
		if pl == 0 && sp == 0 {
			continue
		}
		c.Categories = append(c.Categories, CategoryMonth{ID: k.ID, Name: k.Name, Colour: k.Colour, Planned: m.text(pl), Spent: m.text(sp), Left: m.text(pl - sp), Over: sp > pl})
	}
	c.Planned, c.Spent, c.Expected, c.Came = m.text(planned), m.text(spent), m.text(expects), m.text(came)
	return c, nil
}

// begin is the first day anything is planned to go out; none without lines.
func begin(lines []Line) (first time.Time, err error) {
	for _, l := range lines {
		d, err := ParseDay(l.Start)
		if err != nil {
			return first, err
		}
		if first.IsZero() || d.Before(first) {
			first = d
		}
	}
	return first, nil
}

// like is the merchant's name, or the first words of what the bank says.
func (l *happening) like() string {
	if l.Merchant != "" {
		return l.Merchant
	}
	return key(l.ActualLine)
}

func (l *happening) name() string {
	if l.Merchant != "" {
		return l.Merchant
	}
	return l.Description
}
