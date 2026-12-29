package impl

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
)

// A tenant in its trial takes so many members and guests, by whichever way
// they come (forge 88k-5b); who is there stays, and paying lifts it.
func TestTrialPeople(t *testing.T) {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, identity.Models()...); err != nil {
		t.Fatal(err)
	}
	rows := []any{&identity.Tenant{Model: db.Model{ID: 10}, Name: "Trial"}, &identity.Tenant{Model: db.Model{ID: 11}, Name: "Paying"}}
	for i := uint64(1); i <= 5; i++ {
		rows = append(rows, &identity.User{Model: db.Model{ID: i}, Username: fmt.Sprint("u", i), Email: fmt.Sprintf("u%d@example.com", i), PasswordHash: "x"})
	}
	rows = append(rows, &identity.Membership{TenantID: 10, UserID: 1}, &identity.Membership{TenantID: 11, UserID: 1})
	for _, row := range rows {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	trial.Set(map[uint64]trial.Limits{10: {Members: 3, Guests: 2}})
	t.Cleanup(func() { trial.Set(nil) })
	s := newService(WithDB(gdb))
	args := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 1, TenantID: 10}}
	member := func(tenant, user uint64) *features.ServiceResponse {
		r := s.AddMember(tenantservice.AddMemberArgs{ServiceArgs: args, TenantID: tenant, UserID: user})
		return &r.Common
	}
	guest := func(email string, space bool) *features.ServiceResponse {
		r := s.AddGuest(tenantservice.AddGuestArgs{ServiceArgs: args, TenantID: 10, Email: email, Space: space})
		return &r.Common
	}
	for _, u := range []uint64{2, 3, 3} {
		if c := member(10, u); c.Code != 200 {
			t.Fatalf("member %d: %+v", u, c)
		}
	}
	if c := member(10, 4); c.Code != 409 || c.ErrorCode != "trial_members" || !strings.Contains(c.Message, "3 members") || !strings.Contains(c.Message, "Start now") {
		t.Fatalf("a fourth: %+v", c)
	}
	for _, e := range []string{"a@x.org", "b@x.org", "a@x.org"} {
		if c := guest(e, e == "b@x.org"); c.Code != 200 {
			t.Fatalf("guest %s: %+v", e, c)
		}
	}
	for _, space := range []bool{false, true} {
		if c := guest("c@x.org", space); c.Code != 409 || c.ErrorCode != "trial_guests" {
			t.Fatalf("a third guest: %+v", c)
		}
	}
	if err := gdb.Create(&identity.Membership{TenantID: 10, UserID: 4}).Error; err == nil {
		t.Error("a membership made another way is let through")
	}
	trial.Set(nil)
	if c := member(10, 4); c.Code != 200 {
		t.Fatalf("once it paid: %+v", c)
	}
	if c := guest("c@x.org", false); c.Code != 200 {
		t.Fatalf("a guest once it paid: %+v", c)
	}
}
