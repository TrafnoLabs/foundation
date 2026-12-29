package impl

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/leaving"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"gorm.io/gorm"
)

// Login checks a username and password and starts a session in the tenant
// asked for, else the one the user last used, else their first. A wrong
// username and a wrong password fail alike, taking as long, and count alike
// against the limits, which refuse before the password is looked at.
func (s *service) Login(args identityservice.LoginArgs) identityservice.LoginResponse {
	if f := check(args.ServiceArgs, "session.login"); f != nil {
		return identityservice.LoginResponse{Common: *f}
	}
	if s.auth.SingleUser() {
		return identityservice.LoginResponse{Common: *args.Fail(http.StatusConflict,
			log.Code("no_account").Public("Set up accounts first").New("no user exists yet"))}
	}
	try := s.limits().Try(args.Context(), args.Username, args.Visitor)
	if f := try.Refusal(args.ServiceArgs); f != nil {
		return identityservice.LoginResponse{Common: *f, RetryAfter: try.RetryAfter}
	}
	tx := s.db.WithContext(args.Context())
	var u identity.User
	err := tx.Where("username = ?", strings.ToLower(strings.TrimSpace(args.Username))).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		identity.VerifyNobody(args.Password)
		return identityservice.LoginResponse{Common: *badCredentials(args.ServiceArgs)}
	}
	if err != nil {
		return identityservice.LoginResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	if !identity.VerifyPassword(u.PasswordHash, args.Password) {
		return identityservice.LoginResponse{Common: *badCredentials(args.ServiceArgs)}
	}
	try.Right(args.Context())
	tenant, f := s.startsIn(args.ServiceArgs, u, args.TenantID)
	if f != nil {
		return identityservice.LoginResponse{Common: *f}
	}
	return s.begin(args.ServiceArgs, u, tenant, args.Browser)
}

// begin starts a session of somebody whose password was right, or gives the
// step that is left.
func (s *service) begin(args features.ServiceArgs, u identity.User, tenant uint64, by identityservice.Browser) identityservice.LoginResponse {
	session, step, err := s.sessions.Begin(args.Context(), u, tenant)
	if err != nil {
		return identityservice.LoginResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	if step != nil {
		log.Tenant(strconv.FormatUint(tenant, 10)).With("userId", u.ID, "tenantId", tenant).Info(args.Context(), "the password was right; a second step is asked")
		out := identityservice.LoginResponse{Common: features.OK(), Step: step}
		if step.ForTenant != 0 {
			if out.Elsewhere, err = s.elsewhere(args, u, tenant); err != nil {
				return identityservice.LoginResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
			}
		}
		return out
	}
	return s.begun(args, u, tenant, session, by)
}

// elsewhere are u's tenants but one that they may enter as they are.
func (s *service) elsewhere(args features.ServiceArgs, u identity.User, but uint64) (out []identity.Tenant, err error) {
	all, err := identity.TenantsOf(s.db.WithContext(args.Context()), u.ID)
	for _, t := range all {
		if err != nil {
			break
		}
		if off, serr := identity.IsSuspended(s.db.WithContext(args.Context()), t.ID); serr != nil || off {
			err = serr
			continue
		}
		must := t.ID == but
		if !must {
			must, err = s.sessions.MustFor(args.Context(), t.ID, u.ID)
		}
		if !must {
			out = append(out, t)
		}
	}
	return out, err
}

// startsIn is the tenant u's session starts in: the one asked for, else the
// last used, else their first. It refuses somebody who may not sign in.
func (s *service) startsIn(args features.ServiceArgs, u identity.User, asked uint64) (uint64, *features.ServiceResponse) {
	if u.Disabled {
		if until, err := leaving.Closed(s.db.WithContext(args.Context()), u.ID); err != nil {
			return 0, args.Fail(http.StatusInternalServerError, log.Wrap(err))
		} else if until != nil {
			return 0, args.Fail(http.StatusForbidden, log.Code("account_closing").With("userId", u.ID).
				Public("This account was deleted. You can bring it back until "+until.UTC().Format("January 2, 2006 at 15:04")+" UTC, with your password or the link you were mailed").New("somebody signed in to a deleted account"))
		}
		return 0, args.Fail(http.StatusForbidden,
			log.Code("account_disabled").With("userId", u.ID).Public("This account is disabled").New("a disabled user tried to sign in"))
	}
	tenant, ok, err := identity.TenantFor(s.db.WithContext(args.Context()), u, asked)
	if err != nil {
		return 0, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if !ok {
		if off, err := identity.OnlySuspended(s.db.WithContext(args.Context()), u.ID); err != nil {
			return 0, args.Fail(http.StatusInternalServerError, log.Wrap(err))
		} else if off {
			return 0, tenantSuspended(args)
		}
		return 0, args.Fail(http.StatusForbidden,
			log.Code("no_tenant").With("userId", u.ID).Public("This account belongs to no tenant; ask an administrator to add it to one").New("a user in no tenant tried to sign in"))
	}
	return tenant, nil
}

// tenantSuspended refuses entering a tenant that is suspended (forge 88k-5).
func tenantSuspended(args features.ServiceArgs) *features.ServiceResponse {
	return args.Fail(http.StatusForbidden, log.Code("tenant_suspended").
		Public("This workspace is suspended, and nobody can open it now. Nothing in it was deleted. Its Owner was told why by email, and can answer that email.").New("the tenant is suspended"))
}

// begun is a started session with its user's account.
func (s *service) begun(args features.ServiceArgs, u identity.User, tenant uint64, session identity.Session, by identityservice.Browser) identityservice.LoginResponse {
	tx := s.db.WithContext(args.Context())
	if err := rememberTenant(tx, &u, tenant); err != nil {
		return identityservice.LoginResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	account, err := s.account(tx, u, tenant)
	if err != nil {
		return identityservice.LoginResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	log.Tenant(strconv.FormatUint(tenant, 10)).With("userId", u.ID, "tenantId", tenant).Info(args.Context(), "signed in")
	return identityservice.LoginResponse{Common: features.OK(), Session: session, Account: account, Device: s.knowDevice(args, account, by)}
}

func badCredentials(args features.ServiceArgs) *features.ServiceResponse {
	return args.Fail(http.StatusUnauthorized, log.Code("bad_credentials").Public("Wrong username or password").New("wrong username or password"))
}
