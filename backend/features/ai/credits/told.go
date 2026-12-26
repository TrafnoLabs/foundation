package credits

import (
	"context"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
)

// toldFor is how long an answer of Told is kept. Pages ask at every draw,
// and it changes only when credits are given or used up, or a key is set.
const toldFor = 15 * time.Second

// Told remembers for a while who is told amounts in credits (InCredits).
type Told struct {
	mu sync.Mutex
	of map[person]told
}

type person struct{ tenant, user uint64 }

type told struct {
	credits bool
	until   time.Time
}

// InCredits is Deps.InCredits, asked again after toldFor.
func (t *Told) InCredits(ctx context.Context, d Deps, p features.Principal) bool {
	k, now := person{p.TenantID, p.UserID}, d.now()
	t.mu.Lock()
	was, ok := t.of[k]
	t.mu.Unlock()
	if ok && now.Before(was.until) {
		return was.credits
	}
	is := told{d.InCredits(ctx, p), now.Add(toldFor)}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.of == nil || len(t.of) > 10_000 {
		t.of = map[person]told{}
	}
	t.of[k] = is
	return is.credits
}
