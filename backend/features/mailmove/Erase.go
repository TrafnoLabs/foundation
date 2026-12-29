package mailmove

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// waitForReaders is how long a follower that does not read any more may
// keep the erasing back: a database that was taken away, most often.
const waitForReaders = 7 * 24 * time.Hour

// erase removes what deleting the account's records leaves behind in a
// tenant: the events that hold them, their files, the jobs that were given
// them and the traces of those. It gives false when it must be done again
// later, because something has not read the deletions yet or a job has not
// ended. What it takes away is what was deleted by the move, and what
// people had deleted of the account before.
func (w *work) erase(tenant uint64) (bool, error) {
	p := w.d.Records.Projections
	args := server(w.ctx, tenant)
	types, err := w.d.ownTypes(w.ctx, tenant)
	if err != nil {
		return false, err
	}
	names := []string{accountType}
	for _, e := range types {
		names = append(names, e.ID)
	}
	if now().Sub(w.m.Ended) < waitForReaders {
		for _, typ := range names {
			if late, err := p.Lagging(w.ctx, tenant, live.AreaRecords, typ); err != nil || len(late) > 0 {
				return false, err
			}
		}
	}
	// The files first: which they are is told by the events
	found := map[string]bool{}
	mine := func(typ string, then func(live.Target, map[string]json.RawMessage) error) func(live.Event) (bool, error) {
		return func(e live.Event) (bool, error) {
			var c data.Change
			if err := json.Unmarshal(e.Data, &c); err != nil {
				return false, nil
			}
			was := text(c.Old, accountField)
			if typ == accountType {
				if e.Target.ID != w.m.Account {
					return false, nil
				}
			} else if was != w.m.Account && !(typ == stateType && was == "" && e.Moved()) {
				return false, nil
			}
			if then == nil {
				return true, nil
			}
			return false, then(e.Target, c.Old)
		}
	}
	for _, typ := range names {
		_, err := p.EraseDeletedIf(w.ctx, tenant, data.Projector, typ, data.EventDeleted, mine(typ, func(t live.Target, old map[string]json.RawMessage) error {
			keep := func(id string) { found[id] = true }
			for _, v := range old {
				filesIn(v, keep)
			}
			if typ == messageType || typ == threadType || typ == stateType {
				return nil // their files never change
			}
			return p.History(w.ctx, tenant, t, func(e live.Event) bool { filesIn(e.Data, keep); return true })
		}))
		if err != nil {
			return false, err
		}
	}
	if err := w.eraseFiles(tenant, found); err != nil {
		return false, err
	}
	for _, typ := range names {
		if _, err := p.EraseDeletedIf(w.ctx, tenant, data.Projector, typ, data.EventDeleted, mine(typ, nil)); err != nil {
			return false, err
		}
	}
	if tenant != w.m.From {
		return true, nil // nothing ran there yet
	}
	js, err := w.d.jobsOf(w.ctx, tenant, w.m)
	if err != nil {
		return false, err
	}
	left := false
	for _, j := range js {
		if !j.Finished() {
			left = true
			if err := w.one(bus.Request{ServiceArgs: args, Type: "job.cancel", Target: j.ID, Args: json.RawMessage(`{}`)}); err != nil {
				log.Debug(w.ctx, "a job of a moved mail account ends by itself: %v", err)
			}
			continue
		}
		if err := p.EraseTarget(w.ctx, tenant, jobs.Projector, live.Target{Area: jobs.Area, Type: jobs.TargetType, ID: j.ID}); err != nil {
			return false, err
		}
	}
	if w.d.Forget != nil {
		if err := w.d.Forget(w.ctx, tenant, w.m.ids()); err != nil {
			return false, log.Wrap(err)
		}
	}
	return !left || now().Sub(w.m.Ended) > waitForReaders, nil
}

// eraseFiles deletes files no record of the tenant refers to any more: an
// attachment put on a task or in a page stays with it.
func (w *work) eraseFiles(tenant uint64, found map[string]bool) error {
	del, ok := w.d.Records.Files.(deleter)
	if !ok || len(found) == 0 {
		return nil
	}
	types, err := data.PublishedTypes(w.ctx, w.d.Records, tenant)
	if err != nil {
		return log.Wrap(err)
	}
	for _, e := range types {
		if !slices.ContainsFunc(e.Fields, holdsFiles) {
			continue
		}
		q := data.Query{Entity: e.ID, Limit: pageSize}
		for {
			res, err := data.Find(server(w.ctx, tenant), w.d.Records, q)
			if err != nil {
				return log.Wrap(err)
			}
			for _, r := range res.Records {
				for _, v := range r.Values() {
					filesIn(v, func(id string) { delete(found, id) })
				}
			}
			if res.Next == "" {
				break
			}
			q.Cursor = res.Next
		}
	}
	for id := range found {
		if err := del.Delete(w.ctx, tenant, id); err != nil {
			return log.Wrap(err)
		}
	}
	return nil
}
