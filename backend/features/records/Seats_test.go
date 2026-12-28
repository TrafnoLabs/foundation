package records_test

import (
	"path/filepath"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// Entity types are App Builder's users' to change, but for those people
// define while they use an app, such as a page's database (forge 88j-5).
func TestSeatForEntityTypes(t *testing.T) {
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	records.ContributeAccess(reg)
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, authz.Models()...); err != nil {
		t.Fatal(err)
	}
	pol := authz.NewPolicy(gdb, reg)
	authz.Install(pol)
	authz.SetSeats(func(_, _ uint64, app string) string { return "needs " + app })
	t.Cleanup(func() { authz.SetSeats(nil); authz.Install(nil) })
	if _, err := pol.Grant(t.Context(), nil, authz.GrantArgs{UserID: 2, RoleID: authz.RoleEditor, Resource: "tenant:1"}); err != nil {
		t.Fatal(err)
	}
	p := features.Principal{Kind: features.PrincipalUser, UserID: 2, TenantID: 1}
	for _, action := range []string{"records.write", "records.publish"} {
		if d := authz.Check(t.Context(), p, action, records.Resource(p, "task")); d.Allowed || d.Reason == "" {
			t.Errorf("%s on an app's type: %+v", action, d)
		}
		if d := authz.Check(t.Context(), p, action, records.Resource(p, records.UserDefinedPrefix+"7")); !d.Allowed {
			t.Errorf("%s on a page's database: %s", action, d.Reason)
		}
	}
	if d := authz.Check(t.Context(), p, "records.read", records.Resource(p, "task")); !d.Allowed {
		t.Errorf("reading a type: %s", d.Reason)
	}
}
