package impl

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
)

// The private address (forge 79a-3): given and read by its person alone.

// PrivateAddress is the signed-in person's.
func (s *service) PrivateAddress(args identityservice.PrivateAddressArgs) identityservice.PrivateAddressResponse {
	u, f := s.mine(args.ServiceArgs)
	if f != nil {
		return identityservice.PrivateAddressResponse{Common: *f}
	}
	return s.privateAddress(args.ServiceArgs, u)
}

func (s *service) privateAddress(args features.ServiceArgs, u identity.User) identityservice.PrivateAddressResponse {
	row, err := identity.PrivateAddressOf(s.db.WithContext(args.Context()), u.ID)
	if err != nil {
		return identityservice.PrivateAddressResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	out := identityservice.PrivateAddressResponse{Common: features.OK(), Address: row.Address, Since: row.Since}
	if row.Code != "" && row.CodeUntil != nil && s.clock().Before(*row.CodeUntil) && row.Pending != row.Address {
		out.Pending = row.Pending
	}
	return out
}

// GiveAddress mails the code to the address that is to be it.
func (s *service) GiveAddress(args identityservice.GiveAddressArgs) identityservice.PrivateAddressResponse {
	u, f := s.changing(args.ServiceArgs, args.Token)
	if f != nil {
		return identityservice.PrivateAddressResponse{Common: *f}
	}
	if err := s.factors.GiveAddress(args.Context(), u, args.Address, args.Mine); err != nil {
		return identityservice.PrivateAddressResponse{Common: *s.addressFail(args.ServiceArgs, err)}
	}
	return s.privateAddress(args.ServiceArgs, u)
}

// ConfirmAddress takes the code.
func (s *service) ConfirmAddress(args identityservice.ConfirmAddressArgs) identityservice.PrivateAddressResponse {
	u, f := s.mine(args.ServiceArgs)
	if f != nil {
		return identityservice.PrivateAddressResponse{Common: *f}
	}
	if err := s.factors.ConfirmAddress(args.Context(), u, args.Code); err != nil {
		return identityservice.PrivateAddressResponse{Common: *s.addressFail(args.ServiceArgs, err)}
	}
	log.With("userId", u.ID).Info(args.Context(), "a private address was confirmed")
	return s.privateAddress(args.ServiceArgs, u)
}

// MailStep mails the code a step asks for.
func (s *service) MailStep(args identityservice.MailStepArgs) identityservice.MailStepResponse {
	if f := check(args.ServiceArgs, "session.login"); f != nil {
		return identityservice.MailStepResponse{Common: *f}
	}
	row, u, err := s.sessions.FindStep(args.Context(), args.ID)
	if err == nil && !row.Address {
		err = identity.ErrStepEnded
	}
	var to string
	if err == nil {
		to, err = s.factors.AskAddress(args.Context(), u)
	}
	if err != nil {
		return identityservice.MailStepResponse{Common: *s.addressFail(args.ServiceArgs, err)}
	}
	return identityservice.MailStepResponse{Common: features.OK(), Address: to}
}

// ForgotPassword answers alike, and at once, whether or not there is such an
// account and it has a private address.
func (s *service) ForgotPassword(args identityservice.ForgotPasswordArgs) identityservice.ForgotPasswordResponse {
	if f := check(args.ServiceArgs, "session.login"); f != nil {
		return identityservice.ForgotPasswordResponse{Common: *f}
	}
	username := strings.ToLower(strings.TrimSpace(args.Username))
	// Counted apart from the password's own tries, which nobody should use up
	try := s.limits().Try(args.Context(), "forgot password: "+username, args.Visitor)
	if f := try.Refusal(args.ServiceArgs); f != nil {
		return identityservice.ForgotPasswordResponse{Common: *f, RetryAfter: try.RetryAfter}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(args.Context()), time.Minute)
		defer cancel()
		if err := s.factors.ForgotPassword(ctx, username); err != nil {
			log.Error(ctx, err, "the link to a new password was not mailed")
		}
	}()
	return identityservice.ForgotPasswordResponse{Common: features.OK()}
}

// NewPassword sets the password with the mailed link.
func (s *service) NewPassword(args identityservice.NewPasswordArgs) identityservice.NewPasswordResponse {
	if f := check(args.ServiceArgs, "session.login"); f != nil {
		return identityservice.NewPasswordResponse{Common: *f}
	}
	if err := identity.CheckPassword(args.Password); err != nil {
		return identityservice.NewPasswordResponse{Common: *invalid(args.ServiceArgs, err)}
	}
	u, err := s.factors.NewPassword(args.Context(), args.Token, args.Password)
	if err != nil {
		return identityservice.NewPasswordResponse{Common: *s.lostFail(args.ServiceArgs, err)}
	}
	identity.Changed()
	log.With("userId", u.ID).Info(args.Context(), "a new password was set with a mailed link")
	return identityservice.NewPasswordResponse{Common: features.OK()}
}

// knowDevice notes the browser that opened a personal side, and tells its
// person of one they have not used before. Signing in never fails for it.
func (s *service) knowDevice(args features.ServiceArgs, a identityservice.Account, by identityservice.Browser) string {
	if !slices.ContainsFunc(a.Tenants, func(t identity.Tenant) bool { return t.ID == a.TenantID && t.Personal() }) {
		return ""
	}
	keep, err := s.factors.KnowDevice(args.Context(), a.User, by.Device, browserName(by.Name))
	if err != nil {
		log.With("userId", a.User.ID).Error(args.Context(), err, "the browser that opened a personal tenant was not noted")
	}
	if keep == by.Device {
		return ""
	}
	return keep
}

// browserName is what a person calls the browser with this User-Agent,
// never its own words, which whoever signs in writes.
func browserName(agent string) string {
	find := func(names ...string) string {
		for i := 0; i+1 < len(names); i += 2 {
			if strings.Contains(agent, names[i]) {
				return names[i+1]
			}
		}
		return ""
	}
	name := find("Edg", "Edge", "OPR/", "Opera", "Firefox/", "Firefox", "FxiOS", "Firefox", "Chrome/", "Chrome", "CriOS", "Chrome", "Safari/", "Safari")
	on := find("iPhone", "an iPhone", "iPad", "an iPad", "Android", "an Android phone or tablet", "Windows", "Windows", "Mac OS X", "a Mac", "Linux", "Linux")
	if name == "" {
		name = "a browser"
	}
	if on != "" {
		name += " on " + on
	}
	return "with " + name
}

func (s *service) addressFail(args features.ServiceArgs, err error) *features.ServiceResponse {
	refuse := func(status uint16, code, public string) *features.ServiceResponse {
		return args.Fail(status, log.Code(code).Public(public).Wrap(err))
	}
	switch {
	case errors.Is(err, factors.ErrSameAddress):
		return refuse(http.StatusConflict, "same_address", "This is the address your account has, which a business may read. Give another, or say that nobody but you reads it")
	case errors.Is(err, factors.ErrManyCodes):
		return refuse(http.StatusTooManyRequests, "too_many_codes", "Five codes were mailed within an hour. Try again later")
	case errors.Is(err, factors.ErrNoCode):
		return refuse(http.StatusForbidden, "code_ended", "That code has ended. Have a new one mailed")
	case errors.Is(err, factors.ErrWrong):
		return refuse(http.StatusForbidden, "wrong_code", "That is not the code that was mailed last")
	case errors.Is(err, factors.ErrNoMail):
		return refuse(http.StatusConflict, "no_mail", "This server could not send the mail, so the address cannot be confirmed. Whoever looks after the server sets up mail in Settings")
	case errors.Is(err, factors.ErrNoAddress), errors.Is(err, identity.ErrBadEmail):
		return refuse(http.StatusBadRequest, "invalid_address", err.Error())
	}
	return s.stepFail(args, err)
}
