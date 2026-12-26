package lancestore

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/db/lancetable"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
)

func tables(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.lance"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		out = append(out, strings.TrimSuffix(filepath.Base(f), ".lance"))
	}
	return out
}

// The table of a server from before each embedding model had its own keeps
// its vectors; switching the model answers by keywords at once and never
// with another model's vectors, and the old table goes once all is embedded
// (forge 099-073).
func TestSwitchingTheEmbeddingModel(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dir := db.TenantDir(root, 1)
	gemini := lancetable.Model{Name: "gemini-embedding-001", Dimensions: 3}
	ada := lancetable.Model{Name: "text-embedding-ada-002", Dimensions: 6}
	other := lancetable.Model{Name: "Other/Model:6", Dimensions: 6}

	// An old server's: named chunks alone
	s, err := Open(ctx, dir, gemini)
	if err != nil {
		t.Fatal(err)
	}
	zebra := indexservice.Chunk{VolumeID: 1, Path: "v/zebra.md", Hash: "z", Text: "a zebra crossing", Vector: []float32{1, 0, 0}}
	lion := indexservice.Chunk{VolumeID: 1, Path: "v/lion.md", Hash: "l", Text: "a lion", Vector: []float32{0, 1, 0}}
	for _, c := range []indexservice.Chunk{zebra, lion} {
		if err := s.Replace(ctx, c.Path, []indexservice.Chunk{c}); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	if err := os.Rename(filepath.Join(dir, gemini.Table("chunks")+".lance"), filepath.Join(dir, "chunks.lance")); err != nil {
		t.Fatal(err)
	}

	current := gemini
	tenants := OpenTenants(root, func(context.Context) (lancetable.Model, error) { return current, nil })
	defer tenants.Close()
	now := func() indexservice.Store {
		t.Helper()
		s, err := tenants.For(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	keywords := func(text string) int {
		t.Helper()
		got, err := now().KeywordSearch(ctx, text, 5, indexservice.Filter{})
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	nearest := func(v ...float32) []string {
		t.Helper()
		got, err := now().VectorSearch(ctx, v, 5, indexservice.Filter{})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range got {
			out = append(out, m.Path)
		}
		return out
	}

	// Upgraded: the same vectors and index, copied to the model's name
	if got := nearest(1, 0, 0); len(got) != 2 || got[0] != zebra.Path || keywords("zebras") != 1 {
		t.Fatalf("after the upgrade: %v", got)
	}
	if got := tables(t, dir); !slices.Equal(got, []string{"chunks", "chunks_3_gemini-embedding-001"}) {
		t.Fatalf("tables %v", got)
	}

	// Another model, of another size
	current = ada
	if keywords("zebras") != 1 || keywords("lion") != 1 {
		t.Fatal("not found by keywords while nothing is embedded yet")
	}
	if got := nearest(1, 0, 0, 0, 0, 0); len(got) != 0 {
		t.Fatalf("another model's vectors: %v", got)
	}
	if got := nearest(1, 0, 0); len(got) != 0 {
		t.Fatalf("a query of the old model's: %v", got)
	}
	zebra.Vector = []float32{0, 0, 0, 0, 0, 1}
	if err := now().Replace(ctx, zebra.Path, []indexservice.Chunk{zebra}); err != nil {
		t.Fatal(err)
	}
	if got := nearest(0, 0, 0, 0, 0, 1); !slices.Equal(got, []string{zebra.Path}) || keywords("zebra") != 1 {
		t.Fatalf("embedded again: %v", got)
	}

	// One of the same size is still another table
	current = other
	if got := nearest(0, 0, 0, 0, 0, 1); len(got) != 0 || keywords("zebra") != 1 {
		t.Fatalf("another model of the same size: %v", got)
	}
	if got := tables(t, dir); len(got) != 4 || !slices.Contains(got, "chunks_6_other-model-6") {
		t.Fatalf("tables %v", got)
	}

	// Settling for a model no longer in use drops nothing
	if err := tenants.Settle(ctx, 1, ada.Name, ada.Dimensions); err != nil || len(tables(t, dir)) != 4 {
		t.Fatalf("settled for another model: %v, %v", tables(t, dir), err)
	}
	if err := tenants.Settle(ctx, 1, other.Name, other.Dimensions); err != nil {
		t.Fatal(err)
	}
	if got := tables(t, dir); !slices.Equal(got, []string{"chunks", "chunks_6_other-model-6"}) || keywords("zebra") != 1 {
		t.Fatalf("settled: %v", got)
	}
	// And back again, from the other model's table: the oldest one is only
	// for an older release
	current = gemini
	if keywords("zebra") != 1 || len(nearest(1, 0, 0)) != 0 {
		t.Fatal("back to the first model")
	}
}
