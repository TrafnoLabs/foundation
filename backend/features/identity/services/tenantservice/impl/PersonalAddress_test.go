package impl

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
)

// Nobody has or enters a personal tenant without an address of their own,
// by which they are told of it and get back in.
func TestNeedsAddress(t *testing.T) {
	s := personalFixture(t)
	none := func(user uint64) {
		t.Helper()
		if err := s.db.Where("user_id = ?", user).Delete(&identity.PrivateAddress{}).Error; err != nil {
			t.Fatal(err)
		}
	}
	give := func(user uint64) {
		t.Helper()
		if err := s.db.Create(&identity.PrivateAddress{UserID: user, Address: "back@home.example"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	none(ana)
	s.want("making one", s.make(ana, books).Common, "needs_address")
	s.want("a new one", s.make(tony, 0).Common, "")
	if s.tenant(books).Personal() {
		t.Fatal("it is personal")
	}
	give(ana)
	s.add(books, ben)
	s.want("asking ben", s.make(ana, books).Common, "")
	none(ben)
	s.want("ben's yes to turning it", s.answer(ben, true), "needs_address")
	give(ben)
	s.want("now", s.answer(ben, true), "")
	if !s.tenant(books).Personal() {
		t.Fatal("it is not personal")
	}
	none(cal)
	s.want("asking cal", s.ask(ana, books, "cal"), "")
	s.want("cal's yes", s.answer(cal, true), "needs_address")
	s.want("a no needs none", s.answer(cal, false), "")
	none(ben)
	s.want("handing it to ben", s.one.HandOver(tenantservice.HandOverArgs{ServiceArgs: s.as(ana), TenantID: books, UserID: ben}).Common, "")
	s.want("ben's yes to it", s.answer(ben, true), "needs_address")
	if s.tenant(books).PersonalOf != ana {
		t.Error("ben has it")
	}
}
