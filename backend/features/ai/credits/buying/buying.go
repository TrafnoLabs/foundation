// Package buying sells prepaid AI credits by card (forge 250b-4,
// documentation/Usage.md › Buying AI credits). The tenant that sells the
// applications sells them too, through its Billing and its Stripe
// connection: a sale is a billingCreditSale there, kept by Billing's own
// graphs from what Stripe says. Every process follows the sales that are
// paid, or whose money went back, and brings the buyer's credits in step.
package buying

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

var log = logging.In("ai").Tags("credits", "buying")

const (
	source  = "ai.credits"
	billing = "billing"
	entity  = "billingCreditSale"
	// sellGraph is in a Billing that can sell credits.
	sellGraph = "fn-billing-sellCredits"

	// SectionID is the setting that turns selling on.
	SectionID = "ai.creditSales"
	// Query is the live query of what can be bought.
	Query = "ai.creditShop"
	// BuyCall begins a purchase. No model has it as a tool: only a person
	// spends money.
	BuyCall = "aiCredits.buy"

	// Pack is the credits sold at once, and PackCents what they cost: a
	// credit is a cent.
	Pack      = 1000
	PackCents = 1000
	// MostPacks is how many a purchase may be of.
	MostPacks = 20

	// Path is where the payment pages are: under /api, where the session's
	// cookie reaches.
	Path = "/api/v1/ai/credits"
)

// Settings is the ai.creditSales section.
type Settings struct {
	Sell bool `json:"sell"`
}

// Deps are what selling needs.
type Deps struct {
	Records data.Deps
	Credits credits.Deps
	// Seller is the tenant that sells, 0 for nobody.
	Seller func(ctx context.Context) (uint64, error)
	// Sells is the setting.
	Sells func(ctx context.Context) bool
	// Run runs one of the seller's Billing graphs as its Billing.
	Run func(ctx context.Context, seller uint64, graph string, inputs map[string]any) (map[string]any, error)
	// Call asks the seller's Stripe connection.
	Call func(args features.ServiceArgs, c connectors.Call) (json.RawMessage, *connectors.Error)
	// Base is this server's public address, "" when it was not told.
	Base string
	// Changed tells that the setting, or who sells, may have changed.
	Changed func(ctx context.Context) (<-chan struct{}, error)
	// Owners are the people to tell in a tenant.
	Owners func(ctx context.Context, tenant uint64) ([]uint64, error)
	// Working is false while a restored server's work is held.
	Working func() bool
	// Every is how often to look all the same; 0 is a minute.
	Every time.Duration
}

// Offer is what a tenant's people can buy.
type Offer struct {
	Credits int64 `json:"credits"` // in a pack
	Dollars int64 `json:"dollars"` // what a pack costs
	Most    int   `json:"most"`    // packs at once
}

// Shop is what the caller sees of it.
type Shop struct {
	// Offer is null where nothing can be bought, and for a tenant that uses
	// AI without a limit.
	Offer *Offer `json:"offer"`
	// May is whether the caller may buy for their tenant.
	May bool `json:"may"`
	// Metered is whether this server counts credits, so that selling them
	// means something; Sell is the setting and Problem what keeps it from
	// working. The three are for who gives credits alone.
	Metered bool   `json:"metered"`
	Sell    bool   `json:"sell"`
	Problem string `json:"problem"`
}

func service(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
}

func text(r data.Record, field string) string {
	var s string
	if json.Unmarshal(r[field], &s) != nil {
		return ""
	}
	return s
}

func number(r data.Record, field string) int64 {
	var n float64
	_ = json.Unmarshal(r[field], &n)
	return int64(n)
}

// ready is the seller, or what is missing before it can sell credits.
func (d Deps) ready(ctx context.Context) (seller uint64, problem string, err error) {
	seller, err = d.Seller(ctx)
	switch {
	case err != nil:
		return 0, "", err
	case seller == 0:
		return 0, "Choose who sells the applications first.", nil
	case d.Base == "":
		return seller, "This server was not told its public address (serve --public-url), where Stripe sends people back to.", nil
	}
	in, ok := installs.Running(ctx, d.Records.Projections, seller, billing)
	if !ok {
		return seller, "The tenant that sells has no Billing.", nil
	}
	if _, ok := in.Version.Graphs[sellGraph]; !ok {
		return seller, "The Billing of the tenant that sells is too old for this: press Update on it in Administration › Tenants › Applications.", nil
	}
	b, _, err := data.Get(service(ctx, seller), d.Records, "billingSettings", "business")
	switch {
	case err != nil:
		return seller, "", err
	case b == nil || text(b, "stripeConnection") == "":
		return seller, "The tenant that sells has no Stripe connection in its Billing settings.", nil
	case !strings.EqualFold(text(b, "currency"), "usd"):
		return seller, "AI credits are sold in US dollars only, and the tenant that sells has another currency in its Billing settings.", nil
	}
	return seller, "", nil
}

// Open tells whether credits can be bought.
func (d Deps) Open(ctx context.Context) bool {
	if d.Sells == nil || !d.Sells(ctx) {
		return false
	}
	_, problem, err := d.ready(ctx)
	return err == nil && problem == ""
}

// May is whether the caller may pay for their tenant.
func May(args features.ServiceArgs) error {
	resource := authz.Tenant(args.Principal)
	return authz.Check(args.Context(), args.Principal, "app.install", resource).Err("app.install", resource)
}

// Look is what the caller can buy.
func (d Deps) Look(args features.ServiceArgs) (Shop, error) {
	ctx, out := args.Context(), Shop{}
	if args.Principal.Guest || !d.Credits.Here(ctx) {
		return out, nil
	}
	seller, problem, err := d.ready(ctx)
	if err != nil {
		return out, log.Wrap(err)
	}
	sell := d.Sells(ctx)
	if credits.May(args) == nil {
		out.Metered, out.Sell, out.Problem = true, sell, problem
	}
	if !sell || problem != "" || seller == 0 {
		return out, nil
	}
	a, err := d.Credits.Read(ctx, args.Principal.TenantID)
	if err != nil || a.Free {
		return out, err
	}
	out.Offer, out.May = &Offer{Credits: Pack, Dollars: PackCents / 100, Most: MostPacks}, May(args) == nil
	return out, nil
}

// Buy begins a purchase and gives the address where it is paid: a page of
// ours with Stripe's form in it, or Stripe's own page.
func (d Deps) Buy(args features.ServiceArgs, packs int, form bool) (string, error) {
	ctx := args.Context()
	if err := May(args); err != nil {
		return "", log.Code("may_not_buy").Errorf("only an owner or administrator of your tenant can buy AI credits")
	}
	if packs < 1 || packs > MostPacks {
		return "", log.Code("bad_packs").Errorf("buy from 1 to %d packs at once", MostPacks)
	}
	shop, err := d.Look(args)
	if err != nil {
		return "", err
	}
	if shop.Offer == nil {
		return "", log.Code("not_sold").Errorf("AI credits cannot be bought here now")
	}
	seller, err := d.Seller(ctx)
	if err != nil {
		return "", log.Wrap(err)
	}
	tenant := args.Principal.TenantID
	name, buyer := "", ""
	l, err := d.Credits.Tenants(ctx)
	if err != nil {
		return "", log.Wrap(err)
	}
	if i := slices.IndexFunc(l, func(t credits.Named) bool { return t.ID == strconv.FormatUint(tenant, 10) }); i >= 0 {
		name = l[i].Name
	}
	if d.Credits.Person != nil {
		buyer = d.Credits.Person(ctx, args.Principal.UserID)
	}
	sale := strconv.FormatUint(features.NewTSID(), 10)
	res, err := d.Run(ctx, seller, sellGraph, map[string]any{"sale": sale, "tenant": strconv.FormatUint(tenant, 10), "tenantName": name, "buyer": buyer,
		"credits": packs * Pack, "cents": packs * PackCents, "form": form, "returnUrl": d.Base + Path + "/thanks", "cancelUrl": d.Base + Path + "/unpaid"})
	if err != nil {
		// why is the seller's to know, in the log
		log.With("sale", sale).Error(ctx, err, "AI credits cannot be sold")
		return "", log.Code("not_sold").Errorf("the payment page cannot be made now: try again in a moment")
	}
	page, _ := res["page"].(map[string]any)
	if url, _ := page["url"].(string); strings.HasPrefix(url, "https://") {
		return url, nil
	}
	return Path + "/pay/" + sale, nil
}

// Contribute registers the setting, the query and the call.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: SectionID, Order: 116, Source: source},
		Title:       "Selling AI credits",
		Description: "Whether tenants can buy more AI credits by card, from the tenant that sells the applications (Administration › Application catalog › Subscriptions).",
		Category:    []string{"AI"},
		Scopes:      []string{"app"},
		Schema:      json.RawMessage(`{"type":"object","properties":{"sell":{"type":"boolean","title":"Sell AI credits by card","description":"An owner or administrator of a tenant with a limit can then buy packs of 1,000 credits for $10 in Account › AI. The money goes to the Stripe account of the tenant that sells the applications."}}}`),
		Defaults:    json.RawMessage(`{"sell":false}`),
		Version:     1,
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: Query, Source: source}, Title: "AI credits for sale",
		Description: "What AI credits the caller's tenant can buy by card: {offer: {credits (in a pack), dollars (what a pack costs), most (packs at once)} or null where none can be bought, may (whether the caller may buy)}, and for who gives credits {metered, sell (whether they are sold), problem (what keeps them from being sold)}.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			d, ctx, args := deps(), f.Context(), f.Args()
			if args.Principal.Guest || !d.Credits.Here(ctx) {
				f.Snapshot(Shop{}, nil)
				<-ctx.Done()
				return nil
			}
			changed, err := d.Changed(ctx)
			if err != nil {
				return err
			}
			// the seller's Billing may be updated, or set up, meanwhile
			tick := time.NewTicker(20 * time.Second)
			defer tick.Stop()
			last := ""
			for {
				v, err := deps().Look(args)
				if err != nil {
					return err
				}
				if raw, _ := json.Marshal(v); string(raw) != last {
					last = string(raw)
					f.Snapshot(v, nil)
				}
				select {
				case <-ctx.Done():
					return nil
				case <-changed:
				case <-tick.C:
				}
			}
		},
	})
	input := json.RawMessage(`{"type":"object","properties":{"packs":{"type":"integer","description":"How many packs of 1,000 credits"}},"required":["packs"]}`)
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: BuyCall, Source: source}, Title: "Buy AI credits",
		Description: "Begins buying packs of AI credits for the caller's tenant ({packs}) and ends with one result event {url}, where they are paid by card. The credits are added once Stripe says they are paid.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			if err := tools.CheckArgs(input, c.Args); err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Wrap(err))
			}
			var a struct {
				Packs int `json:"packs"`
			}
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Wrap(err))
			}
			url, err := deps().Buy(c.ServiceArgs, a.Packs, true)
			if err != nil {
				return c.Fail(http.StatusBadRequest, log.Wrap(err))
			}
			c.Emit("result", map[string]any{"url": url})
			return nil
		},
	})
}
