package wiring

import (
	"context"
	"time"

	"github.com/SgtFlame/foundation/backend/features/busytimes"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

// Showing a business when somebody is busy (forge 79c-2): the person's two
// calls, and every process's part in keeping what was chosen in step.
func init() {
	keeper := func(env *Env) *busytimes.Keeper {
		d := env.RecordDeps()
		follows, ok := d.Projections.(interface {
			FollowNew(ctx context.Context, tenant uint64, area live.Area, name, about string, subjects []string, fn func(live.Event) error) error
		})
		if !ok || d.Bus == nil || env.Identity == nil {
			return nil
		}
		return &busytimes.Keeper{Deps: busytimes.Deps{DB: env.Identity.DB, Records: d}, FollowNew: follows.FollowNew}
	}
	Register(Feature{
		Name: "busytimes",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			busytimes.Contribute(reg, func() busytimes.Deps {
				k := keeper(env)
				if k == nil {
					return busytimes.Deps{}
				}
				d := k.Deps
				d.Follow = k.Follow
				return d
			})
			return nil
		},
		Start: func(ctx context.Context, env *Env) error {
			if env != nil {
				go keepBusyTimes(ctx, env, keeper)
			}
			return nil
		},
	})
}

// keeper is asked at every turn: serve gives the records after features start.
func keepBusyTimes(ctx context.Context, env *Env, keeper func(*Env) *busytimes.Keeper) {
	log := logging.In("identity").Tags("busytimes")
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for n := 0; ; n++ {
		if k := keeper(env); k != nil && !env.Work.Held() {
			if n%5 == 0 {
				if err := k.Look(ctx); err != nil && ctx.Err() == nil {
					log.Warn(ctx, "who shows when they are busy: %v", err)
				}
			}
			if err := k.Sweep(ctx); err != nil && ctx.Err() == nil {
				log.Warn(ctx, "keeping the times people are busy: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
