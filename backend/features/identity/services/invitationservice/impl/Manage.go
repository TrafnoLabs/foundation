package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"gorm.io/gorm"
)

// Send mails an open invitation again and gives it its full time.
func (s *service) Send(args invitationservice.SendArgs) invitationservice.SendResponse {
	fail := func(f *features.ServiceResponse) invitationservice.SendResponse {
		return invitationservice.SendResponse{Common: *f}
	}
	if f := check(args.ServiceArgs); f != nil {
		return fail(f)
	}
	inv, f := s.open(args.ServiceArgs, args.ID)
	if f != nil {
		return fail(f)
	}
	if inv.Setup != identity.InviteSetupReady {
		return fail(refuse(args.ServiceArgs, http.StatusConflict, "not_ready", "the tenant is not set up yet"))
	}
	if !s.deps().CanMail(args.Context()) {
		return fail(refuse(args.ServiceArgs, http.StatusConflict, "no_mail_sender", "this deployment has no mail sender: choose one in Settings, or copy the link yourself"))
	}
	inv.ExpiresAt = s.now().Add(identity.InviteLifetime)
	if err := s.db.WithContext(args.Context()).Model(&identity.Invitation{}).Where("id = ?", inv.ID).Update("expires_at", inv.ExpiresAt).Error; err != nil {
		return fail(internal(args.ServiceArgs, err))
	}
	if err := s.mail(args.Context(), inv); err != nil {
		return fail(refuse(args.ServiceArgs, http.StatusBadGateway, "mail_failed", "the email could not be sent; copy the link instead"))
	}
	return invitationservice.SendResponse{Common: features.OK()}
}

// Retry tries a failed setup again, with its attempts before it.
func (s *service) Retry(args invitationservice.RetryArgs) invitationservice.RetryResponse {
	fail := func(f *features.ServiceResponse) invitationservice.RetryResponse {
		return invitationservice.RetryResponse{Common: *f}
	}
	if f := check(args.ServiceArgs); f != nil {
		return fail(f)
	}
	inv, f := s.open(args.ServiceArgs, args.ID)
	if f != nil {
		return fail(f)
	}
	r := s.db.WithContext(args.Context()).Model(&identity.Invitation{}).Where("id = ? AND setup = ?", inv.ID, identity.InviteSetupFailed).
		Updates(map[string]any{"setup": identity.InviteSetupPending, "attempts": 0, "next_at": s.now(), "error": ""})
	if r.Error != nil {
		return fail(internal(args.ServiceArgs, r.Error))
	}
	if r.RowsAffected == 0 {
		return fail(refuse(args.ServiceArgs, http.StatusConflict, "not_failed", "nothing failed to try again"))
	}
	if taken, ok := s.take(args.Context(), inv.ID); ok {
		go s.setUp(taken)
	}
	return invitationservice.RetryResponse{Common: features.OK()}
}

// Cancel ends an open invitation. Its tenant is deleted, or, when someone
// else is in it by now, only the invited person is taken out of it.
func (s *service) Cancel(args invitationservice.CancelArgs) invitationservice.CancelResponse {
	fail := func(f *features.ServiceResponse) invitationservice.CancelResponse {
		return invitationservice.CancelResponse{Common: *f}
	}
	if f := check(args.ServiceArgs); f != nil {
		return fail(f)
	}
	inv, f := s.find(args.ServiceArgs, args.ID)
	if f != nil {
		return fail(f)
	}
	if inv.SignUpID != nil && args.Principal.Kind != features.PrincipalService {
		return fail(refuse(args.ServiceArgs, http.StatusConflict, "signed_up", "%s signed up and gave a card: end the subscription instead, on the tenant's Subscription tab", inv.Email))
	}
	tx := s.db.WithContext(args.Context())
	if inv.AcceptedAt != nil {
		return fail(closed(args.ServiceArgs, inv))
	}
	if inv.RevokedAt == nil { // else an earlier Cancel that stopped before the tenant
		r := tx.Model(&identity.Invitation{}).Where("id = ? AND accepted_at IS NULL AND revoked_at IS NULL", inv.ID).Update("revoked_at", s.now())
		if r.Error != nil {
			return fail(internal(args.ServiceArgs, r.Error))
		}
		if r.RowsAffected == 0 {
			return fail(refuse(args.ServiceArgs, http.StatusConflict, "invitation_changed", "this invitation was just accepted or cancelled"))
		}
	}
	out := invitationservice.CancelResponse{Common: features.OK()}
	var there, others int64
	if err := tx.Model(&identity.Tenant{}).Where("id = ?", inv.TenantID).Count(&there).Error; err != nil {
		return fail(internal(args.ServiceArgs, err))
	}
	if err := tx.Model(&identity.Membership{}).Where("tenant_id = ? AND user_id <> ?", inv.TenantID, inv.UserID).Count(&others).Error; err != nil {
		return fail(internal(args.ServiceArgs, err))
	}
	// The tenant is this invitation's own making, so whoever may cancel it
	// may take it away: the server does, as itself
	as := args.ServiceArgs
	as.Principal = features.ServicePrincipal(inv.TenantID)
	switch {
	case there == 0:
	case others > 0:
		out.TenantKept = true
		f = s.deps().RemoveMember(as, inv.TenantID, inv.UserID)
	default:
		f = s.deps().DeleteTenant(as, inv.TenantID)
	}
	if f != nil && f.Code != http.StatusNotFound {
		return fail(f)
	}
	// An account nobody ever signed in to and that is in nothing else
	err := tx.Transaction(func(tx *gorm.DB) error {
		var left int64
		if err := tx.Model(&identity.Membership{}).Where("user_id = ?", inv.UserID).Count(&left).Error; err != nil || left > 0 {
			return err
		}
		return tx.Model(&identity.User{}).Where("id = ? AND password_hash = ?", inv.UserID, identity.NoPasswordInvited).Update("disabled", true).Error
	})
	if err != nil {
		return fail(internal(args.ServiceArgs, err))
	}
	log.With("invitationId", inv.ID, "tenantId", inv.TenantID, "tenantKept", out.TenantKept).Info(args.Context(), "an invitation was cancelled")
	return out
}
