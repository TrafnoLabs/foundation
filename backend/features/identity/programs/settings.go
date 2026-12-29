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

// KnowledgeID is the section saying whether a tenant's people may let the
// programs they connect search Volumes and Chronicles.
const KnowledgeID = "programs.knowledge"

// Contribute registers the settings, both off until an administrator, of
// the deployment and of the tenant, turns them on.
func Contribute(reg *extensions.Registry) {
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: SectionID, Order: 121, Source: "identity"},
		Title:       "Connected programs",
		Description: "Whether people may connect Claude to Axiom, to work here as them. Each person connects it themselves, says whether it may change things or only look, and can disconnect it in Account › Security. Turned off, every connection stops working at once.",
		Category:    []string{"System", "Sign-in"},
		Scopes:      []string{"app"},
		Schema:      json.RawMessage(`{"type":"object","properties":{"enabled":{"type":"boolean","title":"Let people connect Claude","description":"A program works as whoever connected it, with their roles"}}}`),
		Defaults:    json.RawMessage(`{"enabled":false}`),
		Version:     1,
	})
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: KnowledgeID, Order: 118, Source: "identity"},
		Title:       "Connected programs",
		Description: "What a program such as Claude, which somebody here connected to work as them, may find. Each person also chooses it for their own connection. What is closed to AI is never found.",
		Category:    []string{"AI"},
		Scopes:      []string{"tenant"},
		Schema:      json.RawMessage(`{"type":"object","properties":{"enabled":{"type":"boolean","title":"Let people connect Claude to search Libraries and Chronicles","description":"It finds only what the person who connected it may read. What it finds is sent to Anthropic and handled under that person's Claude plan. Turned off, searching stops at once"}}}`),
		Defaults:    json.RawMessage(`{"enabled":false}`),
		Version:     1,
	})
}
