package kblive

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// DocumentationID is the settings section of how the documentation is shown
// (forge 170j-12).
const DocumentationID = "documentation"

// Documentation is that section.
type Documentation struct {
	// EveryApp shows and searches the guides of every application, installed
	// or not.
	EveryApp bool `json:"everyApp"`
}

// EveryApp reads the setting as args' principal sees it, for
// volumeservice.Guides.All.
func EveryApp(r config.Reader, args features.ServiceArgs) bool {
	if r == nil {
		return false
	}
	s, err := config.Read[Documentation](r, args, DocumentationID)
	return err == nil && s.EveryApp
}

// ContributeGuides registers the documentation section and kb.documentation over
// the knowledge base at root().
func ContributeGuides(reg *extensions.Registry, root func() string, guides *volumeservice.Guides) {
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: DocumentationID, Order: 160, Source: "kb"},
		Title:       "Documentation",
		Description: "Which guides of the Axiom Documentation are shown, and searched by the chat and agents.",
		Category:    []string{"Knowledge", "Documentation"},
		Scopes:      []string{"app", "tenant", "user"},
		Schema: json.RawMessage(`{"type":"object","properties":{
  "everyApp": {"type":"boolean","title":"Guides of every application","description":"Also show and search the guides of applications that are not installed. Off, only the guides of installed applications, and those about Axiom in general."}
}}`),
		Defaults: json.RawMessage(`{"everyApp": false}`),
		Version:  1,
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "kb.documentation", Source: "kb"}, Title: "Guides of applications not installed",
		Description: "The guides of the global documentation about applications the person's tenant has not installed (forge 170j-12), which are left out of what is shown and searched unless the setting documentation.everyApp is on: {left: [path from the knowledge base root without its extension, such as managed/axiom-docs/crm]}. Replaced whole when an application is installed or uninstalled.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			list := func() []string { return guides.Left(f.Context(), f.Args().Principal, root()) }
			last := list()
			f.Snapshot(map[string]any{"left": last}, live.Position{})
			tick := time.NewTicker(Every)
			defer tick.Stop()
			for {
				select {
				case <-f.Context().Done():
					return nil
				case <-tick.C:
					if v := list(); !slices.Equal(v, last) {
						last = v
						raw, _ := json.Marshal(map[string]any{"left": v})
						f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
					}
				}
			}
		},
	})
}
