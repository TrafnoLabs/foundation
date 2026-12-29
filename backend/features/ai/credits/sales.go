package credits

import (
	"context"
	"fmt"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/samber/oops"
)

// Sale is credits a tenant paid for (forge 250b-4), as the seller's Billing
// has it now.
type Sale struct {
	ID      string
	Tenant  uint64
	Buyer   string // by name
	Credits int64
	Paid    string // what they cost, such as 10.00
	Refunds []Refund
	// Lost names the dispute in which the buyer's bank took the money back
	// for good.
	Lost string
}

// Refund is money that went back, with its share of the credits.
type Refund struct {
	ID      string `json:"id"`
	Credits int64  `json:"credits"`
	// Back is one that failed after all.
	Back bool `json:"back"`
}

// Follow brings a tenant's credits in step with a sale that is paid: its
// credits once, and for money that went back what is left of them. It
// changes nothing the second time, whichever process does it.
func (d Deps) Follow(ctx context.Context, s Sale) error {
	added := false
	_, err := d.change(rootArgs(ctx), s.Tenant, func(a *Account) error {
		added = false
		find := func(key string) (Grant, bool) {
			i := slices.IndexFunc(a.Grants, func(g Grant) bool { return g.ID == key })
			if i < 0 {
				return Grant{}, false
			}
			return a.Grants[i], true
		}
		add := func(key string, n int64, note string) {
			a.Credits += n
			a.Grants = append(a.Grants, Grant{ID: key, Credits: n, Note: note, By: s.Buyer, At: d.now()})
			added = added || n > 0
		}
		// takes back at most what is left, and says so once even when that
		// is nothing: what is given later is not for this
		take := func(key string, n int64, why string) error {
			if _, done := find(key); done {
				return nil
			}
			b, err := d.Balance(ctx, *a, s.Tenant)
			if err != nil {
				return err
			}
			got := min(n, max(0, b.Left/Micros))
			if got < n {
				why += fmt.Sprintf(" (%d of %d were left)", got, n)
			}
			add(key, -got, why)
			return nil
		}
		if _, done := find("sale-" + s.ID); !done {
			add("sale-"+s.ID, s.Credits, "Bought by card for $"+s.Paid)
		}
		rest := s.Credits
		for _, r := range s.Refunds {
			key := "refund-" + r.ID
			if !r.Back {
				rest -= r.Credits
				if err := take(key, r.Credits, "Refunded"); err != nil {
					return err
				}
				continue
			}
			g, took := find(key)
			if _, done := find(key + "-back"); took && !done {
				add(key+"-back", -g.Credits, "The refund failed")
			}
		}
		if s.Lost != "" {
			return take("dispute-"+s.Lost, max(0, rest), "Lost a dispute")
		}
		return nil
	})
	if err == nil && added && d.Given != nil {
		d.Given(s.Tenant)
	}
	return err
}

// Level is how much a tenant that pays with credits has left.
type Level struct {
	Left float64
	// Last is the last of its credits given or bought, "" for none.
	Last     string
	Low, Out bool
}

// LevelOf reads it. Few are left at a fifth of the last credits given or
// bought, and none when less than one is.
func (d Deps) LevelOf(ctx context.Context, tenant uint64) (Level, error) {
	var l Level
	if !d.Here(ctx) {
		return l, nil
	}
	a, err := d.Read(ctx, tenant)
	if err != nil || a.Free {
		return l, err
	}
	last := int64(0)
	for _, g := range slices.Backward(a.Grants) {
		if g.Credits > 0 {
			l.Last, last = g.ID, g.Credits
			break
		}
	}
	if last == 0 {
		return l, nil
	}
	b, err := d.Balance(ctx, a, tenant)
	if err != nil {
		return l, err
	}
	left := b.Left + b.Held // what calls under way hold is not used yet
	l.Left = credits(max(0, left))
	l.Out = left < Micros
	l.Low = !l.Out && left <= last*Micros/5
	return l, nil
}

// Changes gives the tenant whose credits were used, given or taken back, or
// "" when it may be any, until ctx ends.
func (d Deps) Changes(ctx context.Context) (<-chan string, error) {
	records, err := d.Records.Projections.Updates(ctx, features.RootTenantID, "records.record", Entity+".*")
	if err != nil {
		return nil, err
	}
	counted, err := d.Counts.Follow(ctx, d.bucket)
	if err != nil {
		return nil, err
	}
	out := make(chan string)
	go func() {
		for {
			t := ""
			select {
			case <-ctx.Done():
				return
			case _, ok := <-records:
				if !ok {
					records = nil
					continue
				}
			case k := <-counted:
				if len(k) > 1 && k[0] == 'p' {
					continue // a person's month, which is no tenant's
				}
				if len(k) > 1 && k[0] == 't' {
					t = k[1:]
				}
			}
			select {
			case out <- t:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}

// Exempt are the tenants that are the deployment itself, which have no
// credits.
func Exempt(tenant uint64) bool { return exempt(tenant) }

// NoTenant tells that credits could not be given because the tenant is not
// there.
func NoTenant(err error) bool {
	o, ok := oops.AsOops(err)
	return ok && o.Code() == "tenant_not_found"
}
