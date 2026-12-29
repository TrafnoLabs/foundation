package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/selling"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/payments"
	"github.com/SgtFlame/foundation/backend/features/signup"
)

// signUpCustomerGraph makes or finds who pays in the seller's Billing, and
// says what they are charged through.
const signUpCustomerGraph = "fn-billing-signUpCustomer"

// readiness is whether a card can be taken, asked of Billing at most once
// a minute in each process, whatever visitors do.
var readiness struct {
	sync.Mutex
	of  string
	at  time.Time
	why error
}

// signUpShop is how a sign-up takes a card and becomes a workspace (forge
// 88k-3).
func (e *Env) signUpShop() signup.Shop {
	return signup.Shop{
		Ready: e.signUpReady,
		Customer: func(ctx context.Context, c signup.Customer) (signup.Account, error) {
			return e.signUpAccount(ctx, map[string]any{"id": c.ID, "name": c.Name, "person": c.Person, "email": c.Email, "items": c.Items})
		},
		Stripe: e.sellerStripe,
		Reserve: func(a appcatalogservice.ReserveArgs) appcatalogservice.ReserveResponse {
			return AppCatalog().Reserve(a)
		},
		Join: func(a appcatalogservice.JoinPurchaseArgs) appcatalogservice.JoinPurchaseResponse {
			return AppCatalog().JoinPurchase(a)
		},
		Make:   func(a invitationservice.SignUpArgs) invitationservice.SignUpResponse { return Invitations().SignUp(a) },
		Unmake: func(a invitationservice.CancelArgs) invitationservice.CancelResponse { return Invitations().Cancel(a) },
		Credits: func(ctx context.Context, tenant uint64, dollars float64, key string) error {
			_, err := credits.Give(deploymentArgs(ctx), e.AICredits(), tenant, int64(math.Round(dollars*100)), nil, "Free trial", key)
			return err
		},
		TakeBack: func(ctx context.Context, tenant uint64, key string) error {
			if !e.AICredits().Here(ctx) { // none are counted here
				return nil
			}
			return credits.TakeBack(deploymentArgs(ctx), e.AICredits(), tenant, key, "Free trial over")
		},
		GiveBack: func(ctx context.Context, tenant uint64, key string) error {
			if !e.AICredits().Here(ctx) { // none are counted here
				return nil
			}
			return credits.GiveBack(deploymentArgs(ctx), e.AICredits(), tenant, key, "Free trial paid for after all")
		},
		Trial: func(ctx context.Context, tenant uint64) (*appcatalogservice.Trial, error) {
			resp := AppCatalog().Standing(appcatalogservice.StandingArgs{ServiceArgs: ofTenant(ctx, tenant), TenantID: tenant})
			if resp.Common.Code >= 300 {
				return nil, signUpLog.Errorf("%s", resp.Common.Message)
			}
			return resp.Trial, nil
		},
		Cancel: func(a appcatalogservice.CancelTrialArgs) appcatalogservice.CancelTrialResponse {
			a.ServiceArgs = ofTenant(a.Context(), a.TenantID)
			return AppCatalog().CancelTrial(a)
		},
		Owners: func(ctx context.Context, tenant uint64) ([]uint64, error) {
			return selling.Owners(authz.Installed())(ctx, tenant)
		},
		Over: func(ctx context.Context, tenant uint64, subscription string) (bool, error) {
			resp := AppCatalog().Standing(appcatalogservice.StandingArgs{ServiceArgs: ofTenant(ctx, tenant), TenantID: tenant})
			if resp.Common.Code >= 300 {
				return false, signUpLog.Errorf("%s", resp.Common.Message)
			}
			return resp.Trial == nil && slices.ContainsFunc(resp.Stopped, func(x appcatalogservice.Stopped) bool {
				return x.Subscription == subscription && x.Paid.Standing == catalog.StandingStopped
			}), nil
		},
		Delete: func(ctx context.Context, tenant uint64, removeAt time.Time) error {
			resp := e.tenants().Delete(tenantservice.DeleteArgs{ServiceArgs: deploymentArgs(ctx), TenantID: tenant, RemoveAt: removeAt})
			if resp.Common.Code >= 300 {
				return signUpLog.Errorf("%s", resp.Common.Message)
			}
			return nil
		},
		Alarm: e.tellAdministrators,
	}
}

// sellerStripe calls an operation of payments.stripe@1 as the seller's
// Billing.
func (e *Env) sellerStripe(ctx context.Context, seller uint64, connection, operation string, args any) (json.RawMessage, *connectors.Error) {
	dp := e.Connectors().Dispatcher
	if dp == nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "there is no connector bus here")
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "%v", err)
	}
	as := foundation.ServiceArgs{Ctx: ctx, Principal: foundation.AppPrincipal(seller, "billing")}
	return dp.Call(as, connectors.Call{Contract: payments.ContractRef, Operation: operation, Connection: connection, Args: raw})
}

// ofTenant are the server's own args in a tenant.
func ofTenant(ctx context.Context, tenant uint64) foundation.ServiceArgs {
	return foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}
}

func (e *Env) signUpAccount(ctx context.Context, inputs map[string]any) (signup.Account, error) {
	var a signup.Account
	sale := AppCatalog().SignUpOffers(appcatalogservice.SignUpOffersArgs{ServiceArgs: deploymentArgs(ctx)})
	if sale.Common.Code >= 300 {
		return a, signUpLog.Errorf("%s", sale.Common.Message)
	}
	out, err := selling.Run(ctx, e.RecordDeps(), e.Engine, sale.Seller, signUpCustomerGraph, inputs)
	if err != nil {
		return a, err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return a, signUpLog.Wrap(err)
	}
	return a, signUpLog.Wrap(json.Unmarshal(raw, &a))
}

// pricesOf are Stripe's prices of items the deployment sells, at the rates
// they have now, and the connection they are charged on.
func (e *Env) pricesOf(ctx context.Context, items []appcatalogservice.SaleItem) (string, map[string]string, error) {
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.Item
	}
	a, err := e.signUpAccount(ctx, map[string]any{"items": ids})
	if err != nil {
		return "", nil, err
	}
	out := map[string]string{}
	for _, it := range items {
		if out[it.Item] = a.Price(it); out[it.Item] == "" {
			return "", nil, signUpLog.Errorf("Stripe has no price of %s at %s", it.Item, it.Rate)
		}
	}
	return a.Shop.Connection, out, nil
}

// sellersStripe is the connection of whoever sells an item.
func (e *Env) sellersStripe(ctx context.Context, item string) (string, error) {
	a, err := e.signUpAccount(ctx, map[string]any{"items": []string{item}})
	if err != nil {
		return "", err
	}
	return a.Shop.Connection, nil
}

func (e *Env) signUpReady(ctx context.Context, items []string) error {
	items = slices.Clone(items)
	slices.Sort(items)
	of := strings.Join(items, " ")
	readiness.Lock()
	defer readiness.Unlock()
	if readiness.of == of && time.Since(readiness.at) < time.Minute {
		return readiness.why
	}
	// for everybody who asks in this minute, so not ended with one visitor
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	why := e.signUpSetUp(ctx, items)
	readiness.of, readiness.at, readiness.why = of, time.Now(), why
	return why
}

func (e *Env) signUpSetUp(ctx context.Context, items []string) error {
	if e.Connectors().Dispatcher == nil {
		return errors.New("this server has no connectors, so it cannot reach Stripe")
	}
	_, err := e.signUpAccount(ctx, map[string]any{"items": items})
	return err
}

// tellAdministrators notifies each super administrator, in the tenant they
// used last. The key makes it once.
func (e *Env) tellAdministrators(ctx context.Context, key, title, body string) {
	admins, err := identity.SuperAdmins(e.Identity.DB.WithContext(ctx))
	if err != nil {
		signUpLog.Error(ctx, signUpLog.Wrap(err), "administrators were not told: %s", title)
		return
	}
	for _, id := range admins {
		var u identity.User
		if err := e.Identity.DB.WithContext(ctx).First(&u, id).Error; err != nil || u.Disabled {
			continue
		}
		tenant, ok, err := identity.TenantFor(e.Identity.DB.WithContext(ctx), u, 0)
		if err != nil || !ok {
			continue
		}
		// Notify logs its own failures
		_, _ = notifications.Notify(foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(tenant)}, e.RecordDeps(),
			notifications.Notification{Recipients: []string{strconv.FormatUint(id, 10)}, Kind: "signUp", Title: title, Body: body, Key: key})
	}
}
