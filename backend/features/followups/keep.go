package followups

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/calendar/when"
	"github.com/SgtFlame/foundation/backend/features/text"
)

// Layout is how times are written.
const Layout = "2006-01-02T15:04:05Z"

// early is how much before its time a wait is over, since the job that looks
// at it may start a moment early by the clock of another machine.
const early = 5 * time.Second

// morning is when something due on a day is due, for somebody whose hours
// that day are not known.
const morning = "09:00"

// Plan is a plan's record.
type Plan struct {
	Of
	ID      string `json:"_id"`
	Name    string `json:"name"`
	Contact string `json:"contact"`
	Company string `json:"company"`
	Deal    string `json:"deal"`
	Channel string `json:"channel"`
	Owner   string `json:"owner"`
	// Zone is the zone of whoever began it, for an owner whose profile has none
	Zone string `json:"zone"`
}

// FollowUp is a CRM activity as it is now.
type FollowUp struct {
	ID     string `json:"_id"`
	Done   bool   `json:"done"`
	Due    string `json:"due"`
	At     string `json:"at"`
	Todo   string `json:"todo"`
	TodoAt string `json:"todoAt"`
	Owner  string `json:"owner"`
	// Subject is its words, which a reminder changes when the work is gone
	Subject string `json:"subject"`
	// Seq is its latest change: a write is refused when it changed since
	Seq uint64 `json:"_seq"`
}

// Profile, AwayTime are the People app's records.
type (
	Profile struct {
		User  string                 `json:"user"`
		Zone  string                 `json:"zone"`
		Hours map[string][]when.Span `json:"workingHours"`
	}
	AwayTime struct {
		User  string `json:"user"`
		Start string `json:"start"`
		End   string `json:"end"`
	}
)

// Around is what Keep is given beside the plan.
type Around struct {
	FollowUps []FollowUp
	Profiles  []Profile
	Away      []AwayTime
	Holidays  []when.Holiday
	// Values fill a text's {{fields}}: firstName, name, company, about, me
	Values map[string]string
	// Work is what the plan follows; nil when it follows nothing, or nothing
	// that can be read, and its until steps are passed by hand
	Work *Work
	Now  time.Time
}

// Write is one change to a follow-up.
type Write struct {
	ID     string         `json:"id"`
	Values map[string]any `json:"values,omitempty"`
	Set    map[string]any `json:"set,omitempty"`
	Delete bool           `json:"delete,omitempty"`
	Expect uint64         `json:"expect,omitempty"`
}

// Kept is what brings a plan in step.
type Kept struct {
	// Set are the plan's fields that change; empty when it is in step
	Set map[string]any
	// Writes are the follow-ups to make, change and take away
	Writes []Write
	// Wake is when to look at the plan again; zero for no time
	Wake time.Time
}

// fallbacks are what a text says where nothing is known.
var fallbacks = map[string]string{"firstName": "there", "name": "there", "company": "your company", "about": "this", "me": ""}

// Keep brings a plan in step with its follow-ups and the clock: a step whose
// follow-up is ticked off is done, the next one begins, and what a changed
// plan no longer wants is taken away. It is worked out from how things are,
// never from what happened, so doing it twice changes nothing.
func Keep(p Plan, a Around) (Kept, error) {
	k := keeper{p: p, a: a, by: map[string]FollowUp{}}
	k.p.Steps = slices.Clone(p.Steps)
	for i := range k.p.Steps {
		k.p.Steps[i].Dirty = slices.Clone(k.p.Steps[i].Dirty)
	}
	for _, f := range a.FollowUps {
		k.by[f.ID] = f
	}
	before := map[string]string{} // as text, since the steps are changed in place
	for name, v := range k.summary() {
		before[name] = fmt.Sprint(v)
	}
	if err := k.run(); err != nil {
		return Kept{}, err
	}
	out := Kept{Set: map[string]any{}, Writes: k.writes, Wake: k.wake}
	for name, v := range k.summary() {
		if fmt.Sprint(v) != before[name] {
			out.Set[name] = v
		}
	}
	return out, nil
}

type keeper struct {
	p      Plan
	a      Around
	by     map[string]FollowUp
	writes []Write
	wake   time.Time
}

// summary are the plan's fields that Keep may change; nil clears one.
func (k *keeper) summary() map[string]any {
	p := k.p
	m := map[string]any{"status": p.Status, "outcome": orNil(p.Outcome), "endedAt": orNil(p.EndedAt), "round": p.Round,
		"dropped": list(p.Dropped), "ticked": list(p.Ticked), "steps": p.Steps, "current": nil, "step": nil, "due": nil}
	if i := next(p.Steps); i >= 0 && p.Steps[i].State == Now {
		m["current"], m["step"], m["due"] = p.Steps[i].ID, k.fill(p.Steps[i].Says(), true), orNil(p.Steps[i].Due)
	}
	return m
}

func list(xs []string) any {
	if len(xs) == 0 {
		return nil
	}
	return xs
}

func orNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Says is a step in a few words.
func (s Step) Says() string {
	if s.Title != "" || !waits(s.Kind) {
		return s.Title
	}
	if s.Kind == Until {
		return waitsFor[s.Stage]
	}
	n, unit := s.After, map[string]string{"hours": "hour", "days": "day", "workdays": "working day", "weeks": "week"}[s.Unit]
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("Wait %d %s", n, unit)
}

func (k *keeper) run() error {
	now := k.a.Now.UTC().Format(Layout)
	for _, id := range k.p.Dropped {
		if f, ok := k.by[id]; ok && !f.Done {
			k.remove(id)
		}
	}
	for _, id := range k.p.Ticked {
		k.tick(id, now)
	}
	k.p.Dropped, k.p.Ticked = nil, nil

	for k.takenBack() { // and the one before it, when that one is not ticked off either
	}
	for i := range k.p.Steps {
		s := &k.p.Steps[i]
		if !s.Open {
			continue
		}
		f, there := k.by[s.FollowUp]
		switch {
		case s.State == Now && s.Kind == Until:
			if !there || f.Done { // the reminder was seen, so the next comes as long after
				s.FollowUp, s.Open, s.Asked, s.Due, s.Dirty = "", false, now, "", nil
			}
		case s.State == Done:
			k.tick(s.FollowUp, now)
			s.Open = false
		case s.State != Now:
			drop(&k.p.Of, i)
		case !there:
			s.State, s.Why, s.At, s.Open, s.Dirty = Skipped, "Its follow-up was deleted", now, false, nil
		case f.Done:
			s.State, s.At, s.By, s.Open, s.Dirty = Done, now, f.Owner, false, nil
			if f.At != "" {
				s.At = f.At
			}
		}
	}
	if k.p.Status != Active {
		k.withdraw()
		return nil
	}

	for range 2 * (MaxSteps + 1) {
		i := next(k.p.Steps)
		for j := range k.p.Steps { // a step put before the one the plan was at comes first
			if j != i && k.p.Steps[j].State == Now {
				k.unmake(j)
				begun(&k.p.Of, j)
			}
		}
		if i < 0 {
			if len(k.p.Steps) > 0 { // one without steps waits for its first
				k.p.Status, k.p.EndedAt = Finished, now
			}
			return nil
		}
		s := &k.p.Steps[i]
		if k.overtaken(i) {
			k.unmake(i)
			s.State, s.Why, s.At, s.Due, s.Dirty = Skipped, Overtaken, now, "", nil
			continue
		}
		if s.State == Ahead {
			if err := k.begin(s, now); err != nil {
				return err
			}
		}
		if s.Kind == Until {
			if !k.reached(*s) {
				return k.remind(i, now)
			}
			k.unmake(i)
			s.State, s.At, s.Due, s.Dirty = Done, now, "", nil
			continue
		}
		if s.Kind != Wait {
			return k.dirty(s)
		}
		if s.Due == "" {
			due, err := k.due(*s)
			if err != nil {
				return err
			}
			s.Due = due
		}
		due, err := when.ParseInstant(s.Due)
		if err != nil {
			return err
		}
		if k.a.Now.Add(early).Before(due) {
			k.wake = due
			return nil
		}
		s.State, s.At = Done, now
	}
	return nil
}

// takenBack reopens the last step that was done when its follow-up is no
// longer ticked off, unless the one after it was acted on.
func (k *keeper) takenBack() bool {
	if k.p.Status != Active && (k.p.Status != Finished || k.p.Outcome == Happy) {
		return false
	}
	i := last(k.p.Steps)
	if i < 0 {
		return false
	}
	s := &k.p.Steps[i]
	f, there := k.by[s.FollowUp]
	if s.Open || s.FollowUp == "" || !there || f.Done || s.Outcome != "" {
		return false
	}
	if j := next(k.p.Steps); j >= 0 && k.p.Steps[j].State == Now {
		n := k.p.Steps[j]
		if g, ok := k.by[n.FollowUp]; ok && (g.Done || g.TodoAt != "") {
			return false
		}
		k.unmake(j)
		begun(&k.p.Of, j)
	}
	s.State, s.Open, s.At, s.By = Now, true, "", ""
	k.p.Status, k.p.EndedAt = Active, ""
	return true
}

// withdraw takes away the open follow-up of a plan that does not go on. When
// it does again the step keeps the time it was due.
func (k *keeper) withdraw() {
	for i := range k.p.Steps {
		if s := &k.p.Steps[i]; s.State == Now {
			due := s.Due
			k.unmake(i)
			begun(&k.p.Of, i)
			s.Due = due
		}
	}
}

// unmake takes away a step's open follow-up at once.
func (k *keeper) unmake(i int) {
	s := &k.p.Steps[i]
	if s.Open && s.FollowUp != "" {
		if f, ok := k.by[s.FollowUp]; ok && !f.Done {
			k.remove(s.FollowUp)
		}
	}
	s.FollowUp, s.Open = "", false
}

func (k *keeper) remove(id string) {
	k.writes = append(k.writes, Write{ID: id, Delete: true, Expect: k.by[id].Seq})
}

func (k *keeper) tick(id, now string) {
	f, ok := k.by[id]
	if !ok || f.Done {
		return
	}
	set := map[string]any{"done": true, "at": now}
	if strings.TrimSpace(f.Todo) != "" && f.TodoAt == "" {
		set["todoAt"] = now
	}
	k.writes = append(k.writes, Write{ID: id, Set: set, Expect: f.Seq})
}

// begin makes a step the one the plan is at.
func (k *keeper) begin(s *Step, now string) error {
	s.State, s.Began, s.Dirty = Now, now, nil
	if s.Kind == Until {
		return nil // remind says when, and makes its follow-up then
	}
	k.p.Round++
	if s.Due == "" { // else it was paused, and is still due when it was
		due, err := k.due(*s)
		if err != nil {
			return err
		}
		s.Due = due
	}
	if s.Kind == Wait {
		return nil
	}
	k.make(s)
	return nil
}

// make makes a step's follow-up, which this round names.
func (k *keeper) make(s *Step) {
	s.FollowUp, s.Open = fmt.Sprintf("fu-%s-%d", k.p.ID, k.p.Round), true
	v := map[string]any{"due": s.Due, "done": false, "owner": orNil(k.who(*s)),
		"source": map[string]any{"link": "workbench:fuPlan/" + k.p.ID, "title": k.p.Name, "kind": "followups", "plan": k.p.ID, "step": s.ID}}
	for name, id := range map[string]string{"contact": k.p.Contact, "company": k.p.Company, "deal": k.p.Deal} {
		if id != "" {
			v[name] = id
		}
	}
	for name, x := range k.words(*s) {
		if x != nil {
			v[name] = x
		}
	}
	k.writes = append(k.writes, Write{ID: s.FollowUp, Values: v})
}

// dirty brings an open follow-up up to its step: what was changed on the
// step, and nothing else, since the follow-up may have been changed itself;
// and the time it is due from the follow-up, which may be moved there.
func (k *keeper) dirty(s *Step) error {
	f, there := k.by[s.FollowUp]
	if !there { // just made
		return nil
	}
	set := map[string]any{}
	if slices.Contains(s.Dirty, "due") {
		due, err := k.due(*s)
		if err != nil {
			return err
		}
		s.Due, set["due"] = due, due
	} else if f.Due != "" {
		s.Due = f.Due
	}
	if slices.Contains(s.Dirty, "who") {
		set["owner"] = orNil(k.who(*s))
	}
	words := k.words(*s)
	for _, name := range s.Dirty {
		switch name {
		case "kind", "title", "message", "stage":
			set["subject"], set["todo"], set["type"] = words["subject"], words["todo"], words["type"]
		case "text":
			set["body"] = words["body"]
		case "channel":
			set["type"] = words["type"]
		}
	}
	s.Dirty = nil
	if len(set) > 0 {
		k.writes = append(k.writes, Write{ID: s.FollowUp, Set: set, Expect: f.Seq})
	}
	return nil
}

func (k *keeper) who(s Step) string {
	if s.Who != "" {
		return s.Who
	}
	return k.p.Owner
}

// words are what a step's follow-up says. Something to do before a message is
// what comes first, and the message is what the follow-up is.
func (k *keeper) words(s Step) map[string]any {
	title, message := k.fill(s.Title, true), k.fill(s.Message, true)
	channel := s.Channel
	if channel == "" {
		channel = k.p.Channel
	}
	if channel == "" {
		channel = "message"
	}
	out := map[string]any{"type": channel, "subject": title, "todo": nil, "body": orNil(k.fill(s.Text, false))}
	switch {
	case s.Kind == Until:
		out["type"], out["subject"], out["body"] = "todo", k.reminder(s, k.gone(s)), nil
	case s.Kind == Do && message == "":
		out["type"] = "todo" // a thing to do, with no message after it
	case s.Kind == Do:
		out["subject"], out["todo"] = message, title
	}
	return out
}

func (k *keeper) fill(template string, plain bool) string {
	return text.Fill(template, k.a.Values, fallbacks, plain).Text
}

// due is when a step that began is due: so many hours later to the minute,
// or in the morning of a later day of whoever does it.
func (k *keeper) due(s Step) (string, error) {
	from := s.Began
	if s.Asked != "" {
		from = s.Asked
	}
	began, err := when.ParseInstant(from)
	if err != nil {
		return "", err
	}
	if s.After <= 0 {
		return began.UTC().Format(Layout), nil
	}
	if s.Unit == "hours" {
		return began.Add(time.Duration(s.After) * time.Hour).UTC().Format(Layout), nil
	}
	hours := when.WorkingHours{}
	who := k.who(s)
	for _, p := range k.a.Profiles {
		if p.User == who {
			hours.Zone, hours.Days = p.Zone, p.Hours
		}
	}
	if hours.Zone == "" {
		hours.Zone = k.p.Zone
	}
	loc, err := when.Location(hours.Zone)
	if err != nil {
		loc = time.UTC // a zone nobody knows any more never stops a plan
	}
	if !slices.ContainsFunc([]string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}, func(d string) bool { return len(hours.Days[d]) > 0 }) {
		hours.Days = when.DefaultWorkingHours("").Days
	}
	local := began.In(loc)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	switch s.Unit {
	case "weeks":
		day = day.AddDate(0, 0, 7*s.After)
	case "workdays":
		if day, err = k.workdays(day, s.After, hours, who, loc); err != nil {
			return "", err
		}
	default:
		day = day.AddDate(0, 0, s.After)
	}
	return start(day, hours, loc).UTC().Format(Layout), nil
}

var weekdays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// start is when work begins on a day.
func start(day time.Time, hours when.WorkingHours, loc *time.Location) time.Time {
	at := morning
	if spans := hours.Days[weekdays[day.Weekday()]]; len(spans) > 0 {
		at = spans[0].Start
		for _, s := range spans[1:] {
			at = min(at, s.Start)
		}
	}
	t, err := time.Parse("15:04", at)
	if err != nil {
		t, _ = time.Parse("15:04", morning)
	}
	return when.Instant(time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, loc), loc)
}

// workdays is the n-th day after day that somebody works: not a weekday
// without hours, not a holiday, and not one they are away on.
func (k *keeper) workdays(day time.Time, n int, hours when.WorkingHours, who string, loc *time.Location) (time.Time, error) {
	off := map[string]bool{}
	list, err := when.Holidays(k.a.Holidays, day, day.AddDate(10, 0, 0))
	if err != nil {
		return day, err
	}
	for _, h := range list {
		off[h.Date] = true
	}
	works := func(d time.Time) bool {
		if len(hours.Days[weekdays[d.Weekday()]]) == 0 || off[d.Format(when.DateLayout)] {
			return false
		}
		at := start(d, hours, loc)
		for _, w := range k.a.Away {
			if w.User != who {
				continue
			}
			from, err := when.ParseInstant(w.Start)
			if err != nil {
				continue
			}
			to, err := when.ParseInstant(w.End)
			if err == nil && !at.Before(from) && at.Before(to) {
				return false
			}
		}
		return true
	}
	at := day
	for range 366 * 10 {
		at = at.AddDate(0, 0, 1)
		if works(at) {
			if n--; n == 0 {
				return at, nil
			}
		}
	}
	return day.AddDate(0, 0, 7), nil // never at work for ten years: a week is as good as any
}
