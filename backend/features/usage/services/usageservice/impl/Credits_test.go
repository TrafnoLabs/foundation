package impl

import (
	"path/filepath"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/usage"
	"github.com/SgtFlame/foundation/backend/features/usage/services/usageservice"
)

// What credits paid is shown in credits (forge 250b-2): its cost in money
// is only for who gives them, and for the tenants that pay the provider.
func TestCreditsHideTheirCost(t *testing.T) {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, append(usage.Models(), authz.Models()...)...); err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	usage.ContributeAccess(reg)
	credits.ContributeAccess(reg)
	pol := authz.NewPolicy(gdb, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	// Tony runs the server; Ana and Ben own a tenant each
	for user, at := range map[uint64]struct {
		role     uint64
		resource string
	}{7: {authz.RoleSuperAdmin, "app"}, 8: {authz.RoleOwner, "tenant:5"}, 9: {authz.RoleOwner, "tenant:1"}} {
		if _, err := pol.Grant(t.Context(), nil, authz.GrantArgs{UserID: user, RoleID: at.role, Resource: at.resource}); err != nil {
			t.Fatal(err)
		}
	}
	add := func(tenant uint64, key string, cost, price int64) {
		if err := gdb.Create(&usage.Record{Tenanted: db.Tenanted{TenantID: tenant}, Feature: "chat", ConversationID: 1, Currency: "USD", KeySource: key, CostMicros: cost, PriceMicros: price}).Error; err != nil {
			t.Fatal(err)
		}
	}
	add(5, usage.KeyCredits, 300, 600)
	add(5, usage.KeyFree, 50, 0)
	add(5, usage.KeyOwn, 20, 0)
	add(5, "", 1, 0) // before credits
	add(1, usage.KeyFree, 70, 0)

	s := &service{db: gdb}
	for _, c := range []struct {
		user, tenant uint64
		cost, price  int64
		first        usage.Record
	}{
		{7, 5, 371, 600, usage.Record{CostMicros: 300, Currency: "USD"}},
		{8, 5, 21, 600, usage.Record{CostMicros: 600, Currency: usage.Credits}},
		{9, 1, 70, 0, usage.Record{CostMicros: 70, Currency: "USD"}},
	} {
		args := features.ServiceArgs{Ctx: t.Context(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: c.user, TenantID: c.tenant}}
		sum := s.Summary(usageservice.SummaryArgs{ServiceArgs: args, GroupBy: "conversation", Bucket: "day", Limit: 3})
		if sum.Totals.CostMicros != c.cost || sum.Totals.PriceMicros != c.price || len(sum.Rows) != 1 || sum.Rows[0].Totals != sum.Totals {
			t.Errorf("user %d is told %+v", c.user, sum)
		}
		recs := s.Records(usageservice.RecordsArgs{ServiceArgs: args}).Records
		if len(recs) == 0 {
			t.Fatalf("user %d sees no records", c.user)
		}
		if r := recs[len(recs)-1]; r.CostMicros != c.first.CostMicros || r.Currency != c.first.Currency {
			t.Errorf("user %d is shown %d %s", c.user, r.CostMicros, r.Currency)
		}
	}
}
