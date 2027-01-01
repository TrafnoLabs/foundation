package identity

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/db"
	"gorm.io/gorm"
)

const (
	testClient   = "https://claude.example/client"
	testBack     = "https://claude.example/callback"
	testResource = "https://axiom.example/mcp"
	testVerifier = "a-verifier-of-at-least-forty-three-characters"
)

func testPrograms(t *testing.T) (Programs, Sessions, *time.Time) {
	s, now, _ := testSessions(t)
	return Programs{DB: s.DB, Signer: s.Signer, Now: s.Now}, s, now
}

func approve(t *testing.T, p Programs, tenant uint64) string {
	t.Helper()
	sum := sha256.Sum256([]byte(testVerifier))
	code, err := p.Approve(context.Background(), ProgramGrant{UserID: 1, TenantID: tenant, Client: testClient, Name: "Claude", Resource: testResource,
		Challenge: base64.RawURLEncoding.EncodeToString(sum[:]), RedirectURI: testBack})
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func connect(t *testing.T, p Programs, tenant uint64) ProgramTokens {
	t.Helper()
	got, err := p.Exchange(context.Background(), testClient, approve(t, p, tenant), testVerifier, testBack, testResource)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestProgramCode(t *testing.T) {
	ctx := context.Background()
	p, _, now := testPrograms(t)
	for name, try := range map[string]func(code string) error{
		"another program": func(c string) error {
			_, err := p.Exchange(ctx, "https://other.example", c, testVerifier, testBack, "")
			return err
		},
		"a wrong verifier": func(c string) error {
			_, err := p.Exchange(ctx, testClient, c, "guess", testBack, "")
			return err
		},
		"another address back": func(c string) error {
			_, err := p.Exchange(ctx, testClient, c, testVerifier, testBack+"/x", "")
			return err
		},
		"another resource": func(c string) error {
			_, err := p.Exchange(ctx, testClient, c, testVerifier, testBack, "https://axiom.example/other")
			return err
		},
	} {
		code := approve(t, p, 1)
		if err := try(code); !errors.Is(err, ErrBadGrant) {
			t.Errorf("%s: %v", name, err)
		}
		// Somebody else's try does not spend the code
		if _, err := p.Exchange(ctx, testClient, code, testVerifier, testBack, ""); err != nil {
			t.Errorf("after %s: %v", name, err)
		}
	}
	late := approve(t, p, 1)
	*now = now.Add(ProgramCodeLifetime + time.Second)
	if _, err := p.Exchange(ctx, testClient, late, testVerifier, testBack, ""); !errors.Is(err, ErrBadGrant) {
		t.Errorf("a late code: %v", err)
	}

	// A code used twice ends the connection
	code := approve(t, p, 1)
	got, err := p.Exchange(ctx, testClient, code, testVerifier, testBack, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Exchange(ctx, testClient, code, testVerifier, testBack, ""); !errors.Is(err, ErrBadGrant) {
		t.Errorf("a used code: %v", err)
	}
	if _, _, err := p.Verify(ctx, got.Access, testResource); !errors.Is(err, ErrBadGrant) {
		t.Errorf("its token afterwards: %v", err)
	}
}

func TestProgramTokens(t *testing.T) {
	ctx := context.Background()
	p, s, now := testPrograms(t)
	got := connect(t, p, 2)
	row, _, err := p.Verify(ctx, got.Access, testResource)
	if err != nil || row.UserID != 1 || row.TenantID != 2 {
		t.Fatalf("verify: %+v, %v", row, err)
	}
	if _, _, err := p.Verify(ctx, got.Access, "https://axiom.example/other"); !errors.Is(err, ErrBadGrant) {
		t.Errorf("at another address: %v", err)
	}
	// The two kinds of token are never taken for each other
	if _, err := s.Signer.Verify(got.Access); err == nil {
		t.Error("a program's token opens a session")
	}
	member, _, err := s.Signer.Issue(User{Model: got.Program.Model}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Verify(ctx, member, testResource); !errors.Is(err, ErrBadGrant) {
		t.Errorf("a session's token as a program's: %v", err)
	}

	next, err := p.Refresh(ctx, testClient, got.Refresh, testResource)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Refresh(ctx, testClient, got.Refresh, ""); err != nil {
		t.Errorf("again within the grace, the answer having been lost: %v", err)
	}
	if _, err := p.Refresh(ctx, "https://other.example", next.Refresh, ""); !errors.Is(err, ErrBadGrant) {
		t.Errorf("another program's refresh: %v", err)
	}
	*now = now.Add(programGrace + time.Second)
	if _, err := p.Refresh(ctx, testClient, got.Refresh, ""); !errors.Is(err, ErrBadGrant) {
		t.Errorf("a stolen token: %v", err)
	}
	if _, err := p.Refresh(ctx, testClient, next.Refresh, ""); !errors.Is(err, ErrBadGrant) {
		t.Errorf("the connection after one: %v", err)
	}
	if list, err := p.List(ctx, 1); err != nil || len(list) != 0 {
		t.Errorf("listed: %v, %v", list, err)
	}

	*now = now.Add(time.Hour)
	other := connect(t, p, 1)
	*now = now.Add(AccessLifetime + time.Second)
	if _, _, err := p.Verify(ctx, other.Access, testResource); !errors.Is(err, ErrBadGrant) {
		t.Errorf("an old access token: %v", err)
	}
	*now = now.Add(RefreshLifetime)
	if _, err := p.Refresh(ctx, testClient, other.Refresh, ""); !errors.Is(err, ErrBadGrant) {
		t.Errorf("an old refresh token: %v", err)
	}
}

// What ends a person's sessions ends the programs that work as them, at
// once.
func TestProgramsEnd(t *testing.T) {
	ctx := context.Background()
	p, s, _ := testPrograms(t)
	works := func(got ProgramTokens) bool {
		_, _, err := p.Verify(ctx, got.Access, testResource)
		if err != nil && !errors.Is(err, ErrBadGrant) {
			t.Fatal(err)
		}
		return err == nil
	}
	revoke := func(tenant uint64) {
		t.Helper()
		if err := s.DB.Transaction(func(tx *gorm.DB) error { return s.RevokeUser(tx, 1, tenant) }); err != nil {
			t.Fatal(err)
		}
	}
	one, two := connect(t, p, 1), connect(t, p, 2)
	if done, err := p.Disconnect(ctx, 9, one.Program.ID); done || err != nil || !works(one) {
		t.Fatalf("somebody else disconnected it: %v, %v", done, err)
	}
	revoke(2)
	if !works(one) || works(two) {
		t.Error("leaving tenant 2 should end the program there alone")
	}
	revoke(0)
	if works(one) {
		t.Error("a new password should end every program")
	}

	three := connect(t, p, 1)
	if err := p.DisconnectToken(ctx, "https://other.example", three.Refresh); err != nil || !works(three) {
		t.Errorf("another program ended it: %v", err)
	}
	if err := p.DisconnectToken(ctx, testClient, three.Refresh); err != nil || works(three) {
		t.Errorf("its program could not end it: %v", err)
	}

	four := connect(t, p, 1)
	if err := s.DB.Where("tenant_id = 1 AND user_id = 1").Delete(&Membership{}).Error; err != nil {
		t.Fatal(err)
	}
	if works(four) {
		t.Error("it works where its person is no member")
	}
	five := connect(t, p, 2)
	if err := s.DB.Model(&User{}).Where("id = 1").Update("disabled", true).Error; err != nil {
		t.Fatal(err)
	}
	if works(five) {
		t.Error("it works for a disabled account")
	}
}

func TestProgramsNeverInRoot(t *testing.T) {
	ctx := context.Background()
	p, s, _ := testPrograms(t)
	if err := s.DB.Create(&Membership{TenantID: features.RootTenantID, UserID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint64{1, 2, features.RootTenantID} {
		if err := s.DB.Save(&Tenant{ID: id, Name: "T"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Approve(ctx, ProgramGrant{UserID: 1, TenantID: features.RootTenantID}); !errors.Is(err, ErrTenantNotForPrograms) {
		t.Errorf("approved: %v", err)
	}
	got := connect(t, p, 1)
	if _, err := p.Access(ctx, got.Program, features.RootTenantID); !errors.Is(err, ErrTenantNotForPrograms) {
		t.Errorf("moved there: %v", err)
	}
	if list, err := p.Tenants(ctx, 1); err != nil || len(list) != 2 {
		t.Errorf("offered: %v, %v", list, err)
	}
	if token, err := p.Access(ctx, got.Program, 2); err != nil || token == "" {
		t.Errorf("their other tenant: %v", err)
	}
}

// A program enters no tenant that its person may not for want of a second
// step, and the first method ends those connected with the password alone
// (forge 88l).
func TestProgramsAndSecondStep(t *testing.T) {
	ctx := context.Background()
	p, s, now := testPrograms(t)
	since := now.Add(-time.Hour)
	if err := s.DB.Create(&[]Tenant{{ID: 1, Name: "Home"}, {ID: 2, Name: "Bank", SecondFactor: AsksMembers, SecondFactorSince: &since}}).Error; err != nil {
		t.Fatal(err)
	}
	home, bank := connect(t, p, 1), connect(t, p, 2)
	*now = since.AddDate(0, 0, NoticeDays()).Add(-time.Minute)
	bank, err := p.Refresh(ctx, testClient, bank.Refresh, "")
	if err != nil {
		t.Fatalf("during the notice: %v", err)
	}
	*now = now.Add(2 * time.Minute)
	if _, _, err := p.Verify(ctx, bank.Access, testResource); !errors.Is(err, ErrBadGrant) {
		t.Errorf("after the notice: %v", err)
	}
	if _, err := p.Refresh(ctx, testClient, bank.Refresh, ""); !errors.Is(err, ErrBadGrant) {
		t.Errorf("refreshed after the notice: %v", err)
	}
	if _, err := p.Access(ctx, home.Program, 2); !errors.Is(err, ErrTenantAsksProgram) {
		t.Errorf("moved there from the other tenant: %v", err)
	}
	if _, err := p.Approve(ctx, ProgramGrant{UserID: 1, TenantID: 2}); !errors.Is(err, ErrTenantAsksProgram) {
		t.Errorf("approved: %v", err)
	}
	home, err = p.Refresh(ctx, testClient, home.Refresh, "")
	if err != nil {
		t.Fatalf("the tenant that asks for nothing: %v", err)
	}

	// The first method, as identityservice puts it in use
	before := now.UnixMilli()
	*now = now.Add(time.Second)
	if err := s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&Factor{UserID: 1, Kind: FactorApp, ConfirmedAt: now}).Error; err != nil {
			return err
		}
		return s.In(tx).SignOutEverywhere(tx, 1)
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Verify(ctx, home.Access, testResource); !errors.Is(err, ErrBadGrant) {
		t.Errorf("a program connected with the password alone: %v", err)
	}
	if _, err := p.Approve(ctx, ProgramGrant{UserID: 1, TenantID: 1, Since: before}); !errors.Is(err, ErrTenantNotForPrograms) {
		t.Errorf("approved by a session that had ended: %v", err)
	}
	if _, err := p.Approve(ctx, ProgramGrant{UserID: 1, TenantID: 1, Since: now.UnixMilli()}); err != nil {
		t.Errorf("approved by the session begun then: %v", err)
	}
	if _, _, err := p.Verify(ctx, connect(t, p, 2).Access, testResource); err != nil {
		t.Errorf("the tenant that asks, once they have it: %v", err)
	}
}

// What the server works with for a connection is held to the tenant unless
// the person said otherwise (forge 77g-2).
func TestProgramReach(t *testing.T) {
	ctx := context.Background()
	p, _, _ := testPrograms(t)
	row := connect(t, p, 1).Program
	for _, within := range []bool{true, false} {
		row.WithinTenant = within
		token, err := p.Access(ctx, row, 2)
		if err != nil {
			t.Fatal(err)
		}
		if who, err := p.Signer.Verify(token); err != nil || who.WithinTenant != within || who.TenantID != 2 {
			t.Errorf("within %v: %+v, %v", within, who, err)
		}
	}
}

// A database of 0.5.2 gains the columns: its connections keep their person's
// roles and may not search, and 0.5.2 can still write to it.
func TestProgramColumns(t *testing.T) {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	type ConnectedProgram struct { // as 0.5.2 has it
		db.Model
		UserID      uint64    `gorm:"index;not null"`
		TenantID    uint64    `gorm:"not null"`
		Client      string    `gorm:"not null"`
		Name        string    `gorm:"not null"`
		Resource    string    `gorm:"not null"`
		Changes     bool      `gorm:"not null"`
		CodeHash    string    `gorm:"uniqueIndex;not null"`
		CodeExpires time.Time `gorm:"not null"`
		CodeUsedAt  *time.Time
		Challenge   string `gorm:"not null"`
		RedirectURI string `gorm:"not null"`
		LastUsedAt  *time.Time
		RevokedAt   *time.Time
	}
	type now = ConnectedProgram
	if err := db.Migrate(gdb, &now{}); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"before", "after"} {
		if code == "after" {
			if err := db.Migrate(gdb, Models()...); err != nil {
				t.Fatal(err)
			}
		}
		if err := gdb.Create(&now{UserID: 1, TenantID: 1, Name: "Claude", CodeHash: code}).Error; err != nil {
			t.Fatalf("%s: %v", code, err)
		}
	}
	var n int64
	if err := gdb.Table("connected_programs").Where("within_tenant = ? AND knowledge = ? AND search = ? AND work = ?", false, false, "", "").Count(&n).Error; err != nil || n != 2 {
		t.Errorf("%d rows, %v", n, err)
	}
}

// A program waits while its person has the license agreement to accept, and
// its connection goes on afterwards (forge 88n).
func TestProgramsAndAgreement(t *testing.T) {
	ctx := context.Background()
	p, _, now := testPrograms(t)
	got := connect(t, p, 1)
	a := Agreement{Version: 1, Title: "License agreement", Text: "Be kind."}
	InstallAgreement(a)
	t.Cleanup(func() { InstallAgreement(Agreement{}) })
	if _, err := p.Access(ctx, got.Program, 1); !errors.Is(err, ErrNeedsAgreement) {
		t.Errorf("before the yes: %v", err)
	}
	if _, _, err := p.Verify(ctx, got.Access, testResource); err != nil {
		t.Errorf("the connection ended: %v", err)
	}
	if err := AcceptAgreement(ctx, p.DB, 1, a, *now); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Access(ctx, got.Program, 1); err != nil {
		t.Errorf("after the yes: %v", err)
	}
}
