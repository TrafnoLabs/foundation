package programs

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// SectionID is the settings section saying whether programs may be connected.
const SectionID = "identity.programs"

// Settings are the section's.
type Settings struct {
	Enabled bool `json:"enabled"`
}

// Contribute registers the settings: off until an administrator of the
// deployment turns it on.
func Contribute(reg *extensions.Registry) {
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: SectionID, Order: 121, Source: "identity"},
		Title:       "Connected programs",
		Description: "Whether people may connect Claude to Axiom, to work here as them. Each person connects it themselves, says whether it may change things or only look, and can disconnect it in Account › Security. Turned off, every connection stops working at once.",
		Category:    []string{"System", "Sign-in"},
		Scopes:      []string{"app"},
		Schema:      json.RawMessage(`{"type":"object","properties":{"enabled":{"type":"boolean","title":"Let people connect Claude","description":"A program works with the roles of the account that connected it, so give it an account of its own with only the roles it needs"}}}`),
		Defaults:    json.RawMessage(`{"enabled":false}`),
		Version:     1,
	})
}
