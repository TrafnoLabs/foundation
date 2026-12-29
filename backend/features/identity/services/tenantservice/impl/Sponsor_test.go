package impl

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
)

// Whoever a business pays a seat for has a personal tenant of their own for
// nothing, is told so once, and nothing the business reads says so (forge
// 79b-2).
func TestSponsored(t *testing.T) {
	s := personalFixture(t)
	var mu sync.Mutex
	seats := map[uint64]identity.Seats{}
	set := func(tenant uint64, limited bool, total, paid int) {
		mu.Lock()
		seats[tenant] = identity.Seats{Limited: limited, Total: total, Paid: paid}
		mu.Unlock()
	}
	identity.SetSeats(func(_ *gorm.DB, tenant uint64) (identity.Seats, error) {
		mu.Lock()
		defer mu.Unlock()
		return seats[tenant], nil
	})
	t.Cleanup(func() { identity.SetSeats(nil) })
	s.add(shop, ben)

	sides := func(user uint64) tenantservice.MySidesResponse {
		t.Helper()
		m := s.one.MySides(tenantservice.MySidesArgs{ServiceArgs: s.as(user)})
		s.want("the caller's tenants", m.Common, "")
		return m
	}
	offered := func(what string, user uint64, sponsored, offer bool) {
		t.Helper()
		if m := sides(user); m.Sponsored != sponsored || m.Offer != offer || m.MayMake != (sponsored || user == tony) {
			t.Errorf("%s: %+v", what, m)
		}
		var u identity.User
		if err := s.db.First(&u, user).Error; err != nil {
			t.Fatal(err)
		}
		if got, err := identity.OfferPersonal(context.Background(), s.db, u); err != nil || got != offer {
			t.Errorf("%s: told %v %v", what, got, err)
		}
	}

	// Nobody pays; then a trial; then one seat of two people
	offered("nothing is paid", ben, false, false)
	s.want("one that nobody pays for", s.make(ben, 0).Common, "access_denied")
	set(shop, true, 5, 0)
	offered("a trial", ben, false, false)
	set(shop, true, 5, 1)
	offered("the first in has the paid seat", dee, true, true)
	offered("the second has none", ben, false, false)
	set(shop, true, 5, 2)
	offered("a seat for both", ben, true, true)

	// A guest has no seat, whoever pays
	if err := s.db.Create(&identity.Membership{TenantID: shop, UserID: cal, Kind: identity.KindGuest}).Error; err != nil {
		t.Fatal(err)
	}
	set(shop, true, 5, 5)
	offered("a guest", cal, false, false)

	// Said once
	s.want("not now", s.one.LaterPersonal(tenantservice.LaterPersonalArgs{ServiceArgs: s.as(ben)}).Common, "")
	offered("after not now", ben, true, false)

	// Made for nothing, and covered while either of two pays
	made := s.make(ben, 0)
	s.want("made", made.Common, "")
	if !made.Covered || made.Tenant.PersonalOf != ben {
		t.Fatalf("made: %+v", made)
	}
	covered := func(what string, tenant uint64, want bool) {
		t.Helper()
		if got, err := identity.PersonalCovered(s.db, tenant); err != nil || got != want {
			t.Errorf("%s: covered %v %v", what, got, err)
		}
	}
	covered("one pays", made.Tenant.ID, true)
	covered("a business's own", shop, false)
	s.add(books, ben)
	set(books, true, 2, 2)
	covered("two pay", made.Tenant.ID, true)
	set(shop, true, 0, 0)
	covered("one of two ended", made.Tenant.ID, true)
	set(books, true, 0, 0)
	covered("both ended", made.Tenant.ID, false)
	if s.tenant(made.Tenant.ID).ID == 0 {
		t.Error("the tenant went with what paid for it")
	}

	// A gift pays for nobody until a Super Administrator says so
	gift := func(user uint64, tenant uint64, on bool) string {
		return s.one.Sponsor(tenantservice.SponsorArgs{ServiceArgs: s.as(user), TenantID: tenant, On: on}).Common.ErrorCode
	}
	if c := gift(dee, shop, true); c != "access_denied" {
		t.Errorf("its Owner switches it on: %q", c)
	}
	if c := gift(tony, made.Tenant.ID, true); c != "not_a_business" {
		t.Errorf("a personal tenant sponsors: %q", c)
	}
	if c := gift(tony, shop, true); c != "" {
		t.Errorf("switching it on: %q", c)
	}
	covered("a gift", made.Tenant.ID, true)
	offered("a gift's guest", cal, false, false)
	if c := gift(tony, shop, false); c != "" {
		t.Errorf("switching it off: %q", c)
	}
	covered("a gift taken back", made.Tenant.ID, false)

	// What the business's Owner and Administrator read of it
	set(shop, true, 5, 5)
	s.db.Model(&identity.Tenant{}).Where("id = ?", made.Tenant.ID).Update("name", "Zanzibar side")
	s.add(shop, ana)
	s.grant(ana, authz.RoleAdmin, "tenant:11")
	for _, user := range []uint64{dee, ana} {
		args := s.as(user)
		args.Principal.TenantID = shop
		for what, resp := range map[string]any{
			"the tenants": s.one.List(tenantservice.ListArgs{ServiceArgs: args}),
			"the members": s.one.Members(tenantservice.MembersArgs{ServiceArgs: args, TenantID: shop}),
			"theirs":      s.one.MySides(tenantservice.MySidesArgs{ServiceArgs: args}),
			"the side":    s.one.Members(tenantservice.MembersArgs{ServiceArgs: args, TenantID: made.Tenant.ID}),
			"its copies":  s.one.Exports(tenantservice.ExportsArgs{ServiceArgs: args}),
			"the deleted": s.one.Removals(tenantservice.RemovalsArgs{ServiceArgs: args}),
		} {
			text, err := json.Marshal(resp)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(text), "Zanzibar") {
				t.Errorf("%d reads of it in %s: %s", user, what, text)
			}
		}
	}
	args := s.as(dee)
	args.Principal.TenantID = shop
	if m := s.one.Members(tenantservice.MembersArgs{ServiceArgs: args, TenantID: shop}); !m.Personal {
		t.Error("the business is not told that a seat includes one")
	}
}
