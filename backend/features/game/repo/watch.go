package gamerepo

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// How often a linked game's repository is looked at: while somebody has the
// game open, and otherwise. Variables for the tests.
var (
	LookOpen  = time.Minute
	LookOften = 15 * time.Minute
)

// Presence is the object somebody with a game open is present in.
func Presence(id string) string { return "game." + id }

// Watch looks, until ctx ends, at the repositories games are kept in, and
// enqueues the job of each branch that moved there. Looking only reads, so
// each process may do it: the job's id names what was found, so it is
// enqueued once. here tells whether anybody has an object open.
func Watch(ctx context.Context, deps func() Deps, tenants func() ([]uint64, error), here func(ctx context.Context, tenant uint64, object string) bool) {
	looked := map[string]time.Time{}
	tick := time.NewTicker(LookOpen / 2)
	defer tick.Stop()
	for {
		ids, err := tenants()
		if err != nil {
			log.Error(ctx, err, "cannot list the tenants whose games are kept in repositories")
		}
		for _, tenant := range ids {
			if tenant == features.GlobalTenantID {
				continue
			}
			args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
			l, err := links(args, deps())
			if err != nil {
				log.Error(ctx, err, "cannot read which games are kept in repositories")
				continue
			}
			for _, r := range l {
				every := LookOften
				if here != nil && here(ctx, tenant, Presence(r.Game)) {
					every = LookOpen
				}
				if now := time.Now(); now.Sub(looked[r.Link]) >= every {
					looked[r.Link] = now
					Look(args, deps(), r)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// links are a tenant's games in repositories.
func links(args features.ServiceArgs, d Deps) ([]game.Repo, error) {
	if d.Store == nil {
		return nil, nil
	}
	ctx, cancel := context.WithCancel(args.Context())
	defer cancel()
	entries, err := d.Store.WatchDrafts(ctx, args.Principal.TenantID, game.RepoProjector, game.RepoType+".*")
	if err != nil {
		return nil, err
	}
	var out []game.Repo
	for e := range entries {
		if e == nil {
			break
		}
		var r game.Repo
		if !e.Deleted && json.Unmarshal(e.Value.Value, &r) == nil && !r.Unlinked {
			out = append(out, r)
		}
	}
	return out, nil
}

// Look looks at where a game's branches are in its repository, as whoever
// linked it, and enqueues the job of each that has something to do.
func Look(args features.ServiceArgs, d Deps, r game.Repo) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	as := features.ServiceArgs{Ctx: ctx, Principal: authz.MarkGuest(ctx, features.Principal{Kind: features.PrincipalUser, UserID: r.LinkedBy, TenantID: tenant})}
	blocked := false // something stops every branch
	if err := look(as, d, &r); err != nil {
		if s, ok := err.(*stop); !ok || s.cause != nil {
			return // it does not answer: nothing waits that a job does not know of
		}
		blocked = true
	}
	there := map[string]string{}
	if !blocked {
		refs, e := call[struct {
			Refs []git.Ref `json:"refs"`
		}](as, d, git.RepoRef, r.Connection, r.Repository, "listRefs", map[string]any{"prefix": "refs/heads/"})
		if e != nil {
			return
		}
		for _, ref := range refs.Refs {
			there[ref.Name] = ref.SHA
		}
	}
	for name, b := range r.Branches {
		rec, ok := branches.GetRecord(ctx, d.Store, tenant, game.BranchOwner(r.Game), name)
		if !ok || rec.Status != branches.StatusOpen {
			continue
		}
		code := ""
		if b.Problem != nil {
			code = b.Problem.Code
		}
		head := there["refs/heads/"+r.GitBranch(name)]
		switch {
		case blocked:
			if code != "" {
				continue // said already, or what it says comes first
			}
		case code == ProblemUncommitted:
			if changed, err := d.Changes(as, rec.Branch(), rec.Head); err != nil || len(changed) > 0 {
				continue
			}
		case code == ProblemPublic, code == ProblemGone, code == ProblemAccess, code == ProblemUnreachable, code == ProblemMoved:
			// What stopped it is over
		case head == b.Git && code == "" && len(b.Missing) > 0:
			// Files it names may have been sent since
		case head == b.Git && code == "", head == b.Seen && code != "":
			continue
		}
		found := fmt.Sprintf("%s-%s-%s-%d", r.Link, name, head[:min(12, len(head))], b.At.Unix())
		if code == ProblemUnreachable || code == ProblemMoved || code == "" && head == b.Git { // tried anew each time
			found += fmt.Sprintf("-%d", time.Now().Unix()/int64(LookOften/time.Second))
		}
		j := game.RepoJob(r, tenant, name, "", found)
		raw, _ := json.Marshal(j)
		if _, err := send(d, bus.Request{ServiceArgs: args, ID: "enqueue-" + j.ID, Type: "job.enqueue", Target: j.ID, Actor: source}, json.RawMessage(raw)); err != nil {
			log.With("game", r.Game).Error(ctx, err, "cannot enqueue the job of a game's branch that moved")
		}
	}
}
