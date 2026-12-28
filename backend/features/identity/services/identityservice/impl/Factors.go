package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"gorm.io/gorm"
)

// Confirm proves again who the signed-in person is.
func (s *service) Confirm(args identityservice.ConfirmArgs) identityservice.ConfirmResponse {
	u, f := s.mine(args.ServiceArgs)
	if f != nil {
		return identityservice.ConfirmResponse{Common: *f}
	}
	ctx := args.Context()
	if args.Password != "" {
		try := s.limits().Try(ctx, u.Username, args.Visitor)
		if f := try.Refusal(args.ServiceArgs); f != nil {
			return identityservice.ConfirmResponse{Common: *f, RetryAfter: try.RetryAfter}
		}
		if !identity.VerifyPassword(u.PasswordHash, args.Password) {
			return identityservice.ConfirmResponse{Common: *args.Fail(http.StatusForbidden, log.Code("bad_credentials").Public("That password is wrong").New("a wrong password to confirm with"))}
		}
		try.Right(ctx)
	} else if err := s.factors.Verify(ctx, u, args.Method, args.Code); err != nil {
		return identityservice.ConfirmResponse{Common: *s.stepFail(args.ServiceArgs, err)}
	}
	if err := s.sessions.Confirm(ctx, args.Token); err != nil {
		return identityservice.ConfirmResponse{Common: *sessionEnded(args.ServiceArgs, err)}
	}
	return identityservice.ConfirmResponse{Common: features.OK()}
}

// mine is the signed-in user, who may change their own account.
func (s *service) mine(args features.ServiceArgs) (identity.User, *features.ServiceResponse) {
	if f := check(args, "account.update"); f != nil {
		return identity.User{}, f
	}
	return s.me(args)
}

// confirmed fails unless the person in this session proved who they are a
// moment ago.
func (s *service) confirmed(args features.ServiceArgs, token string) *features.ServiceResponse {
	ok, err := s.sessions.Confirmed(args.Context(), token, args.Principal.UserID)
	if err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if !ok {
		return args.Fail(http.StatusForbidden, log.Code("confirm_needed").Public("Confirm that it is you first, with your password").New("a change to how an account signs in, not confirmed"))
	}
	return nil
}

// changing is the signed-in user, who confirmed who they are.
func (s *service) changing(args features.ServiceArgs, token string) (identity.User, *features.ServiceResponse) {
	u, f := s.mine(args)
	if f == nil {
		f = s.confirmed(args, token)
	}
	return u, f
}

// Factors lists the person's methods.
func (s *service) Factors(args identityservice.FactorsArgs) identityservice.FactorsResponse {
	if _, f := s.mine(args.ServiceArgs); f != nil {
		return identityservice.FactorsResponse{Common: *f}
	}
	return s.factorsOf(args.ServiceArgs, args.Token)
}

func (s *service) factorsOf(args features.ServiceArgs, token string) identityservice.FactorsResponse {
	methods, left, err := s.factors.List(args.Context(), args.Principal.UserID)
	if err != nil {
		return identityservice.FactorsResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	confirmed, err := s.sessions.Confirmed(args.Context(), token, args.Principal.UserID)
	if err != nil {
		return identityservice.FactorsResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	return identityservice.FactorsResponse{Common: features.OK(), Factors: methods, CodesLeft: left, Confirmed: confirmed}
}

// BeginFactor makes the key of a new authenticator app.
func (s *service) BeginFactor(args identityservice.BeginFactorArgs) identityservice.BeginFactorResponse {
	u, f := s.changing(args.ServiceArgs, args.Token)
	if f != nil {
		return identityservice.BeginFactorResponse{Common: *f}
	}
	return s.beginApp(args.ServiceArgs, u)
}

// ConfirmFactor puts a method in use. The account's first ends every
// session that began with the password alone, and starts one here in their
// place.
func (s *service) ConfirmFactor(args identityservice.ConfirmFactorArgs) identityservice.FactorsResponse {
	u, f := s.changing(args.ServiceArgs, args.Token)
	if f != nil {
		return identityservice.FactorsResponse{Common: *f}
	}
	ctx := args.Context()
	var added identity.Factor
	var codes []string
	var session *identity.Session
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) (err error) {
		if err := identity.LockUser(tx, &u); err != nil {
			return err
		}
		if added, codes, err = s.factors.Confirm(tx, u, args.FactorID, args.Name, args.Code); err != nil || codes == nil {
			return err
		}
		in := s.sessions.In(tx)
		if err := in.SignOutEverywhere(tx, u.ID); err != nil {
			return err
		}
		started, err := in.Continue(ctx, u, args.Principal.TenantID)
		if err != nil {
			return err
		}
		session = &started
		return in.Confirm(ctx, started.Refresh)
	})
	if err != nil {
		return identityservice.FactorsResponse{Common: *s.stepFail(args.ServiceArgs, err)}
	}
	s.factors.ToldAdded(ctx, u, added.Name)
	token := args.Token
	if session != nil {
		token = session.Refresh
	}
	out := s.factorsOf(args.ServiceArgs, token)
	out.Codes, out.Session = codes, session
	return out
}

// RenameFactor names a method.
func (s *service) RenameFactor(args identityservice.RenameFactorArgs) identityservice.FactorsResponse {
	u, f := s.changing(args.ServiceArgs, args.Token)
	if f != nil {
		return identityservice.FactorsResponse{Common: *f}
	}
	if err := s.factors.Rename(args.Context(), u.ID, args.FactorID, args.Name); err != nil {
		return identityservice.FactorsResponse{Common: *s.stepFail(args.ServiceArgs, err)}
	}
	return s.factorsOf(args.ServiceArgs, args.Token)
}

// RemoveFactor takes a method away.
func (s *service) RemoveFactor(args identityservice.RemoveFactorArgs) identityservice.FactorsResponse {
	u, f := s.changing(args.ServiceArgs, args.Token)
	if f != nil {
		return identityservice.FactorsResponse{Common: *f}
	}
	if _, err := s.factors.Remove(args.Context(), u, args.FactorID); err != nil {
		return identityservice.FactorsResponse{Common: *s.stepFail(args.ServiceArgs, err)}
	}
	return s.factorsOf(args.ServiceArgs, args.Token)
}

// RecoveryCodes makes new recovery codes.
func (s *service) RecoveryCodes(args identityservice.RecoveryCodesArgs) identityservice.FactorsResponse {
	u, f := s.changing(args.ServiceArgs, args.Token)
	if f != nil {
		return identityservice.FactorsResponse{Common: *f}
	}
	codes, err := s.factors.NewCodes(args.Context(), u)
	if err != nil {
		return identityservice.FactorsResponse{Common: *s.stepFail(args.ServiceArgs, err)}
	}
	out := s.factorsOf(args.ServiceArgs, args.Token)
	out.Codes = codes
	return out
}
