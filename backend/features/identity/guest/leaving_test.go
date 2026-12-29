package guest_test

import (
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
)

// A guest deletes their account with a mailed code of its own, is signed
// out, and has it back within seven days by the code a sign-in mails (forge
// 88k-9a). Somebody who is a member too does it in the workbench.
func TestGuestLeaves(t *testing.T) {
	f := newFixture(t)
	if err := db.Migrate(f.deps.DB, append(authz.Models(), catalog.Models()...)...); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = identity.HearRemovals(t.Context(), f.deps.DB.Where("1 = 0")) })
	now := time.Now()
	f.deps.Now = func() time.Time { return now }
	in := f.signIn(1)
	access, refresh := cookie(in, guest.AccessCookie), cookie(in, guest.RefreshCookie)

	if a := f.post(0, guestHost, "leave/code", nil); a.status != 401 {
		t.Fatalf("without a session: %d %v", a.status, a.body)
	}
	if a := f.post(0, "axiom.example.test", "leave/code", nil, access); a.code() != "wrong_host" {
		t.Fatalf("on the workbench's host: %d %v", a.status, a.body)
	}
	// A sign-in code does not delete
	f.post(0, guestHost, "code", map[string]any{"email": "gil@example.test"})
	if a := f.post(0, guestHost, "leave", map[string]any{"code": f.mail.lastCode(t, 2)}, access); a.status != 400 {
		t.Fatalf("a sign-in code deleted the account: %d %v", a.status, a.body)
	}
	if a := f.post(0, guestHost, "leave/code", nil, access); a.status != 200 {
		t.Fatalf("the code: %d %v", a.status, a.body)
	}
	code := f.mail.lastCode(t, 3)
	member := identity.Membership{TenantID: 2, UserID: 5}
	f.deps.DB.Create(&member)
	if a := f.post(0, guestHost, "leave", map[string]any{"code": code}, access); a.status != 409 || a.code() != "member" {
		t.Fatalf("a member too: %d %v", a.status, a.body)
	}
	f.deps.DB.Delete(&member)
	a := f.post(1, guestHost, "leave", map[string]any{"code": code}, access)
	if a.status != 200 || a.body["until"] == nil {
		t.Fatalf("leave: %d %v", a.status, a.body)
	}
	if a := f.post(0, guestHost, "refresh", nil, refresh); a.status != 401 {
		t.Fatalf("still signed in: %d %v", a.status, a.body)
	}

	// Six days later
	now = now.Add(6 * 24 * time.Hour)
	f.post(0, guestHost, "code", map[string]any{"email": "gil@example.test"})
	back := f.post(1, guestHost, "verify", map[string]any{"email": "gil@example.test", "code": f.mail.lastCode(t, 4)})
	if back.status != 200 || back.body["broughtBack"] != true || cookie(back, guest.AccessCookie) == nil {
		t.Fatalf("coming back: %d %v", back.status, back.body)
	}
	if v := f.signIn(5); v.body["broughtBack"] != nil {
		t.Errorf("an ordinary sign-in says it brought the account back: %v", v.body)
	}

	now = now.Add(2 * time.Hour) // past the limit on codes
	// Gone again, and too late: no code is sent
	access = cookie(f.signIn(6), guest.AccessCookie)
	f.post(0, guestHost, "leave/code", nil, access)
	if a := f.post(0, guestHost, "leave", map[string]any{"code": f.mail.lastCode(t, 7)}, access); a.status != 200 {
		t.Fatalf("leaving again: %d %v", a.status, a.body)
	}
	if err := f.deps.DB.Model(&identity.Removal{}).Where("subject = 5").Update("state", identity.RemovalRunning).Error; err != nil {
		t.Fatal(err)
	}
	f.post(0, guestHost, "code", map[string]any{"email": "gil@example.test"})
	time.Sleep(300 * time.Millisecond)
	if n := f.mail.count(); n != 7 {
		t.Errorf("a removed account was mailed a code: %d", n)
	}
}
