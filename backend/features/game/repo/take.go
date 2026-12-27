package gamerepo

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// after is what to do about a branch that is elsewhere in the repository
// than where both sides last held the same. It gives where writing goes on
// from, or nil when the branch here changed and the sync begins again.
func (s *syncing) after(start from, head string) (*from, error) {
	base, e := call[struct{ SHA string }](s.args, s.d, git.RepoRef, s.r.Connection, s.r.Repository, "mergeBase", map[string]any{"a": start.git, "b": head})
	switch {
	case e != nil && e.Code != connectors.CodeNotFound:
		return nil, stopOf(s.r, e)
	case e == nil && base.SHA == start.git:
		return s.take(start, head)
	case s.r.Branches[s.branch].Git == "":
		return nil, stopped(ProblemTaken, "%s has another branch named %s already: make a branch of another name of this one", s.r.Repository, s.name).at(head)
	}
	// Commits both sides had are gone there: nothing here says which is
	// right, so nothing is written over until a person does
	rec, _, err := s.record()
	if err != nil {
		return nil, err
	}
	switch s.keep {
	case KeepHere:
		on, err := s.over(rec, head)
		return &on, err
	case KeepThere:
		return nil, s.become(rec, head)
	}
	return nil, stopped(ProblemRewritten, "%s was rewritten in %s: commits both sides had are gone there. Say which side stays: the game as it is here, or as it is there", s.name, s.r.Repository).at(head)
}

// over writes the branch as it is here over what the repository has at ref,
// as one more commit on it.
func (s *syncing) over(rec branches.Record, ref string) (from, error) {
	c, ok := branches.GetCommit(s.args.Context(), s.d.Store, s.args.Principal.TenantID, rec.Head)
	if !ok {
		return from{}, fmt.Errorf("there is no commit %q", rec.Head)
	}
	paths, sha, e := treeOf(s.args, s.d, s.r.Connection, s.r.Repository, ref)
	if e != nil {
		return from{}, stopOf(s.r, e)
	}
	have, err := s.read(sha, paths)
	if err != nil {
		return from{}, err
	}
	// Only what the files there are is asked, since they are written over
	err = s.wrong(filled(s.args, s.d, s.r.Connection, s.r.Repository, sha, have, nil, false), sha)
	return from{git: sha, waiting: []branches.Commit{c}, have: have, again: "-" + sha[:min(12, len(sha))]}, err
}

// become makes the branch here what the repository holds, in one more
// commit.
func (s *syncing) become(rec branches.Record, head string) error {
	if err := s.clean(rec, head); err != nil {
		return err
	}
	paths, _, e := treeOf(s.args, s.d, s.r.Connection, s.r.Repository, head)
	if e != nil {
		return stopOf(s.r, e)
	}
	want, err := s.read(head, paths)
	if err != nil {
		return err
	}
	if err := s.wrong(filled(s.args, s.d, s.r.Connection, s.r.Repository, head, want, nil, true), head); err != nil {
		return err
	}
	if want, err = whole(s.r.Repository, want); err != nil {
		return stopped(ProblemWrong, "%v", err).at(head)
	}
	have, err := filesAt(s.args, s.d, rec.Head)
	if err != nil {
		return err
	}
	if changed := story.Changes(have, want); len(changed) > 0 {
		if err := s.put(s.branch, changed, head, fmt.Sprintf("The game as %s holds it since it was rewritten there", s.r.Repository)); err != nil {
			return err
		}
		if rec, _, err = s.record(); err != nil {
			return err
		}
	}
	return s.kept(rec.Head, head)
}

// abandon lets a branch go that was deleted in the repository.
func (s *syncing) abandon() (string, error) {
	if s.branch == live.Main {
		return "", stopped(ProblemBranchGone, "main cannot be let go of: put %s back in %s, or keep the game as it is here", s.name, s.r.Repository)
	}
	if _, err := s.send("game.branch.abandon", "", "", map[string]any{"game": s.r.Game, "branch": s.branch}); err != nil {
		return "", err
	}
	return SyncTaken, s.say(map[string]any{})
}

// clean refuses to touch a branch with changes that are not committed.
func (s *syncing) clean(rec branches.Record, head string) error {
	changed, err := s.d.Changes(s.args, rec.Branch(), rec.Head)
	if err != nil {
		return err
	}
	if len(changed) > 0 {
		return s.uncommitted(head)
	}
	return nil
}

func (s *syncing) uncommitted(head string) error {
	return stopped(ProblemUncommitted, "%s has something new on %s. It is taken in once what was changed here is committed", s.r.Repository, s.name).at(head)
}

// read reads game files at a git commit: one that is no game's file stops
// the branch with its name.
func (s *syncing) read(sha string, paths []string) (map[string]json.RawMessage, error) {
	files, err := read(s.args, s.d, s.r.Connection, s.r.Repository, sha, paths)
	return files, s.wrong(err, sha)
}

func (s *syncing) wrong(err error, head string) error {
	no, ok := err.(*refusal)
	switch {
	case !ok:
		return err
	case no.Code == "repository_wrong":
		return stopped(ProblemWrong, "What is new cannot be taken in: %s", no.message).at(head)
	case no.Retryable():
		st := stopped(ProblemUnreachable, "%s cannot be reached just now", s.r.Repository)
		st.cause = err
		return st
	}
	return stopped(ProblemRefused, "%s", no.message)
}

// send sends a command as the tenant's service: what came from outside is
// nobody's gesture here.
func (s *syncing) send(typ, target, branch string, a any) (bus.Result, error) {
	r := bus.Request{ServiceArgs: asService(s.args), Type: typ, Target: target}
	if branch != "" && branch != live.Main {
		r.App, r.Branch = game.BranchOwner(s.r.Game), branch
	}
	return send(s.d, r, a)
}

// put changes files on a branch and commits them.
func (s *syncing) put(branch string, files map[string]json.RawMessage, head, message string) error {
	if _, err := s.send("game.putFiles", s.r.Game, branch, map[string]any{"files": files, "whole": true}); err != nil {
		if no, ok := err.(*refusal); ok && !no.Retryable() {
			return stopped(ProblemWrong, "What is new in %s cannot be taken in: %s", s.r.Repository, no.message).at(head)
		}
		return err
	}
	_, err := s.send("game.commit", "", "", map[string]any{"game": s.r.Game, "branch": branch, "message": message})
	if codeOf(err) == "nothing_to_commit" {
		return nil
	}
	return err
}

func codeOf(err error) string {
	if no, ok := err.(*refusal); ok {
		return no.Code
	}
	return ""
}

// take takes in what was committed there since both sides held the same: it
// becomes a commit here on a branch of its own, begun where they did, which
// is merged into the branch. What does not go together with commits that
// wait here is left as a merge for a person to settle.
func (s *syncing) take(start from, head string) (*from, error) {
	ctx, tenant := s.args.Context(), s.args.Principal.TenantID
	rec, _, err := s.record()
	if err != nil {
		return nil, err
	}
	if err := s.clean(rec, head); err != nil {
		return nil, err
	}
	news, found, e := s.news(start.git, head)
	if e != nil {
		return nil, stopOf(s.r, e)
	}
	message := s.telling(news, found)
	owner, taken := game.BranchOwner(s.r.Game), game.TakenBranch(s.branch, start.commit.ID, head)
	in, ok := branches.GetRecord(ctx, s.d.Store, tenant, owner, taken)
	if !ok || in.Commits == 0 {
		have, err := filesAt(s.args, s.d, start.commit.ID)
		if err != nil {
			return nil, err
		}
		changed, err := s.changedThere(have, start.git, head)
		if err != nil {
			return nil, err
		}
		if len(changed) == 0 { // only files that are no game's
			return nil, s.kept(start.commit.ID, head)
		}
		if !ok {
			_, err := s.send("game.branch.create", "", "", map[string]any{"game": s.r.Game, "name": taken, "from": s.branch, "at": start.commit.ID, "origin": branches.OriginGit, "title": s.name + " in " + s.r.Repository})
			if err != nil && codeOf(err) != "branch_exists" {
				return nil, err
			}
		}
		if err := s.put(taken, changed, head, message); err != nil {
			return nil, err
		}
		if _, _, err := s.record(); err != nil {
			return nil, err
		}
		if in, ok = branches.GetRecord(ctx, s.d.Store, tenant, owner, taken); !ok || in.Commits == 0 {
			return nil, fmt.Errorf("what was taken in from %s was not committed", s.r.Repository)
		}
	}
	if err := say(s.args, s.d, s.r, map[string]any{"commit": in.Head, "git": head}); err != nil {
		return nil, err
	}

	m, same, err := s.merge(taken, in.Head, rec.Head)
	if err != nil {
		return nil, err
	}
	if same { // the branch holds all of it already, and perhaps more
		if _, err := s.send("game.branch.abandon", "", "", map[string]any{"game": s.r.Game, "branch": taken}); err != nil && codeOf(err) != "branch_closed" {
			return nil, err
		}
		c, ok := branches.GetCommit(ctx, s.d.Store, tenant, in.Head)
		h, hok := branches.GetCommit(ctx, s.d.Store, tenant, rec.Head)
		if !ok || !hok {
			return nil, fmt.Errorf("the commits of %s cannot be read", s.branch)
		}
		return &from{commit: c, git: head, waiting: []branches.Commit{h}}, nil
	}
	if m.Open > 0 {
		st := stopped(ProblemConflict, "%s and the game here changed the same things (%d). Say which stays, and the rest goes together", s.r.Repository, m.Open).at(head)
		st.Merge = m.ID
		return nil, st
	}
	_, err = s.send("game.merge.complete", "", "", map[string]any{"merge": m.ID})
	switch codeOf(err) {
	case "":
		if err != nil {
			return nil, err
		}
	case "merge_stale":
		return nil, nil // somebody committed meanwhile: begin again
	case "game_uncommitted":
		return nil, s.uncommitted(head)
	case "merge_wrong":
		st := stopped(ProblemConflict, "What is new in %s does not go together with what was committed here: %v", s.r.Repository, err).at(head)
		st.Merge = m.ID
		return nil, st
	default:
		return nil, err
	}
	return nil, s.join(m.ID, message)
}

// join commits a landed merge.
func (s *syncing) join(merge, message string) error {
	_, err := s.send("game.commit", "", "", map[string]any{"game": s.r.Game, "branch": s.branch, "merge": merge, "message": message})
	return err
}

// merge prepares the merge of what was taken in, or goes on with one that
// is there, a person's resolutions with it; same is true when the branch
// holds all of it.
func (s *syncing) merge(taken, takenHead, head string) (branches.Merge, bool, error) {
	ctx, tenant := s.args.Context(), s.args.Principal.TenantID
	if err := s.d.Store.Settle(ctx, tenant, branches.MergeProjector); err != nil {
		return branches.Merge{}, false, err
	}
	a := map[string]any{"game": s.r.Game, "source": taken, "target": s.branch}
	if p := s.r.Branches[s.branch].Problem; p != nil && p.Merge != "" {
		if m, ok := branches.GetMerge(ctx, s.d.Store, tenant, p.Merge); ok && m.Source == taken && m.Target == s.branch {
			if m.SourceHead == takenHead && m.TargetHead == head && m.Status != branches.MergeMerged {
				return m, false, nil
			}
			a["again"] = m.ID
		}
	}
	res, err := s.send("game.merge.request", "", "", a)
	if codeOf(err) == "nothing_to_merge" {
		return branches.Merge{}, true, nil
	}
	if err != nil {
		return branches.Merge{}, false, err
	}
	if err := s.d.Store.Settle(ctx, tenant, branches.MergeProjector); err != nil {
		return branches.Merge{}, false, err
	}
	m, ok := branches.GetMerge(ctx, s.d.Store, tenant, res.Target)
	if !ok {
		return m, false, fmt.Errorf("there is no merge %q", res.Target)
	}
	return m, false, nil
}

// changedThere are the game's files that differ between a git commit whose
// game is have and a later one.
func (s *syncing) changedThere(have map[string]json.RawMessage, since, head string) (map[string]json.RawMessage, error) {
	c, e := call[git.Comparison](s.args, s.d, git.RepoRef, s.r.Connection, s.r.Repository, "compare", map[string]any{"base": since, "head": head})
	if e != nil {
		return nil, stopOf(s.r, e)
	}
	want, known := maps.Clone(have), knownIn(have)
	others := map[string]bool{} // files that are no text, and are not as they were
	var paths []string
	for _, f := range c.Changes {
		if _, _, ok := story.AssetOf(f.Path); ok {
			others[f.Path] = true
			delete(known, f.Path)
			continue
		}
		if _, _, ok := story.PartOf(f.Path); !ok && f.Path != story.GameFile {
			continue
		}
		if f.Status == git.Deleted {
			delete(want, f.Path)
			continue
		}
		paths = append(paths, f.Path)
	}
	files, err := s.read(head, paths)
	if err != nil {
		return nil, err
	}
	for p, raw := range want {
		if b, ok := blobOf(p, raw); ok && others[b.path] && files[p] == nil {
			files[p] = raw // the part is as it was, its file is not
		}
	}
	if err := s.wrong(filled(s.args, s.d, s.r.Connection, s.r.Repository, head, files, known, true), head); err != nil {
		return nil, err
	}
	maps.Copy(want, files)
	if want, err = whole(s.r.Repository, want); err != nil {
		return nil, s.wrong(err, head)
	}
	return story.Changes(have, want), nil
}

// told bounds the commits a message names.
const told = 10

// telling is the message of what is taken in: the git commit's own words
// and who made it, or a line for each of several.
func (s *syncing) telling(news []git.Commit, all bool) string {
	first := func(c git.Commit) string { l, _, _ := strings.Cut(strings.TrimSpace(c.Message), "\n"); return l }
	by := func(c git.Commit) string {
		if c.Author == "" {
			return ""
		}
		return " (" + c.Author + ")"
	}
	switch {
	case len(news) == 0:
		return "Taken in from " + s.r.Repository
	case len(news) == 1:
		return fmt.Sprintf("%s\n\nTaken in from %s%s.", first(news[0]), s.r.Repository, by(news[0]))
	}
	var b strings.Builder
	n := fmt.Sprint(len(news))
	if !all {
		n = "More than " + n
	}
	fmt.Fprintf(&b, "%s commits taken in from %s\n", n, s.r.Repository)
	for i, c := range news {
		if i == told {
			fmt.Fprintf(&b, "\nand %d more", len(news)-told)
			break
		}
		fmt.Fprintf(&b, "\n- %s%s", first(c), by(c))
	}
	return b.String()
}
