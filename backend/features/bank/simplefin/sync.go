package simplefin

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
)

// Window is how many days are asked for at once: the most the Bridge gives.
const Window = 90

// Windows is how many of them the first read goes back, while they still
// hold something: a year.
const Windows = 5

// PageSize is how many changes a page has: few enough that it is written
// in one batch.
const PageSize = 200

// settling is how many days a pending payment may take to settle under
// another id and still be known for the same.
const settling = 14

const day = "2006-01-02"

// place is our cursor: what was given of the last window, by which the
// next read knows what is new, changed and gone, and how far back the
// first read has come. It is packed, since it holds an id for each line.
type place struct {
	// Back is the first day already read, while the first read still goes
	// back, and Left how many windows it may still ask for.
	Back string `json:"b,omitempty"`
	Left int    `json:"l,omitempty"`
	// Last is the day the last 90 days were read last: a gap longer than
	// that is read back over.
	Last string `json:"r,omitempty"`
	// More is set while the same answer holds another page.
	More bool `json:"m,omitempty"`
	// Known are the settled lines given: account, day, id and what they
	// said, as a hash.
	Known map[string]map[string]map[string]string `json:"k,omitempty"`
	// Pending are the pending ones, by the line's id.
	Pending map[string]bank.Line `json:"p,omitempty"`
}

func (p place) String() string {
	raw, _ := json.Marshal(p)
	var b bytes.Buffer
	w, _ := flate.NewWriter(&b, flate.BestCompression)
	_, _ = w.Write(raw)
	_ = w.Close()
	return "1." + base64.RawURLEncoding.EncodeToString(b.Bytes())
}

func placeOf(cursor string) (place, error) {
	p := place{}
	if cursor == "" {
		p.Left = Windows
	} else {
		bad := connectors.Errorf(connectors.CodeInvalid, "that is not a cursor of this bank: begin again without one").NotRetryable()
		body, ok := strings.CutPrefix(cursor, "1.")
		raw, err := base64.RawURLEncoding.DecodeString(body)
		if !ok || err != nil {
			return p, bad
		}
		raw, err = io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(raw)), 16<<20))
		if err != nil || json.Unmarshal(raw, &p) != nil {
			return p, bad
		}
	}
	if p.Known == nil {
		p.Known = map[string]map[string]map[string]string{}
	}
	if p.Pending == nil {
		p.Pending = map[string]bank.Line{}
	}
	return p, nil
}

func (p place) said(l bank.Line) string { return p.Known[l.Account][l.Day][l.ID] }

func (p place) keep(l bank.Line) {
	if l.Pending {
		p.Pending[l.ID] = l
		return
	}
	if p.Known[l.Account] == nil {
		p.Known[l.Account] = map[string]map[string]string{}
	}
	if p.Known[l.Account][l.Day] == nil {
		p.Known[l.Account][l.Day] = map[string]string{}
	}
	p.Known[l.Account][l.Day][l.ID] = hash(l)
}

// forget drops a line given before, on whichever day it was.
func (p place) forget(account, id string) (was bool) {
	if _, ok := p.Pending[id]; ok {
		delete(p.Pending, id)
		was = true
	}
	for d, ids := range p.Known[account] {
		if _, ok := ids[id]; ok {
			delete(ids, id)
			was = true
		}
		if len(ids) == 0 {
			delete(p.Known[account], d)
		}
	}
	return was
}

// before drops what was given of days before one: it is no longer asked for.
func (p place) before(first string) {
	for a, days := range p.Known {
		maps.DeleteFunc(days, func(d string, _ map[string]string) bool { return d < first })
		if len(days) == 0 {
			delete(p.Known, a)
		}
	}
}

func hash(l bank.Line) string {
	h := sha256.Sum256([]byte(strings.Join([]string{l.Day, l.Amount, l.Currency, l.Description, strconv.FormatBool(l.Pending)}, "\x00")))
	return hex.EncodeToString(h[:4])
}

// seen is one answer of the service, and what was asked.
type seen struct {
	first string
	at    time.Time
	set   *accountSet
}

// ask reads the lines from first up to before (none: up to now, with the
// pending ones). A read of many pages asks once: the answer is kept two
// minutes for its next page.
func (x *Session) ask(ctx adapter.Context, first, before string, more bool) (*accountSet, error) {
	now := x.o.Now()
	if l := x.last; more && l != nil && l.first == first && now.Sub(l.at) < 2*time.Minute {
		return l.set, nil
	}
	unix := func(d string) string {
		t, _ := time.Parse(day, d)
		return strconv.FormatInt(t.Unix(), 10)
	}
	q := url.Values{"start-date": {unix(first)}}
	if before != "" {
		q.Set("end-date", unix(before))
	} else {
		q.Set("pending", "1")
	}
	set, err := x.get(ctx, q)
	if err != nil {
		return nil, err
	}
	x.last = &seen{first: first, at: now, set: set}
	return set, nil
}

// lines are the set's lines by account. An id is the account's own, so a
// line's here names both.
func (s *accountSet) lines(p place, now time.Time) map[string][]bank.Line {
	out := map[string][]bank.Line{}
	for _, a := range s.Accounts {
		for _, t := range a.Transactions {
			l := bank.Line{ID: a.ID + "/" + t.ID, Account: a.ID, Amount: money(t.Amount), Currency: currency(a.Currency), Description: strings.Join(strings.Fields(t.Description), " "), Pending: t.Pending}
			if l.Amount == "" {
				l.Amount = "0.00"
			}
			if l.Description == "" {
				l.Description = "No description"
			}
			// The day it was posted; a pending one has none, so the day it
			// was made, and without that the day it was first seen here
			at := t.Posted
			if at <= 0 {
				at = t.Transacted
			}
			if at > 0 {
				l.Day = time.Unix(at, 0).UTC().Format(day)
			} else if was, ok := p.Pending[l.ID]; ok {
				l.Day = was.Day
			} else {
				l.Day = now.UTC().Format(day)
			}
			out[a.ID] = append(out[a.ID], l)
		}
		slices.SortFunc(out[a.ID], func(a, b bank.Line) int {
			if c := strings.Compare(a.Day, b.Day); c != 0 {
				return c
			}
			return strings.Compare(a.ID, b.ID)
		})
	}
	return out
}

// whole are the accounts whose lines are all there: what is missing from
// one of them is gone, while a bank that is in trouble only gives less.
func (s *accountSet) whole() map[string]bool {
	out := map[string]bool{}
	for _, a := range s.Accounts {
		out[a.ID] = true
	}
	if len(s.Errlist) == 0 && len(s.Errors) > 0 {
		return map[string]bool{}
	}
	for _, e := range s.Errlist {
		for _, a := range s.Accounts {
			switch {
			case strings.HasPrefix(e.Code, "act.") && e.Account != "":
				out[a.ID] = out[a.ID] && a.ID != e.Account
			case e.Conn != "":
				out[a.ID] = out[a.ID] && a.Conn != e.Conn
			default:
				out[a.ID] = false
			}
		}
	}
	return out
}

// words is a description to compare by: its letters alone, since a bank
// adds a place or a number when a payment settles.
func words(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }), " ")
}

// settles is the pending line that a new one takes the place of: gone from
// the same account, the same way round, said alike and not long before.
// The same amount is best, but a tip or a fuel pump changes it.
func settles(l bank.Line, p place, here map[string]bool) string {
	best, score := "", 0
	at, _ := time.Parse(day, l.Day)
	mine := words(l.Description)
	for _, id := range slices.Sorted(maps.Keys(p.Pending)) {
		o := p.Pending[id]
		if here[id] || o.Account != l.Account || strings.HasPrefix(o.Amount, "-") != strings.HasPrefix(l.Amount, "-") {
			continue
		}
		made, err := time.Parse(day, o.Day)
		if d := at.Sub(made).Hours() / 24; err != nil || d < -2 || d > settling {
			continue
		}
		theirs, n := words(o.Description), 0
		switch {
		case theirs == mine:
			n = 2
		case theirs != "" && mine != "" && (strings.HasPrefix(mine, theirs) || strings.HasPrefix(theirs, mine)):
			n = 1
		default:
			continue
		}
		if o.Amount == l.Amount {
			n += 2
		}
		if n > score {
			best, score = id, n
		}
	}
	return best
}

// sync gives what is new, changed and gone since the cursor. The last 90
// days are read each time and held against what was given of them; a first
// read then goes back, 90 days at a time, while there is anything.
func (x *Session) sync(ctx adapter.Context, cursor string) (bank.Page, error) {
	p, err := placeOf(cursor)
	if err != nil {
		return bank.Page{}, err
	}
	now := x.o.Now().UTC()
	first, before := now.AddDate(0, 0, 1-Window).Format(day), ""
	if p.Back != "" {
		back, err := time.Parse(day, p.Back)
		if err != nil {
			return bank.Page{}, connectors.Errorf(connectors.CodeInvalid, "that is not a cursor of this bank: begin again without one").NotRetryable()
		}
		before, first = p.Back, back.AddDate(0, 0, -Window).Format(day)
	}
	recent := before == ""
	if recent && p.Last != "" && p.Last < first {
		p.Left = Windows
	}
	set, err := x.ask(ctx, first, before, p.More)
	if err != nil {
		return bank.Page{}, err
	}
	out := bank.Page{Added: []bank.Line{}, Changed: []bank.Line{}, Removed: []string{}}
	room := func() bool { return len(out.Added)+len(out.Changed)+len(out.Removed) < PageSize }
	full := false
	lines := set.lines(p, now)
	here, some := map[string]bool{}, false
	for _, ls := range lines {
		for _, l := range ls {
			here[l.ID], some = true, true
		}
	}
	for _, account := range slices.Sorted(maps.Keys(lines)) {
		for _, l := range lines[account] {
			was, waits := p.Pending[l.ID]
			if waits && was == l || !waits && p.said(l) == hash(l) {
				continue
			}
			if !room() {
				full = true
				break
			}
			if p.forget(l.Account, l.ID) {
				out.Changed = append(out.Changed, l)
			} else {
				if !l.Pending && recent {
					if l.Settles = settles(l, p, here); l.Settles != "" {
						delete(p.Pending, l.Settles)
						out.Removed = append(out.Removed, l.Settles)
					}
				}
				out.Added = append(out.Added, l)
				l.Settles = ""
			}
			p.keep(l)
		}
	}
	if recent && !full {
		full = x.gone(p, set, lines, here, first, room, &out)
	}
	switch {
	case full:
		out.More = true
	case recent && p.Left > 1:
		p.Back, p.Left, out.More = first, p.Left-1, true
	case recent:
		p.Left = 0
	case some && p.Left > 1:
		p.Back, p.Left, out.More = first, p.Left-1, true
	default: // the first read has come to its end
		p.Back, p.Left = "", 0
	}
	if !full {
		p.before(now.AddDate(0, 0, 1-Window).Format(day))
	}
	if recent && !full {
		p.Last = now.Format(day)
	}
	p.More = full
	out.Cursor = p.String()
	return out, nil
}

// gone gives the lines there were and are no more, and whether some did not
// fit the page.
func (x *Session) gone(p place, set *accountSet, lines map[string][]bank.Line, here map[string]bool, first string, room func() bool, out *bank.Page) bool {
	whole := set.whole()
	missing := []bank.Line{}
	for id, l := range p.Pending {
		if whole[l.Account] && !here[id] {
			missing = append(missing, l)
		}
	}
	for account, days := range p.Known {
		// An account that gives no line at all is a bank in trouble that
		// does not say so, sooner than one that took everything back
		if !whole[account] || len(lines[account]) == 0 {
			continue
		}
		for d, ids := range days {
			for id := range ids {
				if d > first && !here[id] {
					missing = append(missing, bank.Line{ID: id, Account: account})
				}
			}
		}
	}
	slices.SortFunc(missing, func(a, b bank.Line) int { return strings.Compare(a.ID, b.ID) })
	for _, l := range missing {
		if !room() {
			return true
		}
		p.forget(l.Account, l.ID)
		out.Removed = append(out.Removed, l.ID)
	}
	return false
}
