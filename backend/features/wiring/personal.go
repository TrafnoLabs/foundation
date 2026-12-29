package wiring

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	recordsdata "github.com/SgtFlame/foundation/backend/features/records/data"
)

// What other features say stops a tenant from becoming somebody's personal
// side (forge 79a-1): a business's subscription, or a shop that is open.
func init() {
	Register(Feature{
		Name: "personal",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			config.Sections.Register(reg, personalSettings)
			if env == nil {
				return nil
			}
			identity.SetPersonalOn(env.personalOn)
			identity.SetPersonalNews(func(ctx context.Context, user uint64, what string) {
				ctx = context.WithoutCancel(ctx)
				go func() {
					ctx, cancel := context.WithTimeout(ctx, time.Minute)
					defer cancel()
					env.tellPersonal(ctx, user, what)
				}()
			})
			identity.SetPersonalBlocker("subscription", env.subscribed)
			identity.SetPersonalBlocker("seller", env.sells)
			identity.SetPersonalBlocker("shop", env.shopOpen)
			return nil
		},
	})
}

// personalSettings says whether personal tenants are made here (forge 79a-2):
// off until whoever looks after the server turns it on, since a business's
// own server has no use for them.
var personalSettings = config.Section{
	Descriptor:  extensions.Descriptor{ID: "identity.personal", Order: 122, Source: "identity"},
	Title:       "Personal tenants",
	Description: "Whether people may make a tenant that is their own, kept apart from every business: at most three people are in it, and nobody who looks after this server can open it. Turned off, those there are stay as they are, and no more are made.",
	Category:    []string{"System", "Sign-in"},
	Scopes:      []string{"app"},
	Schema:      json.RawMessage(`{"type":"object","properties":{"enabled":{"type":"boolean","title":"Let people have a personal tenant","description":"They make it in Account › Tenants"},"monthlyCredits":{"type":"integer","title":"AI credits each month","description":"What each person who is paid for in one has for themselves every month, used before credits that were bought. 0 gives none","min":0,"max":100000}}}`),
	Defaults:    json.RawMessage(`{"enabled":false,"monthlyCredits":100}`),
	Version:     1,
}

type personalConfig struct {
	Enabled        bool  `json:"enabled"`
	MonthlyCredits int64 `json:"monthlyCredits"`
}

func (e *Env) personalOn(ctx context.Context) bool {
	if e.Config == nil {
		return false
	}
	s, err := config.Read[personalConfig](e.Config, deploymentArgs(ctx), personalSettings.ID)
	return err == nil && s.Enabled
}

var entitled = &credits.Entitled{} // one per process

// monthlyCredits is how many AI credits the user has each month in the
// tenant (forge 79b-5): only in a personal one, where they are paid for.
func (e *Env) monthlyCredits(ctx context.Context, tenant, user uint64) (int64, error) {
	covered, err := entitled.Ask(ctx, tenant, user, func(ctx context.Context, tenant, user uint64) (bool, error) {
		r := AppCatalog().Covers(appcatalogservice.CoversArgs{ServiceArgs: foundation.BackgroundArgs(ctx), TenantID: tenant, UserID: user})
		if r.Common.Code >= 300 {
			return false, accountLog.Errorf("%s", r.Common.Message)
		}
		return r.Covered, nil
	})
	if err != nil || !covered {
		return 0, err
	}
	s, err := config.Read[personalConfig](e.Config, deploymentArgs(ctx), personalSettings.ID)
	return s.MonthlyCredits, err
}

// tellPersonal tells everybody in the user's personal sides that an
// administrator changed how their account signs in.
func (e *Env) tellPersonal(ctx context.Context, user uint64, what string) {
	if e.Identity == nil || e.Records == nil {
		return
	}
	sides, err := identity.PersonalPeople(ctx, e.Identity.DB, user)
	if err != nil {
		accountLog.With("userId", user).Warn(ctx, "the people of a personal tenant were not told of a change to an account: %v", err)
		return
	}
	title, body := personalNews(identity.UserName(ctx, e.Identity.DB, user), what)
	for tenant, people := range sides {
		factors.Keeper{DB: e.Identity.DB}.TellPrivately(ctx, people, title, body)
		n := notifications.Notification{Kind: "account", Title: title, Body: body}
		for _, p := range people {
			n.Recipients = append(n.Recipients, strconv.FormatUint(p, 10))
		}
		// Notify logs its own failures
		_, _ = notifications.Notify(foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}, e.RecordDeps(), n)
	}
}

func personalNews(name, what string) (title, body string) {
	did := map[string]string{
		identity.NewPassword:  "set a new password for the account of " + name,
		identity.NewEmail:     "changed the email address of the account of " + name,
		identity.NoSecondStep: "took away the second steps of the account of " + name,
	}[what]
	return "An administrator changed how " + name + " signs in",
		"Somebody who looks after this server " + did + ". Whoever signs in to that account can open this personal tenant. If " + name + " did not ask for it, change the password in Account › Security and ask who did it."
}

// subscribed: applications are paid for here, or still work because they
// were.
func (e *Env) subscribed(ctx context.Context, tenant uint64) (string, error) {
	if e.Identity == nil {
		return "", nil
	}
	var all []catalog.Entitlement
	if err := e.Identity.DB.WithContext(ctx).Where("tenant_id = ?", tenant).Find(&all).Error; err != nil {
		return "", err
	}
	if slices.ContainsFunc(all, func(x catalog.Entitlement) bool {
		s, _ := x.Standing(time.Now())
		return s == catalog.StandingPaid || s == catalog.StandingGrace
	}) {
		return "It has a business's subscription. End it, or wait until it has ended", nil
	}
	return "", nil
}

// sells: other tenants' subscriptions are paid to this one.
func (e *Env) sells(ctx context.Context, tenant uint64) (string, error) {
	if e.Identity == nil {
		return "", nil
	}
	var n int64
	err := e.Identity.DB.WithContext(ctx).Model(&catalog.Entitlement{}).Where("seller_id = ?", tenant).Count(&n).Error
	if err != nil || n == 0 {
		return "", err
	}
	return "It sells subscriptions to others", nil
}

// shopOpen: strangers buy here.
func (e *Env) shopOpen(ctx context.Context, tenant uint64) (string, error) {
	d := e.RecordDeps()
	if d.Projections == nil || !authz.HasApp(tenant, "store") {
		return "", nil
	}
	args := foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}
	r, err := recordsdata.Find(args, d, recordsdata.Query{Entity: "storeShop", Where: map[string]json.RawMessage{"open": json.RawMessage("true")}, Limit: 1})
	if err != nil || len(r.Records) == 0 {
		return "", err
	}
	return "Its shop is open. Close the shop first", nil
}
