package usage

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/authz"
)

// Credits is the currency of what a tenant's prepaid AI credits paid: a
// credit is 10 000 of its micros, a cent of what the tenant pays, so sums
// and budgets in dollars hold what it pays (forge 250b-2).
const Credits = "credits"

// hidden is the condition of a record whose cost its tenant is not told: it
// was made with the deployment's key, by a tenant that is not the
// deployment's own (tenant 1 and the root tenant, which pay the provider).
const hidden = "(key_source = '" + KeyCredits + "' OR (key_source = '" + KeyFree + "' AND tenant_id NOT IN (1, 3)))"

const (
	// ShownCost is the column of what a record cost, as its tenant may see
	// it: nothing where credits paid.
	ShownCost = "(CASE WHEN " + hidden + " THEN 0 ELSE cost_micros END)"
	// ShownMicros and ShownCurrency are its amount in the currency its
	// tenant paid in: credits, else money.
	ShownMicros   = "(CASE WHEN " + hidden + " THEN price_micros ELSE cost_micros END)"
	ShownCurrency = "(CASE WHEN " + hidden + " THEN '" + Credits + "' ELSE currency END)"
)

// SeesCost reports whether the caller may see what calls paid with credits
// cost the deployment: who gives them.
func SeesCost(args features.ServiceArgs) bool {
	return authz.Check(args.Context(), args.Principal, "aiCredits.give", "app").Err("aiCredits.give", "app") == nil
}

// Hidden reports whether the record's cost is not its tenant's to know.
func (r Record) Hidden() bool {
	return r.KeySource == KeyCredits || r.KeySource == KeyFree && !paysItself(r.TenantID)
}

// Shown is the record as its tenant may see it: in credits where they paid.
func (r Record) Shown() Record {
	if r.Hidden() {
		r.CostMicros, r.Currency = r.PriceMicros, Credits
	}
	return r
}

func paysItself(tenant uint64) bool {
	return tenant == features.LocalTenantID || tenant == features.RootTenantID
}

// Cost is what a chat call's tenant paid for it: credits where the call
// says so, else its price in the catalog.
func Cost(p aisettings.Pricing, t aisettings.Tokens, charged int64, currency string) (micros int64, in string) {
	if currency != "" {
		return charged, currency
	}
	if in = p.Currency; in == "" {
		in = "USD"
	}
	return p.CostMicros(t), in
}
