package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/manuscript/imports"
	manuscriptnodes "github.com/SgtFlame/foundation/backend/features/manuscript/nodes"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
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
			// Who and what is in a scene, and how they stand (forge 81b-1)
			story.Contribute(reg, func() story.Deps {
				return story.Deps{Docs: docsDeps(env), Chronicle: env.Chronicle, Changes: env.ChronicleChanges}
			})
			return nil
		},
	})
}
