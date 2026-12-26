package wiring

import (
	"context"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/rest/appcataloghandlers"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	appcatalogimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice/impl"
	appcatalogproxy "github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/nats-io/nats.go"
)

// appCatalogEnv is what the application catalog was contributed with.
var appCatalogEnv struct {
	env *Env
	reg *extensions.Registry
}

// The application catalog (forge 88a): its tables' models are migrated by
// serve with the application database's, and serve registers its routes
// and asks it, through AppOffered, what app.install may install.
func init() {
	Register(Feature{
		Name: "appcatalog",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			appCatalogEnv.env, appCatalogEnv.reg = env, reg
			catalog.ContributeAccess(reg)
			if env != nil {
				authz.SetApps(installs.Gate(func(app string) bool {
					_, ok := catalog.Find(reg, app)
					return ok
				}, func() live.Store { return env.RecordDeps().Projections }))
			}
			catalog.Packages.All(reg) // declared even when no package is
			appcataloghandlers.ContributeLive(reg, AppCatalog, func(ctx context.Context) (<-chan struct{}, error) {
				out := make(chan struct{}, 1)
				nc := env.servicesConn()
				if nc == nil {
					return out, nil
				}
				sub, err := nc.Subscribe(catalog.ChangedSubject, func(*nats.Msg) {
					select {
					case out <- struct{}{}:
					default:
					}
				})
				if err != nil {
					return nil, err
				}
				context.AfterFunc(ctx, func() { _ = sub.Unsubscribe() })
				return out, nil
			})
			return nil
		},
		Services: func(*Env) { AppCatalog() },
		Seed: func(ctx context.Context, s Started) error {
			env := appCatalogEnv.env
			if env == nil || env.Identity == nil {
				return nil
			}
			ids, err := s.Tenants()
			if err != nil {
				return err
			}
			if err := appcatalogimpl.OfferInstalled(ctx, env.Identity.DB, appCatalogDeps(), ids); err != nil {
				logging.In("apps").Error(ctx, err, "cannot offer the tenants the applications they have")
			}
			return nil
		},
	})
}

// servicesConn is the connection the services' subjects are on, or nil
// before it is made.
func (e *Env) servicesConn() *nats.Conn {
	if e == nil || e.Identity == nil || e.Identity.JetStream == nil {
		return nil
	}
	return e.Identity.JetStream().Conn()
}

func appCatalogDeps() appcatalogimpl.Deps {
	env := appCatalogEnv.env
	r := env.RecordDeps()
	return appcatalogimpl.Deps{Projections: r.Projections, Bus: r.Bus, Registry: appCatalogEnv.reg, Policy: authz.Installed(),
		Tenant: func(ctx context.Context, tenant uint64) (bool, error) {
			var n int64
			err := env.Identity.DB.WithContext(ctx).Model(&identity.Tenant{}).Where("id = ?", tenant).Count(&n).Error
			return n > 0, err
		},
		Member: func(ctx context.Context, tenant, user uint64) (bool, error) {
			var n int64
			err := env.Identity.DB.WithContext(ctx).Model(&identity.Membership{}).Where("tenant_id = ? AND user_id = ? AND kind = ?", tenant, user, identity.KindMember).Count(&n).Error
			return n > 0, err
		},
		Changed: func() {
			if nc := env.servicesConn(); nc != nil {
				_ = nc.Publish(catalog.ChangedSubject, nil)
			}
		},
	}
}

// AppCatalog is the application catalog's service, once serve has made the
// application database and the live core.
func AppCatalog() appcatalogservice.Service {
	return appcatalogproxy.Use(appCatalogEnv.env.Services(), func() appcatalogservice.Service {
		return appcatalogimpl.CreateService(appcatalogimpl.WithDB(appCatalogEnv.env.Identity.DB), appcatalogimpl.WithDeps(appCatalogDeps))
	})
}

// AppOffered is installs.Deps.Offered: whether a tenant's people may
// install an app.
func AppOffered(ctx context.Context, tenant uint64, app string) (bool, error) {
	resp := AppCatalog().Offered(appcatalogservice.OfferedArgs{
		ServiceArgs: foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}, TenantID: tenant, App: app})
	if resp.Common.Code >= 300 {
		return false, logging.In("apps").Errorf("%s", resp.Common.Message)
	}
	return resp.Offered, nil
}
