package ui

import (
	"fmt"

	"github.com/SgtFlame/foundation/backend/features"
)

// maxGoOn is how many times in a row a handler may go on by itself after
// one event of a person's.
const maxGoOn = 2000

// goOn is a handler that runs by itself once the one that asked is done.
type goOn struct {
	args    features.ServiceArgs
	request string
	inst    string // the instance's key path
	name    string // the graph's name in its prefab
	payload map[string]any
	round   int
}

// GoOn runs one of the instance's own handlers again after this one, as a
// run of its own: what this one changed is on the page by then, and what
// the person does meanwhile comes first or in between (forge 099-123). It
// is how work longer than a handler may take is done in steps while its
// page is open; it ends when the page closes, so work that must be
// finished whatever happens is a job. It belongs to the same request, so
// the steps are one gesture. A page that writes nothing (a design canvas)
// does one step.
func (h *Handle) GoOn(name string, payload map[string]any) error {
	switch {
	case h.inst == nil || h.gone != nil:
		return fmt.Errorf("Go on runs only in a prefab's handler")
	case h.inst.prefab.Graphs[name] == "":
		return fmt.Errorf("%s has no handler %s", h.inst.prefab.Name, name)
	case h.rounds >= maxGoOn:
		return fmt.Errorf("the handler went on %d times in a row", maxGoOn)
	case h.Dry():
		return nil
	}
	args := h.ServiceArgs
	args.Ctx = h.s.ctx // the page's: this run's own ends with it
	h.s.next = append(h.s.next, goOn{args: args, request: h.request, inst: h.inst.kp, name: name, payload: payload, round: h.rounds + 1})
	return nil
}

// goingOn starts what the event just handled asked to run next.
func (s *Session) goingOn() {
	next := s.next
	s.next = nil
	for _, n := range next {
		go s.runNext(n)
	}
}

func (s *Session) runNext(n goOn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inst := s.instances[n.inst]
	if s.closed || inst == nil || s.stale(n.name) {
		return
	}
	h := &Handle{ServiceArgs: s.onBranch(n.args), Payload: n.payload, Params: s.params, s: s, request: n.request, inst: inst, rounds: n.round}
	if err := s.runInstanceHandler(h, n.name); err != nil {
		s.next = nil
		s.handlerFailed(n.args, n.name, err)
	}
	s.flush(h.actions)
	s.goingOn()
}
