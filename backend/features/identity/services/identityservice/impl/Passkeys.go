package impl

import (
	"context"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"gorm.io/gorm"
)

// verify checks what somebody answers with: a code, or a passkey.
func (s *service) verify(ctx context.Context, u identity.User, method, code string, key identityservice.PasskeyAnswer) error {
	if method == identity.FactorPasskey {
		return s.factors.VerifyPasskey(ctx, u, key.ID, key.Answer, key.Origin)
	}
	return s.factors.Verify(ctx, u, method, code)
}

// AskPasskey makes a question for an authenticator.
func (s *service) AskPasskey(args identityservice.AskPasskeyArgs) identityservice.AskPasskeyResponse {
	fail := func(f *features.ServiceResponse) identityservice.AskPasskeyResponse {
		return identityservice.AskPasskeyResponse{Common: *f}
	}
	ctx := args.Context()
	var q factors.Question
	var err error
	switch args.For {
	case identityservice.PasskeyToAdd:
		u, f := s.changing(args.ServiceArgs, args.Token)
		if f != nil {
			return fail(f)
		}
		q, err = s.factors.AskNewPasskey(ctx, u, args.Origin)
	case identityservice.PasskeyToConfirm:
		u, f := s.mine(args.ServiceArgs)
		if f != nil {
			return fail(f)
		}
		q, err = s.factors.AskPasskey(ctx, u, args.Origin)
	case identityservice.PasskeyToStep, identityservice.PasskeyToSignIn:
		if f := check(args.ServiceArgs, "session.login"); f != nil {
			return fail(f)
		}
		if args.For == identityservice.PasskeyToSignIn {
			q, err = s.factors.AskAnyPasskey(args.Origin)
			break
		}
		var u identity.User
		if _, u, err = s.sessions.FindStep(ctx, args.StepID); err == nil {
			q, err = s.factors.AskPasskey(ctx, u, args.Origin)
		}
	default:
		return fail(args.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("a passkey is asked for to add, step, confirm or sign-in, not %q", args.For)))
	}
	if err != nil {
		return fail(s.stepFail(args.ServiceArgs, err))
	}
	return identityservice.AskPasskeyResponse{Common: features.OK(), ID: q.ID, Options: q.Options}
}

// AddPasskey puts a new passkey in use.
func (s *service) AddPasskey(args identityservice.AddPasskeyArgs) identityservice.FactorsResponse {
	u, f := s.changing(args.ServiceArgs, args.Token)
	if f != nil {
		return identityservice.FactorsResponse{Common: *f}
	}
	return s.adding(args.ServiceArgs, args.Token, u, func(tx *gorm.DB, u identity.User) (identity.Factor, []string, error) {
		return s.factors.AddPasskey(tx, u, args.Passkey.ID, args.Passkey.Answer, args.Name, args.Passkey.Origin)
	})
}

// PasskeySignIn signs in whoever the passkey is.
func (s *service) PasskeySignIn(args identityservice.PasskeySignInArgs) identityservice.LoginResponse {
	fail := func(f *features.ServiceResponse) identityservice.LoginResponse {
		return identityservice.LoginResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "session.login"); f != nil {
		return fail(f)
	}
	ctx := args.Context()
	u, err := s.factors.WhosePasskey(ctx, args.Passkey.ID, args.Passkey.Answer, args.Passkey.Origin)
	if err != nil {
		return fail(s.stepFail(args.ServiceArgs, err))
	}
	tenant, f := s.startsIn(args.ServiceArgs, u, args.TenantID)
	if f != nil {
		return fail(f)
	}
	session, err := s.sessions.Proved(ctx, u, tenant)
	if err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	s.found(args.ServiceArgs, u)
	s.limits().Seen(ctx, u.Username, args.Visitor)
	return s.begun(args.ServiceArgs, u, tenant, session, args.Browser)
}
