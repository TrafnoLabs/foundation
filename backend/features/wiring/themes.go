package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/ui/themes"
	"github.com/SgtFlame/foundation/backend/features/ui/themes/pages"
)

// Themes people make (forge 82g-1): theme.* ops and themes.list;
// themes.pages is what their looks were copied to (82g-3).
func init() {
	Register(Feature{
		Name: "themes",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			themes.ContributeAccess(reg)
			pages.Contribute(reg, env.RecordDeps)
			themes.Contribute(reg, func() live.Store {
				if env == nil || env.Records == nil {
					return nil
				}
				return env.RecordDeps().Projections
			}, func() *engine.Engine {
				if env == nil {
					return nil
				}
				return env.Engine
			})
			return nil
		},
	})
}
