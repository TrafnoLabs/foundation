// Package keeptest gives a test of a place that keeps people's secrets the
// rule on who may (forge 88l-4), with one account.
package keeptest

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
)

// Install puts the rule in place until the test ends. The person user has
// an account without a second step; giveStep gives them one.
func Install(t testing.TB, user uint64, kept func(ctx context.Context) ([]identity.Kept, error)) (giveStep func()) {
	t.Helper()
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "accounts.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, identity.Models()...); err != nil {
		t.Fatal(err)
	}
	u := identity.User{Username: "lee"}
	u.ID = user
	if err := gdb.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	identity.InstallSecretRule(&identity.SecretRule{DB: gdb, NoticeDays: 14, Kept: kept})
	t.Cleanup(func() { identity.InstallSecretRule(nil) })
	return func() {
		t.Helper()
		now := time.Now()
		if err := gdb.Create(&identity.Factor{UserID: user, Kind: identity.FactorApp, Name: "Phone", ConfirmedAt: &now}).Error; err != nil {
			t.Fatal(err)
		}
	}
}
