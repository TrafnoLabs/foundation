package credits

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/infra"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/SgtFlame/foundation/backend/features/usage"
)

// The live queries.
const (
	Query         = "ai.credits"
	AccountsQuery = "ai.creditAccounts"
)

// View is what a tenant's people see of its credits: never what they cost
// the deployment, nor its margin.
type View struct {
	// Metered is false where nothing is counted: a server of one's own.
	Metered bool `json:"metered"`
	// Own are the AI providers the caller uses with a key of their own or
	// their tenant's, which cost no credits.
	Own []string `json:"own"`
	// Free is a tenant that uses the deployment's keys without credits.
	Free bool `json:"free"`
	// Given, Left and Month are credits: all given, what is left, and what
	// this month used. Tenths of a credit are kept.
	Given  int64   `json:"given"`
	Left   float64 `json:"left"`
	Month  float64 `json:"month"`
	Grants []Added `json:"grants"`
	// Mine is what the caller has for themselves each month, in a personal
	// tenant where they are paid for (forge 79b-5).
	Mine *Mine `json:"mine,omitempty"`
}

// Mine is a person's AI of the month, in credits.
type Mine struct {
	Each int64     `json:"each"` // each month
	Left float64   `json:"left"`
	Next time.Time `json:"next"` // when it begins anew
}

// Added is a grant as the tenant sees it.
type Added struct {
	ID      string    `json:"id"`
	Credits int64     `json:"credits"`
	At      time.Time `json:"at"`
}

// Shown is a tenant's account as who gives credits sees it. Amounts are in
// millionths of the currency.
type Shown struct {
	Tenant string `json:"tenant"`
	Name   string `json:"name"`
	// Default is a tenant nothing was ever said about.
	Default bool    `json:"default"`
	Free    bool    `json:"free"`
	Margin  float64 `json:"margin"`
	Given   int64   `json:"given"` // credits
	Left    float64 `json:"left"`
	Month   float64 `json:"month"`
	// CostLeft is the most what is left can cost the deployment.
	CostLeft int64   `json:"costLeft"`
	Grants   []Grant `json:"grants"`
}

// credits is an amount as credits, in tenths, rounded down.
func credits(micros int64) float64 { return math.Floor(float64(micros)*10/Micros) / 10 }

// spent is an amount used as credits, in tenths, rounded up, so it and what
// is left add to what was given.
func spent(micros int64) float64 { return math.Ceil(float64(micros)*10/Micros) / 10 }

var providerIDs = []string{aisettings.ProviderGemini, aisettings.ProviderAnthropic, aisettings.ProviderOpenAI, aisettings.ProviderAzure, aisettings.ProviderLocal}

// Look is the caller's view of their tenant's credits.
func Look(args features.ServiceArgs, d Deps) (View, error) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	v := View{Own: []string{}, Grants: []Added{}}
	if args.Principal.Guest || !d.Here(ctx) {
		return v, nil
	}
	v.Metered = true
	for _, id := range providerIDs {
		w, err := d.Whose(ctx, args.Principal, id)
		if err != nil {
			return v, log.Wrap(err)
		}
		if w == usage.KeyOwn {
			v.Own = append(v.Own, id)
		}
	}
	a, err := d.Read(ctx, tenant)
	if err != nil {
		return v, err
	}
	v.Free = a.Free
	b, err := d.Balance(ctx, a, tenant)
	if err != nil {
		return v, err
	}
	m, err := d.Month(ctx, args.Principal)
	if err != nil {
		return v, err
	}
	if m.Limit > 0 && !a.Free {
		v.Mine = &Mine{Each: m.Limit / Micros, Left: credits(m.Left + m.Held), Next: m.Next}
	}
	// What calls under way hold is not used yet: shown, it would come back
	v.Given, v.Left, v.Month = a.Credits, credits(max(0, b.Left+b.Held)), spent(b.Month)
	for _, g := range slices.Backward(a.Grants) {
		if g.Credits == 0 { // a refund when none were left
			continue
		}
		v.Grants = append(v.Grants, Added{ID: g.ID, Credits: g.Credits, At: g.At})
	}
	return v, nil
}

// InCredits reports whether a principal's AI use is told in credits: their
// tenant pays with them, and has some left or no key of its own. A tenant
// with both cannot tell its amounts apart, and one in dollars would say what
// a credit buys.
func (d Deps) InCredits(ctx context.Context, p features.Principal) bool {
	v, err := Look(features.ServiceArgs{Ctx: ctx, Principal: p}, d)
	return err == nil && v.Metered && !v.Free && (v.Left > 0 || v.Mine != nil && v.Mine.Left > 0 || len(v.Own) == 0)
}

func (d Deps) shown(ctx context.Context, t Named) (Shown, error) {
	id, _ := strconv.ParseUint(t.ID, 10, 64)
	a, err := d.Read(ctx, id)
	if err != nil {
		return Shown{}, err
	}
	b, err := d.Balance(ctx, a, id)
	if err != nil {
		return Shown{}, err
	}
	left := max(0, b.Left+b.Held)
	return Shown{Tenant: t.ID, Name: t.Name, Default: a.Seq == 0, Free: a.Free, Margin: a.margin(), Given: a.Credits, Left: credits(left), Month: spent(b.Month),
		CostLeft: int64(float64(left) * (1 - a.margin()/100)), Grants: append([]Grant{}, a.Grants...)}, nil
}

// Accounts are every tenant's, for who gives credits.
func Accounts(args features.ServiceArgs, d Deps) ([]Shown, error) {
	out := []Shown{}
	if May(args) != nil || !d.Here(args.Context()) {
		return out, nil
	}
	l, err := d.Tenants(args.Context())
	if err != nil {
		return nil, log.Wrap(err)
	}
	for _, t := range l {
		if id, _ := strconv.ParseUint(t.ID, 10, 64); exempt(id) {
			continue
		}
		s, err := d.shown(args.Context(), t)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// changes tells that what tenants were given or used changed: tenant's
// alone with what the user used, or everybody's for 0.
func (d Deps) changes(ctx context.Context, tenant, user uint64) (<-chan struct{}, error) {
	out := make(chan struct{}, 1)
	tell := func() {
		select {
		case out <- struct{}{}:
		default:
		}
	}
	key := "*"
	if tenant != 0 {
		key = idOf(tenant)
	}
	records, err := d.Records.Projections.Updates(ctx, features.RootTenantID, "records.record", Entity+"."+key)
	if err != nil {
		return nil, err
	}
	counted, err := d.Counts.Follow(ctx, d.bucket)
	if err != nil {
		return nil, err
	}
	var tenants <-chan struct{}
	if tenant == 0 && d.TenantsChanged != nil {
		if tenants, err = d.TenantsChanged(ctx); err != nil {
			return nil, err
		}
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-records:
				if !ok {
					records = nil
				}
			case k := <-counted:
				if tenant != 0 && k != key && k != personKey(user) && k != keywatch.All {
					continue
				}
			case <-tenants:
			}
			tell()
		}
	}()
	return out, nil
}

// follow sends what compute gives, and again when it may have changed, at
// most once a second. Of a person's month it looks each minute too, since it
// ends, and they may be paid for or not any more, with nothing told here.
func follow(f live.Feed, d Deps, tenant, user uint64, compute func() (any, error)) error {
	ctx := f.Context()
	changed, err := d.changes(ctx, tenant, user)
	if err != nil {
		return err
	}
	last := ""
	for {
		v, err := compute()
		if err != nil {
			return err
		}
		if raw, _ := json.Marshal(v); string(raw) != last {
			last = string(raw)
			f.Snapshot(v, nil)
		}
		var minute <-chan time.Time
		if user != 0 && d.Monthly != nil {
			minute = time.After(time.Minute)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
		case <-minute:
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}

// Contribute registers the credits' access, queries, tools and calls.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	ContributeAccess(reg)
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: Query, Source: source}, Title: "AI credits",
		Description: "What the caller's tenant has of AI credits, which its calls on Axiom's own AI keys use: {metered (false where nothing is counted), own (the AI providers the caller uses with a key of their own, which use no credits), free (no limit), given, left, month (used this month), grants: [{id, credits, at}] newest first, mine: {each, left, next} (what the caller has for themselves every month, used first, and when it begins anew; only in a personal tenant)}.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			d, args := deps(), f.Args()
			if args.Principal.Guest || !d.Here(f.Context()) {
				f.Snapshot(View{Own: []string{}, Grants: []Added{}}, nil)
				<-f.Context().Done()
				return nil
			}
			return follow(f, d, args.Principal.TenantID, personOf(args.Principal), func() (any, error) { return Look(args, d) })
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: AccountsQuery, Source: source}, Title: "Tenants' AI credits",
		Description: "Every tenant's AI credits, for a super administrator: {metered, accounts: [{tenant, name, default (nothing was ever said about it), free (no limit), margin (percent), given, left, month (credits), costLeft (the most what is left can cost, in millionths of a dollar), grants: [{id, credits, note, by, at}]}]}. Empty for anybody else.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			d, args := deps(), f.Args()
			if May(args) != nil || !d.Here(f.Context()) {
				f.Snapshot(map[string]any{"metered": false, "accounts": []Shown{}}, nil)
				<-f.Context().Done()
				return nil
			}
			return follow(f, d, 0, 0, func() (any, error) {
				l, err := Accounts(args, d)
				return map[string]any{"metered": true, "accounts": l}, err
			})
		},
	})
	for i, t := range creditTools(deps) {
		t.Order, t.Source = 760+i, source
		infra.RegisterToolAndCall(reg, t)
	}
}

const tenantArg = `"tenant":{"type":"string","description":"The tenant, by id or exact name"}`

func creditTools(deps func() Deps) []tools.Tool {
	type args struct {
		Tenant  string   `json:"tenant"`
		Dollars float64  `json:"dollars"`
		Margin  *float64 `json:"margin"`
		Note    string   `json:"note"`
		Key     string   `json:"key"`
		Free    *bool    `json:"free"`
	}
	tool := func(id, title, description string, effect tools.Effect, props, required string, run func(Deps, tools.Call, args, Named) (string, error)) tools.Tool {
		return tools.Tool{Descriptor: extensions.Descriptor{ID: id}, Title: title, Description: description, Effect: effect,
			Input: json.RawMessage(`{"type":"object","properties":{` + props + `},"required":[` + required + `]}`),
			Run: func(c tools.Call) (tools.Result, error) {
				a, err := tools.Decode[args](c)
				if err != nil {
					return tools.Result{}, err
				}
				if err := May(c.ServiceArgs); err != nil {
					return tools.Result{}, err
				}
				d := deps()
				if !d.Here(c.Context()) {
					return tools.Result{}, refuse("no_ai_credits", "this server does not count AI credits: it has no Infrastructure tenant (serve --control-plane)")
				}
				if a.Tenant == "" {
					l, err := Accounts(c.ServiceArgs, d)
					return tools.Result{Content: map[string]any{"result": l}, Summary: "Looked at every tenant's AI credits"}, err
				}
				t, err := d.tenantOf(c.Context(), a.Tenant)
				if err != nil {
					return tools.Result{}, err
				}
				summary, err := run(d, c, a, t)
				if err != nil {
					return tools.Result{}, err
				}
				s, err := d.shown(c.Context(), t)
				return tools.Result{Content: map[string]any{"result": s}, Summary: summary}, err
			}}
	}
	parse := func(t Named) uint64 { id, _ := strconv.ParseUint(t.ID, 10, 64); return id }
	const marginArg = `"margin":{"type":"number","description":"What share of what they pay is not spent on AI, in percent: at 50, 20 dollars of credits cost at most 10 dollars of AI use. Left out, it stays as it is, 50 at first. The tenant never sees it"}`
	return []tools.Tool{
		tool("aiCredits.show", "Look at a tenant's AI credits", "The prepaid AI credits (AI budget, usage limit) of a tenant, or of every tenant when none is named: what was given, what is left, what this month used, the margin and the most what is left can cost. For super administrators.",
			tools.EffectRead, tenantArg, "", func(_ Deps, _ tools.Call, _ args, t Named) (string, error) {
				return "Looked at the AI credits of " + t.Name, nil
			}),
		tool("aiCredits.give", "Give a tenant AI credits", "Gives a tenant prepaid AI credits: it may then use the server's own AI keys until they are used up, and not beyond. dollars is what the tenant pays, a credit being a cent of it; a negative amount takes back what is left. A tenant that used the keys without limit is held to its credits from then on. For super administrators.",
			tools.EffectWrite, tenantArg+`,"dollars":{"type":"number","description":"What the tenant pays for them, such as 20 for 2000 credits; negative takes some back"},`+marginArg+`,"note":{"type":"string","description":"What it is for, which the tenant does not see"},"key":{"type":"string","description":"Any text naming this gift, so asking twice gives once"}`, `"tenant","dollars"`,
			func(d Deps, c tools.Call, a args, t Named) (string, error) {
				n := int64(math.Round(a.Dollars * 100))
				if math.Abs(a.Dollars*100-float64(n)) > 1e-6 {
					return "", refuse("bad_credits", "dollars has at most two decimals")
				}
				if _, err := Give(c.ServiceArgs, d, parse(t), n, a.Margin, a.Note, a.Key); err != nil {
					return "", err
				}
				if n < 0 {
					return fmt.Sprintf("Took %d AI credits back from %s", -n, t.Name), nil
				}
				return fmt.Sprintf("Gave %s %d AI credits", t.Name, n), nil
			}),
		tool("aiCredits.change", "Change how a tenant pays for AI", "Lets a tenant use the server's own AI keys without limit (free), or holds it to its credits again, or changes the margin on the credits it has left. For super administrators.",
			tools.EffectWrite, tenantArg+`,"free":{"type":"boolean","description":"Whether it uses the keys without credits or limit"},`+marginArg, `"tenant"`,
			func(d Deps, c tools.Call, a args, t Named) (string, error) {
				_, err := Change(c.ServiceArgs, d, parse(t), a.Free, a.Margin)
				return "Changed how " + t.Name + " pays for AI", err
			}),
	}
}

// tenantOf finds a tenant said by id or by its exact name.
func (d Deps) tenantOf(ctx context.Context, s string) (Named, error) {
	l, err := d.Tenants(ctx)
	if err != nil {
		return Named{}, log.Wrap(err)
	}
	found := []Named{}
	for _, t := range l {
		if t.ID == s {
			return t, nil
		}
		if t.Name == s {
			found = append(found, t)
		}
	}
	switch len(found) {
	case 0:
		return Named{}, refuse("tenant_not_found", "there is no tenant %q", s)
	case 1:
		return found[0], nil
	}
	return Named{}, refuse("which_tenant", "%d tenants are called %s: say its id", len(found), s)
}
