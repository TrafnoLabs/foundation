// Package bus decides and commits commands (documentation/Live.md ›
// Commands): it authorizes a command, reads its target's projected state,
// runs Decide and publishes the events with JetStream's expected last
// subject sequence, deciding again when someone else committed in between.
// A command's several events, on its target and on others it read, are
// published as one atomic batch.
package bus

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/metrics"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

var log = live.Log.Tags("bus")

// busyTries is how often a batch the stream refused as one too many in
// flight is sent again before the command fails.
const busyTries = 50

// Tries is how often a command is decided before it fails with conflict.
const Tries = 3

// catchUp is how long a decision waits for the projection to reflect the
// target's last commit.
const catchUp = 2 * time.Second

// Request is one command as sent.
type Request struct {
	features.ServiceArgs
	ID     string // the idempotency key
	Type   string
	Target string // the target's id; its area and type come from the command
	// RequestID groups the commands of one gesture or chat round; a
	// command sent without one is its own request (forge 06a question 1).
	RequestID string
	// App is the app the request was made for, which a definition command
	// on a part no app owns is logged under (forge 06a question 4).
	App string
	// Actor is who sends the command for the principal: the chat.
	Actor string
	// Undoes is the request this request undoes (forge 06b), logged on
	// each of its ops.
	Undoes string
	// Branch is the branch of App the command changes (forge 19a): the
	// part's draft there. Empty, or main, is the app's main line.
	Branch string
	Args   json.RawMessage
	// GuestMay is set by Go code that let a guest in itself for just this
	// (forge 83d-1: a spreadsheet's room, saving what they typed), so that a
	// command not marked for guests is decided for them as for anybody.
	GuestMay bool
}

// Result is a commit's sequence, or the problems that rejected it.
type Result struct {
	Common    features.ServiceResponse
	Stream    string
	Target    string // the target's id, made by the command when the request had none
	Seq       uint64 // the last event's sequence; the state's when nothing was committed
	Duplicate bool   // the command was committed before, under the same id
	RequestID string // the request it was logged under
	Problems  []live.Problem
}

// Bus decides commands. Commands on one target are decided one at a time
// in this process, so a busy target rarely conflicts; a command decided
// again after a conflict also holds every other target it changes.
type Bus struct {
	p     *project.Projections
	mu    sync.Mutex
	locks map[string]*target
	// Committed hears every commit, for tracing and tests.
	Committed func(r Request, res Result)
	// Resolve finds a command no feature registered, such as one a
	// tenant's published command graph defines (live/nodes).
	Resolve func(args features.ServiceArgs, typ string) (live.Command, bool)
}

type target struct {
	mu   sync.Mutex
	last atomic.Uint64 // the last sequence this process committed on the target
}

func New(p *project.Projections) *Bus {
	return &Bus{p: p, locks: map[string]*target{}}
}

func (b *Bus) lock(key string) *target {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.locks[key]
	if t == nil {
		t = &target{}
		b.locks[key] = t
	}
	return t
}

// Command finds a registered command type.
func (b *Bus) Command(typ string) (live.Command, bool) {
	for _, c := range live.Commands.All(b.p.Registry()) {
		if c.ID == typ {
			return c, true
		}
	}
	return live.Command{}, false
}

// CommandFor finds a command type as the principal's tenant has it: a
// registered one, else one Resolve finds.
func (b *Bus) CommandFor(args features.ServiceArgs, typ string) (live.Command, bool) {
	if c, ok := b.Command(typ); ok {
		return c, true
	}
	if b.Resolve != nil {
		return b.Resolve(args, typ)
	}
	return live.Command{}, false
}

func rejected(problems ...live.Problem) Result {
	code := "command_rejected"
	if problems[0].Code != "" {
		code = problems[0].Code
	}
	return Result{Common: features.ServiceResponse{Code: http.StatusUnprocessableEntity, Message: problems[0].Message, ErrorCode: code}, Problems: problems}
}

// Execute decides and commits one command.
func (b *Bus) Execute(r Request) Result {
	start := time.Now()
	ctx, step := metrics.Begin(r.Context(), metrics.KindCommand, commandLabel(r.Type))
	r.Ctx = ctx
	res := b.execute(r)
	step.End(measure(start, r, r.Type, res))
	return res
}

func (b *Bus) execute(r Request) Result {
	cmd, ok := b.CommandFor(r.ServiceArgs, r.Type)
	if !ok {
		return Result{Common: *r.Fail(http.StatusNotFound, log.Code("unknown_command").Errorf("there is no command %q", r.Type))}
	}
	if r.Principal.Guest && !cmd.Guests && !r.GuestMay {
		return Result{Common: *live.NotForGuests(r.ServiceArgs, "the command "+r.Type)}
	}
	if r.ID == "" {
		return rejected(live.Problem{Path: "id", Message: "a command needs an id", Fix: "send a new unique id with every command"})
	}
	if r.RequestID == "" {
		r.RequestID = r.ID
	}
	if r.App != "" && !live.ValidToken(r.App) {
		return rejected(live.Problem{Path: "app", Message: fmt.Sprintf("%q is not a valid app id", r.App)})
	}
	made := r.Target == "" // its target is made here
	if r.Target == "" && cmd.NewTarget != nil {
		r.Target = cmd.NewTarget()
	}
	if r.Target == "" && cmd.NewTargetFor != nil {
		r.Target = cmd.NewTargetFor(r.ServiceArgs, r.Args)
	}
	if !live.ValidToken(r.Target) {
		return rejected(live.Problem{Path: "target", Message: fmt.Sprintf("%q is not a valid target id", r.Target), Fix: "use letters, digits, '-' and '_' only"})
	}
	tg, problem := cmd.TargetFor(r.Principal, r.Target, r.Args)
	if problem != nil {
		return rejected(*problem)
	}
	resource := authz.Tenant(r.Principal)
	if on := cmd.ResourceFor(r.ServiceArgs, tg, r.Args); on != "" {
		resource = on
	}
	if err := authz.Check(r.Context(), r.Principal, cmd.Action, resource).Err(cmd.Action, resource); err != nil {
		return Result{Common: *r.Fail(authz.Status, err)}
	}
	if err := tools.CheckArgs(cmd.Args, r.Args); err != nil {
		return rejected(live.Problem{Path: "args", Message: err.Error()})
	}
	if cmd.Seal != nil {
		sealed, problem := cmd.Seal(live.Sealing{ServiceArgs: r.ServiceArgs, Target: tg, Args: r.Args})
		if problem != nil {
			return rejected(*problem)
		}
		r.Args = sealed
	}

	ctx := r.Context()
	tenant := r.Principal.TenantID
	br, problem := b.newBranching(ctx, tenant, r, cmd, tg)
	if problem != nil {
		return rejected(*problem)
	}
	ptg := br.physical(tg) // where its events go: its draft on the branch
	stream, err := b.p.Stream(ctx, tenant, cmd.Area)
	if err != nil {
		return Result{Common: *r.Fail(http.StatusInternalServerError, err)}
	}
	streamName := stream.CachedInfo().Config.Name
	// The command's target is locked, and after a conflict every target its
	// events change, so the next decision is the only one in this process
	keys := []string{b.lockKey(tenant, ptg)}
	if cmd.Holds != nil {
		for _, t := range cmd.Holds(live.Decision{ServiceArgs: r.ServiceArgs, Target: tg, Args: r.Args}) {
			if t.Area == cmd.Area {
				keys = append(keys, b.lockKey(tenant, t))
			}
		}
	}
	waiting := time.Now()
	held := b.hold(nil, keys)
	metrics.Note(ctx, metrics.KindWait, "others on the same thing", waiting, "ok")
	defer func() { b.release(held) }()

	// wait is the sequence each target's projection must reflect before
	// it is read: this process's last commit on it, or what a conflict
	// showed was committed since
	wait := map[string]uint64{}
	waitFor := func(t live.Target) uint64 {
		return max(wait[t.Key()], b.lock(b.lockKey(tenant, t)).last.Load())
	}
	busy := 0
	for try := 0; try < Tries; try++ {
		last := try == Tries-1
		var state live.Projected
		if br != nil {
			br.copies = map[string]copied{}
			value, seq, err := br.read(cmd.Projection, tg, waitFor(ptg))
			if err != nil {
				return Result{Common: *r.Fail(http.StatusInternalServerError, err)}
			}
			state = live.Projected{Seq: seq, Value: value}
		} else if cmd.Projection == "" {
			state.Seq = b.lastSeq(ctx, stream, tenant, tg)
		} else if state, err = b.p.WaitFor(ctx, tenant, cmd.Projection, tg.Key(), waitFor(tg), catchUp); err != nil {
			return Result{Common: *r.Fail(http.StatusInternalServerError, err)}
		}
		read := map[string]uint64{ptg.Key(): state.Seq} // the sequence each target was read at
		seen := map[live.Target]uint64{}                // the latest sequence a target was read at, when later than read
		d := live.Decision{ServiceArgs: r.ServiceArgs, Target: tg, State: state.Value, Args: r.Args, Branch: br.name(), Command: r.Type}
		// The last try has no other to put a stale read right, so it reads
		// each target once: the decision agrees with itself, and the commit
		// is refused when something it changes moved on meanwhile (forge
		// 72f-2: a posting whose second read of its period already showed
		// the count it was about to write left its own entry uncounted)
		once := map[string]json.RawMessage{overlayKey(cmd.Projection, ptg.Key()): state.Value}
		d.Read = func(projection string, t live.Target) (json.RawMessage, error) {
			if t.Area != cmd.Area {
				return nil, log.Code("other_area").Errorf("%s changes targets in the %s area only, not %s", r.Type, cmd.Area, t.Area)
			}
			pt := br.physical(t)
			key := overlayKey(projection, pt.Key())
			if v, ok := once[key]; ok && last {
				return v, nil
			}
			var v live.Projected
			if br != nil {
				value, seq, err := br.read(projection, t, waitFor(pt))
				if err != nil {
					return nil, err
				}
				v = live.Projected{Seq: seq, Value: value}
			} else if v, err = b.p.WaitFor(ctx, tenant, projection, t.Key(), waitFor(t), catchUp); err != nil {
				return nil, err
			}
			if seq, ok := read[pt.Key()]; !ok || v.Seq < seq {
				read[pt.Key()] = v.Seq
			} else if v.Seq > seq {
				// Read again after another commit changed it: what the
				// decision saw first is stale, so it is decided again
				// (forge 55a: a posting read its period, then its write
				// read it again and found no change to make)
				seen[pt] = max(seen[pt], v.Seq)
			}
			once[key] = v.Value
			return v.Value, nil
		}
		if cmd.Logged() {
			d.Op = &live.OpInfo{}
		}
		d.Outbox = &live.Outbox{}
		dctx, deciding := metrics.Step(ctx, metrics.KindDecide, "what to change")
		d.Ctx = br.context(dctx)
		events, problems := cmd.Decide(d)
		deciding.End("ok")
		if len(seen) > 0 && !last {
			var keys []string
			for t, seq := range seen {
				wait[t.Key()] = max(wait[t.Key()], seq)
				keys = append(keys, b.lockKey(tenant, t))
			}
			held = b.hold(held, keys)
			continue
		}
		if len(problems) > 0 {
			return rejected(problems...)
		}
		if len(events) == 0 && len(d.Jobs()) > 0 {
			return rejected(noCarrier(r.Type))
		}
		if len(events) == 0 {
			return Result{Common: features.OK(), Stream: streamName, Target: tg.ID, Seq: state.Seq, RequestID: r.RequestID}
		}
		opAt := 0
		if br != nil {
			var problem *live.Problem
			if events, opAt, problem = br.events(tg, events); problem != nil {
				return rejected(*problem)
			}
		}
		var op *live.LoggedOp
		if d.Op != nil {
			op = live.LoggedOp{Command: r.Type, Target: tg.ID, Args: r.Args, App: cmp.Or(d.Op.App, r.App),
				Inverse: d.Op.Inverse, Irreversible: d.Op.Irreversible, Decided: state.Seq, Undoes: r.Undoes, Branch: br.name()}.Carried(tg, events[opAt:])
			if op.Inverse == nil {
				op.Inverse = []live.Op{}
			}
		}
		committing := time.Now()
		res, conflict, err := b.commit(r, cmd, ptg, stream, read, events, op, d.Jobs(), opAt)
		metrics.Note(ctx, metrics.KindCommit, string(cmd.Area), committing, commitOutcome(conflict, err))
		res.Target = tg.ID
		if res.Duplicate && made {
			// Resent without a target, it made another now than the one it
			// was committed with (forge 77a-1)
			res.Target = committedTarget(ctx, stream, res.Seq, r.ID)
		}
		if conflict {
			// Someone committed since: decide again once projected
			var keys []string
			changed := targets(ptg, events)
			b.waitChanged(ctx, stream, tenant, changed, read, wait)
			for _, t := range changed {
				keys = append(keys, b.lockKey(tenant, t))
			}
			retries.Inc(commandLabel(r.Type))
			held = b.hold(held, keys)
			continue
		}
		if project.IsBusy(err) && busy < busyTries {
			// Nothing was stored: send it again once a batch has landed
			busy++
			try--
			time.Sleep(time.Duration(busy*5+rand.IntN(20)) * time.Millisecond)
			continue
		}
		if err != nil {
			if p, ok := problemOf(err); ok {
				return rejected(p)
			}
			return Result{Common: *r.Fail(http.StatusInternalServerError, log.Wrapf(err, "cannot commit %s", r.Type))}
		}
		if b.Committed != nil {
			b.Committed(r, res)
		}
		return res
	}
	return Result{Common: *r.Fail(http.StatusConflict, log.Code("conflict").Errorf("%s on %s kept conflicting with other changes; try again", r.Type, tg.Key()))}
}

// noCarrier refuses a decision that enqueues jobs but commits nothing:
// its jobs would have no event to ride on (forge 07a).
func noCarrier(command string) live.Problem {
	return live.Problem{Message: command + " enqueued a job but committed no event, so the job cannot be enqueued", Fix: "emit an event with the job, or enqueue it from a server.action graph"}
}

// ActorOf is who a request's events name as sending it for the
// principal: the request's actor (the chat), else an app principal's app
// (forge 07a: a trigger's commands show as the app's).
func ActorOf(r Request) string {
	if r.Actor == "" && r.Principal.Kind == features.PrincipalApp {
		return "app:" + r.Principal.App
	}
	if r.Actor == "" && r.Principal.Kind == features.PrincipalAgent {
		return r.Principal.String() // forge 07j: an agent's commands show as its own
	}
	return r.Actor
}

// hold locks keys, keeping those held already. Locks are taken in key
// order, all again when one more is needed, so two commands waiting on each
// other's targets cannot deadlock; a command holding one lock never waits
// for another.
func (b *Bus) hold(held map[string]*target, keys []string) map[string]*target {
	missing := false
	for _, k := range keys {
		if held[k] == nil {
			missing = true
		}
	}
	if !missing {
		return held
	}
	all := slices.Collect(maps.Keys(held))
	for _, k := range keys {
		if held[k] == nil {
			all = append(all, k)
		}
	}
	slices.Sort(all)
	b.release(held)
	out := map[string]*target{}
	defer lockWait.Since(time.Now())
	for _, k := range all {
		t := b.lock(k)
		t.mu.Lock()
		out[k] = t
	}
	return out
}

func (b *Bus) release(held map[string]*target) {
	for _, t := range held {
		t.mu.Unlock()
	}
}

func (b *Bus) lockKey(tenant uint64, t live.Target) string {
	return fmt.Sprintf("%d/%s/%s", tenant, t.Area, t.Key())
}

// targets is every target the events change, the command's own first.
func targets(tg live.Target, events []live.NewEvent) []live.Target {
	out := []live.Target{tg}
	for _, ne := range events {
		if ne.Target != nil && !slices.Contains(out, *ne.Target) {
			out = append(out, *ne.Target)
		}
	}
	return out
}

// lastSeq is the sequence of the target's last event in the stream, 0
// when it has none.
func (b *Bus) lastSeq(ctx context.Context, stream jetstream.Stream, tenant uint64, t live.Target) uint64 {
	m, err := stream.GetLastMsgForSubject(ctx, t.Subjects(tenant))
	if err != nil {
		return 0
	}
	return m.Sequence
}

// waitChanged notes, after a conflict, what each target's projection must
// reflect before it is read again: its last event. Those nobody changed are
// not waited for (forge 72f-2: a payment that did not exist yet took each
// of its command's reads two seconds). When no target shows a later event,
// as from a replica behind the others, any change of each is waited for.
func (b *Bus) waitChanged(ctx context.Context, stream jetstream.Stream, tenant uint64, ts []live.Target, read, wait map[string]uint64) {
	found := false
	for _, t := range ts {
		last := b.lastSeq(ctx, stream, tenant, t)
		found = found || last > read[t.Key()]
		wait[t.Key()] = max(wait[t.Key()], last)
	}
	if found {
		return
	}
	for _, t := range ts {
		wait[t.Key()] = max(wait[t.Key()], read[t.Key()]+1)
	}
}

// badTarget is an event's target the command may not change.
type badTarget struct{ problem live.Problem }

func (e badTarget) Error() string { return e.problem.Message }

func problemOf(err error) (live.Problem, bool) {
	var bt badTarget
	if errors.As(err, &bt) {
		return bt.problem, true
	}
	return live.Problem{}, false
}

// commit publishes the events, each expecting its target's last sequence
// to be the one it was read at; a target the decision did not read is
// expected as the stream has it now. One event is published alone, and
// several as one atomic batch: every check passes and all are stored, or
// none is.
func (b *Bus) commit(r Request, cmd live.Command, tg live.Target, stream jetstream.Stream, read map[string]uint64, events []live.NewEvent, op *live.LoggedOp, jobs []live.Job, opAt int) (Result, bool, error) {
	ctx := r.Context()
	tenant := r.Principal.TenantID
	streamName := stream.CachedInfo().Config.Name
	res := Result{Common: features.OK(), Stream: streamName, Target: tg.ID, RequestID: r.RequestID}
	if len(events) > project.MaxBatch {
		return res, false, badTarget{live.Problem{Message: fmt.Sprintf("a command commits at most %d events, not %d", project.MaxBatch, len(events)), Fix: "split the change into several commands"}}
	}
	now := time.Now().UTC()
	msgs := make([]*nats.Msg, len(events))
	evTargets := make([]live.Target, len(events))
	for i, ne := range events {
		t := tg
		if ne.Target != nil {
			t = *ne.Target
			if t.Area != cmd.Area || !live.ValidToken(t.Type) || !live.ValidToken(t.ID) {
				return res, false, badTarget{live.Problem{Path: "target", Message: fmt.Sprintf("%s cannot change %s.%s in area %s", r.Type, t.Type, t.ID, t.Area), Fix: "a command changes targets in its own area, with valid ids"}}
			}
		}
		evTargets[i] = t
		data, err := json.Marshal(ne.Data)
		if err != nil {
			return res, false, err
		}
		e := live.Event{Type: ne.Type, Target: t, Data: data, CommandID: r.ID, Command: r.Type, App: r.App, RequestID: r.RequestID, UserID: r.Principal.UserID, AgentID: r.Principal.AgentID, OnBehalfOf: r.Principal.OnBehalfOf, Actor: ActorOf(r), TenantID: tenant, Time: now}
		if i == opAt {
			e.Op, e.Jobs = op, jobs
		}
		if len(events) > 1 {
			e.Batch = &live.Batch{Index: i + 1, Count: len(events)}
		}
		raw, _ := json.Marshal(e)
		m := nats.NewMsg(t.Subject(tenant, ne.Type))
		m.Data = raw
		msgID := r.ID
		if i > 0 {
			msgID = fmt.Sprintf("%s#%d", r.ID, i)
		}
		m.Header.Set(jetstream.MsgIDHeader, msgID)
		m.Header.Set(jetstream.ExpectedStreamHeader, streamName)
		traced(ctx, r.Meta.Workspace, m)
		// A target's first event expects it as it was read; a later one
		// on it in the batch follows that one (forge 06f: a command graph
		// that creates a record and then updates it)
		if !slices.Contains(evTargets[:i], t) {
			seq, ok := read[t.Key()]
			if !ok {
				seq = b.lastSeq(ctx, stream, tenant, t)
				read[t.Key()] = seq
			}
			m.Header.Set(jetstream.ExpectedLastSubjSeqHeader, strconv.FormatUint(seq, 10))
			m.Header.Set(jetstream.ExpectedLastSubjSeqSubjHeader, t.Subjects(tenant))
		}
		msgs[i] = m
	}
	js, err := b.p.JetStreamFor(ctx, tenant)
	if err != nil {
		return res, false, err
	}
	if len(msgs) == 1 {
		ack, err := js.PublishMsg(ctx, msgs[0])
		if err != nil {
			return res, project.IsConflict(err), err
		}
		res.Seq, res.Duplicate = ack.Sequence, ack.Duplicate
		b.committed(tenant, evTargets[0], ack.Sequence)
		return res, false, nil
	}
	ack, err := project.PublishBatch(ctx, js.Conn(), msgs)
	var apiErr *jetstream.APIError
	if errors.As(err, &apiErr) && apiErr.ErrorCode == project.ErrCodeBatchDuplicate {
		// Committed before under the same id. The batch's own sequence is
		// not reported, so the ack names its targets' last since, which a
		// client waiting for its write reaches no earlier
		res.Duplicate = true
		for _, t := range targets(tg, events) {
			res.Seq = max(res.Seq, b.lastSeq(ctx, stream, tenant, t))
		}
		return res, false, nil
	}
	if err != nil {
		return res, project.IsConflict(err), err
	}
	// The batch is stored in one run, ending at the ack's sequence
	first := ack.Seq - uint64(len(msgs)) + 1
	for i, t := range evTargets {
		b.committed(tenant, t, first+uint64(i))
	}
	res.Seq = ack.Seq
	return res, false, nil
}

// committedTarget is the target of the event at seq when the command id
// committed it, else empty: a batch dropped as a duplicate does not say
// where it is stored.
func committedTarget(ctx context.Context, stream jetstream.Stream, seq uint64, id string) string {
	msg, err := stream.GetMsg(ctx, seq)
	if err != nil {
		return ""
	}
	var e live.Event
	if json.Unmarshal(msg.Data, &e) != nil || e.CommandID != id {
		return ""
	}
	return e.Target.ID
}

// committed keeps a target's last commit of this process, which the next
// decision and the next reads of it wait for.
func (b *Bus) committed(tenant uint64, t live.Target, seq uint64) {
	b.lock(b.lockKey(tenant, t)).last.Store(seq)
	b.p.Committed(tenant, t, seq)
}
