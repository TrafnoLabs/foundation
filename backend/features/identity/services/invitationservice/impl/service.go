package impl

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/limits"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"gorm.io/gorm"
)

type service struct {
	db     *gorm.DB
	signer *identity.Signer
	limits func() *limits.Limiter
	deps   func() Deps
	waits  []time.Duration
	now    func() time.Time
}

var log = logging.In("identity").Tags("invitation")

// needed are what inviting does: an invitation is no way around any of them.
var needed = []string{"user.invite", "tenant.create", "appCatalog.offer"}

// check refuses a caller who may not invite.
func check(args features.ServiceArgs, more ...string) *features.ServiceResponse {
	for _, action := range append(append([]string{}, needed...), more...) {
		if err := authz.Check(args.Context(), args.Principal, action, authz.OnApp).Err(action, authz.OnApp); err != nil {
			return args.Fail(authz.Status, err)
		}
	}
	return nil
}

func internal(args features.ServiceArgs, err error) *features.ServiceResponse {
	return args.Fail(http.StatusInternalServerError, log.Wrap(err))
}

// refuse is a refusal whose message the caller reads.
func refuse(args features.ServiceArgs, status uint16, code, format string, a ...any) *features.ServiceResponse {
	err := log.Code(code).Errorf(format, a...)
	return args.Fail(status, log.Code(code).Public(err.Error()).Wrap(err))
}

func invalid(args features.ServiceArgs, err error) *features.ServiceResponse {
	return refuse(args, http.StatusBadRequest, "invalid_invitation", "%s", err.Error())
}

// find reads an invitation an administrator names.
func (s *service) find(args features.ServiceArgs, id uint64) (identity.Invitation, *features.ServiceResponse) {
	var inv identity.Invitation
	err := s.db.WithContext(args.Context()).First(&inv, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return inv, refuse(args, http.StatusNotFound, "invitation_not_found", "there is no such invitation")
	}
	if err != nil {
		return inv, internal(args, err)
	}
	return inv, nil
}

// open is find for an invitation nobody has accepted or cancelled.
func (s *service) open(args features.ServiceArgs, id uint64) (identity.Invitation, *features.ServiceResponse) {
	inv, f := s.find(args, id)
	if f != nil {
		return inv, f
	}
	return inv, closed(args, inv)
}

func closed(args features.ServiceArgs, inv identity.Invitation) *features.ServiceResponse {
	switch {
	case inv.RevokedAt != nil:
		return refuse(args, http.StatusGone, "invitation_cancelled", "this invitation was cancelled")
	case inv.AcceptedAt != nil:
		return refuse(args, http.StatusConflict, "invitation_accepted", "this invitation was accepted already")
	}
	return nil
}

// url is the link a person accepts with. Its token follows #, which
// browsers keep to themselves, so no server or log sees it.
func (s *service) url(inv identity.Invitation) string {
	base := inv.Base
	if f := s.deps().PublicBase; f != nil && f() != "" {
		base = f()
	}
	return strings.TrimRight(base, "/") + "/invite#" + s.signer.InviteToken(inv)
}

// firstStep is what the invitation's preset says to do first.
func (s *service) firstStep(inv identity.Invitation) string {
	if inv.Preset == "" {
		return ""
	}
	for _, p := range s.deps().Presets() {
		if p.ID == inv.Preset {
			return p.FirstStep
		}
	}
	return ""
}

// userName is a user's name, "" when there is no such user.
func (s *service) userName(tx *gorm.DB, id uint64) string {
	var users []identity.User
	if err := tx.Where("id = ?", id).Limit(1).Find(&users).Error; err != nil || len(users) == 0 {
		return ""
	}
	if users[0].DisplayName != "" {
		return users[0].DisplayName
	}
	return users[0].Username
}

// List is every invitation, newest first.
func (s *service) List(args invitationservice.ListArgs) invitationservice.ListResponse {
	if f := check(args.ServiceArgs); f != nil {
		return invitationservice.ListResponse{Common: *f}
	}
	tx := s.db.WithContext(args.Context())
	var rows []identity.Invitation
	if err := tx.Order("created_at DESC, id DESC").Limit(500).Find(&rows).Error; err != nil {
		return invitationservice.ListResponse{Common: *internal(args.ServiceArgs, err)}
	}
	names := map[uint64]string{}
	out := make([]invitationservice.Item, len(rows))
	for i, inv := range rows {
		by, ok := names[inv.InvitedBy]
		if !ok {
			by = s.userName(tx, inv.InvitedBy)
			names[inv.InvitedBy] = by
		}
		out[i] = invitationservice.Item{Invitation: inv, Plan: planOf(inv), InvitedBy: by, Status: invitationservice.StatusOf(inv, s.now())}
	}
	return invitationservice.ListResponse{Common: features.OK(), Invitations: out}
}

// Options is what the form offers.
func (s *service) Options(args invitationservice.OptionsArgs) invitationservice.OptionsResponse {
	if f := check(args.ServiceArgs); f != nil {
		return invitationservice.OptionsResponse{Common: *f}
	}
	d := s.deps()
	apps, f := d.Apps(args.ServiceArgs)
	if f != nil {
		return invitationservice.OptionsResponse{Common: *f}
	}
	known := map[string]bool{}
	for _, a := range apps {
		known[a.App] = true
	}
	have := func(ids []string) []string {
		out := []string{}
		for _, id := range ids {
			if known[id] {
				out = append(out, id)
			}
		}
		return out
	}
	presets := []invitationservice.Preset{}
	for _, p := range d.Presets() {
		p.Install, p.Offer = have(p.Install), have(p.Offer)
		presets = append(presets, p)
	}
	return invitationservice.OptionsResponse{Common: features.OK(), Presets: presets, Apps: apps, Mail: d.CanMail(args.Context())}
}

// Link is an open invitation's link.
func (s *service) Link(args invitationservice.LinkArgs) invitationservice.LinkResponse {
	if f := check(args.ServiceArgs); f != nil {
		return invitationservice.LinkResponse{Common: *f}
	}
	inv, f := s.open(args.ServiceArgs, args.ID)
	if f != nil {
		return invitationservice.LinkResponse{Common: *f}
	}
	if s.now().After(inv.ExpiresAt) {
		return invitationservice.LinkResponse{Common: *expired(args.ServiceArgs)}
	}
	if inv.Personal {
		return invitationservice.LinkResponse{Common: *refuse(args.ServiceArgs, http.StatusForbidden, "personal_side", "this opens somebody's personal tenant: send it to them instead")}
	}
	if inv.Guest {
		// this link sets the password of an account that was there before
		if f := check(args.ServiceArgs, "user.update"); f != nil {
			return invitationservice.LinkResponse{Common: *f}
		}
	}
	log.With("invitationId", inv.ID).Info(args.Context(), "an invitation's link was copied")
	return invitationservice.LinkResponse{Common: features.OK(), URL: s.url(inv)}
}

func expired(args features.ServiceArgs) *features.ServiceResponse {
	return refuse(args, http.StatusGone, "invitation_expired", "this invitation has expired; ask for it to be sent again")
}
