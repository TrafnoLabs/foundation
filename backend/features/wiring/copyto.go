package wiring

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/copyto"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Copying one thing into another tenant of the person's (forge 79c-3): the
// calls their browser makes, and nothing that a model or an app reaches.
func init() {
	Register(Feature{
		Name: "copyto",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			copyto.Contribute(reg, func() copyto.Deps {
				if env == nil || env.Identity == nil {
					return copyto.Deps{}
				}
				return copyto.Deps{DB: env.Identity.DB, Docs: docsDeps(env), Base: func(context.Context) string { return env.Connections().PublicBase }}
			})
			return nil
		},
	})
}
