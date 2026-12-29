package wiring

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	core "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	recordsdata "github.com/SgtFlame/foundation/backend/features/records/data"
)

// What other features say stops a tenant from becoming somebody's personal
// side (forge 79a-1): a business's subscription, or a shop that is open.
func init() {
	Register(Feature{
		Name: "personal",
		Contribute: func(_ *extensions.Registry, env *Env) error {
			if env == nil {
				return nil
			}
			identity.SetPersonalBlocker("subscription", env.subscribed)
			identity.SetPersonalBlocker("seller", env.sells)
			identity.SetPersonalBlocker("shop", env.shopOpen)
			return nil
		},
	})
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
	args := core.ServiceArgs{Ctx: ctx, Principal: core.ServicePrincipal(tenant)}
	r, err := recordsdata.Find(args, d, recordsdata.Query{Entity: "storeShop", Where: map[string]json.RawMessage{"open": json.RawMessage("true")}, Limit: 1})
	if err != nil || len(r.Records) == 0 {
		return "", err
	}
	return "Its shop is open. Close the shop first", nil
}
