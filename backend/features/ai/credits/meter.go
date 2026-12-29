package credits

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/usage"
	"github.com/nats-io/nats.go/jetstream"
)

// Bucket is where what each tenant holds and used is counted.
var Bucket = fmt.Sprintf("ai_credits_%d", uint64(features.RootTenantID))

const (
	// abandoned is how old a hold is whose process must have ended: no call
	// to a provider takes as long. What it held counts as used, since the
	// provider may have billed it.
	abandoned = time.Hour
	// months are how many months' use is kept to be shown.
	months = 13
	// ample is an answer long enough that a call leaves the rest to others
	// made at the same time, rather than holding all there is.
	ample = 8192
)

// used is what a tenant spent and what its calls under way may, in
// millionths of the currency it pays in.
type used struct {
	Spent  int64            `json:"spent"`
	Months map[string]int64 `json:"months,omitempty"` // by 2026-12, in UTC
	Holds  map[string]held  `json:"holds,omitempty"`
}

type held struct {
	Price int64 `json:"price"`
	At    int64 `json:"at"` // unix seconds
}

func (u *used) held() (sum int64) {
	for _, h := range u.Holds {
		sum += h.Price
	}
	return sum
}

func (u *used) spend(now time.Time, price int64) {
	if price <= 0 {
		return
	}
	u.Spent += price
	if u.Months == nil {
		u.Months = map[string]int64{}
	}
	u.Months[now.Format("2006-01")] += price
	for len(u.Months) > months {
		oldest := ""
		for m := range u.Months {
			if oldest == "" || m < oldest {
				oldest = m
			}
		}
		delete(u.Months, oldest)
	}
}

func (u *used) prune(now time.Time) {
	for id, h := range u.Holds {
		if now.Sub(time.Unix(h.At, 0)) > abandoned {
			delete(u.Holds, id)
			u.spend(now, h.Price)
		}
	}
}

func (d Deps) bucket(ctx context.Context) (jetstream.KeyValue, error) {
	js, err := d.JetStream(ctx)
	if err != nil {
		return nil, err
	}
	kv, err := js.KeyValue(ctx, Bucket)
	if err == nil {
		return kv, nil
	}
	kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: Bucket, History: 1, Description: "What each tenant used of its AI credits, and what its calls under way may use (forge 250b-1)"}))
	if errors.Is(err, jetstream.ErrBucketExists) {
		return js.KeyValue(ctx, Bucket)
	}
	return kv, err
}

func look(ctx context.Context, kv jetstream.KeyValue, tenant uint64) (used, uint64, error) {
	var u used
	e, err := kv.Get(ctx, idOf(tenant))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return u, 0, nil
	}
	if err != nil {
		return u, 0, err
	}
	return u, e.Revision(), json.Unmarshal(e.Value(), &u)
}

// count changes what a tenant used, by compare-and-set.
func (d Deps) count(ctx context.Context, tenant uint64, set func(*used) error) error {
	kv, err := d.bucket(ctx)
	if err != nil {
		return err
	}
	for range 100 {
		u, rev, err := look(ctx, kv, tenant)
		if err != nil {
			return err
		}
		u.prune(d.now())
		if err := set(&u); err != nil {
			return err
		}
		raw, err := json.Marshal(u)
		if err != nil {
			return err
		}
		if rev == 0 {
			_, err = kv.Create(ctx, idOf(tenant), raw)
		} else {
			_, err = kv.Update(ctx, idOf(tenant), raw, rev)
		}
		var ae *jetstream.APIError
		if err == nil || !errors.Is(err, jetstream.ErrKeyExists) && !(errors.As(err, &ae) && ae.ErrorCode == jetstream.JSErrCodeStreamWrongLastSequence) && !strings.Contains(err.Error(), "wrong last sequence") {
			return err
		}
	}
	return &providers.Error{Code: http.StatusTooManyRequests, Busy: true, Message: "many AI calls are being made at once"}
}

// Balance is what is left of a tenant's credits, in millionths of the
// currency it pays in.
type Balance struct {
	Left  int64 // what calls may still use, but for what is held
	Held  int64
	Spent int64
	Month int64 // spent this month
}

// Balance reads what is left of an account.
func (d Deps) Balance(ctx context.Context, a Account, tenant uint64) (Balance, error) {
	kv, err := d.bucket(ctx)
	if err != nil {
		return Balance{}, log.Wrap(err)
	}
	u, _, err := look(ctx, kv, tenant)
	if err != nil {
		return Balance{}, log.Wrap(err)
	}
	u.prune(d.now())
	b := Balance{Held: u.held(), Spent: u.Spent, Month: u.Months[d.now().Format("2006-01")]}
	b.Left = a.Credits*Micros - b.Spent - b.Held
	return b, nil
}

// Whose says whose key a provider's calls are made with for a principal:
// usage.KeyOwn for a key, or a server, that is not the deployment's,
// usage.KeyCredits for the deployment's, and empty when there is none.
func (d Deps) Whose(ctx context.Context, p features.Principal, provider string) (string, error) {
	theirs, err := d.Providers(ctx, p)
	if err != nil {
		return "", err
	}
	ours, err := d.Providers(ctx, features.Principal{})
	if err != nil {
		return "", err
	}
	return whose(theirs.Endpoint(provider), ours.Endpoint(provider)), nil
}

func whose(theirs, ours aisettings.Endpoint) string {
	switch {
	case theirs.APIKey != ours.APIKey, theirs.BaseURL != ours.BaseURL:
		// A key is never sent to an address of a narrower scope than its
		// own (config.Schema.SentTo), so another address is another key
		return usage.KeyOwn
	case theirs.APIKey == "" && theirs.BaseURL == "":
		return ""
	}
	return usage.KeyCredits
}

func refusal(code, format string, a ...any) error {
	return &providers.Error{Code: http.StatusPaymentRequired, Reason: code, Message: fmt.Sprintf(format, a...)}
}

// Instead is what to do without credits.
func (d Deps) Instead(ctx context.Context) string {
	if d.Sold != nil && d.Sold(ctx) {
		return "An owner of your tenant can buy more, or use an AI key of your own (Account, AI)."
	}
	return "Ask whoever runs this Axiom for more, or use an AI key of your own (Account, AI)."
}

// Meter is the usage.Meter of a deployment.
type Meter struct{ Deps func() Deps }

// Reserve holds the most a call can cost, for a tenant that pays with
// credits.
func (m Meter) Reserve(ctx context.Context, c usage.Call) (usage.Hold, error) {
	d, as := m.Deps(), usage.Hold{Output: c.Output}
	if !d.Here(ctx) {
		return as, nil
	}
	p, _, ok := features.CallFrom(ctx)
	if !ok {
		p = features.ServicePrincipal(features.LocalTenantID)
	}
	key, err := d.Whose(ctx, p, c.Provider)
	if err != nil {
		return as, log.Wrap(err)
	}
	if as.KeySource = key; key != usage.KeyCredits {
		return as, nil
	}
	a, err := d.Read(ctx, p.TenantID)
	if err != nil {
		return as, err
	}
	if a.Free {
		as.KeySource = usage.KeyFree
		return as, nil
	}
	catalog, err := d.Models(ctx)
	if err != nil {
		return as, log.Wrap(err)
	}
	model, known := catalog.Find(c.Provider, c.Model)
	cost := func(t aisettings.Tokens) int64 { return a.price(model.Pricing.CostMicros(t)) }
	most := func(output int) int64 {
		return cost(aisettings.Tokens{Input: c.Input, Output: output, Embed: c.Embed, Searches: c.Searches})
	}
	if known && most(1_000_000) == 0 && c.Provider == aisettings.ProviderLocal {
		return as, nil // a server the deployment runs, which bills nobody
	}
	if !known || most(1_000_000) == 0 || c.Output > 0 && cost(aisettings.Tokens{Output: 1_000_000}) == 0 {
		return as, refusal("model_not_priced", "%s has no price in the model catalog, so it cannot be paid with AI credits. Choose another model, or use an AI key of your own (Account, AI).", c.Model)
	}
	if a.Credits <= 0 {
		return as, refusal("ai_credits_needed", "Your tenant has no AI credits. %s", d.Instead(ctx))
	}
	id := strconv.FormatUint(features.NewTSID(), 10)
	err = d.count(ctx, p.TenantID, func(u *used) error {
		left := a.Credits*Micros - u.Spent - u.held()
		fits := func(within int64) int { return room(c.Output, within, most) }
		as.Output = fits(left)
		if most(as.Output) > left || as.Output < c.Least {
			if most(c.Least) <= left+u.held() {
				return &providers.Error{Code: http.StatusTooManyRequests, Busy: true, Message: "Other AI calls under way may use the rest of your tenant's AI credits: try again when they are done."}
			}
			return refusal("ai_credits_used_up", "Your tenant's AI credits are used up, or too few are left for this. %s", d.Instead(ctx))
		}
		if half := max(fits(left/2), min(ample, as.Output)); half < as.Output {
			as.Output = half
		}
		if u.Holds == nil {
			u.Holds = map[string]held{}
		}
		u.Holds[id] = held{Price: most(as.Output), At: d.now().Unix()}
		return nil
	})
	if err != nil {
		if _, ok := errors.AsType[*providers.Error](err); !ok {
			err = log.Wrapf(err, "cannot count AI credits")
		}
		return as, err
	}
	as.Settle = func(t aisettings.Tokens) int64 {
		price := cost(t)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		err := d.count(ctx, p.TenantID, func(u *used) error {
			if _, ok := u.Holds[id]; ok { // else it was given up, and counted whole
				delete(u.Holds, id)
				u.spend(d.now(), price)
			}
			return nil
		})
		if err != nil {
			// The hold stays, and counts as used in an hour
			log.Error(ctx, err, "cannot count what an AI call used of the credits of tenant %d", p.TenantID)
		}
		return price
	}
	return as, nil
}

// room is the most output, up to want, whose price is within.
func room(want int, within int64, price func(int) int64) int {
	if price(want) <= within {
		return want
	}
	lo, hi := 0, want // price(hi) > within
	for hi-lo > 1 {
		if mid := (lo + hi) / 2; price(mid) <= within {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}
