package impl

import (
	"errors"
	"net/http"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"gorm.io/gorm"
)

// byToken is the open invitation a link names, with its person. A wrong
// link says no more than that.
func (s *service) byToken(args features.ServiceArgs, token string) (identity.Invitation, identity.User, *features.ServiceResponse) {
	var inv identity.Invitation
	var u identity.User
	if err := authz.Check(args.Context(), args.Principal, "session.login", authz.OnApp).Err("session.login", authz.OnApp); err != nil {
		return inv, u, args.Fail(authz.Status, err)
	}
	tx := s.db.WithContext(args.Context())
	id, ok := identity.InviteID(token)
	if ok {
		err := tx.First(&inv, id).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return inv, u, internal(args, err)
		}
		ok = err == nil && s.signer.IsInvite(token, inv)
	}
	if !ok {
		return identity.Invitation{}, u, refuse(args, http.StatusNotFound, "invitation_not_found", "this link is not an invitation; check that all of it was copied")
	}
	if f := closed(args, inv); f != nil {
		return inv, u, f
	}
	if s.now().After(inv.ExpiresAt) {
		return inv, u, expired(args)
	}
	if err := tx.First(&u, inv.UserID).Error; err != nil {
		return inv, u, internal(args, err)
	}
	if u.Disabled {
		return inv, u, refuse(args, http.StatusForbidden, "account_disabled", "this account is disabled")
	}
	return inv, u, nil
}

// Look is what the accept page shows.
func (s *service) Look(args invitationservice.LookArgs) invitationservice.LookResponse {
	if strings.HasPrefix(args.Token, identity.PersonalLink) {
		return s.lookPersonal(args)
	}
	inv, u, f := s.byToken(args.ServiceArgs, args.Token)
	if f != nil {
		return invitationservice.LookResponse{Common: *f}
	}
	out := invitationservice.LookResponse{Common: features.OK(), Email: inv.Email, Name: inv.Name, TenantName: inv.TenantName,
		InvitedBy: s.userName(s.db.WithContext(args.Context()), inv.InvitedBy), FirstStep: s.firstStep(inv), Ready: inv.Setup == identity.InviteSetupReady, SignUp: inv.SignUpID != nil}
	if inv.Personal {
		out.TenantName = identity.TenantName(args.Context(), s.db, inv.TenantID)
	}
	if identity.HasPassword(u) {
		out.Username = u.Username
	}
	return out
}

var (
	errTaken = errors.New("the username is taken")
	errRaced = errors.New("the invitation was accepted or cancelled meanwhile")
)

// choose puts the username, name and password somebody chose in u.
func choose(args invitationservice.AcceptArgs, u *identity.User) *features.ServiceResponse {
	username, err := identity.Username(args.Username)
	if err != nil {
		return invalid(args.ServiceArgs, err)
	}
	display := args.DisplayName
	if display == "" {
		display = u.DisplayName
	}
	if display, err = identity.Name("name", display); err != nil {
		return invalid(args.ServiceArgs, err)
	}
	if err := identity.CheckPassword(args.Password); err != nil {
		return invalid(args.ServiceArgs, err)
	}
	hash, err := identity.HashPassword(args.Password)
	if err != nil {
		return internal(args.ServiceArgs, err)
	}
	u.Username, u.DisplayName, u.PasswordHash = username, display, hash
	return nil
}

// free refuses u's username when it is somebody else's.
func free(tx *gorm.DB, u identity.User) error {
	var taken int64
	err := tx.Model(&identity.User{}).Where("username = ? AND id <> ?", u.Username, u.ID).Count(&taken).Error
	if err == nil && taken > 0 {
		err = errTaken
	}
	return err
}

// signIn begins u's session in tenant, or gives the step that is left.
func (s *service) signIn(args invitationservice.AcceptArgs, tx *gorm.DB, u identity.User, tenant uint64, out *invitationservice.AcceptResponse) error {
	session, step, err := identity.Sessions{DB: tx, Signer: s.signer, Now: s.now}.Begin(args.Context(), u, tenant)
	if err != nil {
		return err
	}
	if step != nil {
		out.Step = step // the account has a second step: GiveStep signs in
		return nil
	}
	tenants, err := identity.TenantsOf(tx, u.ID)
	if err != nil {
		return err
	}
	users := []identity.User{u}
	if err := identity.MarkSuperAdmins(tx, users); err != nil {
		return err
	}
	out.Session = session
	out.Account = identityservice.Account{User: users[0], TenantID: tenant, Tenants: tenants}
	return nil
}

// Accept takes the invitation once, and signs its person in.
func (s *service) Accept(args invitationservice.AcceptArgs) invitationservice.AcceptResponse {
	fail := func(f *features.ServiceResponse) invitationservice.AcceptResponse {
		return invitationservice.AcceptResponse{Common: *f}
	}
	if strings.HasPrefix(args.Token, identity.PersonalLink) {
		return s.acceptPersonal(args)
	}
	inv, u, f := s.byToken(args.ServiceArgs, args.Token)
	if f != nil {
		return fail(f)
	}
	set := map[string]any{"last_tenant_id": inv.TenantID}
	if identity.HasPassword(u) {
		try := s.limits().Try(args.Context(), u.Username, args.Visitor)
		if f := try.Refusal(args.ServiceArgs); f != nil {
			return invitationservice.AcceptResponse{Common: *f, RetryAfter: try.RetryAfter}
		}
		if !identity.VerifyPassword(u.PasswordHash, args.Password) {
			return fail(refuse(args.ServiceArgs, http.StatusUnauthorized, "bad_credentials", "wrong password for %s", u.Username))
		}
		try.Right(args.Context())
	} else {
		if f := choose(args, &u); f != nil {
			return fail(f)
		}
		set["username"], set["display_name"], set["password_hash"] = u.Username, u.DisplayName, u.PasswordHash
	}
	u.LastTenantID = inv.TenantID

	var out invitationservice.AcceptResponse
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		r := tx.Model(&identity.Invitation{}).Where("id = ? AND accepted_at IS NULL AND revoked_at IS NULL", inv.ID).Update("accepted_at", s.now())
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return errRaced
		}
		if err := free(tx, u); err != nil {
			return err
		}
		if err := tx.Model(&identity.User{}).Where("id = ?", u.ID).Updates(set).Error; err != nil {
			return err
		}
		return s.signIn(args, tx, u, inv.TenantID, &out)
	})
	switch {
	case errors.Is(err, errTaken):
		return fail(refuse(args.ServiceArgs, http.StatusConflict, "username_taken", "that username is taken"))
	case errors.Is(err, errRaced):
		return fail(refuse(args.ServiceArgs, http.StatusConflict, "invitation_accepted", "this invitation was accepted already"))
	case err != nil:
		return fail(internal(args.ServiceArgs, err))
	}
	log.With("invitationId", inv.ID, "tenantId", inv.TenantID, "userId", u.ID).Info(args.Context(), "an invitation was accepted")
	out.Common = features.OK()
	return out
}
