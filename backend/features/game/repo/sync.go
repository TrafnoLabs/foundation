package gamerepo

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// Statuses of a sync, for the job's run.
const (
	SyncWritten  = "written"  // commits were written
	SyncCurrent  = "current"  // there was nothing to write
	SyncStopped  = "stopped"  // something stops it: the branch's problem says what
	SyncUnlinked = "unlinked" // the game is in no repository (any more)
)

// from is where a branch's writing goes on from: the newest of its commits
// the repository holds, and those after it, oldest first.
type from struct {
	commit  branches.Commit // none when the repository holds nothing yet
	git     string
	waiting []branches.Commit
}

// startOf walks a branch's commits back to the newest the repository holds.
// A branch begun before the game was linked goes on from what it merged
// since.
func startOf(args features.ServiceArgs, d Deps, r *game.Repo, head string) (from, error) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	var out from
	for id := head; id != ""; {
		c, ok := branches.GetCommit(ctx, d.Store, tenant, id)
		if !ok {
			return out, fmt.Errorf("there is no commit %q", id)
		}
		if sha := c.Kept[r.Link]; sha != "" {
			out.commit, out.git = c, sha
			return out, nil
		}
		out.waiting = append([]branches.Commit{c}, out.waiting...)
		id = c.Parent
	}
	for i := len(out.waiting) - 1; i >= 0; i-- {
		if out.waiting[i].MergeParent == "" {
			continue
		}
		if m, ok := branches.GetCommit(ctx, d.Store, tenant, out.waiting[i].MergeParent); ok && m.Kept[r.Link] != "" {
			return from{commit: m, git: m.Kept[r.Link], waiting: out.waiting[i:]}, nil
		}
	}
	return out, nil
}

// Sync writes a branch's commits that the repository does not hold yet, in
// their order, each as one commit there. It runs as whoever linked the
// game. What stops it is said on the branch, and an error comes back only
// when trying again may help.
func Sync(args features.ServiceArgs, d Deps, id, branch string) (string, error) {
	if branch == "" {
		branch = live.Main
	}
	r, err := linkOf(args, d, id)
	if err != nil {
		return "", err
	}
	if r == nil {
		return SyncUnlinked, nil
	}
	status, err := write(args, d, r, branch)
	s, ok := err.(*stop)
	if err != nil && !ok {
		return "", err
	}
	if s == nil {
		return status, nil
	}
	if err := say(args, d, r, map[string]any{"branch": branch, "problem": s.RepoProblem}); err != nil {
		return "", err
	}
	if s.cause != nil {
		return "", s.cause
	}
	return SyncStopped, nil
}

// say tells the link how a branch stands. One unlinked meanwhile has
// nothing to be told.
func say(args features.ServiceArgs, d Deps, r *game.Repo, a map[string]any) error {
	a["link"] = r.Link
	_, err := send(d, bus.Request{ServiceArgs: asService(args), Type: "game.repo.said", Target: r.Game}, a)
	if no, ok := err.(*refusal); ok && no.Code == "game_not_linked" {
		return nil
	}
	return err
}

func write(args features.ServiceArgs, d Deps, r *game.Repo, branch string) (string, error) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	for _, p := range []string{branches.Projector, branches.CommitProjector} {
		if err := d.Store.Settle(ctx, tenant, p); err != nil {
			return "", err
		}
	}
	rec, ok := branches.GetRecord(ctx, d.Store, tenant, game.BranchOwner(r.Game), branch)
	if !ok || rec.Head == "" || rec.Status != branches.StatusOpen {
		return SyncCurrent, nil
	}
	start, err := startOf(args, d, r, rec.Head)
	if err != nil {
		return "", err
	}
	had := r.Branches[branch]
	if len(start.waiting) == 0 {
		if had.Problem != nil {
			return SyncCurrent, say(args, d, r, map[string]any{"branch": branch})
		}
		return SyncCurrent, nil
	}
	about, e := call[git.Repository](args, d, git.HostingRef, r.Connection, r.Repository, "getRepository", nil)
	switch {
	case e != nil:
		return "", stopOf(r, e)
	case !about.Private:
		return "", stopped(ProblemPublic, "%s is public now: anyone can read it. Nothing more is written there until it is private again, or the game is taken out of it", r.Repository)
	}
	name := r.GitBranch(branch)
	if branch != live.Main && name == r.Default {
		return "", stopped(ProblemRefused, "%s is the name of the main branch of %s: make a branch of another name of this one", branch, r.Repository)
	}
	refs, e := call[struct {
		Refs []git.Ref `json:"refs"`
	}](args, d, git.RepoRef, r.Connection, r.Repository, "listRefs", map[string]any{"prefix": "refs/heads/" + name})
	if e != nil {
		return "", stopOf(r, e)
	}
	head := ""
	for _, ref := range refs.Refs {
		if ref.Name == "refs/heads/"+name {
			head = ref.SHA
		}
	}
	have := map[string]json.RawMessage{}
	at := start.git
	switch {
	case at != "":
		base, _ := branches.GetCommit(ctx, d.Store, tenant, rec.Base.Commit)
		if head == "" && had.Git == at && at != base.Kept[r.Link] {
			return "", stopped(ProblemBranchGone, "the branch %s was deleted in %s, so its commits wait here", name, r.Repository)
		}
		if have, err = filesAt(args, d, start.commit.ID); err != nil {
			return "", err
		}
	case branch != live.Main:
		return "", stopped(ProblemBefore, "the branch %s began before the game was kept in %s: merge main into it, and it is written from there", branch, r.Repository)
	default:
		// The first of main: into a repository with no game in it, all of
		// main's commits before being one there
		if held, e := gamePaths(args, d, r.Connection, r.Repository, name); e != nil {
			return "", stopOf(r, e)
		} else if len(held) > 0 && !wrote(args, d, r, name, start.waiting) {
			return "", stopped(ProblemAhead, "somebody put a game's files in %s meanwhile", r.Repository)
		}
		start.waiting = start.waiting[len(start.waiting)-1:]
	}
	for _, c := range start.waiting {
		want, err := filesAt(args, d, c.ID)
		if err != nil {
			return "", err
		}
		changes, err := changesOf(have, want)
		if err != nil {
			return "", err
		}
		var parts [][]git.ChangeArg
		if len(changes) > 0 { // some of what a commit holds is no file's
			parts = parted(changes)
		}
		for i, part := range parts {
			a := map[string]any{"branch": name, "message": messageOf(args, d, r, c), "changes": part, "key": c.ID}
			if i < len(parts)-1 {
				a["key"] = fmt.Sprintf("%s-%d", c.ID, i+1)
				a["message"] = fmt.Sprintf("%s\n\nPart %d of %d.", messageOf(args, d, r, c), i+1, len(parts))
			}
			switch {
			case head == "":
				a["base"] = at // the branch is made with its first commit
			case at != "":
				a["expectHead"] = at
			}
			done, e := call[git.CommitResult](args, d, git.RepoRef, r.Connection, r.Repository, "commit", a)
			if e != nil {
				return "", stopOf(r, e)
			}
			at, head = done.SHA, done.SHA
		}
		if err := say(args, d, r, map[string]any{"branch": branch, "commit": c.ID, "git": at}); err != nil {
			return "", err
		}
		have = want
	}
	return SyncWritten, nil
}

// wrote is whether the files on the default branch are the job's own, put
// there by a run that ended before it could say so.
func wrote(args features.ServiceArgs, d Deps, r *game.Repo, name string, waiting []branches.Commit) bool {
	l, e := call[git.Log](args, d, git.RepoRef, r.Connection, r.Repository, "log", map[string]any{"ref": name})
	if e != nil {
		return false
	}
	last := waiting[len(waiting)-1].ID
	for _, c := range l.Commits {
		if git.HasKey(c.Message, last) || git.HasKey(c.Message, last+"-1") {
			return true
		}
	}
	return false
}

// stopOf is what a connector's error means for a branch.
func stopOf(r *game.Repo, e *connectors.Error) *stop {
	s := stopped(ProblemRefused, "%s did not take the commit: %s", r.Repository, e.Message)
	switch e.Code {
	case connectors.CodeConflict:
		s = stopped(ProblemAhead, "%s has commits that are not in the game here, so commits made here wait", r.Repository)
	case connectors.CodeNotFound:
		s = stopped(ProblemGone, "%s cannot be found: it was deleted or renamed, or the connection does not reach it any more", r.Repository)
	case connectors.CodeAuth:
		s = stopped(ProblemAccess, "the connection to %s has to be signed in again by whoever linked the game", r.Repository)
	}
	if e.Retryable() {
		s = stopped(ProblemUnreachable, "%s cannot be reached just now. What was committed waits here and is written when it answers", r.Repository)
		s.cause = e
	}
	return s
}
