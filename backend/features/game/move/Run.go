package gamemove

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/samber/oops"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/controlplane/ctl"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
)

// maxTries is how often a step that fails is tried before the games are put
// back, while that is still possible.
const maxTries = 5

// errStopped ends the work on a move that its person stopped.
var errStopped = errors.New("stopped")

// Run works on the moves, one process at a time, until ctx ends.
func Run(ctx context.Context, deps func() Deps, process string, every time.Duration) {
	js := deps().JetStream
	if js == nil {
		return
	}
	lease := ctl.NewLease(js, "game-moves", process)
	go lease.Run(ctx)
	var mu sync.Mutex
	working := map[string]bool{}
	for {
		if d := deps(); lease.Held() && !d.held() {
			kv, err := open(ctx, js)
			var moves []Move
			if err == nil {
				moves, err = all(ctx, js, kv, "")
			}
			if err != nil && ctx.Err() == nil {
				log.Warn(ctx, "the games being moved cannot be read now: %v", err)
			}
			for _, m := range moves {
				k := key(m.User, m.ID)
				if m.Phase == PhaseDone {
					if now().Sub(m.Ended) > keepFor {
						_ = kv.Delete(ctx, k)
					}
					continue
				}
				mu.Lock()
				if !working[k] && !now().Before(m.Again) {
					working[k] = true
					w := &work{ctx: ctx, d: d, kv: kv, m: m, held: lease.Held, copied: map[string]bool{}, members: map[uint64]bool{}, landed: map[live.Area]*landed{}}
					go func() {
						w.run()
						mu.Lock()
						delete(working, k)
						mu.Unlock()
					}()
				}
				mu.Unlock()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// work is one process's work on a move.
type work struct {
	ctx     context.Context
	d       Deps
	kv      jetstream.KeyValue
	m       Move
	held    func() bool
	copied  map[string]bool       // the files this work copied
	members map[uint64]bool       // who is in the other tenant
	landed  map[live.Area]*landed // what is there
	saved   time.Time
}

// change changes the move as it is kept, and takes it over.
func (w *work) change(fn func(m *Move)) error {
	m, err := change(w.ctx, w.kv, key(w.m.User, w.m.ID), func(m *Move) error {
		if m.Started.IsZero() {
			return errStopped // forgotten meanwhile
		}
		fn(m)
		return nil
	})
	if err == nil {
		w.m = m
	}
	return err
}

// check tells whether to go on.
func (w *work) check() error {
	if err := w.ctx.Err(); err != nil {
		return err
	}
	if !w.held() {
		return context.Canceled // another process took over
	}
	m, _, err := read(w.ctx, w.kv, key(w.m.User, w.m.ID))
	if err != nil {
		return err
	}
	if m.Cancel && early(m.Phase) {
		return errStopped
	}
	return nil
}

// run takes the move as far as it goes now.
func (w *work) run() {
	// Neither tenant: one of them may be a personal one, which nobody else
	// is to learn of (forge 79e-1)
	l := log.With("move", w.m.ID)
	for w.m.Phase != PhaseDone && w.check() != context.Canceled {
		phase := w.m.Phase
		next, err := w.step(phase)
		if w.ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return // goes on where it stopped, here or in another process
		}
		msg, refused := isWhy(err)
		var no connections.Refused
		if errors.As(err, &no) {
			msg, refused = no.Message, true
		}
		if o, ok := oops.AsOops(err); ok && trial.Refused(err) {
			msg, refused = o.Public(), true
		}
		switch {
		case err == nil && next == phase: // later: it is not time yet
			return
		case err == nil:
			l.Info(w.ctx, "moving games: %s is done", phase)
			err = w.change(func(m *Move) {
				m.Phase, m.Tries, m.Again = next, 0, time.Time{}
				if early(phase) && m.Cancel { // stopped at the last moment
					m.Phase = PhaseUndo
				}
			})
		case early(phase) && errors.Is(err, errStopped):
			err = w.change(func(m *Move) { m.Phase, m.Tries, m.Again = PhaseUndo, 0, time.Time{} })
		case early(phase) && (refused || w.m.Tries+1 >= maxTries):
			l.Warn(w.ctx, "a move of games is put back at %s: %v", phase, err)
			if !refused {
				msg = "Something went wrong, and it did not get better by trying again. Everything is as it was."
			}
			err = w.change(func(m *Move) { m.Phase, m.Problem, m.Tries, m.Again = PhaseUndo, msg, 0, time.Time{} })
		default:
			l.Warn(w.ctx, "a step of a move of games failed at %s and is tried again: %v", phase, err)
			_ = w.change(func(m *Move) {
				m.Tries++
				m.Again = now().Add(min(5*time.Minute, time.Duration(1<<min(m.Tries, 9))*time.Second))
			})
			return
		}
		if err != nil {
			l.Warn(w.ctx, "a move of games cannot be written down: %v", err)
			return
		}
	}
}

// step does one phase and gives the next, or the same one when it is to be
// looked at again later.
func (w *work) step(p Phase) (Phase, error) {
	switch p {
	case PhasePrepare:
		return PhaseCopy, w.prepare()
	case PhaseCopy:
		return PhaseFinish, w.copy()
	case PhaseFinish:
		return PhaseSwitch, w.finish()
	case PhaseSwitch:
		if err := w.arrive(); err != nil {
			return p, err
		}
		return PhaseRemove, w.change(func(m *Move) { m.Done = m.Total })
	case PhaseRemove:
		if err := w.remove(); err != nil {
			return p, err
		}
		return PhaseErase, w.change(func(m *Move) { m.Outcome, m.Ended = OutcomeMoved, now() })
	case PhaseErase:
		done, err := w.leave()
		if err != nil {
			return p, err
		}
		if !done {
			wait := min(10*time.Minute, max(2*time.Second, now().Sub(w.m.Ended)/4))
			return p, w.change(func(m *Move) { m.Again = now().Add(wait) })
		}
		return PhaseDone, nil
	case PhaseUndo:
		if err := w.undo(); err != nil {
			return p, err
		}
		return PhaseDone, w.change(func(m *Move) {
			m.Phase, m.Outcome, m.Ended = PhaseDone, OutcomeStopped, now() // at once: they may be moved again
			if m.Problem != "" {
				m.Outcome = OutcomeFailed
			}
		})
	}
	return PhaseDone, nil
}

// places writes down which areas and worlds the games have now. One that
// was taken out of its game while it was being copied ends the move.
func (w *work) places() error {
	areas, worlds, err := w.d.placesOf(w.ctx, w.m.From, scopeOf(w.m).games)
	if err != nil {
		return err
	}
	if slices.Equal(areas, w.m.Areas) && slices.Equal(worlds, w.m.Worlds) {
		return nil
	}
	lost := func(was, is []string) bool {
		return slices.ContainsFunc(was, func(id string) bool { return !slices.Contains(is, id) })
	}
	if lost(w.m.Areas, areas) || lost(w.m.Worlds, worlds) {
		return why("An area or a world was taken out of its game while it was copied. Try again.")
	}
	return w.change(func(m *Move) { m.Areas, m.Worlds = areas, worlds })
}

// prepare makes the connections there and counts what goes.
func (w *work) prepare() error {
	there := person(w.ctx, w.m.To, w.m.User)
	for _, c := range w.m.Conns {
		if c.There {
			continue
		}
		if err := connections.Carry(w.ctx, w.d.Connections, w.m.From, there, c.ID, nil); err != nil {
			return err
		}
	}
	if err := w.places(); err != nil {
		return err
	}
	total, s := 0, scopeOf(w.m)
	for area, types := range everything() {
		if err := w.d.each(w.ctx, w.m.From, area, types, func(e live.Event, _ jetstream.Msg) error {
			if s.holds(e) {
				total++
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return w.change(func(m *Move) { m.Total, m.Done = total, 0 })
}

// copy copies what the games are made of while they go on here. Nothing of
// it is to be seen there, since the games are not there yet.
func (w *work) copy() error {
	_, err := w.parts(func(n int) error {
		if time.Since(w.saved) >= time.Second {
			w.saved = time.Now()
			if err := w.change(func(m *Move) { m.Done = min(m.Done+n, m.Total) }); err != nil {
				return err
			}
		}
		return w.check()
	})
	return err
}

// parts copies what is new of what the games are made of.
func (w *work) parts(progress func(int) error) (int, error) {
	n := 0
	for _, area := range []live.Area{live.AreaDefinitions, game.Area} {
		more, err := w.pass(area, partTypes[area], progress)
		if n += more; err != nil {
			return n, err
		}
	}
	return n, nil
}

// finish waits for the work under way, tries the connections from the other
// tenant, and copies until a look finds nothing new.
func (w *work) finish() error {
	if err := w.settle(); err != nil {
		return err
	}
	if err := w.d.making(w.ctx, w.m.From, scopeOf(w.m).games); err != nil {
		return err
	}
	there := person(w.ctx, w.m.To, w.m.User)
	for _, c := range w.m.Conns {
		if !c.There {
			if err := connections.CarrySignIn(w.ctx, w.d.Connections, w.m.From, server(w.ctx, w.m.To), c.ID); err != nil {
				return err
			}
		}
		res, err := connections.Test(there, w.d.Connections, c.ID)
		if err != nil {
			return err
		}
		if e := res.Error; e != nil {
			if e.Code == connectors.CodeAuth || e.Code == connectors.CodeInvalid {
				return why("The connection to the repository could not sign in from the other tenant: %s", e.Message)
			}
			return log.With("connection", c.ID).Errorf("the connection does not answer from the other tenant: %s", e.Message)
		}
	}
	for range 20 {
		if err := w.places(); err != nil {
			return err
		}
		n, err := w.parts(func(int) error { return w.check() })
		if err != nil {
			return err
		}
		if n == 0 {
			return w.same()
		}
	}
	return why("The games kept changing while they were copied. Try again when nobody works on them.")
}

// settle waits until the work under way for the games has ended, for as
// long as Drain: a job that will not end must not keep them here.
func (w *work) settle() error {
	until := now().Add(w.d.drain())
	for {
		if err := w.check(); err != nil {
			return err
		}
		js, err := w.d.jobsOf(w.ctx, w.m.From, w.m)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(js, func(j jobs.Job) bool { return !j.Finished() && !j.RunAt.After(until) }) || now().After(until) {
			return nil
		}
		select {
		case <-w.ctx.Done():
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// arrive is the move: the games are deleted here, so that nobody changes
// them any more, what was changed until then is carried over, and they
// appear there with their commits, and last in their repositories.
func (w *work) arrive() error {
	for _, g := range w.m.Games {
		if err := w.delete(g.ID); err != nil {
			return err
		}
	}
	nothing := func(int) error { return w.ctx.Err() }
	for range 20 {
		if n, err := w.parts(nothing); err != nil {
			return err
		} else if n == 0 {
			break
		}
	}
	if err := w.same(); err != nil {
		return err
	}
	if _, err := w.pass(live.AreaDefinitions, gameTypes, nothing); err != nil {
		return err
	}
	for _, c := range w.m.Conns {
		if c.There {
			continue
		}
		args := server(w.ctx, w.m.To)
		if err := connections.CarrySignIn(w.ctx, w.d.Connections, w.m.From, args, c.ID); err != nil {
			return err
		}
		if err := connections.SetPaused(w.d.Connections, args, c.ID, c.Paused); err != nil {
			return err
		}
	}
	_, err := w.pass(live.AreaDefinitions, linkTypes, nothing)
	return err
}

func (w *work) gameIn(tenant uint64, id string) (g game.Game, ok bool, err error) {
	if err := w.d.Projections.Settle(w.ctx, tenant, game.GamesProjector); err != nil {
		return g, false, log.Wrap(err)
	}
	v, ok, err := w.d.Projections.Get(w.ctx, tenant, game.GamesProjector, game.GameType+"."+id)
	if err != nil || !ok {
		return g, false, log.Wrap(err)
	}
	return g, true, log.Wrap(json.Unmarshal(v.Value, &g))
}

func (w *work) delete(id string) error {
	g, ok, err := w.gameIn(w.m.From, id)
	if err != nil || !ok || g.Deleted {
		return err
	}
	return w.one(bus.Request{ServiceArgs: server(w.ctx, w.m.From), Type: "game.delete", Target: id, Args: json.RawMessage(`{}`), Actor: live.ActorMove})
}

// one sends one command.
func (w *work) one(r bus.Request) error {
	r.ID = "move-" + strconv.FormatUint(features.NewTSID(), 10)
	res := w.d.Bus.Execute(r)
	if res.Common.Code >= 300 {
		msg := res.Common.Message
		if len(res.Problems) > 0 {
			msg = res.Problems[0].Message
		}
		return log.Errorf("%s was refused: %s", r.Type, msg)
	}
	return nil
}

// remove makes sure the games are there, and takes their links and
// connections away here, so that nothing writes to the repositories from
// here any more.
func (w *work) remove() error {
	for _, g := range w.m.Games {
		if _, ok, err := w.gameIn(w.m.To, g.ID); err != nil {
			return err
		} else if !ok {
			return log.Errorf("a moved game is not in the other tenant")
		}
	}
	if err := w.erase(w.m.From, map[live.Area][]string{live.AreaDefinitions: linkTypes}); err != nil {
		return err
	}
	for _, c := range w.m.Conns {
		if !c.Stays {
			if err := connections.Remove(w.d.Connections, server(w.ctx, w.m.From), c.ID, true); err != nil {
				return err
			}
		}
	}
	return nil
}

// undo takes away what was made in the other tenant. Here nothing was
// changed but, perhaps, a sign-in that was renewed there.
func (w *work) undo() error {
	for _, c := range w.m.Conns {
		if c.There {
			continue
		}
		if err := connections.CarrySignIn(w.ctx, w.d.Connections, w.m.To, server(w.ctx, w.m.From), c.ID); err != nil {
			return err
		}
		if err := connections.Remove(w.d.Connections, server(w.ctx, w.m.To), c.ID, true); err != nil {
			return err
		}
	}
	if err := w.eraseFiles(w.m.To); err != nil {
		return err
	}
	return w.erase(w.m.To, everything())
}
