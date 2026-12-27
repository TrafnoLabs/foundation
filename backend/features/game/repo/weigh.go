package gamerepo

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// What a commit would send (forge 393j-3): the files among the changes of a
// branch that are not committed, how each is kept, and what the repository
// would mind, said before anybody presses Commit.

// WeighCall weighs a branch's changes.
const WeighCall = "game.repo.weigh"

// repositoryRoom is how large git hosts ask a repository to stay, and
// nearRoom from where it is said.
const (
	repositoryRoom = 1 << 30
	nearRoom       = repositoryRoom / 10 * 9
)

// Weighed is a file a commit would send.
type Weighed struct {
	ID    string `json:"id"` // its part
	Title string `json:"title"`
	Path  string `json:"path"`
	Size  int    `json:"size"`
	LFS   bool   `json:"lfs"`
}

// Weight is what a commit would send, and what is to be said of it.
type Weight struct {
	Repository string    `json:"repository,omitempty"` // "" for a game in none
	Files      []Weighed `json:"files"`
	// Holds is how large the repository is without what Git LFS keeps, 0
	// when the host does not say.
	Holds int64    `json:"holds,omitempty"`
	Says  []string `json:"says"`
}

// assetsOf are a game's asset parts, by their files' paths.
func assetsOf(files map[string]json.RawMessage) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for p, raw := range files {
		if _, ok := blobOf(p, raw); ok {
			out[p] = raw
		}
	}
	return out
}

// Weigh is what committing a branch as it is now would send.
func Weigh(args features.ServiceArgs, d Deps, id, branch string) (Weight, error) {
	out := Weight{Files: []Weighed{}, Says: []string{}}
	if err := mayChange(args); err != nil {
		return out, err
	}
	branch = cmp.Or(branch, live.Main)
	ctx, tenant := args.Context(), args.Principal.TenantID
	r, err := linkOf(args, d, id)
	if err != nil || r == nil {
		return out, err
	}
	out.Repository = r.Repository
	w, err := game.ReadGame(ctx, game.OnBranch(d.Store, id, branch), tenant, id)
	if err != nil {
		return out, err
	}
	rec, ok := branches.GetRecord(ctx, d.Store, tenant, game.BranchOwner(id), branch)
	if w == nil || !ok || rec.Head == "" {
		return out, nil
	}
	have, err := filesAt(args, d, rec.Head)
	if err != nil {
		return out, err
	}
	want, titles := map[string]json.RawMessage{}, map[string]string{}
	for _, part := range w.Parts {
		p := "assets/" + part.ID + ".json"
		b, ok := blobOf(p, part.Value)
		if part.Kind != "asset" || !ok {
			continue
		}
		var a story.Asset
		_ = json.Unmarshal(part.Value, &a)
		want[p], titles[b.path] = part.Value, cmp.Or(a.Title, part.ID)
	}
	changes, err := changesOf(assetsOf(have), want)
	if err != nil {
		return out, err
	}
	changes = slices.DeleteFunc(changes, func(c change) bool { return c.blob == nil })
	if len(changes) == 0 {
		return out, nil
	}

	s := &syncing{args: asLinker(args, r), d: d, r: r, branch: branch, name: r.GitBranch(branch)}
	ref := r.Default
	if r.Branches[branch].Git != "" {
		ref = s.name
	}
	if marked, err := s.attributed(ref, slices.Clone(changes)); err == nil {
		changes = slices.DeleteFunc(marked, func(c change) bool { return c.blob == nil })
	} else { // it does not answer: by size alone
		for i := range changes {
			changes[i].LFS = changes[i].blob.size >= largeFrom
		}
	}
	plain := int64(0)
	for _, c := range changes {
		part, _, _ := strings.Cut(strings.TrimPrefix(c.Path, "assets/"), ".")
		out.Files = append(out.Files, Weighed{ID: part, Title: titles[c.Path], Path: c.Path, Size: c.blob.size, LFS: c.LFS})
		if !c.LFS {
			plain += int64(c.blob.size)
		}
		here, err := d.Kept.Has(ctx, tenant, c.blob.sha256)
		if err != nil {
			return out, err
		}
		if !here {
			out.Says = append(out.Says, fmt.Sprintf("%s is not here, so it cannot be written to %s: put the file in again", c.Path, r.Repository))
		}
	}
	about, e := call[git.Repository](s.args, d, git.HostingRef, r.Connection, r.Repository, "getRepository", nil)
	if e != nil {
		return out, nil // what stands between the two is said on the page
	}
	out.Holds = about.Size
	if about.Size > 0 && about.Size+plain >= nearRoom {
		out.Says = append(out.Says, fmt.Sprintf("%s holds %s. GitHub asks that a repository stay under 1 GB, and may slow or refuse one that does not: what git has once taken it keeps for ever", r.Repository, megabytes(about.Size)))
	}
	return out, nil
}

func megabytes(n int64) string { return fmt.Sprintf("%d MB", (n+1<<19)>>20) }

func contributeWeigh(reg *extensions.Registry, deps func() Deps) {
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: WeighCall, Source: source}, Title: "Weigh a commit of a game",
		Description: "What committing a branch of a game as it is now would send to its git repository: {game, branch (main when left out)} ends with one result event {repository, files: [{id, title, path, size, lfs (kept with Git LFS, out of its owner's storage)}], holds (the repository's size in bytes, without Git LFS), says (what the repository will not take or would mind, in words)}. Nothing is changed.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a struct{ Game, Branch string }
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Wrap(err))
			}
			out, err := Weigh(c.ServiceArgs, deps(), a.Game, a.Branch)
			if err != nil {
				return fail(c.ServiceArgs, err)
			}
			c.Emit("result", out)
			return nil
		},
	})
}
