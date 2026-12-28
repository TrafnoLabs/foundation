package indexsource

import (
	"context"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
)

// fixed answers every search with its matches in the filter's Volumes.
type fixed struct {
	indexservice.Store
	matches []indexservice.Match
}

func (f fixed) find(filter indexservice.Filter) []indexservice.Match {
	var out []indexservice.Match
	for _, m := range f.matches {
		if len(filter.VolumeIDs) > 0 && !slices.Contains(filter.VolumeIDs, m.VolumeID) {
			continue
		}
		if slices.Contains(filter.ExceptVolumeIDs, m.VolumeID) && !slices.Contains(filter.AlsoPaths, m.Path) {
			continue
		}
		if slices.Contains(filter.ExceptPaths, m.Path) {
			continue
		}
		out = append(out, m)
	}
	return out
}

func (f fixed) KeywordSearch(_ context.Context, _ string, _ int, filter indexservice.Filter) ([]indexservice.Match, error) {
	return f.find(filter), nil
}

// A member of any tenant finds the global managed Volumes' passages
// beside their own (forge 170j-6); a guest, the global tenant's other
// Volumes and a narrowed search do not.
func TestGlobalVolumesSearched(t *testing.T) {
	base := t.TempDir()
	globalRoot := kbservice.TenantRoot(base, features.GlobalTenantID)
	out, err := volumeservice.DeployManaged(globalRoot, nil, volumeservice.Deploy{Name: "axiom-docs", Global: true,
		Guides: map[string][]string{"crm": {"sales"}},
		Files:  []volumeservice.ManagedFile{{Path: "Docs.md", Text: "# Docs"}, {Path: "crm.md", Text: "# CRM"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := volumeservice.SetManagedClass(globalRoot, "axiom-docs", dataclass.Public); err != nil {
		t.Fatal(err)
	}
	stores := func(_ context.Context, tenant uint64) (indexservice.Store, error) {
		switch tenant {
		case features.GlobalTenantID:
			return fixed{matches: []indexservice.Match{
				{VolumeID: out.VolumeID, Path: "managed/axiom-docs/Docs.md", Text: "docs", Hash: "d"},
				{VolumeID: out.VolumeID, Path: "managed/axiom-docs/crm.md", Text: "docs of the CRM", Hash: "c"},
				{VolumeID: 99, Path: "private/x.md", Text: "not global", Hash: "x"},
			}}, nil
		default:
			return fixed{matches: []indexservice.Match{{VolumeID: 5, Path: "own/notes.md", Text: "mine", Hash: "m"}}}, nil
		}
	}
	reg := extensions.NewRegistry()
	// The guide of an application the caller's tenant has not installed is
	// not found (forge 170j-12), until they ask for every guide
	installed, every := false, false
	Contribute(reg, stores, base, &volumeservice.Guides{
		Installed: func(_ context.Context, tenant uint64, app string) bool {
			return installed && tenant == 5 && app == "sales"
		},
		All: func(features.ServiceArgs) bool { return every },
	})
	var src retrieval.Source
	for _, s := range retrieval.Sources.All(reg) {
		src = s
	}
	search := func(p features.Principal, f retrieval.Filter) []string {
		ctx := features.ServiceArgs{Ctx: context.Background(), Principal: p}.CallContext()
		segs, err := src.KeywordSearch(ctx, "docs", 10, f)
		if err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, s := range segs {
			paths = append(paths, s.Location.Path)
			if s.Location.Path == "managed/axiom-docs/Docs.md" && s.Class != dataclass.Public {
				t.Errorf("the vault's class %q", s.Class)
			}
		}
		return paths
	}
	member := features.Principal{Kind: features.PrincipalUser, UserID: 7, TenantID: 5}
	if got := search(member, retrieval.Filter{}); !slices.Equal(got, []string{"own/notes.md", "managed/axiom-docs/Docs.md"}) {
		t.Fatalf("a member found %v", got)
	}
	if got := search(member, retrieval.Filter{VolumeIDs: []uint64{5}}); !slices.Equal(got, []string{"own/notes.md"}) {
		t.Fatalf("a narrowed search found %v", got)
	}
	if got := search(member, retrieval.Filter{ExceptVolumeIDs: []uint64{out.VolumeID}}); !slices.Equal(got, []string{"own/notes.md"}) {
		t.Fatalf("a search leaving the vault out found %v", got)
	}
	withCRM := []string{"own/notes.md", "managed/axiom-docs/Docs.md", "managed/axiom-docs/crm.md"}
	found := func() []string {
		got := search(member, retrieval.Filter{})
		slices.Sort(got)
		return got
	}
	slices.Sort(withCRM)
	installed = true
	if got := found(); !slices.Equal(got, withCRM) {
		t.Fatalf("with the CRM installed, a member found %v", got)
	}
	installed, every = false, true
	if got := found(); !slices.Equal(got, withCRM) {
		t.Fatalf("asking for every guide, a member found %v", got)
	}
	guest := member
	guest.Guest = true
	if got := search(guest, retrieval.Filter{}); !slices.Equal(got, []string{"own/notes.md"}) {
		t.Fatalf("a guest found %v", got)
	}
	// Locate finds the vault's files from another tenant
	if root := volumeservice.Locate(base, member, "managed/axiom-docs/Docs.md"); root != globalRoot {
		t.Fatalf("Locate gave %s", root)
	}
	if root := volumeservice.Locate(base, guest, "managed/axiom-docs/Docs.md"); root == globalRoot {
		t.Fatal("a guest located the vault")
	}
	args := features.ServiceArgs{Ctx: context.Background(), Principal: member}
	if !volumeservice.May(args, globalRoot, volumeservice.ManagedDir(globalRoot, "axiom-docs"), "read") {
		t.Fatal("a member may not read the vault")
	}
}
