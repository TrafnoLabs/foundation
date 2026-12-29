package wiring

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/db"
)

// A tenant that pays, still works on what it paid for, or is paid by others
// is a business's; one whose subscription is over is not.
func TestPersonalBlockers(t *testing.T) {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, &catalog.Entitlement{}); err != nil {
		t.Fatal(err)
	}
	e := &Env{Identity: &Identity{DB: gdb}}
	now := time.Now()
	ago := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	for i, r := range []catalog.Entitlement{
		{TenantID: 1, OpenedAt: ago(time.Hour)},
		{TenantID: 2, OpenedAt: ago(time.Hour), StoppedAt: ago(time.Minute)},
		{TenantID: 3, OpenedAt: ago(90 * 24 * time.Hour), StoppedAt: ago(30 * 24 * time.Hour)},
		{TenantID: 4}, // never paid
	} {
		r.SellerID, r.Subscription = 9, string(rune('a'+i))
		if err := gdb.Create(&r).Error; err != nil {
			t.Fatal(err)
		}
	}
	for tenant, want := range map[uint64]bool{1: true, 2: true, 3: false, 4: false, 5: false} {
		if text, err := e.subscribed(context.Background(), tenant); err != nil || (text != "") != want {
			t.Errorf("tenant %d: %q %v", tenant, text, err)
		}
	}
	if text, err := e.sells(context.Background(), 9); err != nil || text == "" {
		t.Errorf("the seller: %q %v", text, err)
	}
	if text, err := e.sells(context.Background(), 1); err != nil || text != "" {
		t.Errorf("who only buys: %q %v", text, err)
	}
	if text, err := e.shopOpen(context.Background(), 1); err != nil || text != "" {
		t.Errorf("no shop: %q %v", text, err)
	}
}
