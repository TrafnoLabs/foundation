// Package knowledge is a person's knowledge as a program connected to
// Axiom reads it (forge 77g-3, documentation/ContextRetrieval.md): one
// search over their Volumes, Chronicles and Axiom's guides, set as their
// chat's is, and reading what it found. It is chat's own retrieval and
// chat's own reading tools, never another way to the same text: what those
// leave out, this leaves out.
package knowledge

import (
	"encoding/json"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
)

// The calls' ids.
const (
	SearchID = "knowledge.search"
	ReadID   = "knowledge.read"
	AboutID  = "knowledge.about"
	RecallID = "knowledge.recall"
	// SettingsID gives what a connection may be set to
	SettingsID = "knowledge.settings"
)

// Feature is what the calls' model use is counted under in Usage.
const Feature = "claude-connector"

const source = "knowledge"

var log = logging.In("knowledge")

// MaxText is the most text one answer holds, in bytes: about 20,000 tokens,
// since a program that takes more cuts it where it likes.
const MaxText = 70_000

// Deps are what the calls read, made after the registry.
type Deps struct {
	Root      string // the knowledge base root, holding each tenant's
	Retrieval retrievalservice.Service
	Config    config.Reader
	// Unchecked are the Volumes the person's Default workspace leaves out,
	// which a search does not look in unless it names them; may be nil.
	Unchecked func(args features.ServiceArgs) []uint64
	Person    func(args features.ServiceArgs) Person // who asks; for knowledge.about
	Entries   func() chronicleservice.Service
}

// Contribute registers knowledge.search and knowledge.read. What they give
// goes to a model whoever asks, so both leave out what is closed to AI on
// every connection.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: SearchID, Source: source}, Title: "Search what a person knows",
		Description: "Searches the caller's Libraries, Chronicles, Axiom's guides and, when asked, records, as their chat's RAG Search is set unless the call says otherwise: {query, in?: [volumes|chronicles|guides|records], preset?, words_or_meaning?: -5..5, memory_or_files?: -5..5, count?: 1..20, volume?, book?, settings?}, settings being a connection's own in place of the chat's. What is closed to AI, and what a rule of the tenant keeps from a model outside, is left out. Ends with one result event: {how, passages: [{number, title, where, text, read, link}], notes}.",
		Model:       live.ModelMay,
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a SearchArgs
			return run(c, &a, func(args features.ServiceArgs) (any, error) { return Search(args, deps(), reg, a) })
		},
	})
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: ReadID, Source: source}, Title: "Read what a search found",
		Description: "Reads a Library's file, a Docs page or a Chronicle as the caller may read it: {what, from?, pages?}, where what is a passage's read or link, or a file's path. A long one comes in parts, more saying where the next begins. Ends with one result event: {title, where, text, link, more?, notes}.",
		Model:       live.ModelMay,
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a ReadArgs
			return run(c, &a, func(args features.ServiceArgs) (any, error) { return Read(args, deps(), reg, a) })
		},
	})
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: AboutID, Source: source}, Title: "Who the person is",
		Description: "Says who the caller is to their chat: {knowledge?}. Ends with one result event: {callMe, tone, zone, now, apps} and, with knowledge, {checked: [{title, text, read}], others: [{type, count, titles}], volumes}: the Chronicles ticked in their Default workspace, the titles of the rest, and their Libraries' names.",
		Model:       live.ModelMay,
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a AboutArgs
			return run(c, &a, func(args features.ServiceArgs) (any, error) { return AboutPerson(args, deps(), a) })
		},
	})
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: RecallID, Source: source}, Title: "Find what bears on a message",
		Description: "Finds at most five passages that bear on what the caller wrote to a program, and none rather than some that may not fit: {message, settings?}. Ends with one result event, as knowledge.search.",
		Model:       live.ModelMay,
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a RecallArgs
			return run(c, &a, func(args features.ServiceArgs) (any, error) { return Recall(args, deps(), reg, a) })
		},
	})
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: SettingsID, Source: source}, Title: "How a search may be set",
		Description: "Says how the caller's chat searches and their named settings, which a connected program's own settings start from: {}. Ends with one result event: {chat: {preset, lexicalSemantic, chronicleLibrary, topK, sources}, presets}.",
		Model:       live.ModelMay,
		Run: func(c live.CallRun) *features.ServiceResponse {
			return run(c, &struct{}{}, func(args features.ServiceArgs) (any, error) { return ChoicesOf(args, deps(), reg) })
		},
	})
}

func run(c live.CallRun, into any, do func(features.ServiceArgs) (any, error)) *features.ServiceResponse {
	if len(c.Args) > 0 {
		if err := json.Unmarshal(c.Args, into); err != nil {
			return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Wrapf(err, "the arguments are not valid"))
		}
	}
	args := c.ServiceArgs
	args.Ctx = dataclass.ForModel(args.Context())
	args.Meta = args.Meta.WithFeature(Feature)
	args = chronicle.InWorkspace(args) // named, so that a search another process answers keeps to it too
	out, err := do(args)
	if err != nil {
		return c.Fail(http.StatusBadRequest, log.Wrap(err))
	}
	c.Emit("result", out)
	return nil
}

// policy is the tenant's ai.policy; one that cannot be read lets nothing out.
func policy(args features.ServiceArgs, d Deps) (aisettings.Policy, error) {
	if d.Config == nil {
		return aisettings.Policy{}, log.Code("knowledge_not_configured").New("knowledge cannot be searched here")
	}
	p, err := aisettings.ReadPolicy(d.Config, args)
	if err != nil {
		return p, log.Code("policy_unreadable").New("this tenant's rules for AI cannot be read now, so nothing is given out. Try again in a moment")
	}
	return p, nil
}
