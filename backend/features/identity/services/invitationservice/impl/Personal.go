package impl

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"gorm.io/gorm"
)

// A link into somebody's personal side (forge 79a-3), which its Owner had
// mailed. Whoever holds it reads that address, so it becomes their private
// one, unless they have one. It says nothing of whose account has it.

func (s *service) privately() factors.Keeper { return factors.Keeper{DB: s.db, Now: s.now} }

// byPersonal is the question the link is for, while it waits, and the side.
func (s *service) byPersonal(args features.ServiceArgs, token string) (a identity.PersonalAsk, t identity.Tenant, f *features.ServiceResponse) {
	if err := authz.Check(args.Context(), args.Principal, "session.login", authz.OnApp).Err("session.login", authz.OnApp); err != nil {
		return a, t, args.Fail(authz.Status, err)
	}
	tx := s.db.WithContext(args.Context())
	hash := identity.HashToken(strings.TrimPrefix(token, identity.PersonalLink))
	if err := tx.Where("link_hash = ? AND kind = ?", hash, identity.AskJoin).Limit(1).Find(&a).Error; err != nil {
		return a, t, internal(args, err)
	}
	if a.ID == 0 {
		return a, t, refuse(args, http.StatusNotFound, "invitation_not_found", "This link is not an invitation. Check that all of it was copied")
	}
	if a.AnsweredAt != nil {
		return a, t, refuse(args, http.StatusConflict, "invitation_accepted", "This invitation was answered already. If you joined with it, sign in")
	}
	if !a.ExpiresAt.After(s.now()) {
		return a, t, refuse(args, http.StatusGone, "invitation_expired", "This invitation has ended or was taken back. Ask for another")
	}
	if err := tx.Where("id = ?", a.TenantID).Limit(1).Find(&t).Error; err != nil {
		return a, t, internal(args, err)
	}
	if !t.Personal() || !slices.Contains(authz.Owners(t.ID), a.AskedBy) {
		return a, t, refuse(args, http.StatusGone, "invitation_cancelled", "Whoever asked can no longer let you in")
	}
	return a, t, nil
}

// caller is the account that asks, when it is a person's and in use.
func (s *service) caller(args features.ServiceArgs) (u identity.User, err error) {
	p := args.Principal
	if p.Kind != features.PrincipalUser || p.UserID == 0 || p.Guest {
		return u, nil
	}
	if err := s.db.WithContext(args.Context()).Where("id = ?", p.UserID).Limit(1).Find(&u).Error; err != nil {
		return u, err
	}
	if u.Disabled || identity.EndedSince(u, p) {
		return identity.User{}, nil
	}
	return u, nil
}

func (s *service) lookPersonal(args invitationservice.LookArgs) invitationservice.LookResponse {
	a, t, f := s.byPersonal(args.ServiceArgs, args.Token)
	if f != nil {
		return invitationservice.LookResponse{Common: *f}
	}
	broke := func(err error) invitationservice.LookResponse {
		return invitationservice.LookResponse{Common: *internal(args.ServiceArgs, err)}
	}
	tx := s.db.WithContext(args.Context())
	out := invitationservice.LookResponse{Common: features.OK(), Email: a.Email, TenantName: t.Name, InvitedBy: s.userName(tx, a.AskedBy), Ready: true, Personal: true}
	var in []uint64
	if err := tx.Model(&identity.Membership{}).Where("tenant_id = ? AND kind = ? AND user_id <> ?", t.ID, identity.KindMember, a.AskedBy).Order("id").Pluck("user_id", &in).Error; err != nil {
		return broke(err)
	}
	for _, id := range in {
		out.People = append(out.People, s.userName(tx, id))
	}
	me, err := s.caller(args.ServiceArgs)
	if err != nil {
		return broke(err)
	}
	if me.ID != 0 {
		own, err := identity.PrivateAddressOf(tx, me.ID)
		if err != nil {
			return broke(err)
		}
		out.Me, out.MyAddress, out.SameAddress = me.Username, own.Address != "", strings.EqualFold(me.Email, a.Email)
	}
	return out
}

// acceptPersonal takes the link once: somebody new gets an account and is
// signed in, and who has one joins as they are signed in.
func (s *service) acceptPersonal(args invitationservice.AcceptArgs) invitationservice.AcceptResponse {
	fail := func(f *features.ServiceResponse) invitationservice.AcceptResponse {
		return invitationservice.AcceptResponse{Common: *f}
	}
	a, t, f := s.byPersonal(args.ServiceArgs, args.Token)
	if f != nil {
		return fail(f)
	}
	ctx := args.Context()
	var u identity.User
	gives := !args.No // the address becomes their private one
	switch {
	case args.No:
	case args.AsMe:
		me, err := s.caller(args.ServiceArgs)
		if err != nil {
			return fail(internal(args.ServiceArgs, err))
		}
		if me.ID == 0 {
			return fail(refuse(args.ServiceArgs, http.StatusUnauthorized, "unauthenticated", "Sign in first"))
		}
		if ok, err := (identity.Sessions{DB: s.db, Signer: s.signer, Now: s.now}).Confirmed(ctx, args.Refresh, me.ID); err != nil {
			return fail(internal(args.ServiceArgs, err))
		} else if !ok {
			return fail(refuse(args.ServiceArgs, http.StatusForbidden, "confirm_needed", "Confirm that it is you first, with your password"))
		}
		if identity.IsMember(ctx, s.db, t.ID, me.ID) {
			return fail(refuse(args.ServiceArgs, http.StatusConflict, "already_member", "%s is in it already", me.Username))
		}
		own, err := identity.PrivateAddressOf(s.db.WithContext(ctx), me.ID)
		if err != nil {
			return fail(internal(args.ServiceArgs, err))
		}
		gives = own.Address == ""
		if gives && !args.Mine && strings.EqualFold(me.Email, a.Email) {
			return fail(refuse(args.ServiceArgs, http.StatusConflict, "same_address", "This is the address your account has, which a business may read. Say that nobody but you reads it, or give another in Account › Tenants first"))
		}
		u = me
	default:
		if f := choose(args, &u); f != nil {
			return fail(f)
		}
		u.LastTenantID = t.ID
	}

	var out invitationservice.AcceptResponse
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := identity.LockTenant(tx, t.ID); err != nil {
			return err
		}
		now := s.now().UTC()
		took := tx.Model(&identity.PersonalAsk{}).Where("id = ? AND answered_at IS NULL AND expires_at > ?", a.ID, now).Updates(map[string]any{"answered_at": now, "yes": !args.No})
		if took.Error != nil {
			return took.Error
		}
		if took.RowsAffected != 1 {
			return errRaced
		}
		if args.No {
			return nil
		}
		if u.ID == 0 {
			if err := free(tx, u); err != nil {
				return err
			}
			if err := tx.Create(&u).Error; err != nil {
				return err
			}
		}
		if gives {
			if err := factors.SetAddress(tx, u.ID, a.Email, now); err != nil {
				return err
			}
		}
		if err := identity.JoinTenant(ctx, identity.Agreed(tx), t.ID, u.ID, a.AskedBy); err != nil {
			return err
		}
		if args.AsMe {
			out.Joined = t.ID
			return nil
		}
		// Again, since joining raised what its tokens carry
		if err := tx.First(&u, u.ID).Error; err != nil {
			return err
		}
		return s.signIn(args, tx, u, t.ID, &out)
	})
	identity.Changed()
	var no *identity.PersonalRefusal
	switch {
	case errors.Is(err, errTaken):
		return fail(refuse(args.ServiceArgs, http.StatusConflict, "username_taken", "That username is taken"))
	case errors.Is(err, errRaced):
		return fail(refuse(args.ServiceArgs, http.StatusConflict, "invitation_accepted", "This invitation was answered or taken back meanwhile"))
	case errors.As(err, &no):
		return fail(identity.FailPersonal(args.ServiceArgs, err))
	case err != nil:
		return fail(internal(args.ServiceArgs, err))
	}
	if !args.No {
		s.privately().TellJoined(ctx, t.ID, u.ID)
		log.Tenant(strconv.FormatUint(t.ID, 10)).With("tenantId", t.ID, "userId", u.ID, "new", !args.AsMe).Info(ctx, "somebody joined a personal tenant with a mailed link")
	}
	out.Common = features.OK()
	return out
}
