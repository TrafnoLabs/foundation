package impl

import (
	"errors"
	"net/http"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
)

// LoseStep mails the person of a sign-in, whose password was right, the link
// to get back in without the second step.
func (s *service) LoseStep(args identityservice.LoseStepArgs) identityservice.LostResponse {
	if f := check(args.ServiceArgs, "session.login"); f != nil {
		return identityservice.LostResponse{Common: *f}
	}
	ctx := args.Context()
	row, u, err := s.sessions.FindStep(ctx, args.StepID)
	if err == nil && (row.SetUp || row.Address) { // there is nothing to lose
		err = identity.ErrStepEnded
	}
	if err != nil {
		return identityservice.LostResponse{Common: *s.stepFail(args.ServiceArgs, err)}
	}
	until, err := s.factors.Lose(ctx, u)
	if err != nil {
		return identityservice.LostResponse{Common: *s.lostFail(args.ServiceArgs, err)}
	}
	log.With("userId", u.ID).Info(ctx, "somebody with the right password lost their second step")
	return identityservice.LostResponse{Common: features.OK(), Until: until}
}

// Lost says what a mailed link does, begins the wait or stops it.
func (s *service) Lost(args identityservice.LostArgs) identityservice.LostResponse {
	fail := func(f *features.ServiceResponse) identityservice.LostResponse {
		return identityservice.LostResponse{Common: *f}
	}
	ctx := args.Context()
	out := identityservice.LostResponse{Common: features.OK()}
	var err error
	if args.Do == identityservice.LostStop && args.Token == "" {
		u, f := s.mine(args.ServiceArgs)
		if f != nil {
			return fail(f)
		}
		if err = s.factors.StopLost(ctx, "", u.ID); err != nil {
			return fail(s.lostFail(args.ServiceArgs, err))
		}
		return out
	}
	if f := check(args.ServiceArgs, "session.login"); f != nil {
		return fail(f)
	}
	switch args.Do {
	case identityservice.LostLook:
		if strings.HasPrefix(args.Token, factors.PasswordLink) {
			out.Does = factors.LinkSetsPassword
			out.Username, err = s.factors.LookPassword(ctx, args.Token)
			break
		}
		out.Does, out.Until, err = s.factors.LookLost(ctx, args.Token)
	case identityservice.LostStart:
		until, e := s.factors.StartLost(ctx, args.Token)
		out.Does, out.Until, err = factors.LinkWaits, &until, e
	case identityservice.LostStop:
		err = s.factors.StopLost(ctx, args.Token, 0)
	default:
		return fail(args.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("a link to get back in is asked to look, start or stop, not %q", args.Do)))
	}
	if err != nil {
		return fail(s.lostFail(args.ServiceArgs, err))
	}
	return out
}

// ReturnLost lets somebody back in with the second link and their password:
// the step it gives sets up a new method.
func (s *service) ReturnLost(args identityservice.ReturnLostArgs) identityservice.LoginResponse {
	fail := func(f *features.ServiceResponse) identityservice.LoginResponse {
		return identityservice.LoginResponse{Common: *f}
	}
	if f := check(args.ServiceArgs, "session.login"); f != nil {
		return fail(f)
	}
	ctx := args.Context()
	u, err := s.factors.LostUser(ctx, args.Token)
	if err != nil {
		return fail(s.lostFail(args.ServiceArgs, err))
	}
	try := s.limits().Try(ctx, u.Username, args.Visitor)
	if f := try.Refusal(args.ServiceArgs); f != nil {
		return identityservice.LoginResponse{Common: *f, RetryAfter: try.RetryAfter}
	}
	if !identity.VerifyPassword(u.PasswordHash, args.Password) {
		return fail(args.Fail(http.StatusForbidden, log.Code("bad_credentials").Public("That password is wrong").New("a wrong password to get back in with")))
	}
	try.Right(ctx)
	tenant, f := s.startsIn(args.ServiceArgs, u, 0)
	if f != nil {
		return fail(f)
	}
	if err := s.factors.ReturnLost(ctx, s.sessions, u, args.Token); err != nil {
		return fail(s.lostFail(args.ServiceArgs, err))
	}
	if err := s.db.WithContext(ctx).First(&u, u.ID).Error; err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	_, step, err := s.sessions.Begin(ctx, u, tenant)
	if err == nil && step == nil {
		err = errors.New("no step to set up a new method")
	}
	if err != nil {
		return fail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	log.With("userId", u.ID).Info(ctx, "let back in after the wait; a new second step is set up")
	return identityservice.LoginResponse{Common: features.OK(), Step: step}
}

// found ends the wait to get back in, once the second step was given.
func (s *service) found(args features.ServiceArgs, u identity.User) {
	if err := s.factors.Found(args.Context(), u.ID); err != nil { // the person can still stop it
		log.With("userId", u.ID).Error(args.Context(), err, "the wait to get back in was not ended")
	}
}

func (s *service) lostFail(args features.ServiceArgs, err error) *features.ServiceResponse {
	switch {
	case errors.Is(err, factors.ErrNoWayBack):
		return args.Fail(http.StatusConflict, log.Code("no_way_back").Public("This account cannot get back in by mail: it needs an address that has been its own for 30 days, and a server that sends mail. Ask an administrator to reset its two-factor sign-in").Wrap(err))
	case errors.Is(err, factors.ErrLostStopped):
		return args.Fail(http.StatusConflict, log.Code("lost_stopped").Public("Somebody signed in to this account said that this was not them. Its password must change first; ask an administrator").Wrap(err))
	case errors.Is(err, factors.ErrLostEnded):
		return args.Fail(http.StatusGone, log.Code("lost_ended").Public("This link has ended or was used already. Sign in and ask for a new one").Wrap(err))
	}
	return s.stepFail(args, err)
}
