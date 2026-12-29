// Package followups works out what a follow-up plan does next (forge 61a): a
// plan is a person's own copy of a template's steps, and each step a person
// does is a follow-up in the CRM. Edit changes the steps of a template or a
// plan, and Keep brings a plan in step with its follow-ups and the clock.
// Everything here is pure; the followups library app holds the records.
package followups

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// What a step is.
const (
	Do   = "do"   // something to do, then a message or none
	Tell = "tell" // a message to them
	Wait = "wait" // time to pass
	Ask  = "ask"  // asking how it went
	// Until is the work it follows getting somewhere: Stage says where
	Until = "until"
)

// Stages are where an until step waits for the work to get, each counting for
// those before it.
const (
	Taken    = "taken" // somebody has it
	Doing    = "doing"
	WorkDone = "done"
	Out      = "out" // it reached the people it is for
)

// Where a plan's step stands.
const (
	Ahead   = "ahead"
	Now     = "now"
	Done    = "done"
	Skipped = "skipped"
)

// Where a plan stands.
const (
	Active   = "active"
	Paused   = "paused"
	Finished = "finished"
	Stopped  = "stopped"
)

// How it went.
const (
	Happy    = "happy"
	NotYet   = "notYet"
	NoAnswer = "noAnswer"
)

// Limits of a template or plan.
const (
	MaxSteps = 50
	maxTitle = 200
	maxText  = 20000
	maxAfter = 1000
)

var (
	kinds    = []string{Do, Tell, Until, Wait, Ask}
	stages   = []string{Taken, Doing, WorkDone, Out}
	units    = []string{"hours", "days", "workdays", "weeks"}
	channels = []string{"call", "email", "linkedin", "message", "meeting"}
)

// Step is one step of a template, or of a plan, which also says where the
// step stands.
type Step struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title,omitempty"`
	// Message is, for something to do, the message that follows it, and for
	// an until step what its reminder says when not the usual words
	Message string `json:"message,omitempty"`
	Text    string `json:"text,omitempty"`
	Channel string `json:"channel,omitempty"` // the plan's when empty
	Who     string `json:"who,omitempty"`     // the plan's owner when empty
	After   int    `json:"after"`
	Unit    string `json:"unit,omitempty"`
	// Stage is where an until step waits for the work to get; After is then
	// how long until it reminds whoever does it, 0 for never
	Stage string `json:"stage,omitempty"`
	// Always sends a message though the work has got further than it says
	Always bool `json:"always,omitempty"`

	State string `json:"state,omitempty"`
	Why   string `json:"why,omitempty"`
	// FollowUp is the CRM activity made for it, and Open whether that one
	// still has to be ticked off or taken away
	FollowUp string `json:"followUp,omitempty"`
	Open     bool   `json:"open,omitempty"`
	Began    string `json:"began,omitempty"`
	Due      string `json:"due,omitempty"`
	At       string `json:"at,omitempty"`
	By       string `json:"by,omitempty"`
	Outcome  string `json:"outcome,omitempty"`
	// From is the template's step it was copied from, Own whether it was
	// changed since, for this person only
	From string `json:"from,omitempty"`
	Own  bool   `json:"own,omitempty"`
	// Since is when the plan went back to it: only work that got there after
	// that counts. Asked is when its last reminder was ticked off, from which
	// the next one is counted
	Since string `json:"since,omitempty"`
	Asked string `json:"asked,omitempty"`
	// Dirty are the fields changed while its follow-up was open, which that
	// follow-up does not have yet
	Dirty []string `json:"dirty,omitempty"`
}

func (s Step) settled() bool { return s.State == Done || s.State == Skipped }

// Of is what steps belong to: a template (without State) or a plan.
type Of struct {
	Status  string `json:"status,omitempty"`
	Why     string `json:"why,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	Current string `json:"current,omitempty"`
	EndedAt string `json:"endedAt,omitempty"`
	Round   int    `json:"round,omitempty"`
	// Dropped are follow-ups made for steps that no longer want them, Ticked
	// those of steps that were over and are to be done again
	Dropped []string `json:"dropped,omitempty"`
	Ticked  []string `json:"ticked,omitempty"`
	Steps   []Step   `json:"steps"`
}

// Change is one change to the steps.
type Change struct {
	// Op is copy, add, update, move, remove, and for a plan skip, pass (an
	// until step whose work got there), reset, goBack, outcome, owner, pause, resume or stop
	Op   string `json:"op"`
	Step string `json:"step"`
	// Set are a step's fields by name, for add and update; an update leaves
	// the others
	Set Fields `json:"set"`
	// After is the step to put it after: "" puts it first, nothing leaves it
	// at the end (add)
	After *string `json:"after"`
	// Steps are those to copy (copy), or the template's (reset)
	Steps   []Step `json:"steps"`
	Why     string `json:"why"`
	Outcome string `json:"outcome"`
	// ID is the id of a step that is added, Now and By when and by whom
	ID  string `json:"id"`
	Now string `json:"now"`
	By  string `json:"by"`
	// Fields are those of the plan that changed (owner)
	Fields []string `json:"fields"`
}

// Fields are a step's fields as a person sends them.
type Fields struct {
	Kind    *string `json:"kind"`
	Title   *string `json:"title"`
	Message *string `json:"message"`
	Text    *string `json:"text"`
	Channel *string `json:"channel"`
	Who     *string `json:"who"`
	After   *int    `json:"after"`
	Unit    *string `json:"unit"`
	Stage   *string `json:"stage"`
	Always  *bool   `json:"always"`
	// From says which of the template's steps an added one is, when a step
	// that was removed is put back
	From *string `json:"from"`
	// Own is false for one put back as the template has it
	Own *bool `json:"own"`
}

func (f Fields) onto(s *Step) (changed []string) {
	set := func(name string, to *string, from *string) {
		if from != nil && strings.TrimSpace(*from) != *to {
			*to = strings.TrimSpace(*from)
			changed = append(changed, name)
		}
	}
	set("kind", &s.Kind, f.Kind)
	set("title", &s.Title, f.Title)
	set("message", &s.Message, f.Message)
	set("text", &s.Text, f.Text)
	set("channel", &s.Channel, f.Channel)
	set("who", &s.Who, f.Who)
	set("due", &s.Unit, f.Unit)
	set("stage", &s.Stage, f.Stage)
	if f.Always != nil && *f.Always != s.Always {
		s.Always = *f.Always
		changed = append(changed, "always")
	}
	if f.After != nil && *f.After != s.After {
		s.After = *f.After
		changed = append(changed, "due")
	}
	return changed
}

// check says what is wrong with a step, and gives it its defaults.
func check(s *Step) error {
	if s.Unit == "" {
		s.Unit = "days"
	}
	switch {
	case s.Kind == "":
		return errors.New("say what kind of step it is: do, tell, until, wait or ask")
	case !slices.Contains(kinds, s.Kind):
		return fmt.Errorf("there is no kind of step %q: it is do, tell, until, wait or ask", s.Kind)
	case !slices.Contains(units, s.Unit):
		return fmt.Errorf("a time is so many hours, days, workdays or weeks, not %q", s.Unit)
	case s.After < 0 || s.After > maxAfter:
		return fmt.Errorf("a step comes 0 to %d %s after the one before", maxAfter, s.Unit)
	case utf8.RuneCountInString(s.Title) > maxTitle || utf8.RuneCountInString(s.Message) > maxTitle:
		return fmt.Errorf("a step's title holds at most %d characters", maxTitle)
	case utf8.RuneCountInString(s.Text) > maxText:
		return fmt.Errorf("a message holds at most %d characters", maxText)
	case s.Channel != "" && !slices.Contains(channels, s.Channel):
		return fmt.Errorf("there is no way to reach them called %q: it is call, email, linkedin, message or meeting", s.Channel)
	case strings.Trim(s.Who, "0123456789") != "":
		return errors.New("who does it is a user id, or empty for the plan's owner")
	}
	if s.Kind != Tell {
		s.Always = false
	}
	if s.Kind != Until {
		s.Stage = ""
	} else {
		if s.Stage == "" {
			return errors.New("say what it waits for: taken, doing, done or out")
		}
		if !slices.Contains(stages, s.Stage) {
			return fmt.Errorf("work does not get to %q: it is taken, doing, done or out", s.Stage)
		}
		s.Text, s.Channel = "", "" // it only reminds, and writes to nobody
		return nil
	}
	if s.Kind == Wait {
		if s.After == 0 {
			return errors.New("say how long to wait")
		}
		// A step that became a wait has nobody to write to
		s.Message, s.Text, s.Channel, s.Who = "", "", "", ""
		return nil
	}
	if s.Title == "" {
		return errors.New("say in a few words what the step is")
	}
	if s.Kind != Do {
		s.Message = ""
	}
	return nil
}

// plain is a step without what happened to it.
func plain(s Step) Step {
	return Step{ID: s.ID, Kind: s.Kind, Title: s.Title, Message: s.Message, Text: s.Text, Channel: s.Channel, Who: s.Who, After: s.After, Unit: s.Unit, Stage: s.Stage, Always: s.Always}
}

// Edit applies one change to the steps of a plan, or of a template (plan
// false). Its errors are for the person who asked.
func Edit(o Of, c Change, plan bool) (Of, error) {
	o.Steps, o.Dropped, o.Ticked = slices.Clone(o.Steps), slices.Clone(o.Dropped), slices.Clone(o.Ticked)
	at := slices.IndexFunc(o.Steps, func(s Step) bool { return s.ID == c.Step })
	need := func() error {
		if c.Step == "" || at < 0 {
			return fmt.Errorf("there is no step %q here: it may have been removed meanwhile", c.Step)
		}
		if o.Steps[at].settled() {
			return errors.New("this step is over, so it stays as it was: go back to it to do it again")
		}
		return nil
	}
	reopen := func() {
		if o.Status == Finished {
			o.Status, o.EndedAt, o.Outcome = Active, "", ""
		}
	}
	switch c.Op {
	case "copy":
		if len(c.Steps) > MaxSteps {
			return o, tooMany()
		}
		o.Steps = make([]Step, 0, len(c.Steps))
		for i, s := range c.Steps {
			s = plain(s)
			if err := check(&s); err != nil {
				return o, fmt.Errorf("step %d: %w", i+1, err)
			}
			if s.ID == "" || slices.ContainsFunc(o.Steps, func(x Step) bool { return x.ID == s.ID }) {
				s.ID = fmt.Sprintf("%s-%d", c.ID, i+1)
			}
			if plan {
				s.State, s.From = Ahead, s.ID
			}
			o.Steps = append(o.Steps, s)
		}
		return o, nil

	case "add":
		if len(o.Steps) >= MaxSteps {
			return o, tooMany()
		}
		s := Step{ID: c.ID}
		c.Set.onto(&s)
		if err := check(&s); err != nil {
			return o, err
		}
		if plan {
			s.State = Ahead
			if c.Set.From != nil {
				s.From = *c.Set.From
				s.Own = s.From != "" && (c.Set.Own == nil || *c.Set.Own)
			}
			reopen()
		}
		to := len(o.Steps)
		if c.After != nil {
			var err error
			if to, err = place(o.Steps, *c.After); err != nil {
				return o, err
			}
		}
		o.Steps = slices.Insert(o.Steps, to, s)
		return o, nil

	case "update":
		if err := need(); err != nil {
			return o, err
		}
		s := &o.Steps[at]
		was := *s
		changed := c.Set.onto(s)
		if err := check(s); err != nil {
			return o, err
		}
		if len(changed) == 0 || !plan {
			return o, nil
		}
		s.Own = s.From != "" && (c.Set.Own == nil || *c.Set.Own)
		if s.State == Now && was.Kind != s.Kind && (waits(was.Kind) || waits(s.Kind)) {
			begun(&o, at) // what waits has no follow-up of its own, so it begins again as what it is now
			return o, nil
		}
		if slices.Contains(changed, "due") {
			s.Due = ""
		}
		if s.State == Now {
			s.Dirty = union(s.Dirty, changed)
		}
		return o, nil

	case "move":
		if err := need(); err != nil {
			return o, err
		}
		if c.After == nil {
			return o, errors.New("say which step to put it after")
		}
		if *c.After == c.Step {
			return o, nil
		}
		s := o.Steps[at]
		rest := slices.Delete(slices.Clone(o.Steps), at, at+1)
		to, err := place(rest, *c.After)
		if err != nil {
			return o, err
		}
		o.Steps = slices.Insert(rest, to, s)
		return o, nil

	case "remove":
		if err := need(); err != nil {
			return o, err
		}
		drop(&o, at)
		o.Steps = slices.Delete(o.Steps, at, at+1)
		return o, nil
	}
	if !plan {
		return o, fmt.Errorf("a template's step cannot be changed by %q", c.Op)
	}

	switch c.Op {
	case "skip":
		if err := need(); err != nil {
			return o, err
		}
		drop(&o, at)
		s := &o.Steps[at]
		s.State, s.Why, s.At, s.By, s.Due, s.Dirty = Skipped, clip(c.Why), c.Now, c.By, "", nil
		return o, nil

	case "pass":
		if err := need(); err != nil {
			return o, err
		}
		if o.Steps[at].Kind != Until {
			return o, errors.New("only a step that waits for the work is passed: tick off or skip this one")
		}
		if at != next(o.Steps) {
			return o, errors.New("the plan has not come to this step yet")
		}
		drop(&o, at) // its reminder says it is not there yet, so it goes
		s := &o.Steps[at]
		s.State, s.At, s.By, s.Due, s.Dirty = Done, c.Now, c.By, "", nil
		return o, nil

	case "reset":
		if err := need(); err != nil {
			return o, err
		}
		s := &o.Steps[at]
		i := slices.IndexFunc(c.Steps, func(x Step) bool { return s.From != "" && x.ID == s.From })
		if i < 0 {
			return o, errors.New("the template no longer has this step")
		}
		t := c.Steps[i]
		changed := Fields{Kind: &t.Kind, Title: &t.Title, Message: &t.Message, Text: &t.Text, Channel: &t.Channel, Who: &t.Who, After: &t.After, Unit: &t.Unit, Stage: &t.Stage, Always: &t.Always}
		out, err := Edit(o, Change{Op: "update", Step: c.Step, Set: changed}, true)
		if err != nil {
			return o, err
		}
		out.Steps[at].Own = false
		return out, nil

	case "goBack":
		if c.Step == "" || at < 0 {
			return o, fmt.Errorf("there is no step %q here: it may have been removed meanwhile", c.Step)
		}
		if o.Status == Stopped {
			return o, errors.New("this plan is stopped: let it go on first")
		}
		first := next(o.Steps)
		switch s := o.Steps[at]; {
		case s.State == Now:
			return o, errors.New("the plan is at this step already")
		case s.State == Ahead:
			return o, errors.New("the plan has not come to this step yet")
		case first >= 0 && at > first: // skipped ahead of its time: it only counts again
			begun(&o, at)
			return o, nil
		}
		for i := at; i < len(o.Steps); i++ {
			again(&o, i, c.Now)
		}
		reopen()
		return o, nil

	case "outcome":
		first := next(o.Steps)
		if !slices.Contains([]string{Happy, NotYet, NoAnswer}, c.Outcome) {
			return o, errors.New("say how it went: happy, notYet or noAnswer")
		}
		if o.Status == Stopped {
			return o, errors.New("this plan is stopped: let it go on first")
		}
		back := -1
		if c.Outcome == NotYet && c.Step != "" {
			if back = at; back < 0 {
				return o, fmt.Errorf("there is no step %q to go back to", c.Step)
			}
			if first >= 0 && back > first {
				return o, errors.New("go back to a step that has been, or go on")
			}
		}
		if c.Outcome == NotYet && back < 0 && !slices.ContainsFunc(o.Steps[max(first, 0):], func(s Step) bool { return s.State == Ahead }) {
			return o, errors.New("they are not happy yet and no step is left: say which step to go back to, or add one")
		}
		// It is what the step the plan is at asked, or the last one that was over
		asked := first
		if asked < 0 || o.Steps[asked].State != Now {
			asked = last(o.Steps)
		}
		if asked >= 0 && asked == first {
			s := &o.Steps[asked]
			if s.Kind == Until {
				drop(&o, asked) // a reminder is not what was asked
			}
			s.State, s.At, s.By, s.Dirty = Done, c.Now, c.By, nil // its follow-up is ticked off by Keep
		}
		if asked >= 0 {
			o.Steps[asked].Outcome = c.Outcome
		}
		if back >= 0 {
			for i := back; i < len(o.Steps); i++ {
				again(&o, i, c.Now)
			}
			reopen()
		}
		o.Outcome = c.Outcome
		if c.Outcome == Happy {
			for i := range o.Steps {
				if s := &o.Steps[i]; !s.settled() {
					drop(&o, i)
					s.State, s.Why, s.At, s.By = Skipped, "They are happy", c.Now, c.By
				}
			}
			if o.Status != Finished {
				o.Status, o.EndedAt = Finished, c.Now
			}
			o.Current = ""
		}
		return o, nil

	case "owner": // the plan's own owner, way to reach them or name changed
		if i := next(o.Steps); i >= 0 && o.Steps[i].State == Now {
			if slices.Contains(c.Fields, "watch") && o.Steps[i].Kind == Until {
				begun(&o, i) // it waits for other work now
				return o, nil
			}
			o.Steps[i].Dirty = union(o.Steps[i].Dirty, c.Fields)
		}
		return o, nil

	case "pause":
		if o.Status != Active {
			return o, errors.New("only a plan that is going on can be paused")
		}
		o.Status, o.Why = Paused, clip(c.Why)
		return o, nil
	case "resume":
		if o.Status != Paused && o.Status != Stopped {
			return o, errors.New("this plan is neither paused nor stopped")
		}
		o.Status, o.Why, o.EndedAt = Active, "", ""
		return o, nil
	case "stop":
		if o.Status != Active && o.Status != Paused {
			return o, errors.New("this plan is over already")
		}
		o.Status, o.Why, o.EndedAt = Stopped, clip(c.Why), c.Now
		return o, nil
	}
	return o, fmt.Errorf("there is no change %q", c.Op)
}

func tooMany() error { return fmt.Errorf("a plan has at most %d steps", MaxSteps) }

func clip(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxTitle {
		s = string(r[:maxTitle])
	}
	return s
}

// next is the first step that is not over, -1 when all are.
func next(steps []Step) int {
	return slices.IndexFunc(steps, func(s Step) bool { return !s.settled() })
}

// last is the last step before the one the plan is at that was done.
func last(steps []Step) int {
	end := next(steps)
	if end < 0 {
		end = len(steps)
	}
	for i := end - 1; i >= 0; i-- {
		if steps[i].State == Done {
			return i
		}
	}
	return -1
}

// place is where a step put after another goes: never among those over.
func place(steps []Step, after string) (int, error) {
	to := 0
	if after != "" {
		i := slices.IndexFunc(steps, func(s Step) bool { return s.ID == after })
		if i < 0 {
			return 0, fmt.Errorf("there is no step %q to put it after: it may have been removed meanwhile", after)
		}
		to = i + 1
	}
	from := next(steps)
	if from < 0 {
		from = len(steps)
	}
	if to < from {
		return 0, errors.New("a step cannot go before one that is over")
	}
	return to, nil
}

// drop lets go of a step's follow-up, for Keep to take away, or to tick off
// when the step was done: that one stays on their timeline.
func drop(o *Of, i int) {
	s := &o.Steps[i]
	switch {
	case !s.Open || s.FollowUp == "":
	case s.State == Done:
		o.Ticked = append(o.Ticked, s.FollowUp)
	default:
		o.Dropped = append(o.Dropped, s.FollowUp)
	}
	s.FollowUp, s.Open = "", false
}

// begun makes a step one that has not begun.
func begun(o *Of, i int) {
	drop(o, i)
	s := &o.Steps[i]
	s.State, s.Why, s.Began, s.Due, s.At, s.By, s.Outcome, s.Asked, s.Dirty = Ahead, "", "", "", "", "", "", "", nil
}

// again makes a step one to be done again: work that got there before does
// not count any more.
func again(o *Of, i int, now string) {
	begun(o, i)
	if s := &o.Steps[i]; s.Kind == Until {
		s.Since = now
	}
}

// waits tells whether a kind of step waits, for time or for the work.
func waits(kind string) bool { return kind == Wait || kind == Until }

func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, x := range b {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// Fields are what a record of these steps holds: of a template the steps
// alone. A field that is empty is nil, which clears it.
func (o Of) Fields(plan bool) map[string]any {
	steps := o.Steps
	if steps == nil {
		steps = []Step{}
	}
	if !plan {
		return map[string]any{"steps": steps}
	}
	return map[string]any{"steps": steps, "status": o.Status, "why": orNil(o.Why), "outcome": orNil(o.Outcome), "current": orNil(o.Current),
		"endedAt": orNil(o.EndedAt), "dropped": list(o.Dropped), "ticked": list(o.Ticked)}
}
