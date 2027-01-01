package mailmove

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/controlplane/ctl"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/files"
)

// maxTries is how often a step that fails is tried before the account is
// put back, while that is still possible.
const maxTries = 5

// errStopped ends the work on a move that its person stopped.
var errStopped = errors.New("stopped")

// Run works on the moves, one process at a time, until ctx ends.
func Run(ctx context.Context, deps func() Deps, process string, every time.Duration) {
	js := deps().JetStream
	if js == nil {
		return
	}
	lease := ctl.NewLease(js, "mail-moves", process)
	go lease.Run(ctx)
	var mu sync.Mutex
	working := map[string]bool{}
	for {
		if d := deps(); lease.Held() && !d.held() {
			kv, err := open(ctx, js)
			if err == nil {
				var moves map[string]Move
				if moves, _, err = all(ctx, js, kv, ""); err == nil {
					for k, m := range moves {
						if m.Phase == PhaseDone {
							if now().Sub(m.Ended) > keepFor {
								_ = kv.Delete(ctx, k)
							}
							continue
						}
						mu.Lock()
						if !working[k] && !now().Before(m.Again) {
							working[k] = true
							w := &work{ctx: ctx, d: d, kv: kv, key: k, m: m, held: lease.Held, files: map[string]bool{}}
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
			}
			if err != nil && ctx.Err() == nil {
				log.Warn(ctx, "the mail accounts being moved cannot be read now: %v", err)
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
	ctx    context.Context
	d      Deps
	kv     jetstream.KeyValue
	key    string
	m      Move
	held   func() bool
	copier files.Copier
	files  map[string]bool // copied by this work already
	known  map[string]bool // the labels the other tenant has
	saved  time.Time
}

// change changes the move as it is kept, and takes it over.
func (w *work) change(fn func(m *Move)) error {
	m, err := change(w.ctx, w.kv, w.key, func(m *Move) error {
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
	m, _, err := read(w.ctx, w.kv, w.key)
	if err != nil {
		return err
	}
	if m.Cancel && m.Phase != PhaseUndo && m.Phase != PhaseForget {
		return errStopped
	}
	return nil
}

// run takes the move as far as it goes now.
func (w *work) run() {
	// Neither tenant: one of them may be a personal one, which nobody else
	// is to learn of (forge 79e-1)
	l := log.With("account", w.m.Account)
	for w.m.Phase != PhaseDone && w.check() != context.Canceled {
		phase := w.m.Phase
		next, err := w.step(phase)
		if w.ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return // goes on where it stopped, here or in another process
		}
		early := phase == PhasePrepare || phase == PhaseCopy || phase == PhaseFinish || phase == PhaseStop
		msg, refused := isWhy(err)
		var no connections.Refused
		if errors.As(err, &no) {
			msg, refused = no.Message, true
		}
		switch {
		case err == nil && next == phase: // later: it is not time yet
			return
		case err == nil:
			l.Info(w.ctx, "moving a mail account: %s is done", phase)
			err = w.change(func(m *Move) {
				m.Phase, m.Tries, m.Again = next, 0, time.Time{}
				if early && m.Cancel { // stopped at the last moment
					m.Phase = PhaseUndo
				}
			})
		case early && errors.Is(err, errStopped):
			err = w.change(func(m *Move) { m.Phase, m.Tries, m.Again = PhaseUndo, 0, time.Time{} })
		case early && (refused || w.m.Tries+1 >= maxTries):
			l.Warn(w.ctx, "a mail account's move is put back at %s: %v", phase, err)
			if !refused {
				msg = "Something went wrong, and it did not get better by trying again. The account is as it was."
			}
			err = w.change(func(m *Move) { m.Phase, m.Problem, m.Tries, m.Again = PhaseUndo, msg, 0, time.Time{} })
		default:
			l.Warn(w.ctx, "a step of a mail account's move failed at %s and is tried again: %v", phase, err)
			_ = w.change(func(m *Move) {
				m.Tries++
				m.Again = now().Add(min(5*time.Minute, time.Duration(1<<min(m.Tries, 9))*time.Second))
			})
			return
		}
		if err != nil {
			l.Warn(w.ctx, "a mail account's move cannot be written down: %v", err)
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
		return PhaseRemove, w.arrive()
	case PhaseStop:
		return PhaseRemove, w.stop()
	case PhaseRemove:
		outcome := OutcomeMoved
		if w.m.To == 0 {
			outcome = OutcomeRemoved
		} else if err := w.late(); err != nil {
			return p, err
		}
		if err := w.remove(w.m.From); err != nil {
			return p, err
		}
		return PhaseErase, w.change(func(m *Move) { m.Outcome, m.Ended, m.Done = outcome, now(), m.Total })
	case PhaseUndo:
		if err := w.undo(); err != nil {
			return p, err
		}
		return PhaseForget, w.change(func(m *Move) {
			m.Outcome, m.Ended = OutcomeStopped, now()
			if m.Problem != "" {
				m.Outcome = OutcomeFailed
			}
		})
	case PhaseErase, PhaseForget:
		tenant := w.m.From
		if p == PhaseForget && w.m.To == 0 {
			return PhaseDone, nil // nothing was made anywhere
		}
		if p == PhaseForget {
			tenant = w.m.To
		}
		done, err := w.erase(tenant)
		if err != nil {
			return p, err
		}
		if !done {
			wait := min(10*time.Minute, max(2*time.Second, now().Sub(w.m.Ended)/4))
			return p, w.change(func(m *Move) { m.Again = now().Add(wait) })
		}
		return PhaseDone, nil
	}
	return PhaseDone, nil
}

// prepare stops fetching here and makes the connections there, paused.
// What the account can do here goes on.
func (w *work) prepare() error {
	here, there := server(w.ctx, w.m.From), person(w.ctx, w.m.To, w.m.User)
	for _, c := range w.m.Conns {
		if err := connections.SetPaused(w.d.Connections, here, c.ID, true); err != nil {
			return err
		}
	}
	for _, c := range w.m.Conns {
		if err := w.check(); err != nil {
			return err
		}
		if err := connections.Carry(w.ctx, w.d.Connections, w.m.From, there, c.ID, ownServer); err != nil {
			return err
		}
	}
	types, err := w.d.ownTypes(w.ctx, w.m.From)
	if err != nil {
		return err
	}
	total := 0
	for _, e := range moving(types) {
		n, err := w.d.count(w.ctx, w.m.From, e.ID, w.m.Account)
		if err != nil {
			return err
		}
		total += n
	}
	return w.change(func(m *Move) { m.Total, m.Done = total, 0 })
}

// ownServer gives a connection that names one of a tenant's mail domains,
// here as its item, that domain's server for itself: the other tenant does
// not have the domain.
func ownServer(typ string, s map[string]any) error {
	d, ok := s["domain"].(map[string]any)
	if !ok {
		return nil
	}
	proto := strings.TrimPrefix(typ, "mail.")
	srv, ok := d[proto].(map[string]any)
	if !ok {
		return why("Its mail domain names no %s server.", strings.ToUpper(proto))
	}
	delete(s, "domain")
	for _, f := range []string{"host", "port", "security"} {
		if v, ok := srv[f]; ok && v != nil && v != "" && v != 0.0 {
			s[f] = v
		}
	}
	return nil
}

func (w *work) copy() error {
	var err error
	if w.copier, err = w.d.copierOf(); err != nil {
		return err
	}
	if err := w.mailboxes(); err != nil {
		return err
	}
	done := 0
	_, err = w.pass(time.Time{}, func(n int) error {
		done += n
		if time.Since(w.saved) < time.Second {
			return w.check()
		}
		w.saved = time.Now()
		if err := w.change(func(m *Move) { m.Done = min(done, m.Total) }); err != nil {
			return err
		}
		return w.check()
	})
	return err
}

// mailboxes copies what Axiom keeps itself of the account's mailboxes, and
// where their event sources stopped, so that nothing arrives twice.
func (w *work) mailboxes() error {
	kv, err := connectors.CursorsKV(w.ctx, w.d.Connections.Projections.JetStream())
	if err != nil {
		return log.Wrap(err)
	}
	for _, c := range w.m.Conns {
		if w.d.Store != nil {
			if _, err := w.d.Store.CopyTo(w.ctx, w.m.From, w.m.To, c.ID); err != nil {
				return log.Wrapf(err, "the mailbox of connection %s cannot be copied", c.ID)
			}
		}
		e, err := kv.Get(w.ctx, connectors.SourceKey(w.m.From, c.ID))
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err != nil {
			return log.Wrap(err)
		}
		if _, err := kv.Put(w.ctx, connectors.SourceKey(w.m.To, c.ID), e.Value()); err != nil {
			return log.Wrap(err)
		}
	}
	return nil
}

// finish stops the account here, tries its connections there, and copies
// until a look finds nothing new.
func (w *work) finish() error {
	var err error
	if w.copier, err = w.d.copierOf(); err != nil {
		return err
	}
	if err := w.settle(); err != nil {
		return err
	}
	here, there := server(w.ctx, w.m.From), person(w.ctx, w.m.To, w.m.User)
	for _, c := range w.m.Conns {
		if err := connections.Switch(w.d.Connections, here, c.ID, false); err != nil {
			return err
		}
	}
	if err := w.d.waiting(w.ctx, w.m.From, w.m.Account); err != nil {
		return err
	}
	for _, c := range w.m.Conns {
		if err := connections.CarrySignIn(w.ctx, w.d.Connections, w.m.From, server(w.ctx, w.m.To), c.ID); err != nil {
			return err
		}
		res, err := connections.Test(there, w.d.Connections, c.ID)
		if err != nil {
			return err
		}
		if e := res.Error; e != nil {
			if e.Code == connectors.CodeAuth || e.Code == connectors.CodeInvalid {
				return why("Its connection could not sign in from the other tenant: %s", e.Message)
			}
			return log.With("connection", c.ID).Errorf("the connection does not answer from the other tenant: %s", e.Message)
		}
	}
	if err := w.mailboxes(); err != nil {
		return err
	}
	for range 20 {
		began := now()
		n, err := w.pass(time.Time{}, func(int) error { return w.check() })
		if err != nil {
			return err
		}
		if n == 0 {
			return w.change(func(m *Move) { m.Clean = began })
		}
	}
	return why("The account kept changing while it was copied. Try again when nobody uses it.")
}

// settle waits until the work under way for the account here has ended,
// for as long as Drain: a job that will not end must not keep it here.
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

// stop lets a removal begin: nothing new is fetched, and what is under way
// ends.
func (w *work) stop() error {
	here := server(w.ctx, w.m.From)
	for _, c := range w.m.Conns {
		if err := connections.SetPaused(w.d.Connections, here, c.ID, true); err != nil {
			return err
		}
	}
	if err := w.settle(); err != nil {
		return err
	}
	for _, c := range w.m.Conns {
		if err := connections.Switch(w.d.Connections, here, c.ID, false); err != nil {
			return err
		}
	}
	return w.d.waiting(w.ctx, w.m.From, w.m.Account)
}

// jobsOf are the jobs of a tenant that were given the account or one of its
// connections, or a record of its.
func (d Deps) jobsOf(ctx context.Context, tenant uint64, m Move) ([]jobs.Job, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	entries, err := d.Records.Projections.Watch(ctx, tenant, jobs.Projector, jobs.TargetType+".*")
	if err != nil {
		return nil, log.Wrap(err)
	}
	ids := m.ids()
	var out []jobs.Job
	for e := range entries {
		if e == nil {
			break
		}
		var j jobs.Job
		if e.Deleted || json.Unmarshal(e.Value.Value, &j) != nil {
			continue
		}
		if slices.ContainsFunc(ids, func(id string) bool { return strings.Contains(string(j.Inputs), strconv.Quote(id)) }) {
			out = append(out, j)
		}
	}
	return out, ctx.Err()
}

// ids are the account's and its connections'.
func (m Move) ids() []string {
	out := []string{m.Account}
	for _, c := range m.Conns {
		out = append(out, c.ID)
	}
	return out
}

// arrive makes the account appear in the other tenant, as the person's
// own, and lets it fetch as it did here. This is the move: before it
// everything can be put back.
func (w *work) arrive() error {
	there := person(w.ctx, w.m.To, w.m.User)
	have, _, err := data.Get(server(w.ctx, w.m.To), w.d.Records, accountType, w.m.Account)
	if err != nil {
		return err
	}
	if have == nil {
		here := server(w.ctx, w.m.From)
		r, _, err := data.Get(here, w.d.Records, accountType, w.m.Account)
		if err != nil {
			return err
		}
		if r == nil {
			return log.Errorf("the account is gone")
		}
		e, problems := data.Entity(here, w.d.Records.Projections, accountType)
		if problems != nil {
			return log.Errorf("%s", problems[0].Message)
		}
		raw, _ := json.Marshal(map[string]any{"entity": accountType, "values": carriedAccount(e, r, w.m)})
		if err := w.one(bus.Request{ServiceArgs: there, Type: "record.create", Target: w.m.Account, Args: raw}); err != nil {
			return err
		}
	}
	for _, c := range w.m.Conns {
		if err := connections.SetPaused(w.d.Connections, server(w.ctx, w.m.To), c.ID, c.Paused); err != nil {
			return err
		}
	}
	return nil
}

// one sends one command.
func (w *work) one(r bus.Request) error {
	r.ID = "move-" + strconv.FormatUint(features.NewTSID(), 10)
	res := w.d.Records.Bus.Execute(r)
	if res.Common.Code >= 300 {
		msg := res.Common.Message
		if len(res.Problems) > 0 {
			msg = res.Problems[0].Message
		}
		return log.Errorf("%s was refused: %s", r.Type, msg)
	}
	return nil
}

// late takes the account away here, so that nobody changes it any more,
// and carries over what was changed between the last look and now.
func (w *work) late() error {
	var err error
	if w.copier, err = w.d.copierOf(); err != nil {
		return err
	}
	if err := w.delete(w.m.From, accountType, w.m.Account); err != nil {
		return err
	}
	_, err = w.pass(w.m.Clean, func(int) error { return nil })
	return err
}

func (w *work) delete(tenant uint64, entity, id string) error {
	args := server(w.ctx, tenant)
	if err := w.d.Records.Projections.Settle(w.ctx, tenant, data.Projector); err != nil {
		return log.Wrap(err)
	}
	r, _, err := data.Get(args, w.d.Records, entity, id)
	if err != nil || r == nil {
		return err
	}
	raw, _ := json.Marshal(map[string]any{"entity": entity})
	return w.one(bus.Request{ServiceArgs: args, Type: "record.delete", Target: id, Args: raw, Actor: live.ActorMove})
}

// remove deletes everything of the account in a tenant but what the
// deletions themselves leave, which erase takes away.
func (w *work) remove(tenant uint64) error {
	args := server(w.ctx, tenant)
	if err := w.delete(tenant, accountType, w.m.Account); err != nil {
		return err
	}
	types, err := w.d.ownTypes(w.ctx, tenant)
	if err != nil {
		return err
	}
	for _, e := range types {
		b := &batch{w: w, tenant: tenant}
		err := w.d.each(w.ctx, tenant, e, w.m.Account, time.Time{}, func(page []data.Record) error {
			for _, r := range page {
				if err := b.add("record.delete", text(r, data.MetaID), map[string]any{"entity": e.ID}); err != nil {
					return err
				}
			}
			return nil
		})
		if err == nil {
			err = b.flush()
		}
		if err != nil {
			return err
		}
	}
	js := w.d.Connections.Projections.JetStream()
	cursors, err := connectors.CursorsKV(w.ctx, js)
	if err != nil {
		return log.Wrap(err)
	}
	events, err := js.Stream(w.ctx, connectors.StreamName(tenant))
	if err != nil && !errors.Is(err, jetstream.ErrStreamNotFound) {
		return log.Wrap(err)
	}
	for _, c := range w.m.Conns {
		if err := connections.Remove(w.d.Connections, args, c.ID, w.m.To != 0); err != nil {
			return err
		}
		if err := cursors.Purge(w.ctx, connectors.SourceKey(tenant, c.ID)); err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
			return log.Wrap(err)
		}
		if events != nil {
			if err := events.Purge(w.ctx, jetstream.WithPurgeSubject(connectors.EventsOf(tenant, c.ID))); err != nil {
				return log.Wrap(err)
			}
		}
		if w.d.Store != nil {
			a, err := w.d.Store.Account(w.ctx, tenant, c.ID)
			if err == nil {
				err = a.Clear(w.ctx)
			}
			if err != nil {
				return log.Wrap(err)
			}
		}
	}
	if pol := authz.Installed(); pol != nil {
		if err := pol.RevokeUnder(w.ctx, nil, 0, authz.RecordResource(records.Resource(args.Principal, accountType), w.m.Account), w.m.User); err != nil {
			return log.Wrap(err)
		}
		pol.Changed()
	}
	return nil
}

// undo lets the account go on here as it did, and takes away what was made
// in the other tenant.
func (w *work) undo() error {
	here := server(w.ctx, w.m.From)
	for _, c := range w.m.Conns {
		if w.m.To != 0 {
			if err := connections.CarrySignIn(w.ctx, w.d.Connections, w.m.To, here, c.ID); err != nil {
				return err
			}
		}
		if err := connections.Switch(w.d.Connections, here, c.ID, !c.Off); err != nil {
			return err
		}
		if err := connections.SetPaused(w.d.Connections, here, c.ID, c.Paused); err != nil {
			return err
		}
	}
	if w.m.To == 0 {
		return nil
	}
	if err := w.remove(w.m.To); err != nil {
		return err
	}
	for _, id := range w.m.Labels {
		if err := w.delete(w.m.To, labelType, id); err != nil {
			return err
		}
	}
	// A file may be there without a record: a commit that was refused
	del, ok := w.d.Records.Files.(deleter)
	if !ok {
		return nil
	}
	types, err := w.d.ownTypes(w.ctx, w.m.From)
	if err != nil {
		return err
	}
	for _, e := range moving(types) {
		err := w.d.each(w.ctx, w.m.From, e, w.m.Account, time.Time{}, func(page []data.Record) (err error) {
			for _, r := range page {
				for _, v := range r.Values() {
					filesIn(v, func(id string) { err = errors.Join(err, del.Delete(w.ctx, w.m.To, id)) })
				}
			}
			return err
		})
		if err != nil {
			return log.Wrap(err)
		}
	}
	return nil
}

type deleter interface {
	Delete(ctx context.Context, tenant uint64, id string) error
}
