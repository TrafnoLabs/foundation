// Package credits is prepaid AI use (forge 250b-1, documentation/Usage.md ›
// AI credits): a super administrator gives a tenant credits, a credit being
// a cent of what the tenant pays, and its calls on the deployment's own AI
// keys spend them. A call on a key of the tenant's or the person's own costs
// no credits.
//
// The limit is hard. Before a call goes out, the most it can cost is held
// (Reserve), so that calls made at once, in any process, never spend more
// than there is; afterwards the hold is replaced by what was used. What was
// given is an infraAICredit record of the root tenant; what is held and used
// is one key per tenant beside it, changed by compare-and-set, since it
// changes with every call.
package credits

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/nats-io/nats.go/jetstream"
)

var log = logging.In("ai").Tags("credits")

const (
	source = "ai.credits"
	// Entity is the record of what a tenant was given, of the
	// infrastructure app.
	Entity = "infraAICredit"
	// Action is what giving credits needs, on app.
	Action = "aiCredits.give"
	// Micros is a credit in millionths of the currency tenants pay in: a
	// cent.
	Micros = 10_000
	// DefaultMargin is the share of what a tenant pays that is not spent on
	// AI, in percent, until said otherwise.
	DefaultMargin = 50
)

// Grant is credits given, or taken back when negative.
type Grant struct {
	ID      string    `json:"id"`
	Credits int64     `json:"credits"`
	Note    string    `json:"note,omitempty"`
	By      string    `json:"by,omitempty"`
	At      time.Time `json:"at"`
}

// Account is an infraAICredit record: what a tenant was given.
type Account struct {
	Seq        uint64   `json:"-"`
	Tenant     string   `json:"tenant"`
	TenantName string   `json:"tenantName"`
	Free       bool     `json:"free"`
	Margin     *float64 `json:"margin"`
	Credits    int64    `json:"credits"`
	Grants     []Grant  `json:"grants"`
}

func (a Account) margin() float64 {
	if a.Margin == nil {
		return DefaultMargin
	}
	return *a.Margin
}

// price is what a tenant is charged for a call that costs cost.
func (a Account) price(cost int64) int64 {
	return int64(math.Ceil(float64(cost) / (1 - a.margin()/100)))
}

// Named is a tenant by name.
type Named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Deps are what credits need.
type Deps struct {
	Records data.Deps
	// JetStream is the root tenant's, where what is used is counted.
	JetStream func(ctx context.Context) (jetstream.JetStream, error)
	// Providers are the AI providers' settings as a principal sees them, and
	// for the zero principal the deployment's own.
	Providers func(ctx context.Context, p features.Principal) (aisettings.Providers, error)
	// Models is the model catalog, which prices the calls.
	Models func(ctx context.Context) (aisettings.Models, error)
	// Tenants are every tenant by name, and TenantsChanged tells when they
	// may have changed.
	Tenants        func(ctx context.Context) ([]Named, error)
	TenantsChanged func(ctx context.Context) (<-chan struct{}, error)
	// Person is how a user is named to others.
	Person func(ctx context.Context, user uint64) string
	// Given tells that a tenant has credits again, so what waited for AI,
	// such as text to embed, is done.
	Given func(tenant uint64)
	// Sold tells whether an owner can buy credits by card (forge 250b-4).
	Sold func(ctx context.Context) bool
	// Monthly is how many credits the user has each month in the tenant, in a
	// personal one where they are paid for (forge 79b-5).
	Monthly func(ctx context.Context, tenant, user uint64) (int64, error)
	// Counts tells this process's queries what was used, one watch for all.
	Counts *keywatch.Watch
	Now    func() time.Time
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now().UTC()
	}
	return time.Now().UTC()
}

// ContributeAccess declares who may give credits.
func ContributeAccess(reg *extensions.Registry) {
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "aiCredits", Source: source, Order: 98}, Title: "AI credits", Parent: "app",
		Actions: []authz.Action{
			{Name: "give", Title: "Give a tenant credits for the server's own AI keys, and see what each spends", Class: authz.ClassAdmin, On: authz.OnApp},
		},
	})
}

// May says whether the caller may give credits and see what they cost.
func May(args features.ServiceArgs) error {
	return authz.Check(args.Context(), args.Principal, Action, "app").Err(Action, "app")
}

func refuse(code, format string, a ...any) error {
	return log.Code(code).Errorf(format, a...)
}

func rootArgs(ctx context.Context) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(features.RootTenantID)}
}

func idOf(tenant uint64) string { return "t" + strconv.FormatUint(tenant, 10) }

// Here says whether this deployment meters AI: it has the Infrastructure
// tenant. One person's own server does not, and nothing changes there.
func (d Deps) Here(ctx context.Context) bool {
	if d.Records.Projections == nil || d.JetStream == nil {
		return false
	}
	_, ps := data.Entity(rootArgs(ctx), d.Records.Projections, Entity)
	return ps == nil
}

// exempt are the tenants that are the deployment itself.
func exempt(tenant uint64) bool {
	return tenant == features.RootTenantID || tenant == features.GlobalTenantID
}

// Read is a tenant's account. One that was never given anything has none:
// the default tenant, the deployment's owner's, is then free, and every
// other has no credits.
func (d Deps) Read(ctx context.Context, tenant uint64) (Account, error) {
	a := Account{Tenant: strconv.FormatUint(tenant, 10), Free: exempt(tenant) || tenant == features.LocalTenantID}
	if exempt(tenant) {
		return a, nil
	}
	r, _, err := data.Get(rootArgs(ctx), d.Records, Entity, idOf(tenant))
	if err != nil {
		return a, log.Wrap(err)
	}
	if r == nil {
		return a, nil
	}
	return accountOf(r)
}

func accountOf(r data.Record) (Account, error) {
	var a Account
	raw, err := json.Marshal(r)
	if err == nil {
		err = json.Unmarshal(raw, &a)
	}
	a.Seq = r.Seq()
	return a, err
}

// change writes what set makes of a tenant's account as it is now, again
// while somebody else changes it meanwhile.
func (d Deps) change(args features.ServiceArgs, tenant uint64, set func(*Account) error) (Account, error) {
	ctx := args.Context()
	if err := May(args); err != nil {
		return Account{}, err
	}
	if !d.Here(ctx) {
		return Account{}, refuse("no_ai_credits", "AI credits are kept in the Infrastructure tenant, which this server does not have (serve --control-plane)")
	}
	name, err := d.nameOf(ctx, tenant)
	if err != nil {
		return Account{}, err
	}
	for range 12 {
		a, err := d.Read(ctx, tenant)
		if err != nil {
			return a, err
		}
		if err := set(&a); err != nil {
			return a, err
		}
		a.TenantName = name
		m := a.margin()
		values := map[string]any{"tenant": a.Tenant, "tenantName": name, "free": a.Free, "margin": m, "credits": a.Credits, "grants": append([]Grant{}, a.Grants...)}
		typ, with := "record.create", map[string]any{"entity": Entity, "values": values}
		if a.Seq != 0 {
			typ, with = "record.update", map[string]any{"entity": Entity, "set": values, "expect": a.Seq}
		}
		raw, _ := json.Marshal(with)
		res := d.Records.Bus.Execute(bus.Request{ServiceArgs: rootArgs(ctx), ID: "ai-credits-" + strconv.FormatUint(features.NewTSID(), 10), Type: typ, Target: idOf(tenant), Args: raw, Actor: source})
		if res.Common.Code < 300 {
			_, _ = d.Records.Projections.WaitFor(ctx, features.RootTenantID, "records.record", Entity+"."+idOf(tenant), res.Seq, 5*time.Second)
			return d.Read(ctx, tenant)
		}
		_ = d.Records.Projections.Settle(ctx, features.RootTenantID, "records.record")
		if a.Seq != 0 && res.Common.Code != http.StatusConflict && !slices.ContainsFunc(res.Problems, func(p live.Problem) bool { return p.Code == "record_changed" }) {
			return a, refuse("ai_credits_refused", "cannot change the credits of %s: %s", name, res.Common.Message)
		}
	}
	return Account{}, refuse("ai_credits_busy", "the credits kept changing: try again")
}

func (d Deps) nameOf(ctx context.Context, tenant uint64) (string, error) {
	if exempt(tenant) {
		return "", refuse("tenant_not_found", "the Infrastructure and shared tenants use the server's keys as they are, without credits")
	}
	l, err := d.Tenants(ctx)
	if err != nil {
		return "", log.Wrap(err)
	}
	for _, t := range l {
		if t.ID == strconv.FormatUint(tenant, 10) {
			return t.Name, nil
		}
	}
	return "", refuse("tenant_not_found", "there is no tenant %d", tenant)
}

// Give gives a tenant credits, or takes back some that are left when
// negative. The same key gives once, however often it is asked. A tenant
// that used the keys without limit is held to its credits from then on.
func Give(args features.ServiceArgs, d Deps, tenant uint64, credits int64, margin *float64, note, key string) (Account, error) {
	const most = 100_000_000
	if credits == 0 || credits > most || credits < -most {
		return Account{}, refuse("bad_credits", "say how many credits, from 1 to %d, or a negative number to take some back", most)
	}
	if err := checkMargin(margin); err != nil {
		return Account{}, err
	}
	if key == "" {
		key = strconv.FormatUint(features.NewTSID(), 10)
	}
	by := ""
	if d.Person != nil && args.Principal.UserID != 0 {
		by = d.Person(args.Context(), args.Principal.UserID)
	}
	a, err := d.change(args, tenant, func(a *Account) error {
		if slices.ContainsFunc(a.Grants, func(g Grant) bool { return g.ID == key }) {
			return nil
		}
		if credits < 0 {
			b, err := d.Balance(args.Context(), *a, tenant)
			if err != nil {
				return err
			}
			if left := b.Left / Micros; -credits > left {
				return refuse("bad_credits", "only %d credits are left to take back", max(0, left))
			}
		}
		a.Free = false
		a.Credits += credits
		if margin != nil {
			a.Margin = margin
		}
		a.Grants = append(a.Grants, Grant{ID: key, Credits: credits, Note: strings.TrimSpace(note), By: by, At: d.now()})
		return nil
	})
	if err == nil {
		log.With("creditTenant", tenant).Info(args.Context(), "gave tenant %d %d AI credits", tenant, credits)
		if credits > 0 && d.Given != nil {
			d.Given(tenant)
		}
	}
	return a, err
}

// TakeBack takes back what a tenant has left of the credits it was given
// under key, once (forge 88k-4a). What it used counts against those first,
// so what it bought stays.
func TakeBack(args features.ServiceArgs, d Deps, tenant uint64, key, note string) error {
	_, err := d.change(args, tenant, func(a *Account) error {
		given := slices.IndexFunc(a.Grants, func(g Grant) bool { return g.ID == key })
		if given < 0 || slices.ContainsFunc(a.Grants, func(g Grant) bool { return g.ID == key+backKey }) {
			return nil
		}
		b, err := d.Balance(args.Context(), *a, tenant)
		if err != nil {
			return err
		}
		n := max(0, min(b.Left, a.Grants[given].Credits*Micros-b.Spent-b.Held)/Micros)
		a.Credits -= n
		a.Grants = append(a.Grants, Grant{ID: key + backKey, Credits: -n, Note: note, At: d.now()})
		return nil
	})
	return err
}

// GiveBack gives a tenant what TakeBack took under key again, once.
func GiveBack(args features.ServiceArgs, d Deps, tenant uint64, key, note string) error {
	var n int64
	_, err := d.change(args, tenant, func(a *Account) error {
		n = 0
		took := slices.IndexFunc(a.Grants, func(g Grant) bool { return g.ID == key+backKey })
		if took < 0 || slices.ContainsFunc(a.Grants, func(g Grant) bool { return g.ID == key+againKey }) {
			return nil
		}
		n = -a.Grants[took].Credits
		a.Credits += n
		a.Grants = append(a.Grants, Grant{ID: key + againKey, Credits: n, Note: note, At: d.now()})
		return nil
	})
	if err == nil && n > 0 && d.Given != nil {
		d.Given(tenant)
	}
	return err
}

const backKey, againKey = ":back", ":again"

func checkMargin(m *float64) error {
	if m != nil && (*m < 0 || *m > 95 || math.IsNaN(*m)) {
		return refuse("bad_margin", "the margin is from 0 to 95 percent")
	}
	return nil
}

// Change says whether a tenant uses the keys without limit, or what the
// margin of the credits it has left is.
func Change(args features.ServiceArgs, d Deps, tenant uint64, free *bool, margin *float64) (Account, error) {
	if err := checkMargin(margin); err != nil {
		return Account{}, err
	}
	a, err := d.change(args, tenant, func(a *Account) error {
		if free != nil {
			a.Free = *free
		}
		if margin != nil {
			a.Margin = margin
		}
		return nil
	})
	if err == nil && a.Free && d.Given != nil {
		d.Given(tenant)
	}
	return a, err
}
