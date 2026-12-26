package wiring

import (
	"context"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live/services/liveservice"
	nexusglobal "github.com/SgtFlame/foundation/backend/features/nexus/global"
	"github.com/SgtFlame/foundation/backend/features/nexus/mine"
)

// Every space a member has to do with, in their own tenant and the global
// one (forge 26m-1): the nexus.mine query, and the node that joins a global
// space from a page (forge 26m-2).
func init() {
	Register(Feature{
		Name: "nexusmine",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			mine.Contribute(reg, func() mine.Deps {
				if env == nil {
					return mine.Deps{}
				}
				return mine.Deps{Records: env.RecordDeps(), Subscriptions: env.Subscriptions, Member: liveservice.MemberArgs, Bus: env.RecordDeps().Bus,
					Name: func(ctx context.Context, tenant uint64) string {
						if env.Identity == nil {
							return ""
						}
						return identity.TenantName(ctx, env.Identity.DB, tenant)
					},
					Join: func(args foundation.ServiceArgs, space string) (string, *foundation.ServiceResponse) {
						return nexusglobal.Join(args, globalDeps(env), space)
					}}
			})
			return nil
		},
	})
}
