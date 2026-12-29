package credits

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/usage"
)

// Quote is what AI work not done yet may cost whoever asks for it (forge
// 84c-2).
type Quote struct {
	// Price is in millionths of the currency, or, with Credits, in millionths
	// of a hundred credits, as a tenant that pays with them is charged.
	Price   int64
	Credits bool
	Left    int64 // with Credits: what is left, in the same
}

// Quote prices calls that use at most t each.
func (d Deps) Quote(ctx context.Context, p features.Principal, model aisettings.Model, t aisettings.Tokens, calls int) (Quote, error) {
	cost := model.Pricing.CostMicros(t)
	q := Quote{Price: cost * int64(calls)}
	if !d.Here(ctx) {
		return q, nil
	}
	key, err := d.Whose(ctx, p, model.Provider)
	if err != nil || key != usage.KeyCredits {
		return q, err
	}
	a, err := d.Read(ctx, p.TenantID)
	if err != nil || a.Free {
		return q, err
	}
	b, err := d.Balance(ctx, a, p.TenantID)
	if err != nil {
		return q, err
	}
	m, err := d.Month(ctx, p)
	if err != nil {
		return q, err
	}
	return Quote{Price: a.price(cost) * int64(calls), Credits: true, Left: max(0, b.Left) + m.Left}, nil
}
