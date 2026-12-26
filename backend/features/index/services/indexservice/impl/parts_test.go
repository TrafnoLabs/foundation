package impl

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
)

func until(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen", what)
		}
	}
}

// Reindex embeds the Volumes and the other parts again, says how far each
// is, tries a part that failed again for what is missing, and only then has
// the other models' chunks dropped (forge 099-073).
func TestReindexEverything(t *testing.T) {
	var mu sync.Mutex
	var forced []bool
	var settled []string
	broken := errors.New("the model is busy")
	got := func() []bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(forced)
	}
	f := newFixture(t, WithSettle(func(_ context.Context, tenant uint64, model string, dimensions int) error {
		mu.Lock()
		defer mu.Unlock()
		if tenant != 1 || dimensions != len(fakeWords) {
			t.Errorf("settled tenant %d at %d dimensions", tenant, dimensions)
		}
		settled = append(settled, model)
		return nil
	}), WithPart(indexservice.PartRecords, func(_ context.Context, force bool) error {
		mu.Lock()
		defer mu.Unlock()
		forced = append(forced, force)
		if len(forced) == 1 {
			return broken
		}
		return nil
	}))
	f.svc.parts[0].again = 300 * time.Millisecond
	f.write(t, "vol/fruit.md", fruitDoc)
	f.index(t, "vol", "fruit")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.svc.start(ctx)

	background := features.BackgroundArgs(ctx)
	status := func() map[string]indexservice.PartStatus {
		resp := f.svc.Status(indexservice.StatusArgs{ServiceArgs: background})
		if resp.Common.Code != http.StatusOK || resp.Model != "fake-1" || resp.Dimensions != len(fakeWords) {
			t.Fatalf("status %+v", resp)
		}
		out := map[string]indexservice.PartStatus{}
		for _, p := range resp.Parts {
			out[p.ID] = p
		}
		return out
	}
	if s := status(); s[indexservice.PartVolumes].Running || s[indexservice.PartRecords].Running {
		t.Fatalf("before: %+v", s)
	}
	before := f.embedder.count()
	if resp := f.svc.Reindex(indexservice.ReindexArgs{ServiceArgs: background, Force: true}); resp.Queued != 1 {
		t.Fatalf("reindex: %+v", resp)
	}
	until(t, "the failure showing", func() bool { return status()[indexservice.PartRecords].Problem == broken.Error() })
	until(t, "trying again", func() bool { return slices.Equal(got(), []bool{true, false}) })
	until(t, "the end", func() bool {
		s := status()
		return !s[indexservice.PartVolumes].Running && !s[indexservice.PartRecords].Running && s[indexservice.PartRecords].Problem == ""
	})
	if n := f.embedder.count() - before; n != 3 {
		t.Fatalf("%d chunks embedded again, not 3", n)
	}
	until(t, "settling", func() bool { mu.Lock(); defer mu.Unlock(); return slices.Equal(settled, []string{"fake-1"}) })

	// Files that cannot be embedded are named as a problem, and found by keywords
	f.embedder.mu.Lock()
	f.embedder.fail = &features.ServiceResponse{Code: http.StatusBadRequest, Message: "no such deployment"}
	f.embedder.mu.Unlock()
	f.svc.Reindex(indexservice.ReindexArgs{ServiceArgs: background, Force: true})
	until(t, "the files' problem", func() bool {
		return status()[indexservice.PartVolumes].Problem == "1 file is not embedded: no such deployment"
	})
	if ks, _ := f.store.KeywordSearch(ctx, "cherry", 5, indexservice.Filter{}); len(ks) == 0 {
		t.Fatal("not found by keywords")
	}
}

// Reindexing costs the application's money: only who may change its settings
// may, or see how it goes. (Before a policy is installed, only anonymous
// principals are refused.)
func TestReindexNeedsSettings(t *testing.T) {
	f := newFixture(t)
	args := features.ServiceArgs{Ctx: context.Background(), Principal: features.AnonymousPrincipal()}
	if resp := f.svc.Reindex(indexservice.ReindexArgs{ServiceArgs: args}); resp.Common.Code != http.StatusForbidden {
		t.Fatalf("reindex: %+v", resp.Common)
	}
	if resp := f.svc.Status(indexservice.StatusArgs{ServiceArgs: args}); resp.Common.Code != http.StatusForbidden {
		t.Fatalf("status: %+v", resp.Common)
	}
}
