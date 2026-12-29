package impl

import (
	"errors"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/passkey"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"gorm.io/gorm"
)

// GiveStep answers a sign-in's second step, and starts its session.
func (s *service) GiveStep(args identityservice.GiveStepArgs) identityservice.LoginResponse {
	fail := func(f *features.ServiceResponse) identityservice.LoginResponse {
		return identityservice.LoginResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "session.login"); f != nil {
		return fail(f)
	}
	ctx := args.Context()
	row, u, err := s.sessions.FindStep(ctx, args.ID)
	if err == nil {
		err = s.sessions.TryStep(ctx, row)
	}
	if err != nil {
		return fail(s.stepFail(args.ServiceArgs, err))
	}
	if row.Address {
		if args.Method != identity.StepAddress {
			err = factors.ErrWrong
		} else {
			err = s.factors.ProveAddress(ctx, u, args.Code)
		}
		if err != nil {
			return fail(s.addressFail(args.ServiceArgs, err))
		}
		if err := s.sessions.EndStep(ctx, row); err != nil {
			return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
		}
		u.ProveAddress = false
		out := s.begin(args.ServiceArgs, u, row.TenantID, args.Browser) // a second step may be left to set up
		if out.Session.Access != "" {
			s.limits().Seen(ctx, u.Username, args.Visitor)
		}
		return out
	}
	var codes []string
	var added identity.Factor
	var first func(tx *gorm.DB) error
	if row.SetUp {
		first = func(tx *gorm.DB) error {
			if err := identity.LockUser(tx, &u); err != nil {
				return err
			}
			if added, codes, err = s.factors.Confirm(tx, u, args.FactorID, args.Name, args.Code); err != nil {
				return err
			}
			return s.sessions.In(tx).SignOutEverywhere(tx, u.ID)
		}
	} else if err := s.verify(ctx, u, args.Method, args.Code, args.Passkey); err != nil {
		return fail(s.stepFail(args.ServiceArgs, err))
	}
	if !row.SetUp {
		s.found(args.ServiceArgs, u)
		// The person's own second step says who they are as well
		first = func(tx *gorm.DB) error {
			return tx.Model(&identity.User{}).Where("id = ?", u.ID).UpdateColumn("prove_address", false).Error
		}
	}
	session, err := s.sessions.Passed(ctx, row, u, first)
	if err != nil {
		return fail(s.stepFail(args.ServiceArgs, err))
	}
	if row.SetUp {
		s.factors.ToldAdded(ctx, u, added.Name)
	}
	s.limits().Seen(ctx, u.Username, args.Visitor)
	resp := s.begun(args.ServiceArgs, u, row.TenantID, session, args.Browser)
	resp.Codes = codes
	return resp
}

// SetUpStep makes the key of the app a step must set up.
func (s *service) SetUpStep(args identityservice.SetUpStepArgs) identityservice.BeginFactorResponse {
	if f := check(args.ServiceArgs, "session.login"); f != nil {
		return identityservice.BeginFactorResponse{Common: *f}
	}
	row, u, err := s.sessions.FindStep(args.Context(), args.ID)
	if err == nil && !row.SetUp {
		err = identity.ErrStepEnded
	}
	if err != nil {
		return identityservice.BeginFactorResponse{Common: *s.stepFail(args.ServiceArgs, err)}
	}
	return s.beginApp(args.ServiceArgs, u)
}

func (s *service) beginApp(args features.ServiceArgs, u identity.User) identityservice.BeginFactorResponse {
	p, err := s.factors.BeginApp(args.Context(), u)
	if err != nil {
		return identityservice.BeginFactorResponse{Common: *s.stepFail(args, err)}
	}
	return identityservice.BeginFactorResponse{Common: features.OK(), FactorID: p.ID, Key: p.Key, URI: p.URI}
}

// stepFail is the answer to an error of a step or a method.
func (s *service) stepFail(args features.ServiceArgs, err error) *features.ServiceResponse {
	refuse := func(status uint16, code, public string) *features.ServiceResponse {
		return args.Fail(status, log.Code(code).Public(public).Wrap(err))
	}
	switch {
	case errors.Is(err, passkey.ErrWrong):
		return refuse(http.StatusForbidden, "wrong_passkey", "That passkey did not work here. Try again, or use another way")
	case errors.Is(err, factors.ErrAsked):
		return refuse(http.StatusForbidden, "passkey_ended", "That took too long; try the passkey again")
	case errors.Is(err, passkey.ErrNoHost):
		return refuse(http.StatusConflict, "no_passkeys", "This server cannot use passkeys: it has no public address")
	case errors.Is(err, identity.ErrStepEnded):
		return refuse(http.StatusUnauthorized, "step_ended", "This sign-in has ended; start again with your password")
	case errors.Is(err, factors.ErrWrong):
		return refuse(http.StatusForbidden, "wrong_code", "That code is not right, or it was used already. A new one comes every 30 seconds")
	case errors.Is(err, factors.ErrStopped):
		return refuse(http.StatusForbidden, "codes_stopped", "Too many wrong codes were given for this account. Use a recovery code, or ask an administrator to reset two-factor sign-in")
	case errors.Is(err, factors.ErrUnknown):
		return refuse(http.StatusNotFound, "factor_not_found", "There is no such method on this account; start setting it up again")
	case errors.Is(err, factors.ErrTooMany):
		return refuse(http.StatusConflict, "too_many_factors", "This account has as many methods as it may; remove one first")
	case errors.Is(err, factors.ErrNoMethod):
		return refuse(http.StatusConflict, "no_second_step", "Two-factor sign-in is off")
	case errors.Is(err, factors.ErrLongName):
		return refuse(http.StatusBadRequest, "invalid_account", "That name is too long")
	}
	return args.Fail(http.StatusInternalServerError, log.Wrap(err))
}
