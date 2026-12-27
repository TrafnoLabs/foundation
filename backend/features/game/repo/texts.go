package gamerepo

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// A game's design texts (forge 393i): what its people wrote about it, its
// world, its people and its rules, kept beside it in its repository's
// design folder. They are read from there when asked for and never kept
// here.

// DesignFolder is where they are.
const DesignFolder = "design/"

const (
	maxTexts    = 200       // read of one repository
	maxTextSize = 512 << 10 // a larger file is no text a person wrote
	maxAllTexts = 8 << 20
)

// Text is one of a game's design texts.
type Text struct {
	Path    string `json:"path"`
	Content string `json:"-"`
}

// Texts are a game's design texts as a branch of its repository has them.
type Texts struct {
	Repository string
	URL        string // the repository's page, "" when it has none
	Commit     string // what they were read at
	Texts      []Text
	// Left are those not read: too many, or too large.
	Left []string
}

// Lines is the page of a text's lines there, "" when the host has none.
func (t Texts) Lines(path string, from, to int) string {
	if t.URL == "" {
		return ""
	}
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = escape(p)
	}
	return fmt.Sprintf("%s/blob/%s/%s#L%d-L%d", strings.TrimSuffix(t.URL, "/"), t.Commit, strings.Join(parts, "/"), from, to)
}

func escape(s string) string {
	return strings.NewReplacer("%", "%25", " ", "%20", "#", "%23", "?", "%3F").Replace(s)
}

// LinkOf is a game's link to its repository, nil without one.
func LinkOf(args features.ServiceArgs, d Deps, id string) (*game.Repo, error) {
	return linkOf(args, d, id)
}

// ReadTexts reads a game's design texts as branch has them there, or as the
// default branch has them while branch is not there yet. Like its pull
// requests, they are read as whoever linked the game: who may see the game
// may read them.
func ReadTexts(args features.ServiceArgs, d Deps, r *game.Repo, branch string) (Texts, error) {
	ref := r.Default
	if b := r.Branches[branch]; branch != live.Main && b.Git != "" {
		ref = r.GitBranch(branch)
	}
	as := asLinker(args, r)
	out := Texts{Repository: r.Repository, URL: r.URL}
	var sizes []git.Entry
	cursor := ""
	for {
		a := map[string]any{"ref": ref, "recursive": true}
		if cursor != "" {
			a["cursor"] = cursor
		}
		t, e := call[git.Tree](as, d, git.RepoRef, r.Connection, r.Repository, "readTree", a)
		if e != nil {
			if e.Code == connectors.CodeNotFound && ref != r.Default {
				ref, cursor, sizes = r.Default, "", nil // the branch is gone there
				continue
			}
			return out, trouble(r.Repository, e)
		}
		for _, f := range t.Entries {
			if f.Kind != "dir" && isText(f.Path) {
				sizes = append(sizes, f)
			}
		}
		out.Commit, ref = t.SHA, t.SHA
		if cursor = t.Next; cursor == "" {
			break
		}
	}
	key := fmt.Sprintf("texts %d %s %s %s", args.Principal.TenantID, r.Connection, r.Repository, out.Commit)
	type kept struct {
		texts Texts
		err   error
	}
	// A commit never changes, so who asks again soon is given the same
	k := shared.get(key, 0, 10*time.Minute, func() any {
		texts, err := readTexts(as, d, r, out, sizes)
		return kept{texts, err}
	}).(kept)
	if k.err != nil {
		shared.drop(key)
	}
	return k.texts, k.err
}

func isText(path string) bool {
	p := strings.ToLower(path)
	return strings.HasPrefix(path, DesignFolder) && (strings.HasSuffix(p, ".md") || strings.HasSuffix(p, ".txt"))
}

func readTexts(as features.ServiceArgs, d Deps, r *game.Repo, out Texts, files []git.Entry) (Texts, error) {
	slices.SortFunc(files, func(a, b git.Entry) int { return strings.Compare(a.Path, b.Path) })
	var want []string
	var all int64
	for _, f := range files {
		if len(want) == maxTexts || f.Size > maxTextSize || all+f.Size > maxAllTexts {
			out.Left = append(out.Left, f.Path)
			continue
		}
		all += f.Size
		want = append(want, f.Path)
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var failed error
	next := make(chan string)
	for range readers {
		wg.Go(func() {
			for path := range next {
				f, e := call[git.File](as, d, git.RepoRef, r.Connection, r.Repository, "readFile", map[string]any{"ref": out.Commit, "path": path})
				mu.Lock()
				switch {
				case e != nil:
					failed = cmp.Or(failed, trouble(r.Repository, e))
				case f.File != nil || f.Encoding != "text":
					out.Left = append(out.Left, path)
				default:
					out.Texts = append(out.Texts, Text{Path: path, Content: f.Content})
				}
				mu.Unlock()
			}
		})
	}
	for _, p := range want {
		next <- p
	}
	close(next)
	wg.Wait()
	slices.SortFunc(out.Texts, func(a, b Text) int { return strings.Compare(a.Path, b.Path) })
	return out, failed
}
