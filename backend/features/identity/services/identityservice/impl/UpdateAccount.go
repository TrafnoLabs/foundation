package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"gorm.io/gorm"
)

// UpdateAccount changes the signed-in user's own profile or password. A
// new password needs the current one, ends every session of the user, and
// starts a new one here. Another email address, where the account's notices
// go, needs the person to have confirmed who they are.
func (s *service) UpdateAccount(args identityservice.UpdateAccountArgs) identityservice.UpdateAccountResponse {
	if f := check(args.ServiceArgs, "account.update"); f != nil {
		return identityservice.UpdateAccountResponse{Common: *f}
	}
	u, f := s.me(args.ServiceArgs)
	if f != nil {
		return identityservice.UpdateAccountResponse{Common: *f}
	}
	fail := func(err error) identityservice.UpdateAccountResponse {
		return identityservice.UpdateAccountResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	updates := map[string]any{}
	if args.DisplayName != nil {
		name, err := identity.Name("display name", *args.DisplayName)
		if err != nil {
			return identityservice.UpdateAccountResponse{Common: *invalid(args.ServiceArgs, err)}
		}
		updates["display_name"], u.DisplayName = name, name
	}
	if args.Email != nil {
		email, err := identity.Email(*args.Email)
		if err != nil {
			return identityservice.UpdateAccountResponse{Common: *invalid(args.ServiceArgs, err)}
		}
		if email != u.Email {
			if f := s.confirmed(args.ServiceArgs, args.Token); f != nil {
				return identityservice.UpdateAccountResponse{Common: *f}
			}
			updates["email_since"] = s.clock()
		}
		updates["email"], u.Email = email, email
	}
	if args.NewPassword != "" {
		try := s.limits().Try(args.Context(), u.Username, args.Visitor)
		if f := try.Refusal(args.ServiceArgs); f != nil {
			return identityservice.UpdateAccountResponse{Common: *f, RetryAfter: try.RetryAfter}
		}
		if !identity.VerifyPassword(u.PasswordHash, args.CurrentPassword) {
			return identityservice.UpdateAccountResponse{Common: *args.Fail(http.StatusForbidden,
				log.Code("bad_credentials").Public("The current password is wrong").New("wrong current password"))}
		}
		try.Right(args.Context())
		if err := identity.CheckPassword(args.NewPassword); err != nil {
			return identityservice.UpdateAccountResponse{Common: *invalid(args.ServiceArgs, err)}
		}
		hash, err := identity.HashPassword(args.NewPassword)
		if err != nil {
			return fail(err)
		}
		updates["password_hash"], u.PasswordHash = hash, hash
	}

	var session *identity.Session
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		if len(updates) > 0 {
			if err := tx.Model(&identity.User{}).Where("id = ?", u.ID).Updates(updates).Error; err != nil {
				return err
			}
		}
		if args.NewPassword == "" {
			return nil
		}
		// Whoever was getting in with the old password starts again
		if err := tx.Where("user_id = ?", u.ID).Delete(&identity.LostFactor{}).Error; err != nil {
			return err
		}
		if err := s.sessions.In(tx).SignOutEverywhere(tx, u.ID); err != nil {
			return err
		}
		started, err := s.sessions.In(tx).Continue(args.Context(), u, args.Principal.TenantID)
		session = &started
		return err
	})
	if err != nil {
		return fail(err)
	}
	account, err := s.account(s.db.WithContext(args.Context()), u, args.Principal.TenantID)
	if err != nil {
		return fail(err)
	}
	return identityservice.UpdateAccountResponse{Common: features.OK(), Account: account, Session: session}
}
