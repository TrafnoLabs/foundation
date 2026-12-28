package search

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// GoogleID is the Google answers context provider, whose enabled setting is
// the composer's switch.
const GoogleID = "google"

// ContributeGoogle registers Google answers (forge 67d): a round whose Gemini
// 3 model searches Google itself. The searches are held to the same action,
// chat modes, data classes and daily budgets as any other.
func ContributeGoogle(reg *extensions.Registry, deps func() Deps) {
	conversation.ContextProviders.Register(reg, conversation.ContextProvider{
		Descriptor: extensions.Descriptor{ID: GoogleID, Source: source, Order: 45},
		Title:      "Google answers",
		Schema:     json.RawMessage(`{"type":"object","properties":{"enabled":{"type":"boolean","title":"Answer from Google","description":"A Gemini 3 model searches Google as it answers. The answer rests on the web and this chat alone, and is only shown: nothing else in Axiom uses it"}}}`),
		Defaults:   json.RawMessage(`{"enabled": false}`),
		Answers:    func(args features.ServiceArgs) (func(int), error) { return deps().google(args) },
	})
}

// google counts one search before the model answers, since how many it makes
// is known only after; settle counts the others, or gives it back when the
// model made none.
func (d Deps) google(args features.ServiceArgs) (func(searches int), error) {
	set, err := d.settings(args)
	if err != nil {
		return nil, errors.New("The web search settings cannot be read, so Google is not searched.")
	}
	if !set.Google {
		return nil, nil // turned off since the person switched it on
	}
	tell := func(why string) error {
		return errors.New("Google was not searched: " + why + ". Turn Google answers off under this chat's settings to answer without it.")
	}
	switch e := d.may(args, set); {
	case e == errMode:
		return nil, nil
	case e != nil:
		return nil, tell(e.Message)
	}
	now := time.Now()
	back, e := d.take(args, set, now)
	if e != nil {
		return nil, tell(e.Message)
	}
	return func(searches int) {
		if searches == 0 {
			back()
			return
		}
		if searches > 1 {
			_, _ = d.count(args, set, now, searches-1, true)
		}
	}, nil
}
