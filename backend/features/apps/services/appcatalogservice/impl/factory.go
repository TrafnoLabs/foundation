package impl

import (
	"context"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"gorm.io/gorm"
)

// Deps are what the service works on, made after the registry.
type Deps struct {
	Projections installs.Projections
	Bus         *bus.Bus
	Registry    *extensions.Registry
	Policy      *authz.Policy
	// Tenant tells whether there is such a tenant.
	Tenant func(ctx context.Context, tenant uint64) (bool, error)
	// TenantMade is when a tenant was made; a purchase for a tenant still to
	// be made joins no other.
	TenantMade func(ctx context.Context, tenant uint64) (time.Time, error)
	// Member tells whether the user is a member of the tenant, not a guest.
	Member func(ctx context.Context, tenant, user uint64) (bool, error)
	// Covered tells whether the tenant is a personal one in which the
	// Personal plan is paid for (forge 79b-2); nil says of none.
	Covered func(ctx context.Context, tenant uint64) (bool, error)
	// Changed announces a change to offers; nil tells nobody.
	Changed func()
	// Always are the apps every tenant has whatever is offered, which are
	// never held.
	Always []string
	// Selling reads what the seller sells, to whom and for how much, in its
	// Billing.
	Selling func(ctx context.Context, seller uint64) (appcatalogservice.Shop, error)
	// Billing runs one of the seller's Billing graphs as that Billing, and
	// gives what it answers. An error it answers comes back as *Refused.
	Billing func(ctx context.Context, seller uint64, graph string, inputs map[string]any) (map[string]any, error)
	// PayLink makes a link in the seller's Billing where the subscription
	// is paid, or, where it ended, a new one for the same item is begun.
	PayLink func(ctx context.Context, seller uint64, subscription, customer, item string, ended bool) (string, error)
	// Base is this server's public address, where Stripe's page leads back.
	Base func() string
	// Tell mails people privately; nil does it at their private addresses.
	Tell func(ctx context.Context, users []uint64, subject, body string)
	// Reach mails people privately and waits for it, and gives how many were
	// reached; nil does it at their private addresses. End deletes a personal
	// tenant nobody has paid for in a long time, once the others in it have
	// what they made (forge 79b-4).
	Reach func(ctx context.Context, users []uint64, subject, body string) int
	End   func(ctx context.Context, tenant uint64) error
	// Goes is the day a tenant is deleted for its trial's end, zero for none.
	Goes func(ctx context.Context, tenant uint64) (time.Time, error)
	// Till reaches the seller's Stripe (forge 88k-4b); without it nobody
	// pays for a personal tenant here either.
	Till Till
	// Left keeps why a tenant's trial was canceled; nil keeps nothing.
	Left func(ctx context.Context, tenant uint64, reason, text string) error
	// Now is the clock; nil is the real one.
	Now func() time.Time
}

// Refused is why the seller's Billing, or Stripe, would not do something,
// as the person asking reads it.
type Refused struct{ Why string }

func (r *Refused) Error() string { return r.Why }

// Option configures the service created by CreateService.
type Option func(*service)

// WithDB sets the application database, holding the catalog's tables.
func WithDB(gdb *gorm.DB) Option { return func(s *service) { s.db = gdb } }

// WithDeps sets the rest, given late.
func WithDeps(deps func() Deps) Option { return func(s *service) { s.deps = deps } }

var (
	instance *service
	once     sync.Once
)

// CreateService returns the singleton appcatalogservice.Service. Options
// are only applied by the first call; later calls return the existing
// instance.
func CreateService(opts ...Option) appcatalogservice.Service {
	once.Do(func() { instance = newService(opts...) })
	return instance
}

func newService(opts ...Option) *service {
	s := &service{}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// New returns a service of its own, not the singleton, for tests.
func New(opts ...Option) appcatalogservice.Service { return newService(opts...) }
