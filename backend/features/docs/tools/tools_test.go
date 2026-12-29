package docstools

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// library is a retrieval service over two Volumes: an SOP page in Volume
// 10, a plain note in 10 and another page in Volume 20. It keeps to the
// Volumes the arguments name, as the real library source does.
type library struct {
	retrievalservice.Service
	got retrievalservice.RetrieveArgs
}

func (l *library) Retrieve(args retrievalservice.RetrieveArgs) retrievalservice.RetrieveResponse {
	l.got = args
	all := []retrieval.Scored{
		{Segment: retrieval.Segment{SourceID: "library", Title: "SOP › Procedure", Location: retrieval.Location{VolumeID: 10, Path: "ops/pages/111.doc.json", StartLine: 3, EndLine: 9}}},
		{Segment: retrieval.Segment{SourceID: "library", Title: "notes", Location: retrieval.Location{VolumeID: 10, Path: "ops/notes.md"}}},
		{Segment: retrieval.Segment{SourceID: "library", Title: "Other", Location: retrieval.Location{VolumeID: 20, Path: "hr/pages/222.doc.json"}}},
	}
	var out []retrieval.Scored
	for _, s := range all {
		if (len(args.VolumeIDs) == 0 || slices.Contains(args.VolumeIDs, s.Location.VolumeID)) && slices.Contains(args.Sources, "library") {
			out = append(out, s)
		}
	}
	return retrievalservice.RetrieveResponse{Common: features.OK(), Segments: out}
}

func search(t *testing.T, ctx context.Context, lib *library, args map[string]any) tools.Result {
	t.Helper()
	reg := extensions.NewRegistry()
	Contribute(reg, func() Deps { return Deps{Retrieval: lib} })
	for _, tl := range tools.Tools.All(reg) {
		if tl.ID == SearchID {
			raw, _ := json.Marshal(args)
			res, err := tl.Run(tools.Call{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.LocalPrincipal()}, Name: SearchID, Args: raw})
			if err != nil {
				t.Fatal(err)
			}
			return res
		}
	}
	t.Fatal("no docs.search")
	return tools.Result{}
}

// An agent's docs.search finds the SOP in the Volume its run names and
// nothing else: the run's options narrow it, the model's arguments do not,
// and only pages come back (forge 35a-3).
func TestSearchKeepsToTheRun(t *testing.T) {
	lib := &library{}
	ctx := retrieval.WithOptions(context.Background(), retrieval.Options{VolumeIDs: []uint64{10}, Sources: []string{"library", "chronicle"}})
	res := search(t, ctx, lib, map[string]any{"query": "procedure"})
	if len(res.Segments) != 1 || res.Segments[0].Location.Path != "ops/pages/111.doc.json" {
		t.Fatalf("found %v", res.Segments)
	}
	pages, _ := res.Content["pages"].([]map[string]any)
	if len(pages) != 1 || pages[0]["page"] != "111" || pages[0]["volume"] != "10" {
		t.Errorf("pages %v", res.Content["pages"])
	}
	if !slices.Equal(lib.got.Sources, []string{"library"}) || !slices.Equal(lib.got.VolumeIDs, []uint64{10}) {
		t.Errorf("searched %v in %v", lib.got.Sources, lib.got.VolumeIDs)
	}
	// a run that searches no Volumes finds nothing
	ctx = retrieval.WithOptions(context.Background(), retrieval.Options{Sources: []string{"chronicle"}})
	if res := search(t, ctx, lib, map[string]any{"query": "procedure"}); len(res.Segments) != 0 {
		t.Errorf("a run without Libraries found %v", res.Segments)
	}
	// with no options, every Volume the caller may read, pages only
	if res := search(t, context.Background(), lib, map[string]any{"query": "procedure"}); len(res.Segments) != 2 {
		t.Errorf("without options found %d", len(res.Segments))
	}
}

func TestPageOf(t *testing.T) {
	for path, want := range map[string]string{"ops/pages/111.doc.json": "111", "a/b/pages/5.doc.json": "5", "ops/notes.md": "", "ops/pages/x.doc.json": "", "pages/7.doc.json": "7"} {
		got, _ := PageOf(path)
		if got != want {
			t.Errorf("PageOf(%q) = %q, want %q", path, got, want)
		}
	}
}
