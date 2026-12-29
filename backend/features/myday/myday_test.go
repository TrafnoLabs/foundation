package myday

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

const (
	ana   = uint64(7)
	acme  = uint64(5)
	home  = uint64(6)
	quiet = uint64(8)
)

// fake is a server of three tenants whose queries answer what is put there.
type fake struct {
	t    *testing.T
	subs *subscribe.Subscriptions

	mu      sync.Mutex
	tenants []Tenant
	// asked is every query run, as "tenant query"
	asked []string
	seen  []context.Context
	fails map[string]bool
	// sectionsOf is what follows the tenants' sections, none when nil
	sectionsOf func(context.Context, uint64, func([]Section)) error
	// sections tells a tenant's sections again
	sections map[uint64]func([]Section)
}

func (f *fake) follow(ctx context.Context, tenant uint64, changed func([]Section)) error {
	f.mu.Lock()
	f.sections[tenant] = changed
	f.mu.Unlock()
	if tenant == acme {
		changed([]Section{{App: "crm", Query: sectionQuery, Title: "Follow-ups", Params: []string{"tomorrow", "zone"}}})
	}
	<-ctx.Done()
	return ctx.Err()
}

const sectionQuery = "crm.myDay"

func rows(v ...map[string]any) map[string]any { return map[string]any{"records": v} }

func newFake(t *testing.T, tenants ...Tenant) *fake {
	f := &fake{t: t, tenants: tenants, fails: map[string]bool{}, sections: map[uint64]func([]Section){}}
	reg := extensions.NewRegistry()
	answer := func(id string, fn func(tenant uint64, params json.RawMessage) any) {
		live.Queries.Register(reg, live.Query{Descriptor: extensions.Descriptor{ID: id, Source: "test"}, Title: id, Description: id, Run: func(feed live.Feed) error {
			p := feed.Args().Principal
			f.mu.Lock()
			f.asked, f.seen = append(f.asked, fmt.Sprintf("%d %s", p.TenantID, id)), append(f.seen, feed.Context())
			failed := f.fails[fmt.Sprintf("%d %s", p.TenantID, id)]
			f.mu.Unlock()
			if p.Kind != features.PrincipalUser || p.UserID != ana || p.Guest {
				t.Errorf("%s was asked as %+v", id, p)
			}
			if failed {
				return fmt.Errorf("no")
			}
			if p.TenantID != quiet {
				feed.Snapshot(fn(p.TenantID, feed.Params()), nil)
			}
			<-feed.Context().Done()
			return nil
		}})
	}
	answer(recordsQuery, func(tenant uint64, params json.RawMessage) any {
		if strings.Contains(string(params), "calCalendar") {
			return rows(
				map[string]any{"_id": "mine", "name": "Ana", "owner": "7"},
				map[string]any{"_id": "team", "name": "Launch"},
				map[string]any{"_id": "bos", "name": "Bo", "owner": "9"},
				map[string]any{"_id": "shown", "name": "Cy", "owner": "10", "sharedWith": []any{map[string]any{"user": "7", "level": "freeBusy"}}},
				map[string]any{"_id": "room", "name": "Room 1", "room": true},
				map[string]any{"_id": "plan", "name": "Planner", "owner": "7", "kind": "planner"})
		}
		var q struct {
			Filter struct {
				And []struct {
					Field string
					Value any
				}
			}
		}
		_ = json.Unmarshal(params, &q)
		if got := fmt.Sprint(q.Filter.And[0].Value); got != "[mine shown team]" {
			t.Errorf("events were asked of %s", got)
		}
		ev := func(id, cal, start, end, title string, all bool) map[string]any {
			m := map[string]any{"_id": id, "event": "e" + id, "calendar": cal, "start": start, "end": end, "allDay": all}
			if title != "" {
				m["_expanded"] = map[string]any{"event": map[string]any{"title": title, "location": "Here"}}
			}
			return m
		}
		return rows(
			ev("yesterday", "mine", "2026-12-28T20:00:00Z", "2026-12-28T21:00:00Z", "Past", false),
			ev("day", "team", "2026-12-29T00:00:00Z", "2026-12-30T00:00:00Z", "All day", true),
			ev("late", "mine", "2026-12-30T04:00:00Z", "2026-12-30T08:00:00Z", "Over midnight", false), // 10 PM to 2 AM in Chicago
			ev("taken", "shown", "2026-12-30T15:00:00Z", "2026-12-30T16:00:00Z", "", false),
			ev("after", "mine", "2026-12-31T00:00:00Z", "2027-01-01T00:00:00Z", "New Year's Eve", true))
	})
	answer(tasksQuery, func(tenant uint64, params json.RawMessage) any {
		if string(params) != `{"today":"2026-12-29"}` {
			t.Errorf("tasks were asked %s", params)
		}
		return map[string]any{
			"due":   []any{map[string]any{"id": "t2", "title": "Today", "due": "2026-12-29", "priority": "none"}, map[string]any{"id": "t1", "title": "Late", "due": "2026-12-01", "priority": "high"}},
			"later": []any{map[string]any{"id": "t3", "title": "Tomorrow", "due": "2026-12-30"}, map[string]any{"id": "t4", "title": "Next week", "due": "2027-01-05"}, map[string]any{"id": "t5", "title": "Some day", "due": ""}}}
	})
	answer(noticesQuery, func(tenant uint64, _ json.RawMessage) any {
		return rows(map[string]any{"_id": "n1", "title": fmt.Sprintf("From %d", tenant), "link": "workbench:x/1", "created": "2026-12-29T10:00:00Z"})
	})
	answer(sectionQuery, func(_ uint64, params json.RawMessage) any {
		if string(params) != `{"tomorrow":"2026-12-30","zone":"America/Chicago"}` {
			t.Errorf("a section was asked %s", params)
		}
		items := []any{
			map[string]any{"id": "u", "title": "Some time"},
			map[string]any{"id": "n", "title": "Tomorrow", "due": "2026-12-31T05:59:00Z"}, // 11:59 PM in Chicago
			map[string]any{"id": "x", "title": "After", "due": "2026-12-31T06:00:00Z"},
			map[string]any{"id": "l", "title": "Late", "due": "2026-12-29T05:00:00Z", "link": "workbench:crmContact/1", "detail": "Bo"},
			map[string]any{"id": "d", "title": "Today", "due": "2026-12-29", "link": "https://example.com"},
			map[string]any{"id": "", "title": "Nothing"}}
		for i := range maxItems {
			items = append(items, map[string]any{"id": fmt.Sprint(i), "title": "Many"})
		}
		return map[string]any{"items": items}
	})
	f.subs = subscribe.New(nil, reg)
	Contribute(reg, func() Deps {
		return Deps{Subscriptions: f.subs, Sections: f.sectionsOf, Refresh: 100 * time.Millisecond, Settle: 10 * time.Millisecond, Patience: 300 * time.Millisecond,
			Tenants: func(context.Context, uint64) ([]Tenant, error) {
				f.mu.Lock()
				defer f.mu.Unlock()
				return slices.Clone(f.tenants), nil
			}}
	})
	return f
}

type last struct {
	mu   sync.Mutex
	r    Result
	n    int
	fail *features.ServiceResponse
}

func (l *last) Snapshot(v any, _ live.Position) { raw, _ := json.Marshal(v); l.set(raw) }
func (l *last) Change(d live.Delta, _ live.Position) {
	if d.Op == "replace" {
		l.set(d.Value)
	}
}
func (l *last) Failed(r features.ServiceResponse) { l.mu.Lock(); l.fail = &r; l.mu.Unlock() }
func (l *last) set(raw json.RawMessage) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.r = Result{}
	_ = json.Unmarshal(raw, &l.r)
	l.n++
}

func (l *last) until(t *testing.T, what string, ok func(Result) bool) Result {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		l.mu.Lock()
		r := l.r
		l.mu.Unlock()
		if ok(r) {
			return r
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %+v", what, r)
		}
	}
}

func (f *fake) open(ctx context.Context) *last {
	f.t.Helper()
	l := &last{}
	ctx = logging.WithContext(ctx, logging.Trace("outer").User("7").Tenant("5"))
	args := features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: ana, TenantID: acme}}
	if fail := f.subs.Open(subscribe.OpenArgs{ServiceArgs: args, Query: Query, Params: json.RawMessage(`{"today":"2026-12-29","zone":"America/Chicago"}`), Sink: l, Direct: true}); fail != nil {
		f.t.Fatal(fail.Message)
	}
	return l
}

func allReady(r Result) bool {
	for _, d := range r.Tenants {
		if !d.Asks && (d.Calendar != Ready || d.Tasks != Ready || d.Notices != Ready) {
			return false
		}
	}
	return len(r.Tenants) > 0
}

// Both tenants' day on one screen: each part as its tenant gave it.
func TestJoined(t *testing.T) {
	f := newFake(t, Tenant{ID: acme, Name: "Acme"}, Tenant{ID: home, Name: "Home", Personal: true}, Tenant{ID: 9, Name: "Strict", Asks: true})
	l := f.open(t.Context())
	r := l.until(t, "both tenants' day", allReady)
	if r.Today != "2026-12-29" || r.Tomorrow != "2026-12-30" || len(r.Tenants) != 3 {
		t.Fatalf("%+v", r)
	}
	a, h, s := r.Tenants[0], r.Tenants[1], r.Tenants[2]
	if !a.Current || a.Personal || h.Current || !h.Personal {
		t.Errorf("whose is whose: %+v %+v", a, h)
	}
	if !s.Asks || s.Calendar != None || len(s.Events)+len(s.Due)+len(s.Notifications) != 0 {
		t.Errorf("a tenant that asks for a second step first: %+v", s)
	}
	var evs []string
	for _, e := range a.Events {
		evs = append(evs, fmt.Sprintf("%s|%s|%s|%s", e.Title, e.Calendar, strings.Join(e.On, ","), e.Link))
	}
	want := []string{"All day|Launch|2026-12-29|workbench:calEvent/eday", "Over midnight|Ana|2026-12-29,2026-12-30|workbench:calEvent/elate", "|Cy|2026-12-30|"}
	if !slices.Equal(evs, want) {
		t.Errorf("events\n got %q\nwant %q", evs, want)
	}
	var due []string
	for _, d := range a.Due {
		due = append(due, d.Title+"|"+d.Priority)
	}
	if !slices.Equal(due, []string{"Late|high", "Today|", "Tomorrow|"}) {
		t.Errorf("due %q", due)
	}
	if a.Notifications[0].Title != "From 5" || h.Notifications[0].Title != "From 6" {
		t.Errorf("notifications %+v %+v", a.Notifications, h.Notifications)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, q := range f.asked {
		if strings.HasPrefix(q, "9 ") {
			t.Errorf("a tenant that asks was read: %s", q)
		}
		// what a tenant's queries log is that tenant's, with a trace of its own
		tenant, _ := logging.Who(f.seen[i])
		if !strings.HasPrefix(q, tenant+" ") || logging.TraceFrom(f.seen[i]) == "outer" {
			t.Errorf("%s ran under tenant %s, trace %s", q, tenant, logging.TraceFrom(f.seen[i]))
		}
	}
}

// Only the person's own connection opens it.
func TestDirectOnly(t *testing.T) {
	f := newFake(t, Tenant{ID: acme, Name: "Acme"})
	args := features.ServiceArgs{Ctx: t.Context(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: ana, TenantID: acme}}
	params := json.RawMessage(`{"today":"2026-12-29"}`)
	if fail := f.subs.Open(subscribe.OpenArgs{ServiceArgs: args, Query: Query, Params: params, Sink: &last{}}); fail == nil || fail.ErrorCode != "direct_only" {
		t.Errorf("a page opened it: %+v", fail)
	}
	if v, _, fail := f.subs.Once(args, Query, params); fail == nil || fail.ErrorCode != "direct_only" {
		t.Errorf("a graph read it: %+v %+v", v, fail)
	}
	args.Principal.Guest = true
	if fail := f.subs.Open(subscribe.OpenArgs{ServiceArgs: args, Query: Query, Params: params, Sink: &last{}, Direct: true}); fail == nil || fail.ErrorCode != "not_for_guests" {
		t.Errorf("a guest opened it: %+v", fail)
	}
	if len(f.asked) != 0 {
		t.Errorf("a tenant was asked: %v", f.asked)
	}
}

// What an application adds is asked as the person, sorted into the two days,
// and follows the application as it changes or goes.
func TestSections(t *testing.T) {
	f := newFake(t, Tenant{ID: acme, Name: "Acme"}, Tenant{ID: home, Name: "Home"})
	f.sectionsOf = f.follow
	l := f.open(t.Context())
	ready := func(r Result) bool {
		return len(r.Tenants) == 2 && len(r.Tenants[0].Sections) == 1 && r.Tenants[0].Sections[0].State == Ready
	}
	r := l.until(t, "a section", ready)
	s := r.Tenants[0].Sections[0]
	if s.App != "crm" || s.Title != "Follow-ups" || len(s.Items) != maxItems || s.More != 4 || len(r.Tenants[1].Sections) != 0 {
		t.Errorf("%d items, %d more: %+v", len(s.Items), s.More, s)
	}
	want := []Item{
		{ID: "l", Title: "Late", Detail: "Bo", Due: "2026-12-29T05:00:00Z", On: "2026-12-29", Late: true, Link: "workbench:crmContact/1"},
		{ID: "d", Title: "Today", Due: "2026-12-29", On: "2026-12-29"},
		{ID: "n", Title: "Tomorrow", Due: "2026-12-31T05:59:00Z", On: "2026-12-30"},
		{ID: "u", Title: "Some time", On: "2026-12-29"}}
	if got := s.Items[:4]; !slices.Equal(got, want) {
		t.Errorf("items: %+v", got)
	}

	tell := func(list ...Section) {
		f.mu.Lock()
		fn := f.sections[acme]
		f.mu.Unlock()
		fn(list)
	}
	asked := func() (n int) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, q := range f.asked {
			if strings.HasSuffix(q, sectionQuery) {
				n++
			}
		}
		return n
	}
	tell(Section{App: "crm", Query: sectionQuery, Title: "Calls", Params: []string{"tomorrow", "zone"}})
	l.until(t, "a new title", func(r Result) bool { return ready(r) && r.Tenants[0].Sections[0].Title == "Calls" })
	if n := asked(); n != 1 {
		t.Errorf("a new title asked again: %d times", n)
	}
	tell()
	l.until(t, "none once uninstalled", func(r Result) bool { return len(r.Tenants) == 2 && len(r.Tenants[0].Sections) == 0 })
	// One that is not for the person is left out, not shown as broken
	tell(Section{App: "x", Query: "x.gone", Title: "Gone"}, Section{App: "crm", Query: sectionQuery, Title: "Follow-ups", Params: []string{"tomorrow", "zone"}})
	l.until(t, "one of two", func(r Result) bool { return ready(r) && r.Tenants[0].Sections[0].Title == "Follow-ups" })
}

// A section that does not answer is said to be silent.
func TestSilentSection(t *testing.T) {
	f := newFake(t, Tenant{ID: quiet, Name: "Quiet"})
	f.sectionsOf = func(ctx context.Context, _ uint64, changed func([]Section)) error {
		changed([]Section{{App: "crm", Query: sectionQuery, Title: "Follow-ups"}})
		return nil
	}
	l := f.open(t.Context())
	l.until(t, "a section waiting", func(r Result) bool {
		return len(r.Tenants) == 1 && len(r.Tenants[0].Sections) == 1 && r.Tenants[0].Sections[0].State == Waiting
	})
	l.until(t, "a silent section", func(r Result) bool { return r.Tenants[0].Sections[0].State == Silent })
}

// A tenant that does not answer is said to be silent, and the rest stay.
func TestSilent(t *testing.T) {
	f := newFake(t, Tenant{ID: acme, Name: "Acme"}, Tenant{ID: quiet, Name: "Quiet"})
	r := f.open(t.Context()).until(t, "the silent tenant", func(r Result) bool { return len(r.Tenants) == 2 && r.Tenants[1].Tasks == Silent })
	if a := r.Tenants[0]; a.Tasks != Ready || len(a.Due) != 3 || r.Tenants[1].Calendar != Silent {
		t.Errorf("%+v", r)
	}
}

// Out of a tenant, its part goes and its queries end; what is not installed
// is asked again later.
func TestLeft(t *testing.T) {
	f := newFake(t, Tenant{ID: acme, Name: "Acme"}, Tenant{ID: home, Name: "Home"})
	f.fails["6 "+tasksQuery] = true
	ctx, cancel := context.WithCancel(t.Context())
	l := f.open(ctx)
	l.until(t, "no tasks at home", func(r Result) bool {
		return len(r.Tenants) == 2 && r.Tenants[1].Tasks == None && r.Tenants[1].Calendar == Ready
	})
	f.mu.Lock()
	f.fails = map[string]bool{}
	f.mu.Unlock()
	l.until(t, "tasks installed at home", func(r Result) bool { return r.Tenants[1].Tasks == Ready })
	f.mu.Lock()
	f.tenants = f.tenants[:1]
	f.mu.Unlock()
	l.until(t, "home gone", func(r Result) bool { return len(r.Tenants) == 1 && r.Tenants[0].Name == "Acme" })
	open := func() (n [2]int) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for i, q := range f.asked {
			if f.seen[i].Err() == nil {
				if strings.HasPrefix(q, "6 ") {
					n[1]++
				} else {
					n[0]++
				}
			}
		}
		return n
	}
	if n := open(); n != [2]int{4, 0} {
		t.Errorf("open queries by tenant: %v", n)
	}
	cancel()
	for deadline := time.Now().Add(2 * time.Second); open() != [2]int{}; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("still open: %v", open())
		}
	}
}

func TestBadDays(t *testing.T) {
	for _, bad := range []string{`{"today":"tomorrow"}`, `{"today":"2026-12-29","zone":"Mars/Base"}`} {
		if _, err := daysOf(json.RawMessage(bad)); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
	// a day of 23 hours
	d, err := daysOf(json.RawMessage(`{"today":"2027-03-14","zone":"America/Chicago"}`))
	if err != nil || d.mid.Sub(d.start) != 23*time.Hour || d.tomorrow != "2027-03-15" {
		t.Errorf("%+v %v", d, err)
	}
}
