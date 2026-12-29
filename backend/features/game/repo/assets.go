package gamerepo

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"io"
	"maps"
	"path"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	gamefiles "github.com/SgtFlame/foundation/backend/features/game/files"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/samber/oops"
)

// The files of a game that are no text (forge 393j-2): models, pictures and
// sounds. In the repository each is itself, beside the part that tells of
// it, and the part says nothing of its bytes; here the part names their
// hash, and they are kept once in the tenant's store. So the two are put
// together when a repository is read and taken apart when it is written.

// largeFrom is the size from which a file is kept with Git LFS.
const largeFrom = 5 << 20

// maxFiles bounds the files one commit carries, in bytes, but for a single
// larger one.
const maxFiles = git.MaxFileBytes

// blob is a file of a game: where it is in the repository, and its bytes.
type blob struct {
	path, sha256 string
	size         int
}

// blobOf is the file an asset part tells of, ok false for another part.
func blobOf(p string, part json.RawMessage) (blob, bool) {
	k, _, ok := story.PartOf(p)
	if !ok || k.ID != "asset" || len(part) == 0 || string(part) == "null" {
		return blob{}, false
	}
	var a story.Asset
	if json.Unmarshal(part, &a) != nil || story.AssetKind(a.Type) == "" {
		return blob{}, false // not a part of a game; whoever reads the whole says so
	}
	return blob{a.Path(), a.SHA256, a.Size}, true
}

// change is one change of a commit; blob is the file it writes, whose bytes
// are handed over just before.
type change struct {
	git.ChangeArg
	blob *blob
}

// changesOf are what makes a repository's files at have those at want: each
// file as a game's folder holds it, so a diff there reads well.
func changesOf(have, want map[string]json.RawMessage) ([]change, error) {
	changed := story.Changes(have, want)
	out := make([]change, 0, len(changed))
	for _, p := range slices.Sorted(maps.Keys(changed)) {
		was, had := blobOf(p, have[p])
		now, has := blobOf(p, want[p])
		if has && now.sha256 != "" && now != was {
			out = append(out, change{git.ChangeArg{Path: now.path}, &now})
		}
		if had && was.sha256 != "" && was.path != now.path {
			out = append(out, change{git.ChangeArg{Path: was.path, Delete: true}, nil})
		}
		raw := changed[p]
		if string(raw) == "null" {
			out = append(out, change{git.ChangeArg{Path: p, Delete: true}, nil})
			continue
		}
		if has {
			bare, err := story.WithFile(raw, "", 0)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", p, err)
			}
			if had {
				if old, err := story.WithFile(have[p], "", 0); err == nil && story.Same(p, old, bare) {
					continue // only the file is another
				}
			}
			raw = bare
		}
		b, err := story.Write(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		text := string(b)
		out = append(out, change{git.ChangeArg{Path: p, Content: &text}, nil})
	}
	return out, nil
}

// parted are changes in as many commits as they need.
func parted(changes []change) [][]change {
	out, size, files := [][]change{{}}, 0, int64(0)
	for _, c := range changes {
		n, f := len(c.Path)+64, int64(0)
		if c.Content != nil {
			n += len(*c.Content)
		}
		if c.blob != nil {
			f = int64(c.blob.size)
		}
		if last := len(out) - 1; (size+n > maxCommit || files+f > maxFiles) && len(out[last]) > 0 {
			out, size, files = append(out, nil), 0, 0
		}
		last := len(out) - 1
		out[last], size, files = append(out[last], c), size+n, files+f
	}
	return out
}

// attributed says which files of a commit are kept with Git LFS, the large
// ones and those the repository's own .gitattributes names, and changes
// that file with them, so a clone finds everything in its place. ref is
// where the branch is there.
func (s *syncing) attributed(ref string, changes []change) ([]change, error) {
	if !slices.ContainsFunc(changes, func(c change) bool {
		_, _, file := story.AssetOf(c.Path)
		return file
	}) {
		return changes, nil
	}
	f, e := call[git.File](s.args, s.d, git.RepoRef, s.r.Connection, s.r.Repository, "readFile", map[string]any{"ref": ref, "path": git.AttributesFile})
	if e != nil && e.Code != connectors.CodeNotFound {
		return nil, stopOf(s.r, e)
	}
	if e == nil && f.Encoding != "text" {
		return nil, stopped(ProblemRefused, "%s in %s cannot be read as text", git.AttributesFile, s.r.Repository)
	}
	a := git.ReadAttributes(f.Content)
	for i, c := range changes {
		switch {
		case c.blob != nil:
			if c.blob.size >= largeFrom && !a.LFS(c.Path) {
				a.KeepLFS(c.Path)
			}
			changes[i].LFS = a.LFS(c.Path)
		case c.Delete:
			a.Forget(c.Path)
		}
	}
	text := a.String()
	if text == f.Content {
		return changes, nil
	}
	first := change{ChangeArg: git.ChangeArg{Path: git.AttributesFile, Content: &text}}
	if text == "" {
		first.ChangeArg = git.ChangeArg{Path: git.AttributesFile, Delete: true}
	}
	return append([]change{first}, changes...), nil
}

// carried hands the files of a commit over to the tenant's file store,
// which the connector reads them from; done takes them out again.
func (s *syncing) carried(part []change) (_ []git.ChangeArg, files bool, done func(), err error) {
	ctx, tenant := s.args.Context(), s.args.Principal.TenantID
	var lent []string
	done = func() {
		for _, id := range lent {
			if err := s.d.Files.Delete(ctx, tenant, id); err != nil {
				log.Warn(ctx, "a copy of a game's file was not deleted: %v", err)
			}
		}
	}
	out := make([]git.ChangeArg, len(part))
	for i, c := range part {
		out[i] = c.ChangeArg
		if c.blob == nil {
			continue
		}
		ref, err := s.lend(*c.blob)
		if err != nil {
			done()
			return nil, false, nil, err
		}
		lent = append(lent, ref.ID)
		out[i].File = &git.FileArg{FileRef: ref}
	}
	return out, len(lent) > 0, done, nil
}

func (s *syncing) lend(b blob) (records.FileRef, error) {
	ctx, tenant := s.args.Context(), s.args.Principal.TenantID
	r, _, ok, err := s.d.Kept.Open(ctx, tenant, b.sha256)
	if err != nil {
		return records.FileRef{}, err
	}
	if !ok {
		return records.FileRef{}, stopped(ProblemRefused, "%s is not here: put the file in again and commit, or have it sent to where it was taken from (git lfs push --all)", b.path)
	}
	defer r.Close()
	return s.d.Files.Put(ctx, tenant, s.args.Principal.UserID, path.Base(b.path), "application/octet-stream", r, git.MaxFileBytes)
}

// filled puts the files at a commit of a repository together with the asset
// parts read there. known are files that are the same as before, by path;
// keep is false when the bytes are not wanted, only what they are.
func filled(args features.ServiceArgs, d Deps, connection, repository, sha string, files map[string]json.RawMessage, known map[string]blob, keep bool) error {
	for _, p := range slices.Sorted(maps.Keys(files)) {
		b, ok := blobOf(p, files[p])
		if !ok {
			continue
		}
		at, same := known[b.path]
		if !same {
			var err error
			at, err = fetched(args, d, connection, repository, sha, b.path, keep)
			if no, ok := err.(*refusal); err != nil && !(ok && no.Code == codeMissing) {
				return err
			}
		}
		part, err := story.WithFile(files[p], at.sha256, at.size)
		if err != nil {
			return err
		}
		files[p] = part
	}
	return nil
}

// fetched is a file at a commit of a repository, nothing when it holds none
// there. What Git LFS keeps is asked for first, so a file that is here
// already is not fetched again; one whose content does not come is refused
// with codeMissing, and told of all the same.
func fetched(args features.ServiceArgs, d Deps, connection, repository, sha, p string, keep bool) (blob, error) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	in := map[string]any{"ref": sha, "path": p, "pointer": true}
	f, e := callFor[git.File](git.MovingFiles, args, d, git.RepoRef, connection, repository, "readFile", in)
	switch {
	case e != nil && e.Code == connectors.CodeNotFound:
		return blob{}, nil
	case e != nil:
		return blob{}, trouble(repository, e)
	}
	if f.LFS != nil {
		b := blob{p, f.LFS.SHA256, int(f.LFS.Size)}
		if !keep {
			return b, nil
		}
		if here, err := d.Kept.Has(ctx, tenant, b.sha256); err != nil || here {
			return b, err
		}
		delete(in, "pointer")
		if f, e = callFor[git.File](git.MovingFiles, args, d, git.RepoRef, connection, repository, "readFile", in); e != nil {
			if e.Retryable() {
				return blob{}, trouble(repository, e)
			}
			return b, refused(codeMissing, "%s", e.Message)
		}
	}
	r, done, err := contentOf(args, d, f)
	if err != nil {
		return blob{}, err
	}
	defer done()
	if !keep {
		data, err := io.ReadAll(r)
		at := git.PointerTo(data)
		return blob{p, at.SHA256, int(at.Size)}, err
	}
	kept, err := d.Kept.Put(ctx, tenant, r)
	var wrong *gamefiles.ErrWrong
	if errors.As(err, &wrong) {
		return blob{}, refused("repository_wrong", "%s in %s cannot be used in a game: %s", p, repository, wrong.Message)
	}
	if trial.Refused(err) {
		return blob{}, refused("repository_wrong", "%s in %s was not kept. %s", p, repository, oops.GetPublic(err, err.Error()))
	}
	if err != nil {
		return blob{}, err
	}
	if _, typ, _ := story.AssetOf(p); typ != kept.Type {
		return blob{}, refused("repository_wrong", "%s in %s is a %s file: give it that ending, there and as the type in the file that tells of it", p, repository, kept.Type)
	}
	return blob{p, kept.SHA256, int(kept.Size)}, nil
}

// contentOf reads a file the connector gave; done lets go of it, and of the
// copy it was handed over in.
func contentOf(args features.ServiceArgs, d Deps, f git.File) (io.Reader, func(), error) {
	if f.File == nil {
		data := []byte(f.Content)
		var err error
		if f.Encoding == "base64" {
			data, err = base64.StdEncoding.DecodeString(f.Content)
		}
		return bytes.NewReader(data), func() {}, err
	}
	ctx, tenant := args.Context(), args.Principal.TenantID
	r, _, ok, err := d.Files.Open(ctx, tenant, f.File.ID)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, fmt.Errorf("what was read of %s is not in the file store", f.Path)
	}
	return r, func() {
		r.Close()
		if err := d.Files.Delete(ctx, tenant, f.File.ID); err != nil {
			log.Warn(ctx, "a copy of a game's file was not deleted: %v", err)
		}
	}, nil
}

// knownIn are the files of a game by their path in the repository.
func knownIn(files map[string]json.RawMessage) map[string]blob {
	out := map[string]blob{}
	for p, raw := range files {
		if b, ok := blobOf(p, raw); ok && b.sha256 != "" {
			out[b.path] = b
		}
	}
	return out
}
