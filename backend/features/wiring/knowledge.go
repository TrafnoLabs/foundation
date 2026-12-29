package wiring

import (
	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/knowledge"
	"github.com/SgtFlame/foundation/backend/features/workspace"
)

// What a person knows, searched and read for a program they connected
// (forge 77g-3).
func init() {
	Register(Feature{
		Name: "knowledge",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			knowledge.Contribute(reg, func() knowledge.Deps {
				if env == nil {
					return knowledge.Deps{}
				}
				kb := env.Knowledge()
				return knowledge.Deps{Root: kb.Root, Retrieval: kb.Retrieval, Config: env.Config, Unchecked: func(args foundation.ServiceArgs) []uint64 {
					w, ok := workspace.Get(args, env.RecordDeps().Projections, workspace.DefaultID)
					if !ok {
						return nil
					}
					return workspace.ParseContext(w.Context).IDs(workspace.KindVolume)
				}}
			})
			return nil
		},
	})
}
