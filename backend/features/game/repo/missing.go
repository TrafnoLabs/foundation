package gamerepo

import (
	"maps"
	"slices"

	"github.com/SgtFlame/foundation/backend/features/game"
)

// Files the repository names and does not have (forge 393j-3): somebody
// committed the pointer Git LFS leaves in a file's place and never sent the
// file. The game is taken in with the hash the pointer names, so nothing
// here has to change when the file comes; until then the branch says which
// it waits for, and each look asks for them again.

// codeMissing is the refusal of a file whose pointer alone is there.
const codeMissing = "file_missing"

// absent are the files of a commit here that are not kept, by path.
func (s *syncing) absent(commit string) (map[string]blob, error) {
	files, err := filesAt(s.args, s.d, commit)
	if err != nil {
		return nil, err
	}
	out := knownIn(files)
	for p, b := range out {
		here, err := s.d.Kept.Has(s.args.Context(), s.args.Principal.TenantID, b.sha256)
		if err != nil {
			return nil, err
		}
		if here {
			delete(out, p)
		}
	}
	return out, nil
}

// complete asks for the files the branch waits for, and says which are not
// there yet.
func (s *syncing) complete() error {
	r, err := linkOf(s.args, s.d, s.r.Game)
	if err != nil || r == nil || r.Link != s.r.Link {
		return err
	}
	at, ok := r.Branches[s.branch]
	if !ok || at.Commit == "" {
		return nil
	}
	wanted, err := s.absent(at.Commit)
	if err != nil {
		return err
	}
	missing := []game.RepoMissing{}
	for _, p := range slices.Sorted(maps.Keys(wanted)) {
		got, err := fetched(s.args, s.d, r.Connection, r.Repository, at.Git, p, true)
		no, ok := err.(*refusal)
		switch {
		case ok && !no.Retryable():
			missing = append(missing, game.RepoMissing{Path: p, Why: no.message})
		case err != nil:
			return nil // it does not answer: the next look asks again
		case got.sha256 != wanted[p].sha256:
			missing = append(missing, game.RepoMissing{Path: p, Why: p + " is not there as this commit has it"})
		}
	}
	if slices.Equal(missing, at.Missing) {
		return nil
	}
	return s.say(map[string]any{"missing": missing})
}
