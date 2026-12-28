package tools

import (
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Sources is the tools.source point (forge 07j): tools a tenant has beyond
// the server's own, such as its installed apps' (mail.readThread), found
// when a round or run asks for its tools.
var Sources = extensions.NewPoint[Source](
	"tools.source",
	"Tools per tenant beyond tools.tool, such as installed apps' manifest tools",
)

// Source gives the tools of the principal's tenant.
type Source struct {
	extensions.Descriptor
	Tools func(args features.ServiceArgs) []Tool
	// Find, when set, is the one of them with an id, for who calls a tool by
	// name: making every tool of a tenant with many apps to take one is slow.
	Find func(args features.ServiceArgs, id string) (Tool, bool)
}

// Named is the server tool Available would give with this id.
func Named(reg *extensions.Registry, args features.ServiceArgs, id string) (Tool, bool) {
	for _, t := range own(reg, args) {
		if t.ID == id {
			return t, true
		}
	}
	for _, s := range Sources.All(reg) {
		if s.Find != nil {
			if t, ok := s.Find(args, id); ok {
				return t, true
			}
			continue
		}
		if s.Tools == nil {
			continue
		}
		for _, t := range s.Tools(args) {
			if t.ID == id {
				return t, true
			}
		}
	}
	return Tool{}, false
}

// own are the server's own tools the principal's tenant may be offered.
func own(reg *extensions.Registry, args features.ServiceArgs) []Tool {
	return slices.DeleteFunc(slices.Clone(Tools.All(reg)), func(t Tool) bool {
		return !authz.HasApp(args.Principal.TenantID, t.App) || t.Offered != nil && !t.Offered(args)
	})
}

// Available is every server tool the principal's tenant has: the tools.tool
// contributions, then each source's, a name already taken left out.
func Available(reg *extensions.Registry, args features.ServiceArgs) []Tool {
	out := own(reg, args)
	seen := map[string]bool{}
	for _, t := range out {
		seen[t.ID] = true
	}
	for _, s := range Sources.All(reg) {
		if s.Tools == nil {
			continue
		}
		for _, t := range s.Tools(args) {
			if !seen[t.ID] {
				seen[t.ID] = true
				out = append(out, t)
			}
		}
	}
	return out
}
