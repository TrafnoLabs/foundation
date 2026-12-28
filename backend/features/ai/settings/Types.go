package aisettings

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

// Providers is the ai.providers section.
type Providers struct {
	Gemini struct {
		APIKey string `json:"apiKey"`
	} `json:"gemini"`
	// The providers beside Gemini (forge 64f-1): Anthropic's Messages API,
	// and three Chat Completions endpoints: OpenAI's, an Azure OpenAI
	// resource and one the firm runs (vLLM, Ollama or any compatible server)
	Anthropic Endpoint `json:"anthropic"`
	OpenAI    Endpoint `json:"openai"`
	Azure     Endpoint `json:"azure"`
	Local     Endpoint `json:"local"`
}

// Endpoint is where one provider is called and with which key.
type Endpoint struct {
	APIKey  string `json:"apiKey"`
	BaseURL string `json:"baseURL"`
	// APIVersion is Azure OpenAI's api-version query parameter
	APIVersion string `json:"apiVersion"`
}

// Provider IDs, as a catalog model's Provider names them.
const (
	ProviderGemini    = "gemini"
	ProviderAnthropic = "anthropic"
	ProviderOpenAI    = "openai"
	ProviderAzure     = "azure"
	ProviderLocal     = "local"
)

// Endpoint is the settings of the provider with id; Gemini's has only its key.
func (p Providers) Endpoint(id string) Endpoint {
	switch id {
	case ProviderGemini:
		return Endpoint{APIKey: p.Gemini.APIKey}
	case ProviderAnthropic:
		return p.Anthropic
	case ProviderOpenAI:
		return p.OpenAI
	case ProviderAzure:
		return p.Azure
	case ProviderLocal:
		return p.Local
	}
	return Endpoint{}
}

// Models is the ai.models section: the model catalog.
type Models struct {
	Models []Model `json:"models"`
}

type Model struct {
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	Provider      string  `json:"provider"`
	Model         string  `json:"model"` // the provider's model ID
	Kind          string  `json:"kind"`  // chat, embed or image (an image bills as output tokens)
	ContextWindow int     `json:"contextWindow"`
	Pricing       Pricing `json:"pricing"`
	// Terms are where the model runs and what its vendor may do with what
	// it is sent (forge 64f-2), which the model policy reads
	Terms Terms `json:"terms"`
	// NoTools and NoJSONSchema: the model cannot call tools, or cannot be
	// held to a JSON Schema, so a call needing either is refused before
	// it is sent
	NoTools      bool `json:"noTools"`
	NoJSONSchema bool `json:"noJSONSchema"`
	// NoImages: the model reads text alone, so a call that shows it a
	// picture is refused before it is sent (forge 55f-2)
	NoImages bool `json:"noImages"`
	// Dimensions is the size of an embed model's vectors when it makes only
	// one size (most models a firm runs); 0 when it makes the size it is
	// asked (Gemini, OpenAI's text-embedding-3), which is the stores' size
	// (forge 64f-3)
	Dimensions int `json:"dimensions"`
}

// Terms are a model's terms of use as the firm reads them.
type Terms struct {
	RunsIn  string `json:"runsIn"`  // vendorCloud (the default), firmCloud or firmNetwork
	Retains bool   `json:"retains"` // the vendor keeps prompts, for any time
	Trains  bool   `json:"trains"`  // the vendor may train on prompts
	Region  string `json:"region"`  // where it runs, such as eu or us; empty is unknown
}

// Where a model runs, from the firm's view: in its vendor's cloud, in the
// firm's own cloud tenancy (Azure OpenAI in its subscription), or inside
// the firm's network.
const (
	RunsInVendorCloud = "vendorCloud"
	RunsInFirmCloud   = "firmCloud"
	RunsInFirmNetwork = "firmNetwork"
)

// runsInRank orders where a model runs, from least to most contained.
func runsInRank(where string) int {
	switch where {
	case RunsInFirmNetwork:
		return 2
	case RunsInFirmCloud:
		return 1
	}
	return 0
}

// Pricing is per million tokens in Currency. Thinking tokens bill as output.
type Pricing struct {
	Currency           string  `json:"currency"`
	InputPerMTok       float64 `json:"inputPerMTok"`
	CachedInputPerMTok float64 `json:"cachedInputPerMTok"`
	OutputPerMTok      float64 `json:"outputPerMTok"`
	EmbedPerMTok       float64 `json:"embedPerMTok"`
	Tiers              []Tier  `json:"tiers"`
	EffectiveFrom      string  `json:"effectiveFrom"`
	// SearchPer1K is the price of a thousand searches the model makes of its
	// own (Google Search, forge 67d); 0 is GoogleSearchPer1K
	SearchPer1K float64 `json:"searchPer1K"`
}

// Tier replaces the prices of prompts above AboveInputTokens.
type Tier struct {
	AboveInputTokens   int     `json:"aboveInputTokens"`
	InputPerMTok       float64 `json:"inputPerMTok"`
	CachedInputPerMTok float64 `json:"cachedInputPerMTok"`
	OutputPerMTok      float64 `json:"outputPerMTok"`
}

// Find is the catalog entry for a provider's model.
func (m Models) Find(provider, model string) (Model, bool) {
	i := slices.IndexFunc(m.Models, func(x Model) bool { return x.Provider == provider && x.Model == model })
	if i < 0 {
		return Model{}, false
	}
	return m.Models[i], true
}

// ByID is the catalog entry a level's ModelRef names.
func (m Models) ByID(id string) (Model, bool) {
	i := slices.IndexFunc(m.Models, func(x Model) bool { return x.ID == id })
	if i < 0 {
		return Model{}, false
	}
	return m.Models[i], true
}

// Tokens are what one call used. Input includes Cached, as providers count it.
type Tokens struct {
	Input, Cached, Output, Thinking, Embed int
	// Searches are those the model made of its own (forge 67d)
	Searches int
}

// GoogleSearchPer1K is Google's list price in USD of a thousand searches a
// Gemini 3 model makes, from ai.google.dev/gemini-api/docs/pricing, checked
// 2026-12-28. The 5,000 a month Google gives a project free are not known
// here, so they are counted at this price.
const GoogleSearchPer1K = 14

// Googles tells whether a provider's model may answer from Google Search: a
// chat model of Gemini 3 or later, which bills by the search (forge 67d).
func Googles(provider, model string) bool {
	if provider != "" && provider != ProviderGemini {
		return false
	}
	rest, ok := strings.CutPrefix(strings.TrimPrefix(model, "models/"), "gemini-")
	major, _, _ := strings.Cut(rest, "-")
	major, _, _ = strings.Cut(major, ".")
	n, err := strconv.Atoi(major)
	return ok && err == nil && n >= 3 && !strings.Contains(rest, "image")
}

// CostMicros is the cost of t in millionths of the currency. A price per
// million tokens is exactly the price per token in micro-units.
func (p Pricing) CostMicros(t Tokens) int64 {
	input, cached, output := p.InputPerMTok, p.CachedInputPerMTok, p.OutputPerMTok
	tier := -1
	for i, x := range p.Tiers {
		if t.Input > x.AboveInputTokens && (tier < 0 || x.AboveInputTokens > p.Tiers[tier].AboveInputTokens) {
			tier = i
		}
	}
	if tier >= 0 {
		x := p.Tiers[tier]
		input, cached, output = x.InputPerMTok, x.CachedInputPerMTok, x.OutputPerMTok
	}
	if cached == 0 {
		cached = input
	}
	cost := float64(t.Input-t.Cached)*input + float64(t.Cached)*cached +
		float64(t.Output+t.Thinking)*output + float64(t.Embed)*p.EmbedPerMTok
	if t.Searches > 0 {
		per := p.SearchPer1K
		if per == 0 {
			per = GoogleSearchPer1K
		}
		cost += float64(t.Searches) * per * 1000
	}
	return int64(math.Round(cost))
}

// Levels is the ai.chat.levels section.
type Levels struct {
	Levels []Level `json:"levels"`
}

type Level struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	Icon            string   `json:"icon"`
	ModelRef        string   `json:"modelRef"` // an ai.models ID
	Temperature     *float64 `json:"temperature"`
	MaxOutputTokens int      `json:"maxOutputTokens"`
	ThinkingBudget  *int     `json:"thinkingBudget"`
	Default         bool     `json:"default"`
}

// Stages is the ai.chat.stages section: the level of each internal call, by
// stage. A level that is not found falls back to the default level.
type Stages struct {
	Match   string `json:"match"`   // Chronicle's stage 1
	Memory  string `json:"memory"`  // Chronicle's memory update
	PreMode string `json:"premode"` // the chat's pre-mode, choosing each message's mode (forge 15f)
}

// Find is the level with id, or the default level when id is empty.
func (l Levels) Find(id string) (Level, bool) {
	i := slices.IndexFunc(l.Levels, func(x Level) bool { return (id == "" && x.Default) || (id != "" && x.ID == id) })
	if i < 0 {
		return Level{}, false
	}
	return l.Levels[i], true
}

// Embedding is the ai.embedding section (forge 64f-3): the catalog ID of
// the embedding model, empty for the server's default.
type Embedding struct {
	Model string `json:"model"`
}
