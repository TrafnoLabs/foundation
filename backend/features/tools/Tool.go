// Package tools is function calling for chat and agents
// (documentation/Tools.md): the tools.tool point, the calls the model
// makes, and Loop, the one tool loop, which chat's Send and Cognition's
// Agent node both run.
package tools

import (
	"encoding/json"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
)

// Tools is the tools.tool point: the server's tools. Client tools are the
// browser's chat.clientTool contributions, declared with each message.
var Tools = extensions.NewPoint[Tool](
	"tools.tool",
	"Functions the model may call, such as kb.search, with their effect and input schema",
)

// ContextID is the chat.contextProvider (and chat.contextSettings) whose
// "enabled" setting turns a conversation's tools on and off.
const ContextID = "tools"

// Effect is what a tool does, which decides whether it asks first.
type Effect string

const (
	EffectNone     Effect = "none"     // computes only, e.g. time.now
	EffectRead     Effect = "read"     // reads the user's data
	EffectWrite    Effect = "write"    // changes the user's data: asks unless allowed for the conversation
	EffectExternal Effect = "external" // reaches outside Foundation: asks like write
	EffectUI       Effect = "ui"       // client tools only: changes only what the user sees
)

// Asks reports whether a call with this effect needs the user's approval.
func (e Effect) Asks() bool {
	return e == EffectWrite || e == EffectExternal
}

// Location is where a tool runs.
type Location string

const (
	LocationServer Location = "server"
	LocationClient Location = "client" // in the browser of the chat that sent the message
)

// WaitForUser is a client tool's Wait when it waits for the user (such as
// chat.askChoice) rather than for the browser: until the round is stopped.
const WaitForUser time.Duration = -1

// Tool is one function the model may call. Its Descriptor's ID is its
// dotted, stable name ("kb.search"), sent to the model with '.' as '_'.
type Tool struct {
	extensions.Descriptor
	Title       string          // a short name for the call's card, e.g. "Search Volumes"
	Description string          // for the model: what it does and when to use it
	Input       json.RawMessage // the arguments' JSON Schema, an object; empty takes none
	Effect      Effect
	Location    Location // server when empty
	// Wait is how long a client tool's result is waited for: 0 is the tools
	// section's clientTimeoutSeconds, WaitForUser until the round is stopped.
	Wait time.Duration
	// Timeout is how long a server tool may run, in place of the tools
	// section's timeoutSeconds: forge.build runs a whole agent graph.
	Timeout time.Duration
	// Asks, when set, decides per call whether it asks first, in place of
	// its effect: forge.apply asks only for a batch that publishes,
	// installs or writes records (forge 06 question 2). Like Run, it
	// stays in its process: a tool sent to another (a chat's client tools,
	// forge 21c) travels as metadata.
	Asks func(args json.RawMessage) bool `json:"-"`
	// Checks marks a tool forge.check calls for every app it checks, with
	// {appId, branch}, joining its warnings output to the check's (an
	// installed app's manifest tool with checks, forge 19f).
	Checks bool
	// Deferred keeps the tool back from the model until it finds it with
	// tools.find or calls it by name (forge 15k): a Tools node's Always
	// sent sets it, so a round is not sent every tool's schema.
	Deferred bool `json:"-"`
	// App is the application the tool belongs to (forge 394a), when it is
	// not one of an app's manifest: only tenants that have it get the tool.
	App string `json:"-"`
	// Offered, when set, tells whether the tool is there for a caller, such
	// as web search in a chat mode that may not search (forge 67c). It is no
	// check of access: the tool does its own.
	Offered func(args features.ServiceArgs) bool `json:"-"`
	// Run runs a server tool. An error's text goes to the model and the
	// user, so it names nothing private (a service's Common.Message is safe).
	Run func(call Call) (Result, error) `json:"-"`
}

// AsksFor reports whether a call with these arguments needs the user's
// approval.
func (t Tool) AsksFor(args json.RawMessage) bool {
	if t.Asks != nil {
		return t.Asks(args)
	}
	return t.Effect.Asks()
}

// Client reports whether the tool runs in the browser.
func (t Tool) Client() bool {
	return t.Location == LocationClient
}

// Call is one call of a server tool, with the round's (or run's) principal
// and Meta, whose Feature names the tool.
type Call struct {
	features.ServiceArgs
	ID   string // the call's ID in its round
	Name string
	Args json.RawMessage // checked against the tool's Input
	// Key, when set, makes a call idempotent where the tool can be: a
	// command tool sends its command with the id tool-<Key>, so a call
	// made again (a retried workflow step, forge 50a-2) commits once.
	Key string
}

// Result is what a call returns.
type Result struct {
	// Content is the result for the model, as a JSON object.
	Content map[string]any
	// Summary is one line of markdown for the call's card, e.g. "Found 5
	// passages"; empty shows none.
	Summary string
	// Segments make the result citable: in a chat round they are numbered
	// after the round's context and listed in its sources, and the model
	// sees them as Content's "passages", each with its [n].
	Segments []retrieval.Scored

	// found are the wire names of the tools a search loaded (tools.find)
	found []string
}

// Log is the tools feature's logging and error builder.
var Log = logging.In("tools")
