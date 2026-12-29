package impl

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"gorm.io/gorm"
)

// planOf is what an invitation's setup does.
func planOf(inv identity.Invitation) invitationservice.Plan {
	p := invitationservice.Plan{Install: []string{}, Offer: []string{}, Pins: []invitationservice.Pin{}}
	_ = json.Unmarshal([]byte(inv.Plan), &p)
	return p
}

// checkPlan is the plan with each application once, an installed one no
// longer among the offered, if the deployment has them all.
func checkPlan(p invitationservice.Plan, apps []invitationservice.App) (invitationservice.Plan, error) {
	out := invitationservice.Plan{Install: []string{}, Offer: []string{}, Pins: []invitationservice.Pin{}}
	add := func(to *[]string, id string) error {
		if !slices.ContainsFunc(apps, func(a invitationservice.App) bool { return a.App == id }) {
			return fmt.Errorf("there is no application %q to install or offer", id)
		}
		if !slices.Contains(out.Install, id) && !slices.Contains(*to, id) {
			*to = append(*to, id)
		}
		return nil
	}
	for _, id := range p.Install {
		if err := add(&out.Install, id); err != nil {
			return out, err
		}
	}
	for _, id := range p.Offer {
		if err := add(&out.Offer, id); err != nil {
			return out, err
		}
	}
	if len(p.Pins) > invitationservice.MaxPins {
		return out, fmt.Errorf("at most %d pins", invitationservice.MaxPins)
	}
	for _, pin := range p.Pins {
		if err := pin.Check(); err != nil {
			return out, err
		}
		if !slices.ContainsFunc(out.Pins, func(o invitationservice.Pin) bool { return o.Link == pin.Link }) {
			out.Pins = append(out.Pins, pin)
		}
	}
	return out, nil
}

var (
	errNoAccounts = errors.New("no user exists yet")
	errDisabled   = errors.New("the person's account is disabled")
	errHasAccount = errors.New("somebody has an account with this address")
)

// Create makes the tenant, the person's account in it as its Owner, and the
// invitation, in one transaction, then starts the setup here.
func (s *service) Create(args invitationservice.CreateArgs) invitationservice.CreateResponse {
	fail := func(f *features.ServiceResponse) invitationservice.CreateResponse {
		return invitationservice.CreateResponse{Common: *f}
	}
	if f := check(args.ServiceArgs); f != nil {
		return fail(f)
	}
	email, err := identity.Email(strings.ToLower(args.Email))
	if err == nil && email == "" {
		err = errors.New("give the person's email address")
	}
	if err != nil {
		return fail(invalid(args.ServiceArgs, err))
	}
	name := strings.TrimSpace(args.Name)
	if name == "" {
		name, _, _ = strings.Cut(email, "@")
	}
	if name, err = identity.Name("name", name); err != nil {
		return fail(invalid(args.ServiceArgs, err))
	}
	tenantName, err := identity.Name("tenant name", args.TenantName)
	if err != nil {
		return fail(invalid(args.ServiceArgs, err))
	}
	if utf8.RuneCountInString(args.Note) > 2000 {
		return fail(invalid(args.ServiceArgs, errors.New("the note is at most 2000 characters")))
	}
	if u, err := url.Parse(args.Base); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fail(invalid(args.ServiceArgs, errors.New("the workbench's address is missing")))
	}
	d := s.deps()
	if args.Preset != "" && !slices.ContainsFunc(d.Presets(), func(p invitationservice.Preset) bool { return p.ID == args.Preset }) {
		return fail(invalid(args.ServiceArgs, fmt.Errorf("there is no preset %q", args.Preset)))
	}
	if args.Mail && !d.CanMail(args.Context()) {
		return fail(refuse(args.ServiceArgs, http.StatusConflict, "no_mail_sender", "this deployment has no mail sender: choose one in Settings, or copy the link yourself"))
	}
	apps, f := d.Apps(args.ServiceArgs)
	if f != nil {
		return fail(f)
	}
	plan, err := checkPlan(args.Plan, apps)
	if err != nil {
		return fail(invalid(args.ServiceArgs, err))
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return fail(internal(args.ServiceArgs, err))
	}
	nonce, err := identity.NewNonce()
	if err != nil {
		return fail(internal(args.ServiceArgs, err))
	}

	now := s.now()
	inv := identity.Invitation{Email: email, Name: name, TenantName: tenantName, Preset: args.Preset, Note: strings.TrimSpace(args.Note),
		InvitedBy: args.Principal.UserID, Plan: string(raw), Base: args.Base, Nonce: nonce, Mail: args.Mail,
		ExpiresAt: now.Add(identity.InviteLifetime), Setup: identity.InviteSetupPending, NextAt: now}
	err = s.make(args.ServiceArgs, &inv)
	switch {
	case errors.Is(err, errNoAccounts):
		return fail(refuse(args.ServiceArgs, http.StatusConflict, "no_accounts", "set up accounts first: until then nobody signs in"))
	case errors.Is(err, errDisabled):
		return fail(refuse(args.ServiceArgs, http.StatusConflict, "account_disabled", "%s has an account that is disabled: enable it first", email))
	case err != nil:
		return fail(internal(args.ServiceArgs, err))
	}
	identity.Changed() // the tenant is also given its base applications (wiring.SeedAll)
	log.With("invitationId", inv.ID, "tenantId", inv.TenantID, "userId", inv.UserID).Info(args.Context(), "invited a person to a tenant of their own")
	if taken, ok := s.take(args.Context(), inv.ID); ok {
		go s.setUp(taken)
	}
	return invitationservice.CreateResponse{Common: features.OK(), Invitation: inv}
}

// make makes the tenant, the account and the invitation in one transaction.
func (s *service) make(args features.ServiceArgs, inv *identity.Invitation) error {
	return s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		var users int64
		if err := tx.Model(&identity.User{}).Count(&users).Error; err != nil {
			return err
		}
		if users == 0 {
			return errNoAccounts // the first user made ends single-user mode, and this one is no administrator
		}
		u, err := s.person(tx, inv)
		if err != nil {
			return err
		}
		t := identity.Tenant{Name: inv.TenantName}
		if inv.Personal { // theirs alone, and they asked for it
			t = identity.Tenant{Name: identity.PersonalName(u), Kind: identity.TenantPersonal, PersonalOf: u.ID}
			tx = identity.Agreed(tx)
		}
		if err := tx.Create(&t).Error; err != nil {
			return err
		}
		inv.TenantID, inv.UserID = t.ID, u.ID
		if err := tx.Create(&identity.Membership{TenantID: t.ID, UserID: u.ID}).Error; err != nil {
			return err
		}
		if err := identity.Grant(args.Context(), tx, authz.GrantArgs{UserID: u.ID, RoleID: identity.CreatorRole, Resource: authz.Resource("tenant", t.ID), By: args.Principal.UserID}); err != nil {
			return err
		}
		return tx.Create(inv).Error
	})
}

// person is the account with the invitation's email, made when there is
// none. A member's comes before a guest's.
func (s *service) person(tx *gorm.DB, inv *identity.Invitation) (identity.User, error) {
	if inv.Personal {
		return s.stranger(tx, inv)
	}
	var found []identity.User
	if err := tx.Where("LOWER(email) = ? OR username = ?", inv.Email, inv.Email).Order("id").Find(&found).Error; err != nil {
		return identity.User{}, err
	}
	if len(found) == 0 {
		inv.NewUser = true
		u := identity.User{Username: inv.Email, DisplayName: inv.Name, Email: inv.Email, PasswordHash: identity.NoPasswordInvited}
		return u, tx.Create(&u).Error
	}
	u := found[0]
	if i := slices.IndexFunc(found, func(u identity.User) bool { return identity.HasPassword(u) && !u.Disabled }); i >= 0 {
		u = found[i]
	}
	if gone, err := identity.Leaving(tx, u.ID); err != nil || gone {
		return u, errors.Join(err, errDisabled)
	}
	if u.PasswordHash == identity.NoPasswordInvited {
		// an earlier invitation's, whose cancelling disabled the account
		inv.NewUser = true
		if u.Disabled {
			u.Disabled = false
			return u, tx.Model(&identity.User{}).Where("id = ?", u.ID).Update("disabled", false).Error
		}
		return u, nil
	}
	if u.Disabled {
		return u, errDisabled
	}
	inv.Guest = !identity.HasPassword(u)
	return u, nil
}

// stranger is a new account for who signed up for a personal tenant alone.
// Their address is their private one, and the account says nothing of it.
// Who has an account makes their personal tenant there: an address that a
// business may read opens none (forge 79a-3).
func (s *service) stranger(tx *gorm.DB, inv *identity.Invitation) (u identity.User, err error) {
	if has, err := identity.HasAccount(tx, inv.Email); err != nil || has {
		return u, cmp.Or(err, errHasAccount)
	}
	inv.NewUser = true
	u = identity.User{Username: "new-" + strconv.FormatUint(features.NewTSID(), 10), DisplayName: inv.Name, PasswordHash: identity.NoPasswordInvited}
	if err := tx.Create(&u).Error; err != nil {
		return u, err
	}
	return u, factors.SetAddress(tx, u.ID, inv.Email, s.now())
}
