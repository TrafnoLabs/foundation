package impl

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
)

// A deleted personal tenant is its person's alone (forge 88k-10): only they
// bring it back, with whoever agreed to be in it, and not beside another
// personal one. Whoever runs the server learns that one waits, not whose,
// and may have its data removed only once its time is over.
func TestDeletePersonal(t *testing.T) {
	t.Cleanup(func() { tenancy.Set(nil) })
	s := personalFixture(t)
	s.add(books, ben)
	s.want("asking ben", s.make(ana, books).Common, "")
	s.want("ben says yes", s.answer(ben, true), "")
	if !s.tenant(books).Personal() {
		t.Fatal("it is not personal")
	}
	s.want("asking cal in", s.ask(ana, books, "cal"), "")

	s.want("deleting it over ben's head", s.one.Delete(tenantservice.DeleteArgs{ServiceArgs: s.as(ana), TenantID: books}).Common, "personal_people")
	s.close(ana, books)
	var asks int64
	s.db.Model(&identity.PersonalAsk{}).Where("tenant_id = ?", books).Count(&asks)
	if asks != 0 || s.people(books) != 0 {
		t.Fatalf("%d questions and %d people are left", asks, s.people(books))
	}
	list := func(user uint64) []tenantservice.Removal {
		return s.two.Removals(tenantservice.RemovalsArgs{ServiceArgs: s.as(user)}).Removals
	}
	if r := list(ana); len(r) != 1 || r[0].Name != "Books" || !r[0].CanRestore || !r[0].CanRemove || r[0].People != 2 {
		t.Fatalf("its person sees %+v", r)
	}
	if r := list(tony); len(r) != 1 || r[0].Name != "" || r[0].AskedBy != 0 || r[0].People != -1 || r[0].CanRestore || r[0].CanRemove || !r[0].Personal || r[0].Own {
		t.Fatalf("whoever runs the server sees %+v", r)
	}
	if own, err := authz.AllOwnTenants(context.Background()); err != nil || !slices.Contains(own, books) {
		t.Fatalf("its logs are open to staff once it is deleted: %v %v", own, err)
	}
	if r := list(ben); len(r) != 0 {
		t.Fatalf("somebody else in it sees %+v", r)
	}
	restore := func(user uint64) tenantservice.RestoreResponse {
		return s.two.Restore(tenantservice.RestoreArgs{ServiceArgs: s.as(user), TenantID: books})
	}
	now := func(user uint64) tenantservice.RemoveNowResponse {
		return s.two.RemoveNow(tenantservice.RemoveNowArgs{ServiceArgs: s.as(user), TenantID: books})
	}
	s.want("somebody else brings it back", restore(tony).Common, "personal_tenant")
	s.want("somebody else removes it early", now(tony).Common, "personal_tenant")

	other := identity.Tenant{Name: "Garden", Kind: identity.TenantPersonal, PersonalOf: ana}
	if err := s.db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	s.want("bringing back a second", restore(ana).Common, "has_one")
	if len(list(ana)) != 1 || s.tenant(books).ID != 0 {
		t.Fatal("refusing to bring it back changed something")
	}
	s.db.Delete(&other)
	s.want("bringing it back", restore(ana).Common, "")
	if got := s.tenant(books); !got.Personal() || got.PersonalOf != ana || s.people(books) != 2 {
		t.Fatalf("it came back as %+v with %d people", got, s.people(books))
	}

	s.pol.Changed()
	s.close(ana, books)
	s.want("removing it while ben fetches his", now(ana).Common, "parting")
	s.db.Model(&identity.Export{}).Where("tenant_id = ?", books).Update("ready_at", time.Now().Add(-identity.KeepParting))
	s.db.Model(&identity.Removal{}).Where("subject = ?", books).Update("remove_at", time.Now().Add(-time.Hour))
	s.want("removing it after its time, once confirmed", now(tony).Common, "confirm_needed")
}
