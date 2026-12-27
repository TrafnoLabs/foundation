package impl

import (
	"context"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/identity/limits"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"gorm.io/gorm"
)

// Deps are the other features an invitation works through, made after the
// registry (wiring/invitations.go). An operation given args checks access
// as their principal and answers nil when it did what it was asked.
type Deps struct {
	Presets func() []invitationservice.Preset
	// Apps are the applications that can be offered.
	Apps func(args features.ServiceArgs) ([]invitationservice.App, *features.ServiceResponse)
	// Offer offers an application to a tenant.
	Offer func(args features.ServiceArgs, tenant uint64, app string) *features.ServiceResponse
	// Install installs one with what it requires; installed already is done.
	Install func(args features.ServiceArgs, tenant uint64, app string) *features.ServiceResponse
	// Pin puts favorites in the principal's Default workspace, in order.
	Pin func(args features.ServiceArgs, pins []invitationservice.Pin) *features.ServiceResponse
	// DeleteTenant and RemoveMember are tenantservice's.
	DeleteTenant func(args features.ServiceArgs, tenant uint64) *features.ServiceResponse
	RemoveMember func(args features.ServiceArgs, tenant, user uint64) *features.ServiceResponse
	// CanMail tells whether the deployment has a mail sender, and Mail
	// sends through it.
	CanMail func(ctx context.Context) bool
	Mail    func(ctx context.Context, m guest.Message) error
	// PublicBase is the server's public address, "" when it was not told
	// (serve --public-url).
	PublicBase func() string
}

// Option configures the service created by CreateService.
type Option func(*service)

// WithDB sets the application database.
func WithDB(gdb *gorm.DB) Option { return func(s *service) { s.db = gdb } }

// WithSigner sets what signs links and sessions.
func WithSigner(sg *identity.Signer) Option { return func(s *service) { s.signer = sg } }

// WithDeps sets the rest, given late.
func WithDeps(deps func() Deps) Option { return func(s *service) { s.deps = deps } }

// WithWaits sets the waits before a failed setup is tried again; after the
// last it is given up.
func WithWaits(waits ...time.Duration) Option { return func(s *service) { s.waits = waits } }

// WithNow sets the clock, for tests.
func WithNow(now func() time.Time) Option { return func(s *service) { s.now = now } }

// WithLimits sets the sign-in limits, for tests; the server's
// (limits.Installed) otherwise.
func WithLimits(l *limits.Limiter) Option {
	return func(s *service) { s.limits = func() *limits.Limiter { return l } }
}

var (
	instance *service
	once     sync.Once
)

// CreateService returns the singleton invitationservice.Service. Options
// are only applied by the first call; later calls return the existing
// instance.
func CreateService(opts ...Option) invitationservice.Service {
	once.Do(func() { instance = newService(opts...) })
	return instance
}

func newService(opts ...Option) *service {
	// A new tenant is given its base applications at the same time, which
	// may refuse an install: the waits outlast that
	s := &service{now: time.Now, limits: limits.Installed, waits: []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second, 2 * time.Minute}}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// New returns a service of its own, not the singleton, for tests.
func New(opts ...Option) invitationservice.Service { return newService(opts...) }
