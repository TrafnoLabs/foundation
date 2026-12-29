package impl

import (
	"errors"
	"net/http"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/leaving"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"gorm.io/gorm"
)

func (s *service) leaving() leaving.Keeper {
	return leaving.Keeper{DB: s.db, Now: s.now}
}

func leavingFail(f *features.ServiceResponse) identityservice.LeavingResponse {
	return identityservice.LeavingResponse{Common: *f}
}

// Leaving is what the person must settle first.
func (s *service) Leaving(args identityservice.LeavingArgs) identityservice.LeavingResponse {
	u, f := s.mine(args.ServiceArgs)
	if f != nil {
		return leavingFail(f)
	}
	settle, err := s.leaving().Look(args.Context(), u.ID)
	if err != nil {
		return leavingFail(args.Fail(http.StatusInternalServerError, log.Wrap(err)))
	}
	return identityservice.LeavingResponse{Common: features.OK(), Settle: settle}
}

// Leave deletes the person's account.
func (s *service) Leave(args identityservice.LeaveArgs) identityservice.LeavingResponse {
	u, f := s.changing(args.ServiceArgs, args.Session)
	if f != nil {
		return leavingFail(f)
	}
	until, f := s.leaving().Close(args.ServiceArgs, u, args.With, u.ID)
	if f != nil {
		return leavingFail(f)
	}
	return identityservice.LeavingResponse{Common: features.OK(), Until: &until}
}

// LeavingLink does what a mailed link is for.
func (s *service) LeavingLink(args identityservice.LeavingLinkArgs) identityservice.LeavingResponse {
	if f := check(args.ServiceArgs, "session.login"); f != nil {
		return leavingFail(f)
	}
	k := s.leaving()
	l, err := k.LookLink(args.Context(), args.Token)
	if err != nil {
		return leavingFail(k.Fail(args.ServiceArgs, err))
	}
	out := identityservice.LeavingResponse{Common: features.OK(), Does: l.Does, Until: &l.Until, Name: l.User.Username, Guest: l.Guest, Settle: l.Settle}
	switch {
	case args.Do == identityservice.LeavingLook:
	case args.Do == identityservice.LeavingConfirm && l.Does == leaving.LinkConfirms:
		until, f := k.Close(args.ServiceArgs, l.User, args.With, l.User.ID)
		if f != nil {
			return leavingFail(f)
		}
		out.Until = &until
	case args.Do == identityservice.LeavingUndo && l.Does == leaving.LinkUndoes:
		if err := k.Undo(args.ServiceArgs, l.User.ID); err != nil {
			return leavingFail(k.Fail(args.ServiceArgs, err))
		}
	default:
		return leavingFail(args.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("this link is not for %q", args.Do)))
	}
	return out
}

// ComeBack brings a deleted account back with its password, under the same
// limits as signing in.
func (s *service) ComeBack(args identityservice.ComeBackArgs) identityservice.ComeBackResponse {
	if f := check(args.ServiceArgs, "session.login"); f != nil {
		return identityservice.ComeBackResponse{Common: *f}
	}
	try := s.limits().Try(args.Context(), args.Username, args.Visitor)
	if f := try.Refusal(args.ServiceArgs); f != nil {
		return identityservice.ComeBackResponse{Common: *f, RetryAfter: try.RetryAfter}
	}
	var u identity.User
	err := s.db.WithContext(args.Context()).Where("username = ?", strings.ToLower(strings.TrimSpace(args.Username))).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		identity.VerifyNobody(args.Password)
		return identityservice.ComeBackResponse{Common: *badCredentials(args.ServiceArgs)}
	}
	if err != nil {
		return identityservice.ComeBackResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	if !identity.VerifyPassword(u.PasswordHash, args.Password) {
		return identityservice.ComeBackResponse{Common: *badCredentials(args.ServiceArgs)}
	}
	try.Right(args.Context())
	k := s.leaving()
	if err := k.Undo(args.ServiceArgs, u.ID); err != nil {
		return identityservice.ComeBackResponse{Common: *k.Fail(args.ServiceArgs, err)}
	}
	return identityservice.ComeBackResponse{Common: features.OK()}
}
