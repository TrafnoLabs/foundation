package followups

import (
	"encoding/json"
	"testing"
	"time"
)

var report = []Step{
	{ID: "taken", Kind: Until, Stage: Taken, After: 1, Unit: "workdays"},
	{ID: "look", Kind: Tell, Title: "Tell {{firstName}} it is looked at"},
	{ID: "done", Kind: Until, Stage: WorkDone, After: 5, Unit: "workdays"},
	{ID: "fixed", Kind: Tell, Title: "Tell {{firstName}} it is fixed"},
	{ID: "out", Kind: Until, Stage: Out, After: 5, Unit: "workdays"},
	{ID: "sent", Kind: Tell, Title: "Tell {{firstName}} it is out"},
	{ID: "ask", Kind: Ask, Title: "Happy?", After: 3, Unit: "days"},
}

func (w *world) work(x Work) { w.a.Work = &x; w.keep() }

func (w *world) later(s string) { w.a.Now = at(s); w.keep() }

func TestFollowsTheWork(t *testing.T) {
	w := begin(t, report...)
	w.work(Work{})
	w.is("active: taken now, look ahead, done ahead, fixed ahead, out ahead, sent ahead, ask ahead")
	w.open(0)
	if !w.wake.Equal(at("2027-01-07T15:00:00Z")) { // Thursday, 9:00 in Chicago
		t.Errorf("reminds at %v", w.wake)
	}
	// Nobody took it: a reminder, and when that is ticked off another as long after
	w.later("2027-01-07T15:00:00Z")
	w.open(1)
	if f := w.now(); f["subject"] != "Nobody has taken Login *fails* yet" || f["type"] != "todo" || f["body"] != nil {
		t.Errorf("the reminder is %v", f)
	}
	w.done()
	w.open(0)
	if w.p.Steps[0].State != Now || !w.wake.Equal(at("2027-01-08T15:00:00Z")) {
		t.Errorf("after its reminder: %s, again at %v", w.states(), w.wake)
	}
	w.later("2027-01-08T15:00:00Z")
	w.open(1)
	// Somebody takes it: the open reminder goes, and the message is next
	w.work(Work{Stage: Taken})
	w.is("active: taken done, look now, done ahead, fixed ahead, out ahead, sent ahead, ask ahead")
	w.open(1)
	w.done()
	w.work(Work{Stage: Doing})
	w.is("active: taken done, look done, done now, fixed ahead, out ahead, sent ahead, ask ahead")
	w.work(Work{Stage: WorkDone, At: "2027-01-08T16:00:00Z"})
	w.done()
	w.refused(Change{Op: "pass", Step: "ask"}, "waits for the work")
	w.edit(Change{Op: "pass", Step: "out"})
	w.is("active: taken done, look done, done done, fixed done, out done, sent now, ask ahead")
	w.done()

	// Not happy: what was done before does not count, what is done after does
	w.later("2027-01-12T16:00:00Z")
	w.edit(Change{Op: "outcome", Outcome: NotYet, Step: "done"})
	w.is("active: taken done, look done, done now, fixed ahead, out ahead, sent ahead, ask ahead")
	w.work(Work{Stage: Doing})
	w.is("active: taken done, look done, done now, fixed ahead, out ahead, sent ahead, ask ahead")
	w.work(Work{Stage: WorkDone, At: "2027-01-13T16:00:00Z"})
	w.is("active: taken done, look done, done done, fixed now, out ahead, sent ahead, ask ahead")
	// It is marked as out before they were told it is fixed: one message
	w.work(Work{Stage: Out, At: "2027-01-13T16:00:00Z", OutAt: "2027-01-13T17:00:00Z"})
	w.is("active: taken done, look done, done done, fixed skipped, out done, sent now, ask ahead")
}

func TestOutBeforeItWentBack(t *testing.T) {
	w := begin(t, report...)
	w.work(Work{Stage: Out, At: "2027-01-05T16:00:00Z", OutAt: "2027-01-05T17:00:00Z"})
	w.is("active: taken done, look skipped, done done, fixed skipped, out done, sent now, ask ahead")
	w.done()
	w.later("2027-01-12T16:00:00Z")
	w.edit(Change{Op: "outcome", Outcome: NotYet, Step: "out"})
	w.is("active: taken done, look skipped, done done, fixed skipped, out now, sent ahead, ask ahead")
	w.work(Work{Stage: Out, At: "2027-01-05T16:00:00Z", OutAt: "2027-01-13T17:00:00Z"})
	w.is("active: taken done, look skipped, done done, fixed skipped, out done, sent now, ask ahead")
}

func TestOvertaken(t *testing.T) {
	w := begin(t, report...)
	w.work(Work{Stage: WorkDone, At: "2027-01-06T17:00:00Z"})
	w.is("active: taken done, look skipped, done done, fixed now, out ahead, sent ahead, ask ahead")
	w.open(1)
	if w.p.Steps[1].Why != Overtaken {
		t.Errorf("it was skipped as %q", w.p.Steps[1].Why)
	}
	// One waiting to be sent when the work gets further goes too
	w = begin(t, report...)
	w.work(Work{Stage: Taken})
	w.work(Work{Stage: WorkDone, At: "2027-01-06T17:00:00Z"})
	w.is("active: taken done, look skipped, done done, fixed now, out ahead, sent ahead, ask ahead")
	w.open(1)
	// unless it is to be sent all the same
	always := append([]Step{}, report...)
	always[1].Always = true
	w = begin(t, always...)
	w.work(Work{Stage: WorkDone, At: "2027-01-06T17:00:00Z"})
	w.is("active: taken done, look now, done ahead, fixed ahead, out ahead, sent ahead, ask ahead")
}

func TestWorkGone(t *testing.T) {
	w := begin(t, report...)
	w.work(Work{Stage: Taken})
	w.done()
	w.work(Work{Gone: true})
	w.open(1)
	if f := w.now(); f["subject"] != "Login *fails* will not be done: tell Ana, follow other work or stop the plan" {
		t.Errorf("it says %v", f["subject"])
	}
	w.done() // seen: not again at once
	w.open(0)
	// Other work to follow
	w.a.Work = &Work{Stage: Doing}
	w.edit(Change{Op: "owner", Fields: []string{"watch"}})
	w.is("active: taken done, look done, done now, fixed ahead, out ahead, sent ahead, ask ahead")
	w.open(0)
	// A reminder that is open says so when the work goes
	w.later("2027-02-01T16:00:00Z")
	w.open(1)
	w.work(Work{Gone: true})
	w.open(1)
	if f := w.now(); f["subject"] == "Login *fails* is not done yet" {
		t.Errorf("its reminder still says %v", f["subject"])
	}
	w.edit(Change{Op: "stop"})
	w.open(0)
	// Nothing followed: by hand, and without a time never a reminder
	w = begin(t, Step{ID: "a", Kind: Until, Stage: Out})
	if !w.wake.IsZero() {
		t.Errorf("looks again at %v", w.wake)
	}
	w.a.Now = w.a.Now.Add(1000 * time.Hour)
	w.keep()
	w.open(0)
	// A change of when it reminds takes the open reminder back
	n := 1
	w.edit(Change{Op: "update", Step: "a", Set: Fields{After: &n, Message: str("Ask the team about {{about}}")}})
	w.open(1)
	if f := w.now(); f["subject"] != "Ask the team about Login *fails*" {
		t.Errorf("the reminder in other words is %v", f["subject"])
	}
	n = 1000
	w.edit(Change{Op: "update", Step: "a", Set: Fields{After: &n}})
	w.open(0)
	w.edit(Change{Op: "pause"})
	w.edit(Change{Op: "resume"})
	w.edit(Change{Op: "pass", Step: "a"})
	w.is("finished: a done")
}

func TestHowFarWorkIs(t *testing.T) {
	for in, want := range map[string]Work{
		`{"entity":"taskItem"}`: {Gone: true},
		`{"entity":"taskItem","category":"todo","record":{"state":"active"}}`:                                                    {},
		`{"entity":"taskItem","category":"todo","record":{"state":"active","assignees":[3]}}`:                                    {Stage: Taken},
		`{"entity":"taskItem","category":"doing","record":{"state":"active"}}`:                                                   {Stage: Doing},
		`{"entity":"taskItem","category":"doing","record":{"state":"archived"}}`:                                                 {Gone: true},
		`{"entity":"taskItem","category":"doing","record":{"state":"proposed","assignees":[3]}}`:                                 {},
		`{"entity":"taskItem","category":"done","record":{"state":"archived","completedAt":"2027-01-01T00:00:00Z"}}`:             {Stage: WorkDone, At: "2027-01-01T00:00:00Z"},
		`{"entity":"taskItem","category":"done","record":{"completedAt":"2027-01-01T00:00:00Z","outAt":"2027-01-02T00:00:00Z"}}`: {Stage: Out, At: "2027-01-01T00:00:00Z", OutAt: "2027-01-02T00:00:00Z"},
		`{"entity":"taskItem","category":"doing","record":{"outAt":"2027-01-02T00:00:00Z"}}`:                                     {Stage: Doing},
		`{"entity":"supTicket","record":{"status":"new"}}`:                                                                       {},
		`{"entity":"supTicket","record":{"status":"new","assignee":"3"}}`:                                                        {Stage: Taken},
		`{"entity":"supTicket","record":{"status":"open"}}`:                                                                      {Stage: Taken},
		`{"entity":"supTicket","record":{"status":"hold","assignee":3}}`:                                                         {Stage: Doing},
		`{"entity":"supTicket","record":{"status":"solved","assignee":"3","solvedAt":"2027-01-01T00:00:00Z"}}`:                   {Stage: WorkDone, At: "2027-01-01T00:00:00Z"},
	} {
		var w Watched
		if err := json.Unmarshal([]byte(in), &w); err != nil {
			t.Fatal(err)
		}
		if got := w.Work(); got != want {
			t.Errorf("%s got to %+v, not %+v", in, got, want)
		}
	}
}
