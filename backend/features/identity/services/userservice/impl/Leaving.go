package impl

import (
	"errors"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/leaving"
	"github.com/SgtFlame/foundation/backend/features/identity/services/userservice"
	"gorm.io/gorm"
)

// AskToLeave asks a person by mail whether their account is to be deleted.
func (s *service) AskToLeave(args userservice.AskToLeaveArgs) userservice.AskToLeaveResponse {
	if f := check(args.ServiceArgs, "user.update", args.UserID); f != nil {
		return userservice.AskToLeaveResponse{Common: *f}
	}
	var u identity.User
	err := s.db.WithContext(args.Context()).First(&u, args.UserID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return userservice.AskToLeaveResponse{Common: *args.Fail(http.StatusNotFound, log.Code("user_not_found").With("userId", args.UserID).New("there is no such user"))}
	}
	k := leaving.Keeper{DB: s.db}
	if err == nil {
		err = k.Ask(args.Context(), u, args.Principal.UserID)
	}
	if err != nil {
		return userservice.AskToLeaveResponse{Common: *k.Fail(args.ServiceArgs, err)}
	}
	return userservice.AskToLeaveResponse{Common: features.OK()}
}

// Leavers lists who goes, or went.
func (s *service) Leavers(args userservice.LeaversArgs) userservice.LeaversResponse {
	if f := check(args.ServiceArgs, "user.list", 0); f != nil {
		return userservice.LeaversResponse{Common: *f}
	}
	var rows []identity.Removal
	if err := s.db.WithContext(args.Context()).Where("kind = ? AND state <> ?", identity.RemovalPerson, identity.RemovalUndone).Order("asked_at DESC, id DESC").Find(&rows).Error; err != nil {
		return userservice.LeaversResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	out := userservice.LeaversResponse{Common: features.OK(), Leavers: []userservice.Leaver{}}
	for _, r := range rows {
		out.Leavers = append(out.Leavers, userservice.Leaver{UserID: r.Subject, Name: r.Name, State: r.State, AskedAt: r.AskedAt, RemoveAt: r.RemoveAt,
			DoneAt: r.DoneAt, Step: r.Step, Error: r.Error, OnAsk: r.AskedBy != r.Subject})
	}
	return out
}
