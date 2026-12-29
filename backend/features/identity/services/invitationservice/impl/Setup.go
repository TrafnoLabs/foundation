package impl

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"gorm.io/gorm"
)

// lease is how long a process holds a setup without a sign of life: longer
// than any one step takes.
const lease = 5 * time.Minute

// due are the setups to take up: those waiting whose time has come, and
// those whose process stopped.
func due(tx *gorm.DB, now time.Time) *gorm.DB {
	return tx.Where("revoked_at IS NULL AND ((setup = ? AND next_at <= ?) OR (setup = ? AND lease_until < ?))",
		identity.InviteSetupPending, now, identity.InviteSetupRunning, now)
}

// take holds a due setup for this process, if none holds it.
func (s *service) take(ctx context.Context, id uint64) (identity.Invitation, bool) {
	now := s.now()
	var inv identity.Invitation
	r := due(s.db.WithContext(ctx).Model(&identity.Invitation{}).Where("id = ?", id), now).
		Updates(map[string]any{"setup": identity.InviteSetupRunning, "lease_until": now.Add(lease), "attempts": gorm.Expr("attempts + 1")})
	if r.Error != nil || r.RowsAffected != 1 {
		return inv, false
	}
	return inv, s.db.WithContext(ctx).First(&inv, id).Error == nil
}

// Sweep takes up every due setup.
func (s *service) Sweep(args invitationservice.SweepArgs) invitationservice.SweepResponse {
	if args.Principal.Kind != features.PrincipalService {
		return invitationservice.SweepResponse{Common: *refuse(args.ServiceArgs, http.StatusForbidden, "services_only", "only the server sets up tenants")}
	}
	var ids []uint64
	if err := due(s.db.WithContext(args.Context()).Model(&identity.Invitation{}), s.now()).Order("id").Limit(20).Pluck("id", &ids).Error; err != nil {
		return invitationservice.SweepResponse{Common: *internal(args.ServiceArgs, err)}
	}
	n := 0
	for _, id := range ids {
		if inv, ok := s.take(args.Context(), id); ok {
			n++
			go s.setUp(inv)
		}
	}
	return invitationservice.SweepResponse{Common: features.OK(), Taken: n}
}

// step says what the setup is doing and keeps its lease; false when the
// invitation was cancelled or another process has it.
func (s *service) step(ctx context.Context, inv *identity.Invitation, what string) bool {
	until := s.now().Add(lease)
	r := s.db.WithContext(ctx).Model(&identity.Invitation{}).
		Where("id = ? AND revoked_at IS NULL AND setup = ? AND attempts = ?", inv.ID, identity.InviteSetupRunning, inv.Attempts).
		Updates(map[string]any{"step": what, "lease_until": until})
	return r.Error == nil && r.RowsAffected == 1
}

// setUp does a taken invitation's plan and mails its link. Each step may be
// done again, so an attempt starts from the first.
func (s *service) setUp(inv identity.Invitation) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	l := log.With("invitationId", inv.ID, "tenantId", inv.TenantID)
	err := s.steps(ctx, &inv)
	if err == nil {
		return
	}
	to := map[string]any{"error": err.Error(), "setup": identity.InviteSetupFailed, "step": ""}
	if inv.Attempts <= len(s.waits) {
		to["setup"], to["next_at"] = identity.InviteSetupPending, s.now().Add(s.waits[inv.Attempts-1])
		l.Warn(ctx, "setting up an invited person's tenant failed and is tried again: %v", err)
	} else {
		l.Error(ctx, err, "an invited person's tenant could not be set up")
	}
	if err := s.db.WithContext(ctx).Model(&identity.Invitation{}).
		Where("id = ? AND setup = ? AND attempts = ?", inv.ID, identity.InviteSetupRunning, inv.Attempts).Updates(to).Error; err != nil {
		l.Error(ctx, err, "cannot record how setting up an invited person's tenant went")
	}
}

// failed is a dependency's refusal as an error an administrator reads.
func failed(doing string, f *features.ServiceResponse) error {
	if f == nil {
		return nil
	}
	return log.Errorf("%s: %s", doing, f.Message)
}

func (s *service) steps(ctx context.Context, inv *identity.Invitation) error {
	d := s.deps()
	plan := planOf(*inv)
	meta := features.Meta{}.WithFeature("identity-invite")
	// Offering is the inviter's act: it is recorded as theirs, and refused
	// if they may no longer
	inviter := features.ServiceArgs{Ctx: ctx, Meta: meta, Principal: features.Principal{Kind: features.PrincipalUser, UserID: inv.InvitedBy, TenantID: features.LocalTenantID}}
	person := inviter
	person.Principal = features.Principal{Kind: features.PrincipalUser, UserID: inv.UserID, TenantID: inv.TenantID}

	give := append(append([]string{}, plan.Install...), plan.Offer...)
	if inv.SignUpID != nil {
		give = nil // it has what it paid for
	}
	for _, app := range give {
		if !s.step(ctx, inv, "Offering applications") {
			return nil
		}
		if err := failed("offering "+app, d.Offer(inviter, inv.TenantID, app)); err != nil {
			return err
		}
	}
	for i, app := range plan.Install {
		if !s.step(ctx, inv, fmt.Sprintf("Installing %s (%d of %d)", app, i+1, len(plan.Install))) {
			return nil
		}
		if err := failed("installing "+app, d.Install(person, inv.TenantID, app)); err != nil {
			return err
		}
	}
	if len(plan.Pins) > 0 {
		if !s.step(ctx, inv, "Pinning favorites") {
			return nil
		}
		if err := failed("pinning favorites", d.Pin(person, plan.Pins)); err != nil {
			return err
		}
	}
	if !s.step(ctx, inv, "") {
		return nil
	}
	if err := s.db.WithContext(ctx).Model(&identity.Invitation{}).Where("id = ? AND setup = ?", inv.ID, identity.InviteSetupRunning).
		Updates(map[string]any{"setup": identity.InviteSetupReady, "error": ""}).Error; err != nil {
		return err
	}
	log.With("invitationId", inv.ID, "tenantId", inv.TenantID).Info(ctx, "an invited person's tenant is ready")
	// The tenant is ready whatever comes of the mail, which has a button of
	// its own to send it again
	var now identity.Invitation
	if err := s.db.WithContext(ctx).First(&now, inv.ID).Error; err != nil {
		return nil
	}
	if now.Mail && now.MailedAt == nil && now.AcceptedAt == nil && now.RevokedAt == nil {
		_ = s.mail(ctx, now)
	}
	return nil
}

// mail sends the link and records whether it went.
func (s *service) mail(ctx context.Context, inv identity.Invitation) error {
	if inv.Personal {
		inv.TenantName = identity.TenantName(ctx, s.db, inv.TenantID)
	}
	by := s.userName(s.db.WithContext(ctx), inv.InvitedBy)
	if by == "" {
		by = "An administrator"
	}
	err := s.deps().Mail(ctx, message(inv, by, s.url(inv), s.firstStep(inv)))
	to := map[string]any{"mail_error": ""}
	if err != nil {
		to["mail_error"] = "the email could not be sent"
		if errors.Is(err, guest.ErrNoSender) {
			to["mail_error"] = "this deployment has no mail sender"
		}
		log.With("invitationId", inv.ID).Error(ctx, err, "cannot mail an invitation")
	} else {
		to["mailed_at"] = s.now()
	}
	if e := s.db.WithContext(ctx).Model(&identity.Invitation{}).Where("id = ?", inv.ID).Updates(to).Error; e != nil && err == nil {
		log.Error(ctx, e, "cannot record that an invitation was mailed")
	}
	return err
}

// message is the invitation's email.
func message(inv identity.Invitation, by, link, first string) guest.Message {
	var b strings.Builder
	subject := by + " invited you to Axiom"
	if inv.SignUpID != nil {
		subject = "Your Axiom workspace is ready"
		fmt.Fprintf(&b, "Hello %s,\n\nYour workspace, %s, is ready.\n\n", inv.Name, inv.TenantName)
	} else {
		fmt.Fprintf(&b, "Hello %s,\n\n%s invited you to Axiom. Your workspace, %s, is ready.\n\n", inv.Name, by, inv.TenantName)
	}
	if inv.Note != "" {
		fmt.Fprintf(&b, "%s\n\n", inv.Note)
	}
	fmt.Fprintf(&b, "Open this link to choose your username and password:\n\n%s\n\n", link)
	if first != "" {
		fmt.Fprintf(&b, "%s\n\n", first)
	}
	fmt.Fprintf(&b, "The link is yours alone and works until %s. If you did not expect this email, you can ignore it.", inv.ExpiresAt.UTC().Format("January 2, 2006"))
	return guest.Message{To: inv.Email, Subject: subject, Body: b.String()}
}
