package impl

import (
	"errors"
	"net/http"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/services/userservice"
	"gorm.io/gorm"
)

// ResetFactors takes a person's second steps away.
func (s *service) ResetFactors(args userservice.ResetFactorsArgs) userservice.ResetFactorsResponse {
	fail := func(status uint16, err error) userservice.ResetFactorsResponse {
		return userservice.ResetFactorsResponse{Common: *args.Fail(status, err)}
	}
	if f := check(args.ServiceArgs, "user.update", args.UserID); f != nil {
		return userservice.ResetFactorsResponse{Common: *f}
	}
	tx := s.db.WithContext(args.Context())
	if authz.Installed() != nil {
		supers, err := identity.SuperAdmins(tx)
		if err != nil {
			return fail(http.StatusInternalServerError, log.Wrap(err))
		}
		if !slices.Contains(supers, args.Principal.UserID) {
			return fail(authz.Status, log.Code("super_admin_only").Public("Only a Super Administrator can reset two-factor sign-in").New("a reset of second steps by somebody else"))
		}
	}
	if args.Principal.UserID == args.UserID {
		return fail(http.StatusConflict, log.Code("own_account").Public("Change your own two-factor sign-in in Account › Security").New("a Super Administrator tried to reset their own second steps"))
	}
	var u identity.User
	if err := tx.First(&u, args.UserID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fail(http.StatusNotFound, log.Code("user_not_found").With("userId", args.UserID).New("there is no such user"))
		}
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if err := (factors.Keeper{DB: s.db}).Reset(args.Context(), identity.Sessions{DB: s.db}, u); err != nil {
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if pol := authz.Installed(); pol != nil {
		pol.Audit(args.Context(), authz.AccessAudit{Kind: authz.AuditSecondStep, UserID: u.ID, ActorID: args.Principal.UserID, Action: "reset", Resource: authz.Resource("user", u.ID)})
	}
	identity.ByAdministrator(args.Context(), u.ID, identity.NoSecondStep)
	log.With("userId", u.ID).Info(args.Context(), "second steps were reset by an administrator")
	out, err := summary(tx, u)
	if err != nil {
		return fail(http.StatusInternalServerError, log.Wrap(err))
	}
	return userservice.ResetFactorsResponse{Common: features.OK(), User: out}
}
