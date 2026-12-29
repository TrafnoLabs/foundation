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
	if _, f := s.find(args.ServiceArgs, args.TenantID); f != nil {
		return tenantservice.HelpResponse{Common: *f}
	}
	u, f := s.findUser(args.ServiceArgs, args.UserID)
	if f != nil {
		return tenantservice.HelpResponse{Common: *f}
	}
	if u.Disabled {
		return fail(http.StatusConflict, "user_disabled", "This account is switched off")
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
	there := false
	err = s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		var have []identity.Membership
		if err := tx.Where("tenant_id = ? AND user_id = ?", args.TenantID, args.UserID).Limit(1).Find(&have).Error; err != nil {
			return err
		}
		if there = len(have) > 0; there {
			return nil
		}
		// The unique index settles two that start at once
		if err := tx.Create(&identity.Membership{TenantID: args.TenantID, UserID: args.UserID, Kind: identity.KindHelper}).Error; err != nil {
			return err
		}
		if err := tx.Create(&h).Error; err != nil {
			return err
		}
		for _, id := range give {
			if err := identity.Grant(args.Context(), tx, authz.GrantArgs{UserID: args.UserID, RoleID: id, Resource: tenant, By: args.Principal.UserID, ExpiresAt: &h.Until, Helping: true}); err != nil {
				return err
			}
		}
		return tx.Model(&identity.User{}).Where("id = ?", args.UserID).UpdateColumn("policy_version", gorm.Expr("policy_version + 1")).Error
	})
	identity.Changed()
	if err != nil {
		return tenantservice.HelpResponse{Common: *identity.FailPersonal(args.ServiceArgs, err)}
	}
	if there {
		return fail(http.StatusConflict, "already_there", "This account is in the tenant already. Give a member the Support role in Roles, or end the help it is giving first")
	}
	log.With("tenantId", args.TenantID, "helperId", args.UserID, "until", h.Until).Info(args.Context(), "an account helps a tenant")
	return tenantservice.HelpResponse{Common: features.OK(), Help: h}
}

// givable is an installed app's own role that a person may be given: not
// one every member holds, nor one the app gives itself.
func givable(r authz.Role, tenant uint64) bool {
	return r.App != "" && r.TenantID == tenant && !r.Members && !r.ByApp
}

// EndHelp takes a helper out of the tenant now.
func (s *service) EndHelp(args tenantservice.EndHelpArgs) tenantservice.EndHelpResponse {
	if f := check(args.ServiceArgs, "tenant.removeMember", args.TenantID); f != nil {
		return tenantservice.EndHelpResponse{Common: *f}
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
	if f := check(args.ServiceArgs, "tenant.read", args.TenantID); f != nil {
		return tenantservice.HelpingResponse{Common: *f}
	}
	helps, err := s.helps(args.ServiceArgs, args.TenantID)
	if err != nil {
		return tenantservice.HelpingResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	out := tenantservice.HelpingResponse{Common: features.OK(), Helps: helps}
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
