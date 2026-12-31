package impl

import (
	"errors"
	"net/http"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/limits"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"gorm.io/gorm"
)

type service struct {
	db       *gorm.DB
	auth     *identity.Authenticator
	sessions identity.Sessions
	limits   func() *limits.Limiter
	factors  factors.Keeper
	now      func() time.Time // time.Now when nil
}

var log = logging.In("identity")

func (s *service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// check runs authz.Check for action on the application.
func check(args features.ServiceArgs, action string) *features.ServiceResponse {
	if err := authz.Check(args.Context(), args.Principal, action, "app").Err(action, "app"); err != nil {
		return args.Fail(authz.Status, err)
	}
	return nil
}

// signedIn fails unless a user is signed in, as single-user mode's
// implicit user has no account.
func (s *service) signedIn(args features.ServiceArgs) *features.ServiceResponse {
	if s.auth.SingleUser() || args.Principal.Kind != features.PrincipalUser {
		return args.Fail(http.StatusConflict, log.Code("no_account").Public("Set up accounts first").New("no user is signed in"))
	}
	return nil
}

// me is the signed-in user. A session that was ended is refused though its
// access token still reads well, so that it begins no other.
func (s *service) me(args features.ServiceArgs) (u identity.User, f *features.ServiceResponse) {
	if f := s.signedIn(args); f != nil {
		return u, f
	}
	if err := s.db.WithContext(args.Context()).First(&u, args.Principal.UserID).Error; err != nil {
		return u, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if u.Disabled || identity.EndedSince(u, args.Principal) {
		return u, sessionEnded(args, errors.New("the session was ended"))
	}
	return u, nil
}

// account is u's account in tenant.
func (s *service) account(tx *gorm.DB, u identity.User, tenant uint64) (identityservice.Account, error) {
	tenants, err := identity.TenantsOf(tx, u.ID)
	if err == nil {
		users := []identity.User{u}
		err = identity.MarkSuperAdmins(tx, users)
		u = users[0]
	}
	if err != nil {
		return identityservice.Account{}, err
	}
	until, err := factors.LostOf(tx, u.ID)
	if err != nil {
		return identityservice.Account{}, err
	}
	var asks int64
	err = identity.OpenAsks(tx).Model(&identity.PersonalAsk{}).Where("user_id = ?", u.ID).Count(&asks).Error
	if err != nil {
		return identityservice.Account{}, err
	}
	// That they may have a personal tenant waits as a question does (forge 79b-2)
	offer, err := identity.OfferPersonal(tx.Statement.Context, tx, u)
	if offer {
		asks++
	}
	if err != nil {
		return identityservice.Account{}, err
	}
	due, err := identity.AgreementDue(tx.Statement.Context, tx, u.ID)
	return identityservice.Account{User: u, TenantID: tenant, Tenants: tenants, LostUntil: until, Asks: int(asks), Agreement: due}, err
}

// rememberTenant records where u works, for their next sign-in.
func rememberTenant(tx *gorm.DB, u *identity.User, tenant uint64) error {
	if u.LastTenantID == tenant {
		return nil
	}
	u.LastTenantID = tenant
	return tx.Model(&identity.User{}).Where("id = ?", u.ID).Update("last_tenant_id", tenant).Error
}

// invalid is a 400 invalid_account with err's text, which names nothing
// private.
func invalid(args features.ServiceArgs, err error) *features.ServiceResponse {
	return args.Fail(http.StatusBadRequest, log.Code("invalid_account").Public(err.Error()).Wrap(err))
}
