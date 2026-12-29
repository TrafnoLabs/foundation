package impl

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
)

// Who may ask for a copy, how often, and who gets it (forge 88k-11).
func TestExports(t *testing.T) {
	s := personalFixture(t)
	t.Cleanup(func() { tenancy.Set(nil) })
	s.add(books, ben)
	s.grant(cal, authz.RoleEditor, "tenant:10") // a role, but not in it
	now := time.Now().UTC()
	session := map[uint64]string{ana: "ana's", ben: "ben's", cal: "cal's"}
	for u, token := range session {
		if err := s.db.Create(&identity.RefreshToken{Hash: identity.HashToken(token), Family: u, UserID: u, TenantID: server, ExpiresAt: now.Add(time.Hour), ConfirmedAt: &now}).Error; err != nil {
			t.Fatal(err)
		}
	}
	ask := func(user, tenant uint64, mine bool) tenantservice.ExportResponse {
		return s.one.Export(tenantservice.ExportArgs{ServiceArgs: s.as(user), TenantID: tenant, Mine: mine, Session: session[user]})
	}
	list := func(user uint64) []tenantservice.Export {
		return s.two.Exports(tenantservice.ExportsArgs{ServiceArgs: s.as(user)}).Exports
	}
	open := func(user, id uint64) tenantservice.OpenExportResponse {
		return s.two.OpenExport(tenantservice.OpenExportArgs{ServiceArgs: s.as(user), ID: id})
	}
	set := func(id uint64, state string, ready time.Time) {
		if err := s.db.Model(&identity.Export{}).Where("id = ?", id).Updates(map[string]any{"state": state, "ready_at": ready, "size": 5}).Error; err != nil {
			t.Fatal(err)
		}
	}
	identity.SetExportFile(func(context.Context, identity.Export) (io.ReadCloser, bool, error) {
		return io.NopCloser(bytes.NewReader([]byte("a zip"))), true, nil
	})

	s.want("somebody who is not in it", ask(cal, books, true).Common, "tenant_not_found")
	s.want("everything, not the Owner", ask(ben, books, false).Common, "not_owner")
	if err := s.db.Model(&identity.RefreshToken{}).Where("user_id = ?", ben).Update("confirmed_at", nil).Error; err != nil {
		t.Fatal(err)
	}
	s.want("not confirmed", ask(ben, books, true).Common, "confirm_needed")
	if err := s.db.Model(&identity.RefreshToken{}).Where("1 = 1").Update("confirmed_at", now).Error; err != nil {
		t.Fatal(err)
	}
	mine := ask(ben, books, true)
	s.want("what he made", mine.Common, "")
	s.want("while one is made", ask(ben, books, true).Common, "export_running")
	s.want("not ready yet", open(ben, mine.Export.ID).Common, "export_not_found")
	set(mine.Export.ID, identity.ExportReady, now)
	if got := list(ben); len(got) != 1 || got[0].Tenant != "Books" || got[0].State != identity.ExportReady || len(list(ana)) != 0 {
		t.Fatalf("%+v %+v", got, list(ana))
	}
	s.want("ready", open(ben, mine.Export.ID).Common, "")
	s.want("somebody else's, also for the Owner", open(ana, mine.Export.ID).Common, "export_not_found")

	all := ask(ana, books, false)
	s.want("everything", all.Common, "")
	set(all.Export.ID, identity.ExportReady, now)
	s.want("everything twice a day", ask(ana, books, false).Common, "export_too_soon")
	s.want("the Owner's", open(ana, all.Export.ID).Common, "")
	for range identity.MaxExports - 1 {
		e := ask(ana, books, true)
		s.want("what she made", e.Common, "")
		set(e.Export.ID, identity.ExportReady, now)
	}
	s.want("too many", ask(ana, books, true).Common, "export_too_soon")

	// What he made is his also once he left; everything is the Owner's alone
	s.want("leaving", s.one.Leave(tenantservice.LeaveArgs{ServiceArgs: s.as(ben), TenantID: books}).Common, "")
	s.want("his, after leaving", open(ben, mine.Export.ID).Common, "")
	if err := s.db.Model(&identity.Export{}).Where("id = ?", all.Export.ID).Update("user_id", ben).Error; err != nil {
		t.Fatal(err)
	}
	s.want("everything, no longer the Owner's", open(ben, all.Export.ID).Common, "not_owner")

	set(mine.Export.ID, identity.ExportReady, now.Add(-identity.KeepExport-time.Hour))
	s.want("after 7 days", open(ben, mine.Export.ID).Common, "export_not_found")
	set(mine.Export.ID, identity.ExportReady, now)
	tenancy.Set([]tenancy.State{{Tenant: books, Closed: true}})
	s.want("the tenant is deleted", open(ben, mine.Export.ID).Common, "export_not_found")
	if got := list(ben); len(got) != 0 {
		t.Fatalf("a deleted tenant's are listed: %+v", got)
	}
}
