package authz

import (
	"context"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// An app grants its own roles on its own records, to people too (forge
// 7o: Mail keeps an account's members' grants), and nothing else; an
// Owner is told apart from an Administrator (principal.owner).
func TestAppGrantsItsOwnRolesAndOwner(t *testing.T) {
	ctx := context.Background()
	pol := testPolicy(t)
	ResourceTypes.Register(pol.registry, ResourceType{
		Descriptor: extensions.Descriptor{ID: "record"}, Parent: "tenant", Fence: "app",
		Actions: []Action{{Name: "read", Class: ClassRead}},
	})
	Install(pol)
	t.Cleanup(func() { Install(nil) })
	mail, err := pol.SyncAppRoles(ctx, 1, "mail", []AppRole{{ID: "member", Name: "Member", Permissions: []string{"app:mail/entity:account/record.read"}}})
	if err != nil {
		t.Fatal(err)
	}
	other, err := pol.SyncAppRoles(ctx, 1, "crm", []AppRole{{ID: "member", Name: "Member", Permissions: []string{"app:crm/entity:deal/record.read"}}})
	if err != nil {
		t.Fatal(err)
	}
	roles, _ := pol.Roles()
	app := features.AppPrincipal(1, "mail")
	account := "tenant:1/app:mail/entity:account/record:7"
	if d := pol.MayGrant(ctx, app, roles[mail["member"]], account); !d.Allowed {
		t.Errorf("the app may not grant its own role on its own record: %s", d.Reason)
	}
	if d := pol.MayGrant(ctx, app, roles[other["member"]], "tenant:1/app:crm/entity:deal/record:7"); d.Allowed {
		t.Error("an app granted another app's role")
	}
	if d := pol.MayGrant(ctx, app, roles[mail["member"]], "tenant:1"); d.Allowed {
		t.Error("an app granted its role on the tenant")
	}
	if d := pol.MayGrant(ctx, app, roles[RoleEditor], account); d.Allowed {
		t.Error("an app granted a tenant role")
	}
	if d := pol.MayGrant(ctx, features.AppPrincipal(2, "mail"), roles[mail["member"]], "tenant:2/app:mail/entity:account/record:7"); d.Allowed {
		t.Error("an app granted another tenant's role")
	}
	// A role for every app is held by the others in its tenant, on what it
	// names alone, and is not theirs to grant (forge 26l-5)
	shared, err := pol.SyncAppRoles(ctx, 1, "people", []AppRole{
		{ID: "reader", Name: "Reader", Apps: true, Permissions: []string{"app:people/entity:hours/record.read"}},
		{ID: "manager", Name: "Manager", Permissions: []string{"app:people/entity:salary/record.read"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	roles, _ = pol.Roles()
	for _, c := range []struct {
		p    features.Principal
		path string
		want bool
	}{
		{app, "tenant:1/app:people/entity:hours", true},
		{app, "tenant:1/app:people/entity:salary", false},
		{app, "tenant:1/app:crm/entity:deal", false},
		{features.AppPrincipal(2, "mail"), "tenant:2/app:people/entity:hours", false},
		{features.Principal{Kind: features.PrincipalUser, UserID: 3, TenantID: 1}, "tenant:1/app:people/entity:hours", false},
	} {
		if d := Check(ctx, c.p, "record.read", c.path); d.Allowed != c.want {
			t.Errorf("%s %s of tenant %d reads %s: %v", c.p.Kind, c.p.App, c.p.TenantID, c.path, d.Allowed)
		}
	}
	if d := pol.MayGrant(ctx, app, roles[shared["reader"]], "tenant:1/app:people/entity:hours/record:7"); d.Allowed {
		t.Error("an app granted a role it only shares")
	}
	if _, err := pol.Grant(ctx, nil, GrantArgs{UserID: 3, RoleID: mail["member"], Resource: account}); err != nil {
		t.Fatal(err)
	}
	pol.Changed()
	if !HasRole(ctx, features.Principal{Kind: features.PrincipalUser, UserID: 3, TenantID: 1}, "member", "7") {
		t.Error("the user granted Member on 7 does not hold it")
	}

	// A role named with its app (forge 55m-1), and one an app names in a rule
	// or a graph of its own (forge 099-144)
	three := features.Principal{Kind: features.PrincipalUser, UserID: 3, TenantID: 1}
	if !HasRole(ctx, three, "mail:member", "7") || HasRole(ctx, three, "crm:member", "7") || HasRole(ctx, three, "mail:manager", "7") {
		t.Error("a role named with its app")
	}
	for app, want := range map[string]bool{"": true, "mail": true, "crm": false, "tasks": true} {
		if HasRoleOf(ctx, three, app, "member", "7") != want {
			t.Errorf("member as %q means it: not %v", app, want)
		}
	}
	if !HasRoleOf(ctx, three, "crm", "mail:member", "7") {
		t.Error("another app's role, named with it")
	}
	rule := "principal.owner || principal.hasRole('member', record.account) && !principal.hasRole('manager', 'tenant')"
	own := RuleOf("crm", rule)
	if own != `principal.owner || principal.hasRoleOf("crm", 'member', record.account) && !principal.hasRoleOf("crm", 'manager', 'tenant')` || AsWritten(own) != rule || RuleOf("", rule) != rule || RuleOf("crm", own) != own {
		t.Errorf("a rule as its app means it: %s", own)
	}

	for _, g := range []GrantArgs{{UserID: 4, RoleID: RoleOwner, Resource: "tenant:1"}, {UserID: 5, RoleID: RoleAdmin, Resource: "tenant:1"}, {UserID: 6, RoleID: RoleOwner, Resource: "tenant:2"}} {
		if _, err := pol.Grant(ctx, nil, g); err != nil {
			t.Fatal(err)
		}
	}
	pol.Changed()
	user := func(id uint64) features.Principal {
		return features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: 1}
	}
	if !IsOwner(ctx, user(4)) || IsOwner(ctx, user(5)) || IsOwner(ctx, user(6)) || IsOwner(ctx, app) {
		t.Errorf("owners: 4 %v, 5 %v, 6 %v, app %v", IsOwner(ctx, user(4)), IsOwner(ctx, user(5)), IsOwner(ctx, user(6)), IsOwner(ctx, app))
	}
}
