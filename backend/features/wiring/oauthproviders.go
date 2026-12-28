package wiring

import (
	"strings"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/oauth/providers"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// OAuth providers (forge 26a-2): Google, Microsoft and Slack, before the
// connectors.oauth section, which serve registers after ContributeAll.
func init() {
	Register(Feature{
		Name: "oauthproviders",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			providers.Contribute(reg)
			// How to register with one is in the documentation this server
			// carries (forge 099-102)
			connectors.GuideReaders.Register(reg, connectors.SignInGuides{
				Descriptor: extensions.Descriptor{ID: "documentation", Source: "kb"},
				Read: func(args foundation.ServiceArgs, page string) (connectors.SignInGuide, bool) {
					if env == nil || env.KB == nil || env.KB.Root == "" {
						return connectors.SignInGuide{}, false
					}
					text, ok := volumeservice.PageOf(args, env.KB.Root, page)
					if !ok {
						return connectors.SignInGuide{}, false
					}
					return guideOf(text), true
				},
			})
			return nil
		},
	})
}

// guideOf is a page of the documentation as the connection form shows it:
// its title apart (without its guide's name, "Administration: "), and
// without the line that leads back to its guide.
func guideOf(page string) connectors.SignInGuide {
	g := connectors.SignInGuide{Title: "Documentation", Text: strings.TrimSpace(page)}
	if first, rest, _ := strings.Cut(g.Text, "\n"); strings.HasPrefix(first, "# ") {
		g.Title, g.Text = strings.TrimSpace(first[2:]), strings.TrimSpace(rest)
		if _, own, ok := strings.Cut(g.Title, ": "); ok {
			g.Title = own
		}
	}
	if strings.HasPrefix(g.Text, "Part of the guide [") {
		_, rest, _ := strings.Cut(g.Text, "\n")
		g.Text = strings.TrimSpace(rest)
	}
	return g
}
