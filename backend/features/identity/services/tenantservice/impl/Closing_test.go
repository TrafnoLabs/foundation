package impl

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
)

func (s side) closeIt(user, tenant uint64) tenantservice.ClosePersonalResponse {
	return s.one.ClosePersonal(tenantservice.ClosePersonalArgs{ServiceArgs: s.as(user), TenantID: tenant})
}

func (s side) sweep() int {
	s.Helper()
	args := s.as(0)
	args.Principal = features.ServicePrincipal(server)
	resp := s.two.SweepPersonal(tenantservice.SweepPersonalArgs{ServiceArgs: args})
	s.want("the sweep", resp.Common, "")
	return resp.Closed
}

// copies is how many copies for people who left stand so in the tenant.
func (s side) copies(tenant uint64, state string) (out []identity.Export) {
	s.Helper()
	if err := s.db.Where("tenant_id = ? AND parting = ? AND state = ?", tenant, true, state).Order("user_id").Find(&out).Error; err != nil {
		s.Fatal(err)
	}
	return out
}

func (s side) made(tenant uint64) {
	s.db.Model(&identity.Export{}).Where("tenant_id = ? AND state = ?", tenant, identity.ExportWaiting).Updates(map[string]any{"state": identity.ExportReady, "ready_at": time.Now().UTC()})
}

// close closes a personal side with others in it, as if its days were over.
func (s side) close(user, tenant uint64) {
	s.Helper()
	s.pol.Changed()
	s.want("closing", s.closeIt(user, tenant).Common, "")
	s.db.Model(&identity.Tenant{}).Where("id = ?", tenant).Update("closes_at", time.Now().UTC())
	if s.sweep() != 0 {
		s.Fatal("it closed before what the others made was there")
	}
	s.made(tenant)
	if s.sweep() != 1 {
		s.Fatal("it did not close")
	}
}

func TestClosePersonal(t *testing.T) {
	t.Cleanup(func() { tenancy.Set(nil) })
	s := personalFixture(t)
	s.add(books, ben)
	s.add(books, cal)
	s.grant(cal, authz.RoleAdmin, "tenant:10")
	s.want("a business's", s.closeIt(ana, books).Common, "not_yours")
	s.want("ana's", s.make(ana, books).Common, "")
	s.want("ben", s.answer(ben, true), "")
	s.want("cal", s.answer(cal, true), "")
	s.want("by ben", s.closeIt(ben, books).Common, "not_yours")

	first := s.closeIt(ana, books)
	s.want("with two others in it", first.Common, "")
	if first.Closes == nil || time.Until(*first.Closes) < identity.CloseNotice-time.Minute || s.people(books) != 3 {
		t.Fatalf("closes %v with %d in it", first.Closes, s.people(books))
	}
	if again := s.closeIt(ana, books); again.Closes == nil || !again.Closes.Equal(*first.Closes) {
		t.Errorf("closing twice moved it to %v", again.Closes)
	}
	if m := s.mine(ben, books); m.Tenant.ClosesAt == nil {
		t.Error("ben does not see that it closes")
	}
	if s.sweep() != 0 || s.tenant(books).ID == 0 {
		t.Fatal("it closed before its day")
	}

	// Taken back
	keep := func(user uint64) features.ServiceResponse {
		return s.two.KeepPersonal(tenantservice.KeepPersonalArgs{ServiceArgs: s.as(user), TenantID: books}).Common
	}
	s.want("ben keeps it", keep(ben), "not_closing")
	s.want("ana keeps it", keep(ana), "")
	s.want("twice", keep(ana), "not_closing")
	if s.tenant(books).ClosesAt != nil {
		t.Fatal("it still closes")
	}

	// Handed over, it stays
	s.want("closing", s.closeIt(ana, books).Common, "")
	s.want("to ben", s.one.HandOver(tenantservice.HandOverArgs{ServiceArgs: s.as(ana), TenantID: books, UserID: ben}).Common, "")
	s.want("ben's yes", s.answer(ben, true), "")
	if b := s.tenant(books); b.PersonalOf != ben || b.ClosesAt != nil {
		t.Fatalf("handed over: %+v", b)
	}
	s.want("back to ana", s.one.HandOver(tenantservice.HandOverArgs{ServiceArgs: s.as(ben), TenantID: books, UserID: ana}).Common, "")
	s.want("ana's yes", s.answer(ana, true), "")

	// While it closes nobody comes in, and ben leaves with what he made
	s.want("closing", s.closeIt(ana, books).Common, "")
	s.want("ben leaves", s.one.Leave(tenantservice.LeaveArgs{ServiceArgs: s.as(ben), TenantID: books}).Common, "")
	s.want("asking", s.ask(ana, books, "dee"), "closes")
	s.want("asking by email", s.one.AskPersonal(tenantservice.AskPersonalArgs{ServiceArgs: s.as(ana), TenantID: books, Email: "eve@home.example"}).Common, "closes")
	if c := s.copies(books, identity.ExportWaiting); len(c) != 1 || c[0].UserID != ben || c[0].Title != "Books" || !c[0].Mine || len(c[0].ReadAs().Grants) == 0 {
		t.Fatalf("ben's copy: %+v", c)
	}
	s.made(books)

	// Its day comes: cal's is made first, with the roles cal had
	s.db.Model(&identity.Tenant{}).Where("id = ?", books).Update("closes_at", time.Now().UTC().Add(-time.Second))
	off := identity.Suspension{TenantID: books, Why: "a test", By: ana, At: time.Now().UTC()}
	s.db.Create(&off)
	if s.sweep() != 0 || len(s.copies(books, identity.ExportWaiting)) != 0 {
		t.Fatal("a suspended one is touched")
	}
	s.db.Delete(&off)
	if s.sweep() != 0 || s.sweep() != 0 {
		t.Fatal("it closed before cal's copy was there")
	}
	if c := s.copies(books, identity.ExportWaiting); len(c) != 1 || c[0].UserID != cal || len(c[0].ReadAs().Grants) != 2 {
		t.Fatalf("cal's copy: %+v", c)
	}
	s.made(books)
	if s.sweep() != 1 || s.tenant(books).ID != 0 || s.people(books) != 0 {
		t.Fatal("it is not closed")
	}
	if s.sweep() != 0 {
		t.Error("closed twice")
	}

	// Closed, theirs is still there; all of it comes back
	if !tenancy.Closed(books) {
		t.Fatal("this process has not heard")
	}
	identity.SetExportFile(func(context.Context, identity.Export) (io.ReadCloser, bool, error) {
		return io.NopCloser(bytes.NewReader([]byte("a zip"))), true, nil
	})
	got := s.one.Exports(tenantservice.ExportsArgs{ServiceArgs: s.as(cal)}).Exports
	if len(got) != 1 || got[0].Tenant != "Books" || time.Until(got[0].Until()) < identity.KeepParting-time.Minute {
		t.Fatalf("cal sees %+v", got)
	}
	open := func(user uint64) features.ServiceResponse {
		return s.one.OpenExport(tenantservice.OpenExportArgs{ServiceArgs: s.as(user), ID: got[0].ID}).Common
	}
	s.want("cal's", open(cal), "")
	s.want("ben opens cal's", open(ben), "export_not_found")
	s.want("ana opens cal's", open(ana), "export_not_found")
	s.want("bringing it back", s.one.Restore(tenantservice.RestoreArgs{ServiceArgs: s.as(ana), TenantID: books}).Common, "")
	if b := s.tenant(books); b.ClosesAt != nil || b.PersonalOf != ana || s.people(books) != 2 {
		t.Fatalf("it came back as %+v with %d in it", b, s.people(books))
	}

	// Taken out, cal gets it too; alone, ana closes it at once
	s.pol.Changed()
	s.db.Where("1 = 1").Delete(&identity.Export{})
	s.want("cal is taken out", s.one.RemoveMember(tenantservice.RemoveMemberArgs{ServiceArgs: s.as(ana), TenantID: books, UserID: cal}).Common, "")
	s.want("at once", s.closeIt(ana, books).Common, "parting")
	s.made(books)
	last := s.closeIt(ana, books)
	if s.want("once it is made", last.Common, ""); last.Closes != nil || s.tenant(books).ID != 0 {
		t.Fatalf("it is not closed: %+v", last)
	}
}

// What would lock its person out, or be charged for, is not closed.
func TestNotClosed(t *testing.T) {
	t.Cleanup(func() { tenancy.Set(nil) })
	s := personalFixture(t)
	s.add(books, ben)
	s.want("ana's", s.make(ana, books).Common, "")
	s.want("ben", s.answer(ben, true), "")
	s.want("closing", s.closeIt(ana, books).Common, "")
	s.db.Where("tenant_id = ? AND user_id = ?", server, ana).Delete(&identity.Membership{})
	s.db.Model(&identity.Tenant{}).Where("id = ?", books).Update("closes_at", time.Now().UTC())
	if s.sweep() != 0 || s.tenant(books).ClosesAt != nil || len(s.copies(books, identity.ExportWaiting)) != 0 {
		t.Fatalf("her only tenant: %+v", s.tenant(books))
	}
	s.want("her only one", s.closeIt(ana, books).Common, "only_tenant")

	// Nobody in a business gets a copy by leaving it
	s.want("ben leaves the server's", s.one.Leave(tenantservice.LeaveArgs{ServiceArgs: s.as(ben), TenantID: server}).Common, "")
	if c := s.copies(server, identity.ExportWaiting); len(c) != 0 {
		t.Errorf("a business's: %+v", c)
	}
}

// One nobody paid for in a long time is deleted by the server alone, once
// the others in it have what they made, and can be brought back
// (forge 79b-4).
func TestUnpaidPersonal(t *testing.T) {
	t.Cleanup(func() { tenancy.Set(nil) })
	s := personalFixture(t)
	s.add(books, ben)
	s.want("ana's", s.make(ana, books).Common, "")
	s.want("ben", s.answer(ben, true), "")
	s.pol.Changed()
	server := s.as(0)
	server.Principal = features.ServicePrincipal(features.RootTenantID)
	end := func(args features.ServiceArgs) features.ServiceResponse {
		return s.one.Delete(tenantservice.DeleteArgs{ServiceArgs: args, TenantID: books, Unpaid: true}).Common
	}
	if r := end(s.as(ana)); r.Code < 300 {
		t.Fatal("ana can say it is unpaid")
	}
	s.want("ben's copy is made first", end(server), "parting")
	s.want("and once only", end(server), "parting")
	if c := s.copies(books, identity.ExportWaiting); len(c) != 1 || c[0].UserID != ben || s.tenant(books).ID == 0 {
		t.Fatalf("ben's copy: %+v", c)
	}
	s.made(books)
	s.want("then it goes", end(server), "")
	if s.tenant(books).ID != 0 || !tenancy.Closed(books) {
		t.Fatal("it is not deleted")
	}
	s.want("bringing it back", s.one.Restore(tenantservice.RestoreArgs{ServiceArgs: s.as(ana), TenantID: books}).Common, "")
}
