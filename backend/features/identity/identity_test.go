package identity

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/db"
	"gorm.io/gorm"
)

func TestPassword(t *testing.T) {
	hash, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword(hash, "correct horse") {
		t.Error("the right password does not verify")
	}
	if VerifyPassword(hash, "correct horse ") || VerifyPassword("not a hash", "correct horse") {
		t.Error("a wrong password or hash verifies")
	}
}

func TestTokens(t *testing.T) {
	s := NewSigner([]byte("0123456789abcdef0123456789abcdef"))
	now := time.Now()
	s.now = func() time.Time { return now }
	token, _, err := s.Issue(User{Model: db.Model{ID: 7}}, 3)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Verify(token)
	if err != nil {
		t.Fatal(err)
	}
	if want := (features.Principal{Kind: features.PrincipalUser, UserID: 7, TenantID: 3, Since: now.UnixMilli()}); p != want {
		t.Errorf("principal = %+v, want %+v", p, want)
	}
	if _, err := NewSigner([]byte("another key, another key, abcdef")).Verify(token); err == nil || errors.Is(err, ErrExpired) {
		t.Errorf("a token signed with another key: %v", err)
	}
	s.now = func() time.Time { return now.Add(AccessLifetime + time.Minute) }
	if _, err := s.Verify(token); !errors.Is(err, ErrExpired) {
		t.Errorf("an expired token: %v, want ErrExpired", err)
	}
}

func testSessions(t *testing.T) (Sessions, *time.Time, User) {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, Models()...); err != nil {
		t.Fatal(err)
	}
	u := User{Model: db.Model{ID: 1}, Username: "ada", PasswordHash: "x"}
	if err := gdb.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	for _, tenant := range []uint64{1, 2} {
		if err := gdb.Create(&Membership{TenantID: tenant, UserID: 1}).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	return Sessions{DB: gdb, Signer: NewSigner([]byte("0123456789abcdef0123456789abcdef")), Now: func() time.Time { return now }}, &now, u
}

func TestRotate(t *testing.T) {
	ctx := context.Background()
	s, now, u := testSessions(t)
	first, err := s.Continue(ctx, u, 2)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Rotate(ctx, first.Refresh)
	if err != nil || second.Refresh == "" || second.TenantID != 2 {
		t.Fatalf("rotate: %+v, %v", second, err)
	}

	// Another tab refreshing at once with the old token gets an access token only
	again, err := s.Rotate(ctx, first.Refresh)
	if err != nil || again.Access == "" || again.Refresh != "" {
		t.Fatalf("within the grace: %+v, %v", again, err)
	}

	// After the grace, the old token is taken as stolen and the family dies
	*now = now.Add(RefreshGrace + time.Second)
	if _, err := s.Rotate(ctx, first.Refresh); !errors.Is(err, ErrReused) {
		t.Fatalf("reuse: %v, want ErrReused", err)
	}
	if _, err := s.Rotate(ctx, second.Refresh); !errors.Is(err, ErrBadRefresh) {
		t.Errorf("the family's live token after reuse: %v, want ErrBadRefresh", err)
	}
}

func TestEndAndMembership(t *testing.T) {
	ctx := context.Background()
	s, now, u := testSessions(t)
	a, _ := s.Continue(ctx, u, 1)
	b, _ := s.Rotate(ctx, a.Refresh)
	if err := s.End(ctx, b.Refresh); err != nil {
		t.Fatal(err)
	}
	// Signed out: not even the grace gives a token
	if _, err := s.Rotate(ctx, a.Refresh); err == nil {
		t.Error("a token of an ended session refreshes")
	}
	if _, err := s.Rotate(ctx, b.Refresh); err == nil {
		t.Error("an ended session refreshes")
	}

	// Leaving the tenant ends refreshing there
	c, _ := s.Continue(ctx, u, 2)
	if err := s.DB.Where("tenant_id = 2").Delete(&Membership{}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.Rotate(ctx, c.Refresh); !errors.Is(err, ErrBadRefresh) {
		t.Errorf("after leaving the tenant: %v", err)
	}

	// Expired
	d, _ := s.Continue(ctx, u, 1)
	*now = now.Add(RefreshLifetime + time.Hour)
	if _, err := s.Rotate(ctx, d.Refresh); !errors.Is(err, ErrBadRefresh) {
		t.Errorf("an expired token: %v", err)
	}
}

func TestTenantFor(t *testing.T) {
	s, _, u := testSessions(t)
	cases := []struct {
		want, last, got uint64
	}{{2, 0, 2}, {0, 2, 2}, {9, 0, 1}, {0, 0, 1}}
	for _, c := range cases {
		u.LastTenantID = c.last
		got, ok, err := TenantFor(s.DB, u, c.want)
		if err != nil || !ok || got != c.got {
			t.Errorf("TenantFor(want %d, last %d) = %d, %v, %v; want %d", c.want, c.last, got, ok, err, c.got)
		}
	}
	_, ok, _ := TenantFor(s.DB.Session(&gorm.Session{}), User{Model: db.Model{ID: 99}}, 0)
	if ok {
		t.Error("a user in no tenant has one")
	}
}

// A guest membership (forge 26j-4a) is never where a session starts or
// refreshes, even for a member elsewhere, and GuestFinder names it.
func TestGuestMemberships(t *testing.T) {
	ctx := context.Background()
	s, _, u := testSessions(t)
	if err := s.DB.Create(&Membership{TenantID: 3, UserID: 1, Kind: KindGuest}).Error; err != nil {
		t.Fatal(err)
	}
	u.LastTenantID = 3
	if got, ok, err := TenantFor(s.DB, u, 3); err != nil || !ok || got != 1 {
		t.Errorf("TenantFor(want the guest tenant) = %d, %v, %v", got, ok, err)
	}
	only := User{Model: db.Model{ID: 2}, Username: "gil@example.com", PasswordHash: "!guest"}
	if err := s.DB.Create(&only).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Create(&Membership{TenantID: 1, UserID: 2, Kind: KindGuest}).Error; err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := TenantFor(s.DB.Session(&gorm.Session{}), only, 1); ok {
		t.Error("a guest alone has a tenant to sign in to")
	}
	if VerifyPassword(only.PasswordHash, "") || VerifyPassword(only.PasswordHash, "!guest") {
		t.Error("a guest's password verifies")
	}
	// A session made by hand in the guest tenant does not refresh
	sess, err := s.Continue(ctx, u, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Rotate(ctx, sess.Refresh); err == nil {
		t.Error("a session in a guest tenant refreshed")
	}
	find := GuestFinder(s.DB)
	for _, c := range []struct {
		tenant, user uint64
		want         bool
	}{{3, 1, true}, {1, 1, false}, {1, 2, true}, {2, 2, false}} {
		if got, err := find(ctx, nil, c.tenant, c.user); err != nil || got != c.want {
			t.Errorf("guest of %d: user %d = %v, %v", c.tenant, c.user, got, err)
		}
	}
}

// Only a user whose account is switched off is disabled, and one nobody
// made (a single-user server's) is not (forge 77a-2).
func TestAccessEnded(t *testing.T) {
	s, _, u := testSessions(t)
	ctx := context.Background()
	var m Membership
	if err := s.DB.First(&m, "user_id = ?", u.ID).Error; err != nil {
		t.Fatal(err)
	}
	ended := func(tenant, user uint64) string {
		return AccessEnded(ctx, s.DB, features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: tenant})
	}
	if ended(m.TenantID, u.ID) != "" || ended(0, u.ID) != "" || ended(1, 99) != "" || AccessEnded(ctx, nil, features.Principal{UserID: u.ID, TenantID: 1}) != "" {
		t.Error("nobody's access has ended yet")
	}
	if got := ended(777, u.ID); got != "this account is no longer in this tenant" {
		t.Errorf("in a tenant it is not in: %q", got)
	}
	if err := s.DB.Model(&m).Update("kind", KindGuest).Error; err != nil {
		t.Fatal(err)
	}
	if ended(m.TenantID, u.ID) == "" {
		t.Error("a guest keeps a member's session")
	}
	if err := s.DB.Model(&u).Update("disabled", true).Error; err != nil {
		t.Fatal(err)
	}
	if got := ended(0, u.ID); got != "this account is switched off" {
		t.Errorf("switched off: %q", got)
	}
}
