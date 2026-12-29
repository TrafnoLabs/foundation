package followups

import (
	"slices"
	"unicode"

	"github.com/SgtFlame/foundation/backend/features/calendar/when"
)

// Overtaken is why a message was skipped that the work had left behind.
const Overtaken = "Overtaken"

// The entity types of the work a plan can follow.
const (
	Task   = "taskItem"
	Ticket = "supTicket"
)

// Work is the task or ticket a plan follows, as far as it has got.
type Work struct {
	// Stage is how far it has got, empty for nowhere yet
	Stage string
	// At is when it was done, when known, and OutAt when it was marked as out
	At, OutAt string
	// Gone tells that it will not get further: it was deleted, dismissed or
	// put away before it was done
	Gone bool
}

// Watched is the task or ticket as its app keeps it, and Category that of the
// status the task is in: todo, doing or done.
type Watched struct {
	Entity   string `json:"entity"`
	Category string `json:"category"`
	// Record is nil when it was deleted
	Record *struct {
		State       string `json:"state"`
		Assignees   []any  `json:"assignees"`
		CompletedAt string `json:"completedAt"`
		OutAt       string `json:"outAt"`
		Status      string `json:"status"`
		Assignee    any    `json:"assignee"`
		SolvedAt    string `json:"solvedAt"`
		ClosedAt    string `json:"closedAt"`
	} `json:"record"`
}

// Work says how far a task or ticket has got.
func (w Watched) Work() Work {
	r := w.Record
	if r == nil {
		return Work{Gone: true}
	}
	if w.Entity == Ticket {
		held := r.Assignee != nil && r.Assignee != ""
		switch r.Status {
		case "solved", "closed":
			at := r.SolvedAt
			if at == "" {
				at = r.ClosedAt
			}
			return Work{Stage: WorkDone, At: at}
		case "open", "pending", "hold":
			if held {
				return Work{Stage: Doing}
			}
			return Work{Stage: Taken} // somebody answered it
		}
		if held {
			return Work{Stage: Taken}
		}
		return Work{}
	}
	switch {
	case w.Category == "done" && r.OutAt != "":
		return Work{Stage: Out, At: r.CompletedAt, OutAt: r.OutAt}
	case w.Category == "done":
		return Work{Stage: WorkDone, At: r.CompletedAt} // put away afterwards or not
	case r.State == "archived":
		return Work{Gone: true}
	case r.State == "proposed":
		return Work{} // nobody has accepted it yet
	case w.Category == "doing":
		return Work{Stage: Doing}
	case len(r.Assignees) > 0:
		return Work{Stage: Taken}
	}
	return Work{}
}

var (
	waitsFor = map[string]string{Taken: "Wait until somebody has taken it", Doing: "Wait until it is being worked on", WorkDone: "Wait until it is done", Out: "Wait until it is out"}
	notYet   = map[string]string{Taken: "Nobody has taken {{about}} yet", Doing: "Nobody is working on {{about}} yet", WorkDone: "{{about}} is not done yet", Out: "{{about}} is not out yet"}
)

const goneWords = "{{about}} will not be done: tell {{firstName}}, follow other work or stop the plan"

// reached tells whether the work got to where an until step waits for it. It
// is worked out from how the work is now, so a stage further on counts.
func (k *keeper) reached(s Step) bool {
	w := k.a.Work
	if w == nil || slices.Index(stages, w.Stage) < slices.Index(stages, s.Stage) {
		return false
	}
	if s.Since == "" || w.Stage != WorkDone && w.Stage != Out {
		return true
	}
	// The plan went back: work done before that is what was not good enough
	got := w.At
	if s.Stage == Out {
		got = w.OutAt
	}
	since, err := when.ParseInstant(s.Since)
	if err != nil {
		return true
	}
	at, err := when.ParseInstant(got)
	return err == nil && at.After(since)
}

// overtaken tells whether a message says less than the work has got to: the
// next until step after it is met already.
func (k *keeper) overtaken(i int) bool {
	if s := k.p.Steps[i]; s.Kind != Tell || s.Always {
		return false
	}
	for _, s := range k.p.Steps[i+1:] {
		if s.Kind == Until && !s.settled() {
			return k.reached(s)
		}
	}
	return false
}

// gone tells whether the work will not get to where a step waits for it.
func (k *keeper) gone(s Step) bool { return k.a.Work != nil && k.a.Work.Gone && !k.reached(s) }

func (k *keeper) reminder(s Step, gone bool) string {
	words := s.Message
	switch {
	case gone:
		words = goneWords
	case words == "":
		words = notYet[s.Stage]
	}
	out := []rune(k.fill(words, true))
	if len(out) > 0 { // with nothing to name it begins with "this"
		out[0] = unicode.ToUpper(out[0])
	}
	return string(out)
}

// remind makes the follow-up of an until step whose work has not got there in
// time, or never will, and says when to look again.
func (k *keeper) remind(i int, now string) error {
	s := &k.p.Steps[i]
	gone := k.gone(*s)
	if s.Open {
		f := k.by[s.FollowUp]
		if !slices.Contains(s.Dirty, "due") {
			if gone && f.Subject == k.reminder(*s, false) {
				s.Dirty = union(s.Dirty, []string{"title"})
			}
			return k.dirty(s)
		}
		k.unmake(i) // it is to remind at another time
		s.Due = ""
	}
	s.Dirty = nil
	switch {
	case gone && s.Asked == "":
		s.Due = now
	case s.After == 0:
		s.Due = ""
		return nil
	case s.Due == "":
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
	k.p.Round++
	k.make(s)
	return nil
}
