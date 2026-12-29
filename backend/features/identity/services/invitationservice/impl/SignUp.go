package impl

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
)

// paidPlan is what a paid tenant is set up with: its preset's applications
// and favorites that are in what was paid for or offered to everybody, and
// always the bundle itself.
func paidPlan(app string, p invitationservice.Preset, apps []invitationservice.App) invitationservice.Plan {
	may := map[string]bool{}
	for _, a := range apps {
		if a.OfferedAll {
			may[a.App] = true
		}
		if a.App == app {
			may[app] = true
			for _, id := range a.Requires {
				may[id] = true
			}
		}
	}
	out := invitationservice.Plan{Install: []string{}, Offer: []string{}, Pins: []invitationservice.Pin{}}
	if app != "" {
		out.Install = append(out.Install, app)
	}
	for _, id := range p.Install {
		if may[id] && !slices.Contains(out.Install, id) {
			out.Install = append(out.Install, id)
		}
	}
	for _, pin := range p.Pins {
		id, isApp := strings.CutPrefix(pin.Link, invitationservice.AppPin("", "").Link)
		if !isApp || may[id] {
			out.Pins = append(out.Pins, pin)
		}
	}
	return out
}

// ofSignUp is a sign-up's invitation, with no id when it has none.
func (s *service) ofSignUp(args features.ServiceArgs, id uint64) (inv identity.Invitation, err error) {
	return inv, s.db.WithContext(args.Context()).Where("sign_up_id = ?", id).Limit(1).Find(&inv).Error
}

// SignUp makes a tenant for somebody who paid for it, and starts its setup.
func (s *service) SignUp(args invitationservice.SignUpArgs) invitationservice.SignUpResponse {
	fail := func(f *features.ServiceResponse) invitationservice.SignUpResponse {
		return invitationservice.SignUpResponse{Common: *f}
	}
	if args.Principal.Kind != features.PrincipalService {
		return fail(refuse(args.ServiceArgs, http.StatusForbidden, "services_only", "only the sign-up page does this"))
	}
	if args.SignUp == 0 {
		return fail(invalid(args.ServiceArgs, errors.New("which sign-up is missing")))
	}
	inv, err := s.ofSignUp(args.ServiceArgs, args.SignUp)
	if err != nil {
		return fail(internal(args.ServiceArgs, err))
	}
	if inv.ID == 0 {
		if inv, err = s.paid(args); err != nil {
			made := err
			// another process may have been first
			if inv, err = s.ofSignUp(args.ServiceArgs, args.SignUp); err != nil || inv.ID == 0 {
				switch {
				case errors.Is(made, errNoAccounts):
					return fail(refuse(args.ServiceArgs, http.StatusConflict, "no_accounts", "nobody has an account here yet"))
				case errors.Is(made, errDisabled):
					return fail(refuse(args.ServiceArgs, http.StatusConflict, "account_disabled", "%s has an account that is disabled", args.Email))
				case errors.Is(made, errHasAccount):
					return fail(refuse(args.ServiceArgs, http.StatusConflict, "account_exists", "somebody has an account with this address"))
				}
				return fail(internal(args.ServiceArgs, made))
			}
		} else {
			identity.Changed()
			log.With("invitationId", inv.ID, "tenantId", inv.TenantID, "userId", inv.UserID).Info(args.Context(), "made a tenant for somebody who signed up")
		}
	}
	if inv.RevokedAt != nil {
		return fail(closed(args.ServiceArgs, inv))
	}
	if args.Ready && inv.Setup == identity.InviteSetupWaiting {
		r := s.db.WithContext(args.Context()).Model(&identity.Invitation{}).Where("id = ? AND setup = ?", inv.ID, identity.InviteSetupWaiting).
			Updates(map[string]any{"setup": identity.InviteSetupPending, "next_at": s.now()})
		if r.Error != nil {
			return fail(internal(args.ServiceArgs, r.Error))
		}
		inv.Setup = identity.InviteSetupPending
		if taken, ok := s.take(args.Context(), inv.ID); ok {
			inv.Setup = identity.InviteSetupRunning
			go s.setUp(taken)
		}
	}
	return invitationservice.SignUpResponse{Common: features.OK(), Invitation: inv, URL: s.url(inv)}
}

// paid makes the invitation with its tenant.
func (s *service) paid(args invitationservice.SignUpArgs) (identity.Invitation, error) {
	d := s.deps()
	apps, f := d.Apps(args.ServiceArgs)
	if f != nil {
		return identity.Invitation{}, log.Errorf("the applications cannot be read: %s", f.Message)
	}
	var preset invitationservice.Preset // one the deployment has no more gives the bundle alone
	if all := d.Presets(); args.Preset != "" {
		if i := slices.IndexFunc(all, func(p invitationservice.Preset) bool { return p.ID == args.Preset }); i >= 0 {
			preset = all[i]
		}
	}
	plan, err := checkPlan(paidPlan(args.App, preset, apps), apps)
	if err != nil {
		return identity.Invitation{}, err
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return identity.Invitation{}, err
	}
	nonce, err := identity.NewNonce()
	if err != nil {
		return identity.Invitation{}, err
	}
	now := s.now()
	inv := identity.Invitation{Email: strings.ToLower(args.Email), Name: args.Name, TenantName: args.TenantName, Preset: preset.ID, Note: args.Note, Plan: string(raw), Base: args.Base,
		Nonce: nonce, Mail: true, ExpiresAt: now.Add(identity.InviteLifetime), Setup: identity.InviteSetupWaiting, NextAt: now, SignUpID: &args.SignUp, Personal: args.Personal}
	if args.Personal {
		inv.TenantName = "A personal tenant"
	}
	return inv, s.make(args.ServiceArgs, &inv)
}
