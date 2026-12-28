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
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/people"
)

type holidays struct {
	Days []struct{ Date, Name, Holiday, Moved string }
	// Holidays are as they are kept
	Holidays []struct {
		ID, Name, Date, Repeats, Observed string
		Days                              int
	}
}

func (h holidays) dates() []string {
	out := []string{}
	for _, d := range h.Days {
		out = append(out, d.Date)
	}
	return out
}

func (f *fixture) once(as features.ServiceArgs, query string, params, into any) {
	f.t.Helper()
	raw, _ := json.Marshal(params)
	v, _, fail := f.subs.Once(as, query, raw)
	if fail != nil {
		f.t.Fatalf("%s: %s", query, fail.Message)
	}
	out, _ := json.Marshal(v)
	if err := json.Unmarshal(out, into); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) holidays(as features.ServiceArgs, from, to string) holidays {
	f.t.Helper()
	var h holidays
	f.once(as, "people.holidays", map[string]any{"from": from, "to": to}, &h)
	return h
}

// The tenant's holidays (forge 26l-5) are kept by its Owner and People
// managers, read by every member and by any app, and leave
// everybody's working hours.
func TestHolidays(t *testing.T) {
	f := setup(t)
	f.okOn(owner, "people.holiday.add", people.EntityHoliday, "thanks", map[string]any{"name": " Thanksgiving Day ", "date": "2026-11-26", "repeats": "weekday"})
	f.okOn(owner, "people.holiday.add", people.EntityHoliday, "fourth", map[string]any{"name": "Independence Day", "date": "2026-07-04", "repeats": "yearly", "observed": "nearest"})
	f.okOn(owner, "people.holiday.add", people.EntityHoliday, "closed", map[string]any{"name": "Closed", "date": "2026-12-24", "until": "2027-01-01"})

	h := f.holidays(user(bo), "2026-07-01", "2026-12-26")
	if !slices.Equal(h.dates(), []string{"2026-07-03", "2026-11-26", "2026-12-24", "2026-12-25", "2026-12-26"}) {
		t.Fatalf("the dates off: %+v", h.Days)
	}
	if d := h.Days[0]; d.Holiday != "fourth" || d.Name != "Independence Day" || d.Moved != "2026-07-04" {
		t.Errorf("the Fourth of July: %+v", d)
	}
	if len(h.Holidays) != 3 || h.Holidays[1].ID != "thanks" || h.Holidays[1].Name != "Thanksgiving Day" || h.Holidays[1].Observed != "same" || h.Holidays[2].Days != 9 {
		t.Errorf("as kept: %+v", h.Holidays)
	}
	if got := f.holidays(user(bo), "2027-11-01", "2027-11-30").dates(); !slices.Equal(got, []string{"2027-11-25"}) {
		t.Errorf("a year later: %v", got)
	}
	if _, _, fail := f.subs.Once(guest(gus), "people.holidays", json.RawMessage(`{}`)); fail == nil {
		t.Error("a guest opened the query, which its app does not mark for guests")
	}

	// Only those who keep them change them
	f.refused(user(ana), "people.holiday.add", "mine", map[string]any{"name": "My day", "date": "2026-08-01"}, "access_denied")
	f.refused(user(ana), "people.holiday.remove", "thanks", map[string]any{}, "access_denied")
	f.refused(user(ana), "record.create", "raw", map[string]any{"entity": people.EntityHoliday, "values": map[string]any{"name": "My day", "date": "2026-08-01"}}, "")
	f.grantApp(ana, "manager")
	f.okOn(ana, "people.holiday.add", people.EntityHoliday, "party", map[string]any{"name": "Party", "date": "2026-08-07"})

	for _, bad := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"name": " ", "date": "2026-08-01"}, "give the holiday a name"},
		{map[string]any{"name": "X", "date": "2026-02-29"}, "the date is a day"},
		{map[string]any{"name": "X", "date": "2100-02-29"}, "the date is a day"},
		{map[string]any{"name": "X", "date": "Friday"}, "the date is a day"},
		{map[string]any{"name": "X", "date": "2026-08-02", "until": "2026-08-01"}, "the last day is not before the first"},
		{map[string]any{"name": "X", "date": "2026-08-02", "until": "2028-08-01"}, "at most a year"},
		{map[string]any{"name": "X", "date": "2026-08-02", "until": "soon"}, "the last day is a day"},
	} {
		f.refused(user(owner), "people.holiday.add", "bad", bad.args, bad.want)
	}
	f.okOn(owner, "people.holiday.add", people.EntityHoliday, "leap", map[string]any{"name": "Leap", "date": "2028-02-29"})
	f.refused(user(owner), "people.holiday.add", "thanks", map[string]any{"name": "Again", "date": "2026-08-01"}, "already a holiday")
	f.refused(user(owner), "people.holiday.update", "none", map[string]any{"name": "X"}, "no holiday none")

	// A change keeps what it does not name: a move keeps the nine days
	f.okOn(owner, "people.holiday.update", people.EntityHoliday, "closed", map[string]any{"date": "2027-12-24"})
	if got := f.holidays(user(bo), "2027-12-01", "2028-01-31").dates(); len(got) != 9 || got[8] != "2028-01-01" {
		t.Errorf("moved: %v", got)
	}
	f.okOn(owner, "people.holiday.update", people.EntityHoliday, "closed", map[string]any{"until": "2027-12-24", "name": "Christmas Eve"})
	if r := f.get(people.EntityHoliday, "closed"); r["days"] != 1.0 || r["name"] != "Christmas Eve" || r["date"] != "2027-12-24" {
		t.Errorf("shortened: %v", r)
	}
	f.okOn(owner, "people.holiday.remove", people.EntityHoliday, "party", map[string]any{})
	if got := f.holidays(user(bo), "2026-08-01", "2026-08-31").dates(); len(got) != 0 {
		t.Errorf("removed: %v", got)
	}

	// Working hours leave them out, for a person and for another app that
	// plans by itself; the answer holds a day more each side, for the zones
	f.okOn(ana, "people.profile.update", people.EntityProfile, fmt.Sprint(ana), map[string]any{"set": map[string]any{"zone": "Asia/Tokyo", "workingHours": allWeek}})
	params := map[string]any{"users": []string{fmt.Sprint(ana), fmt.Sprint(bo)}, "from": "2026-11-27T01:00:00Z", "to": "2026-12-10T00:00:00Z"}
	for _, as := range []features.ServiceArgs{user(bo), {Ctx: context.Background(), Principal: features.AppPrincipal(features.LocalTenantID, "calendar")}} {
		var hours struct {
			People  []struct{ User, Zone string }
			DaysOff []string
		}
		f.once(as, "people.hours", params, &hours)
		if len(hours.People) != 1 || hours.People[0].Zone != "Asia/Tokyo" || !slices.Equal(hours.DaysOff, []string{"2026-11-26"}) {
			t.Errorf("people.hours as %s: %+v", as.Principal.Kind, hours)
		}
	}
	app := features.ServiceArgs{Ctx: context.Background(), Principal: features.AppPrincipal(features.LocalTenantID, "calendar")}
	f.refused(app, "people.holiday.remove", "thanks", map[string]any{}, "access_denied")
}

// On a holiday people are off, wherever it is that day for them, and back
// on their next day of work.
func TestHolidayAvailability(t *testing.T) {
	f := setup(t)
	id := fmt.Sprint(ana)
	f.okOn(ana, "people.profile.update", people.EntityProfile, id, map[string]any{"set": map[string]any{"zone": "Pacific/Auckland", "workingHours": allWeek}})
	loc, _ := time.LoadLocation("Pacific/Auckland")
	// Keep clear of midnight there
	if now := time.Now().In(loc); now.Hour() == 23 && now.Minute() >= 58 {
		time.Sleep(3 * time.Minute)
	}
	today := time.Now().In(loc)
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	as := user(bo)
	as.Ctx = ctx
	s := &availabilitySink{got: make(chan any, 8)}
	if fail := f.subs.Open(subscribe.OpenArgs{ServiceArgs: as, Query: "people.availability", Params: json.RawMessage(`{"users":["` + id + `"]}`), Sink: s}); fail != nil {
		t.Fatal(fail.Message)
	}
	next := func(state string) person {
		t.Helper()
		for {
			select {
			case v := <-s.got:
				if a := decodePeople(t, v)[id]; a.State == state {
					return a
				}
			case <-time.After(8 * time.Second):
				t.Fatalf("never %s", state)
			}
		}
	}
	next("available")
	f.okOn(owner, "people.holiday.add", people.EntityHoliday, "h", map[string]any{"name": "Matariki", "date": day(0), "until": day(1)})
	a := next("off")
	back, _ := time.Parse(time.RFC3339, a.Until)
	if want := today.AddDate(0, 0, 2).Format("Mon") + " 12:00 AM"; a.Label != "Matariki · back "+want+" (their time)" || back.In(loc).Format("2006-01-02 15:04") != day(2)+" 00:00" {
		t.Fatalf("on a holiday: %+v", a)
	}
	f.okOn(owner, "people.holiday.update", people.EntityHoliday, "h", map[string]any{"until": day(9)})
	want := today.AddDate(0, 0, 10).Format("Mon Jan 2") + ", 12:00 AM"
	eventually(t, "a long holiday names the date", 8*time.Second, func() bool { return strings.Contains(f.availability(bo, ana)[id].Label, want) })
	f.okOn(owner, "people.holiday.remove", people.EntityHoliday, "h", map[string]any{})
	next("available")
}

// The chat's tools keep the holidays.
func TestHolidayTools(t *testing.T) {
	f := setup(t)
	out := f.tool(user(owner), "people.addHoliday", map[string]any{"name": "Memorial Day", "date": "2026-05-25", "repeats": "lastWeekday"})
	id := fmt.Sprint(out["id"])
	if out["error"] != nil || id == "" {
		t.Fatalf("add: %v", out)
	}
	f.settle()
	list := f.tool(user(bo), "people.holidays", map[string]any{"from": "2027-01-01", "to": "2027-12-31"})
	raw, _ := json.Marshal(list)
	if !strings.Contains(string(raw), `"2027-05-31"`) || !strings.Contains(string(raw), id) {
		t.Fatalf("list: %s", raw)
	}
	if out := f.tool(user(owner), "people.changeHoliday", map[string]any{"id": id, "name": "Remembrance"}); out["error"] != nil {
		t.Fatalf("change: %v", out)
	}
	f.settle()
	if r := f.get(people.EntityHoliday, id); r["name"] != "Remembrance" || r["date"] != "2026-05-25" || r["repeats"] != "lastWeekday" {
		t.Fatalf("changed: %v", r)
	}
	if out := f.tool(user(bo), "people.removeHoliday", map[string]any{"id": id}); out["error"] == nil {
		t.Fatalf("a member removed a holiday: %v", out)
	}
	if out := f.tool(user(owner), "people.removeHoliday", map[string]any{"id": id}); out["error"] != nil {
		t.Fatalf("remove: %v", out)
	}
}
