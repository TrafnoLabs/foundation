package impl

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
)

// Help lets an account into a tenant for a while. Its grants expire by
// themselves, so nothing it was given outlasts the time even if no process
// is there to take the membership away.
func (s *service) Help(args tenantservice.HelpArgs) tenantservice.HelpResponse {
	fail := func(code uint16, id, text string) tenantservice.HelpResponse {
		return tenantservice.HelpResponse{Common: *args.Fail(code, log.Code(id).Public(text).New(text))}
	}
	if f := check(args.ServiceArgs, "tenant.help", 0); f != nil {
		return tenantservice.HelpResponse{Common: *f}
	}
	switch args.TenantID {
	case features.RootTenantID:
		return fail(http.StatusConflict, "root_tenant", "Nobody is let into the infrastructure tenant this way")
	case features.GlobalTenantID:
		return fail(http.StatusConflict, "global_tenant", "The global tenant has no members: give the Global spaces administrator role instead")
	}
	length := cmp.Or(args.For, identity.HelpDefault)
	if length < time.Hour || length > identity.HelpMost {
		return fail(http.StatusBadRequest, "bad_help", "Help lasts between an hour and 14 days")
	}
	t, f := s.find(args.ServiceArgs, args.TenantID)
	if f != nil {
		return tenantservice.HelpResponse{Common: *f}
	}
	u, f := s.findUser(args.ServiceArgs, args.UserID)
	if f != nil {
		return tenantservice.HelpResponse{Common: *f}
	}
	if u.Disabled {
		return fail(http.StatusConflict, "user_disabled", "This account is switched off")
	}
	if t.Personal() {
		if len(args.RoleIDs) > 0 {
			return fail(http.StatusBadRequest, "bad_help", "In a personal tenant, whose it is gives the roles")
		}
		return s.askHelp(args, t, length)
	}
	pol := authz.Installed()
	if pol == nil {
		return fail(http.StatusServiceUnavailable, "no_roles", "Roles are not available")
	}
	roles, err := pol.Roles()
	if err != nil {
		return tenantservice.HelpResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	tenant := authz.Resource("tenant", args.TenantID)
	give, names := []uint64{authz.RoleSupport}, []string{}
	for _, id := range args.RoleIDs {
		r, ok := roles[id]
		if !ok || !givable(r, args.TenantID) {
			return fail(http.StatusBadRequest, "bad_help", "Only roles of the tenant's own apps are given with help")
		}
		if !slices.Contains(give, id) {
			give, names = append(give, id), append(names, r.App+": "+r.Name)
		}
	}
	for _, id := range give {
		if err := pol.MayGrant(args.Context(), args.Principal, roles[id], tenant).Err("grant.write", tenant); err != nil {
			return tenantservice.HelpResponse{Common: *args.Fail(authz.Status, err)}
		}
	}
	h := identity.Help{TenantID: args.TenantID, UserID: args.UserID, Roles: strings.Join(names, "\n"), StartBy: args.Principal.UserID, Until: time.Now().Add(length).UTC()}
	var there bool
	err = s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		there, err = letHelp(args.ServiceArgs, tx, &h, give)
		return err
	})
	identity.Changed()
	if err != nil {
		return tenantservice.HelpResponse{Common: *identity.FailPersonal(args.ServiceArgs, err)}
	}
	if there {
		return fail(http.StatusConflict, "already_there", alreadyThere)
	}
	log.With("tenantId", args.TenantID, "helperId", args.UserID, "until", h.Until).Info(args.Context(), "an account helps a tenant")
	return tenantservice.HelpResponse{Common: features.OK(), Help: h}
}

const alreadyThere = "This account is in the tenant already. Give a member the Support role in Roles, or end the help it is giving first"

// letHelp lets h's account in inside tx with the roles, given by the caller;
// there is true, and nothing done, when it is in the tenant already.
func letHelp(args features.ServiceArgs, tx *gorm.DB, h *identity.Help, roles []uint64) (there bool, err error) {
	var have int64
	if err := tx.Model(&identity.Membership{}).Where("tenant_id = ? AND user_id = ?", h.TenantID, h.UserID).Count(&have).Error; err != nil || have > 0 {
		return have > 0, err
	}
	// The unique index settles two that start at once
	if err := tx.Create(&identity.Membership{TenantID: h.TenantID, UserID: h.UserID, Kind: identity.KindHelper}).Error; err != nil {
		return false, err
	}
	if err := tx.Create(h).Error; err != nil {
		return false, err
	}
	for _, id := range roles {
		if err := identity.Grant(args.Context(), tx, authz.GrantArgs{UserID: h.UserID, RoleID: id, Resource: authz.Resource("tenant", h.TenantID), By: args.Principal.UserID, ExpiresAt: &h.Until, Helping: true}); err != nil {
			return false, err
		}
	}
	return false, tx.Model(&identity.User{}).Where("id = ?", h.UserID).UpdateColumn("policy_version", gorm.Expr("policy_version + 1")).Error
}

// maxNote is how long the reason for helping may be.
const maxNote = 300

// askHelp asks whose personal side it is to let the account in.
func (s *service) askHelp(args tenantservice.HelpArgs, t identity.Tenant, length time.Duration) tenantservice.HelpResponse {
	note := strings.Join(strings.Fields(args.Note), " ")
	if len([]rune(note)) > maxNote {
		return tenantservice.HelpResponse{Common: *invalid(args.ServiceArgs, fmt.Errorf("say why in at most %d characters", maxNote))}
	}
	resp := s.transact(args.ServiceArgs, func(tx *gorm.DB) error {
		t, err := identity.LockTenant(tx, t.ID)
		if err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&identity.Membership{}).Where("tenant_id = ? AND user_id = ?", t.ID, args.UserID).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return identity.Refuse("already_there", "This account is in the tenant already")
		}
		if err := identity.OpenAsks(tx).Model(&identity.PersonalAsk{}).Where("tenant_id = ? AND kind = ?", t.ID, identity.AskHelp).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return identity.Refuse("already_asked", "They have been asked already and have not answered")
		}
		return tx.Create(&identity.PersonalAsk{TenantID: t.ID, UserID: t.PersonalOf, Kind: identity.AskHelp, AskedBy: args.Principal.UserID, Helper: args.UserID,
			Hours: int(length / time.Hour), Note: note, ExpiresAt: time.Now().Add(identity.PersonalAskLifetime).UTC()}).Error
	})
	if resp.Code >= 300 {
		return tenantservice.HelpResponse{Common: resp}
	}
	s.private().TellPrivately(args.Context(), []uint64{t.PersonalOf}, "Somebody asks to help in your personal tenant",
		"Whoever looks after the server asks to let "+identity.UserName(args.Context(), s.db, args.UserID)+" into your personal tenant for a while, to help. Nobody comes in unless you say yes, in Account › Tenants.")
	log.With("tenantId", t.ID, "helperId", args.UserID).Info(args.Context(), "whose personal tenant it is was asked for help in it")
	return tenantservice.HelpResponse{Common: resp, Asked: true}
}

// startHelp lets the account in that a's yes is about, inside tx; me, whose
// side it is, gives it the Support role.
func startHelp(args features.ServiceArgs, tx *gorm.DB, a identity.PersonalAsk) error {
	var u identity.User
	if err := tx.Where("id = ? AND disabled = ?", a.Helper, false).Limit(1).Find(&u).Error; err != nil {
		return err
	}
	if u.ID == 0 {
		return identity.Refuse("user_disabled", "That account is switched off")
	}
	h := identity.Help{TenantID: a.TenantID, UserID: a.Helper, StartBy: a.AskedBy, Until: time.Now().Add(time.Duration(a.Hours) * time.Hour).UTC()}
	there, err := letHelp(args, identity.Agreed(tx), &h, []uint64{authz.RoleSupport})
	if there {
		return identity.Refuse("already_there", "That account is in it already")
	}
	return err
}

// personalHelps is who was let into a personal side, those there now first.
func (s *service) personalHelps(args features.ServiceArgs, tenant uint64) (out []tenantservice.PersonalHelp, err error) {
	var all []identity.Help
	if err := s.db.WithContext(args.Context()).Where("tenant_id = ?", tenant).Order("id DESC").Limit(20).Find(&all).Error; err != nil {
		return nil, err
	}
	now := time.Now()
	for _, h := range all {
		p := tenantservice.PersonalHelp{UserID: h.UserID, Name: identity.UserName(args.Context(), s.db, h.UserID), Since: h.CreatedAt, Until: h.Until}
		if h.EndedAt != nil {
			p.Over = true
			if h.EndedAt.Before(h.Until) {
				p.Until = *h.EndedAt
			}
		} else if h.Until.Before(now) {
			p.Over = true
		}
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b tenantservice.PersonalHelp) int { return boolInt(a.Over) - boolInt(b.Over) })
	return out, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// isPersonal tells whether the tenant is a person's own.
func (s *service) isPersonal(args features.ServiceArgs, tenant uint64) bool {
	var n int64
	err := s.db.WithContext(args.Context()).Model(&identity.Tenant{}).Where("id = ? AND kind = ?", tenant, identity.TenantPersonal).Count(&n).Error
	return err == nil && n > 0
}

// givable is an installed app's own role that a person may be given: not
// one every member holds, nor one the app gives itself.
func givable(r authz.Role, tenant uint64) bool {
	return r.App != "" && r.TenantID == tenant && !r.Members && !r.ByApp
}

// EndHelp takes a helper out of the tenant now.
func (s *service) EndHelp(args tenantservice.EndHelpArgs) tenantservice.EndHelpResponse {
	// Everybody in a personal side may end it there, and the account itself
	mine := args.Principal.Kind == features.PrincipalUser && s.isPersonal(args.ServiceArgs, args.TenantID) &&
		(args.Principal.UserID == args.UserID || identity.IsMember(args.Context(), s.db, args.TenantID, args.Principal.UserID))
	if !mine {
		if f := check(args.ServiceArgs, "tenant.removeMember", args.TenantID); f != nil {
			return tenantservice.EndHelpResponse{Common: *f}
		}
	}
	h, f := s.helping(args.ServiceArgs, args.TenantID, args.UserID)
	if f != nil {
		return tenantservice.EndHelpResponse{Common: *f}
	}
	if !h {
		return tenantservice.EndHelpResponse{Common: *args.Fail(http.StatusNotFound, log.Code("not_helping").Public("This account is not helping here").New("no such help"))}
	}
	if err := s.endHelp(args.ServiceArgs, args.TenantID, args.UserID); err != nil {
		return tenantservice.EndHelpResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	return tenantservice.EndHelpResponse{Common: features.OK()}
}

// endHelp takes a helper out, and nobody who has become something else.
func (s *service) endHelp(args features.ServiceArgs, tenant, user uint64) error {
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		var n int64
		if err := tx.Model(&identity.Membership{}).Where("tenant_id = ? AND user_id = ? AND kind <> ?", tenant, user, identity.KindHelper).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return tx.Model(&identity.Help{}).Where("tenant_id = ? AND user_id = ? AND ended_at IS NULL", tenant, user).Update("ended_at", time.Now().UTC()).Error
		}
		return leave(args, tx, tenant, user)
	})
	identity.Changed()
	return err
}

// Helping lists who helps a tenant, soonest over first.
func (s *service) Helping(args tenantservice.HelpingArgs) tenantservice.HelpingResponse {
	// Who may ask to help in a personal side sees who does, and what waits
	personal := s.isPersonal(args.ServiceArgs, args.TenantID)
	action, on := "tenant.read", args.TenantID
	if personal && authz.Check(args.Context(), args.Principal, "tenant.help", "app").Allowed {
		action, on = "tenant.help", 0
	}
	if f := check(args.ServiceArgs, action, on); f != nil {
		return tenantservice.HelpingResponse{Common: *f}
	}
	helps, err := s.helps(args.ServiceArgs, args.TenantID)
	if err != nil {
		return tenantservice.HelpingResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	out := tenantservice.HelpingResponse{Common: features.OK(), Helps: helps}
	if personal {
		if err := identity.OpenAsks(s.db.WithContext(args.Context())).Where("tenant_id = ? AND kind = ?", args.TenantID, identity.AskHelp).Find(&out.Asked).Error; err != nil {
			return tenantservice.HelpingResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
		}
		return out
	}
	pol := authz.Installed()
	if pol == nil || !authz.Check(args.Context(), args.Principal, "tenant.help", "app").Allowed {
		return out
	}
	roles, err := pol.Roles()
	if err != nil {
		return tenantservice.HelpingResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	for _, r := range roles {
		if givable(r, args.TenantID) {
			out.Roles = append(out.Roles, tenantservice.HelpRole{ID: r.ID, App: r.App, Name: r.Name, Description: r.Description})
		}
	}
	slices.SortFunc(out.Roles, func(a, b tenantservice.HelpRole) int {
		return cmp.Or(strings.Compare(a.App, b.App), strings.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// SweepHelp ends what is over and tells the Owners of what began.
func (s *service) SweepHelp(args tenantservice.SweepHelpArgs) tenantservice.SweepHelpResponse {
	if args.Principal.Kind != features.PrincipalService {
		return tenantservice.SweepHelpResponse{Common: *args.Fail(authz.Status, log.Code("access_denied").New("only the server sweeps"))}
	}
	out := tenantservice.SweepHelpResponse{Common: features.OK()}
	bad := func(err error) tenantservice.SweepHelpResponse {
		out.Common = *args.Fail(http.StatusInternalServerError, log.Wrap(err))
		return out
	}
	db := s.db.WithContext(args.Context())
	var over []identity.Help
	if err := db.Where("ended_at IS NULL AND until <= ?", time.Now().UTC()).Find(&over).Error; err != nil {
		return bad(err)
	}
	for _, h := range over {
		if err := s.endHelp(args.ServiceArgs, h.TenantID, h.UserID); err != nil {
			return bad(err)
		}
		log.With("tenantId", h.TenantID, "helperId", h.UserID).Info(args.Context(), "help in a tenant ended by itself")
		out.Ended++
	}
	if args.Tell == nil {
		return out
	}
	var untold []identity.Help
	if err := db.Where("ended_at IS NULL AND told_at IS NULL").Find(&untold).Error; err != nil {
		return bad(err)
	}
	for _, h := range untold {
		var u identity.User
		if err := db.Limit(1).Find(&u, h.UserID).Error; err != nil {
			return bad(err)
		}
		owners, err := s.owners(args.ServiceArgs, h.TenantID)
		if err == nil && s.isPersonal(args.ServiceArgs, h.TenantID) { // everybody in it
			var people []identity.User
			people, err = members(s.db.WithContext(args.Context()), h.TenantID)
			owners = nil
			for _, p := range people {
				owners = append(owners, p.ID)
			}
		}
		if err != nil {
			return bad(err)
		}
		if err := args.Tell(args.Context(), h, cmp.Or(u.DisplayName, u.Username), owners); err != nil {
			return bad(fmt.Errorf("telling tenant %d who helps it: %w", h.TenantID, err))
		}
		if err := db.Model(&identity.Help{}).Where("id = ?", h.ID).Update("told_at", time.Now().UTC()).Error; err != nil {
			return bad(err)
		}
		out.Told++
	}
	if args.TellAsked == nil {
		return out
	}
	var asked []identity.PersonalAsk
	if err := identity.OpenAsks(s.db.WithContext(args.Context())).Where("kind = ? AND told_at IS NULL", identity.AskHelp).Find(&asked).Error; err != nil {
		return bad(err)
	}
	for _, a := range asked {
		if err := args.TellAsked(args.Context(), a, identity.UserName(args.Context(), s.db, a.Helper)); err != nil {
			return bad(fmt.Errorf("telling tenant %d who asks to help in it: %w", a.TenantID, err))
		}
		if err := s.db.WithContext(args.Context()).Model(&identity.PersonalAsk{}).Where("id = ?", a.ID).Update("told_at", time.Now().UTC()).Error; err != nil {
			return bad(err)
		}
		out.Told++
	}
	return out
}

// owners are the people holding Owner on the tenant.
func (s *service) owners(args features.ServiceArgs, tenant uint64) ([]uint64, error) {
	pol := authz.Installed()
	if pol == nil {
		return nil, nil
	}
	resource := authz.Resource("tenant", tenant)
	grants, err := pol.GrantsOn(s.db.WithContext(args.Context()), resource, false)
	if err != nil {
		return nil, err
	}
	groups, err := pol.GroupGrantsOn(resource)
	if err != nil {
		return nil, err
	}
	var out []uint64
	for _, g := range append(grants, groups...) {
		if g.RoleID == authz.RoleOwner && g.UserID != 0 && !slices.Contains(out, g.UserID) && (g.ExpiresAt == nil || g.ExpiresAt.After(time.Now())) {
			out = append(out, g.UserID)
		}
	}
	return out, nil
}

func (s *service) helps(args features.ServiceArgs, tenant uint64) ([]identity.Help, error) {
	var out []identity.Help
	err := s.db.WithContext(args.Context()).Where("tenant_id = ? AND ended_at IS NULL", tenant).Order("until, id").Find(&out).Error
	return out, err
}

func (s *service) helping(args features.ServiceArgs, tenant, user uint64) (bool, *features.ServiceResponse) {
	var n int64
	err := s.db.WithContext(args.Context()).Model(&identity.Membership{}).Where("tenant_id = ? AND user_id = ? AND kind = ?", tenant, user, identity.KindHelper).Count(&n).Error
	if err != nil {
		return false, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	return n > 0, nil
}
