package tools

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Named gives what Available lists, without making every tool of a source
// that can find one.
func TestNamed(t *testing.T) {
	reg := extensions.NewRegistry()
	tool := func(id, title string) Tool {
		return Tool{Descriptor: extensions.Descriptor{ID: id}, Title: title}
	}
	Tools.Register(reg, tool("time.now", "own"))
	Sources.Register(reg, Source{Descriptor: extensions.Descriptor{ID: "finds"},
		Tools: func(features.ServiceArgs) []Tool { t.Error("made every tool to find one"); return nil },
		Find: func(_ features.ServiceArgs, id string) (Tool, bool) {
			return tool(id, "found"), id == "tasks.add" || id == "time.now"
		}})
	Sources.Register(reg, Source{Descriptor: extensions.Descriptor{ID: "lists", Order: 2000},
		Tools: func(features.ServiceArgs) []Tool { return []Tool{tool("other.do", "listed")} }})
	args := features.ServiceArgs{Principal: features.LocalPrincipal()}
	for id, want := range map[string]string{"time.now": "own", "tasks.add": "found", "other.do": "listed", "no.such": ""} {
		if got, ok := Named(reg, args, id); ok != (want != "") || got.Title != want && ok {
			t.Errorf("%s: %q %v, want %q", id, got.Title, ok, want)
		}
	}
}
