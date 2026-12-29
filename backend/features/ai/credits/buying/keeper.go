package buying

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
)

// Link opens Account › AI, where credits are seen and bought.
const Link = "workbench:account/ai"

// Start begins one process's part and stops it when ctx ends: it follows
// the seller's sales, and tells tenants that have few credits left. deps is
// asked each time, since the server is still being put together.
func Start(ctx context.Context, deps func() Deps) {
	k := &keeper{deps: deps, following: map[uint64]bool{}, told: map[uint64]string{}}
	go k.follow(ctx)
	go k.watch(ctx)
}

type keeper struct {
	deps      func() Deps
	following map[uint64]bool

	mu   sync.Mutex
	told map[uint64]string // the last notice this process made sure of
}

func (d Deps) working() bool { return d.Working == nil || d.Working() }

func (d Deps) every() time.Duration {
	if d.Every > 0 {
		return d.Every
	}
	return time.Minute
}

// follow follows whoever sells, also while the setting is off: money for an
// earlier sale may still go back.
func (k *keeper) follow(ctx context.Context) {
	d := k.deps()
	changed, err := d.Changed(ctx)
	if err != nil {
		log.Error(ctx, err, "who sells AI credits is looked at only every %s", d.every())
	}
	tick := time.NewTicker(d.every())
	defer tick.Stop()
	for {
		if d := k.deps(); d.working() && d.Credits.Here(ctx) {
			seller, err := d.Seller(ctx)
			if err == nil && seller != 0 && !k.following[seller] {
				if err = k.sales(ctx, seller); err == nil {
					k.following[seller] = true
				}
			}
			if err != nil && ctx.Err() == nil {
				log.Error(ctx, err, "the sales of AI credits cannot be followed; trying again")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-tick.C:
		}
	}
}

// sales follows a seller's sales from the first: one process at a time
// takes each event, in order, and reads the sale as it is now.
func (k *keeper) sales(ctx context.Context, seller uint64) error {
	d := k.deps()
	return d.Records.Projections.Follow(ctx, seller, live.AreaRecords, "ai.creditSales", "Gives tenants the AI credits they bought, and takes them back when the money goes back.",
		[]string{live.Target{Area: live.AreaRecords, Type: entity, ID: "*"}.Subjects(seller)}, func(e live.Event) error {
			return k.deps().sold(ctx, seller, e.Target.ID)
		})
}

func (d Deps) sold(ctx context.Context, seller uint64, id string) error {
	if err := d.Records.Projections.Settle(ctx, seller, data.Projector); err != nil {
		return err
	}
	r, _, err := data.Get(service(ctx, seller), d.Records, entity, id)
	if err != nil || r == nil || text(r, "status") != "paid" {
		return err
	}
	s := credits.Sale{ID: id, Buyer: text(r, "buyer"), Credits: number(r, "credits"), Paid: text(r, "amount"), Lost: text(r, "dispute")}
	s.Tenant, _ = strconv.ParseUint(text(r, "tenant"), 10, 64)
	_ = json.Unmarshal(r["refunds"], &s.Refunds)
	err = d.Credits.Follow(ctx, s)
	if err != nil && credits.NoTenant(err) {
		// deleted since: the money is in the seller's books all the same
		log.With("sale", id).Warn(ctx, "AI credits were bought for a tenant that is no longer there")
		return nil
	}
	return err
}

// watch tells a tenant's owners when few of its credits are left, and when
// none are. Every process sees every change; the notice's key makes it one.
func (k *keeper) watch(ctx context.Context) {
	var changes <-chan string
	for changes == nil {
		if d := k.deps(); d.working() && d.Credits.Here(ctx) {
			c, err := d.Credits.Changes(ctx)
			if err == nil {
				changes = c
				break
			}
			if ctx.Err() == nil {
				log.Error(ctx, err, "what is left of AI credits cannot be followed; trying again")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(k.deps().every()):
		}
	}
	// A busy tenant changes many times a second: look once for them all
	wait := min(5*time.Second, k.deps().every())
	due, all := map[string]bool{}, true
	tick := time.NewTicker(wait)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-changes:
			if t == "" {
				all = true
			} else {
				due[t] = true
			}
			continue
		case <-tick.C:
		}
		if len(due) == 0 && !all {
			continue
		}
		d := k.deps()
		if !d.working() {
			continue
		}
		if all {
			l, err := d.Credits.Tenants(ctx)
			if err != nil {
				log.Error(ctx, err, "the tenants cannot be read; trying again")
				continue
			}
			for _, t := range l {
				due[t.ID] = true
			}
			all = false
		}
		for t := range due {
			id, _ := strconv.ParseUint(t, 10, 64)
			if err := k.tell(ctx, d, id); err != nil {
				if ctx.Err() == nil {
					log.With("tenant", id).Error(ctx, err, "a tenant could not be told of its AI credits; trying again")
				}
				continue
			}
			delete(due, t)
		}
	}
}

func (k *keeper) tell(ctx context.Context, d Deps, tenant uint64) error {
	if credits.Exempt(tenant) || tenancy.Closed(tenant) {
		return nil
	}
	l, err := d.Credits.LevelOf(ctx, tenant)
	if err != nil || !l.Low && !l.Out {
		return err
	}
	step := "low"
	if l.Out {
		step = "out"
	}
	key := "ai-credits:" + l.Last + ":" + step
	k.mu.Lock()
	was := k.told[tenant]
	k.mu.Unlock()
	if was == key {
		return nil
	}
	to, err := d.Owners(ctx, tenant)
	if err != nil {
		return err
	}
	if len(to) > 0 {
		n := notifications.Notification{Kind: "aiCredits", App: "ai", Link: Link, Key: key, Title: "Few AI credits are left"}
		n.Body = strconv.FormatInt(int64(l.Left), 10) + " are left. When they are used up, AI stops for everyone here. "
		if l.Out {
			n.Title, n.Body = "Your AI credits are used up", "AI now works only with a key of your own. "
		}
		if d.Open(ctx) {
			n.Body += "You can buy more in Account › AI."
		} else {
			n.Body += "Ask whoever runs this Axiom for more."
		}
		for _, id := range to {
			n.Recipients = append(n.Recipients, strconv.FormatUint(id, 10))
		}
		if _, f := notifications.Notify(service(ctx, tenant), d.Records, n); f != nil {
			return log.Errorf("%s", f.Message)
		}
	}
	k.mu.Lock()
	k.told[tenant] = key
	k.mu.Unlock()
	return nil
}
