package indexsource

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
)

// limited answers with at most k matches, as a real store does.
type limited struct{ fixed }

func (l limited) KeywordSearch(_ context.Context, _ string, k int, filter indexservice.Filter) ([]indexservice.Match, error) {
	out := l.find(filter)
	return out[:min(k, len(out))], nil
}

// A feature whose files these are says how they are cited and which are not
// found, and those left out make room for the next ones (forge 84a-1).
func TestFilesOfAFeature(t *testing.T) {
	var matches []indexservice.Match
	for i := range 200 {
		matches = append(matches, indexservice.Match{VolumeID: 5, Path: fmt.Sprintf("own/pages/gone%d.doc.json", i), Text: "gone", Hash: "g"})
	}
	matches = append(matches,
		indexservice.Match{VolumeID: 5, Path: "own/pages/live.doc.json", Text: "# Trips\n\nFly [far](https://x.example) & wide", Hash: "l"},
		indexservice.Match{VolumeID: 5, Path: "own/notes.md", Text: "notes", Hash: "n"})
	reg := extensions.NewRegistry()
	Contribute(reg, func(_ context.Context, tenant uint64) (indexservice.Store, error) {
		if tenant != 5 {
			return limited{}, nil
		}
		return limited{fixed{matches: matches}}, nil
	}, t.TempDir(), nil)
	Files.Register(reg, FileOwner{
		Descriptor: extensions.Descriptor{ID: "test"},
		Cite: func(_ context.Context, _ features.Principal, files []File) map[string]Described {
			out := map[string]Described{}
			for _, f := range files {
				switch {
				case f.Path == "own/pages/live.doc.json":
					out[f.Path] = Described{Title: "Travel", Entity: "page", RecordID: "live", Link: "workbench:page/live"}
				case f.Path != "own/notes.md":
					out[f.Path] = Described{Hidden: true}
				}
			}
			return out
		},
		Shared: func(context.Context, features.Principal, []uint64) []File { return nil },
	})
	ctx := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 7, TenantID: 5}}.CallContext()
	got, err := retrieval.Sources.All(reg)[0].KeywordSearch(ctx, "trips", 5, retrieval.Filter{})
	if err != nil || len(got) != 2 {
		t.Fatalf("found %+v, %v", got, err)
	}
	if got[0].Title != "Travel" || got[0].Location.RecordID != "live" || got[0].Location.Link != "workbench:page/live?quote=Fly+far+%26+wide" {
		t.Fatalf("cited as %q, %+v", got[0].Title, got[0].Location)
	}
	if got[1].Title != "own/notes" || got[1].Location.Link != "" {
		t.Fatalf("a file of nobody's is cited as %q, %+v", got[1].Title, got[1].Location)
	}
}

// Only files of Volumes left out because the caller may not read them come
// back as shared, never those a search leaves out for another reason.
func TestSharedFiles(t *testing.T) {
	reg := extensions.NewRegistry()
	matches := []indexservice.Match{
		{VolumeID: 5, Path: "closed/pages/a.doc.json", Text: "a", Hash: "a"},
		{VolumeID: 5, Path: "closed/pages/b.doc.json", Text: "b", Hash: "b"},
		{VolumeID: 6, Path: "switchedoff/pages/c.doc.json", Text: "c", Hash: "c"},
	}
	Contribute(reg, func(_ context.Context, tenant uint64) (indexservice.Store, error) {
		if tenant != 5 {
			return limited{}, nil
		}
		return limited{fixed{matches: matches}}, nil
	}, t.TempDir(), nil)
	Files.Register(reg, FileOwner{
		Descriptor: extensions.Descriptor{ID: "test"},
		Cite:       func(context.Context, features.Principal, []File) map[string]Described { return nil },
		Shared: func(context.Context, features.Principal, []uint64) []File {
			return []File{{VolumeID: 5, Path: "closed/pages/b.doc.json"}, {VolumeID: 6, Path: "switchedoff/pages/c.doc.json"}}
		},
	})
	// Submitters hold no grants
	ctx := features.ServiceArgs{Ctx: context.Background(), Principal: features.SubmitterPrincipal(5, "f")}.CallContext()
	if authz.Check(ctx, features.SubmitterPrincipal(5, "f"), "volume.read", "tenant:5/volume:5").Allowed {
		t.Fatal("this caller must not read Libraries")
	}
	got, err := retrieval.Sources.All(reg)[0].KeywordSearch(ctx, "x", 5, retrieval.Filter{ExceptVolumeIDs: []uint64{6}})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, s := range got {
		paths = append(paths, s.Location.Path)
	}
	if !slices.Equal(paths, []string{"closed/pages/b.doc.json"}) {
		t.Fatalf("found %v", paths)
	}
}
