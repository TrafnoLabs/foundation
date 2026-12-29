package impl

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/logs"
	"github.com/SgtFlame/foundation/backend/features/logs/services/logsservice"
)

// Whoever reads every tenant's logs does not read those of a person's own
// tenant, and reads none while it is not known which those are (forge 79a-2).
func TestLogsOfPersonalTenants(t *testing.T) {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, authz.Models()...); err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	logs.ContributeAccess(reg)
	pol := authz.NewPolicy(gdb, reg)
	authz.Install(pol)
	authz.SetOwnTenants(func(context.Context) ([]uint64, error) { return []uint64{10, 12}, nil })
	t.Cleanup(func() { authz.Install(nil); authz.SetOwnTenants(nil) })
	if _, err := pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: 1, RoleID: authz.RoleSuperAdmin, Resource: "app"}); err != nil {
		t.Fatal(err)
	}
	pol.Changed()
	srv, calls, _ := fakeVictoria(t)
	s, _ := newTestService(t, srv.URL)
	a := args()
	a.Principal = features.Principal{Kind: features.PrincipalUser, UserID: 1, TenantID: 1}
	query := func() uint16 { return s.Query(logsservice.QueryArgs{ServiceArgs: a, Query: "*"}).Common.Code }
	if code := query(); code != 200 || len(*calls) != 1 {
		t.Fatalf("%d, %d calls", code, len(*calls))
	}
	if got := strings.Join((*calls)[0]["extra_filters"], " "); got != `!tenant.id:in("10","12")` {
		t.Errorf("filtered by %q", got)
	}
	authz.SetOwnTenants(func(context.Context) ([]uint64, error) { return nil, context.DeadlineExceeded })
	pol.Changed()
	if code := query(); code < 300 || len(*calls) != 1 {
		t.Errorf("not known: %d, %d calls", code, len(*calls))
	}
}
