package lancestore

import (
	"context"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/db/lancetable"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
)

func TestStore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, dir, lancetable.Model{Name: "fake", Dimensions: 3})
	if err != nil {
		t.Fatal(err)
	}

	const bigID = uint64(1)<<62 + 1 // a TSID-sized ID survives
	err = s.Replace(ctx, "v/it's.md", []indexservice.Chunk{
		{VolumeID: bigID, Path: "v/it's.md", Ordinal: 0, Hash: "h0", Text: "x axis", Vector: []float32{1, 0, 0}},
		{VolumeID: bigID, Path: "v/it's.md", Ordinal: 1, Hash: "h1", Text: "y axis", Vector: []float32{0, 1, 0}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Replace(ctx, "w/b.md", []indexservice.Chunk{{VolumeID: 2, Path: "w/b.md", Hash: "h2", Text: "z", Vector: []float32{0.6, 0, 0.8}}}); err != nil {
		t.Fatal(err)
	}

	got, err := s.VectorSearch(ctx, []float32{0.9, 0.1, 0}, 2, indexservice.Filter{})
	if err != nil || len(got) != 2 || got[0].Ordinal != 0 || got[0].VolumeID != bigID || got[0].Text != "x axis" || got[0].Hash != "h0" || got[1].Path != "w/b.md" {
		t.Fatalf("search: %+v, %v", got, err)
	}
	got, _ = s.VectorSearch(ctx, []float32{1, 0, 0}, 5, indexservice.Filter{VolumeIDs: []uint64{2}})
	if len(got) != 1 || got[0].Path != "w/b.md" {
		t.Fatalf("filtered: %+v", got)
	}

	// BM25 with stemming: "zebras" finds "zebra"
	if err := s.Replace(ctx, "w/c.md", []indexservice.Chunk{
		{VolumeID: 2, Path: "w/c.md", Ordinal: 0, Hash: "h3", Text: "zebra zebra crossing", Vector: []float32{0, 0, 1}},
		{VolumeID: 2, Path: "w/c.md", Ordinal: 1, Hash: "h4", Text: "a lone zebra", Vector: []float32{0, 0, 1}},
	}); err != nil {
		t.Fatal(err)
	}
	got, err = s.KeywordSearch(ctx, "zebras", 5, indexservice.Filter{})
	if err != nil || len(got) != 2 || got[0].Ordinal != 0 || got[0].Path != "w/c.md" {
		t.Fatalf("keyword search: %+v, %v", got, err)
	}
	got, _ = s.KeywordSearch(ctx, "axis", 5, indexservice.Filter{VolumeIDs: []uint64{bigID}})
	if len(got) != 2 || got[0].VolumeID != bigID {
		t.Fatalf("filtered keyword search: %+v", got)
	}
	// A workspace's unchecked Volumes are left out (forge 16c), alone and with a list
	got, _ = s.VectorSearch(ctx, []float32{1, 0, 0}, 5, indexservice.Filter{ExceptVolumeIDs: []uint64{bigID}})
	if len(got) != 3 || got[0].VolumeID != 2 {
		t.Fatalf("excepted: %+v", got)
	}
	// But for files shared from them (forge 84a-1)
	got, err = s.VectorSearch(ctx, []float32{1, 0, 0}, 5, indexservice.Filter{ExceptVolumeIDs: []uint64{bigID, 2}, AlsoPaths: []string{"w/c.md", "nowhere/it's.md"}})
	if err != nil || len(got) == 0 || slices.ContainsFunc(got, func(m indexservice.Match) bool { return m.Path != "w/c.md" }) {
		t.Fatalf("shared from an excepted Library: %+v, %v", got, err)
	}
	got, _ = s.KeywordSearch(ctx, "zebra", 5, indexservice.Filter{VolumeIDs: []uint64{2}, ExceptVolumeIDs: []uint64{2}})
	if len(got) != 0 {
		t.Fatalf("listed and excepted: %+v", got)
	}
	// A file, or a folder, left out by its path (forge 170j-12), in both searches
	for _, c := range []struct {
		except []string
		want   int
	}{{[]string{"w/c.md"}, 2}, {[]string{"w/"}, 2}, {[]string{"v/it's.md", "w/c.md"}, 0}, {[]string{"v/", "w/c.md"}, 0}, {[]string{"w/c"}, 4}, {[]string{"c/"}, 4}} {
		n := 0
		for _, q := range []string{"zebra", "axis"} {
			got, err := s.KeywordSearch(ctx, q, 5, indexservice.Filter{ExceptPaths: c.except})
			if err != nil {
				t.Fatal(err)
			}
			n += len(got)
		}
		if n != c.want {
			t.Fatalf("keywords without %v: %d", c.except, n)
		}
	}
	got, err = s.VectorSearch(ctx, []float32{1, 0, 0}, 5, indexservice.Filter{ExceptPaths: []string{"v/", "w/b.md"}})
	if err != nil || len(got) != 2 || got[0].Path != "w/c.md" {
		t.Fatalf("vectors without v/ and w/b.md: %+v, %v", got, err)
	}
	if err := s.Delete(ctx, "w/c.md"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.KeywordSearch(ctx, "zebra", 5, indexservice.Filter{}); len(got) != 0 {
		t.Fatalf("deleted chunks found: %+v", got)
	}

	vectors, err := s.Vectors(ctx, "v/it's.md")
	if err != nil || len(vectors) != 2 || vectors["h1"][1] != 1 {
		t.Fatalf("vectors: %v, %v", vectors, err)
	}

	if err := s.Replace(ctx, "v/it's.md", nil); err != nil {
		t.Fatal(err)
	}
	if paths, _ := s.Paths(ctx); len(paths) != 1 || paths[0] != "w/b.md" {
		t.Fatalf("paths %v", paths)
	}
	s.Close()

	// Reopening keeps the data; another dimension is another
	// table, whose rows have no vectors yet (forge 099-073)
	s, err = Open(ctx, dir, lancetable.Model{Name: "fake", Dimensions: 3})
	if err != nil {
		t.Fatal(err)
	}
	if paths, _ := s.Paths(ctx); len(paths) != 1 {
		t.Fatalf("reopened paths %v", paths)
	}
	s.Close()
	s, err = Open(ctx, dir, lancetable.Model{Name: "fake", Dimensions: 4})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if paths, _ := s.Paths(ctx); len(paths) != 1 {
		t.Fatalf("paths after a dimension change %v", paths)
	}
}

// A chunk without a vector is found by keywords, never by vectors, and
// keeps no vector to reuse (forge 64f-3).
func TestKeywordOnlyChunks(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir(), lancetable.Model{Name: "fake", Dimensions: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Replace(ctx, "v/a.md", []indexservice.Chunk{
		{VolumeID: 1, Path: "v/a.md", Ordinal: 0, Hash: "h0", Text: "secret merger terms"},
		{VolumeID: 1, Path: "v/a.md", Ordinal: 1, Hash: "h1", Text: "public notes", Vector: []float32{1, 0, 0}},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.VectorSearch(ctx, []float32{0, 1, 0}, 5, indexservice.Filter{})
	if err != nil || len(got) != 1 || got[0].Hash != "h1" {
		t.Fatalf("vector search: %+v, %v", got, err)
	}
	got, _ = s.VectorSearch(ctx, []float32{0, 1, 0}, 5, indexservice.Filter{VolumeIDs: []uint64{1}})
	if len(got) != 1 {
		t.Fatalf("filtered vector search: %+v", got)
	}
	got, err = s.KeywordSearch(ctx, "merger", 5, indexservice.Filter{})
	if err != nil || len(got) != 1 || got[0].Hash != "h0" {
		t.Fatalf("keyword search: %+v, %v", got, err)
	}
	vectors, err := s.Vectors(ctx, "v/a.md")
	if err != nil || len(vectors) != 1 || vectors["h1"] == nil {
		t.Fatalf("vectors: %v, %v", vectors, err)
	}
}
