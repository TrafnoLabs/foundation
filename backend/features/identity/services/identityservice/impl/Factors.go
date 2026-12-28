package impl

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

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
	} else if err := s.verify(ctx, u, args.Method, args.Code, args.Passkey); err != nil {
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
	u, f := s.mine(args.ServiceArgs)
	if f != nil {
		return identityservice.FactorsResponse{Common: *f}
	}
	resp := s.factorsOf(args.ServiceArgs, args.Token)
	if resp.Common.Code != http.StatusOK {
		return resp
	}
	ctx := args.Context()
	resp.Needed = identity.NeedsStep(identity.MayKeepSecrets(ctx, args.Principal))
	kept, err := identity.KeptBy(ctx, u.ID)
	if err != nil { // the methods are shown all the same
		log.With("userId", u.ID).Error(ctx, err, "what an account keeps cannot be read")
	}
	resp.Kept = kept
	if resp.Needed && len(kept) > 0 {
		resp.AskedFrom = identity.AskedFrom(u)
	}
	asking, err := s.asking(args.ServiceArgs, u)
	if err != nil {
		return identityservice.FactorsResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	resp.AskedBy = asking
	return resp
}

// asking are u's tenants that ask them for a second step.
func (s *service) asking(args features.ServiceArgs, u identity.User) (out []identityservice.TenantAsk, err error) {
	tenants, err := identity.TenantsOf(s.db.WithContext(args.Context()), u.ID)
	for _, t := range tenants {
		if t.Asks(args.Context(), u.ID) {
			out = append(out, identityservice.TenantAsk{Name: t.Name, From: t.AsksFrom()})
		}
	}
	return out, err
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
	return s.adding(args.ServiceArgs, args.Token, u, func(tx *gorm.DB, u identity.User) (identity.Factor, []string, error) {
		return s.factors.Confirm(tx, u, args.FactorID, args.Name, args.Code)
	})
}

// adding puts the method that add makes in use. The account's first ends
// every other session and starts one here.
func (s *service) adding(args features.ServiceArgs, token string, u identity.User, add func(tx *gorm.DB, u identity.User) (identity.Factor, []string, error)) identityservice.FactorsResponse {
	ctx := args.Context()
	var added identity.Factor
	var codes []string
	var session *identity.Session
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) (err error) {
		if err := identity.LockUser(tx, &u); err != nil {
			return err
		}
		if added, codes, err = add(tx, u); err != nil || codes == nil {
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
		return identityservice.FactorsResponse{Common: *s.stepFail(args, err)}
	}
	s.factors.ToldAdded(ctx, u, added.Name)
	if session != nil {
		token = session.Refresh
	}
	out := s.factorsOf(args, token)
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
	if f := s.mayTurnOff(args.ServiceArgs, u, args.FactorID); f != nil {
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

// mayTurnOff refuses taking away the last method while the person keeps
// secrets that need one (forge 88l-4), and says which.
func (s *service) mayTurnOff(args features.ServiceArgs, u identity.User, factor uint64) *features.ServiceResponse {
	methods, _, err := s.factors.List(args.Context(), u.ID)
	if err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if len(methods) != 1 || methods[0].ID != factor {
		return nil
	}
	kept, err := identity.KeptBy(args.Context(), u.ID)
	if err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	asking, err := s.asking(args, u)
	if err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if len(asking) > 0 {
		return args.Fail(http.StatusConflict, log.Code("second_factor_kept_for").
			Errorf("%s asks for two-factor sign-in. Add another way before you remove this one", asking[0].Name))
	}
	if len(kept) == 0 {
		return nil
	}
	const most = 5
	what := kept
	if len(kept) > most {
		what = append(slices.Clone(kept[:most]), fmt.Sprintf("%d more", len(kept)-most))
	}
	return args.Fail(http.StatusConflict, log.Code("second_factor_kept_for").
		Errorf("your account needs it while you keep: %s. Remove those first, or add another way before you remove this one", strings.Join(what, "; ")))
}
