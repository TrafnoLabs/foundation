package authz

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// TestSeats: an action that names an application is held only by that
// application's named users, whatever their roles, but for background work,
// what a person may change without a seat and what is theirs (forge 88j-5).
func TestSeats(t *testing.T) {
	ctx := context.Background()
	pol := testPolicy(t)
	ResourceTypes.Register(pol.registry, ResourceType{
		Descriptor: extensions.Descriptor{ID: "plan"}, Parent: "tenant", SeatFree: "plan:own_",
		Actions: []Action{{Name: "read", Class: ClassRead}, {Name: "write", Class: ClassWrite, Seat: "maker"}, {Name: "sketch", Class: ClassSelf, Seat: "maker"}},
	})
	for _, g := range []GrantArgs{
		{UserID: 1, RoleID: RoleSuperAdmin, Resource: "app"}, {UserID: 2, RoleID: RoleEditor, Resource: "tenant:1"},
		{UserID: 3, RoleID: RoleEditor, Resource: "tenant:1"}, {UserID: 4, RoleID: RoleViewer, Resource: "tenant:1"},
	} {
		if _, err := pol.Grant(ctx, nil, g); err != nil {
			t.Fatal(err)
		}
	}
	Install(pol)
	defer Install(nil)
	user := func(id uint64) features.Principal {
		return features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: 1}
	}
	if !Check(ctx, user(3), "plan.write", "tenant:1").Allowed {
		t.Fatal("without a catalog somebody needs a seat")
	}
	seated := []uint64{2, 4}
	SetSeats(func(tenant, u uint64, app string) string {
		if tenant == 1 && app == "maker" && slices.Contains(seated, u) {
			return ""
		}
		return "Only Maker users may do this."
	})
	SetSeatFree(func(_ context.Context, p features.Principal) []string {
		if p.UserID == 3 {
			return []string{"tenant:1/plan:mine"}
		}
		return nil
	})
	defer func() { SetSeats(nil); SetSeatFree(nil) }()

	for _, c := range []struct {
		who              string
		p                features.Principal
		action, resource string
		allowed          bool
	}{
		{"a named user", user(2), "plan.write", "tenant:1/plan:x", true},
		{"a user not named", user(3), "plan.write", "tenant:1/plan:x", false},
		{"a user not named reading", user(3), "plan.read", "tenant:1/plan:x", true},
		{"a Super Administrator not named", user(1), "plan.write", "tenant:1", false},
		{"a named user whose role lacks it", user(4), "plan.write", "tenant:1", false},
		{"a named user's own", user(4), "plan.sketch", "tenant:1", true},
		{"what needs no grant, not named", user(3), "plan.sketch", "tenant:1", false},
		{"their own", user(3), "plan.write", "tenant:1/plan:mine", true},
		{"below their own", user(3), "plan.write", "tenant:1/plan:mine/part:1", true},
		{"beside their own", user(3), "plan.write", "tenant:1/plan:mine2", false},
		{"what the type leaves free", user(3), "plan.write", "tenant:1/app:docs/plan:own_7", true},
		{"free, but their role lacks it", user(4), "plan.write", "tenant:1/plan:own_7", false},
		{"background work", features.ServicePrincipal(1), "plan.write", "tenant:1", true},
	} {
		if got := Check(ctx, c.p, c.action, c.resource); got.Allowed != c.allowed {
			t.Errorf("%s: %v (%s)", c.who, got.Allowed, got.Reason)
		}
	}
	if !Check(WithoutSeat(ctx), user(3), "plan.write", "tenant:1/plan:x").Allowed {
		t.Error("work done for a person without a seat is refused")
	}
	if err := Check(ctx, user(3), "plan.write", "tenant:1").Err("plan.write", "tenant:1"); err == nil {
		t.Error("no error")
	} else if f := (features.ServiceArgs{Ctx: ctx}).Fail(Status, err); f.ErrorCode != SeatCode || f.Message != "Only Maker users may do this." {
		t.Errorf("told %s %q", f.ErrorCode, f.Message)
	}
	// Whoever has no seat may still give the role that holds it
	roles, err := pol.Roles()
	if err != nil {
		t.Fatal(err)
	}
	if d := pol.MayGrant(ctx, user(1), roles[RoleEditor], "tenant:1"); !d.Allowed {
		t.Errorf("Editor cannot be granted without a seat: %s", d.Reason)
	}

	// The browser is told the same, and again when somebody is named
	on := func(u uint64, perm string) []string {
		e, err := pol.EffectiveFor(user(u))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, h := range e.Grants {
			if slices.Contains(h.Permissions, perm) {
				out = append(out, h.Grant.Resource)
			}
		}
		return out
	}
	if got := on(2, "plan.write"); !slices.Equal(got, []string{"tenant:1"}) {
		t.Errorf("a named user is told %v", got)
	}
	if got := on(3, "plan.write"); !slices.Equal(got, []string{"tenant:1/plan:mine"}) {
		t.Errorf("one not named is told %v", got)
	}
	if got := on(3, "plan.read"); !slices.Contains(got, "tenant:1") {
		t.Errorf("one not named is told they read %v", got)
	}
	told := pol.WatchAccess(ctx, user(3))
	seated = append(seated, 3)
	AppsChanged()
	select {
	case <-told:
	case <-time.After(5 * time.Second):
		t.Fatal("nobody was told they were named")
	}

	// Stopped for want of payment, nobody has it
	SetHolds(func(_ uint64, app string) string {
		if app == "maker" {
			return "Maker is not paid."
		}
		return ""
	})
	defer SetHolds(nil)
	if d := Check(ctx, user(2), "plan.write", "tenant:1"); d.Allowed || d.Held != "Maker is not paid." {
		t.Errorf("a held application: %+v", d)
	}
}
