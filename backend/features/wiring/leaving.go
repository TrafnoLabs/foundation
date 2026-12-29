package wiring

import (
	"context"
	"strconv"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/activity"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/conversation/made"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity/leaving"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	tenantimpl "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/impl"
	tenantproxy "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/notifications/push"
	"github.com/SgtFlame/foundation/backend/features/records/personal"
	"github.com/SgtFlame/foundation/backend/features/workspace"
	"gorm.io/gorm"
)

// Deleting an account (forge 88k-9) deletes the tenants its person alone
// owns, and brings them back with it, through the tenant service.
func init() {
	Register(Feature{
		Name: "leaving",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			personal.ContributeShipped(reg)
			if env == nil {
				return nil
			}
			contributePersonal(reg, env)
			service := func() tenantservice.Service {
				return tenantproxy.Use(env.Services(), func() tenantservice.Service { return tenantimpl.CreateService(tenantimpl.WithDB(env.Identity.DB)) })
			}
			answer := func(r foundation.ServiceResponse) *foundation.ServiceResponse {
				if r.Code < 300 {
					return nil
				}
				return &r
			}
			leaving.InstallTenants(leaving.Tenants{
				Delete: func(args foundation.ServiceArgs, tenant uint64) *foundation.ServiceResponse {
					return answer(service().Delete(tenantservice.DeleteArgs{ServiceArgs: args, TenantID: tenant}).Common)
				},
				Restore: func(args foundation.ServiceArgs, tenant uint64) *foundation.ServiceResponse {
					return answer(service().Restore(tenantservice.RestoreArgs{ServiceArgs: args, TenantID: tenant}).Common)
				},
			})
			return nil
		},
	})
}

// contributePersonal contributes what is one person's own and goes with
// their account (forge 88k-9b).
func contributePersonal(reg *extensions.Registry, env *Env) {
	removal.ContributePersonStores(reg, func() removal.Stores { return *env.Storage })
	personal.ContributePart(reg, personal.Deps{Data: env.RecordDeps, Grants: func() *gorm.DB { return env.Identity.DB }, Files: func() personal.Files { return env.RecordFiles() }})
	projections := func() *project.Projections {
		p, _ := env.RecordDeps().Projections.(*project.Projections)
		return p
	}
	log := logging.In("identity")
	// in is a part done in each of their tenants
	in := func(order int, id, title string, remove func(ctx context.Context, tenant, user uint64) error, left func(ctx context.Context, tenant, user uint64) ([]string, error)) {
		part := removal.PersonPart{Descriptor: extensions.Descriptor{ID: id, Order: order, Source: "identity"}, Title: title}
		part.Remove = func(ctx context.Context, p removal.Person) error {
			for _, t := range p.Tenants {
				if err := remove(ctx, t, p.ID); err != nil {
					return log.With("tenantId", t).Wrap(err)
				}
			}
			return nil
		}
		if left != nil {
			part.Left = func(ctx context.Context, p removal.Person) (all []string, err error) {
				for _, t := range p.Tenants {
					some, err := left(ctx, t, p.ID)
					if err != nil {
						return nil, err
					}
					for _, s := range some {
						all = append(all, id+" "+s+" in tenant "+strconv.FormatUint(t, 10))
					}
				}
				return all, nil
			}
		}
		removal.People.Register(reg, part)
	}
	// First what reaches outside: nothing is fetched or sent for them again
	in(100, "connections", "The accounts they connected", func(ctx context.Context, tenant, user uint64) error {
		return connections.Forget(ctx, env.Connections(), tenant, user, func(ids []string) error {
			return ops.Forget(ctx, projections(), tenant, []string{connections.TargetType}, ids)
		})
	}, func(ctx context.Context, tenant, user uint64) ([]string, error) {
		return connections.Kept(ctx, env.Connections(), tenant, user)
	})
	in(210, "modes", "The chat modes they made for themselves", func(ctx context.Context, tenant, user uint64) error {
		return made.Forget(ctx, projections(), tenant, user, func(ids []string) error {
			return ops.Forget(ctx, projections(), tenant, []string{made.TargetType, drafts.TargetType}, ids)
		})
	}, func(ctx context.Context, tenant, user uint64) ([]string, error) {
		return made.Kept(ctx, projections(), tenant, user)
	})
	in(220, "workspaces", "Their workspaces", func(ctx context.Context, tenant, user uint64) error {
		return workspace.Forget(ctx, projections(), tenant, user)
	}, func(ctx context.Context, tenant, user uint64) ([]string, error) {
		return workspace.Kept(ctx, projections(), tenant, user)
	})
	in(230, "activity", "What they did lately", func(ctx context.Context, tenant, user uint64) error {
		js, err := env.JetStreamFor(ctx, tenant)
		if err != nil {
			return err
		}
		return activity.Purge(ctx, js, tenant, user)
	}, nil)
	removal.People.Register(reg, removal.PersonPart{Descriptor: extensions.Descriptor{ID: "push", Order: 240, Source: "notifications"}, Title: "The browsers they get notifications in",
		Remove: func(ctx context.Context, p removal.Person) error {
			return push.Forget(ctx, env.Storage.JetStream, p.ID)
		}})
}
