package game

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// A game's repository (forge 393g): the link between a game and the git
// repository its files are kept in. A commit is Axiom's own first; a job
// (game/repo) then writes it there and tells here which git commit holds
// the same, which the commit itself remembers (branches.Commit.Kept). What
// is still to write is thus read from the commits, never kept twice.

const (
	// RepoType is a game's link on the def stream, its id the game's.
	RepoType = "gameRepo"
	// RepoProjector keeps the links, keyed gameRepo.<game>.
	RepoProjector = "game.repo"
	// RepoGraph is the job that writes a game's commits to its repository.
	RepoGraph = "game-repoSync"
	// RepoQueue is the queue it runs in.
	RepoQueue = "games"

	// RepoUncommitted is the problem of a branch the repository has
	// something new for, taken in once what is changed here is committed.
	RepoUncommitted = "uncommitted"

	EventRepoLinked   = "linked"   // Repo
	EventRepoUnlinked = "unlinked" // {}
	EventRepoSaid     = "said"     // repoSaid
	EventRepoAsked    = "asked"    // {}
	EventRepoTouched  = "touched"  // {}
	EventRepoMerged   = "merged"   // {branch}
)

// Repo is a game's link to its repository.
type Repo struct {
	Game string `json:"game"`
	// Link names this link: what a commit keeps of a repository it keeps
	// under it, so nothing of an earlier link is taken for this one's.
	Link       string `json:"link"`
	Connection string `json:"connection"`
	Repository string `json:"repository"` // owner/name
	URL        string `json:"url,omitempty"`
	// Default is the repository's default branch, which the game's main is.
	Default string `json:"default"`
	// LinkedBy is who the repository sees at work: whoever linked it.
	LinkedBy uint64    `json:"linkedBy,string"`
	LinkedAt time.Time `json:"linkedAt"`
	// Branches is how each branch stands, once anything was written of it.
	Branches map[string]RepoBranch `json:"branches"`
	Unlinked bool                  `json:"unlinked,omitempty"`
	// Touched is when somebody here last did something with its pull
	// requests: who looks at them reads them again.
	Touched *time.Time `json:"touched,omitempty"`
}

// RepoBranch is how a branch stands with the repository: its last commit
// written, the git commit that holds the same, and what stopped the next.
type RepoBranch struct {
	Commit  string       `json:"commit,omitempty"`
	Git     string       `json:"git,omitempty"`
	At      time.Time    `json:"at"`
	Problem *RepoProblem `json:"problem,omitempty"`
	// Seen is where the branch was there when the problem was met: until
	// it moves, looking again finds the same.
	Seen string `json:"seen,omitempty"`
	// Missing are the files the commit names whose content never came to
	// the repository.
	Missing []RepoMissing `json:"missing,omitempty"`
}

// RepoMissing is a file of a game the repository names and does not have.
type RepoMissing struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

// RepoProblem is why a branch's commits wait, in words for whoever
// commits.
type RepoProblem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Merge is the merge a person settles, when what was changed there and
	// here does not go together.
	Merge string `json:"merge,omitempty"`
}

// TakenBranch is the name of the branch that holds what a branch had in the
// repository at a git commit while it is taken in, begun at the game's
// commit from; IsTakenBranch whether a name is one.
func TakenBranch(branch, from, git string) string {
	sum := sha256.Sum256([]byte(branch + " " + from + " " + git))
	return "git-" + hex.EncodeToString(sum[:])[:12]
}

var takenBranch = regexp.MustCompile(`^git-[0-9a-f]{12}$`)

func IsTakenBranch(name string) bool { return takenBranch.MatchString(name) }

// GitBranch is the name a branch of the game has in the repository.
func (r Repo) GitBranch(name string) string {
	if name == "" || name == live.Main {
		return r.Default
	}
	return name
}

// repoSaid is what the job says of a branch.
type repoSaid struct {
	Branch  string       `json:"branch"`
	Commit  string       `json:"commit,omitempty"`
	Git     string       `json:"git,omitempty"`
	Problem *RepoProblem `json:"problem,omitempty"`
	Seen    string       `json:"seen,omitempty"`
	// Missing, when it is given, is all that is said.
	Missing *[]RepoMissing `json:"missing,omitempty"`
	// Repository and URL are its name and page since it was renamed.
	Repository string `json:"repository,omitempty"`
	URL        string `json:"url,omitempty"`
}

func repoTarget(game string) live.Target {
	return live.Target{Area: live.AreaDefinitions, Type: RepoType, ID: game}
}

func foldRepo(f live.Fold) (json.RawMessage, error) {
	var r Repo
	if f.State != nil {
		if err := json.Unmarshal(f.State, &r); err != nil {
			return nil, err
		}
	}
	switch e := f.Event; e.Type {
	case EventRepoLinked:
		r = Repo{}
		if err := json.Unmarshal(e.Data, &r); err != nil {
			return nil, err
		}
		r.LinkedBy, r.LinkedAt, r.Branches = e.UserID, e.Time, map[string]RepoBranch{}
	case EventRepoUnlinked:
		r.Unlinked = true
	case EventRepoTouched, EventRepoMerged:
		at := e.Time
		r.Touched = &at
	case EventRepoSaid:
		var s repoSaid
		if err := json.Unmarshal(e.Data, &s); err != nil {
			return nil, err
		}
		if s.Repository != "" {
			r.Repository, r.URL = s.Repository, s.URL
		}
		if s.Branch == "" {
			break
		}
		b := r.Branches[s.Branch]
		if s.Missing != nil {
			b.Missing = *s.Missing
			r.Branches[s.Branch] = b
			break
		}
		if s.Commit != "" {
			b.Commit, b.Git = s.Commit, s.Git
		}
		b.Problem, b.Seen, b.At = s.Problem, s.Seen, e.Time
		if r.Branches == nil {
			r.Branches = map[string]RepoBranch{}
		}
		r.Branches[s.Branch] = b
	default:
		return f.State, nil
	}
	return json.Marshal(r)
}

// repoOf is a game's link as a command's decision reads it, nil without
// one.
func repoOf(d live.Decision, game string) (*Repo, error) {
	raw, err := d.Read(RepoProjector, repoTarget(game))
	if err != nil || raw == nil {
		return nil, err
	}
	var r Repo
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	if r.Unlinked {
		return nil, nil
	}
	return &r, nil
}

// RepoJob is the job that brings a branch and the repository together. It
// works as whoever linked the game, the only one the connection may know.
// keep is a person's choice when the branch was rewritten there.
func RepoJob(r Repo, tenant uint64, branch, keep, id string) live.Job {
	in, _ := json.Marshal(map[string]string{"game": r.Game, "branch": branch, "keep": keep})
	return live.Job{ID: "game-repo-" + id, Graph: RepoGraph, Inputs: in, Queue: RepoQueue, Key: "game-repo-" + r.Game, WallSeconds: 3600,
		As: features.Principal{Kind: features.PrincipalUser, UserID: r.LinkedBy, TenantID: tenant}.Ref()}
}

func enqueueRepo(d live.Decision, deps Deps, r Repo, branch, keep, id string) []live.Problem {
	if deps.Outbox == nil {
		return nil
	}
	if err := deps.Outbox(d.ServiceArgs, live.AreaDefinitions); err != nil {
		return problem("", "", "the jobs cannot be reached: "+err.Error(), "try again")
	}
	d.Enqueue(RepoJob(r, d.Principal.TenantID, branch, keep, id))
	return nil
}

// keepsMain refuses what would change main of a game in a repository but
// by the repository: a pull request is how main changes there.
func keepsMain(d live.Decision, game, branch, merge string) []live.Problem {
	if branch != live.Main || d.Principal.Kind == features.PrincipalService {
		return nil
	}
	r, err := repoOf(d, game)
	if err != nil {
		return problem("", "", "the game's repository cannot be read: "+err.Error(), "try again")
	}
	if r == nil {
		return nil
	}
	if merge != "" {
		// What the repository's main holds is merged in, by a person where
		// the two did not go together
		var a struct{ Source string }
		_ = json.Unmarshal(d.Args, &a)
		var m branches.Merge
		raw, err := d.Read(branches.MergeProjector, live.Target{Area: live.AreaDefinitions, Type: branches.MergeType, ID: merge})
		if IsTakenBranch(a.Source) || err == nil && raw != nil && json.Unmarshal(raw, &m) == nil && IsTakenBranch(m.Source) {
			return nil
		}
		return problem("game_main_kept", "branch", fmt.Sprintf("main of this game is %s's %s, which changes by a pull request there", r.Repository, r.Default), "commit the branch and open a pull request for it")
	}
	return problem("game_main_kept", "branch", fmt.Sprintf("main of this game is %s's %s, so nothing is committed to it directly", r.Repository, r.Default), "take the changes to a branch with game.branch.create and its changes: true, and commit there")
}

func contributeRepo(reg *extensions.Registry, deps func() Deps) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: RepoProjector, Source: source}, Title: "Games' repositories",
		Description: "The git repository each linked game is kept in, keyed gameRepo.<game>: " + repoFields,
		Area:        live.AreaDefinitions, Types: []string{RepoType}, Fold: foldRepo,
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.repo", Source: source}, Title: "A game's repository",
		Description: "The git repository a game is kept in, or null when it is in none: " + repoFields + " A branch is in step when its commit here is the branch's head in game.branches.",
		Params:      json.RawMessage(`{"type":"object","properties":{"game":{"type":"string","description":"The game's id"}},"required":["game"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"game":"the-mill"}`)},
		Action:      "game.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return Resource(p) },
		Model:       live.ModelMay,
		Run: live.ValueOf(RepoProjector, func(f live.Feed) (string, error) {
			var p gameParams
			_ = json.Unmarshal(f.Params(), &p)
			if !live.ValidToken(p.Game) {
				return "", fmt.Errorf("%q is not a game's id", p.Game)
			}
			return RepoType + "." + p.Game, nil
		}, json.RawMessage(`null`)),
	})

	register := func(c live.Command, why string, decide func(d live.Decision, r *Repo) ([]live.NewEvent, []live.Problem)) {
		c.Source, c.Area, c.TargetType, c.Projection, c.NoBranch = source, live.AreaDefinitions, RepoType, RepoProjector, true
		c.Resource = func(p features.Principal, _ live.Target) string { return Resource(p) }
		c.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
			r, err := repoOf(d, d.Target.ID)
			if err != nil {
				return nil, problem("", "", "the game's repository cannot be read: "+err.Error(), "")
			}
			if r == nil && c.ID != "game.repo.set" {
				return nil, problem("game_not_linked", "target", fmt.Sprintf("the game %q is in no repository", d.Target.ID), "link it with game.linkRepository")
			}
			events, ps := decide(d, r)
			if ps != nil {
				return nil, ps
			}
			d.NoUndo("", why)
			return events, nil
		}
		live.Commands.Register(reg, c)
	}

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.repo.set"}, Title: "Keep a game in a repository",
		Description: "Links a game to a repository that was looked at (the server's own: people use game.linkRepository). commit and git, given together, are a commit of the game and the git commit that holds the same; without them the game's main is written there whole.",
		Internal:    true, Action: "game.link", Events: []string{EventRepoLinked, branches.EventKept},
		Args: json.RawMessage(`{"type":"object","properties":{
  "connection":{"type":"string","description":"The git connection"},
  "repository":{"type":"string","description":"owner/name"},
  "url":{"type":"string","description":"Its page at the host"},
  "default":{"type":"string","description":"Its default branch"},
  "commit":{"type":"string","description":"The game's commit that holds what the repository does"},
  "git":{"type":"string","description":"The repository's commit that holds it"}},"required":["connection","repository","default"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"connection":"github","repository":"ann/the-mill","default":"main"}`)},
	}, "a repository has what was written to it", func(d live.Decision, r *Repo) ([]live.NewEvent, []live.Problem) {
		var a struct{ Connection, Repository, URL, Default, Commit, Git string }
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if r != nil {
			return nil, problem("game_linked", "target", fmt.Sprintf("the game is kept in %s already", r.Repository), "unlink it first with game.repo.unlink")
		}
		raw, err := d.Read(GamesProjector, gameTarget(d.Target.ID))
		var g Game
		if err != nil || raw == nil || json.Unmarshal(raw, &g) != nil || g.Deleted {
			return nil, noGame(d.Target.ID, "target")
		}
		now := Repo{Game: d.Target.ID, Link: "l" + strconv.FormatUint(features.NewTSID(), 36), Connection: a.Connection, Repository: a.Repository, URL: a.URL, Default: a.Default, LinkedBy: d.Principal.UserID}
		events := []live.NewEvent{{Type: EventRepoLinked, Data: now}}
		if a.Commit == "" {
			return events, enqueueRepo(d, deps(), now, live.Main, "", now.Link)
		}
		kept, ps := keepCommit(d, now, live.Main, a.Commit, a.Git)
		if ps != nil {
			return nil, ps
		}
		return append(events, kept...), nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.repo.said"}, Title: "Say how a game's branch stands with its repository",
		Description: "Says what the job that writes a game's commits did: which git commit holds the same as one of the game's, or what stopped it (the server's own).",
		Internal:    true, Action: "game.write", Events: []string{EventRepoSaid, branches.EventKept},
		Args: json.RawMessage(`{"type":"object","properties":{
  "link":{"type":"string","description":"The link it worked for: said of another, it is refused"},
  "branch":{"type":"string","description":"The game's branch; left out, only the commit remembers the git one"},
  "commit":{"type":"string","description":"The game's commit"},
  "git":{"type":"string","description":"The git commit that holds the same"},
  "seen":{"type":"string","description":"Where the branch was there when it was stopped"},
  "missing":{"type":"array","description":"The files the branch names whose content is not in the repository; given, nothing else is said","items":{"type":"object","properties":{"path":{"type":"string","description":"The file"},"why":{"type":"string","description":"Why it is not here"}}}},
  "repository":{"type":"string","description":"owner/name, when it was renamed"},
  "url":{"type":"string","description":"Its page then"},
  "problem":{"type":"object","description":"What stopped it: {code, message, merge}","properties":{"code":{"type":"string","description":"What kind"},"message":{"type":"string","description":"In words for whoever commits"},"merge":{"type":"string","description":"The merge to settle"}}}},"required":["link"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"link":"l1x","branch":"main","commit":"game_the-mill-c1","git":"9fceb02d0ae598e95dc970b74767f19372d61af8"}`)},
	}, "a repository has what was written to it", func(d live.Decision, r *Repo) ([]live.NewEvent, []live.Problem) {
		var a struct {
			repoSaid
			Link string `json:"link"`
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if a.Link != r.Link {
			return nil, problem("game_not_linked", "args.link", "the game was linked anew since", "")
		}
		if a.Commit != "" {
			return keepCommit(d, *r, a.Branch, a.Commit, a.Git)
		}
		was := r.Branches[a.Branch]
		if a.Missing != nil {
			if _, ok := r.Branches[a.Branch]; !ok || slices.Equal(was.Missing, *a.Missing) {
				return nil, nil
			}
			return []live.NewEvent{{Type: EventRepoSaid, Data: repoSaid{Branch: a.Branch, Missing: a.Missing}}}, nil
		}
		if a.Repository == "" && was.Seen == a.Seen && (was.Problem == a.Problem || was.Problem != nil && a.Problem != nil && *was.Problem == *a.Problem) {
			return nil, nil
		}
		return []live.NewEvent{{Type: EventRepoSaid, Data: a.repoSaid}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.repo.touched"}, Title: "Say that a game's pull requests changed",
		Description: "Says that somebody here did something with the pull requests of a game's repository, so that everybody who looks at them reads them again (the server's own).",
		Internal:    true, Action: "game.write", Events: []string{EventRepoTouched},
		Args:     json.RawMessage(`{"type":"object","properties":{"link":{"type":"string","description":"The link it was done for"}},"required":["link"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"link":"l1x"}`)},
	}, "it happened at the host", func(d live.Decision, r *Repo) ([]live.NewEvent, []live.Problem) {
		var a struct{ Link string }
		_ = json.Unmarshal(d.Args, &a)
		if a.Link != r.Link {
			return nil, problem("game_not_linked", "args.link", "the game was linked anew since", "")
		}
		return []live.NewEvent{{Type: EventRepoTouched, Data: map[string]any{}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.repo.merged"}, Title: "End a branch whose pull request was merged",
		Description: "Ends a branch of a game whose pull request was merged in the repository, once main here holds what it brought: the branch is merged, as if it had been merged here (the server's own).",
		Internal:    true, Action: "game.write", Events: []string{EventRepoMerged, branches.EventMerged},
		Args: json.RawMessage(`{"type":"object","properties":{
  "link":{"type":"string","description":"The link it was found for"},
  "branch":{"type":"string","description":"The game's branch"},
  "head":{"type":"string","description":"The branch's last commit, the one that was merged"}},"required":["link","branch","head"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"link":"l1x","branch":"winter-road","head":"game_the-mill-c2"}`)},
	}, "it was merged at the host", func(d live.Decision, r *Repo) ([]live.NewEvent, []live.Problem) {
		var a struct{ Link, Branch, Head string }
		_ = json.Unmarshal(d.Args, &a)
		if a.Link != r.Link {
			return nil, problem("game_not_linked", "args.link", "the game was linked anew since", "")
		}
		owner := BranchOwner(r.Game)
		read := func(name string) (branches.Record, live.Target, bool) {
			t := live.Target{Area: live.AreaDefinitions, Type: branches.TargetType, ID: branches.KeyOf(owner, name)}
			var rec branches.Record
			raw, err := d.Read(branches.Projector, t)
			return rec, t, err == nil && raw != nil && json.Unmarshal(raw, &rec) == nil
		}
		rec, t, ok := read(a.Branch)
		into, _, hasMain := read(live.Main)
		if !ok || !hasMain || a.Branch == live.Main || rec.Status != branches.StatusOpen || rec.Head != a.Head {
			return nil, problem("branch_moved", "args.branch", fmt.Sprintf("the branch %s is not as it was merged", a.Branch), "")
		}
		return []live.NewEvent{{Type: EventRepoMerged, Data: map[string]string{"branch": a.Branch}},
			{Type: branches.EventMerged, Target: &t, Data: map[string]string{"app": owner, "branch": a.Branch, "into": live.Main, "commit": into.Head}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.repo.sync"}, Title: "Bring a game and its repository together",
		Description: "Brings a branch of a game and its repository together now: what was changed there is taken in, and commits that wait here are written there. It happens by itself; ask for it after something that stopped it was mended. When the branch was rewritten or deleted there (problem rewritten or branch_gone), keep says which side stays: there (the game becomes what the repository holds) or here (the repository gets the game as it is here, in one more commit).",
		Action:      "game.write", Events: []string{EventRepoAsked},
		Args:     json.RawMessage(`{"type":"object","properties":{"branch":{"type":"string","description":"The branch; main when left out"},"keep":{"type":"string","enum":["here","there"],"description":"Which side stays when the branch was rewritten there"}}}`),
		Examples: []json.RawMessage{json.RawMessage(`{"branch":"winter-road"}`)},
	}, "both sides keep their history", func(d live.Decision, r *Repo) ([]live.NewEvent, []live.Problem) {
		var a struct{ Branch, Keep string }
		_ = json.Unmarshal(d.Args, &a)
		if err := badBranch(a.Branch); err != nil {
			return nil, problem("", "args.branch", err.Error(), "")
		}
		if a.Branch == "" {
			a.Branch = live.Main
		}
		return []live.NewEvent{{Type: EventRepoAsked, Data: map[string]any{}}},
			enqueueRepo(d, deps(), *r, a.Branch, a.Keep, fmt.Sprintf("%s-%d", r.Link, features.NewTSID()))
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "game.repo.unlink"}, Title: "Take a game out of its repository",
		Description: "Ends the link between a game and its repository. Both stay as they are: the game with its branches and commits here, and the repository with everything written to it. The game can be linked again, to this repository or another.",
		Action:      "game.link", Events: []string{EventRepoUnlinked},
		Args:     json.RawMessage(`{"type":"object","properties":{}}`),
		Examples: []json.RawMessage{json.RawMessage(`{}`)},
	}, "link the game again to go on", func(live.Decision, *Repo) ([]live.NewEvent, []live.Problem) {
		return []live.NewEvent{{Type: EventRepoUnlinked, Data: map[string]any{}}}, nil
	})
}

const repoFields = "{game, link, connection, repository (owner/name), url, default (its default branch, which is the game's main), linkedBy, linkedAt, branches: {<branch>: {commit (the last commit written), git (the git commit that holds it), at, problem: {code, message, merge} (why it waits, and the merge a person settles when both sides changed one thing), missing: [{path, why}] (files the commit names whose content never came to the repository; asked for again until they do)}}}, unlinked."

// keepCommit are the events that say a commit of the game is held by a git
// commit.
func keepCommit(d live.Decision, r Repo, branch, commit, git string) ([]live.NewEvent, []live.Problem) {
	t := live.Target{Area: live.AreaDefinitions, Type: branches.CommitType, ID: commit}
	raw, err := d.Read(branches.CommitProjector, t)
	var c branches.Commit
	if err != nil || raw == nil || json.Unmarshal(raw, &c) != nil || c.App != BranchOwner(r.Game) || git == "" {
		return nil, problem("commit_not_found", "args.commit", fmt.Sprintf("the game has no commit %q", commit), "")
	}
	if branch == "" {
		return []live.NewEvent{{Type: EventRepoSaid, Data: repoSaid{}}, {Type: branches.EventKept, Target: &t, Data: branches.Kept{Link: r.Link, As: git}}}, nil
	}
	said := live.NewEvent{Type: EventRepoSaid, Data: repoSaid{Branch: branch, Commit: commit, Git: git}}
	if c.Kept[r.Link] == git {
		return []live.NewEvent{said}, nil
	}
	return []live.NewEvent{said, {Type: branches.EventKept, Target: &t, Data: branches.Kept{Link: r.Link, As: git}}}, nil
}

// FilesOf are a game's files as a commit's parts have them
// (branches.StatesOf).
func FilesOf(states []branches.Draft) (map[string]json.RawMessage, error) {
	w := &WholeGame{Parts: map[string]Part{}, Areas: map[string]GameArea{}}
	for _, s := range states {
		var err error
		switch s.Type {
		case GameType:
			err = json.Unmarshal(s.Value, &w.Game)
		case PartType:
			var p Part
			if err = json.Unmarshal(s.Value, &p); err == nil && !p.Deleted {
				w.Parts[partKey(p)] = p
			}
		case AreaType:
			var a GameArea
			if err = json.Unmarshal(s.Value, &a); err == nil && !a.Deleted && a.Part != "" {
				w.Areas[a.Part] = a
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%s %s cannot be read: %w", s.Type, s.ID, err)
		}
	}
	if w.Game.ID == "" {
		return nil, fmt.Errorf("the commit holds no game")
	}
	return w.Paths(), nil
}
