package game

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// A game's branches (forge 393c-4): a game is a second kind of owner of
// branches beside an app. What it is made of and its areas are changed on a
// branch, committed and merged by the code of apps/branches; here is only
// what is a game's own: which definitions belong to it, how a merged state
// is written so that who follows the game sees it, and what two branches'
// changes to one area may not do together.

// ownerPrefix begins the name a game's branches are kept under
// (apps.KeptPrefixes: no app's id begins with it).
const ownerPrefix = "game_"

// BranchOwner is the name a game's branches are kept under, which a
// command on one names as its app.
func BranchOwner(game string) string { return ownerPrefix + game }

// branchOf is a game's branch, main when name is "".
func branchOf(game, name string) live.Branch {
	if name == "" || name == live.Main {
		return live.Branch{}
	}
	return live.Branch{App: BranchOwner(game), Name: name}
}

// onBranch is store as a game's branch has the game.
func onBranch(store live.Store, game, name string) live.Store {
	return live.StoreFor(live.WithBranch(context.Background(), branchOf(game, name)), store)
}

const branchParam = `"branch":{"type":"string","description":"One of the game's branches (game.branches); left out, main"}`

// OnBranch is store as a branch of a game has the game (forge 393i).
func OnBranch(store live.Store, game, name string) live.Store { return onBranch(store, game, name) }

func badBranch(name string) error {
	if name != "" && name != live.Main && !live.ValidBranchName(name) {
		return fmt.Errorf("%q is not a branch's name", name)
	}
	return nil
}

// inBranchedGame refuses an area made or moved, on a game's branch, into
// anything but that game: the branch holds nothing else.
func inBranchedGame(d live.Decision, game string) []live.Problem {
	b := live.BranchOf(d.Context())
	if b.IsMain() || b.App == BranchOwner(game) {
		return nil
	}
	return problem("not_on_branch", "args.game", fmt.Sprintf("the branch %s holds the game %q alone", b.Name, strings.TrimPrefix(b.App, ownerPrefix)), "give the area that game, or do it on main")
}

func ownsPart(id string, t live.Target, v json.RawMessage) bool {
	var d struct {
		Game string `json:"game"`
	}
	switch t.Type {
	case GameType:
		return t.ID == id
	case PartType, AreaType:
		return json.Unmarshal(v, &d) == nil && d.Game == id
	}
	return false
}

// landPart is a part's state as a merge writes it over now: a version past
// both, so who follows the game sees the change, and deleted as its own
// command deletes it when state is nil.
func landPart(typ string, state, now json.RawMessage) (json.RawMessage, error) {
	gone := state == nil
	if gone {
		state = now
	}
	var v, was map[string]json.RawMessage
	if err := json.Unmarshal(state, &v); err != nil {
		return nil, fmt.Errorf("a merged part cannot be read: %w", err)
	}
	_ = json.Unmarshal(now, &was)
	version := func(m map[string]json.RawMessage) (n uint64) {
		_ = json.Unmarshal(m["version"], &n)
		return n
	}
	v["version"], _ = json.Marshal(max(version(v), version(was)) + 1)
	v["updatedAt"], _ = json.Marshal(time.Now().UTC())
	delete(v, "deleted")
	if gone {
		v["deleted"] = json.RawMessage(`true`)
		if typ == PartType {
			v["value"] = json.RawMessage(`null`)
		}
	}
	return json.Marshal(v)
}

// wrongPart says why a part two branches changed cannot be as merged: a
// field of the wrong kind, or pieces of an area that do not fit together.
func wrongPart(t live.Target, state json.RawMessage) string {
	switch t.Type {
	case PartType:
		var p Part
		if err := json.Unmarshal(state, &p); err != nil {
			return err.Error()
		}
		if k, ok := story.KindOf(p.Kind); ok {
			if _, err := k.Read(p.ID, p.Value); err != nil {
				return err.Error()
			}
		}
	case AreaType:
		var a GameArea
		if err := json.Unmarshal(state, &a); err != nil {
			return err.Error()
		}
		set, ok := PieceSetOf(a.PieceSet)
		if !ok {
			return fmt.Sprintf("there is no piece set %q", a.PieceSet)
		}
		for _, id := range slices.Sorted(maps.Keys(a.Pieces)) {
			if why := Fit(set, a.Width, a.Depth, a.Pieces, a.Pieces[id]); why != "" {
				return why
			}
		}
		w, dp := float64(a.Width)*set.Cell, float64(a.Depth)*set.Cell
		for _, id := range slices.Sorted(maps.Keys(a.Npcs)) {
			if n := a.Npcs[id]; n.X < 0 || n.Z < 0 || n.X > w || n.Z > dp || math.IsNaN(n.X+n.Z) {
				return fmt.Sprintf("%s stands outside the area", n.Name)
			}
		}
		for _, id := range slices.Sorted(maps.Keys(a.Things)) {
			if why := a.Things[id].wrong(w, dp); why != "" {
				return why
			}
		}
		if len(a.Things) > MaxThings {
			return tooManyThings
		}
		if why := airWrong(a.Air, set); why != "" {
			return why
		}
	}
	return ""
}

const (
	gameArg   = `"game":{"type":"string","description":"The game's id"}`
	mergeArg  = `"merge":{"type":"string","description":"The merge's id"}`
	partTypes = `"type":{"type":"string","enum":["game","gamePart","gameArea"],"description":"What the part is: the game itself (its title and description), one of its parts, or an area"},"id":{"type":"string","description":"Its id, as game.branches or the merge gives it: the game's, <game>_<kind>_<id> of a part, or the area's"}`
)

func contributeGameBranches(reg *extensions.Registry, deps func() Deps) {
	branches.ContributeOwner(reg, branches.Owner{
		Descriptor: extensions.Descriptor{ID: "game", Source: source}, Prefix: ownerPrefix,
		Type: GameType, Projector: GamesProjector, Types: []string{GameType, PartType, AreaType},
		Owns: ownsPart,
		Makes: func(id string, t live.Target) bool {
			// An area's id does not say its game: inBranchedGame looks
			return t.Type == AreaType || t.Type == PartType && strings.HasPrefix(t.ID, id+"_")
		},
		Resource: func(p features.Principal, _ string) string { return Resource(p) }, Read: "game.read", Write: "game.write",
		Land: landPart, Wrong: wrongPart, Whole: []string{AreaType}, Keeps: keepsMain,
		Committed: func(d live.Decision, id string, c branches.Commit) []live.Problem {
			r, err := repoOf(d, id)
			if err != nil {
				return problem("", "", "the game's repository cannot be read: "+err.Error(), "try again")
			}
			if r == nil || d.Principal.Kind == features.PrincipalService {
				return nil // what the job itself commits it also writes
			}
			return enqueueRepo(d, deps(), *r, c.Branch, "", c.ID)
		},
		// What the repository has new for a branch waited for this
		Cleared: func(d live.Decision, id, branch string) []live.Problem {
			r, err := repoOf(d, id)
			if err != nil {
				return problem("", "", "the game's repository cannot be read: "+err.Error(), "try again")
			}
			if r == nil {
				return nil
			}
			if p := r.Branches[branch].Problem; p == nil || p.Code != RepoUncommitted {
				return nil
			}
			return enqueueRepo(d, deps(), *r, branch, "", fmt.Sprintf("%s-%d", r.Link, features.NewTSID()))
		},
		Commands: map[string]branches.Text{
			"branch.create": {
				Title:       "Make a branch of a game",
				Description: "Makes a branch of a game: a copy to change without changing what is played, beginning as another branch's last commit (main's by default). Send the game's commands (game.putPart, game.changePart, game.placePiece and the rest) with the request's app game_<the game's id> and the request's branch to change it there; read it with the branch parameter of game.parts, game.check, game.files and game.areas. A game's first branch commits main as it is.",
				Args:        `{"type":"object","properties":{` + gameArg + `,"name":{"type":"string","description":"The branch's name: lower-case letters, digits and -, e.g. winter-road"},"from":{"type":"string","description":"The branch it begins from, at its last commit; main when left out"},"title":{"type":"string","description":"What the branch is for, in a few words"},"changes":{"type":"boolean","description":"Take along what was not committed on the branch it begins from: it is the new branch's then, and the other is back as last committed"},"at":{"type":"string","description":"The commit it begins at, in place of the branch's last"},"origin":{"type":"string","enum":["manual","builder","git"],"description":"Who makes it: builder for the chat's Game Builder, git for what the game's repository holds, being taken in; manual when left out"},"chat":{"type":"string","description":"The conversation it is made for, set by game.work"}},"required":["game","name"]}`,
				Example:     `{"game":"the-mill","name":"winter-road","title":"The road in winter"}`,
			},
			"branch.abandon": {
				Title:       "Abandon a branch of a game",
				Description: "Abandons a branch of a game: it can no longer be changed or merged, and is kept with its commits for the history.",
				Args:        `{"type":"object","properties":{` + gameArg + `,"branch":{"type":"string","description":"The branch's name"}},"required":["game","branch"]}`,
				Example:     `{"game":"the-mill","branch":"winter-road"}`,
			},
			"commit": {
				Title:       "Commit a game's changes",
				Description: "Commits what a branch of a game (main by default) changed since its last commit: a lasting record of those parts as they are now, with what changed in each. expectedHead is the last commit the sender saw: when someone committed since, it is refused with game_head_moved, to look again first.",
				Args:        `{"type":"object","properties":{` + gameArg + `,"branch":{"type":"string","description":"The branch; main when left out"},"message":{"type":"string","description":"What the commit changes, in a sentence"},"expectedHead":{"type":"string","description":"The last commit the sender saw (game.branches gives each branch's head)"},"merge":{"type":"string","description":"A merge landed in this branch with game.merge.complete: the commit joins the two branches' histories and the branch merged from is done"}},"required":["game","message"]}`,
				Example:     `{"game":"the-mill","branch":"winter-road","message":"Snow lies on the road"}`,
			},
			"discard": {
				Title:       "Discard a part's changes",
				Description: "Takes one part of a game, or one area, back to what it was at the branch's last commit (main's by default). A part made on a branch since is gone; one made on main since is taken out with its own command.",
				Args:        `{"type":"object","properties":{` + gameArg + `,"branch":{"type":"string","description":"The branch; main when left out"},` + partTypes + `},"required":["game","type","id"]}`,
				Example:     `{"game":"the-mill","branch":"winter-road","type":"gamePart","id":"the-mill_step_arrive"}`,
			},
			"merge.request": {
				Title:       "Prepare a merge of a game's branches",
				Description: "Prepares a merge of one branch of a game into another (main by default), at their last commits: each part and area the source changed since the two parted, as the source has it, or both sides' changes put together where both changed it. Two nodes of one dialogue, or two pieces of one area, go together, where one piece stands is one thing; one thing changed two ways, or changed on one side and removed on the other, is a conflict, to resolve with game.merge.resolve. Then land it with game.merge.complete and commit with game.commit and its merge. again names an earlier merge of the same branches, whose resolutions are kept.",
				Args:        `{"type":"object","properties":{` + gameArg + `,"source":{"type":"string","description":"The branch merged from"},"target":{"type":"string","description":"The branch merged into; main when left out"},"again":{"type":"string","description":"An earlier merge whose resolutions are kept"}},"required":["game","source"]}`,
				Example:     `{"game":"the-mill","source":"winter-road"}`,
			},
			"merge.resolve": {
				Title:       "Resolve a conflict in a game's merge",
				Description: "Resolves one conflict of a merge: the path takes ours (as the branch merged into has it), theirs (as the branch merged from has it), base (as it was before both) or a value given (null removes it).",
				Args:        `{"type":"object","properties":{` + mergeArg + `,` + partTypes + `,"path":{"type":"string","description":"The conflict's path, as the merge lists it"},"take":{"type":"string","enum":["ours","theirs","base","value"],"description":"What the path takes"},"value":{"description":"With take value: the value it takes"}},"required":["merge","type","id","path","take"]}`,
				Example:     `{"merge":"game_the-mill-m123","type":"gamePart","id":"the-mill_dialogue_miller","path":"gamePart:the-mill_dialogue_miller.nodes.greet.text","take":"theirs"}`,
			},
			"merge.complete": {
				Title:       "Land a game's merge",
				Description: "Lands a merge with no open conflict: in one commit to the server, the branch merged into has everything the merge brings. Refused with merge_stale when either branch was committed since the merge was prepared (request it again with again), with game_uncommitted when the branch merged into has changes not committed, and with merge_wrong when what the two changed cannot stand together, such as two pieces on one cell. Then commit it with game.commit {game, branch, message, merge}.",
				Args:        `{"type":"object","properties":{` + mergeArg + `},"required":["merge"]}`,
				Example:     `{"merge":"game_the-mill-m123"}`,
			},
		},
		Queries: map[string]branches.Text{
			"branches": {
				Title:       "A game's branches",
				Description: "A game's branches, main first, then the newest: {app (what a command on one names as its app), branches: [{name, title, base: {branch, commit}, status (open, merged, abandoned), head (its last commit), commits, mergedInto, createdBy, createdAt, updatedAt, changed: [{type, id, removed}] (what it changed since its last commit)}]}. Main has no head until the first branch or commit.",
				Args:        `{"type":"object","properties":{` + gameArg + `},"required":["game"]}`,
				Example:     `{"game":"the-mill"}`,
			},
			"history": {
				Title:       "A game's history",
				Description: "A game's commits, newest first: {app, commits: [{id, branch, parent, mergeParent, parts, message, author, createdAt, structured: [{type, id, changes: [{path, kind (added, removed, changed, moved), before, after}]}]}]}. With branch, only those that led to it.",
				Args:        `{"type":"object","properties":{` + gameArg + `,"branch":{"type":"string","description":"Only the commits that led to this branch as it is"}},"required":["game"]}`,
				Example:     `{"game":"the-mill"}`,
			},
			"partAt": {
				Title:       "A part of a game at a commit",
				Description: "One part of a game, or an area, as a commit has it: {commit, type, id, seq, value}, value as game.parts or game.area gives it, or null when it was not there. It never changes.",
				Args:        `{"type":"object","properties":{"commit":{"type":"string","description":"The commit's id (game.history)"},` + partTypes + `},"required":["commit","type","id"]}`,
				Example:     `{"commit":"game_the-mill-c123","type":"gamePart","id":"the-mill_step_arrive"}`,
			},
			"changes": {
				Title:       "What changed in a game",
				Description: "What changed in a game, part by part, as it goes on: {app, branch, from (the commit compared with), to (the commit compared, empty for the branch as it is now), parts: [{type (game, gamePart, gameArea), id, title, state (added, removed, changed), changes: [{path, kind, before, after}], before, after (an area whole, on both sides)}]}. With commit, what that commit changed; with merge, what landing that merge changes on the branch merged into, an area both branches changed with base and theirs too; with since main, all a branch changed since it parted from main, committed or not; else what is not committed on the branch.",
				Args:        `{"type":"object","properties":{` + gameArg + `,"branch":{"type":"string","description":"The branch; main when left out"},"since":{"type":"string","enum":["commit","main"],"description":"commit (when left out): what is not committed; main: everything since the branch parted from main"},"commit":{"type":"string","description":"What this commit changed, in place of a branch (game.history lists them)"},"merge":{"type":"string","description":"What landing this merge changes, in place of a branch (game.merges lists them)"}},"required":["game"]}`,
				Example:     `{"game":"the-mill","branch":"winter-road","since":"main"}`,
			},
			"merges": {
				Title:       "A game's merges",
				Description: "The merges between a game's branches, newest first: {app, merges: [{id, source, target, base, sourceHead, targetHead, status (conflicts, ready, landed, merged), open (conflicts left), stale (a branch was committed since: request it again), from (what is merged, when it was taken in from a git repository), commit, parts: [{type, id, both (changed on both sides), removed, conflicts: [{path, base, ours, theirs, absent}], resolutions, settled: [{path, base, ours, theirs, absent, take, value}] (the conflicts chosen for), changes, wrong (why it cannot land as it is)}]}]}.",
				Args:        `{"type":"object","properties":{` + gameArg + `},"required":["game"]}`,
				Example:     `{"game":"the-mill"}`,
			},
		},
	}, func() branches.Deps {
		p, _ := deps().Store.(branches.Projections)
		return branches.Deps{Projections: p}
	})
}
