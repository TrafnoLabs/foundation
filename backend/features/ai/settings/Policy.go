package aisettings

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
)

// PolicyID is the ai.policy section: which models may read which data
// (forge 64f-2).
const PolicyID = "ai.policy"

// Policy is the ai.policy section.
type Policy struct {
	// AllowedModels are the catalog models any call may use; empty is
	// every model.
	AllowedModels []string `json:"allowedModels"`
	// Rules hold per data class what a call holding that class may reach.
	Rules []Rule `json:"rules"`
}

// Rule is what a call holding Class may reach: one of Models when given,
// running at least as contained as RunsIn, keeping nothing (NoRetention)
// and training on nothing (NoTraining). A call it refuses goes to
// Fallback, a catalog model, when that is allowed, else it is refused.
type Rule struct {
	Class       dataclass.Class `json:"class"`
	Models      []string        `json:"models"`
	RunsIn      string          `json:"runsIn"`
	NoRetention bool            `json:"noRetention"`
	NoTraining  bool            `json:"noTraining"`
	Fallback    string          `json:"fallback"`
	// WebSearch lets work that has read the class search the web (forge
	// 67c): the words of a search leave the tenant. Only confidential and
	// mnpi need it.
	WebSearch bool `json:"webSearch"`
}

// Allows tells whether r lets model (a catalog entry) read r's class.
func (r Rule) Allows(model Model) bool {
	switch {
	case len(r.Models) > 0 && !slices.Contains(r.Models, model.ID):
		return false
	case r.RunsIn != "" && runsInRank(model.Terms.RunsIn) < runsInRank(r.RunsIn):
		return false
	case r.NoRetention && model.Terms.Retains:
		return false
	case r.NoTraining && model.Terms.Trains:
		return false
	}
	return true
}

// Refusal is why the policy refuses a model: the class whose rule (or the
// allowed models, when Class is empty) leaves it out.
type Refusal struct {
	Class dataclass.Class
	Model string // the catalog ID, or the provider's model when not in the catalog
}

func (r Refusal) Error() string {
	if r.Class == dataclass.Closed {
		return "this is closed to AI, so no model may read it"
	}
	if r.Class == "" {
		return fmt.Sprintf("the model policy does not allow %s", r.Model)
	}
	return fmt.Sprintf("the model policy keeps %s data from %s", r.Class, r.Model)
}

// Public is the refusal as a sentence for a person.
func (r Refusal) Public() string {
	if r.Class == dataclass.Closed {
		return "This is closed to AI, so no model may read it. Whoever closed it can open it again."
	}
	return r.Error() + "."
}

// ClosedToAI refuses every model a call that holds what a person closed to
// AI (forge 81c-1), whatever the policy: nil when the call holds nothing of
// the kind. It is asked before the policy is read.
func ClosedToAI(model string, held dataclass.Set) *Refusal {
	if held.Has(dataclass.Closed) {
		return &Refusal{Class: dataclass.Closed, Model: model}
	}
	return nil
}

// refuses is the first reason p refuses model for a call holding held: the
// allowed models, then each held class's rule, most sensitive first.
func (p Policy) refuses(model Model, held dataclass.Set) (Rule, *Refusal) {
	name := model.ID
	if name == "" {
		name = model.Model
	}
	if len(p.AllowedModels) > 0 && !slices.Contains(p.AllowedModels, model.ID) {
		return Rule{}, &Refusal{Model: name}
	}
	if closed := ClosedToAI(name, held); closed != nil {
		return Rule{}, closed
	}
	classes := held.Classes()
	slices.Reverse(classes)
	for _, c := range classes {
		for _, r := range p.Rules {
			if r.Class == c && !r.Allows(model) {
				return r, &Refusal{Class: c, Model: name}
			}
		}
	}
	return Rule{}, nil
}

// Decide is the model a call holding held goes to under p: model itself
// when p allows it; else the refusing rule's fallback when p allows that
// (fellBack set); else a Refusal. A model not in the catalog (model.ID
// empty) has no terms: it runs in a vendor's cloud and keeps everything,
// so only a policy without rules for what the call holds allows it.
func (p Policy) Decide(catalog Models, model Model, held dataclass.Set) (to Model, fellBack bool, refused *Refusal) {
	if model.ID == "" {
		model.Terms = Terms{RunsIn: RunsInVendorCloud, Retains: true, Trains: true}
	}
	rule, refusal := p.refuses(model, held)
	if refusal == nil {
		return model, false, nil
	}
	if rule.Fallback != "" {
		if fb, ok := catalog.ByID(rule.Fallback); ok && fb.Kind == model.Kind {
			if _, again := p.refuses(fb, held); again == nil {
				return fb, true, nil
			}
		}
	}
	return model, false, refusal
}

// Restricts tells whether p could refuse anything: an empty policy allows
// every model, so callers can skip reading the catalog.
// What is closed to AI is refused without it (ClosedToAI).
func (p Policy) Restricts() bool { return len(p.AllowedModels) > 0 || len(p.Rules) > 0 }

// Check is why p refuses model for a call holding held, ignoring
// fallbacks; nil when p allows it. Embedding calls use it: another
// embedding model's vectors would not match the index's.
func (p Policy) Check(model Model, held dataclass.Set) *Refusal {
	if model.ID == "" {
		model.Terms = Terms{RunsIn: RunsInVendorCloud, Retains: true, Trains: true}
	}
	_, refused := p.refuses(model, held)
	return refused
}

// KeptFromPrograms tells whether data of a class may not be given to a
// program a person connected, such as Claude (forge 77g-3): closed data
// never, and any a rule keeps from a model that runs in its maker's cloud,
// keeps what it reads and may learn from it, since nobody here can tell
// that it does not. The allowed models are of Axiom's own calls and say
// nothing of it.
func (p Policy) KeptFromPrograms(c dataclass.Class) bool {
	c = c.Or(dataclass.Default)
	outside := Model{Terms: Terms{RunsIn: RunsInVendorCloud, Retains: true, Trains: true}}
	return c == dataclass.Closed || slices.ContainsFunc(p.Rules, func(r Rule) bool { return r.Class == c && !r.Allows(outside) })
}

// SearchesWith tells whether work that has read c may search the web: always
// below confidential, else only when a rule says so.
func (p Policy) SearchesWith(c dataclass.Class) bool {
	if c.Rank() < dataclass.Confidential.Rank() {
		return true
	}
	return c != dataclass.Closed && slices.ContainsFunc(p.Rules, func(r Rule) bool { return r.Class == c && r.WebSearch })
}

// ReadPolicy reads ai.policy as args's principal sees it; a reader that
// has no such section (a test's) gives the empty policy.
func ReadPolicy(r config.Reader, args features.ServiceArgs) (Policy, error) {
	raw, err := r.Resolved(args, PolicyID)
	if err != nil || len(raw) == 0 {
		return Policy{}, err
	}
	var p Policy
	return p, json.Unmarshal(raw, &p)
}
