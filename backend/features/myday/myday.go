// Package myday is myday.mine (forge 79c-1): one live view of today and
// tomorrow in every tenant a person belongs to. Each tenant is asked, as the
// person there, with queries of its own, and the answers are joined for the
// person's own connection and kept nowhere: not in a session, an activity
// history, a log or a chat, so that nothing of one tenant reaches what
// another keeps. An application adds a section of its own by marking one of
// its queries (apps.DaySection, 099-120).
package myday

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

var log = logging.In("identity").Tags("myday")

// Query is the live query's name.
const Query = "myday.mine"

// The queries asked in each tenant, beside those its own applications mark
// as sections of My day. This is the whole list: nothing else of another
// tenant is read for a member.
const (
	recordsQuery = "records.find" // of calCalendar and calOccurrence alone
	tasksQuery   = "tasks.myDay"
	noticesQuery = "notifications.mine"
)

// Tenant is a tenant the person belongs to.
type Tenant struct {
	ID       uint64
	Name     string
	Personal bool
	// Asks tells that it lets nobody in without two-factor sign-in, which
	// the person has not set up: it is named and nothing of it is read.
	Asks bool
}

// Deps are what the query reads.
type Deps struct {
	// Tenants lists the tenants a person belongs to: never one where they
	// are a guest or were let in to help.
	Tenants func(ctx context.Context, user uint64) ([]Tenant, error)
	// Sections gives changed the sections a tenant's applications add, at
	// once and whenever they change, until ctx ends; nil for none.
	Sections func(ctx context.Context, tenant uint64, changed func([]Section)) error
	// Subscriptions opens the tenants' queries.
	Subscriptions *subscribe.Subscriptions
	// Refresh is how often the tenants are read again when nothing says
	// that they changed (10 s by default).
	Refresh time.Duration
	// Settle is how long changes are gathered before one is sent (100 ms).
	Settle time.Duration
	// Patience is how long a tenant may take to answer before it is shown
	// as one that does not (10 s). What it says later is still shown.
	Patience time.Duration
}

// Section is one an application adds.
type Section struct {
	App    string
	Query  string // as the live core names it, <appId>.<name>
	Title  string
	Params []string // which of today, tomorrow and zone it takes
}

// How a part of a tenant's day stands.
const (
	Waiting = "waiting" // it has not answered yet
	Ready   = "ready"
	None    = "none"   // the application is not there, or not for them
	Silent  = "silent" // it does not answer
)

// Result is what the query gives.
type Result struct {
	Today    string `json:"today"`
	Tomorrow string `json:"tomorrow"`
	Tenants  []Day  `json:"tenants"`
}

// Day is one tenant's part of it.
type Day struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Personal bool   `json:"personal,omitempty"`
	Current  bool   `json:"current,omitempty"` // the one the person's session is in
	Asks     bool   `json:"asks,omitempty"`    // it asks for two-factor sign-in first

	Calendar      string   `json:"calendar"` // Waiting, Ready, None or Silent
	Events        []Event  `json:"events"`
	Tasks         string   `json:"tasks"`
	Due           []Task   `json:"due"`
	Notices       string   `json:"notices"`
	Notifications []Notice `json:"notifications"`
	// Sections are what its other applications add, by title. One that is
	// not for the person is left out.
	Sections []Part `json:"sections"`
}

// Part is an application's section.
type Part struct {
	App   string `json:"app"`
	Query string `json:"query"`
	Title string `json:"title"`
	State string `json:"state"` // Waiting, Ready or Silent
	Items []Item `json:"items"`
	// More is how many there are past those given.
	More int `json:"more,omitempty"`
}

// Item is one thing of an application's section.
type Item struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	Due    string `json:"due,omitempty"`  // a date, or an instant
	On     string `json:"on"`             // the day of the two it stands under
	Late   bool   `json:"late,omitempty"` // due before today
	Link   string `json:"link,omitempty"` // a workbench: link, in its tenant
}

// Event is one event of today or tomorrow.
type Event struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"` // empty when they may only see that the time is taken
	Start    string   `json:"start"`
	End      string   `json:"end"`
	AllDay   bool     `json:"allDay,omitempty"`
	Location string   `json:"location,omitempty"`
	Calendar string   `json:"calendar,omitempty"`
	On       []string `json:"on"`             // the days of the two it is on
	Link     string   `json:"link,omitempty"` // a workbench: link, in its tenant
}

// Task is a task due tomorrow or earlier.
type Task struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Due      string `json:"due"`
	Priority string `json:"priority,omitempty"`
	Link     string `json:"link"`
}

// Notice is an unread notification.
type Notice struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Body    string `json:"body,omitempty"`
	Link    string `json:"link,omitempty"`
	Created string `json:"created,omitempty"`
}

// maxNotices is how many unread notifications of a tenant are shown.
const maxNotices = 20

// maxItems is how many things an application's section shows in a tenant.
const maxItems = 50

// Contribute registers myday.mine.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: Query, Source: "myday"},
		Title:       "My day in every tenant",
		Description: "Today and tomorrow in every tenant the caller belongs to: {today, tomorrow, tenants: [{id, name, personal, current, asks, calendar, events: [{id, title, start, end, allDay, location, calendar, on, link}], tasks, due: [{id, title, due, priority, link}], notices, notifications: [{id, title, body, link, created}], sections: [{app, query, title, state, items: [{id, title, detail, due, on, late, link}], more}]}]}. sections are what other applications add (a query of theirs with day). calendar, tasks and notices say how that part stands: waiting, ready, none (no such application there) or silent (it does not answer). Only the person's own live connection may open it, never a page, graph or tool.",
		Params:      json.RawMessage(`{"type":"object","required":["today"],"properties":{"today":{"type":"string","description":"The person's date, 2026-12-29"},"zone":{"type":"string","description":"Their IANA time zone, UTC when left out"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"today":"2026-12-29","zone":"America/Chicago"}`)},
		Action:      "account.switchTenant",
		Resource:    func(features.Principal, json.RawMessage) string { return "app" },
		Direct:      true,
		Model:       live.ModelNever,
		Run:         func(f live.Feed) error { return run(f, deps()) },
	})
}

// days are the two days asked for.
type days struct {
	today, tomorrow string
	start, mid, end time.Time // in the person's zone
}

func daysOf(raw json.RawMessage) (days, error) {
	var a struct{ Today, Zone string }
	_ = json.Unmarshal(raw, &a)
	loc, err := time.LoadLocation(a.Zone)
	if err != nil {
		return days{}, log.Code("invalid_params").New("zone is not a time zone")
	}
	start, err := time.ParseInLocation(time.DateOnly, a.Today, loc)
	if err != nil {
		return days{}, log.Code("invalid_params").New("today is not a date")
	}
	mid, end := start.AddDate(0, 0, 1), start.AddDate(0, 0, 2)
	return days{today: a.Today, tomorrow: mid.Format(time.DateOnly), start: start, mid: mid, end: end}, nil
}

// on are the days of the two that an event is on. An all-day event is kept
// as whole days in UTC, and is on those dates whatever the person's zone.
func (d days) on(start, end time.Time, allDay bool) []string {
	var out []string
	if allDay {
		first, last := start.UTC().Format(time.DateOnly), end.UTC().Add(-time.Second).Format(time.DateOnly)
		for _, day := range []string{d.today, d.tomorrow} {
			if first <= day && day <= max(first, last) {
				out = append(out, day)
			}
		}
		return out
	}
	touches := func(from, to time.Time) bool {
		return start.Before(to) && (end.After(from) || start.Equal(from)) // one without length counts where it starts
	}
	if touches(d.start, d.mid) {
		out = append(out, d.today)
	}
	if touches(d.mid, d.end) {
		out = append(out, d.tomorrow)
	}
	return out
}

// day is one open myday.mine.
type day struct {
	f    live.Feed
	d    Deps
	user uint64
	here uint64
	days days

	mu      sync.Mutex
	tenants map[uint64]*tenant
	order   []Tenant
	poke    chan struct{} // something changed
	reread  chan struct{} // read the tenants again
}

// tenant is one tenant's open queries and what they last said.
type tenant struct {
	args   features.ServiceArgs
	cancel context.CancelFunc
	since  time.Time

	calendars, events, tasks, notices part
	// shown are the calendars the events are asked of, by id with names
	shown       map[string]string
	closeEvents context.CancelFunc
	sections    []*section
}

// section is an application's open section.
type section struct {
	Section
	part  part
	since time.Time
	close context.CancelFunc
}

// part is one query's last answer.
type part struct {
	value    any
	answered bool
	failed   bool // it has no such query, or refused it
	at       time.Time
	ask      func() // asks again, of a part that failed
}

func (p *part) set(v any, ok bool) {
	p.value, p.answered, p.failed, p.at = v, true, !ok, time.Now()
}

// again asks again what failed a while ago: an application may have been
// installed since, or their access to it given back.
func (p *part) again(after time.Duration) {
	if p.failed && p.ask != nil && time.Since(p.at) >= after {
		p.at = time.Now()
		p.ask()
	}
}

func run(f live.Feed, d Deps) error {
	if d.Refresh <= 0 {
		d.Refresh = 10 * time.Second
	}
	if d.Settle <= 0 {
		d.Settle = 100 * time.Millisecond
	}
	if d.Patience <= 0 {
		d.Patience = 10 * time.Second
	}
	two, err := daysOf(f.Params())
	if err != nil {
		return err
	}
	p := f.Args().Principal
	if p.Kind != features.PrincipalUser || p.UserID == 0 || p.Guest || d.Tenants == nil || d.Subscriptions == nil {
		f.Snapshot(Result{Today: two.today, Tomorrow: two.tomorrow, Tenants: []Day{}}, nil)
		<-f.Context().Done()
		return nil
	}
	h := &day{f: f, d: d, user: p.UserID, here: p.TenantID, days: two, tenants: map[uint64]*tenant{},
		poke: make(chan struct{}, 1), reread: make(chan struct{}, 1)}
	defer h.closeAll()
	if err := h.readTenants(); err != nil {
		return err
	}
	var last Result
	sent := false
	send := func() {
		r := h.result()
		if sent && reflect.DeepEqual(r, last) {
			return
		}
		if !sent {
			f.Snapshot(r, nil)
		} else {
			raw, _ := json.Marshal(r)
			f.Change(live.Delta{Op: "replace", Value: raw}, nil)
		}
		last, sent = r, true
	}
	read := func() {
		if err := h.readTenants(); err != nil {
			log.Warn(f.Context(), "reading a person's tenants: %v", err)
		}
	}
	send()
	tick := time.NewTicker(d.Refresh)
	defer tick.Stop()
	patience := time.After(d.Patience + d.Settle)
	var settle <-chan time.Time
	for {
		select {
		case <-f.Context().Done():
			return nil
		case <-tick.C:
			read()
			send()
		case <-patience:
			send()
		case <-h.reread:
			// their access somewhere changed: it is shown at once
			read()
			send()
		case <-h.poke:
			if settle == nil {
				settle = time.After(d.Settle)
			}
		case <-settle:
			settle = nil
			send()
		}
	}
}

func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// readTenants opens the queries of tenants the person came to belong to and
// closes those of tenants they no longer do.
func (h *day) readTenants() error {
	list, err := h.d.Tenants(h.f.Context(), h.user)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	keep := map[uint64]bool{}
	for _, t := range list {
		if t.Asks {
			continue // named, and nothing of it read
		}
		keep[t.ID] = true
		open := h.tenants[t.ID]
		if open == nil {
			h.open(t.ID)
			continue
		}
		for _, p := range []*part{&open.calendars, &open.events, &open.tasks, &open.notices} {
			p.again(h.d.Refresh * 3)
		}
		for _, s := range open.sections {
			s.part.again(h.d.Refresh * 3)
		}
	}
	for id, t := range h.tenants {
		if !keep[id] {
			t.cancel()
			delete(h.tenants, id)
		}
	}
	h.order = list
	return nil
}

// open starts a tenant's queries, as the person there; h.mu is held.
//
// They run on a context of their own, which holds nothing of the request
// that opened this: what they log belongs to the tenant asked, under a trace
// of its own, and never to the one the person's session is in.
func (h *day) open(id uint64) {
	who := logging.Trace(logging.NewTraceID()).User(strconv.FormatUint(h.user, 10)).Tenant(strconv.FormatUint(id, 10))
	ctx, cancel := context.WithCancel(logging.WithContext(context.Background(), who))
	stop := context.AfterFunc(h.f.Context(), cancel)
	context.AfterFunc(ctx, func() { stop() })
	t := &tenant{cancel: cancel, since: time.Now(),
		args: features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: h.user, TenantID: id}}}
	h.tenants[id] = t

	// What they may do there changed, such as that they were taken out
	if access := authz.WatchAccess(ctx, t.args.Principal); access != nil {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-access:
					signal(h.reread)
				}
			}
		}()
	}

	h.ask(t.args, &t.calendars, recordsQuery, map[string]any{"entity": "calCalendar", "limit": 200, "fields": []string{"name", "owner", "room", "kind", "sharedWith"}},
		func() { h.openEvents(t) })
	h.ask(t.args, &t.tasks, tasksQuery, map[string]any{"today": h.days.today}, nil)
	h.ask(t.args, &t.notices, noticesQuery, map[string]any{"unread": true, "limit": maxNotices}, nil)
	if h.d.Sections != nil {
		go func() {
			err := h.d.Sections(ctx, id, func(list []Section) {
				h.mu.Lock()
				if ctx.Err() == nil {
					h.openSections(t, list)
				}
				h.mu.Unlock()
				signal(h.poke)
			})
			if err != nil && ctx.Err() == nil {
				log.Warn(ctx, "reading the sections of a day: %v", err)
			}
		}()
	}
}

// openSections asks for the sections a tenant's applications add, keeping
// the open ones that are still there; h.mu is held.
func (h *day) openSections(t *tenant, list []Section) {
	was := t.sections
	t.sections = nil
	for _, s := range list {
		i := slices.IndexFunc(was, func(o *section) bool { return o.Query == s.Query && slices.Equal(o.Params, s.Params) })
		if i >= 0 {
			was[i].Section = s // it may have a new title
			t.sections = append(t.sections, was[i])
			was = slices.Delete(slices.Clone(was), i, i+1)
			continue
		}
		o := &section{Section: s, since: time.Now()}
		args := t.args
		args.Ctx, o.close = context.WithCancel(t.args.Context())
		params := map[string]any{}
		for _, p := range s.Params {
			switch p {
			case "today":
				params[p] = h.days.today
			case "tomorrow":
				params[p] = h.days.tomorrow
			case "zone":
				params[p] = h.days.start.Location().String()
			}
		}
		t.sections = append(t.sections, o)
		h.ask(args, &o.part, s.Query, params, nil)
	}
	for _, o := range was {
		o.close()
	}
}

// openEvents asks for the events of the calendars that are the person's,
// again when those change; h.mu is held.
func (h *day) openEvents(t *tenant) {
	shown := h.calendarsOf(t.calendars.value)
	if t.shown != nil && slices.Equal(keys(shown), keys(t.shown)) {
		t.shown = shown // one may have a new name
		return
	}
	t.shown = shown
	if t.closeEvents != nil {
		t.closeEvents()
		t.closeEvents = nil
	}
	t.events = part{}
	if len(shown) == 0 {
		t.events.answered = true
		return
	}
	args := t.args
	args.Ctx, t.closeEvents = context.WithCancel(t.args.Context())
	// all-day events are kept as whole days in UTC, so a day more each way
	from, to := h.days.start.AddDate(0, 0, -1).UTC().Format(time.RFC3339), h.days.end.AddDate(0, 0, 1).UTC().Format(time.RFC3339)
	h.ask(args, &t.events, recordsQuery, map[string]any{"entity": "calOccurrence", "limit": 500, "expand": []string{"event"}, "sort": []any{map[string]any{"field": "start"}},
		"filter": map[string]any{"and": []any{
			map[string]any{"field": "calendar", "op": "in", "value": keys(shown)},
			map[string]any{"field": "start", "op": "lt", "value": to},
			map[string]any{"field": "end", "op": "gte", "value": from},
		}}}, nil)
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// ask opens one of a tenant's queries for a part of its day and keeps each
// new answer there, then calls then, with h.mu held, until args' context
// ends.
func (h *day) ask(args features.ServiceArgs, p *part, query string, params any, then func()) {
	raw, _ := json.Marshal(params)
	open := func() {
		s := &sink{fn: func(v any, ok bool) {
			h.mu.Lock()
			if args.Context().Err() == nil {
				p.set(v, ok)
				if then != nil {
					then()
				}
			}
			h.mu.Unlock()
			signal(h.poke)
		}}
		// Aside, so that a tenant that is slow to answer holds up no other
		go func() {
			if fail := h.d.Subscriptions.Open(subscribe.OpenArgs{ServiceArgs: args, Query: query, Params: raw, Sink: s}); fail != nil {
				s.fn(nil, false)
			}
		}()
	}
	p.ask = open
	open()
}

func (h *day) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, t := range h.tenants {
		t.cancel()
	}
}

// sink keeps one query's value.
type sink struct {
	mu    sync.Mutex
	value any
	fn    func(v any, ok bool)
}

func (s *sink) Snapshot(data any, _ live.Position) {
	raw, _ := json.Marshal(data)
	var v any
	_ = json.Unmarshal(raw, &v)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.value = v
	s.fn(v, true)
}

func (s *sink) Change(d live.Delta, _ live.Position) {
	if d.Op == "reached" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.value = live.Apply(s.value, d)
	s.fn(s.value, true)
}

func (s *sink) Failed(features.ServiceResponse) { s.fn(nil, false) }
