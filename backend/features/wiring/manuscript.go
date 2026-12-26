package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/manuscript/imports"
	manuscriptnodes "github.com/SgtFlame/foundation/backend/features/manuscript/nodes"
)

// The writing app (forge 81a-1): its nodes. The library app itself is
// seeded by Forge's starter, after Docs, which it requires.
func init() {
	Register(Feature{
		Name: "manuscript",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			manuscriptnodes.Contribute(reg, func() imports.Deps {
				return imports.Deps{Parse: parseService(env), Files: env.RecordFiles(), Docs: docsDeps(env)}
			})
			return nil
		},
	})
}
