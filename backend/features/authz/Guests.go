package authz

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features"
	"gorm.io/gorm"
)

// Guests (forge 26j-4a, RBAC.md › Changed in forge 26j-4a): a guest is a
// person a tenant added who cannot sign in to it, yet holds roles there
// and is the principal of the bot runs they start. Identity knows who is a
// guest where (its guest memberships) and answers through SetGuests, so
// authz never reads identity's tables itself.

// GuestFinder tells whether user is a guest, and only a guest, in tenant,
// reading inside tx when given (a grant's transaction).
type GuestFinder func(ctx context.Context, tx *gorm.DB, tenant, user uint64) (bool, error)

var guests atomic.Pointer[GuestFinder]

// SetGuests sets who answers whether a user is a guest (identity, wired by
// serve.go); nil forgets it, and nobody is then a guest.
func SetGuests(f GuestFinder) {
	if f == nil {
		guests.Store(nil)
		return
	}
	guests.Store(&f)
}

// IsGuest tells whether user is a guest in tenant.
func IsGuest(ctx context.Context, tx *gorm.DB, tenant, user uint64) (bool, error) {
	f := guests.Load()
	if f == nil || tenant == 0 || user == 0 {
		return false, nil
	}
	return (*f)(ctx, tx, tenant, user)
}

// MarkGuest sets p.Guest when p is a user who is a guest in its tenant: for
// a principal made without a session (a job's as, forge 26j-4b), since a
// session's never is.
func MarkGuest(ctx context.Context, p features.Principal) features.Principal {
	if p.Kind != features.PrincipalUser {
		return p
	}
	if g, err := IsGuest(ctx, nil, p.TenantID, p.UserID); err == nil {
		p.Guest = g
	}
	return p
}

// IsOutsider tells whether p is a guest who is no member either (forge
// 099-094): what is never a guest's is refused to an outsider. In a tenant
// that is every guest. In the global tenant everyone who joined is a guest,
// since it has no members, so there it is only who is a member of no tenant.
func IsOutsider(p features.Principal) bool {
	return p.Guest && !IsMember(p)
}

// ErrGuestRole refuses a role a guest may not hold.
var ErrGuestRole = errors.New("a guest may not hold this role")

// GuestMay tells whether a guest may hold role: not a role on the
// application, not the tenant's Owner or Administrator, and an app's role
// only when its manifest says it suits guests. Other built-in and custom
// tenant roles may be granted to a guest like anyone.
func GuestMay(role Role) bool {
	switch {
	case role.Scope == OnApp:
		return false
	case role.ID == RoleOwner || role.ID == RoleAdmin || role.SuperOnly:
		return false
	case role.App != "":
		return role.Guests
	}
	return true
}
