package people_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	calendarapp "github.com/SgtFlame/foundation/backend/features/calendar/app"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/people"
	"github.com/SgtFlame/foundation/backend/features/records"
)

const (
	dee    uint64 = 5
	nobody uint64 = 6 // has no profile
)

type person struct {
	User          string         `json:"user"`
	State         string         `json:"state"`
	Label         string         `json:"label"`
	Until         string         `json:"until"`
	LocalTime     string         `json:"localTime"`
	Zone          string         `json:"zone"`
	ZoneSet       bool           `json:"zoneSet"`
	Away          map[string]any `json:"away"`
	Status        map[string]any `json:"status"`
	Meeting       map[string]any `json:"meeting"`
	CalendarKnown bool           `json:"calendarKnown"`
}

func decodePeople(t *testing.T, v any) map[string]person {
	t.Helper()
	raw, _ := json.Marshal(v)
	var out struct{ People []person }
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	m := map[string]person{}
	for _, p := range out.People {
		m[p.User] = p
	}
	return m
}

// availability runs people.availability once, as someone.
func (f *fixture) availability(as uint64, users ...uint64) map[string]person {
	f.t.Helper()
	ids := make([]string, len(users))
	for i, u := range users {
		ids[i] = fmt.Sprint(u)
	}
	raw, _ := json.Marshal(map[string]any{"users": ids})
	v, _, fail := f.subs.Once(user(as), "people.availability", raw)
	if fail != nil {
		f.t.Fatalf("people.availability as %d: %s", as, fail.Message)
	}
	return decodePeople(f.t, v)
}

// installCalendar installs the calendar library app's entity types and
// roles, without its graphs: enough to hold calendars and occurrences
// written here as the app would write them.
func (f *fixture) installCalendar() {
	f.t.Helper()
	d, err := calendarapp.Document()
	if err != nil {
		f.t.Fatal(err)
	}
	d.Manifest.Commands, d.Manifest.Triggers, d.Manifest.Tools = nil, nil, nil
	d.Parts.Graphs = nil
	// Nor the Tasks app's types, which the planner role reads
	theirs := func(e string) bool { return e == "taskItem" || e == "tasksProject" }
	d.Manifest.Entities = slices.DeleteFunc(d.Manifest.Entities, theirs)
	for i, r := range d.Manifest.Roles {
		d.Manifest.Roles[i].Actions = slices.DeleteFunc(r.Actions, func(a string) bool { return theirs(strings.TrimSuffix(strings.TrimPrefix(a, "entity:"), ".read")) })
	}
	svc := features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(features.LocalTenantID)}
	if resp := f.svc.Import(appservice.ImportArgs{ServiceArgs: svc, Document: d}); resp.Common.Code >= 300 {
		raw, _ := json.Marshal(resp)
		f.t.Fatalf("import the calendar: %s", raw)
	}
	raw, _ := json.Marshal(map[string]any{"version": 1})
	if res := f.bus.Execute(bus.Request{ServiceArgs: svc, ID: "calendar-install", Type: "app.install", Target: calendarapp.AppID, Args: raw}); res.Common.Code >= 300 {
		f.t.Fatalf("install the calendar: %s", res.Common.Message)
	}
}

// asCalendar writes a record as the calendar app does.
func (f *fixture) asCalendar(entity, id string, values map[string]any) {
	f.t.Helper()
	as := features.ServiceArgs{Ctx: context.Background(), Principal: features.AppPrincipal(features.LocalTenantID, calendarapp.AppID)}
	var res bus.Result
	eventually(f.t, "the calendar writes "+entity, 5*time.Second, func() bool {
		res = f.doAs(as, "record.create", id, map[string]any{"entity": entity, "values": values})
		return res.Common.Code < 300
	})
	f.settle()
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

var allWeek = func() map[string]any {
	h := map[string]any{}
	for _, d := range []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"} {
		h[d] = []any{map[string]any{"start": "00:00", "end": "24:00"}}
	}
	return h
}()

// Forge 26l-2b: each person's state is the first of away, do not
// disturb, outside their working hours (in their own zone), in a meeting
// on a calendar of theirs the viewer may see, else available; with when
// it ends, their local time and zone. Nobody sees a meeting on a calendar
// they may not see, and a person without a profile has the default hours.
func TestAvailability(t *testing.T) {
	f := setup(t)
	sid := func(u uint64) string { return fmt.Sprint(u) }
	now := time.Now()

	// Ana works around the clock in Tokyo
	f.okOn(ana, "people.profile.update", people.EntityProfile, sid(ana), map[string]any{"set": map[string]any{"zone": "Asia/Tokyo", "workingHours": allWeek}})
	// Bo works in Chicago only on a day that is not today there
	chicago, _ := time.LoadLocation("America/Chicago")
	other := now.In(chicago).AddDate(0, 0, 2)
	day := strings.ToLower(other.Format("Mon"))
	f.okOn(bo, "people.profile.update", people.EntityProfile, sid(bo), map[string]any{"set": map[string]any{"zone": "America/Chicago",
		"workingHours": map[string]any{day: []any{map[string]any{"start": "09:30", "end": "17:00"}}}}})
	// Dee is away for two days
	f.okOn(dee, "people.away.add", people.EntityAway, "deeAway", map[string]any{"start": stamp(now.Add(-time.Hour)), "end": stamp(now.Add(48 * time.Hour)), "message": "At a conference", "cover": sid(ana)})

	got := f.availability(bo, ana, bo, dee, nobody)
	if a := got[sid(ana)]; a.State != "available" || a.Zone != "Asia/Tokyo" || !a.ZoneSet || !strings.HasPrefix(a.Label, "Available") {
		t.Fatalf("Ana: %+v", a)
	}
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	if lt := got[sid(ana)].LocalTime; lt != time.Now().In(tokyo).Format("15:04") && lt != now.In(tokyo).Format("15:04") {
		t.Fatalf("Ana's local time %s, Tokyo is %s", lt, time.Now().In(tokyo).Format("15:04"))
	}
	b := got[sid(bo)]
	back, err := time.Parse(time.RFC3339, b.Until)
	if b.State != "off" || err != nil || back.In(chicago).Format("Mon 15:04") != other.Format("Mon")+" 09:30" || !strings.Contains(b.Label, "back") {
		t.Fatalf("Bo: %+v, want off until %s 09:30 Chicago", b, other.Format("Mon"))
	}
	if d := got[sid(dee)]; d.State != "away" || d.Until != stamp(now.Add(48*time.Hour)) || d.Away["message"] != "At a conference" || d.Away["cover"] != sid(ana) {
		t.Fatalf("Dee: %+v", d)
	}
	if n := got[sid(nobody)]; n.Zone != "UTC" || n.ZoneSet || (n.State != "available" && n.State != "off") {
		t.Fatalf("someone without a profile: %+v", n)
	}

	// Do not disturb comes before working hours; a custom status goes with the state
	f.okOn(ana, "people.status.set", people.EntityProfile, sid(ana), map[string]any{"kind": "dnd", "until": stamp(now.Add(time.Hour))})
	if a := f.availability(bo, ana)[sid(ana)]; a.State != "dnd" || !strings.HasPrefix(a.Label, "Do not disturb until") || a.Status["kind"] != "dnd" {
		t.Fatalf("Ana in do not disturb: %+v", a)
	}
	f.okOn(ana, "people.status.set", people.EntityProfile, sid(ana), map[string]any{"kind": "custom", "emoji": "🍜", "text": "Lunch"})
	if a := f.availability(bo, ana)[sid(ana)]; a.State != "available" || !strings.HasSuffix(a.Label, "· 🍜 Lunch") {
		t.Fatalf("Ana with a custom status: %+v", a)
	}

	// Without the Calendar app, nobody's calendar is known
	if a := f.availability(owner, ana)[sid(ana)]; a.CalendarKnown {
		t.Fatalf("a calendar is known without the Calendar app: %+v", a)
	}

	// Ana is in a meeting on her own calendar
	f.installCalendar()
	f.asCalendar(calendarapp.EntityCalendar, "anaCal", map[string]any{"name": "Ana", "zone": "Asia/Tokyo", "owner": sid(ana)})
	f.asCalendar(calendarapp.EntityEvent, "standup", map[string]any{"calendar": "anaCal", "title": "Standup", "start": stamp(now.Add(-10 * time.Minute)), "end": stamp(now.Add(20 * time.Minute)), "zone": "Asia/Tokyo"})
	f.asCalendar(calendarapp.EntityOccurrence, "standup1", map[string]any{"event": "standup", "calendar": "anaCal", "start": stamp(now.Add(-10 * time.Minute)), "end": stamp(now.Add(20 * time.Minute))})
	// the tenant's Owner sees it, with its title
	if a := f.availability(owner, ana)[sid(ana)]; a.State != "busy" || !a.CalendarKnown || a.Until != stamp(now.Add(20*time.Minute)) || !strings.HasPrefix(a.Label, "In Standup until") {
		t.Fatalf("Ana in a meeting, as the Owner: %+v", a)
	}
	// Bo, who may not see her calendar, does not
	if a := f.availability(bo, ana)[sid(ana)]; a.State != "available" || a.CalendarKnown || a.Meeting != nil {
		t.Fatalf("Ana as Bo, without her calendar: %+v", a)
	}
	// shared with him for free/busy, he sees when, never what
	var role uint64
	eventually(t, "the calendar's free/busy role", 5*time.Second, func() bool {
		all, _ := f.pol.Roles()
		for _, r := range all {
			if r.App == calendarapp.AppID && r.AppRole == "calFreeBusy" {
				role = r.ID
				return true
			}
		}
		return false
	})
	if _, err := f.pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: bo, RoleID: role, Resource: authz.RecordResource(records.Resource(user(bo).Principal, calendarapp.EntityCalendar), "anaCal"), By: owner}); err != nil {
		t.Fatal(err)
	}
	f.pol.Changed()
	if a := f.availability(bo, ana)[sid(ana)]; a.State != "busy" || !a.CalendarKnown || !strings.HasPrefix(a.Label, "In a meeting until") || a.Meeting["title"] != "" {
		t.Fatalf("Ana as Bo, free/busy: %+v", a)
	}

	// The tool answers the same
	out := f.tool(user(bo), "people.availability", map[string]any{"users": []any{sid(dee)}})
	if d := decodePeople(t, out["people"])[sid(dee)]; d.State != "away" {
		t.Fatalf("the tool: %v", out)
	}
}

type availabilitySink struct{ got chan any }

func (s *availabilitySink) Snapshot(data any, _ live.Position) { s.got <- data }
func (s *availabilitySink) Change(d live.Delta, _ live.Position) {
	var v any
	_ = json.Unmarshal(d.Value, &v)
	s.got <- v
}
func (s *availabilitySink) Failed(resp features.ServiceResponse) { s.got <- resp.Message }

// The query runs again when the clock changes its answer, though no
// record changed: do not disturb ends on its own.
func TestAvailabilityFollowsTheClock(t *testing.T) {
	f := setup(t)
	sid := fmt.Sprint(ana)
	f.okOn(ana, "people.profile.update", people.EntityProfile, sid, map[string]any{"set": map[string]any{"zone": "Europe/Berlin", "workingHours": allWeek}})
	f.okOn(ana, "people.status.set", people.EntityProfile, sid, map[string]any{"kind": "dnd", "until": stamp(time.Now().Add(2 * time.Second))})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	as := user(bo)
	as.Ctx = ctx
	s := &availabilitySink{got: make(chan any, 8)}
	if fail := f.subs.Open(subscribe.OpenArgs{ServiceArgs: as, Query: "people.availability", Params: json.RawMessage(`{"users":["` + sid + `"]}`), Sink: s}); fail != nil {
		t.Fatal(fail.Message)
	}
	next := func() person {
		select {
		case v := <-s.got:
			return decodePeople(t, v)[sid]
		case <-time.After(8 * time.Second):
			t.Fatal("no answer")
			return person{}
		}
	}
	if a := next(); a.State != "dnd" {
		t.Fatalf("first: %+v", a)
	}
	if a := next(); a.State != "available" {
		t.Fatalf("after do not disturb ended: %+v", a)
	}
}

// people.hours gives the zones, hours and away periods in a window of
// those who have a profile or away periods, which Calendar's free time
// reads first (forge 26l-2c).
func TestHours(t *testing.T) {
	f := setup(t)
	f.okOn(ana, "people.profile.update", people.EntityProfile, fmt.Sprint(ana), map[string]any{"set": map[string]any{"zone": "Europe/Paris", "workingHours": allWeek}})
	f.okOn(bo, "people.away.add", people.EntityAway, "inWindow", map[string]any{"start": "2027-03-01T00:00:00Z", "end": "2027-03-03T00:00:00Z"})
	f.okOn(bo, "people.away.add", people.EntityAway, "later", map[string]any{"start": "2027-05-01T00:00:00Z", "end": "2027-05-03T00:00:00Z"})
	raw, _ := json.Marshal(map[string]any{"users": []string{fmt.Sprint(ana), fmt.Sprint(bo), fmt.Sprint(nobody)}, "from": "2027-02-28T00:00:00Z", "to": "2027-03-10T00:00:00Z"})
	v, _, fail := f.subs.Once(user(dee), "people.hours", raw)
	if fail != nil {
		t.Fatal(fail.Message)
	}
	out, _ := json.Marshal(v)
	var got struct {
		People []struct {
			User, Zone   string
			WorkingHours map[string]any
			Away         []map[string]any
		}
	}
	_ = json.Unmarshal(out, &got)
	if len(got.People) != 2 || got.People[0].Zone != "Europe/Paris" || len(got.People[0].WorkingHours) != 7 || got.People[1].Zone != "" || len(got.People[1].Away) != 1 || got.People[1].Away[0]["start"] != "2027-03-01T00:00:00Z" {
		t.Fatalf("people.hours: %s", out)
	}
}
