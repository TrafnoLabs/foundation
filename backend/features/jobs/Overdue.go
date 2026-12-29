package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// An On schedule trigger's times are kept by NATS alone, and a schedule
// whose timer NATS lost (killed, or its machine without power) is still in
// the stream and never fires (forge 099-026). So every runner checks that
// each trigger's ticks come: one that is overdue is run once, now, and its
// schedule is set again. A schedule that works is never sent again, since
// that would start its interval over: a daily one would never run on a
// server deployed each day.

// ticked is what the tenant's runners share about a trigger's ticks: its
// schedule and when it last ticked, or was first seen or set again.
type ticked struct {
	Schedule string    `json:"schedule"`
	Zone     string    `json:"zone,omitempty"`
	Last     time.Time `json:"last"`
}

// scheduled is an On schedule trigger this runner keeps an eye on.
type scheduled struct {
	app string
	d   desired
	// next is when to look at its ticks again; late is when the tick
	// after last was first found missing
	next, late, last time.Time
}

// ticksBucket is the tenant's bucket of ticked, by <app>.<trigger>.
func ticksBucket(tenant uint64) string { return fmt.Sprintf("jobs_ticks_%d", tenant) }

func ticksOf(ctx context.Context, js jetstream.JetStream, tenant uint64) (jetstream.KeyValue, error) {
	name := ticksBucket(tenant)
	kv, err := js.KeyValue(ctx, name)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: name, History: 1,
			Description: "When each app's scheduled trigger last ran, to notice one that stopped"}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = js.KeyValue(ctx, name)
		}
	}
	return kv, log.Wrap(err)
}

// dueAfter is when a schedule made by schedulePattern ticks next after a
// time: zero when it cannot be read.
func dueAfter(pattern, zone string, after time.Time) time.Time {
	if every, ok := strings.CutPrefix(pattern, "@every "); ok {
		d, err := time.ParseDuration(every)
		if err != nil {
			return time.Time{}
		}
		return after.Add(d)
	}
	var minute, hour int
	if _, err := fmt.Sscanf(pattern, "0 %d %d * * *", &minute, &hour); err != nil {
		return time.Time{}
	}
	loc, err := time.LoadLocation(zone) // UTC when empty
	if err != nil {
		return time.Time{}
	}
	day := after.In(loc)
	for i := range 3 {
		at := time.Date(day.Year(), day.Month(), day.Day()+i, hour, minute, 0, 0, loc)
		// A time the clocks skip that day does not come: NATS waits for the next
		if at.After(after) && at.Hour() == hour && at.Minute() == minute {
			return at
		}
	}
	return time.Time{}
}

// watchSchedules makes the app's triggers in want the ones this runner
// checks, in place of those it checked before.
func (r *Runner) watchSchedules(t *tenant, app string, want map[string]desired) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for key, s := range t.schedules {
		if d, ok := want[s.d.trigger.ID]; s.app == app && (!ok || d.schedule == "") {
			delete(t.schedules, key)
		}
	}
	for id, d := range want {
		if d.schedule == "" {
			continue
		}
		key := app + "." + id
		if s := t.schedules[key]; s != nil && s.d.schedule == d.schedule && s.d.zone == d.zone {
			s.d = d
			continue
		}
		t.schedules[key] = &scheduled{app: app, d: d}
	}
}

// tickSeen notes that a trigger ticked, before its tick can leave the
// queue.
func (r *Runner) tickSeen(t *tenant, tk tick, at time.Time) error {
	js, err := r.d.Projections.JetStreamFor(r.ctx, t.id)
	if err != nil {
		return err
	}
	kv, err := ticksOf(r.ctx, js, t.id)
	if err != nil {
		return err
	}
	key := tk.App + "." + tk.Trigger
	for range 5 {
		e, err := kv.Get(r.ctx, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return nil // not checked yet: its first check starts it
		}
		if err != nil {
			return log.Wrap(err)
		}
		var was ticked
		if json.Unmarshal(e.Value(), &was) != nil || !at.After(was.Last) {
			return nil
		}
		was.Last = at
		raw, _ := json.Marshal(was)
		if _, err = kv.Update(r.ctx, key, raw, e.Revision()); err == nil {
			return nil
		}
		if !errors.Is(err, jetstream.ErrKeyExists) {
			return log.Wrap(err)
		}
	}
	return log.Errorf("the last tick of %s keeps changing", key)
}

// forgetTicks drops what is noted of a trigger that ticks no more, so that
// the app installed again does not find a tick missing.
func (r *Runner) forgetTicks(t *tenant, key string) error {
	js, err := r.d.Projections.JetStreamFor(r.ctx, t.id)
	if err != nil {
		return err
	}
	kv, err := ticksOf(r.ctx, js, t.id)
	if err != nil {
		return err
	}
	return log.Wrap(kv.Purge(r.ctx, key))
}

// checkSchedules looks at the triggers whose next tick should have come,
// and mends those that stopped.
func (r *Runner) checkSchedules(t *tenant) {
	if tenancy.Closed(t.id) {
		return // a deleted tenant misses nothing (forge 88k-10)
	}
	now := time.Now()
	t.mu.Lock()
	due := map[string]scheduled{}
	for key, s := range t.schedules {
		if !now.Before(s.next) {
			due[key] = *s
		}
	}
	t.mu.Unlock()
	if len(due) == 0 {
		return
	}
	js, err := r.d.Projections.JetStreamFor(r.ctx, t.id)
	var kv jetstream.KeyValue
	if err == nil {
		kv, err = ticksOf(r.ctx, js, t.id)
	}
	if err != nil {
		if r.ctx.Err() == nil {
			log.Error(r.ctx, err, "jobs: cannot check the schedules of tenant %d", t.id)
		}
		return
	}
	for _, key := range slices.Sorted(maps.Keys(due)) {
		s := due[key]
		err := r.checkSchedule(t, js, kv, key, &s)
		if r.ctx.Err() != nil {
			return
		}
		if err != nil {
			log.With("appId", s.app, "trigger", s.d.trigger.ID).Error(r.ctx, err, "jobs: cannot check the schedule of the trigger %s of %s", s.d.trigger.ID, s.app)
			s.late = time.Time{} // NATS did not answer: wait for its ticks again
		}
		t.mu.Lock()
		if cur := t.schedules[key]; cur != nil && cur.d.schedule == s.d.schedule && cur.d.zone == s.d.zone {
			cur.next, cur.late, cur.last = s.next, s.late, s.last
		}
		t.mu.Unlock()
	}
}

// checkSchedule checks one trigger, and mends it once its tick has been
// missing for Overdue since this runner first missed it: NATS itself runs
// a tick that fell due while it was down, a moment after it starts.
func (r *Runner) checkSchedule(t *tenant, js jetstream.JetStream, kv jetstream.KeyValue, key string, s *scheduled) error {
	now := time.Now().UTC()
	// A tick in the queue came. Look there first: one that leaves the
	// queue meanwhile was noted before it left
	run := RunSubject(t.id, s.d.trigger.Queue, "trigger:"+s.app+"/"+s.d.trigger.ID)
	info, err := t.stream.Info(r.ctx, jetstream.WithSubjectFilter(run))
	if err != nil {
		return log.Wrap(err)
	}
	if len(info.State.Subjects) > 0 {
		s.late = time.Time{}
		return nil
	}
	fresh, _ := json.Marshal(ticked{Schedule: s.d.schedule, Zone: s.d.zone, Last: now})
	e, err := kv.Get(r.ctx, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		if _, err := kv.Create(r.ctx, key, fresh); err != nil && !errors.Is(err, jetstream.ErrKeyExists) {
			return log.Wrap(err)
		}
		return nil
	}
	if err != nil {
		return log.Wrap(err)
	}
	var was ticked
	if json.Unmarshal(e.Value(), &was) != nil || was.Schedule != s.d.schedule || was.Zone != s.d.zone {
		// Another schedule than the one noted: count from now
		if _, err := kv.Update(r.ctx, key, fresh, e.Revision()); err != nil && !errors.Is(err, jetstream.ErrKeyExists) {
			return log.Wrap(err)
		}
		return nil
	}
	due := dueAfter(was.Schedule, was.Zone, was.Last)
	if due.IsZero() {
		return log.Errorf("the schedule %q cannot be read", was.Schedule)
	}
	if now.Before(due.Add(r.o.Overdue)) {
		s.next, s.late, s.last = due.Add(r.o.Overdue), time.Time{}, was.Last
		return nil
	}
	if s.late.IsZero() || !s.last.Equal(was.Last) {
		s.late, s.last = now, was.Last
	}
	if now.Sub(s.late) < r.o.Overdue {
		return nil
	}
	if in, ok := installed(r.ctx, r.d.Projections, t.id, s.app); !ok {
		return nil
	} else if _, _, ok := in.Version.Trigger(s.d.trigger.ID); !ok {
		return nil
	}
	// Every runner may do this at once: the ids name the missing tick, so
	// one of each message is kept
	id := fmt.Sprintf("%s-%d", key, was.Last.UnixNano())
	m := scheduleMsg(t.id, s.app, s.d)
	m.Header.Set(jetstream.MsgIDHeader, "mend-"+id)
	if _, err := js.PublishMsg(r.ctx, m); err != nil {
		return log.Wrap(err)
	}
	missed := nats.NewMsg(run)
	missed.Data = m.Data
	missed.Header.Set(jetstream.MsgIDHeader, "missed-"+id)
	if _, err := js.PublishMsg(r.ctx, missed); err != nil {
		return log.Wrap(err)
	}
	s.late = time.Time{}
	if _, err := kv.Update(r.ctx, key, fresh, e.Revision()); err != nil {
		if errors.Is(err, jetstream.ErrKeyExists) {
			return nil // another runner did the same, or its tick was noted
		}
		return log.Wrap(err)
	}
	log.With("appId", s.app, "trigger", s.d.trigger.ID, "due", due).Warn(r.ctx, "jobs: the schedule of the trigger %s of %s had stopped; it runs now and is set again", s.d.trigger.ID, s.app)
	return nil
}

// restartTicks counts the tenant's schedules from now, whatever they
// missed while its work was held: only the missed ticks asked for run.
func restartTicks(ctx context.Context, d Deps, tenant uint64) error {
	js, err := d.Projections.JetStreamFor(ctx, tenant)
	if err != nil {
		return log.Wrap(err)
	}
	kv, err := js.KeyValue(ctx, ticksBucket(tenant))
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		return nil
	}
	if err != nil {
		return log.Wrap(err)
	}
	keys, err := kv.Keys(ctx)
	if errors.Is(err, jetstream.ErrNoKeysFound) {
		return nil
	}
	if err != nil {
		return log.Wrap(err)
	}
	for _, key := range keys {
		e, err := kv.Get(ctx, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err != nil {
			return log.Wrap(err)
		}
		var was ticked
		if json.Unmarshal(e.Value(), &was) != nil {
			continue
		}
		was.Last = time.Now().UTC()
		raw, _ := json.Marshal(was)
		if _, err := kv.Put(ctx, key, raw); err != nil {
			return log.Wrap(err)
		}
	}
	return nil
}

// scheduleMsg is an On schedule trigger's message schedule, in place of
// one it has already.
func scheduleMsg(tenant uint64, app string, d desired) *nats.Msg {
	m := nats.NewMsg(ScheduleSubject(tenant, app, d.trigger.ID))
	m.Data, _ = json.Marshal(work{Tick: &tick{App: app, Trigger: d.trigger.ID, Queue: queueOf(d.trigger.Queue)}})
	m.Header.Set("Nats-Schedule", d.schedule)
	if d.zone != "" {
		m.Header.Set("Nats-Schedule-Time-Zone", d.zone)
	}
	m.Header.Set("Nats-Schedule-Target", RunSubject(tenant, d.trigger.Queue, "trigger:"+app+"/"+d.trigger.ID))
	m.Header.Set("Nats-Rollup", "sub")
	// Every runner sends it; one message id per schedule drops the rest
	sum := sha256.Sum256([]byte(d.schedule + "|" + d.zone + "|" + string(m.Data)))
	m.Header.Set(jetstream.MsgIDHeader, "schedule-"+app+"-"+d.trigger.ID+"-"+hex.EncodeToString(sum[:8]))
	return m
}
