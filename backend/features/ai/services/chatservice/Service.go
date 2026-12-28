package chatservice

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features"
)

// Service completes chat conversations. It is provider-neutral: the provider
// (Gemini, OpenAI, Azure AI, ...) is chosen when the service is created.
type Service interface {
	Complete(args CompleteArgs) CompleteResponse
	//svc:stream
	Stream(args StreamArgs) *StreamRequest
}

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool" // the results of the assistant message's ToolCalls before it
)

// Message is one turn. An assistant message may carry ToolCalls besides (or
// instead of) Content; the tool message after it carries their Results, one
// per call.
type Message struct {
	Role    Role
	Content string
	// Images are pictures a user message shows the model beside its Content
	// (forge 55f-2); a model marked NoImages refuses them
	Images    []Image
	ToolCalls []ToolCall
	Results   []ToolResult
}

// ToolSpec declares a function the model may call.
type ToolSpec struct {
	Name        string // the provider's allowed characters: letters, digits, _ and -
	Description string
	Parameters  json.RawMessage // a JSON Schema object; empty takes no arguments
	// Found marks a tool added since the run began, because a search found it
	// or the model called it by its name. Some models refuse their own earlier
	// thinking when the tools they began with change, so a provider that has a
	// way to add tools later uses it (Anthropic's defer_loading).
	Found bool
}

// ToolCall is a call the model asked for.
type ToolCall struct {
	ID   string // the provider's call ID; may be empty
	Name string
	Args json.RawMessage // a JSON object
	// Signature is the provider's opaque state for the call (Gemini's thought
	// signature), sent back with it in the history.
	Signature []byte
}

// ToolResult answers one ToolCall.
type ToolResult struct {
	CallID string
	Name   string
	Result json.RawMessage // a JSON object
	// Found names the tools a search found, each in the request's Tools with
	// Found set. Result says the same, for providers without a form for it.
	Found []string
}

// ToolChoice says whether the model must call a tool.
const (
	ToolChoiceAuto     = ""         // the model decides
	ToolChoiceNone     = "none"     // no calls, though the tools are declared
	ToolChoiceRequired = "required" // at least one call
)

type CompleteArgs struct {
	features.ServiceArgs
	// Level is an ai.chat.levels ID; its model and generation settings are
	// the defaults for the fields below. Without a level, the provider's
	// default model is used.
	Level string
	Model string // optional; the level's model, else the provider's default
	// ModelRef is an ai.models ID (forge 15b: a model node's model), used in
	// place of the level's model; Model wins over it
	ModelRef    string
	System      string // system instructions, kept apart from Messages
	Messages    []Message
	Temperature *float32
	MaxTokens   *int
	// ThinkingBudget caps thinking tokens (forge 15b): -1 lets the model
	// decide, 0 turns thinking off where the model allows; nil keeps the level's
	ThinkingBudget *int
	JSONSchema     json.RawMessage // optional; asks for a JSON reply matching this schema
	// Tools the model may call (documentation/Tools.md); its calls come
	// back in the response's Message.ToolCalls, and tools.Loop runs them.
	Tools      []ToolSpec
	ToolChoice string // a ToolChoice constant
	// GoogleSearch has a Gemini 3 model search Google as it answers (forge
	// 67d). Google allows the reply to be shown to the person who asked and
	// kept as their chat, and nothing else: only a chat round asks for it,
	// and no tool or schema goes with it.
	GoogleSearch bool
}

// Grounding is what a reply made with GoogleSearch rests on.
type Grounding struct {
	Queries int // the searches Google billed
	// Suggestions is Google's HTML of Search Suggestions, which must be
	// shown beside the reply, unchanged
	Suggestions string
	Sources     []GroundingSource
	Marks       []GroundingMark
}

type GroundingSource struct{ Title, URL string }

// GroundingMark says that the reply's text up to End, in bytes, rests on
// Sources, by index.
type GroundingMark struct {
	End     int
	Text    string // the words that rest on them, when Google says
	Sources []int
}

// Usage counts a call's tokens as the provider reports them. InputTokens
// includes CachedTokens; OutputTokens excludes ThinkingTokens.
type Usage struct {
	InputTokens    int
	CachedTokens   int
	OutputTokens   int
	ThinkingTokens int
	Searches       int // that the model made of its own (forge 67d)
	// ChargedMicros and Currency are what the call's tenant paid, set only
	// where that is prepaid credits (usage.Credits, forge 250b-2): what the
	// call cost the deployment is then not the tenant's to know.
	ChargedMicros int64
	Currency      string
}

type CompleteResponse struct {
	Common       features.ServiceResponse
	Message      Message
	Model        string // the provider's model ID
	Level        string // the level used, if any
	FinishReason string // e.g. "stop", "length", "safety"; provider-specific values are passed through lower-cased
	Usage        Usage
	Grounding    *Grounding // of a call with GoogleSearch that searched
}

type StreamArgs = CompleteArgs

// Delta is the next piece of the assistant's reply. Tool calls are not
// streamed: they come whole in the response.
type Delta struct {
	Text string
}

// StreamRequest delivers the reply as it is generated: Deltas is closed when
// generation ends, after which Response receives the complete reply.
type StreamRequest struct {
	Deltas   <-chan Delta
	Response chan *CompleteResponse
}
