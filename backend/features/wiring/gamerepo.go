package wiring

import (
	"cmp"
	"encoding/json"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gamerepo "github.com/SgtFlame/foundation/backend/features/game/repo"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// Games in repositories (forge 393g): linking a game to a git repository
// and the job that writes its commits there, through the dispatcher as
// whoever linked it.
func init() {
	Register(Feature{
		Name: "gamerepo",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			store := func() branches.Projections {
				if env == nil || env.Records == nil {
					return nil
				}
				p, _ := env.RecordDeps().Projections.(branches.Projections)
				return p
			}
			states := branches.StatesOf(reg, func() branches.Deps { return branches.Deps{Projections: store()} })
			gamerepo.Contribute(reg, func() gamerepo.Deps {
				d := gamerepo.Deps{Store: store(), States: states}
				if d.Store == nil {
					return d
				}
				records := env.RecordDeps()
				d.Send = func(r bus.Request) bus.Result { return records.Bus.Execute(r) }
				d.Call = func(args foundation.ServiceArgs, c connectors.Call) (json.RawMessage, *connectors.Error) {
					dp := env.Connectors().Dispatcher
					if dp == nil {
						return nil, connectors.Errorf(connectors.CodeUnavailable, "there are no connectors here")
					}
					return dp.Call(args, c)
				}
				d.Name = func(args foundation.ServiceArgs, user uint64) string {
					if records.Users == nil {
						return ""
					}
					u := records.Users(args.Principal.TenantID, []uint64{user})[user]
					return cmp.Or(u.DisplayName, u.Username)
				}
				return d
			})
			return nil
		},
	})
}
