package apptools_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/activity"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/controlplane"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/logs"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/usage"
	"github.com/SgtFlame/foundation/backend/features/wiring"
	"github.com/SgtFlame/foundation/backend/features/workspace"
)

// Nothing held on the whole server reaches a person's own tenant: every
// action of every resource type is refused there to a Super Administrator
// who is not in it, and held by them as before in a business's (forge
// 79a-2). Beside it, every action held on the server itself is listed here
// once somebody has looked at what it shows: never what is in a personal
// tenant, nor whose name it has.
func TestPersonalTenantsStayClosed(t *testing.T) {
	ctx := context.Background()
	reg := extensions.NewRegistry()
	contributed := []func(*extensions.Registry){
		identity.ContributeAccess, controlplane.ContributeAccess, config.ContributeAccess, logs.ContributeAccess, usage.ContributeAccess, conversation.ContributeAccess,
		chronicle.ContributeAccess, retrieval.ContributeAccess, activity.ContributeAccess, workspace.ContributeAccess, game.ContributeAccess, cognition.ContributeAccess,
		kbservice.ContributeAccess, ui.ContributeAccess, records.ContributeAccess, apps.ContributeAccess, jobs.ContributeAccess, connectors.ContributeAccess, connections.ContributeAccess,
	}
	raw, err := os.ReadFile("../../../cli/cmd/serve.go")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(regexp.MustCompile(`\.ContributeAccess\(registry\)`).FindAll(raw, -1)); n != len(contributed) {
		t.Fatalf("serve.go contributes the access of %d features, this test of %d", n, len(contributed))
	}
	authz.Contribute(reg)
	authz.ContributeAgents(reg)
	ui.ContributePrefabAccess(reg)
	for _, c := range contributed {
		c(reg)
	}
	if err := wiring.ContributeAll(reg, nil); err != nil {
		t.Fatal(err)
	}

	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, append(identity.Models(), authz.Models()...)...); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&identity.Tenant{Model: db.Model{ID: 10}, Name: "Books", Kind: identity.TenantPersonal, PersonalOf: 7}, &identity.Tenant{Model: db.Model{ID: 11}, Name: "Shop"},
	} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	pol := authz.NewPolicy(gdb, reg)
	authz.Install(pol)
	authz.SetOwnTenants(identity.OwnTenants(gdb))
	t.Cleanup(func() { authz.Install(nil); authz.SetOwnTenants(nil) })
	for _, role := range []uint64{authz.RoleSuperAdmin, authz.RoleTenantAdmin, authz.RoleAppAdmin, authz.RoleGlobalMod} {
		if _, err := pol.Grant(ctx, nil, authz.GrantArgs{UserID: 1, RoleID: role, Resource: "app"}); err != nil {
			t.Fatal(err)
		}
	}
	pol.Changed()

	var onServer []string
	held := 0
	for _, typ := range authz.ResourceTypes.All(reg) {
		for _, a := range typ.Actions {
			name := authz.Permission(typ.ID, a.Name)
			if a.On == authz.OnApp && a.Class != authz.ClassSelf {
				onServer = append(onServer, name)
			}
			if a.Class == authz.ClassSelf {
				continue
			}
			for _, tenant := range []uint64{10, 11} {
				for _, under := range []string{"", "/" + typ.ID + ":5", "/app:shop/entity:order/record:5", "/user:7/" + typ.ID} {
					for _, home := range []uint64{1, tenant} { // from their own tenant, and with a session claiming to be there
						p := features.Principal{Kind: features.PrincipalUser, UserID: 1, TenantID: home}
						ok := authz.Check(ctx, p, name, authz.Resource("tenant", tenant)+under).Allowed
						if tenant == 10 && ok {
							t.Errorf("a Super Administrator may %s on tenant:10%s", name, under)
						}
						if tenant == 11 && ok {
							held++
						}
					}
				}
			}
		}
	}
	if held < 200 {
		t.Errorf("only %d of the checks pass in a business's tenant, so this test shows nothing", held)
	}
	slices.Sort(onServer)
	if !slices.Equal(onServer, lookedAt) {
		t.Errorf("actions on the whole server are %q", onServer)
	}
}

// What each shows or does of a tenant: figures, what is sold to it, and the
// name "Personal tenant of <username>" (identity.HidePersonal); user.update
// tells everybody in it (identity.ByAdministrator). signup.manage shows who
// gave an address for a place in the free trial, never the name of a
// personal tenant made of a sign-up. tenant.suspend names a personal tenant
// only to its person. tenant.sponsor switches on, for a business's tenant alone,
// that its members may have one, and shows only that switch, never who has.
var lookedAt = []string{
	"aiCredits.give", "appCatalog.offer", "bulkMail.manage", "chronicle.moderateGlobal", "domain.manage", "logs.readAll", "logs.setUserLevel", "mailService.assign",
	"secret.list", "secret.write", "services.read", "signup.manage", "tenant.create", "tenant.help", "tenant.list", "tenant.purge", "tenant.sponsor", "tenant.suspend", "user.create", "user.invite", "user.list", "user.update", "volume.deploy", "work.release",
}
