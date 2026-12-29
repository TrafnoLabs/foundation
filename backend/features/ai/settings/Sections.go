// Package aisettings declares the ai feature's settings sections
// (documentation/Configuration.md › First sections) and the Go types
// they decode into with config.Read.
package aisettings

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Section IDs.
const (
	ProvidersID = "ai.providers"
	ModelsID    = "ai.models"
	LevelsID    = "ai.chat.levels"
	StagesID    = "ai.chat.stages"
	EmbeddingID = "ai.embedding"
)

// The data classes as a schema's enum options, least sensitive first.
const classOptions = `[{"value": "public", "label": "Public"}, {"value": "internal", "label": "Internal"}, {"value": "confidential", "label": "Confidential"}, {"value": "mnpi", "label": "Material non-public (MNPI)"}]`

// Where a model runs, as a schema's enum options.
const runsInOptions = `[{"value": "vendorCloud", "label": "Vendor's cloud"}, {"value": "firmCloud", "label": "Firm's cloud tenancy"}, {"value": "firmNetwork", "label": "Firm's network"}]`

// Contribute registers the ai sections on config.Sections.
func Contribute(reg *extensions.Registry) {
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: ProvidersID, Order: 100, Source: "ai"},
		Title:       "Providers",
		Description: "Credentials for the AI providers. A key set for your tenant or for you is used for your calls instead of the server's. A key given by flag or environment variable wins over every stored one.",
		Category:    []string{"AI"},
		Scopes:      []string{"app", "tenant", "user"},
		Schema:      json.RawMessage(providersSchema),
		Defaults:    json.RawMessage(`{}`),
		Version:     1,
	})
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: ModelsID, Order: 110, Source: "ai"},
		Title:       "Models",
		Description: "The model catalog: every model the levels and the index may use, with its pricing. Cost is computed when a call is recorded, so editing a price never rewrites history.",
		Category:    []string{"AI"},
		Scopes:      []string{"app"},
		Schema:      json.RawMessage(modelsSchema),
		Defaults:    json.RawMessage(modelsDefaults),
		Version:     1,
	})
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: LevelsID, Order: 120, Source: "ai"},
		Title:       "Chat levels",
		Description: "The levels offered in the chat composer, each a model from the catalog with its generation settings.",
		Category:    []string{"AI", "Chat"},
		Scopes:      []string{"app", "tenant", "user"},
		Schema:      json.RawMessage(levelsSchema),
		Defaults:    json.RawMessage(levelsDefaults),
		Version:     1,
		Check:       checkLevels,
	})
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: StagesID, Order: 125, Source: "ai"},
		Title:       "Internal stages",
		Description: "The level each internal call uses, such as Chronicle's context matching and memory update, so the level chosen in the composer only affects the reply.",
		Category:    []string{"AI", "Chat"},
		Scopes:      []string{"app", "tenant", "user"},
		Schema:      json.RawMessage(stagesSchema),
		Defaults:    json.RawMessage(`{"match": "fast", "memory": "fast", "premode": "fast"}`),
		Version:     1,
	})
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: EmbeddingID, Order: 112, Source: "ai"},
		Title:       "Embedding model",
		Description: "The model that embeds the Libraries' chunks, Chronicle entries and searchable records, and every search query, from the catalog's embedding models of any provider with embeddings (Gemini, OpenAI, Azure OpenAI or the firm's server). Changing it embeds everything again in the background, while search answers by keywords. Empty is the server's default.",
		Category:    []string{"AI"},
		Scopes:      []string{"app"},
		Schema:      json.RawMessage(embeddingSchema),
		Defaults:    json.RawMessage(`{}`),
		Version:     1,
	})
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: PolicyID, Order: 115, Source: "ai"},
		Title:       "Model policy",
		Description: "Which models may read which data. Every Library has a data class; a chat round or run that has read a class may only call the models that class's rule allows, or is moved to the rule's fallback model. Empty allows every model.",
		Category:    []string{"AI"},
		Scopes:      []string{"app", "tenant"},
		Schema:      json.RawMessage(policySchema),
		Defaults:    json.RawMessage(`{}`),
		Version:     1,
	})
}

// checkLevels requires exactly one default level.
func checkLevels(value map[string]any) []config.FieldError {
	levels, _ := value["levels"].([]any)
	defaults := 0
	for _, l := range levels {
		if obj, ok := l.(map[string]any); ok && obj["default"] == true {
			defaults++
		}
	}
	if defaults != 1 {
		return []config.FieldError{{Path: "levels", Message: fmt.Sprintf("needs exactly one default level, not %d", defaults)}}
	}
	return nil
}

// endpoint is the schema of one HTTP provider's settings: its address is
// the tenant's or the server's to choose, never a user's, so a user cannot
// send the server's calls elsewhere.
func endpoint(title, about, keyAbout, urlAbout string, version bool) string {
	props := `"apiKey": {"type": "secret", "title": "API key", "sentTo": "baseURL", "description": "` + keyAbout + `"},
        "baseURL": {"type": "string", "title": "Base URL", "format": "url", "scopes": ["app", "tenant"], "description": "` + urlAbout + `"}`
	if version {
		props += `,
        "apiVersion": {"type": "string", "title": "API version", "scopes": ["app", "tenant"], "description": "The api-version query parameter, such as 2024-10-21; leave empty for the v1 API"}`
	}
	return `{
      "type": "object",
      "title": "` + title + `",
      "description": "` + about + `",
      "properties": {
        ` + props + `
      }
    }`
}

var embeddingSchema = `{
  "type": "object",
  "properties": {
    "model": {"type": "string", "title": "Model", "ref": "ai.models#models", "description": "A catalog model of kind Embedding; empty for the server's default (--embed-model)"}
  }
}`

var providersSchema = `{
  "type": "object",
  "properties": {
    "gemini": {
      "type": "object",
      "title": "Google Gemini",
      "properties": {
        "apiKey": {
          "type": "secret",
          "title": "API key",
          "description": "From Google AI Studio. --gemini-api-key or $GEMINI_API_KEY wins over this."
        }
      }
    },
    "anthropic": ` + endpoint("Anthropic", "Claude models through Anthropic's Messages API.",
	"From the Claude Console. $ANTHROPIC_API_KEY wins over this.",
	"Leave empty for https://api.anthropic.com; set it for a gateway that speaks the Messages API.", false) + `,
    "openai": ` + endpoint("OpenAI", "OpenAI's models through the Chat Completions API.",
	"From the OpenAI platform. $OPENAI_API_KEY wins over this.",
	"Leave empty for https://api.openai.com/v1.", false) + `,
    "azure": ` + endpoint("Azure OpenAI", "Models deployed in the firm's own Azure OpenAI resource; a catalog model's provider model is the deployment's name.",
	"The resource's key.",
	"Such as https://<resource>.openai.azure.com/openai/v1, or https://<resource>.openai.azure.com/openai/deployments/{model} with an API version.", true) + `,
    "local": ` + endpoint("Firm's server", "A server inside the firm's network speaking the Chat Completions API: vLLM, Ollama, LM Studio or any compatible server, which is how fine-tuned open models are used.",
	"Only if the server asks for one.",
	"Such as http://localhost:11434/v1 for Ollama or http://gpu-1:8000/v1 for vLLM.", false) + `
  }
}`

const price = `{"type": "number", "min": 0, "format": "currency", "unit": "per 1M tokens"}`

var modelsSchema = `{
  "type": "object",
  "properties": {
    "models": {
      "type": "array",
      "title": "Models",
      "key": "id",
      "items": {
        "type": "object",
        "required": ["id", "provider", "model", "kind"],
        "properties": {
          "id": {"type": "string", "title": "ID", "description": "The local name levels refer to", "pattern": "^[a-z0-9][a-z0-9.-]*$"},
          "title": {"type": "string", "title": "Title"},
          "provider": {"type": "enum", "title": "Provider", "options": [{"value": "gemini", "label": "Google Gemini"}, {"value": "anthropic", "label": "Anthropic"}, {"value": "openai", "label": "OpenAI"}, {"value": "azure", "label": "Azure OpenAI"}, {"value": "local", "label": "Firm's server"}]},
          "model": {"type": "string", "title": "Provider model", "description": "The provider's own model ID"},
          "kind": {"type": "enum", "title": "Kind", "options": [{"value": "chat", "label": "Chat"}, {"value": "embed", "label": "Embedding"}, {"value": "image", "label": "Image"}]},
          "contextWindow": {"type": "integer", "title": "Context window", "min": 0, "unit": "tokens"},
          "dimensions": {"type": "integer", "title": "Dimensions", "min": 0, "description": "An embedding model's vector size when it makes only one, as text-embedding-ada-002 (1536) and most models a firm runs do; leave 0 for a model that makes the size it is asked"},
          "terms": {
            "type": "object",
            "title": "Terms",
            "description": "Where the model runs and what its vendor may do with what it is sent, which the model policy reads",
            "properties": {
              "runsIn": {"type": "enum", "title": "Runs in", "options": ` + runsInOptions + `},
              "retains": {"type": "boolean", "title": "Vendor keeps prompts", "description": "For any time, such as for abuse monitoring"},
              "trains": {"type": "boolean", "title": "Vendor may train on prompts"},
              "region": {"type": "string", "title": "Region", "description": "Where it runs, such as eu or us"}
            }
          },
          "noTools": {"type": "boolean", "title": "Cannot call tools", "description": "A call with tools is refused for this model"},
          "noJSONSchema": {"type": "boolean", "title": "Cannot follow a JSON Schema", "description": "A call asking for JSON output is refused for this model"},
          "noImages": {"type": "boolean", "title": "Cannot look at pictures", "description": "A call that shows a picture, such as a photo of a receipt, is refused for this model"},
          "pricing": {
            "type": "object",
            "title": "Pricing",
            "properties": {
              "currency": {"type": "enum", "title": "Currency", "options": [{"value": "USD", "label": "US dollar"}]},
              "inputPerMTok": ` + titled(price, "Input") + `,
              "cachedInputPerMTok": ` + titled(price, "Cached input") + `,
              "outputPerMTok": ` + titled(price, "Output (and thinking)") + `,
              "embedPerMTok": ` + titled(price, "Embedding") + `,
              "searchPer1K": {"type": "number", "title": "Google searches", "min": 0, "description": "The price of a thousand searches the model makes for answers from Google; 0 uses Google's list price of $14"},
              "tiers": {
                "type": "array",
                "title": "Long-prompt tiers",
                "description": "Prices for prompts above a size, such as Gemini Pro's above 200k tokens",
                "key": "aboveInputTokens",
                "items": {
                  "type": "object",
                  "required": ["aboveInputTokens"],
                  "properties": {
                    "aboveInputTokens": {"type": "integer", "title": "Above input tokens", "min": 0},
                    "inputPerMTok": ` + titled(price, "Input") + `,
                    "cachedInputPerMTok": ` + titled(price, "Cached input") + `,
                    "outputPerMTok": ` + titled(price, "Output") + `
                  }
                }
              },
              "effectiveFrom": {"type": "string", "title": "Effective from", "pattern": "^(\\d{4}-\\d{2}-\\d{2})?$", "description": "YYYY-MM-DD"}
            }
          }
        }
      }
    }
  }
}`

// Paid-tier text prices in USD from ai.google.dev/gemini-api/docs/pricing,
// checked 2026-10-22; Claude's from Anthropic's model table of 2026-11-03
// (forge 64f-1; cache writes are priced as input). Every default model
// runs in its vendor's cloud, whose paid APIs keep prompts for a while for
// abuse monitoring and train on none (forge 64f-2).
const modelsDefaults = `{
  "models": [
    {"id": "gemini-3.5-flash-lite", "title": "Gemini 3.5 Flash-Lite", "provider": "gemini", "model": "gemini-3.5-flash-lite", "kind": "chat", "terms": {"runsIn": "vendorCloud", "retains": true}, "contextWindow": 1048576,
     "pricing": {"currency": "USD", "inputPerMTok": 0.10, "cachedInputPerMTok": 0.01, "outputPerMTok": 0.40}},
    {"id": "gemini-3.8-flash", "title": "Gemini 3.8 Flash", "provider": "gemini", "model": "gemini-3.8-flash", "kind": "chat", "terms": {"runsIn": "vendorCloud", "retains": true}, "contextWindow": 1048576,
     "pricing": {"currency": "USD", "inputPerMTok": 0.30, "cachedInputPerMTok": 0.03, "outputPerMTok": 2.50}},
    {"id": "gemini-2.5-pro", "title": "Gemini 2.5 Pro", "provider": "gemini", "model": "gemini-2.5-pro", "kind": "chat", "terms": {"runsIn": "vendorCloud", "retains": true}, "contextWindow": 1048576,
     "pricing": {"currency": "USD", "inputPerMTok": 1.25, "cachedInputPerMTok": 0.125, "outputPerMTok": 10.00,
       "tiers": [{"aboveInputTokens": 200000, "inputPerMTok": 2.50, "cachedInputPerMTok": 0.25, "outputPerMTok": 15.00}]}},
    {"id": "gemini-embedding-001", "title": "Gemini Embedding", "provider": "gemini", "model": "gemini-embedding-001", "kind": "embed", "terms": {"runsIn": "vendorCloud", "retains": true}, "contextWindow": 2048,
     "pricing": {"currency": "USD", "embedPerMTok": 0.15}},
    {"id": "gemini-2.5-flash-image", "title": "Gemini 2.5 Flash Image", "provider": "gemini", "model": "gemini-2.5-flash-image", "kind": "image", "terms": {"runsIn": "vendorCloud", "retains": true}, "contextWindow": 32768,
     "pricing": {"currency": "USD", "inputPerMTok": 0.30, "outputPerMTok": 30.00}},
    {"id": "claude-haiku-5.5", "title": "Claude Haiku 5.5", "provider": "anthropic", "model": "claude-haiku-5-5", "kind": "chat", "terms": {"runsIn": "vendorCloud", "retains": true}, "contextWindow": 1000000,
     "pricing": {"currency": "USD", "inputPerMTok": 0.10, "cachedInputPerMTok": 0.01, "outputPerMTok": 0.50,
       "tiers": [{"aboveInputTokens": 100000, "inputPerMTok": 0.50, "cachedInputPerMTok": 0.05, "outputPerMTok": 2.50}]}},
    {"id": "claude-sonnet-5.5", "title": "Claude Sonnet 5.5", "provider": "anthropic", "model": "claude-sonnet-5-5", "kind": "chat", "terms": {"runsIn": "vendorCloud", "retains": true}, "contextWindow": 1000000,
     "pricing": {"currency": "USD", "inputPerMTok": 2.00, "cachedInputPerMTok": 0.10, "outputPerMTok": 10.00}},
    {"id": "claude-opus-5.5", "title": "Claude Opus 5.5", "provider": "anthropic", "model": "claude-opus-5-5", "kind": "chat", "terms": {"runsIn": "vendorCloud", "retains": true}, "contextWindow": 1000000,
     "pricing": {"currency": "USD", "inputPerMTok": 4.00, "cachedInputPerMTok": 0.20, "outputPerMTok": 20.00}}
  ]
}`

var policySchema = `{
  "type": "object",
  "properties": {
    "allowedModels": {
      "type": "array",
      "title": "Allowed models",
      "description": "The models any call may use; empty allows every model in the catalog",
      "items": {"type": "string", "ref": "ai.models#models"}
    },
    "rules": {
      "type": "array",
      "title": "Rules by data class",
      "description": "What a call that has read data of a class may reach. A call is checked against the rule of every class it has read.",
      "key": "class",
      "items": {
        "type": "object",
        "required": ["class"],
        "properties": {
          "class": {"type": "enum", "title": "Data class", "options": ` + classOptions + `},
          "models": {"type": "array", "title": "Only these models", "description": "Empty allows any model meeting the terms below", "items": {"type": "string", "ref": "ai.models#models"}},
          "runsIn": {"type": "enum", "title": "Runs at least in", "options": ` + runsInOptions + `, "description": "Firm's network allows only models inside it; firm's cloud also allows the firm's cloud tenancy"},
          "noRetention": {"type": "boolean", "title": "Vendor keeps nothing"},
          "noTraining": {"type": "boolean", "title": "Vendor trains on nothing"},
          "fallback": {"type": "string", "title": "Fallback model", "ref": "ai.models#models", "description": "Where a refused call goes instead; empty refuses it"},
          "webSearch": {"type": "boolean", "title": "May search the web", "description": "Lets work that has read this class search the web, whose words leave the tenant. Public and internal data need no permission"}
        }
      }
    }
  }
}`

const levelsSchema = `{
  "type": "object",
  "properties": {
    "levels": {
      "type": "array",
      "title": "Levels",
      "key": "id",
      "min": 1,
      "items": {
        "type": "object",
        "required": ["id", "label", "modelRef"],
        "properties": {
          "id": {"type": "string", "title": "ID", "pattern": "^[a-z0-9][a-z0-9-]*$"},
          "label": {"type": "string", "title": "Label"},
          "icon": {"type": "string", "title": "Icon", "description": "An emoji shown on the level's button"},
          "modelRef": {"type": "string", "title": "Model", "ref": "ai.models#models"},
          "temperature": {"type": "number", "title": "Temperature", "min": 0, "max": 2, "step": 0.1},
          "maxOutputTokens": {"type": "integer", "title": "Max output tokens", "min": 1, "unit": "tokens"},
          "thinkingBudget": {"type": "integer", "title": "Thinking budget", "min": -1, "unit": "tokens", "description": "-1 lets the model decide; 0 turns thinking off where the model allows"},
          "default": {"type": "boolean", "title": "Default level"}
        }
      }
    }
  }
}`

const levelsDefaults = `{
  "levels": [
    {"id": "fast", "label": "Fast", "icon": "⚡", "modelRef": "gemini-3.5-flash-lite", "temperature": 1, "maxOutputTokens": 8192, "thinkingBudget": 0, "default": false},
    {"id": "standard", "label": "Standard", "icon": "💡", "modelRef": "gemini-3.8-flash", "temperature": 1, "maxOutputTokens": 16384, "thinkingBudget": -1, "default": true},
    {"id": "deep", "label": "Deep", "icon": "🧪", "modelRef": "gemini-2.5-pro", "temperature": 1, "maxOutputTokens": 32768, "thinkingBudget": -1, "default": false}
  ]
}`

const stagesSchema = `{
  "type": "object",
  "properties": {
    "match": {"type": "string", "title": "Context matching", "ref": "ai.chat.levels#levels", "description": "Chronicle's stage 1: which memory entries a message needs"},
    "memory": {"type": "string", "title": "Memory update", "ref": "ai.chat.levels#levels", "description": "Updates Chronicle entries and proposes new ones after each reply"},
    "premode": {"type": "string", "title": "Choosing the mode", "ref": "ai.chat.levels#levels", "description": "The chat's pre-mode: whether a message needs another chat mode"}
  }
}`

// titled adds a title to a schema written as a JSON object.
func titled(schema, title string) string {
	return `{"title": "` + title + `", ` + schema[1:]
}
