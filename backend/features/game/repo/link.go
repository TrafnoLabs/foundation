package gamerepo

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// LinkArgs say which repository a game is kept in.
type LinkArgs struct {
	// Game is the game; none makes one of what the repository holds.
	Game       string `json:"game,omitempty"`
	Connection string `json:"connection"`
	Repository string `json:"repository,omitempty"`
	// Make makes a private repository for the game first, in place of
	// naming one. Asked again with the same key, it is the same one.
	Make *git.CreateArgs `json:"make,omitempty"`
}

// What a link found in the repository.
const (
	FoundNothing = "empty" // the game is written into it
	FoundSame    = "same"  // the game, as it is here
	FoundGame    = "made"  // a game, which was made here of it
)

// Linked is what linking did.
type Linked struct {
	Game       string `json:"game"`
	Repository string `json:"repository"`
	Found      string `json:"found"`
}

// refused is a link that cannot be, in words for whoever asked.
func refused(code, format string, a ...any) error {
	return &refusal{Code: code, Status: 400, message: fmt.Sprintf(format, a...)}
}

func trouble(repository string, e *connectors.Error) error {
	status := uint16(400)
	if e.Retryable() {
		status = 503
	}
	return &refusal{Code: "repository_" + e.Code, Status: status, message: fmt.Sprintf("%s: %s", repository, e.Message)}
}

// Link keeps a game in a repository, as the person who asks: an empty one
// is filled with the game, one that holds the same game is taken as it is,
// and without a game, one is made of the game the repository holds.
// Anything else is refused, and nothing is written over.
func Link(args features.ServiceArgs, d Deps, a LinkArgs) (Linked, error) {
	var out Linked
	p := args.Principal
	if err := mayLink(args); err != nil {
		return out, err
	}
	if p.Kind != features.PrincipalUser {
		return out, refused("not_a_person", "a game is linked by a person, whom the repository then sees at work")
	}
	if a.Connection == "" {
		return out, refused("invalid_args", "choose the connection to the git host first")
	}
	if a.Make != nil {
		made, err := a.make(args, d)
		if err != nil {
			return out, err
		}
		a.Repository = made
	}
	if _, _, err := git.SplitRepository(a.Repository); err != nil {
		return out, refused("invalid_args", "%v", err)
	}
	about, e := call[git.Repository](args, d, git.HostingRef, a.Connection, a.Repository, "getRepository", nil)
	if e != nil {
		return out, trouble(a.Repository, e)
	}
	a.Repository = about.Repository
	switch {
	case !about.Private:
		return out, refused("repository_public", "%s is public: anyone could read the game there. Make it private first, or choose another", a.Repository)
	case !about.CanWrite:
		return out, refused("repository_read_only", "the connection may only read %s", a.Repository)
	}
	if other, err := linkedTo(args, d, a.Repository); err != nil {
		return out, err
	} else if other != "" && other != a.Game {
		return out, refused("repository_taken", "%s holds the game %q already: a repository holds one game", a.Repository, other)
	} else if other != "" {
		return out, refused("game_linked", "the game is kept in %s already", a.Repository)
	}
	held, sha, err := gameIn(args, d, a.Connection, a.Repository, about.DefaultBranch)
	if err != nil {
		return out, err
	}
	set := map[string]any{"connection": a.Connection, "repository": a.Repository, "url": about.URL, "default": about.DefaultBranch}
	out = Linked{Game: a.Game, Repository: a.Repository, Found: FoundNothing}
	switch {
	case a.Game == "" && held == nil:
		return out, refused("repository_empty", "%s holds no game (it has no game.json). To keep a game in it, link it from that game", a.Repository)
	case a.Game == "":
		if out.Game, err = madeOf(args, d, a.Repository, held); err != nil {
			return out, err
		}
		out.Found = FoundGame
	case held != nil:
		out.Found = FoundSame
	}
	head, files, err := settled(args, d, out.Game, a.Repository)
	if err != nil {
		return out, err
	}
	if held != nil {
		if n := len(story.Changes(files, held)); n > 0 {
			return out, refused("repository_differs", "%s holds a game that is not this one as it is here: %d of its files differ. Link an empty repository, or make a new game of this one", a.Repository, n)
		}
		set["commit"], set["git"] = head, sha
	}
	if _, err = send(d, bus.Request{ServiceArgs: args, Type: "game.repo.set", Target: out.Game}, set); err != nil || held == nil {
		return out, err
	}
	// Files it names and does not have are said from the beginning
	r, err := linkOf(args, d, out.Game)
	if err != nil || r == nil {
		return out, err
	}
	return out, (&syncing{args: args, d: d, r: r, branch: live.Main, name: r.Default}).complete()
}

// madeOf makes a game of a repository's files, its areas laid out.
func madeOf(args features.ServiceArgs, d Deps, repository string, files map[string]json.RawMessage) (string, error) {
	var g story.Game
	_ = json.Unmarshal(files[story.GameFile], &g)
	v, ok, err := d.Store.Get(args.Context(), args.Principal.TenantID, game.GamesProjector, game.GameType+"."+g.ID)
	if err != nil {
		return "", err
	}
	var had game.Game
	if ok && json.Unmarshal(v.Value, &had) == nil {
		if had.Deleted {
			return "", refused("game_exists", "%s holds the game %q, which was deleted here: bring it back, and link it from there", repository, g.ID)
		}
		return "", refused("game_exists", "%s holds the game %q, which is here already: link it from that game", repository, had.Title)
	}
	res, err := send(d, bus.Request{ServiceArgs: args, Type: "game.create"}, map[string]any{"title": g.Title, "description": g.Description, "files": files})
	if err != nil {
		return "", err
	}
	// An area whose layout cannot stand is made by hand; the game is whole
	// without it
	if _, err := send(d, bus.Request{ServiceArgs: args, Type: "game.layOutAreas", Target: res.Target}, map[string]any{}); err != nil {
		log.With("game", res.Target).Warn(args.Context(), "the areas of a game made of a repository were not laid out: %v", err)
	}
	return res.Target, nil
}

// settled commits what main has uncommitted, so the link begins at a
// commit, and gives that commit and its files.
func settled(args features.ServiceArgs, d Deps, id, repository string) (string, map[string]json.RawMessage, error) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	_, err := send(d, bus.Request{ServiceArgs: args, Type: "game.commit"}, map[string]any{"game": id, "message": "The game as it was when it was linked to " + repository})
	if no, ok := err.(*refusal); err != nil && (!ok || no.Code != "nothing_to_commit") {
		return "", nil, err
	}
	for _, p := range []string{branches.Projector, branches.CommitProjector} {
		if err := d.Store.Settle(ctx, tenant, p); err != nil {
			return "", nil, err
		}
	}
	rec, ok := branches.GetRecord(ctx, d.Store, tenant, game.BranchOwner(id), live.Main)
	if !ok || rec.Head == "" {
		return "", nil, fmt.Errorf("the game %q has no commit", id)
	}
	files, err := filesAt(args, d, rec.Head)
	return rec.Head, files, err
}

// sameRepository is whether two names are one repository's: hosts take
// them in any case.
func sameRepository(a, b string) bool { return strings.EqualFold(a, b) }

// linkedTo is the game a repository holds already, "" when none.
func linkedTo(args features.ServiceArgs, d Deps, repository string) (string, error) {
	if err := d.Store.Settle(args.Context(), args.Principal.TenantID, game.RepoProjector); err != nil {
		return "", err
	}
	l, err := links(args, d)
	for _, r := range l {
		if sameRepository(r.Repository, repository) {
			return r.Game, nil
		}
	}
	return "", err
}

// gamePaths are the paths of a repository's files that are a game's.
func gamePaths(args features.ServiceArgs, d Deps, connection, repository, ref string) ([]string, *connectors.Error) {
	paths, _, e := treeOf(args, d, connection, repository, ref)
	return paths, e
}

func treeOf(args features.ServiceArgs, d Deps, connection, repository, ref string) ([]string, string, *connectors.Error) {
	var out []string
	sha, cursor := "", ""
	for {
		a := map[string]any{"ref": ref, "recursive": true}
		if cursor != "" {
			a["cursor"] = cursor
		}
		t, e := call[git.Tree](args, d, git.RepoRef, connection, repository, "readTree", a)
		if e != nil {
			return nil, "", e
		}
		for _, f := range t.Entries {
			if _, _, ok := story.PartOf(f.Path); f.Kind != "dir" && (ok || f.Path == story.GameFile) {
				out = append(out, f.Path)
			}
		}
		// Later pages are of the commit the first resolved to
		sha, ref = t.SHA, t.SHA
		if cursor = t.Next; cursor == "" {
			slices.Sort(out)
			return out, sha, nil
		}
	}
}

// gameIn is the game a repository's branch holds, as its files are kept,
// and the commit it was read at: nil when it holds none. Files that are no
// game's are passed over; some of a game's without a game.json, or a file
// that cannot be read, is a refusal.
func gameIn(args features.ServiceArgs, d Deps, connection, repository, branch string) (map[string]json.RawMessage, string, error) {
	paths, sha, e := treeOf(args, d, connection, repository, branch)
	if e != nil {
		return nil, "", trouble(repository, e)
	}
	if len(paths) == 0 {
		return nil, sha, nil
	}
	if !slices.Contains(paths, story.GameFile) {
		return nil, "", refused("repository_wrong", "%s has files where a game's would be (%s) but no game.json: choose an empty repository, or one with a game in it", repository, paths[0])
	}
	files, err := read(args, d, connection, repository, sha, paths)
	if err != nil {
		return nil, "", err
	}
	if err := filled(args, d, connection, repository, sha, files, nil, true); err != nil {
		return nil, "", err
	}
	files, err = whole(repository, files)
	return files, sha, err
}

// whole are a repository's files as a game's are kept, a refusal when they
// are no whole game.
func whole(repository string, files map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	g, parts, err := story.Parts(files)
	if err != nil {
		return nil, refused("repository_wrong", "the game in %s cannot be read: %v", repository, err)
	}
	if _, err := story.Build(g, parts); err != nil {
		return nil, refused("repository_wrong", "the game in %s is not whole: %v", repository, err)
	}
	return story.Paths(g, parts), nil
}

// readers is how many files are read at once.
const readers = 8

// read reads files at a commit.
func read(args features.ServiceArgs, d Deps, connection, repository, sha string, paths []string) (map[string]json.RawMessage, error) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	var failed error
	out := map[string]json.RawMessage{}
	next := make(chan string)
	for range readers {
		wg.Go(func() {
			for path := range next {
				f, e := call[git.File](args, d, git.RepoRef, connection, repository, "readFile", map[string]any{"ref": sha, "path": path})
				mu.Lock()
				switch {
				case failed != nil:
				case e != nil:
					failed = trouble(repository, e)
				case f.File != nil || f.Encoding != "text" || !json.Valid([]byte(f.Content)):
					failed = refused("repository_wrong", "%s in %s is not a game's file: it cannot be read as JSON", path, repository)
				default:
					out[path] = json.RawMessage(f.Content)
				}
				mu.Unlock()
			}
		})
	}
	for _, p := range paths {
		next <- p
	}
	close(next)
	wg.Wait()
	return out, failed
}
