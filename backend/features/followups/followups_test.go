package followups

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/calendar/when"
)

// world is a plan and its follow-ups, kept as the app keeps them.
type world struct {
	t    *testing.T
	p    Plan
	acts map[string]map[string]any
	a    Around
	wake time.Time
	n    int
}

func at(s string) time.Time {
	t, err := when.ParseInstant(s)
	if err != nil {
		panic(err)
	}
	return t
}

func begin(t *testing.T, steps ...Step) *world {
	w := &world{t: t, acts: map[string]map[string]any{}, p: Plan{ID: "7", Name: "Bug", Contact: "c1", Owner: "1", Channel: "email", Zone: "America/Chicago", Of: Of{Status: Active}}}
	w.a.Now = at("2027-01-06T16:00:00Z") // Wednesday 10:00 in Chicago
	w.a.Values = map[string]string{"firstName": "Ana", "name": "Ana Lima", "company": "", "about": "Login *fails*", "me": "Olu"}
	var err error
	if w.p.Of, err = Edit(w.p.Of, Change{Op: "copy", Steps: steps, ID: "n"}, true); err != nil {
		t.Fatal(err)
	}
	w.keep()
	return w
}

// keep runs Keep and applies it, then once more, which must change nothing.
func (w *world) keep() {
	w.t.Helper()
	w.once()
	if again := w.once(); len(again.Set)+len(again.Writes) > 0 {
		raw, _ := json.Marshal(again)
		w.t.Fatalf("a second look changed something: %s", raw)
	}
}

func (w *world) once() Kept {
	w.t.Helper()
	w.a.FollowUps = nil
	for id, v := range w.acts {
		raw, _ := json.Marshal(v)
		f := FollowUp{}
		_ = json.Unmarshal(raw, &f)
		f.ID = id
		w.a.FollowUps = append(w.a.FollowUps, f)
	}
	k, err := Keep(w.p, w.a)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, x := range k.Writes {
		switch _, there := w.acts[x.ID]; {
		case x.Delete:
			if !there {
				w.t.Fatalf("deletes %s, which is not there", x.ID)
			}
			delete(w.acts, x.ID)
		case x.Values != nil:
			if there {
				w.t.Fatalf("makes %s twice", x.ID)
			}
			w.acts[x.ID] = x.Values
		default:
			if !there {
				w.t.Fatalf("changes %s, which is not there", x.ID)
			}
			for f, v := range x.Set {
				w.acts[x.ID][f] = v
			}
		}
	}
	raw, _ := json.Marshal(w.p)
	m := map[string]any{}
	_ = json.Unmarshal(raw, &m)
	for f, v := range k.Set {
		m[f] = v
	}
	raw, _ = json.Marshal(m)
	w.p = Plan{}
	if err := json.Unmarshal(raw, &w.p); err != nil {
		w.t.Fatal(err)
	}
	w.wake = k.Wake
	return k
}

func (w *world) edit(c Change) {
	w.t.Helper()
	w.n++
	c.Now, c.By, c.ID = w.a.Now.Format(Layout), "1", fmt.Sprintf("x%d", w.n)
	var err error
	if w.p.Of, err = Edit(w.p.Of, c, true); err != nil {
		w.t.Fatalf("%s: %v", c.Op, err)
	}
	w.keep()
}

func (w *world) refused(c Change, says string) {
	w.t.Helper()
	if _, err := Edit(w.p.Of, c, true); err == nil || !strings.Contains(err.Error(), says) {
		w.t.Errorf("%s %s: %v, not %q", c.Op, c.Step, err, says)
	}
}

// now is the follow-up of the step the plan is at.
func (w *world) now() map[string]any {
	w.t.Helper()
	i := next(w.p.Steps)
	if i < 0 || w.p.Steps[i].FollowUp == "" {
		w.t.Fatalf("no follow-up now: %s", w.states())
	}
	return w.acts[w.p.Steps[i].FollowUp]
}

func (w *world) done() { w.now()["done"] = true; w.keep() }

func (w *world) states() string {
	var out []string
	for _, s := range w.p.Steps {
		out = append(out, s.ID+" "+s.State)
	}
	return w.p.Status + ": " + strings.Join(out, ", ")
}

func (w *world) is(want string) {
	w.t.Helper()
	if got := w.states(); got != want {
		w.t.Fatalf("the plan is %q, not %q", got, want)
	}
}

func (w *world) open(want int) {
	w.t.Helper()
	n := 0
	for _, a := range w.acts {
		if a["done"] != true {
			n++
		}
	}
	if n != want {
		w.t.Fatalf("%d follow-ups are open, not %d: %v", n, want, w.acts)
	}
}

var bug = []Step{
	{ID: "a", Kind: Do, Title: "See that {{about}} was triaged", Message: "Tell {{firstName}} it is looked at", Text: "Hi {{firstName}}, about {{about}} at {{company}}"},
	{ID: "b", Kind: Tell, Title: "It is fixed", Channel: "call", After: 2, Unit: "workdays"},
	{ID: "c", Kind: Wait, After: 3, Unit: "days"},
	{ID: "d", Kind: Ask, Title: "Happy with it?"},
}

func str(s string) *string { return &s }

func TestPlanGoesOn(t *testing.T) {
	w := begin(t, bug...)
	w.is("active: a now, b ahead, c ahead, d ahead")
	f := w.now()
	if f["todo"] != "See that Login *fails* was triaged" || f["subject"] != "Tell Ana it is looked at" || f["type"] != "email" || f["owner"] != "1" || f["contact"] != "c1" || f["due"] != "2027-01-06T16:00:00Z" {
		t.Errorf("the first follow-up is %v", f)
	}
	if f["body"] != `Hi Ana, about Login \*fails\* at your company` {
		t.Errorf("its message is %q", f["body"])
	}
	w.done()
	w.is("active: a done, b now, c ahead, d ahead")
	if f := w.now(); f["due"] != "2027-01-08T15:00:00Z" || f["type"] != "call" || f["todo"] != nil {
		t.Errorf("the second follow-up is %v", f)
	}
	w.done()
	w.is("active: a done, b done, c now, d ahead")
	w.open(0)
	if want := at("2027-01-09T15:00:00Z"); !w.wake.Equal(want) { // a Saturday, whose hours are not known
		t.Errorf("looks again at %v, not %v", w.wake, want)
	}
	w.a.Now = at("2027-01-09T15:00:00Z")
	w.keep()
	w.is("active: a done, b done, c done, d now")
	w.edit(Change{Op: "outcome", Outcome: Happy})
	w.is("finished: a done, b done, c done, d done")
	w.open(0)
	if w.p.Outcome != Happy || w.p.Steps[3].Outcome != Happy || w.p.EndedAt == "" || len(w.acts) != 3 {
		t.Errorf("the plan ended as %+v with %d follow-ups", w.p, len(w.acts))
	}
}

func TestNotHappyYet(t *testing.T) {
	w := begin(t, bug[0], bug[3])
	w.done()
	w.refused(Change{Op: "outcome", Outcome: NotYet}, "say which step to go back to")
	w.edit(Change{Op: "outcome", Outcome: NotYet, Step: "a"})
	w.is("active: a now, d ahead")
	w.open(1)
	if len(w.acts) != 3 { // both that were done stay on the timeline
		t.Errorf("there are %d follow-ups", len(w.acts))
	}
	w.done()
	w.edit(Change{Op: "outcome", Outcome: NoAnswer})
	w.is("finished: a done, d done")
	if w.p.Outcome != NoAnswer {
		t.Errorf("it went %q", w.p.Outcome)
	}
	w.edit(Change{Op: "goBack", Step: "d"})
	w.is("active: a done, d now")
}

func TestChangedForOnePerson(t *testing.T) {
	w := begin(t, bug...)
	first := w.now()
	first["due"] = "2027-01-07T16:00:00Z" // moved in the CRM
	first["body"] = "In my own words"
	w.keep()
	if w.p.Steps[0].Due != "2027-01-07T16:00:00Z" {
		t.Errorf("the step is due %s", w.p.Steps[0].Due)
	}
	w.edit(Change{Op: "update", Step: "a", Set: Fields{Channel: str("linkedin")}})
	if f := w.now(); f["type"] != "linkedin" || f["body"] != "In my own words" || f["due"] != "2027-01-07T16:00:00Z" || !w.p.Steps[0].Own {
		t.Errorf("the follow-up is %v, own %v", f, w.p.Steps[0].Own)
	}
	w.edit(Change{Op: "reset", Step: "a", Steps: bug})
	if f := w.now(); f["type"] != "email" || w.p.Steps[0].Own {
		t.Errorf("after the template's own: %v", f)
	}
	// a step put before the one it is at comes first
	w.edit(Change{Op: "add", After: str(""), Set: Fields{Kind: str(Tell), Title: str("Say hello")}})
	w.is("active: x3 now, a ahead, b ahead, c ahead, d ahead")
	w.open(1)
	w.edit(Change{Op: "move", Step: "b", After: str("x3")})
	w.edit(Change{Op: "skip", Step: "d", Why: "She hates questions"})
	w.edit(Change{Op: "remove", Step: "x3"})
	w.is("active: b now, a ahead, c ahead, d skipped")
	w.open(1)
	w.done()
	w.refused(Change{Op: "update", Step: "b", Set: Fields{Title: str("x")}}, "is over")
	w.refused(Change{Op: "add", After: str(""), Set: Fields{Kind: str(Tell), Title: str("x")}}, "before one that is over")
	w.refused(Change{Op: "move", Step: "c", After: str("")}, "before one that is over")
	w.refused(Change{Op: "remove", Step: "gone"}, "no step")
	w.refused(Change{Op: "goBack", Step: "a"}, "already")
	w.edit(Change{Op: "goBack", Step: "d"})
	w.is("active: b done, a now, c ahead, d ahead")
	// what a person does becomes a wait, and so has no follow-up
	three := 3
	w.edit(Change{Op: "update", Step: "a", Set: Fields{Kind: str(Wait), After: &three}})
	w.open(0)
	w.is("active: b done, a now, c ahead, d ahead")
}

func TestPauseStopAndDelete(t *testing.T) {
	w := begin(t, bug[1], bug[2])
	due := w.now()["due"]
	w.edit(Change{Op: "pause"})
	w.is("paused: b ahead, c ahead")
	w.open(0)
	w.a.Now = w.a.Now.Add(time.Hour)
	w.edit(Change{Op: "resume"})
	if f := w.now(); f["due"] != due {
		t.Errorf("due %v after the pause, not %v", f["due"], due)
	}
	delete(w.acts, w.p.Steps[0].FollowUp)
	w.keep()
	w.is("active: b skipped, c now")
	w.edit(Change{Op: "stop", Why: "Moved away"})
	w.is("stopped: b skipped, c ahead")
	w.refused(Change{Op: "pause"}, "going on")
	w.refused(Change{Op: "goBack", Step: "b"}, "stopped")
	w.edit(Change{Op: "resume"})
	w.edit(Change{Op: "skip", Step: "c"})
	w.is("finished: b skipped, c skipped")
	w.edit(Change{Op: "add", Set: Fields{Kind: str(Tell), Title: str("One more")}})
	w.is("active: b skipped, c skipped, x6 now")
}

func TestTakenBack(t *testing.T) {
	w := begin(t, bug[0], bug[1])
	first := w.now()
	w.done()
	first["done"] = false
	w.keep()
	w.is("active: a now, b ahead")
	w.open(1)
	w.done()
	first["done"] = false
	w.now()["done"] = true // the next one was done too, so the plan goes on from there
	w.keep()
	w.is("finished: a done, b done")
	last := w.acts[w.p.Steps[1].FollowUp]
	last["done"] = false // neither is done now, so it is at the first of them again
	w.keep()
	w.is("active: a now, b ahead")
	w.open(1)
}

func TestWorkingDays(t *testing.T) {
	w := begin(t, Step{ID: "a", Kind: Tell, Title: "x"}, Step{ID: "b", Kind: Tell, Title: "y", After: 3, Unit: "workdays"})
	w.a.Profiles = []Profile{{User: "1", Zone: "Europe/Berlin", Hours: map[string][]when.Span{"mon": {{Start: "10:00", End: "12:00"}}, "thu": {{Start: "08:00", End: "12:00"}}, "fri": {{Start: "08:00", End: "12:00"}}}}}
	w.a.Holidays = []when.Holiday{{Name: "Day off", Date: "2027-01-07"}}
	w.a.Away = []AwayTime{{User: "1", Start: "2027-01-10T23:00:00Z", End: "2027-01-11T23:00:00Z"}, {User: "2", Start: "2027-01-01T00:00:00Z", End: "2028-01-01T00:00:00Z"}}
	w.done()
	// Friday 8, not Thursday (holiday), not Monday 11 (away): Friday 8, Thursday 14, Friday 15
	if f := w.now(); f["due"] != "2027-01-15T07:00:00Z" {
		t.Errorf("due %v", f["due"])
	}
}

func TestSteps(t *testing.T) {
	for _, c := range []struct {
		s    Step
		says string
	}{
		{Step{Kind: "maybe", Title: "x"}, "no kind"}, {Step{Kind: Until}, "taken, doing"}, {Step{Kind: Until, Stage: "sold"}, "sold"}, {Step{Kind: Do}, "in a few words"}, {Step{Kind: Wait}, "how long"},
		{Step{Kind: Tell, Title: "x", Channel: "fax"}, "fax"}, {Step{Kind: Tell, Title: "x", Unit: "years"}, "years"},
		{Step{Kind: Tell, Title: "x", Who: "Ana"}, "user id"}, {Step{Kind: Tell, Title: strings.Repeat("x", 201)}, "200"},
		{Step{Kind: Tell, Title: "x", After: -1}, "0 to"},
	} {
		if _, err := Edit(Of{}, Change{Op: "copy", Steps: []Step{c.s}}, false); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%+v: %v, not %q", c.s, err, c.says)
		}
	}
	o, err := Edit(Of{}, Change{Op: "copy", ID: "n", Steps: append(bug[:1:1], bug[0], Step{ID: "z", Kind: Do, Title: "done before", State: Done, FollowUp: "f"})}, false)
	if err != nil || len(o.Steps) != 3 || o.Steps[1].ID != "n-2" || o.Steps[2].State != "" || o.Steps[2].FollowUp != "" {
		t.Errorf("copied %+v, %v", o.Steps, err)
	}
	if _, err := Edit(o, Change{Op: "skip", Step: "a"}, false); err == nil {
		t.Error("a template's step was skipped")
	}
	many := make([]Step, MaxSteps+1)
	for i := range many {
		many[i] = Step{ID: fmt.Sprint(i), Kind: Tell, Title: "x"}
	}
	if _, err := Edit(Of{}, Change{Op: "copy", Steps: many}, true); err == nil {
		t.Error("too many steps were taken")
	}
	// every step a wait that has passed: the plan runs through them at once
	w := begin(t, Step{ID: "a", Kind: Wait, After: 1, Unit: "hours"}, Step{ID: "b", Kind: Wait, After: 1, Unit: "hours"})
	if (Step{Kind: Wait, After: 1, Unit: "workdays"}).Says() != "Wait 1 working day" {
		t.Error("a wait says it wrongly")
	}
	w.a.Now = w.a.Now.Add(time.Hour)
	w.keep()
	w.is("active: a done, b now")
}
