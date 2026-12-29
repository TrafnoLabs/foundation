package impl

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/leaving"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	tenantimpl "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/impl"
	"github.com/SgtFlame/foundation/backend/features/identity/services/userservice"
	userimpl "github.com/SgtFlame/foundation/backend/features/identity/services/userservice/impl"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
)

// Deleting an account (forge 88k-9): closed at once, after what is to be
// settled, and brought back whole within seven days.
func TestLeaving(t *testing.T) {
	s := newServer(t)
	box := s.mailbox()
	if err := db.Migrate(s.db, append(authz.Models(), catalog.Models()...)...); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tenancy.Set(nil); tenancy.SetPeople(nil) })
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	identity.ContributeAccess(reg)
	pol := authz.NewPolicy(s.db, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	ctx := context.Background()
	const dana, lee, bakery, books = 10, 11, 5000, 5001
	add := func(rows ...any) {
		t.Helper()
		for _, r := range rows {
			if err := s.db.Create(r).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	grant := func(user, role uint64, on string) {
		t.Helper()
		if err := identity.Grant(ctx, s.db, authz.GrantArgs{UserID: user, RoleID: role, Resource: on}); err != nil {
			t.Fatal(err)
		}
		pol.Changed()
	}
	add(&identity.Tenant{Model: db.Model{ID: bakery}, Name: "Bakery"}, &identity.Tenant{Model: db.Model{ID: books}, Name: "Books", Kind: identity.TenantPersonal, PersonalOf: dana},
		&identity.Membership{TenantID: bakery, UserID: dana}, &identity.Membership{TenantID: bakery, UserID: lee})
	if err := identity.Agreed(s.db).Create(&identity.Membership{TenantID: books, UserID: dana}).Error; err != nil {
		t.Fatal(err)
	}
	grant(dana, authz.RoleSuperAdmin, "app")
	grant(dana, authz.RoleOwner, "tenant:5000")
	grant(dana, authz.RoleOwner, "tenant:5001")
	grant(lee, authz.RoleEditor, "tenant:5000")
	grant(lee, authz.RoleOwner, "tenant:1")
	ts, us := tenantimpl.New(tenantimpl.WithDB(s.db)), userimpl.CreateService(userimpl.WithDB(s.db))
	answer := func(r features.ServiceResponse) *features.ServiceResponse {
		if r.Code < 300 {
			return nil
		}
		return &r
	}
	leaving.InstallTenants(leaving.Tenants{
		Delete: func(a features.ServiceArgs, id uint64) *features.ServiceResponse {
			return answer(ts.Delete(tenantservice.DeleteArgs{ServiceArgs: a, TenantID: id}).Common)
		},
		Restore: func(a features.ServiceArgs, id uint64) *features.ServiceResponse {
			return answer(ts.Restore(tenantservice.RestoreArgs{ServiceArgs: a, TenantID: id}).Common)
		},
	})
	as := func(user uint64) features.ServiceArgs {
		return features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: 1}}
	}
	may := func(p features.Principal) bool {
		return authz.Check(ctx, p, "tenant.read", "tenant:5000").Allowed
	}
	link := func(n int) string {
		t.Helper()
		if len(box.letters) != n {
			t.Fatalf("%d letters, not %d: %+v", len(box.letters), n, box.letters)
		}
		_, token, ok := strings.Cut(box.letters[n-1].Path, leaving.Path)
		if !ok || box.letters[n-1].To != "dana@example.com" {
			t.Fatalf("the letter %+v", box.letters[n-1])
		}
		return token
	}
	all := map[string]any{"with": []string{"5000", "5001"}}

	b := s.browser()
	b.ok("login", login("dana", right), nil)
	s.now = s.now.Add(identity.ConfirmedFor + time.Minute)
	b.refused("leave", all, 403, "confirm_needed")
	b.ok("confirm", m{"password": right}, nil)
	b.refused("leave", all, 409, "settle_first") // the last Super Administrator
	grant(lee, authz.RoleSuperAdmin, "app")
	b.refused("leave", m{}, 409, "settle_first")
	b.refused("leave", map[string]any{"with": []string{"5001"}}, 409, "settle_first")
	settle, err := (leaving.Keeper{DB: s.db}).Look(ctx, dana)
	if err != nil || settle.LastAdmin || len(settle.Tenants) != 2 {
		t.Fatalf("to settle: %+v %v", settle, err)
	}
	// One she is the last in and does not own is not hers to delete
	garage := []any{&identity.Tenant{Model: db.Model{ID: 5002}, Name: "Garage"}, &identity.Membership{TenantID: 5002, UserID: dana}}
	add(garage...)
	grant(dana, authz.RoleEditor, "tenant:5002")
	if settle, err := (leaving.Keeper{DB: s.db}).Look(ctx, dana); err != nil || len(settle.Tenants) != 2 {
		t.Fatalf("to settle with a tenant of nobody's: %+v %v", settle, err)
	}
	s.db.Where("resource = ?", "tenant:5002").Delete(&authz.RoleGrant{})
	for _, r := range garage {
		s.db.Delete(r)
	}
	pol.Changed()
	sub := &catalog.Entitlement{TenantID: books, SellerID: 1, Subscription: "s1", Item: "books", Status: "active"}
	add(sub)
	b.refused("leave", all, 409, "settle_first")
	if tenancy.Closed(bakery) {
		t.Fatal("a tenant was deleted though the account stayed")
	}
	s.db.Delete(sub)

	asDana := as(dana).Principal
	asDana.TenantID = bakery
	agent := features.Principal{Kind: features.PrincipalAgent, TenantID: 1, AgentID: 9, OnBehalfOf: dana}
	var out identitydto.LeavingResponse
	b.ok("leave", all, &out)
	if out.Until == nil || !out.Until.Equal(s.now.UTC().Add(leaving.Wait)) || !tenancy.Closed(bakery) || !tenancy.Closed(books) || !tenancy.PersonClosed(dana) {
		t.Fatalf("after leaving: %+v", out)
	}
	if d := authz.Check(ctx, agent, "tenant.read", "tenant:1"); d.Allowed || d.Reason != "the person deleted their account" {
		t.Fatalf("an agent of hers: %+v", d)
	}
	b.refused("refresh", m{}, 401, "session_ended")
	b.refused("login", login("dana", right), 403, "account_closing")
	b.refused("login", login("dana", "wrong"), 401, "bad_credentials")
	no := false
	if r := us.Update(userservice.UpdateArgs{ServiceArgs: as(lee), UserID: dana, Disabled: &no}); r.Common.ErrorCode != "account_leaving" {
		t.Fatalf("an administrator let her back in: %+v", r.Common)
	}
	if r := us.Leavers(userservice.LeaversArgs{ServiceArgs: as(lee)}); len(r.Leavers) != 1 || r.Leavers[0].State != identity.RemovalClosed || r.Leavers[0].Name != "dana" || r.Leavers[0].OnAsk {
		t.Fatalf("the leavers: %+v", r)
	}

	// By signing in
	b.refused("come-back", login("dana", "wrong"), 401, "bad_credentials")
	s.now = s.now.Add(6 * day)
	b.ok("come-back", login("dana", right), nil)
	b.refused("come-back", login("dana", right), 410, "link_ended")
	b.ok("login", login("dana", right), nil)
	if tenancy.Closed(bakery) || tenancy.Closed(books) || !may(asDana) || tenancy.PersonClosed(dana) {
		t.Fatal("she is not back whole")
	}
	b.refused("leaving/link", m{"token": link(1), "do": "undo"}, 410, "link_ended")

	// By the letter
	b.ok("confirm", m{"password": right}, nil)
	b.ok("leave", all, nil)
	token := link(2)
	b.ok("leaving/link", m{"token": token, "do": "look"}, &out)
	if out.Does != leaving.LinkUndoes || out.Name != "dana" {
		t.Fatalf("the link %+v", out)
	}
	b.refused("leaving/link", m{"token": token, "do": "confirm"}, 400, "invalid_args")
	b.ok("leaving/link", m{"token": token, "do": "undo"}, nil)
	b.refused("leaving/link", m{"token": token, "do": "undo"}, 410, "link_ended")

	// For somebody who cannot sign in, once their address answered
	if r := us.AskToLeave(userservice.AskToLeaveArgs{ServiceArgs: as(lee), UserID: lee}); r.Common.ErrorCode != "no_address" {
		t.Fatalf("asked without an address: %+v", r.Common)
	}
	if r := us.AskToLeave(userservice.AskToLeaveArgs{ServiceArgs: as(lee), UserID: dana}); r.Common.Code >= 300 {
		t.Fatalf("asking: %+v", r.Common)
	}
	b.ok("login", login("dana", right), nil) // nothing happened yet
	token = link(3)
	b.ok("leaving/link", m{"token": token, "do": "look"}, &out)
	if out.Does != leaving.LinkConfirms || len(out.Tenants) != 2 {
		t.Fatalf("the link %+v", out)
	}
	b.refused("leaving/link", m{"token": token, "do": "confirm"}, 409, "settle_first")
	// Only her private address is asked, and both are told
	add(&identity.PrivateAddress{UserID: dana, Address: "dana@home.example"})
	us.AskToLeave(userservice.AskToLeaveArgs{ServiceArgs: as(lee), UserID: dana})
	if len(box.letters) != 4 || box.letters[3].To != "dana@home.example" {
		t.Fatalf("asked at %+v", box.letters[3:])
	}
	b.refused("leaving/link", m{"token": token, "do": "look"}, 410, "link_ended")
	_, token, _ = strings.Cut(box.letters[3].Path, leaving.Path)
	b.ok("leaving/link", map[string]any{"token": token, "do": "confirm", "with": []string{"5000", "5001"}}, nil)
	b.refused("login", login("dana", right), 403, "account_closing")

	if len(box.letters) != 6 || box.letters[5].To != "dana@home.example" || box.letters[5].Path != box.letters[4].Path {
		t.Fatalf("her private address was not told: %+v", box.letters[4:])
	}
	box.letters = box.letters[:5]

	// Too late
	s.now = s.now.Add(leaving.Wait + time.Minute)
	b.refused("come-back", login("dana", right), 410, "link_ended")
	b.refused("leaving/link", m{"token": link(5), "do": "undo"}, 410, "link_ended")
}
