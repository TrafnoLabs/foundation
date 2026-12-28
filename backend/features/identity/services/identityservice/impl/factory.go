package impl

import (
	"context"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/limits"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"gorm.io/gorm"
)

// Option configures the service created by CreateService.
type Option func(*service)

// WithDB sets the application database, holding identity's tables.
func WithDB(gdb *gorm.DB) Option {
	return func(s *service) {
		s.db = gdb
	}
}

// WithAuthenticator sets the request authenticator: its signer issues the
// tokens, and setup ends its single-user mode.
func WithAuthenticator(a *identity.Authenticator) Option {
	return func(s *service) {
		s.auth = a
	}
}

// WithLimits sets the sign-in limits, for tests; the server's
// (limits.Installed) otherwise.
func WithLimits(l *limits.Limiter) Option {
	return func(s *service) {
		s.limits = func() *limits.Limiter { return l }
	}
}

// WithNotices sets who tells people about their account, for tests; the
// installed one (factors.Install) otherwise.
func WithNotices(tell func(ctx context.Context, u identity.User, n factors.Notice)) Option {
	return func(s *service) {
		s.factors.Tell = tell
	}
}

// WithNow sets the clock, for tests.
func WithNow(now func() time.Time) Option {
	return func(s *service) {
		s.now = now
	}
}

var (
	instance *service
	once     sync.Once
)

// CreateService returns the singleton identityservice.Service. Options are
// only applied by the first call; later calls return the existing instance.
func CreateService(opts ...Option) identityservice.Service {
	once.Do(func() {
		instance = newService(opts...)
	})
	return instance
}

func newService(opts ...Option) *service {
	s := &service{limits: limits.Installed}
	for _, opt := range opts {
		opt(s)
	}
	s.sessions = identity.Sessions{DB: s.db, Signer: s.auth.Signer()}
	s.sessions.Now, s.factors.Now = s.now, s.now
	s.factors.DB, s.factors.Cipher = s.db, s.auth.Signer().Cipher()
	return s
}
