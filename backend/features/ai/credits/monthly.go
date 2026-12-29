package credits

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/nats-io/nats.go/jetstream"
)

// The month's AI (forge 79b-5, documentation/Usage.md › Built in forge
// 79b-5): in a personal tenant, each person who is paid for has some credits
// every month (UTC) that are theirs alone. They are used before any the
// tenant bought, and end with the month. Nothing is given or taken away for
// it: what a person used in a month is one key of theirs, and a new month
// begins at nothing.

// Month is what is left to a person of the month's credits, in millionths of
// the currency.
type Month struct {
	Limit int64     // what each month has; 0 for whoever has none
	Left  int64     // but for what is held
	Held  int64     // by calls under way
	Next  time.Time // when the next month begins
}

// thisMonth names the month, and says when the next one begins.
func thisMonth(now time.Time) (string, time.Time) {
	now = now.UTC()
	return now.Format("2006-01"), time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
}

// personOf is whose month a principal's calls use: the person's, or that of
// whom an agent works for. Work that is nobody's, such as an app's, uses none.
func personOf(p features.Principal) uint64 {
	switch {
	case p.Guest:
		return 0
	case p.Kind == features.PrincipalUser:
		return p.UserID
	case p.Kind == features.PrincipalAgent:
		return p.OnBehalfOf
	}
	return 0
}

func personKey(user uint64) string { return "p" + strconv.FormatUint(user, 10) }

// monthly is how much the principal's person has each month in the tenant,
// and who that is.
func (d Deps) monthly(ctx context.Context, p features.Principal) (user uint64, limit int64, err error) {
	if user = personOf(p); user == 0 || d.Monthly == nil {
		return 0, 0, nil
	}
	n, err := d.Monthly(ctx, p.TenantID, user)
	return user, max(0, n) * Micros, err
}

// month is what is left of limit.
func (u *used) month(now time.Time, limit int64) Month {
	m := Month{Limit: limit}
	var name string
	name, m.Next = thisMonth(now)
	for _, h := range u.Holds {
		if h.Month == name {
			m.Held += h.Price
		}
	}
	m.Left = max(0, limit-u.Months[name]-m.Held)
	return m
}

// Month reads what is left to the principal's person this month.
func (d Deps) Month(ctx context.Context, p features.Principal) (Month, error) {
	user, limit, err := d.monthly(ctx, p)
	if err != nil {
		return Month{}, log.Wrap(err)
	}
	if limit == 0 {
		return Month{}, nil
	}
	kv, err := d.bucket(ctx)
	if err != nil {
		return Month{}, log.Wrap(err)
	}
	u, _, err := look(ctx, kv, personKey(user))
	if err != nil {
		return Month{}, log.Wrap(err)
	}
	u.prune(d.now())
	return u.month(d.now(), limit), nil
}

// Forget removes what a person used, once their account is deleted.
func Forget(ctx context.Context, js jetstream.JetStream, user uint64) error {
	kv, err := js.KeyValue(ctx, Bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := kv.Purge(ctx, personKey(user)); err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
		return err
	}
	return nil
}

// monthlyFor is how long an answer of Entitled is kept: it is asked before
// each AI call, and changes only when somebody begins or ends paying.
const monthlyFor = 30 * time.Second

// Entitled remembers for a while whether a person has the month's credits in
// a tenant.
type Entitled struct {
	mu sync.Mutex
	of map[person]entitled
}

type entitled struct {
	is    bool
	until time.Time
}

// Ask is ask's answer, asked again after monthlyFor.
func (e *Entitled) Ask(ctx context.Context, tenant, user uint64, ask func(ctx context.Context, tenant, user uint64) (bool, error)) (bool, error) {
	k, now := person{tenant, user}, time.Now()
	e.mu.Lock()
	was, ok := e.of[k]
	e.mu.Unlock()
	if ok && now.Before(was.until) {
		return was.is, nil
	}
	is, err := ask(ctx, tenant, user)
	if err != nil {
		return false, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.of == nil || len(e.of) > 10_000 {
		e.of = map[person]entitled{}
	}
	e.of[k] = entitled{is, now.Add(monthlyFor)}
	return is, nil
}

// oldest are the names of all but the last n months.
func oldest(names []string, n int) []string {
	slices.Sort(names)
	return names[:max(0, len(names)-n)]
}
