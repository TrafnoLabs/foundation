// Package conversationsettings declares the chat sections
// (documentation/ChatCompletion.md) and the Go types they decode into
// with config.Read.
package conversationsettings

import (
	"encoding/json"
	"time"

	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// ID is the chat section's ID.
const ID = "chat"

// Chat is the chat section.
type Chat struct {
	SystemPrompt  string  `json:"systemPrompt"`
	HistoryRounds int     `json:"historyRounds"` // the window: earlier rounds sent with a message; 0 sends them all
	TitleLevel    string  `json:"titleLevel"`    // the level that names conversations; the default level when unknown
	PreMode       PreMode `json:"preMode"`       // the pre-mode run before each round (forge 15f)
}

// PreMode is the chat section's preMode (forge 15f): the graph run before
// each round that keeps the conversation's mode, switches it, or asks.
// Unset fields take the defaults.
type PreMode struct {
	Enabled   *bool   `json:"enabled,omitempty"`
	Graph     string  `json:"graph,omitempty"`     // a chat.premode graph; chatPreMode when empty
	Threshold float64 `json:"threshold,omitempty"` // the confidence a switch needs; 0.8 when 0
	AskFirst  *bool   `json:"askFirst,omitempty"`  // the conversation's first switch always asks
	BudgetMs  int     `json:"budgetMs,omitempty"`  // how long the round waits for it; 3000 when 0 (question 16)
}

// PreModeGraph is the built-in pre-mode graph's id.
const PreModeGraph = "chatPreMode"

func (p PreMode) On() bool      { return p.Enabled == nil || *p.Enabled }
func (p PreMode) Asks1st() bool { return p.AskFirst == nil || *p.AskFirst }
func (p PreMode) GraphID() string {
	if p.Graph == "" {
		return PreModeGraph
	}
	return p.Graph
}
func (p PreMode) Bar() float64 {
	if p.Threshold <= 0 {
		return 0.8
	}
	return p.Threshold
}
func (p PreMode) Budget() time.Duration {
	if p.BudgetMs <= 0 {
		return 3 * time.Second
	}
	return time.Duration(p.BudgetMs) * time.Millisecond
}

// ModesID is the chat.modes section's ID (forge 06i).
const ModesID = "chat.modes"

// Modes is the chat.modes section: the modes offered in the composer.
type Modes struct {
	Modes []Mode `json:"modes"`
}

// Mode is one mode of the chat.modes section.
type Mode struct {
	ID       string              `json:"id"`
	Label    string              `json:"label"`
	Icon     string              `json:"icon,omitempty"`
	GraphRef string              `json:"graphRef"` // the mode graph's id
	Default  bool                `json:"default,omitempty"`
	Focus    *conversation.Focus `json:"focus,omitempty"`
	Purpose  string              `json:"purpose,omitempty"` // what it is for, which the pre-mode chooses by (forge 15f)
	// MakesModes marks the mode that makes new modes: the menu's New mode…
	// and /mode new switch to it (forge 15h)
	MakesModes bool `json:"makesModes,omitempty"`
	// Needs is an action on the tenant without which the mode is not there
	// (forge 72f-1); it hides the mode, and its tools do their own checks
	Needs string `json:"needs,omitempty"`
	// Made modes (forge 15h) are read, never stored in the settings: whose
	// it is and whether it is shared with the tenant
	Made   bool `json:"made,omitempty"`
	Mine   bool `json:"mine,omitempty"`
	Shared bool `json:"shared,omitempty"`
}

// Find is the mode with the given ID; ok is false when there is none.
func (m Modes) Find(id string) (Mode, bool) {
	for _, mode := range m.Modes {
		if mode.ID == id {
			return mode, true
		}
	}
	return Mode{}, false
}

// Default is the mode of a new conversation away from every focus: the
// first marked default, else the first without a focus, else the first.
func (m Modes) Default() (Mode, bool) {
	for _, mode := range m.Modes {
		if mode.Default {
			return mode, true
		}
	}
	for _, mode := range m.Modes {
		if mode.Focus == nil {
			return mode, true
		}
	}
	if len(m.Modes) > 0 {
		return m.Modes[0], true
	}
	return Mode{}, false
}

// Contribute registers the chat section, the chat.modes section from the
// chat.mode contributions, and a defaults section for every
// chat.contextProvider, so it must run after the providers and modes have
// registered.
func Contribute(reg *extensions.Registry) {
	conversation.ContextProviders.Register(reg, conversation.ContextProvider{
		Descriptor: extensions.Descriptor{ID: conversation.DebugID, Order: 900, Source: "conversation"},
		Title:      "Debug",
		Schema:     json.RawMessage(`{"type": "object", "properties": {"enabled": {"type": "boolean", "title": "Debug", "description": "Log every AI call of a round in detail on the server: the level, model and settings sent, the shape of the request, and the provider's full error. Prompts and replies are not logged."}}}`),
		Defaults:   json.RawMessage(`{"enabled": false}`),
	})
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: ID, Order: 130, Source: "conversation"},
		Title:       "Chat",
		Description: "How AI Assistant › Chat talks to the model: its instructions, how much of the conversation it sends, and the level that names conversations.",
		Category:    []string{"AI", "Chat"},
		Scopes:      []string{"app", "tenant", "user"},
		Schema:      json.RawMessage(chatSchema),
		Defaults:    json.RawMessage(chatDefaults),
		Version:     1,
	})
	contributeYou(reg)
	var modes Modes
	for _, m := range conversation.Modes.All(reg) {
		modes.Modes = append(modes.Modes, Mode{ID: m.ID, Label: m.Label, Icon: m.Icon, GraphRef: m.GraphRef, Default: m.Default, Focus: m.Focus, Purpose: m.Purpose, MakesModes: m.MakesModes, Needs: m.Needs})
	}
	if modes.Modes == nil {
		modes.Modes = []Mode{}
	}
	modeDefaults, _ := json.Marshal(modes)
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: ModesID, Order: 131, Source: "conversation"},
		Title:       "Chat modes",
		Description: "The modes offered beside the level in the chat's composer. Each runs a published mode graph for every round, which gathers the round's context, builds its prompt and tools and streams the reply; edit the graphs in the Cognition editor.",
		Category:    []string{"AI", "Chat"},
		Scopes:      []string{"app", "tenant", "user"},
		Schema:      json.RawMessage(modesSchema),
		Defaults:    modeDefaults,
		Version:     2,
		Migrate:     migrateModes,
	})
	for i, p := range conversation.ContextProviders.All(reg) {
		config.Sections.Register(reg, config.Section{
			Descriptor:  extensions.Descriptor{ID: conversation.DefaultsSection(p.ID), Order: 140 + i, Source: p.Source},
			Title:       p.Title,
			Description: "The default for new conversations. Each conversation keeps its own, set in the chat's ⚙ settings.",
			Category:    []string{"AI", "Chat", "Context"},
			Scopes:      []string{"app", "tenant", "user"},
			Schema:      p.Schema,
			Defaults:    p.Defaults,
			Version:     1,
		})
	}
}

// migrateModes brings stored modes up to date. Version 2 calls the default
// mode Default, which was Personal: a changed list is stored whole, so it
// holds the old label. A label someone chose themselves is kept.
func migrateModes(old map[string]any, from int) (map[string]any, error) {
	if from >= 2 {
		return old, nil
	}
	modes, _ := old["modes"].([]any)
	for _, m := range modes {
		if mode, ok := m.(map[string]any); ok && mode["id"] == "personal" && mode["label"] == "Personal" {
			mode["label"] = "Default"
		}
	}
	return old, nil
}

const chatSchema = `{
  "type": "object",
  "properties": {
    "systemPrompt": {"type": "string", "title": "System prompt", "format": "multiline", "description": "The instructions every chat round starts with. Context, such as the workspace, is added after them."},
    "historyRounds": {"type": "integer", "title": "Window", "unit": "rounds", "min": 0, "max": 1000, "description": "How many earlier rounds of the conversation are sent with each message, and seen by Chronicle's context matching; 0 sends them all. Older rounds are remembered through Chronicle entries."},
    "titleLevel": {"type": "string", "title": "Title level", "ref": "ai.chat.levels#levels", "description": "The level that writes each conversation's title after its first round"},
    "preMode": {"type": "object", "title": "Choosing the mode", "description": "Before each round, a quick check whether the message needs another of the modes offered: it keeps the mode, switches (which you can undo), or asks you", "properties": {
      "enabled": {"type": "boolean", "title": "Suggest the mode", "description": "Check each message for the mode it needs. It is skipped when you chose the mode for the message yourself, or only one mode is offered"},
      "graph": {"type": "string", "title": "Graph", "description": "The pre-mode graph (kind chat.premode) that decides; edit chatPreMode in the Cognition editor"},
      "threshold": {"type": "number", "title": "Confidence to switch", "min": 0, "max": 1, "description": "How sure it must be to switch without asking; below this it asks"},
      "askFirst": {"type": "boolean", "title": "Ask before the first switch", "description": "The first switch in a conversation always asks"},
      "budgetMs": {"type": "integer", "title": "Time allowed", "unit": "ms", "min": 200, "max": 30000, "description": "How long a round waits for the check before it goes on in the current mode"}
    }}
  }
}`

const modesSchema = `{
  "type": "object",
  "properties": {
    "modes": {"type": "array", "title": "Modes", "items": {"type": "object", "properties": {
      "id": {"type": "string", "title": "ID", "description": "Stored on each conversation and round"},
      "label": {"type": "string", "title": "Label"},
      "icon": {"type": "string", "title": "Icon", "description": "An emoji shown before the label"},
      "graphRef": {"type": "string", "title": "Graph", "description": "The mode graph each round runs"},
      "default": {"type": "boolean", "title": "Default", "description": "The mode of a new conversation away from every focus"},
      "makesModes": {"type": "boolean", "title": "Makes modes", "description": "The mode that makes new modes: New mode… in the mode menu and /mode new switch to it"},
      "needs": {"type": "string", "title": "Needs", "description": "A permission on the tenant, such as infra.read, without which the mode is not offered to a person"},
      "purpose": {"type": "string", "title": "Purpose", "format": "multiline", "description": "What the mode is for, in a sentence or two: the chat suggests switching to it by this, so keep it short and distinct from the other modes'"},
      "focus": {"type": "object", "title": "Focus", "description": "Offered only while the editor you were in is of one of these kinds or subject types, and chosen for a new conversation started there", "properties": {
        "kinds": {"type": "array", "title": "Editor kinds", "items": {"type": "string"}, "description": "A kind ending in * matches every kind it begins: app:* is any installed app's tab"},
        "subjects": {"type": "array", "title": "Subject types", "items": {"type": "string"}},
        "offerOnly": {"type": "boolean", "title": "Offer only", "description": "Offered there without being chosen for a new conversation started there"}
      }}
    }, "required": ["id", "label", "graphRef"]}}
  }
}`

const chatDefaults = `{
  "systemPrompt": "You are the assistant in Foundation, a workbench for knowledge work. Answer clearly and concisely, in Markdown. When the user's workspace is described below, use it to work out what \"this\", \"it\" or a name refers to; when more than one thing could be meant, ask which. When you do not know, say so.",
  "historyRounds": 15,
  "titleLevel": "fast",
  "preMode": {"enabled": true, "graph": "chatPreMode", "threshold": 0.8, "askFirst": true, "budgetMs": 3000}
}`
