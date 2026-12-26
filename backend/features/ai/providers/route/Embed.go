package route

import (
	"context"
	"net/http"
	"sync"

	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"github.com/SgtFlame/foundation/backend/features/ai/providers/openaicompat"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
)

// Choice is the embedding model the ai.embedding setting names, from the
// catalog (forge 64f-3); ok is false for the default's own model.
type Choice func(ctx context.Context) (model aisettings.Model, ok bool)

// Embed is an embedservice.Provider over providers by catalog ID: the
// model is Choice's, else Default's own. Every model is asked for
// Dimensions, the stores' size, unless the catalog gives it a size of its
// own. Each model's vectors are kept in tables of their own
// (db/lancetable), so the sizes may differ.
type Embed struct {
	Default    embedservice.Provider // gemini, with its own model
	By         map[string]embedservice.Provider
	Choice     Choice
	Dimensions int
}

// EmbedModel is the chosen model; the context is the background's, since
// the choice is the application's.
func (e Embed) EmbedModel() embedservice.ModelInfo {
	m, ok := e.chosen(context.Background())
	if !ok {
		info := e.Default.EmbedModel()
		if info.Provider == "" {
			info.Provider = aisettings.ProviderGemini
		}
		return info
	}
	info := embedservice.ModelInfo{Provider: m.Provider, Model: m.Model, Dimensions: e.Dimensions}
	if m.Dimensions > 0 {
		info.Dimensions = m.Dimensions
	}
	if p, err := e.pick(m.Provider); err == nil {
		info.MaxBatch = p.EmbedModel().MaxBatch
	}
	return info
}

func (e Embed) chosen(ctx context.Context) (aisettings.Model, bool) {
	if e.Choice == nil {
		return aisettings.Model{}, false
	}
	return e.Choice(ctx)
}

func (e Embed) pick(id string) (embedservice.Provider, error) {
	if id == "" || id == aisettings.ProviderGemini {
		return e.Default, nil
	}
	p, ok := e.By[id]
	if !ok || p == nil {
		return nil, providers.Errorf(http.StatusBadRequest, "there is no embedding provider %q", id)
	}
	return p, nil
}

// Embed sends the call to its provider, asking the stores' size of a model
// that makes any size.
func (e Embed) Embed(ctx context.Context, in embedservice.EmbedInput) (embedservice.EmbedOutput, error) {
	p, err := e.pick(in.Provider)
	if err != nil {
		return embedservice.EmbedOutput{}, err
	}
	if in.Dimensions == 0 && in.Provider != "" && in.Provider != aisettings.ProviderGemini {
		if m, ok := e.chosen(ctx); !ok || m.Dimensions == 0 || m.Model != in.Model {
			in.Dimensions = e.Dimensions
		}
	}
	return p.Embed(ctx, in)
}

// Embedders is the embedding router serve uses: gemini as the default and
// the three Chat Completions endpoints (Anthropic has no embeddings), each
// reading its address and key per call from settings and passed through
// wrap (usage.EmbedProvider, recording under its name).
func Embedders(gemini embedservice.Provider, settings Settings, choice Choice, dimensions int, wrap func(p embedservice.Provider, name string) embedservice.Provider) Embed {
	if wrap == nil {
		wrap = func(p embedservice.Provider, _ string) embedservice.Provider { return p }
	}
	compat := func(id string, flavor openaicompat.Flavor) embedservice.Provider {
		return wrap(openaicompat.New(id, flavor, openaicompat.WithEndpoint(func(ctx context.Context) openaicompat.Endpoint {
			ep := settings(ctx).Endpoint(id)
			return openaicompat.Endpoint{BaseURL: ep.BaseURL, APIKey: ep.APIKey, APIVersion: ep.APIVersion}
		})), id)
	}
	return Embed{
		Default:    wrap(gemini, aisettings.ProviderGemini),
		Choice:     choice,
		Dimensions: dimensions,
		By: map[string]embedservice.Provider{
			aisettings.ProviderOpenAI: compat(aisettings.ProviderOpenAI, openaicompat.OpenAI),
			aisettings.ProviderAzure:  compat(aisettings.ProviderAzure, openaicompat.Azure),
			aisettings.ProviderLocal:  compat(aisettings.ProviderLocal, openaicompat.Local),
		},
	}
}

// Chosen is the Choice serve uses: ai.embedding's model looked up in the
// catalog, both read with read (config.Read at the app scope). A name the
// catalog lacks, or a model of another kind, leaves the default. While the
// settings cannot be read the last choice stands: taking the default for a
// moment would have everything embedded again.
func Chosen(read func(ctx context.Context) (aisettings.Embedding, aisettings.Models, error)) Choice {
	var mu sync.Mutex
	var last aisettings.Model
	var chosen bool
	return func(ctx context.Context) (aisettings.Model, bool) {
		e, models, err := read(ctx)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			return last, chosen
		}
		last, chosen = models.ByID(e.Model)
		if !chosen || last.Kind != "embed" {
			last, chosen = aisettings.Model{}, false
		}
		return last, chosen
	}
}
