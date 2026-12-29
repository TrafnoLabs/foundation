package shared

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/infra"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
	"github.com/SgtFlame/foundation/backend/features/mailbulk"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// The live queries.
const (
	Query        = "bulkMail.mine"
	TenantsQuery = "bulkMail.tenants"
)

// said is what went wrong for a person to read, without its code.
func said(err error) string {
	if e := (*connectors.Error)(nil); errors.As(err, &e) {
		return e.Message
	}
	return err.Error()
}

// View is what a tenant's people see of Axiom's bulk mail.
type View struct {
	// Allowed is whether they may use it, and Ready whether the deployment
	// has an account to send with.
	Allowed bool `json:"allowed"`
	Ready   bool `json:"ready"`
	// Monthly, Used and Left are emails of this calendar month, and
	// ResetsAt when the next begins.
	Monthly   int64     `json:"monthly"`
	Used      int64     `json:"used"`
	Left      int64     `json:"left"`
	ResetsAt  time.Time `json:"resetsAt"`
	Paused    bool      `json:"paused"`
	PausedWhy string    `json:"pausedWhy"`
	Domains   []string  `json:"domains"`
}

// Look is the caller's view of what their tenant may send.
func Look(args features.ServiceArgs, d Deps) (View, error) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	v := View{Domains: []string{}, ResetsAt: nextMonth(d.now())}
	if args.Principal.Guest || !d.Here(ctx) {
		return v, nil
	}
	s, err := d.shown(ctx, Named{ID: text(tenant)})
	if err != nil {
		return v, err
	}
	if d.Relay != nil {
		if _, v.Ready, err = d.Relay(ctx); err != nil {
			return v, log.Wrap(err)
		}
	}
	v.Allowed, v.Monthly, v.Used, v.Left = s.Allowed, s.Limit, s.Used, max(0, s.Limit-s.Used)
	v.Paused, v.PausedWhy, v.Domains = s.Paused, s.PausedWhy, s.Domains
	return v, nil
}

// Shown is a tenant as who looks after bulk mail sees it.
type Shown struct {
	Tenant string `json:"tenant"`
	Name   string `json:"name"`
	// Access is plan, yes or no, and Allowed what comes of it.
	Access  string `json:"access"`
	Allowed bool   `json:"allowed"`
	// Monthly is the tenant's own limit, none for everyone's, and Limit
	// the one it is held to.
	Monthly   *int64     `json:"monthly"`
	Limit     int64      `json:"limit"`
	Used      int64      `json:"used"`
	Week      Week       `json:"week"`
	Paused    bool       `json:"paused"`
	PausedBy  string     `json:"pausedBy"`
	PausedWhy string     `json:"pausedWhy"`
	PausedAt  *time.Time `json:"pausedAt"`
	// Domains are those it sends from, and Asked those not proven yet.
	Domains []string `json:"domains"`
	Asked   []string `json:"asked"`
}

func (d Deps) shown(ctx context.Context, t Named) (Shown, error) {
	id, _ := strconv.ParseUint(t.ID, 10, 64)
	a, err := d.Read(ctx, id)
	if err != nil {
		return Shown{}, err
	}
	s := Shown{Tenant: t.ID, Name: t.Name, Access: a.Access, Monthly: a.Monthly, Paused: a.Paused, PausedBy: a.PausedBy, PausedWhy: a.PausedWhy, PausedAt: a.PausedAt, Domains: []string{}, Asked: append([]string{}, a.Asked...)}
	if s.Allowed, err = d.allowed(ctx, id, a); err != nil {
		return s, log.Wrap(err)
	}
	if s.Limit, err = d.monthly(ctx, a); err != nil {
		return s, err
	}
	c, err := d.look(ctx, id)
	if err != nil {
		return s, err
	}
	s.Used, s.Week = c.month(d.now()), c.week(d.now())
	own, err := d.Of(ctx, id)
	for _, o := range own {
		s.Domains = append(s.Domains, o.Domain)
	}
	return s, err
}

// Overview is all of it, for who looks after it.
type Overview struct {
	// Here is false on a server without the Infrastructure tenant; Ready is
	// whether there is an account, Approved whether Amazon lets it write to
	// anybody, and Problem why neither could be asked.
	Here     bool    `json:"here"`
	Ready    bool    `json:"ready"`
	Approved bool    `json:"approved"`
	Problem  string  `json:"problem"`
	Monthly  int64   `json:"monthly"` // everyone's
	Tenants  []Shown `json:"tenants"`
}

// All is every tenant's, for who looks after it; empty for anybody else.
func All(args features.ServiceArgs, d Deps) (Overview, error) {
	ctx, v := args.Context(), Overview{Tenants: []Shown{}}
	if May(args) != nil || !d.Here(ctx) {
		return v, nil
	}
	v.Here = true
	var err error
	if v.Monthly, err = d.Everyone(ctx); err != nil {
		return v, err
	}
	if d.Relay != nil {
		if _, v.Ready, err = d.Relay(ctx); err != nil {
			return v, log.Wrap(err)
		}
	}
	if v.Ready {
		if v.Approved, err = d.approved(ctx); err != nil {
			v.Problem = said(err)
		}
	}
	l, err := d.Tenants(ctx)
	if err != nil {
		return v, log.Wrap(err)
	}
	for _, t := range l {
		if id, _ := strconv.ParseUint(t.ID, 10, 64); exempt(id) {
			continue
		}
		s, err := d.shown(ctx, t)
		if err != nil {
			return v, err
		}
		v.Tenants = append(v.Tenants, s)
	}
	return v, nil
}

// Change is what a super administrator says about a tenant, or about
// everyone when it names none. Nil leaves what there is.
type Change struct {
	Monthly *int64
	// AsEveryone takes the tenant's own limit away.
	AsEveryone bool
	Access     string
}

// Set changes what a tenant may send, or everyone's limit for tenant 0.
func Set(args features.ServiceArgs, d Deps, tenant uint64, c Change) error {
	ctx := args.Context()
	if err := May(args); err != nil {
		return err
	}
	if c.Monthly != nil && (*c.Monthly < 0 || *c.Monthly > 10_000_000) {
		return refuse("bad_limit", "say how many emails a month, from 0 to 10,000,000")
	}
	if c.Monthly != nil && c.AsEveryone {
		return refuse("bad_limit", "a tenant has a limit of its own or everyone's, not both")
	}
	if tenant == 0 {
		if c.Monthly == nil || c.Access != "" || c.AsEveryone {
			return refuse("bad_limit", "for everyone, say only how many emails a month")
		}
		_, err := d.change(ctx, everyone, "", "Everyone", func(a *Account) bool { a.Monthly = c.Monthly; return true })
		return err
	}
	if exempt(tenant) {
		return refuse("tenant_not_found", "the Infrastructure and shared tenants send no marketing mail")
	}
	switch c.Access {
	case "", ByPlan, Always, Never:
	default:
		return refuse("bad_access", "access is plan, yes or no")
	}
	_, err := d.changeTenant(ctx, tenant, func(a *Account) bool {
		if c.Monthly != nil || c.AsEveryone {
			a.Monthly = c.Monthly
		}
		if c.Access != "" {
			a.Access = c.Access
		}
		return true
	})
	return err
}

// Pause stops a tenant's sending at the next batch.
func Pause(args features.ServiceArgs, d Deps, tenant uint64, why string) error {
	if err := May(args); err != nil {
		return err
	}
	if why = strings.TrimSpace(why); why == "" {
		why = "whoever runs this Axiom stopped it"
	}
	by := "a super administrator"
	if d.Person != nil && args.Principal.UserID != 0 {
		by = d.Person(args.Context(), args.Principal.UserID)
	}
	return d.pause(args.Context(), tenant, by, why)
}

// Resume lets a tenant send again. The bounces and complaints so far are
// not held against it any more.
func Resume(args features.ServiceArgs, d Deps, tenant uint64) error {
	if err := May(args); err != nil {
		return err
	}
	ctx := args.Context()
	a, err := d.Read(ctx, tenant)
	if err != nil || !a.Paused {
		return err
	}
	if _, err := d.count(ctx, tenant, func(c *counted) bool {
		for _, v := range c.Days {
			v.Judged, v.Bounced, v.Complained = 0, 0, 0
		}
		return true
	}); err != nil {
		return err
	}
	if x, err := d.open(ctx); err == nil {
		if err := x.Reinstate(calling(ctx), sesTenant(text(tenant))); err != nil {
			return refuse("amazon_refused", "Amazon does not let it send again yet: %s", said(err))
		}
	}
	_, err = d.changeTenant(ctx, tenant, func(a *Account) bool {
		a.Paused, a.PausedBy, a.PausedWhy, a.PausedAt = false, "", "", nil
		return true
	})
	return err
}

// Left is how many emails a tenant may still send this month through a
// connection of Axiom's bulk mail, and when there are more.
func (d Deps) Left(ctx context.Context, tenant uint64) (left int, more time.Time, err error) {
	a, err := d.Read(ctx, tenant)
	if err != nil {
		return 0, more, err
	}
	limit, err := d.monthly(ctx, a)
	if err != nil {
		return 0, more, err
	}
	c, err := d.look(ctx, tenant)
	return int(max(0, limit-c.month(d.now()))), nextMonth(d.now()), err
}

// changes tells that what tenants may send, or sent, changed: tenant's
// alone, or everybody's for 0.
func (d Deps) changes(ctx context.Context, tenant uint64) (<-chan struct{}, error) {
	out := make(chan struct{}, 1)
	records, err := d.Records.Projections.Updates(ctx, features.RootTenantID, "records.record", Entity+".*")
	if err != nil {
		return nil, err
	}
	owned, err := d.Records.Projections.Updates(ctx, features.RootTenantID, "records.record", DomainEntity+".*")
	if err != nil {
		return nil, err
	}
	counts, err := d.Process.Watch.Follow(ctx, d.bucket)
	if err != nil {
		return nil, err
	}
	var tenants, plans <-chan struct{}
	if tenant == 0 && d.TenantsChanged != nil {
		if tenants, err = d.TenantsChanged(ctx); err != nil {
			return nil, err
		}
	}
	if d.PlansChanged != nil {
		if plans, err = d.PlansChanged(ctx); err != nil {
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
			case _, ok := <-owned:
				if !ok {
					owned = nil
				}
			case k := <-counts:
				if tenant != 0 && k != idOf(tenant) && k != keywatch.All {
					continue
				}
			case _, ok := <-tenants:
				if !ok {
					tenants = nil
				}
			case _, ok := <-plans:
				if !ok {
					plans = nil
				}
			}
			select {
			case out <- struct{}{}:
			default:
			}
		}
	}()
	return out, nil
}

// follow sends what compute gives, and again when it may have changed, at
// most once a second, and once a minute for what only time changes.
func follow(f live.Feed, d Deps, tenant uint64, compute func() (any, error)) error {
	ctx := f.Context()
	changed, err := d.changes(ctx, tenant)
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
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
		case <-time.After(time.Minute):
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}

// Contribute registers the access, queries, tools and calls.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	ContributeAccess(reg)
	query := func(id, title, description string, who func(features.ServiceArgs, Deps) bool, tenant func(features.ServiceArgs) uint64, compute func(features.ServiceArgs, Deps) (any, error)) {
		live.Queries.Register(reg, live.Query{
			Descriptor: extensions.Descriptor{ID: id, Source: source}, Title: title, Description: description,
			Params: json.RawMessage(`{"type":"object","properties":{}}`), Examples: []json.RawMessage{json.RawMessage(`{}`)},
			Model: live.ModelMay,
			Run: func(f live.Feed) error {
				d, args := deps(), f.Args()
				if !d.Here(f.Context()) || !who(args, d) {
					v, err := compute(args, d) // empty
					if err != nil {
						return err
					}
					f.Snapshot(v, nil)
					<-f.Context().Done()
					return nil
				}
				return follow(f, d, tenant(args), func() (any, error) { return compute(args, d) })
			},
		})
	}
	query(Query, "Axiom's bulk mail", "What the caller's tenant may send as marketing email through Axiom's own servers: {allowed (its plan has it), ready (the server has it), monthly (emails a calendar month), used, left, resetsAt, paused, pausedWhy, domains (proven to be its own)}.",
		func(a features.ServiceArgs, _ Deps) bool { return !a.Principal.Guest },
		func(a features.ServiceArgs) uint64 { return a.Principal.TenantID },
		func(a features.ServiceArgs, d Deps) (any, error) { return Look(a, d) })
	query(TenantsQuery, "Tenants' bulk mail", "Every tenant's use of Axiom's own bulk mail, for a super administrator: {here, ready (there is an account), approved (Amazon lets it write to anybody), problem, monthly (everyone's limit), tenants: [{tenant, name, access (plan, yes or no), allowed, monthly (its own limit, null for everyone's), limit, used (this month), week: {sent, bounced, complained}, paused, pausedBy, pausedWhy, pausedAt, domains, asked (not proven yet)}]}. Empty for anybody else.",
		func(a features.ServiceArgs, _ Deps) bool { return May(a) == nil },
		func(features.ServiceArgs) uint64 { return 0 },
		func(a features.ServiceArgs, d Deps) (any, error) { return All(a, d) })
	for i, t := range bulkTools(deps) {
		t.Order, t.Source = 770+i, source
		infra.RegisterToolAndCall(reg, t)
	}
}

const tenantArg = `"tenant":{"type":"string","description":"The tenant, by id or exact name"}`

func bulkTools(deps func() Deps) []tools.Tool {
	type args struct {
		Tenant     string `json:"tenant"`
		Monthly    *int64 `json:"monthly"`
		AsEveryone bool   `json:"asEveryone"`
		Access     string `json:"access"`
		Why        string `json:"why"`
		Domain     string `json:"domain"`
	}
	tool := func(id, title, description string, effect tools.Effect, props, required string, run func(Deps, tools.Call, args, Named, uint64) (string, error)) tools.Tool {
		return tools.Tool{Descriptor: extensions.Descriptor{ID: id}, Title: title, Description: description + " For super administrators.", Effect: effect, Timeout: time.Minute,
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
					return tools.Result{}, refuse("no_bulk_mail", "this server has no bulk mail of its own: it has no Infrastructure tenant (serve --control-plane)")
				}
				t := Named{Name: "everyone"}
				if a.Tenant != "" {
					if t, err = d.tenantOf(c.Context(), a.Tenant); err != nil {
						return tools.Result{}, err
					}
				}
				n, _ := strconv.ParseUint(t.ID, 10, 64)
				summary, err := run(d, c, a, t, n)
				if err != nil {
					return tools.Result{}, err
				}
				var v any
				if n == 0 {
					v, err = All(c.ServiceArgs, d)
				} else {
					v, err = d.shown(c.Context(), t)
				}
				return tools.Result{Content: map[string]any{"result": v}, Summary: summary}, err
			}}
	}
	return []tools.Tool{
		tool("bulkMail.show", "Look at tenants' bulk mail", "Axiom's own bulk mail (marketing email, newsletters, campaigns sent through the server's Amazon SES account) of a tenant, or of every tenant when none is named: who may use it, the monthly email limit and what was sent, bounces and complaints of the last seven days, domains, and who is paused and why.",
			tools.EffectRead, tenantArg, "", func(_ Deps, _ tools.Call, _ args, t Named, _ uint64) (string, error) {
				return "Looked at the bulk mail of " + t.Name, nil
			}),
		tool("bulkMail.change", "Change a bulk mail limit", "Sets how many marketing emails a month may be sent through Axiom's own bulk mail: for everyone when no tenant is named, or for one tenant, whose own limit counts in place of everyone's. Also says whether a tenant may use it whatever its plan.",
			tools.EffectWrite, tenantArg+`,"monthly":{"type":"integer","minimum":0,"description":"Emails a calendar month, such as 10000"},"asEveryone":{"type":"boolean","description":"Take the tenant's own limit away, so that everyone's counts for it"},"access":{"type":"string","enum":["plan","yes","no"],"description":"Whether the tenant may use it: plan when its plan has Freelance Marketing, yes or no whatever its plan"}`, "",
			func(d Deps, c tools.Call, a args, t Named, n uint64) (string, error) {
				if a.Tenant == "" && a.Monthly == nil {
					return "", refuse("bad_limit", "say how many emails a month")
				}
				return "Changed the bulk mail of " + t.Name, Set(c.ServiceArgs, d, n, Change{Monthly: a.Monthly, AsEveryone: a.AsEveryone, Access: a.Access})
			}),
		tool("bulkMail.pause", "Pause a tenant's bulk mail", "Stops a tenant's marketing email through Axiom's own bulk mail from the next batch on, until it is resumed. What was not sent is kept.",
			tools.EffectWrite, tenantArg+`,"why":{"type":"string","description":"Why, in words the tenant's people read after 'paused, because'"}`, `"tenant"`,
			func(d Deps, c tools.Call, a args, t Named, n uint64) (string, error) {
				return "Paused the bulk mail of " + t.Name, Pause(c.ServiceArgs, d, n, a.Why)
			}),
		tool("bulkMail.resume", "Resume a tenant's bulk mail", "Lets a tenant that was paused, by itself for bounces or complaints or by a person, send marketing email again. The bounces and complaints so far are not held against it any more, so make sure the cause is put right first.",
			tools.EffectWrite, tenantArg, `"tenant"`,
			func(d Deps, c tools.Call, _ args, t Named, n uint64) (string, error) {
				return "Resumed the bulk mail of " + t.Name, Resume(c.ServiceArgs, d, n)
			}),
		tool("bulkMail.removeDomain", "Take a bulk mail domain from a tenant", "Ends a tenant's use of a domain for Axiom's own bulk mail, or its wish to use it, so that another tenant that shows the domain to be its own can have it.",
			tools.EffectWrite, tenantArg+`,"domain":{"type":"string","description":"The domain, such as example.com"}`, `"tenant","domain"`,
			func(d Deps, c tools.Call, a args, t Named, n uint64) (string, error) {
				domain, err := mailbulk.CleanDomain(a.Domain)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Took %s from %s", domain, t.Name), d.Drop(c.Context(), n, domain)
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
		if id, _ := strconv.ParseUint(t.ID, 10, 64); exempt(id) {
			continue
		}
		if t.ID == s {
			return t, nil
		}
		if t.Name == s {
			found = append(found, t)
		}
	}
	switch len(found) {
	case 0:
		return Named{}, refuse("tenant_not_found", "there is no tenant %q that can have bulk mail", s)
	case 1:
		return found[0], nil
	}
	return Named{}, refuse("which_tenant", "%d tenants are called %s: say its id", len(found), s)
}
