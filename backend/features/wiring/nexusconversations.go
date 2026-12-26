package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/nexus/conversations"
)

// Private conversations of several people (forge 26m-3): who may be in one
// together, and carrying an earlier conversation into one.
func init() {
	Register(Feature{
		Name: "nexusconversations",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			conversations.Contribute(reg, func() conversations.Deps {
				if env == nil {
					return conversations.Deps{}
				}
				return conversations.Deps{Records: env.RecordDeps(), CopyFile: nexusFiles(env).Copy}
			})
			return nil
		},
	})
}
