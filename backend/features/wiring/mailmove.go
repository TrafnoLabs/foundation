package wiring

import (
	"context"
	"os"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/mailmove"
)

// Moving a mail account to another tenant (forge 7t).
func init() {
	Register(Feature{
		Name: "mailmove",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			mailmove.Contribute(reg, env.MailMove)
			return nil
		},
		Start: func(ctx context.Context, env *Env) error {
			host, _ := os.Hostname()
			go mailmove.Run(ctx, env.MailMove, host+"-"+strconv.Itoa(os.Getpid()), 2*time.Second)
			return nil
		},
	})
}

// MailMove is what moving a mail account needs.
func (e *Env) MailMove() mailmove.Deps {
	d := mailmove.Deps{Records: e.RecordDeps(), Connections: e.Connections(), Store: e.MailStore(), Watch: mailmove.Watching}
	if e == nil {
		return d
	}
	if e.Identity != nil {
		if e.Identity.JetStream != nil {
			d.JetStream = e.Identity.JetStream()
		}
		gdb := e.Identity.DB
		d.Tenants = func(ctx context.Context, user uint64) ([]mailmove.Tenant, error) {
			l, err := identity.DayTenants(ctx, gdb, user)
			out := make([]mailmove.Tenant, 0, len(l))
			for _, t := range l {
				out = append(out, mailmove.Tenant{ID: t.ID, Name: t.Name, KeepsIn: t.KeepsIn && !t.Personal(), Asks: t.Asks})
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
