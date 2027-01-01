package gamemove

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// waitForReaders is how long a follower that does not read any more, or a
// job that does not end, may keep the erasing back.
const waitForReaders = 7 * 24 * time.Hour

// erase takes away for good some types of what the games are in a tenant:
// the files only they name, what projections hold of them, and last their
// events, which tell the rest. It may run again after it was cut short.
func (w *work) erase(tenant uint64, types map[live.Area][]string) error {
	p, s := w.d.Projections, scopeOf(w.m)
	for _, area := range []live.Area{live.AreaDefinitions, game.Area} {
		if len(types[area]) == 0 {
			continue
		}
		var folds []live.Projector
		for _, pr := range live.Projectors.All(p.Registry()) {
			if pr.Area == area && (len(pr.Types) == 0 || slices.ContainsFunc(pr.Types, func(t string) bool { return slices.Contains(types[area], t) })) {
				if err := p.Settle(w.ctx, tenant, pr.ID); err != nil {
					return log.Wrap(err)
				}
				folds = append(folds, pr)
			}
		}
		keys := map[string]map[string]bool{}
		targets := map[live.Target]bool{}
		err := w.d.each(w.ctx, tenant, area, types[area], func(e live.Event, _ jetstream.Msg) error {
			if !s.holds(e) {
				return nil
			}
			targets[e.Target] = true
			for _, pr := range folds {
				if k := keyOf(pr, e); k != "" {
					if keys[pr.ID] == nil {
						keys[pr.ID] = map[string]bool{}
					}
					keys[pr.ID][k] = true
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		for id, of := range keys {
			list := make([]string, 0, len(of))
			for k := range of {
				list = append(list, k)
			}
			if err := p.Drop(w.ctx, tenant, id, list); err != nil {
				return err
			}
		}
		stream, err := p.Stream(w.ctx, tenant, area)
		if err != nil {
			return log.Wrap(err)
		}
		for t := range targets {
			if err := stream.Purge(w.ctx, jetstream.WithPurgeSubject(t.Subjects(tenant))); err != nil {
				return log.Wrapf(err, "a game's events cannot be erased")
			}
		}
	}
	return nil
}

// everything is all the games are made of.
func everything() map[live.Area][]string {
	return map[live.Area][]string{
		live.AreaDefinitions: slices.Concat(partTypes[live.AreaDefinitions], gameTypes, linkTypes, loreTypes),
		game.Area:            partTypes[game.Area],
	}
}

// eraseFiles deletes the files that only these games name, read from the
// events of every game there, so before theirs are erased.
func (w *work) eraseFiles(tenant uint64) error {
	s := scopeOf(w.m)
	mine, others := map[string]bool{}, map[string]bool{}
	for _, area := range []live.Area{live.AreaDefinitions, game.Area} {
		err := w.d.each(w.ctx, tenant, area, partTypes[area], func(e live.Event, _ jetstream.Msg) error {
			into := others
			if s.holds(e) {
				into = mine
			}
			for _, h := range hashes(e) {
				into[h] = true
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	for h := range mine {
		if !others[h] {
			if err := w.d.Files.Delete(w.ctx, tenant, h); err != nil {
				return err
			}
		}
	}
	return nil
}

// leave erases the games in the tenant they left. It gives false when it
// must be done again later, because a job has not ended or something has
// not read yet that they are deleted.
func (w *work) leave() (bool, error) {
	tenant, late := w.m.From, now().Sub(w.m.Ended) > waitForReaders
	js, err := w.d.jobsOf(w.ctx, tenant, w.m)
	if err != nil {
		return false, err
	}
	left := false
	for _, j := range js {
		if !j.Finished() {
			left = true
			if err := w.one(bus.Request{ServiceArgs: server(w.ctx, tenant), Type: "job.cancel", Target: j.ID, Args: json.RawMessage(`{}`)}); err != nil {
				log.Debug(w.ctx, "a job of a moved game ends by itself: %v", err)
			}
		}
	}
	if left && !late {
		return false, nil
	}
	if !late {
		// Whoever follows what is defined has read of the games' end
		ctx, stop := context.WithTimeout(w.ctx, 30*time.Second)
		err := w.d.Projections.Passed(ctx, tenant, live.AreaDefinitions)
		stop()
		if err != nil {
			if w.ctx.Err() == nil {
				log.Debug(w.ctx, "erasing a moved game waits: %v", err)
			}
			return false, w.ctx.Err()
		}
	}
	if err := w.eraseFiles(tenant); err != nil {
		return false, err
	}
	if err := w.erase(tenant, everything()); err != nil {
		return false, err
	}
	for _, j := range js {
		if err := w.d.Projections.EraseTarget(w.ctx, tenant, jobs.Projector, live.Target{Area: jobs.Area, Type: jobs.TargetType, ID: j.ID}); err != nil {
			return false, log.Wrap(err)
		}
	}
	if w.d.Forget != nil {
		if err := w.d.Forget(w.ctx, tenant, w.m.ids()); err != nil {
			return false, log.Wrap(err)
		}
	}
	return true, nil
}

// ids are what the traces of work on the games hold: their areas and
// worlds, and their own ids where they name a game, since those may be
// plain words.
func (m Move) ids() []string {
	out := slices.Concat(m.Areas, m.Worlds)
	for _, g := range m.Games {
		out = append(out, `game":"`+g.ID, `game": "`+g.ID, game.BranchOwner(g.ID))
	}
	return out
}

// jobsOf are a tenant's jobs that were given one of the games, or one of
// their areas or worlds.
func (d Deps) jobsOf(ctx context.Context, tenant uint64, m Move) ([]jobs.Job, error) {
	if _, ok := d.Projections.Projector(jobs.Projector); !ok {
		return nil, nil
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	entries, err := d.Projections.Watch(ctx, tenant, jobs.Projector, jobs.TargetType+".*")
	if err != nil {
		return nil, log.Wrap(err)
	}
	var out []jobs.Job
	for e := range entries {
		if e == nil {
			break
		}
		var j jobs.Job
		if e.Deleted || json.Unmarshal(e.Value.Value, &j) != nil {
			continue
		}
		var in struct{ Game, Look, Pictures string }
		_ = json.Unmarshal(j.Inputs, &in)
		for _, id := range []string{in.Look, in.Pictures} {
			if g, _, ok := strings.Cut(id, "_"); ok {
				in.Game = g
			}
		}
		if m.has(in.Game) || slices.ContainsFunc(slices.Concat(m.Areas, m.Worlds), func(id string) bool { return strings.Contains(string(j.Inputs), `"`+id+`"`) }) {
			out = append(out, j)
		}
	}
	return out, ctx.Err()
}
