package wiring

import (
	"context"
	"os"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamemove "github.com/SgtFlame/foundation/backend/features/game/move"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live/project"
)

// Moving games to another tenant (forge 393m).
func init() {
	Register(Feature{
		Name: "gamemove",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			gamemove.Contribute(reg, env.GameMove)
			return nil
		},
		Start: func(ctx context.Context, env *Env) error {
			host, _ := os.Hostname()
			go gamemove.Run(ctx, env.GameMove, host+"-"+strconv.Itoa(os.Getpid()), 2*time.Second)
			return nil
		},
	})
}

// GameMove is what moving games needs.
func (e *Env) GameMove() gamemove.Deps {
	d := gamemove.Deps{Watch: gamemove.Watching}
	if e == nil {
		return d
	}
	d.Records, d.Connections, d.Files = e.RecordDeps(), e.Connections(), gameFiles(e)
	d.Bus = d.Records.Bus
	d.Projections, _ = d.Records.Projections.(*project.Projections)
	d.Installed = func(ctx context.Context, tenant uint64) bool {
		_, ok := installs.Running(ctx, d.Projections, tenant, game.App)
		return ok
	}
	if e.Identity != nil {
		if e.Identity.JetStream != nil {
			d.JetStream = e.Identity.JetStream()
		}
		gdb := e.Identity.DB
		d.Member = func(ctx context.Context, tenant, user uint64) bool { return identity.IsMember(ctx, gdb, tenant, user) }
		d.Tenants = func(ctx context.Context, user uint64) ([]gamemove.Tenant, error) {
			l, err := identity.DayTenants(ctx, gdb, user)
			out := make([]gamemove.Tenant, 0, len(l))
			for _, t := range l {
				out = append(out, gamemove.Tenant{ID: t.ID, Name: t.Name, KeepsIn: t.KeepsIn && !t.Personal(), Asks: t.Asks})
			}
			return out, err
		}
	}
	d.Held = func() bool { return e.Work.Held() }
	if e.Engine != nil {
		if t, ok := e.Engine.Traces().(interface {
			Forget(ctx context.Context, tenant uint64, ids []string) error
		}); ok {
			d.Forget = t.Forget
		}
	}
	return d
}
