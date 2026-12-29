package identity

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
)

// A person's day is of the tenants they belong to, and says which of them
// would not let them in without a second step (forge 79c-1).
func TestDayTenants(t *testing.T) {
	s, _, u := testSessions(t)
	ctx := context.Background()
	since := time.Now().AddDate(0, 0, -NoticeDays()-1)
	kinds := map[string]string{"Works": KindMember, "Asks": KindMember, "Helped": KindHelper, "Closed": KindMember}
	for i, name := range []string{"Works", "Asks", "Helped", "Closed"} {
		tenant := Tenant{Model: db.Model{ID: uint64(50 + i)}, Name: name}
		if name == "Asks" {
			tenant.SecondFactor, tenant.SecondFactorSince = AsksMembers, &since
		}
		if err := s.DB.Create(&tenant).Error; err != nil {
			t.Fatal(err)
		}
		if err := s.DB.Create(&Membership{TenantID: tenant.ID, UserID: u.ID, Kind: kinds[name]}).Error; err != nil {
			t.Fatal(err)
		}
	}
	tenancy.Set([]tenancy.State{{Tenant: 53, Closed: true}})
	t.Cleanup(func() { tenancy.Set(nil) })

	got, err := DayTenants(ctx, s.DB, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range got {
		name := d.Name
		if d.Asks {
			name += " (asks)"
		}
		names = append(names, name)
	}
	if text := strings.Join(names, ", "); text != "Asks (asks), Works" {
		t.Errorf("the day is of %q", text)
	}

	// Somebody in no tenant has none, and before there are accounts the one
	// tenant there is has a day too (099-120)
	if got, err := DayTenants(ctx, s.DB, 999); err != nil || len(got) != 0 {
		t.Errorf("a stranger's tenants: %+v %v", got, err)
	}
	if err := s.DB.Where("1 = 1").Delete(&Membership{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Where("1 = 1").Delete(&User{}).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := DayTenants(ctx, s.DB, features.LocalUserID); err != nil || len(got) != 1 || got[0].ID != features.LocalTenantID {
		t.Errorf("without accounts: %+v %v", got, err)
	}
}
