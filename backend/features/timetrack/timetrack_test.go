package timetrack_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/people"
	"github.com/SgtFlame/foundation/backend/features/timetrack"
)

func sid(u uint64) string { return fmt.Sprint(u) }

// The document holds the app's parts; seeding (in setup) imports it,
// which checks it whole.
func TestDocument(t *testing.T) {
	d, err := timetrack.Document()
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Parts.Entities) != 3 || len(d.Parts.Graphs) != 16 {
		t.Fatalf("%d entity types and %d graphs", len(d.Parts.Entities), len(d.Parts.Graphs))
	}
}

// running gives someone's entries with no end, as they read them.
func (f *fixture) running(who uint64) []map[string]any {
	var out []map[string]any
	for _, r := range f.find(user(who), timetrack.EntityEntry, map[string]any{"user": sid(who)}) {
		if fmt.Sprint(r["end"]) == "" || r["end"] == nil {
			out = append(out, r)
		}
	}
	return out
}

// Forge 47c-1: a person's timer runs one entry; starting another stops
// it, starting the same subject again does nothing, stopping ends it with
// its minutes; nobody runs another's timer or reads another's time.
func TestTimer(t *testing.T) {
	f := setup(t)
	f.okOn(ana, "timetrack.start", timetrack.EntityTimer, sid(ana), map[string]any{"title": "Launch plan", "entity": "taskItem", "id": "t1", "project": "p1"})
	run := f.running(ana)
	if len(run) != 1 || run[0]["title"] != "Launch plan" || run[0]["subjectId"] != "t1" || run[0]["source"] != "timer" || run[0]["state"] != "open" || run[0]["week"] == "" {
		t.Fatalf("Ana's running entries: %v", run)
	}
	first := fmt.Sprint(run[0]["_id"])
	if tm := f.get(timetrack.EntityTimer, sid(ana)); fmt.Sprint(tm["entry"]) != first {
		t.Fatalf("Ana's timer: %v", tm)
	}
	// the same subject again does nothing
	f.okOn(ana, "timetrack.start", timetrack.EntityTimer, sid(ana), map[string]any{"title": "Launch plan", "entity": "taskItem", "id": "t1"})
	if all := f.find(user(ana), timetrack.EntityEntry, map[string]any{"user": sid(ana)}); len(all) != 1 {
		t.Fatalf("a second start on the same task made an entry: %v", all)
	}
	// another subject stops the first
	f.okOn(ana, "timetrack.start", timetrack.EntityTimer, sid(ana), map[string]any{"title": "Email"})
	run = f.running(ana)
	if len(run) != 1 || run[0]["title"] != "Email" {
		t.Fatalf("after starting Email: %v", run)
	}
	if e := f.get(timetrack.EntityEntry, first); fmt.Sprint(e["end"]) == "" || e["minutes"] == nil {
		t.Fatalf("the first entry was not ended: %v", e)
	}
	// stop ends it, with a note
	f.okOn(ana, "timetrack.stop", timetrack.EntityTimer, sid(ana), map[string]any{"note": "inbox zero"})
	if run = f.running(ana); len(run) != 0 {
		t.Fatalf("still running after stop: %v", run)
	}
	if tm := f.get(timetrack.EntityTimer, sid(ana)); fmt.Sprint(tm["entry"]) != "" {
		t.Fatalf("the timer still names an entry: %v", tm)
	}
	f.refused(user(ana), "timetrack.stop", sid(ana), map[string]any{}, "no_timer")
	f.refused(user(ana), "timetrack.start", sid(ana), map[string]any{"title": " "}, "title")
	f.refused(user(ana), "timetrack.start", sid(ana), map[string]any{"title": "x", "entity": "taskItem"}, "both entity and id")
	// nobody runs another's timer, or reads another's time
	f.refused(user(bo), "timetrack.start", sid(ana), map[string]any{"title": "Sneaky"}, "own timer")
	if got := f.find(user(bo), timetrack.EntityEntry, map[string]any{"user": sid(ana)}); len(got) != 0 {
		t.Fatalf("Bo reads Ana's time: %v", got)
	}
	// a Time manager does
	f.grantApp(bo, "manager")
	if got := f.find(user(bo), timetrack.EntityEntry, map[string]any{"user": sid(ana)}); len(got) != 2 {
		t.Fatalf("the manager reads %d of Ana's entries", len(got))
	}
}

// Two devices starting timers at once leave one running entry: the second
// start is decided again against the first's timer and stops its entry.
func TestTwoDevicesStartOneTimer(t *testing.T) {
	f := setup(t)
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := f.doAs(user(ana), "timetrack.start", sid(ana), map[string]any{"title": fmt.Sprintf("Device %d", i)})
			if res.Common.Code >= 300 {
				t.Errorf("start %d: %s %+v", i, res.Common.Message, res.Problems)
			}
		}()
	}
	wg.Wait()
	f.settle()
	if run := f.running(ana); len(run) != 1 {
		t.Fatalf("%d entries run after four starts at once: %v", len(run), run)
	}
	if all := f.find(user(ana), timetrack.EntityEntry, map[string]any{"user": sid(ana)}); len(all) != 4 {
		t.Fatalf("%d entries after four starts", len(all))
	}
}

// Logged time: from start and minutes or end, in the week of its start;
// checked; a person changes only their own open entries.
func TestLog(t *testing.T) {
	f := setup(t)
	f.okOn(ana, "timetrack.log", timetrack.EntityEntry, "e1", map[string]any{"title": "Review", "start": "2026-12-09T09:00:00-06:00", "minutes": 90, "billable": true})
	e := f.get(timetrack.EntityEntry, "e1")
	if e["start"] != "2026-12-09T15:00:00Z" || e["end"] != "2026-12-09T16:30:00Z" || fmt.Sprint(e["minutes"]) != "90" || e["week"] != "2026-12-07" || e["source"] != "manual" || e["billable"] != true {
		t.Fatalf("the logged entry: %v", e)
	}
	f.okOn(ana, "timetrack.log", timetrack.EntityEntry, "e2", map[string]any{"title": "Planned block", "start": "2026-12-13T23:00:00Z", "end": "2026-12-14T00:30:00Z", "source": "block", "block": "ev1"})
	if e := f.get(timetrack.EntityEntry, "e2"); fmt.Sprint(e["minutes"]) != "90" || e["week"] != "2026-12-07" || e["block"] != "ev1" {
		t.Fatalf("the block's entry: %v", e)
	}
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"title": "x", "start": "tomorrow", "minutes": 5}, "RFC 3339"},
		{map[string]any{"title": "x", "start": "2026-12-09T09:00:00Z"}, "end or minutes"},
		{map[string]any{"title": "x", "start": "2026-12-09T09:00:00Z", "minutes": 0}, "1 to 1440"},
		{map[string]any{"title": "x", "start": "2026-12-09T09:00:00Z", "end": "2026-12-09T08:00:00Z"}, "ends after it starts"},
		{map[string]any{"title": "x", "start": "2026-12-09T09:00:00Z", "end": "2026-12-11T08:00:00Z"}, "at most 24 hours"},
		{map[string]any{"title": "x", "start": "2026-12-09T09:00:00Z", "minutes": 5, "source": "block"}, "block's event id"},
	} {
		f.refused(user(ana), "timetrack.log", "e9", c.args, c.want)
	}
	f.refused(user(ana), "timetrack.log", "e1", map[string]any{"title": "again", "start": "2026-12-09T09:00:00Z", "minutes": 5}, "already")
	// Bo cannot change Ana's entry; Ana cannot change a submitted one
	f.refused(user(bo), "record.update", "e1", map[string]any{"entity": timetrack.EntityEntry, "set": map[string]any{"minutes": 600}}, "")
	f.okOn(ana, "record.update", timetrack.EntityEntry, "e1", map[string]any{"entity": timetrack.EntityEntry, "set": map[string]any{"note": "fixed"}})
	svc := features.ServiceArgs{Ctx: user(ana).Ctx, Principal: features.ServicePrincipal(features.LocalTenantID)}
	if res := f.doAs(svc, "record.update", "e1", map[string]any{"entity": timetrack.EntityEntry, "set": map[string]any{"state": "submitted"}}); res.Common.Code >= 300 {
		t.Fatalf("submit: %s", res.Common.Message)
	}
	f.settle()
	f.refused(user(ana), "record.update", "e1", map[string]any{"entity": timetrack.EntityEntry, "set": map[string]any{"minutes": 5}}, "row_rule")
}

// The tools: start, stop, log and a summary of the caller's own time.
func TestTools(t *testing.T) {
	f := setup(t)
	if r := f.tool(user(ana), "timetrack.startTimer", map[string]any{"title": "Launch plan", "entity": "taskItem", "id": "t1"}); r["started"] != true {
		t.Fatalf("start: %v", r)
	}
	f.settle()
	today := time.Now().UTC()
	r := f.tool(user(ana), "timetrack.logTime", map[string]any{"title": "Launch plan", "entity": "taskItem", "id": "t1", "start": today.Add(-3 * time.Hour).Format(time.RFC3339), "minutes": 60})
	if r["entry"] == nil || r["error"] != nil {
		t.Fatalf("log: %v", r)
	}
	f.tool(user(ana), "timetrack.logTime", map[string]any{"title": "Hiring", "start": today.Add(-5 * time.Hour).Format(time.RFC3339), "minutes": 30})
	f.settle()
	s, _ := f.tool(user(ana), "timetrack.summary", map[string]any{"from": today.AddDate(0, 0, -1).Format("2006-01-02")})["summary"].(map[string]any)
	groups, _ := s["groups"].([]any)
	if fmt.Sprint(s["totalMinutes"]) != "90" || len(groups) != 2 || s["running"] == nil {
		t.Fatalf("the summary: %v", s)
	}
	if g := groups[0].(map[string]any); g["title"] != "Launch plan" || fmt.Sprint(g["minutes"]) != "60" {
		t.Fatalf("the first group: %v", g)
	}
	if r := f.tool(user(ana), "timetrack.stopTimer", map[string]any{}); r["stopped"] != true {
		t.Fatalf("stop: %v", r)
	}
	f.settle()
	if r := f.tool(user(ana), "timetrack.stopTimer", map[string]any{}); r["error"] == nil {
		t.Fatalf("a second stop: %v", r)
	}
	// Bo's summary has none of Ana's time
	if s := f.tool(user(bo), "timetrack.summary", map[string]any{"from": "2020-01-01"})["summary"].(map[string]any); fmt.Sprint(s["totalMinutes"]) != "0" {
		t.Fatalf("Bo's summary: %v", s)
	}
}

// entryState reads an entry's state once the triggers have had their say.
func (f *fixture) entryState(id, want string) {
	f.t.Helper()
	eventually(f.t, "entry "+id+" "+want, 10*time.Second, func() bool {
		f.settle()
		return fmt.Sprint(f.get(timetrack.EntityEntry, id)["state"]) == want
	})
}

// Forge 47c-2: a person submits a week, a Time manager approves it or
// sends it back, and the week's entries follow its state, read-only to
// their person while it is submitted or approved.
func TestTimesheets(t *testing.T) {
	f := setup(t)
	f.setting(`{"approval": true}`)
	f.grantApp(bo, "manager")
	week := "2026-12-07"
	wid := sid(ana) + "_" + week
	f.okOn(ana, "timetrack.log", timetrack.EntityEntry, "e1", map[string]any{"title": "Review", "start": "2026-12-08T09:00:00Z", "minutes": 90})
	f.okOn(ana, "timetrack.log", timetrack.EntityEntry, "e2", map[string]any{"title": "Email", "start": "2026-12-09T09:00:00Z", "minutes": 30})

	f.refused(user(ana), "timetrack.submit", wid, map[string]any{"week": "2026-12-08"}, "Monday")
	f.refused(user(ana), "timetrack.submit", sid(bo)+"_"+week, map[string]any{"week": week}, "the target is")
	f.okOn(ana, "timetrack.submit", timetrack.EntityWeek, wid, map[string]any{"week": week})
	if w := f.get(timetrack.EntityWeek, wid); w["state"] != "submitted" || fmt.Sprint(w["minutes"]) != "120" {
		t.Fatalf("the submitted week: %v", w)
	}
	f.entryState("e1", "submitted")
	f.entryState("e2", "submitted")
	f.refused(user(ana), "record.update", "e1", map[string]any{"entity": timetrack.EntityEntry, "set": map[string]any{"minutes": 5}}, "row_rule")
	f.refused(user(ana), "timetrack.log", "e3", map[string]any{"title": "Late", "start": "2026-12-10T09:00:00Z", "minutes": 30}, "submitted")
	f.refused(user(ana), "timetrack.submit", wid, map[string]any{"week": week}, "submitted already")

	// only a Time manager approves, and not their own week
	f.refused(user(ana), "timetrack.approve", wid, map[string]any{}, "Time manager")
	f.okOn(bo, "timetrack.approve", timetrack.EntityWeek, wid, map[string]any{})
	if w := f.get(timetrack.EntityWeek, wid); w["state"] != "approved" || fmt.Sprint(w["approvedBy"]) != sid(bo) {
		t.Fatalf("the approved week: %v", w)
	}
	f.entryState("e1", "approved")
	f.refused(user(ana), "record.update", wid, map[string]any{"entity": timetrack.EntityWeek, "set": map[string]any{"state": "open"}}, "row_rule")

	// sent back, the entries can change again and the week is submitted again
	f.okOn(bo, "timetrack.reject", timetrack.EntityWeek, wid, map[string]any{"note": "Split the review"})
	if w := f.get(timetrack.EntityWeek, wid); w["state"] != "open" || w["note"] != "Split the review" {
		t.Fatalf("the week sent back: %v", w)
	}
	f.entryState("e1", "open")
	f.okOn(ana, "record.update", timetrack.EntityEntry, "e1", map[string]any{"entity": timetrack.EntityEntry, "set": map[string]any{"minutes": 60}})
	f.okOn(ana, "timetrack.submit", timetrack.EntityWeek, wid, map[string]any{"week": week})
	if w := f.get(timetrack.EntityWeek, wid); w["state"] != "submitted" || fmt.Sprint(w["minutes"]) != "90" || w["note"] != "" {
		t.Fatalf("the week submitted again: %v", w)
	}

	// a running timer keeps its week from being submitted
	f.okOn(bo, "timetrack.start", timetrack.EntityTimer, sid(bo), map[string]any{"title": "Planning"})
	now := time.Now().UTC()
	monday := now.AddDate(0, 0, -((int(now.Weekday()) + 6) % 7)).Format("2006-01-02")
	f.refused(user(bo), "timetrack.submit", sid(bo)+"_"+monday, map[string]any{"week": monday}, "timer")
}

// With approval off, a submitted week is approved at once.
func TestSubmitWithoutApproval(t *testing.T) {
	f := setup(t)
	wid := sid(ana) + "_2026-12-07"
	f.okOn(ana, "timetrack.log", timetrack.EntityEntry, "e1", map[string]any{"title": "Review", "start": "2026-12-08T09:00:00Z", "minutes": 90})
	f.okOn(ana, "timetrack.submit", timetrack.EntityWeek, wid, map[string]any{"week": "2026-12-07"})
	f.entryState("e1", "approved")
	eventually(t, "the week approved", 5*time.Second, func() bool {
		f.settle()
		return f.get(timetrack.EntityWeek, wid)["state"] == "approved"
	})
}

// A timer that ran past maxHours is stopped at maxHours and flagged; one
// that has not is left alone.
func TestExpire(t *testing.T) {
	f := setup(t)
	f.setting(`{"maxHours": 2}`)
	f.okOn(ana, "timetrack.start", timetrack.EntityTimer, sid(ana), map[string]any{"title": "Forgot"})
	f.refused(user(ana), "timetrack.expire", sid(ana), map[string]any{}, "less than 2 hours")
	// move the entry's start back three hours, as if it had run since
	run := f.running(ana)
	svc := features.ServiceArgs{Ctx: user(ana).Ctx, Principal: features.ServicePrincipal(features.LocalTenantID)}
	start := time.Now().UTC().Add(-3 * time.Hour)
	if res := f.doAs(svc, "record.update", fmt.Sprint(run[0]["_id"]), map[string]any{"entity": timetrack.EntityEntry, "set": map[string]any{"start": start.Format(time.RFC3339)}}); res.Common.Code >= 300 {
		t.Fatal(res.Common.Message)
	}
	f.settle()
	f.okOn(ana, "timetrack.expire", timetrack.EntityTimer, sid(ana), map[string]any{})
	e := f.get(timetrack.EntityEntry, fmt.Sprint(run[0]["_id"]))
	if e["flagged"] != true || fmt.Sprint(e["minutes"]) != "120" || e["end"] != start.Add(2*time.Hour).Format("2006-01-02T15:04:05Z") {
		t.Fatalf("the expired entry: %v", e)
	}
	if len(f.running(ana)) != 0 {
		t.Fatal("still running")
	}
	// Bo cannot stop Ana's timer this way
	f.okOn(ana, "timetrack.start", timetrack.EntityTimer, sid(ana), map[string]any{"title": "Again"})
	f.refused(user(bo), "timetrack.expire", sid(ana), map[string]any{}, "")
}

// Forge 47c-3: a task's spentMinutes is the sum of its entries' minutes,
// kept by the app as entries are logged, changed, moved and deleted.
func TestSpentMinutes(t *testing.T) {
	f := setup(t)
	f.okOn(owner, "tasks.project.create", "tasksProject", "p1", map[string]any{"name": "Launch", "members": []string{sid(ana)}})
	time.Sleep(300 * time.Millisecond) // the project's statuses
	for _, id := range []string{"t1", "t2"} {
		var res = f.doAs(user(owner), "tasks.task.create", id, map[string]any{"project": "p1", "title": "Task " + id})
		for i := 0; res.Common.Code >= 300 && i < 50; i++ { // until the project is set up
			time.Sleep(100 * time.Millisecond)
			res = f.doAs(user(owner), "tasks.task.create", id, map[string]any{"project": "p1", "title": "Task " + id})
		}
		if res.Common.Code >= 300 {
			t.Fatalf("task %s: %s", id, res.Common.Message)
		}
	}
	f.settle()
	spent := func(task string, want int) {
		t.Helper()
		eventually(t, task+" spent "+fmt.Sprint(want), 10*time.Second, func() bool {
			f.settle()
			return fmt.Sprint(f.get("taskItem", task)["spentMinutes"]) == fmt.Sprint(want)
		})
	}
	on := func(task string) map[string]any { return map[string]any{"entity": "taskItem", "id": task} }
	log := func(id, task string, mins int) {
		a := on(task)
		a["title"], a["start"], a["minutes"] = "Work", "2026-12-08T09:00:00Z", mins
		f.okOn(ana, "timetrack.log", timetrack.EntityEntry, id, a)
	}
	log("e1", "t1", 30)
	log("e2", "t1", 45)
	spent("t1", 75)
	f.okOn(ana, "record.update", timetrack.EntityEntry, "e2", map[string]any{"entity": timetrack.EntityEntry, "set": map[string]any{"minutes": 15}})
	spent("t1", 45)
	// moved to another task
	f.okOn(ana, "record.update", timetrack.EntityEntry, "e1", map[string]any{"entity": timetrack.EntityEntry, "set": map[string]any{"subjectId": "t2"}})
	spent("t1", 15)
	spent("t2", 30)
	f.okOn(ana, "record.delete", timetrack.EntityEntry, "e2", map[string]any{"entity": timetrack.EntityEntry})
	spent("t1", 0)
}

// A person's days and weeks go by the zone of their profile (forge
// 099-095): Sunday evening in Chicago is Monday in UTC.
func TestZone(t *testing.T) {
	f := setup(t)
	set := func(who uint64, zone string) {
		t.Helper()
		f.okOn(who, "people.zone.set", people.EntityProfile, sid(who), map[string]any{"zone": zone, "replace": true})
	}
	monday := func(at time.Time) string {
		return at.AddDate(0, 0, -(int(at.Weekday())+6)%7).Format("2006-01-02")
	}
	set(ana, "America/Chicago")
	sunday := "2026-12-07T02:00:00Z" // 8 PM on Sunday, December 6
	f.okOn(ana, "timetrack.log", timetrack.EntityEntry, "e1", map[string]any{"title": "Late work", "start": sunday, "minutes": 30})
	f.okOn(bo, "timetrack.log", timetrack.EntityEntry, "e2", map[string]any{"title": "Late work", "start": sunday, "minutes": 30})
	if e := f.get(timetrack.EntityEntry, "e1"); e["week"] != "2026-11-30" || e["start"] != sunday {
		t.Errorf("Ana's Sunday evening: %v", e)
	}
	if e := f.get(timetrack.EntityEntry, "e2"); e["week"] != "2026-12-07" {
		t.Errorf("Bo has no zone, so UTC: %v", e)
	}
	sum := f.tool(user(ana), "timetrack.summary", map[string]any{"from": "2026-12-06", "to": "2026-12-06", "group": "day"})
	if raw, _ := json.Marshal(sum); !strings.Contains(string(raw), `"totalMinutes":30`) || !strings.Contains(string(raw), `"key":"2026-12-06"`) {
		t.Errorf("Ana's Sunday: %s", raw)
	}
	// The week she submits is hers, so the same moment is refused after it
	f.okOn(ana, "timetrack.submit", timetrack.EntityWeek, sid(ana)+"_2026-11-30", map[string]any{"week": "2026-11-30"})
	f.refused(user(ana), "timetrack.log", "e3", map[string]any{"title": "More", "start": sunday, "minutes": 5}, "timesheet is")

	// Now, in two zones a day and an hour apart, so one of them is never on
	// UTC's date
	for who, zone := range map[uint64]string{ana: "Pacific/Kiritimati", bo: "Pacific/Pago_Pago"} {
		set(who, zone)
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		local := time.Now().In(loc)
		if got := f.query(user(who), "timetrack.today", map[string]any{}); got["zone"] != zone || got["today"] != local.Format("2006-01-02") || got["week"] != monday(local) {
			t.Errorf("today in %s: %v, want %s", zone, got, local)
		}
		f.okOn(who, "timetrack.start", timetrack.EntityTimer, sid(who), map[string]any{"title": "Now"})
		if e := f.get(timetrack.EntityEntry, fmt.Sprint(f.get(timetrack.EntityTimer, sid(who))["entry"])); e["week"] != monday(local) {
			t.Errorf("a timer started in %s: %v", zone, e)
		}
	}
}
