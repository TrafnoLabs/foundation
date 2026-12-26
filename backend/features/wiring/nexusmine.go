package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/services/liveservice"
	"github.com/SgtFlame/foundation/backend/features/nexus/mine"
)

// Every space a member has to do with, in their own tenant and the global
// one (forge 26m-1): the nexus.mine query.
func init() {
	Register(Feature{
		Name: "nexusmine",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			mine.Contribute(reg, func() mine.Deps {
				if env == nil {
					return mine.Deps{}
				}
				return mine.Deps{Records: env.RecordDeps(), Subscriptions: env.Subscriptions, Member: liveservice.MemberArgs}
			})
			return nil
		},
	})
}
