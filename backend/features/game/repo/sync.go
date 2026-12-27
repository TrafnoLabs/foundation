package gamerepo

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"time"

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
	SyncTaken    = "taken"    // what was new there is here, and nothing waited
	SyncCurrent  = "current"  // the two were in step
	SyncStopped  = "stopped"  // something stops it: the branch's problem says what
	SyncUnlinked = "unlinked" // the game is in no repository (any more)
)

// from is where a branch's writing goes on from: the newest of its commits
// the repository holds, and those after it, oldest first.
type from struct {
	commit  branches.Commit // none when the repository holds nothing yet
	git     string
	waiting []branches.Commit
	// have are the repository's files at git, when they are not commit's.
	have map[string]json.RawMessage
	// again marks the key of a commit written a second time, over what the
	// repository was rewritten to.
	again string
}

// startOf walks a branch's commits back to the newest the repository holds.
// What was taken in from there and merged with commits that waited goes on
// from what was taken in: those are what is left to write. A branch begun
// before the game was linked goes on from what it merged since.
func startOf(args features.ServiceArgs, d Deps, r *game.Repo, head string) (from, error) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	var out from
	merged := func(c branches.Commit) (branches.Commit, bool) {
		if c.MergeParent == "" {
			return branches.Commit{}, false
		}
		m, ok := branches.GetCommit(ctx, d.Store, tenant, c.MergeParent)
		return m, ok && m.Kept[r.Link] != ""
	}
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
		if m, ok := merged(c); ok && game.IsTakenBranch(m.Branch) {
			out.commit, out.git = m, m.Kept[r.Link]
			return out, nil
		}
		id = c.Parent
	}
	for i := len(out.waiting) - 1; i >= 0; i-- {
		if m, ok := merged(out.waiting[i]); ok {
			return from{commit: m, git: m.Kept[r.Link], waiting: out.waiting[i:]}, nil
		}
	}
	return out, nil
}

// Which side stays when a branch was rewritten or deleted there.
const (
	KeepHere  = "here"
	KeepThere = "there"
)

// Sync brings a branch and the repository together: what is new there is
// taken in as a commit here and merged, and the branch's commits that the
// repository does not hold yet are written there in their order, each as
// one commit. It runs as whoever linked the game. keep is a person's choice
// when the branch was rewritten or deleted there. What stops it is said on
// the branch, and an error comes back only when trying again may help.
func Sync(args features.ServiceArgs, d Deps, id, branch, keep string) (string, error) {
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
	work := &syncing{args: args, d: d, r: r, branch: branch, name: r.GitBranch(branch), keep: keep}
	status, err := work.run()
	if err == nil && branch == live.Main {
		// What was merged there is here now: its branches are done
		if err := work.settle(); err != nil {
			return "", err
		}
	}
	if err == nil {
		if err := work.complete(); err != nil {
			return "", err
		}
	}
	s, ok := err.(*stop)
	if err != nil && !ok {
		return "", err
	}
	if s == nil {
		return status, nil
	}
	if err := say(args, d, r, map[string]any{"branch": branch, "problem": s.RepoProblem, "seen": s.seen}); err != nil {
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

// syncing is one branch being brought together with the repository.
type syncing struct {
	args   features.ServiceArgs
	d      Deps
	r      *game.Repo
	branch string // the game's
	name   string // the same in the repository
	keep   string
}

func (s *syncing) say(a map[string]any) error {
	a["branch"] = s.branch
	return say(s.args, s.d, s.r, a)
}

// kept says that a commit of the branch and one of the repository hold the
// same.
func (s *syncing) kept(commit, git string) error {
	return s.say(map[string]any{"commit": commit, "git": git})
}

// record is the branch as it is now, ok false when there is nothing of it
// to keep in the repository.
func (s *syncing) record() (branches.Record, bool, error) {
	ctx, tenant := s.args.Context(), s.args.Principal.TenantID
	for _, p := range []string{branches.Projector, branches.CommitProjector} {
		if err := s.d.Store.Settle(ctx, tenant, p); err != nil {
			return branches.Record{}, false, err
		}
	}
	rec, ok := branches.GetRecord(ctx, s.d.Store, tenant, game.BranchOwner(s.r.Game), s.branch)
	return rec, ok && rec.Head != "" && rec.Status == branches.StatusOpen, nil
}

// headThere is where the branch is in the repository, "" when it has none.
func (s *syncing) headThere() (string, *connectors.Error) {
	refs, e := call[struct {
		Refs []git.Ref `json:"refs"`
	}](s.args, s.d, git.RepoRef, s.r.Connection, s.r.Repository, "listRefs", map[string]any{"prefix": "refs/heads/" + s.name})
	if e != nil {
		return "", e
	}
	for _, ref := range refs.Refs {
		if ref.Name == "refs/heads/"+s.name {
			return ref.SHA, nil
		}
	}
	return "", nil
}

// look asks what the repository is now: private still, and under which
// name.
func look(args features.ServiceArgs, d Deps, r *game.Repo) error {
	about, e := call[git.Repository](args, d, git.HostingRef, r.Connection, r.Repository, "getRepository", nil)
	switch {
	case e != nil:
		return stopOf(r, e)
	case !about.Private:
		return stopped(ProblemPublic, "%s is public now: anyone can read it. Nothing more is written there until it is private again, or the game is taken out of it", r.Repository)
	}
	if about.Repository != "" && about.Repository != r.Repository {
		if err := say(args, d, r, map[string]any{"repository": about.Repository, "url": about.URL}); err != nil {
			return err
		}
		r.Repository, r.URL = about.Repository, about.URL
	}
	return nil
}

// rounds is how often a sync begins again when somebody commits, here or
// there, while it works.
const rounds = 5

func (s *syncing) run() (string, error) {
	taken := false
	for range rounds {
		rec, ok, err := s.record()
		if err != nil {
			return "", err
		}
		if !ok {
			return SyncCurrent, nil
		}
		start, err := startOf(s.args, s.d, s.r, rec.Head)
		if err != nil {
			return "", err
		}
		if err := look(s.args, s.d, s.r); err != nil {
			return "", err
		}
		if s.branch != live.Main && s.name == s.r.Default {
			return "", stopped(ProblemRefused, "%s is the name of the main branch of %s: make a branch of another name of this one", s.branch, s.r.Repository)
		}
		head, e := s.headThere()
		if e != nil {
			return "", stopOf(s.r, e)
		}
		if head != "" && start.git != "" && head != start.git {
			ours := false
			if start, ours, err = s.saidLate(start, head); err != nil {
				return "", err
			}
			if ours { // written in parts, not all of them: write goes on
				head = start.git
			}
		}
		switch {
		case head == "" && start.git != "" && s.r.Branches[s.branch].Git != "":
			switch s.keep {
			case KeepHere:
			case KeepThere:
				return s.abandon()
			default:
				if done, err := s.landed(s.args.Context()); err != nil || done {
					return SyncTaken, err
				}
				return "", stopped(ProblemBranchGone, "the branch %s was deleted in %s. Say which side stays: the branch here, which is then made there again, or nothing of it", s.name, s.r.Repository)
			}
			if start, err = s.over(rec, s.r.Default); err != nil {
				return "", err
			}
		case head == "" || start.git == "" || head == start.git:
		default:
			on, err := s.after(start, head)
			if err != nil {
				return "", err
			}
			if on == nil {
				taken = true
				continue // begin again from what was taken in
			}
			start = *on
		}
		status := SyncCurrent
		if taken {
			status = SyncTaken
		}
		if len(start.waiting) == 0 {
			if s.r.Branches[s.branch].Problem != nil {
				return status, s.say(map[string]any{})
			}
			return status, nil
		}
		wrote, err := s.write(start, head)
		if wrote {
			status = SyncWritten
		}
		return status, err
	}
	st := stopped(ProblemMoved, "commits keep coming on both sides of %s", s.r.Repository)
	st.cause = st
	return "", st
}

// saidLate goes on from the last of the waiting commits that the
// repository holds already: a run that ended before it could say so wrote
// them. ours is true when all that is there since is the beginning of the
// next, written in parts.
func (s *syncing) saidLate(start from, head string) (_ from, ours bool, err error) {
	news, _, e := s.news(start.git, head)
	if e != nil {
		return start, false, stopOf(s.r, e)
	}
	for len(start.waiting) > 0 {
		c := start.waiting[0]
		i := slices.IndexFunc(news, func(g git.Commit) bool { return git.HasKey(g.Message, c.ID) })
		if i < 0 {
			break
		}
		if err := s.kept(c.ID, news[i].SHA); err != nil {
			return start, false, err
		}
		start, news = from{commit: c, git: news[i].SHA, waiting: start.waiting[1:]}, news[:i]
	}
	ours = len(news) > 0 && len(start.waiting) > 0
	for i, g := range slices.Backward(news) {
		ours = ours && git.HasKey(g.Message, fmt.Sprintf("%s-%d", start.waiting[0].ID, len(news)-i))
	}
	return start, ours, nil
}

// mostNews bounds how far back the repository's history is read.
const mostNews = 200

// news are the commits from a git commit to a later one, newest first, and
// whether the first was found among those read.
func (s *syncing) news(since, head string) ([]git.Commit, bool, *connectors.Error) {
	var out []git.Commit
	for cursor := ""; len(out) < mostNews; {
		a := map[string]any{"ref": head, "limit": 50}
		if cursor != "" {
			a["cursor"] = cursor
		}
		l, e := call[git.Log](s.args, s.d, git.RepoRef, s.r.Connection, s.r.Repository, "log", a)
		if e != nil {
			return nil, false, e
		}
		for _, c := range l.Commits {
			if c.SHA == since {
				return out, true, nil
			}
			out = append(out, c)
		}
		if cursor = l.Next; cursor == "" {
			break
		}
	}
	return out, false, nil
}

// write writes the waiting commits to the branch, which is at head there
// ("" when it is to be made), and tells whether there was anything of them
// to write.
func (s *syncing) write(start from, head string) (bool, error) {
	args, d, r := s.args, s.d, s.r
	have := map[string]json.RawMessage{}
	at, wrote := start.git, false
	var err error
	switch {
	case start.have != nil:
		have = start.have
	case at != "":
		if have, err = filesAt(args, d, start.commit.ID); err != nil {
			return wrote, err
		}
	case s.branch != live.Main:
		return wrote, stopped(ProblemBefore, "the branch %s began before the game was kept in %s: merge main into it, and it is written from there", s.branch, r.Repository)
	default:
		// The first of main: into a repository with no game in it, all of
		// main's commits before being one there
		if held, e := gamePaths(args, d, r.Connection, r.Repository, s.name); e != nil {
			return wrote, stopOf(r, e)
		} else if len(held) > 0 && !written(args, d, r, s.name, start.waiting) {
			return wrote, stopped(ProblemRefused, "somebody put a game's files in %s meanwhile: take the game out of it, and link it again", r.Repository)
		}
		start.waiting = start.waiting[len(start.waiting)-1:]
	}
	for _, c := range start.waiting {
		want, err := filesAt(args, d, c.ID)
		if err != nil {
			return wrote, err
		}
		changes, err := changesOf(have, want)
		if err != nil {
			return wrote, err
		}
		if changes, err = s.attributed(cmp.Or(at, s.name), changes); err != nil {
			return wrote, err
		}
		// A merge here is a merge there, so the host sees what is in it
		with := ""
		if m, ok := branches.GetCommit(args.Context(), d.Store, args.Principal.TenantID, c.MergeParent); c.MergeParent != "" && ok && at != "" && head != "" && m.Kept[r.Link] != at {
			with = m.Kept[r.Link]
		}
		var parts [][]change
		if len(changes) > 0 || with != "" { // some of what a commit holds is no file's
			parts = parted(changes)
		}
		for i, part := range parts {
			sent, files, done, err := s.carried(part)
			if err != nil {
				return wrote, err
			}
			a := map[string]any{"branch": s.name, "message": messageOf(args, d, r, c), "changes": sent, "key": c.ID + start.again}
			last := i == len(parts)-1
			if !last {
				a["key"] = fmt.Sprintf("%s%s-%d", c.ID, start.again, i+1)
				a["message"] = fmt.Sprintf("%s\n\nPart %d of %d.", messageOf(args, d, r, c), i+1, len(parts))
			}
			switch {
			case head == "":
				a["base"] = at // the branch is made with its first commit
			case with != "" && last:
				a["parents"] = []string{at, with}
			case at != "":
				a["expectHead"] = at
			}
			wait := time.Duration(0)
			if files {
				wait = git.MovingFiles
			}
			made, e := callFor[git.CommitResult](wait, args, d, git.RepoRef, r.Connection, r.Repository, "commit", a)
			done()
			if e != nil {
				return wrote, stopOf(r, e)
			}
			at, head, wrote = made.SHA, made.SHA, true
		}
		if err := s.kept(c.ID, at); err != nil {
			return wrote, err
		}
		have = want
	}
	return wrote, nil
}

// written is whether the files on the default branch are the job's own, put
// there by a run that ended before it could say so.
func written(args features.ServiceArgs, d Deps, r *game.Repo, name string, waiting []branches.Commit) bool {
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
		s = stopped(ProblemMoved, "somebody committed to %s at the same moment", r.Repository)
		s.cause = e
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
