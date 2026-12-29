package wiring

import (
	"context"
	"fmt"
	"strings"
	"time"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/rest/appcataloghandlers"
	"github.com/SgtFlame/foundation/backend/features/apps/selling"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	appcatalogimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice/impl"
	appcatalogproxy "github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	tenantimpl "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/impl"
	tenantproxy "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/signup"
	"github.com/nats-io/nats.go"
	"gorm.io/gorm"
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
			appcataloghandlers.ContributeLive(reg, AppCatalog, env.appsChanged)
			return nil
		},
		Services: func(*Env) { AppCatalog() },
		// What tenants pay for (forge 88j-2, 88j-3)
		Start: func(ctx context.Context, env *Env) error {
			if env == nil || env.Identity == nil || env.Identity.DB == nil {
				return nil
			}
			k := selling.Start(ctx, selling.Deps{Records: env.RecordDeps, Service: AppCatalog, Changed: env.appsChanged,
				Owners: func(ctx context.Context, tenant uint64) ([]uint64, error) {
					return selling.Owners(authz.Installed())(ctx, tenant)
				},
				Working: func() bool { return !env.Work.Held() }})
			// How many members a tenant's subscriptions are for (79b-1)
			identity.SetSeats(func(tx *gorm.DB, tenant uint64) (identity.Seats, error) {
				s, err := appcatalogimpl.SeatsOf(tx, tenant, time.Now())
				return identity.Seats{Limited: s.Limited, Total: s.Total, Paid: s.Paid}, err
			})
			// Who pays for the Personal plan themselves (79b-3)
			identity.SetPaysPersonal(func(tx *gorm.DB, user uint64) (bool, error) {
				return appcatalogimpl.PersonalPays(tx, user, time.Now())
			})
			// Who may do what only an application's named users may (88j-5)
			reg := appCatalogEnv.reg
			authz.SetSeats(func(tenant, user uint64, app string) string {
				p, ok := catalog.Find(reg, app)
				switch {
				case !ok: // a deployment without the application asks for none
					return ""
				case !authz.HasApp(tenant, app):
					return fmt.Sprintf("This needs %s, which is not installed here. An owner can install it in Administration › Tenants › Applications.", p.Title)
				case !k.Seated(tenant, user, app):
					return fmt.Sprintf("Only this business's %s users may do this. An owner names them in Administration › Tenants › Applications.", p.Title)
				}
				return ""
			})
			return nil
		},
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

// appsChanged tells, until ctx ends, that offers or what is paid for changed.
func (e *Env) appsChanged(ctx context.Context) (<-chan struct{}, error) {
	out := make(chan struct{}, 1)
	nc := e.servicesConn()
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
}

// everyTenants are the library apps seeded in every tenant, whatever it is
// offered: they are never held.
var everyTenants = []string{"assignments", "people", "tasks", "timetrack"}

func appCatalogDeps() appcatalogimpl.Deps {
	env := appCatalogEnv.env
	r := env.RecordDeps()
	return appcatalogimpl.Deps{Projections: r.Projections, Bus: r.Bus, Till: appcatalogimpl.Till{Prices: env.pricesOf, Connection: env.sellersStripe, Stripe: env.sellerStripe}, Left: func(ctx context.Context, tenant uint64, reason, text string) error {
		return signup.Left(ctx, env.SignUp(), tenant, reason, text)
	}, Registry: appCatalogEnv.reg, Policy: authz.Installed(),
		Tenant: func(ctx context.Context, tenant uint64) (bool, error) {
			var n int64
			err := env.Identity.DB.WithContext(ctx).Model(&identity.Tenant{}).Where("id = ?", tenant).Count(&n).Error
			return n > 0, err
		},
		TenantMade: func(ctx context.Context, tenant uint64) (time.Time, error) {
			var t identity.Tenant
			err := env.Identity.DB.WithContext(ctx).Select("created_at").Where("id = ?", tenant).Limit(1).Find(&t).Error
			return t.CreatedAt, err
		},
		Goes: func(ctx context.Context, tenant uint64) (time.Time, error) {
			var s identity.SignUp
			err := env.Identity.DB.WithContext(ctx).Where("tenant_id = ? AND warned > 0 AND remove_on IS NOT NULL AND lifted_at IS NULL", tenant).Limit(1).Find(&s).Error
			if err != nil || s.RemoveOn == nil {
				return time.Time{}, err
			}
			return *s.RemoveOn, nil
		},
		Member: func(ctx context.Context, tenant, user uint64) (bool, error) {
			var n int64
			err := env.Identity.DB.WithContext(ctx).Model(&identity.Membership{}).Where("tenant_id = ? AND user_id = ? AND kind = ?", tenant, user, identity.KindMember).Count(&n).Error
			return n > 0, err
		},
		Covered: func(ctx context.Context, tenant uint64) (bool, error) {
			return identity.PersonalCovered(env.Identity.DB.WithContext(ctx), tenant)
		},
		Changed: func() {
			if nc := env.servicesConn(); nc != nil {
				_ = nc.Publish(catalog.ChangedSubject, nil)
			}
		},
		Always: everyTenants,
		End: func(ctx context.Context, tenant uint64) error {
			resp := tenantproxy.Use(env.Services(), func() tenantservice.Service {
				return tenantimpl.CreateService(tenantimpl.WithDB(env.Identity.DB))
			}).Delete(tenantservice.DeleteArgs{ServiceArgs: deploymentArgs(ctx), TenantID: tenant, Unpaid: true})
			if resp.Common.Code >= 300 {
				return logging.In("apps").Errorf("%s", resp.Common.Message)
			}
			return nil
		},
		Selling: func(ctx context.Context, seller uint64) (appcatalogservice.Shop, error) {
			return selling.Shop(ctx, env.RecordDeps(), seller)
		},
		Billing: func(ctx context.Context, seller uint64, graph string, inputs map[string]any) (map[string]any, error) {
			return selling.Run(ctx, env.RecordDeps(), env.Engine, seller, graph, inputs)
		},
		PayLink: func(ctx context.Context, seller uint64, subscription, customer, item string, ended bool) (string, error) {
			back := env.Connections().PublicBase
			if back != "" {
				back = strings.TrimRight(back, "/") + "/workbench"
			}
			return selling.PayLink(ctx, env.RecordDeps(), env.Engine, seller, subscription, customer, item, back, ended)
		},
		Base: func() string { return strings.TrimRight(env.Connections().PublicBase, "/") },
	}
}

// AppCatalog is the application catalog's service, once serve has made the
// application database and the live core.
func AppCatalog() appcatalogservice.Service {
	return appcatalogproxy.Use(appCatalogEnv.env.Services(), func() appcatalogservice.Service {
		return appcatalogimpl.CreateService(appcatalogimpl.WithDB(appCatalogEnv.env.Identity.DB), appcatalogimpl.WithDeps(appCatalogDeps))
	})
}

// AppIncluded tells whether a tenant has the use of an app: a person
// offered it, or a subscription that is paid includes it, itself or in a
// bundle (forge 88j-2). Ask it rather than for a bundle by name.
func AppIncluded(ctx context.Context, tenant uint64, app string) (bool, error) {
	resp := AppCatalog().Includes(appcatalogservice.IncludesArgs{
		ServiceArgs: foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}, TenantID: tenant, App: app})
	if resp.Common.Code >= 300 {
		return false, logging.In("apps").Errorf("%s", resp.Common.Message)
	}
	return resp.Included, nil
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
