package wiring

import (
	"cmp"
	"context"
	"encoding/json"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gamebuild "github.com/SgtFlame/foundation/backend/features/game/build"
	gamerepo "github.com/SgtFlame/foundation/backend/features/game/repo"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// Games in repositories (forge 393g): linking a game to a git repository
// and the job that writes its commits there, through the dispatcher as
// whoever linked it.
func init() {
	var deps func() gamerepo.Deps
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
			changes := branches.ChangesOf(reg, func() branches.Deps { return branches.Deps{Projections: store()} })
			deps = func() gamerepo.Deps {
				d := gamerepo.Deps{Store: store(), States: states, Changes: changes}
				if d.Store == nil {
					return d
				}
				records := env.RecordDeps()
				d.Kept, d.Files = gameFiles(env), env.RecordFiles()
				d.Send = func(r bus.Request) bus.Result { return records.Bus.Execute(r) }
				d.Call = func(args foundation.ServiceArgs, c connectors.Call) (json.RawMessage, *connectors.Error) {
					dp := env.Connectors().Dispatcher
					if dp == nil {
						return nil, connectors.Errorf(connectors.CodeUnavailable, "there are no connectors here")
					}
					return dp.Call(args, c)
				}
				d.MayUse = func(args foundation.ServiceArgs, id string) bool {
					cd := env.Connections()
					c, ok, err := connections.Get(args.Context(), cd.Projections, args.Principal.TenantID, id)
					return err == nil && ok && cd.CheckUse(args, c) == nil
				}
				d.Name = func(args foundation.ServiceArgs, user uint64) string {
					if records.Users == nil {
						return ""
					}
					u := records.Users(args.Principal.TenantID, []uint64{user})[user]
					return cmp.Or(u.DisplayName, u.Username)
				}
				return d
			}
			gamerepo.Contribute(reg, deps)
			gamebuild.Contribute(reg, func() gamebuild.Deps {
				d := gamebuild.Deps{Repo: deps()}
				if d.Repo.Store == nil {
					return d
				}
				d.Store, _ = env.RecordDeps().Projections.(ops.Store)
				d.Bus, d.Subscriptions, d.Presence = env.RecordDeps().Bus, env.Subscriptions, env.Presence
				return d
			})
			return nil
		},
		// What is changed there is looked for (forge 393g-2): often while
		// somebody has the game open, now and then otherwise
		Start: func(ctx context.Context, env *Env) error {
			go func() {
				if env.Work != nil && !env.Work.Wait(ctx) {
					return
				}
				gamerepo.Watch(ctx, deps, func() ([]uint64, error) {
					l, err := heldTenants(ctx, env)
					out := make([]uint64, len(l))
					for i, t := range l {
						out[i] = t.ID
					}
					return out, err
				}, env.Here)
			}()
			return nil
		},
	})
}
