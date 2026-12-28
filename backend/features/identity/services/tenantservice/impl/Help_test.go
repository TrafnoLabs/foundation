package impl

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/logs"
)

// Help (forge 77b-4) lets an account read how one tenant runs and nothing
// more, as nobody's member, tells its Owners once and ends by itself, in
// whichever process sees it first.
func TestHelp(t *testing.T) {
	ctx := context.Background()
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, append(identity.Models(), authz.Models()...)...); err != nil {
		t.Fatal(err)
	}
	const tony, claude, owner, member = 1, 2, 3, 4
	for _, row := range []any{
		&identity.Tenant{Model: db.Model{ID: 1}, Name: "Axiom"}, &identity.Tenant{Model: db.Model{ID: 4}, Name: "Tester"}, &identity.Tenant{Model: db.Model{ID: 5}, Name: "Other"},
		&identity.User{Model: db.Model{ID: tony}, Username: "tony"}, &identity.User{Model: db.Model{ID: claude}, Username: "claude", DisplayName: "Claude"},
		&identity.User{Model: db.Model{ID: owner}, Username: "olive"}, &identity.User{Model: db.Model{ID: member}, Username: "max"},
		&identity.Membership{TenantID: 1, UserID: tony}, &identity.Membership{TenantID: 1, UserID: claude},
		&identity.Membership{TenantID: 4, UserID: owner}, &identity.Membership{TenantID: 4, UserID: member},
	} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	identity.ContributeAccess(reg)
	jobs.ContributeAccess(reg)
	logs.ContributeAccess(reg)
	pol := authz.NewPolicy(gdb, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	app, err := pol.SyncAppRoles(ctx, 4, "shop", []authz.AppRole{
		{ID: "reader", Name: "Reader", Permissions: []string{"app:shop/entity:order/record.read"}},
		{ID: "all", Name: "Everyone", Members: true, Permissions: []string{"app:shop/entity:order/record.read"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range []authz.GrantArgs{
		{UserID: tony, RoleID: authz.RoleSuperAdmin, Resource: "app"},
		{UserID: owner, RoleID: authz.RoleOwner, Resource: "tenant:4"},
	} {
		if err := identity.Grant(ctx, gdb, g); err != nil {
			t.Fatal(err)
		}
	}
	pol.Changed()

	one, two := newService(WithDB(gdb)), newService(WithDB(gdb)) // two processes over one database
	as := func(user, tenant uint64) features.ServiceArgs {
		return features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: tenant}}
	}
	may := func(user, tenant uint64, action string) bool {
		return authz.Check(ctx, as(user, tenant).Principal, action, authz.Resource("tenant", tenant)).Allowed
	}
	help := func(by, tenant, user uint64, d time.Duration, roles ...uint64) tenantservice.HelpResponse {
		return one.Help(tenantservice.HelpArgs{ServiceArgs: as(by, 1), TenantID: tenant, UserID: user, For: d, RoleIDs: roles})
	}

	for name, c := range map[string]struct {
		got  tenantservice.HelpResponse
		code string
	}{
		"by an owner":     {help(owner, 4, claude, 0), "access_denied"},
		"a member":        {help(tony, 4, member, 0), "already_there"},
		"infrastructure":  {help(tony, features.RootTenantID, claude, 0), "root_tenant"},
		"the global one":  {help(tony, features.GlobalTenantID, claude, 0), "global_tenant"},
		"a month":         {help(tony, 4, claude, 30*24*time.Hour), "bad_help"},
		"a role to write": {help(tony, 4, claude, 0, authz.RoleEditor), "bad_help"},
		"a member role":   {help(tony, 4, claude, 0, app["all"]), "bad_help"},
	} {
		if c.got.Common.ErrorCode != c.code {
			t.Errorf("%s: %d %s, not %s", name, c.got.Common.Code, c.got.Common.ErrorCode, c.code)
		}
	}
	if may(claude, 4, "logs.read") {
		t.Fatal("a refused help gave something")
	}

	got := help(tony, 4, claude, 0, app["reader"])
	if got.Common.Code != 200 || got.Help.Roles != "shop: Reader" || time.Until(got.Help.Until) > identity.HelpDefault || time.Until(got.Help.Until) < identity.HelpDefault-time.Minute {
		t.Fatalf("help: %+v", got)
	}
	for _, a := range []string{"tenant.read", "logs.read", "job.read", "job.readAll"} {
		if !may(claude, 4, a) {
			t.Errorf("a helper may not %s", a)
		}
		if may(claude, 5, a) {
			t.Errorf("a helper may %s in another tenant", a)
		}
	}
	for _, a := range []string{"job.manage", "job.create", "tenant.addMember", "tenant.update", "grant.write", "grant.read", "secret.list", "logs.readAll"} {
		if may(claude, 4, a) {
			t.Errorf("a helper may %s", a)
		}
	}
	if p := as(claude, 4).Principal; authz.IsMember(p) || !authz.Helping(p) || !authz.HoldsAppRole(p, "shop") || authz.HoldsAppRole(p, "mail") {
		t.Error("a helper is taken for a member, or not for a helper")
	}
	if p := as(claude, 1).Principal; !authz.IsMember(p) || authz.Helping(p) {
		t.Error("a helper elsewhere is no longer a member at home")
	}
	if identity.AccessEnded(ctx, gdb, features.Principal{UserID: claude, TenantID: 4}) != "" {
		t.Error("a helper has no session")
	}
	if again := help(tony, 4, claude, 0); again.Common.ErrorCode != "already_there" {
		t.Errorf("helping twice: %+v", again.Common)
	}
	if r := one.AddMember(tenantservice.AddMemberArgs{ServiceArgs: as(tony, 1), TenantID: 4, UserID: claude}); r.Common.ErrorCode != "helping" {
		t.Errorf("a helper made a member: %+v", r.Common)
	}
	m := one.Members(tenantservice.MembersArgs{ServiceArgs: as(owner, 4), TenantID: 4})
	if _, ok := m.Until[claude]; !ok || len(m.Until) != 1 || len(m.Users) != 3 {
		t.Errorf("members: %+v", m.Until)
	}
	if l := one.List(tenantservice.ListArgs{ServiceArgs: as(owner, 4)}); len(l.Tenants) != 1 || l.Tenants[0].Members != 2 {
		t.Errorf("a helper is counted: %+v", l.Tenants)
	}
	if h := one.Helping(tenantservice.HelpingArgs{ServiceArgs: as(tony, 1), TenantID: 4}); len(h.Helps) != 1 || len(h.Roles) != 1 || h.Roles[0].ID != app["reader"] {
		t.Errorf("helping: %+v", h)
	}
	if h := one.Helping(tenantservice.HelpingArgs{ServiceArgs: as(owner, 4), TenantID: 4}); len(h.Helps) != 1 || len(h.Roles) != 0 {
		t.Errorf("helping, for the owner: %+v", h)
	}

	// The Owners are told once, and again only while telling fails
	server := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(1)}
	told, broken := 0, true
	tell := func(_ context.Context, h identity.Help, account string, owners []uint64) error {
		if broken {
			return errors.New("no notifications yet")
		}
		if told++; account != "Claude" || len(owners) != 1 || owners[0] != owner || h.Roles != "shop: Reader" {
			t.Errorf("told %v of %s (%+v)", owners, account, h)
		}
		return nil
	}
	if r := one.SweepHelp(tenantservice.SweepHelpArgs{ServiceArgs: server, Tell: tell}); r.Common.Code < 300 {
		t.Error("a failed telling passed for done")
	}
	broken = false
	for _, s := range []*service{one, two, one} {
		if r := s.SweepHelp(tenantservice.SweepHelpArgs{ServiceArgs: server, Tell: tell}); r.Common.Code != 200 || r.Ended != 0 {
			t.Errorf("sweep: %+v", r)
		}
	}
	if told != 1 {
		t.Errorf("told %d times", told)
	}
	if r := one.SweepHelp(tenantservice.SweepHelpArgs{ServiceArgs: as(tony, 1)}); r.Common.Code != 403 {
		t.Errorf("a person sweeps: %+v", r.Common)
	}

	// The time is up: the grants end at once, the membership with the sweep,
	// once, whichever process does it. In between nobody turns into a member
	past := time.Now().Add(-time.Minute).UTC()
	gdb.Model(&identity.Help{}).Where("user_id = ?", claude).Update("until", past)
	gdb.Model(&authz.RoleGrant{}).Where("user_id = ?", claude).Update("expires_at", past)
	pol.Changed()
	if may(claude, 4, "logs.read") || authz.IsMember(as(claude, 4).Principal) {
		t.Error("help outlasts its time")
	}
	if a, b := one.SweepHelp(tenantservice.SweepHelpArgs{ServiceArgs: server}), two.SweepHelp(tenantservice.SweepHelpArgs{ServiceArgs: server}); a.Ended != 1 || b.Ended != 0 {
		t.Errorf("ended %d and %d", a.Ended, b.Ended)
	}
	if identity.AccessEnded(ctx, gdb, features.Principal{UserID: claude, TenantID: 4}) == "" {
		t.Error("a session outlasts the help")
	}
	if identity.AccessEnded(ctx, gdb, features.Principal{UserID: claude, TenantID: 1}) != "" {
		t.Error("ending help took more than the one tenant")
	}
	var row identity.Help
	if gdb.First(&row); row.EndedAt == nil || row.EndedBy != 0 {
		t.Errorf("the record of it: %+v", row)
	}

	// Ended early by the tenant's Owner; a member is not ended this way
	if r := help(tony, 4, claude, 14*24*time.Hour); r.Common.Code != 200 {
		t.Fatalf("helping again: %+v", r.Common)
	}
	end := func(user uint64) tenantservice.EndHelpResponse {
		return one.EndHelp(tenantservice.EndHelpArgs{ServiceArgs: as(owner, 4), TenantID: 4, UserID: user})
	}
	if r := end(member); r.Common.ErrorCode != "not_helping" {
		t.Errorf("ending a member: %+v", r.Common)
	}
	if r := end(claude); r.Common.Code != 200 || may(claude, 4, "logs.read") || identity.AccessEnded(ctx, gdb, features.Principal{UserID: claude, TenantID: 4}) == "" {
		t.Errorf("ending help: %+v", r.Common)
	}
	var last identity.Help
	if gdb.Last(&last, "user_id = ?", claude); last.EndedBy != owner {
		t.Errorf("ended by %d", last.EndedBy)
	}
}
