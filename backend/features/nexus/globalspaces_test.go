package nexus_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	appimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appservice/impl"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest/home"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/nexus/global"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"gorm.io/gorm"
)

// Forge 68e-1: global spaces. The global tenant hosts the Nexus app with no
// members; a Global spaces administrator runs it from their own tenant, and
// a space whose audience is "members" takes every Axiom member, who joins
// as a guest of the global tenant.
func TestGlobalSpaces(t *testing.T) {
	const g = features.GlobalTenantID
	var mu sync.Mutex
	guests := map[uint64]bool{}
	authz.SetGuests(func(_ context.Context, _ *gorm.DB, tenant, user uint64) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		return tenant == g && guests[user], nil
	})
	t.Cleanup(func() { authz.SetGuests(nil) })
	// Ana and Bo are members of tenant 1; Cy is no one's member
	authz.SetMembersAnywhere(func(_ context.Context, user uint64) bool { return user == ana || user == bo })
	t.Cleanup(func() { authz.SetMembersAnywhere(nil) })

	s := newStack(t)
	home.Contribute(s.reg, func() home.Deps {
		return home.Deps{Subscriptions: s.subs, Refresh: 200 * time.Millisecond, Settle: 20 * time.Millisecond,
			Tenants: func(_ context.Context, u uint64) ([]identity.GuestTenant, error) {
				mu.Lock()
				defer mu.Unlock()
				if guests[u] {
					return []identity.GuestTenant{{ID: g, Name: "Axiom"}}, nil
				}
				return nil, nil
			}}
	})
	authz.ContributedRoles.Register(s.reg, authz.ContributedRole{Descriptor: extensions.Descriptor{ID: "nexus.globalAdmin", Source: "nexus"}, Role: authz.GlobalSpacesAdmin()})
	svc := appimpl.New(appimpl.WithDeps(func() appimpl.Deps {
		return appimpl.Deps{Projections: s.p, DB: s.install.DB, Bus: s.bus, Subscriptions: s.subs, Registry: s.reg}
	}))
	if err := nexus.Seed(features.ServiceArgs{Ctx: t.Context(), Principal: features.ServicePrincipal(g)}, s.p, svc, s.bus); err != nil {
		t.Fatal(err)
	}
	if err := s.jobs.Serve(g); err != nil {
		t.Fatal(err)
	}
	until(t, "Nexus running in the global tenant", func() bool {
		_, ok := installs.Running(t.Context(), s.p, g, nexus.AppID)
		return ok
	})

	// The role is pinned to the global tenant and granted only by a Super
	// Administrator
	roles, err := s.pol.Roles()
	if err != nil {
		t.Fatal(err)
	}
	role, ok := roles[authz.RoleGlobalSpacesAdmin]
	if !ok || !role.SuperOnly || role.Pinned != g {
		t.Fatalf("the Global spaces administrator role is %+v", role)
	}
	if d := s.pol.MayGrant(t.Context(), user(features.LocalUserID).Principal, role, "tenant:2"); d.Allowed {
		t.Fatal("a tenant Owner who is no Super Administrator may grant the Global spaces administrator role")
	}
	if _, err := s.pol.Grant(t.Context(), nil, authz.GrantArgs{UserID: ana, RoleID: authz.RoleGlobalSpacesAdmin, Resource: "tenant:1"}); err == nil {
		t.Fatal("the role was granted off the global tenant")
	}
	if _, err := s.pol.Grant(t.Context(), nil, authz.GrantArgs{UserID: ana, RoleID: authz.RoleGlobalSpacesAdmin, Resource: "tenant:2"}); err != nil {
		t.Fatal(err)
	}

	in2 := func(u uint64, guest bool) features.ServiceArgs {
		return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: u, TenantID: g, Guest: guest}}
	}
	n := 0
	there := func(as features.ServiceArgs, command, target string, a any) bus.Result {
		raw, _ := json.Marshal(a)
		n++
		return s.bus.Execute(bus.Request{ServiceArgs: as, ID: fmt.Sprintf("g%d", n), Type: "nexus." + command, Target: target, Args: raw})
	}
	// Ana, the administrator, makes an open space and a closed one there
	for _, c := range []struct {
		id string
		a  map[string]any
	}{
		{"town", map[string]any{"name": "Town square", "private": true, "audiences": []any{map[string]any{"who": "members", "role": "writer"}}}},
		{"staff", map[string]any{"name": "Staff", "private": true}},
	} {
		if res := there(in2(ana, false), "space.create", c.id, c.a); res.Common.Code >= 300 {
			t.Fatalf("the administrator cannot make %s: %s %+v", c.id, res.Common.Message, res.Problems)
		}
	}
	if res := there(in2(ana, false), "space.setAudiences", "town", map[string]any{"audiences": []any{map[string]any{"who": "members", "role": "writer"}}}); res.Common.Code >= 300 {
		t.Fatalf("setAudiences: %s %+v", res.Common.Message, res.Problems)
	}
	// Tenant 1's Owner, without the role, makes nothing there
	if res := there(in2(features.LocalUserID, false), "space.create", "mine", map[string]any{"name": "Mine"}); res.Common.Code < 300 {
		t.Fatal("an Owner of another tenant made a space in the global tenant")
	}

	// Reach: the administrator acts there, a guest as a guest, others not
	reach := global.Reach{Guest: func(_ context.Context, tenant, u uint64) bool {
		mu.Lock()
		defer mu.Unlock()
		return tenant == g && guests[u]
	}}
	if gu, ad := reach.Reach(t.Context(), ana); gu || !ad {
		t.Fatalf("Ana's reach is guest %v admin %v", gu, ad)
	}
	if gu, ad := reach.Reach(t.Context(), bo); gu || ad {
		t.Fatalf("Bo's reach before joining is guest %v admin %v", gu, ad)
	}

	// Bo's home, on his member session, offers the open space only
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sk := &homeSink{}
	if fail := s.subs.Open(subscribe.OpenArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: user(bo).Principal}, Query: home.Query, Sink: sk}); fail != nil {
		t.Fatalf("guest.home for a member: %s", fail.Message)
	}
	// nexus.mine: Ana, the administrator, owns both there; Bo may join one
	s.contributeMine(func(args features.ServiceArgs, _ string) (features.ServiceArgs, *features.ServiceResponse) {
		mu.Lock()
		defer mu.Unlock()
		if u := args.Principal.UserID; u == ana || guests[u] {
			args.Principal = in2(u, u != ana).Principal
			return args, nil
		}
		return args, args.Fail(403, fmt.Errorf("not there"))
	})
	anas, bos := s.mine(ana), s.mine(bo)
	anas.has("town 2 own owner Manage", "staff 2 own owner Manage")
	bos.has("town 2 join writer Join")
	bos.hasNot("staff")
	until(t, "the open space offered", func() bool {
		r := sk.get()
		return len(r.Offered) == 1 && r.Offered[0].ID == "town" && r.Offered[0].Role == "writer"
	})

	// Bo, a member of tenant 1, joins the open space
	added := 0
	deps := global.Deps{Records: s.data,
		User: func(_ context.Context, u uint64) (string, string) {
			return fmt.Sprintf("u%d@example.com", u), fmt.Sprint("User ", u)
		},
		AddGuest: func(a tenantservice.AddGuestArgs) tenantservice.AddGuestResponse {
			if a.TenantID != g || !a.Space {
				t.Fatalf("added a guest with %+v", a)
			}
			var id uint64
			_, _ = fmt.Sscanf(a.Email, "u%d@example.com", &id)
			mu.Lock()
			guests[id] = true
			mu.Unlock()
			added++
			return tenantservice.AddGuestResponse{Common: features.OK(), UserID: id}
		},
		LeaveTenant: func(_ context.Context, _ uint64, u uint64) (bool, error) {
			mu.Lock()
			delete(guests, u)
			mu.Unlock()
			return true, nil
		}}
	join := func(u uint64, guest bool, space string) (string, *features.ServiceResponse) {
		return global.Join(features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: u, TenantID: features.LocalTenantID, Guest: guest}}, deps, space)
	}
	if _, f := join(bo, false, "staff"); f == nil || f.ErrorCode != "no_space" {
		t.Fatalf("joining a closed space gave %+v", f)
	}
	if _, f := join(bo, true, "town"); f == nil || f.ErrorCode != "members_only" {
		t.Fatalf("a guest joining gave %+v", f)
	}
	r, f := join(bo, false, "town")
	if f != nil || r != "writer" {
		t.Fatalf("Bo joined as %q: %+v", r, f)
	}
	if r, f := join(bo, false, "town"); f != nil || r != "writer" {
		t.Fatalf("joining again gave %q %+v", r, f)
	}
	_ = s.p.Settle(context.Background(), g, "records.record")
	if gu, _ := reach.Reach(t.Context(), bo); !gu {
		t.Fatal("Bo is no guest of the global tenant after joining")
	}
	until(t, "Bo's space role", func() bool {
		return authz.HasRole(context.Background(), in2(bo, true).Principal, "spaceMember", "town")
	})
	// a member counts as a member in the global tenant but holds no role
	// there: joined, he is its guest and gets each channel's Channel guest
	// role, which lets him read it (forge 68g-3)
	until(t, "Bo's Channel guest role on the space's channel", func() bool {
		return authz.HasRole(context.Background(), in2(bo, true).Principal, "channelGuest", "town-general")
	})
	// He attaches files there, kept in the global tenant (forge 68v-1)
	files := s.fileServer(nexusfiles.Settings{}, time.Now).d
	ref, err := files.Upload(t.Context(), in2(bo, true).Principal, "town-general", "a.txt", 5, strings.NewReader("hello"))
	if err != nil {
		t.Fatalf("Bo cannot attach a file in the global space: %v", err)
	}
	if res := there(in2(bo, true), "message.post", "gm1", map[string]any{"channel": "town-general", "text": "see", "files": []any{ref}}); res.Common.Code >= 300 {
		t.Fatalf("posting it: %s %+v", res.Common.Message, res.Problems)
	}
	_ = s.p.Settle(context.Background(), g, "records.record")
	if content, _, err := files.Open(t.Context(), in2(bo, true).Principal, "gm1", ref.ID); err != nil {
		t.Fatalf("opening it: %v", err)
	} else {
		content.Close()
	}
	m, _, err := data.Get(in2(bo, true), s.data, nexus.EntitySpaceMember, "town-8")
	if err != nil || m == nil {
		t.Fatalf("Bo cannot read his membership: %v", err)
	}
	var via string
	_ = json.Unmarshal(m["via"], &via)
	if via != "audience" {
		t.Fatalf("Bo's membership came via %q", via)
	}
	if rec, _, _ := data.Get(in2(bo, true), s.data, nexus.EntitySpace, "staff"); rec != nil {
		t.Fatal("Bo sees the closed space")
	}
	until(t, "the joined space in Bo's home, no longer offered", func() bool {
		r := sk.get()
		if len(r.Offered) != 0 || len(r.Tenants) != 1 {
			return false
		}
		for _, sp := range r.Tenants[0].Spaces {
			if sp.ID == "town" {
				return true
			}
		}
		return false
	})
	bos.has("town 2 member writer Open Leave")
	bos.hasNot("staff")
	if added != 2 {
		t.Fatalf("%d guests added, not one per join", added)
	}

	// Forge 099-094: Bo, a guest here as everyone who joined is, is a member
	// of a tenant, so he may own the space and do all an owner does; Cy, a
	// member of no tenant, never does
	okay := func(as features.ServiceArgs, command, target string, a map[string]any) {
		t.Helper()
		if res := there(as, command, target, a); res.Common.Code >= 300 {
			t.Fatalf("%s: %s %+v", command, res.Common.Message, res.Problems)
		}
		_ = s.p.Settle(context.Background(), g, "records.record")
	}
	refused := func(as features.ServiceArgs, command, target string, a map[string]any, why string) {
		t.Helper()
		if res := there(as, command, target, a); res.Common.Code < 300 || !strings.Contains(fmt.Sprint(res.Common.Message, res.Problems), why) {
			t.Fatalf("%s gave %d %s %+v, not %q", command, res.Common.Code, res.Common.Message, res.Problems, why)
		}
	}
	mu.Lock()
	guests[cy] = true
	mu.Unlock()
	okay(in2(ana, false), "space.addMember", "town", map[string]any{"user": "9", "role": "writer"})
	refused(in2(bo, true), "space.setVolumes", "town", map[string]any{"volumes": []any{}}, "only those the space lets")
	okay(in2(ana, false), "space.setRole", "town", map[string]any{"user": "8", "role": "owner"})
	refused(in2(ana, false), "space.setRole", "town", map[string]any{"user": "9", "role": "owner"}, "a guest is never")
	refused(in2(bo, true), "space.setRole", "town", map[string]any{"user": "9", "role": "owner"}, "a guest is never")
	okay(in2(bo, true), "space.setRole", "town", map[string]any{"user": "9", "role": "moderator"})
	okay(in2(ana, false), "space.setPermissions", "town", map[string]any{"role": "moderator", "permissions": map[string]any{"manageChannels": true}})
	for _, perm := range []string{"manageChannels", "manageRoles", "manageAudiences", "manageLibrary"} {
		if !authz.May(t.Context(), in2(bo, true).Principal, "space."+perm, "town") {
			t.Errorf("Bo, an owner, may not %s", perm)
		}
		if authz.May(t.Context(), in2(cy, true).Principal, "space."+perm, "town") {
			t.Errorf("Cy, a member of no tenant, may %s", perm)
		}
	}
	okay(in2(bo, true), "space.setVolumes", "town", map[string]any{"volumes": []any{}})
	okay(in2(bo, true), "space.setAudiences", "town", map[string]any{"audiences": []any{map[string]any{"who": "members", "role": "writer"}}})
	until(t, "Bo's moderator grant, which reaches the channels", func() bool {
		return authz.HasRole(context.Background(), in2(bo, true).Principal, "spaceModerator", "town")
	})
	okay(in2(bo, true), "channel.rename", "town-general", map[string]any{"name": "square"})
	until(t, "Cy's roles", func() bool {
		return authz.HasRole(context.Background(), in2(cy, true).Principal, "spaceModerator", "town") && authz.HasRole(context.Background(), in2(cy, true).Principal, "channelGuest", "town-general")
	})
	okay(in2(cy, true), "channel.setDoc", "town-general", map[string]any{"title": "Read me"}) // a moderator edits documents
	for _, c := range []string{"channel.rename", "channel.archive"} {
		refused(in2(cy, true), c, "town-general", map[string]any{"name": "mine"}, "someone who manages its space's channels")
	}
	// An owner makes channels, a private one too, and only in their space; a
	// moderator who is a member of no tenant makes none
	okay(in2(bo, true), "channel.create", "town-news", map[string]any{"name": "news", "space": "town"})
	okay(in2(bo, true), "channel.create", "town-plans", map[string]any{"name": "plans", "space": "town", "private": true})
	refused(in2(cy, true), "channel.create", "town-cys", map[string]any{"name": "cys", "space": "town"}, "create rule")
	refused(in2(bo, true), "channel.create", "loose", map[string]any{"name": "loose"}, "create rule")
	if res := there(in2(bo, true), "channel.create", "staff-bos", map[string]any{"name": "bos", "space": "staff"}); res.Common.Code < 300 {
		t.Error("Bo made a channel in a space he is not in")
	}
	until(t, "the new channels reaching their people", func() bool {
		return authz.HasRole(context.Background(), in2(bo, true).Principal, "channelGuest", "town-plans") &&
			authz.HasRole(context.Background(), in2(cy, true).Principal, "channelGuest", "town-news")
	})
	if rec, _, _ := data.Get(in2(cy, true), s.data, nexus.EntityChannel, "town-plans"); rec != nil {
		t.Error("Cy reads Bo's private channel")
	}
	okay(in2(bo, true), "channel.archive", "town-news", map[string]any{})
	acc, _, fail := s.subs.Once(in2(bo, true), "nexus.access", json.RawMessage(`{"space":"town"}`))
	if fail != nil {
		t.Fatal(fail.Message)
	}
	shown, _ := json.Marshal(acc)
	var facts struct {
		MayOwn    bool     `json:"mayOwn"`
		Owners    []string `json:"owners"`
		Outsiders []string `json:"outsiders"`
	}
	if err := json.Unmarshal(shown, &facts); err != nil || !facts.MayOwn || len(facts.Owners) != 2 {
		t.Errorf("an owner's access facts: %s", shown)
	}
	okay(in2(bo, true), "space.setRole", "town", map[string]any{"user": "8", "role": "writer"})

	// Leaving is offered since forge 26m-4, and goes through as he is there
	if res := there(in2(bo, true), "space.leave", "town", map[string]any{}); res.Common.Code >= 300 {
		t.Fatalf("Bo may not leave town: %s %+v", res.Common.Message, res.Problems)
	}
	bos.has("town 2 join writer Join")
}
