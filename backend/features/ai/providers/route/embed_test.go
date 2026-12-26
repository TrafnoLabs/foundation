package route

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/providers/openaicompat/compattest"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	embedimpl "github.com/SgtFlame/foundation/backend/features/ai/services/embedservice/impl"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
)

// fixedEmbedder stands in for Gemini: its own model, vectors of 4.
type fixedEmbedder struct{ calls int }

func (f *fixedEmbedder) EmbedModel() embedservice.ModelInfo {
	return embedservice.ModelInfo{Model: "gemini-embedding-001", Dimensions: 4, MaxBatch: 100}
}

func (f *fixedEmbedder) Embed(_ context.Context, in embedservice.EmbedInput) (embedservice.EmbedOutput, error) {
	f.calls++
	out := embedservice.EmbedOutput{}
	for range in.Texts {
		out.Vectors = append(out.Vectors, []float32{1, 0, 0, 0})
	}
	return out, nil
}

// The embedding model is ai.embedding's from the catalog, sent to its
// provider and asked for the stores' size; the policy applies to it as to
// the default (forge 64f-3).
func TestEmbeddingModelFollowsTheSetting(t *testing.T) {
	local := compattest.New()
	defer local.Close()
	local.NoKey = true
	gem := &fixedEmbedder{}
	cfg := sections{
		aisettings.ModelsID: `{"models": [
			{"id": "gemini-embedding-001", "provider": "gemini", "model": "gemini-embedding-001", "kind": "embed"},
			{"id": "nomic", "provider": "local", "model": "nomic-embed-text", "kind": "embed", "terms": {"runsIn": "firmNetwork"}},
			{"id": "bge", "provider": "local", "model": "bge-m3", "kind": "embed", "dimensions": 1024, "terms": {"runsIn": "firmNetwork"}},
			{"id": "llama", "provider": "local", "model": "llama3.3", "kind": "chat"}]}`,
		aisettings.EmbeddingID: `{}`,
		aisettings.PolicyID:    `{"rules": [{"class": "mnpi", "runsIn": "firmNetwork"}]}`,
	}
	settings := func(context.Context) aisettings.Providers {
		var p aisettings.Providers
		p.Local.BaseURL = local.URL + "/v1"
		return p
	}
	router := Embedders(gem, settings, Chosen(func(ctx context.Context) (aisettings.Embedding, aisettings.Models, error) {
		args := features.BackgroundArgs(ctx)
		e, err := config.Read[aisettings.Embedding](cfg, args, aisettings.EmbeddingID)
		if err != nil {
			return e, aisettings.Models{}, err
		}
		m, err := config.Read[aisettings.Models](cfg, args, aisettings.ModelsID)
		return e, m, err
	}), 4, nil)
	svc := embedimpl.New(embedimpl.WithProvider(router), embedimpl.WithConfig(cfg, aisettings.ProviderGemini))
	embed := func(class dataclass.Class) embedservice.EmbedResponse {
		args := features.BackgroundArgs(context.Background())
		args.Meta.Classes = dataclass.Of(class)
		return svc.Embed(embedservice.EmbedArgs{ServiceArgs: args, Texts: []string{"one", "three"}})
	}

	// The default: Gemini's own model, which the policy keeps mnpi from
	if resp := embed(dataclass.Internal); resp.Common.Code != http.StatusOK || resp.Model != "gemini-embedding-001" || gem.calls != 1 {
		t.Fatalf("default: %+v, %d calls", resp.Common, gem.calls)
	}
	if resp := embed(dataclass.MNPI); resp.Common.Code != http.StatusForbidden || resp.Common.ErrorCode != "model_not_allowed" {
		t.Fatalf("mnpi on gemini: %+v", resp.Common)
	}

	// The firm's server's model, asked for the stores' size
	cfg[aisettings.EmbeddingID] = `{"model": "nomic"}`
	if info := router.EmbedModel(); info.Provider != "local" || info.Model != "nomic-embed-text" || info.Dimensions != 4 {
		t.Fatalf("info %+v", info)
	}
	resp := embed(dataclass.MNPI)
	if resp.Common.Code != http.StatusOK || resp.Model != "nomic-embed-text" || len(resp.Vectors) != 2 || len(resp.Vectors[0]) != 4 {
		t.Fatalf("nomic: %+v", resp)
	}
	_, body := local.Last()
	var sent struct {
		Model      string `json:"model"`
		Dimensions int    `json:"dimensions"`
	}
	_ = json.Unmarshal(body, &sent)
	if sent.Model != "nomic-embed-text" || sent.Dimensions != 4 {
		t.Fatalf("sent %s", body)
	}

	// A model of one size is not asked a size, and says its own
	cfg[aisettings.EmbeddingID] = `{"model": "bge"}`
	if info := router.EmbedModel(); info.Dimensions != 1024 {
		t.Fatalf("bge %+v", info)
	}
	embed(dataclass.Internal)
	_, body = local.Last()
	sent.Dimensions = 0
	_ = json.Unmarshal(body, &sent)
	if sent.Model != "bge-m3" || sent.Dimensions != 0 {
		t.Fatalf("sent %s", body)
	}

	// A chat model, or a name the catalog lacks, leaves the default
	for _, name := range []string{"llama", "nope"} {
		cfg[aisettings.EmbeddingID] = `{"model": "` + name + `"}`
		if info := router.EmbedModel(); info.Model != "gemini-embedding-001" || info.Provider != "gemini" {
			t.Fatalf("%s: %+v", name, info)
		}
	}
}

// Settings that cannot be read for a moment do not switch the model, which
// would have everything embedded again (forge 099-073).
func TestChosenKeepsTheLastChoice(t *testing.T) {
	var down error
	e := aisettings.Embedding{Model: "ada"}
	choice := Chosen(func(context.Context) (aisettings.Embedding, aisettings.Models, error) {
		return e, aisettings.Models{Models: []aisettings.Model{{ID: "ada", Model: "text-embedding-ada-002", Kind: "embed", Dimensions: 1536}}}, down
	})
	ctx := context.Background()
	if m, ok := choice(ctx); !ok || m.Dimensions != 1536 {
		t.Fatalf("chose %+v, %v", m, ok)
	}
	down = errors.New("the database is busy")
	if m, ok := choice(ctx); !ok || m.ID != "ada" {
		t.Fatalf("while down: %+v, %v", m, ok)
	}
	down, e.Model = nil, ""
	if m, ok := choice(ctx); ok {
		t.Fatalf("the default: %+v", m)
	}
}
