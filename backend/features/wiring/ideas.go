package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/ideas/imports"
	ideasnodes "github.com/SgtFlame/foundation/backend/features/ideas/nodes"
)

// The Ideas app (forge 73b-3): the node that reads a list as ideas. The
// library app itself is seeded by Forge's starter.
func init() {
	Register(Feature{
		Name: "ideas",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			ideasnodes.Contribute(reg, func() imports.Deps {
				return imports.Deps{Parse: parseService(env), Files: env.RecordFiles()}
			})
			return nil
		},
	})
}
