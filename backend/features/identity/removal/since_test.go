package removal_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"gorm.io/gorm"
)

// A backup put back does not bring anybody back who was deleted after it was
// taken (forge 88k-9c), nor takes away who had come back.
func TestSince(t *testing.T) {
	t.Cleanup(func() { tenancy.Set(nil); tenancy.SetPeople(nil) })
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	must(t, err)
	must(t, db.Migrate(gdb, slices.Concat(identity.Models(), authz.Models(), catalog.Models())...))
	if n, err := removal.ApplySince(ctx, gdb); n != 0 || err != nil {
		t.Fatal("without a restore there is nothing to do", n, err)
	}

	const (
		closed, done, back, only, stays, asked, unknown = 21, 22, 23, 24, 25, 26, 27
		bakery, books, cafe, garden, newer              = 5001, 5002, 5003, 5004, 5005
	)
	taken := time.Now().UTC().Add(-20 * 24 * time.Hour).Truncate(time.Microsecond)
	after := func(days int) time.Time { return taken.Add(time.Duration(days) * 24 * time.Hour) }
	tenants := []uint64{bakery, books, cafe, garden}
	for _, id := range tenants {
		must(t, gdb.Create(&identity.Tenant{Model: db.Model{ID: id}, Name: "T"}).Error)
	}
	for i, id := range []uint64{closed, done, back, only, stays, asked} {
		must(t, gdb.Create(&identity.User{Model: db.Model{ID: id}, Username: "u" + string(rune('a'+i))}).Error)
		for _, tenant := range tenants {
			must(t, gdb.Create(&identity.Membership{TenantID: tenant, UserID: id}).Error)
		}
		must(t, gdb.Create(&identity.RefreshToken{UserID: id, TenantID: bakery, Hash: "h" + string(rune('a'+i)), Family: id, ExpiresAt: time.Now().Add(time.Hour)}).Error)
	}
	// On the backup's day back's account and the cafe were deleted already
	var u identity.User
	must(t, gdb.First(&u, back).Error)
	must(t, gdb.Transaction(func(tx *gorm.DB) error {
		var c identity.Tenant
		must(t, tx.First(&c, cafe).Error)
		must(t, identity.CloseTenant(ctx, tx, c, identity.Removal{AskedBy: back, AskedAt: taken, StateAt: taken, RemoveAt: taken.Add(identity.KeepDeleted)}))
		return identity.ClosePerson(tx, u, identity.Removal{AskedBy: back, AskedAt: taken, StateAt: taken, RemoveAt: after(7), Snapshot: identity.PersonSnapshot{Deleted: []uint64{cafe}}.Text()})
	}))

	// What the server had when it was replaced, as to_jsonb writes it
	must(t, gdb.Exec("CREATE TABLE "+removal.SinceTable+" (line text NOT NULL)").Error)
	say := func(kind string, subject uint64, state string, at, until time.Time, more map[string]any) {
		t.Helper()
		row := map[string]any{"id": 1, "kind": kind, "subject": subject, "state": state, "asked_by": subject, "asked_at": at.Format("2006-01-02T15:04:05.999999+00:00"),
			"state_at": at.Format("2006-01-02T15:04:05.999999+00:00"), "remove_at": until.Format("2006-01-02T15:04:05.999999+00:00"), "lease_until": "0001-01-01T00:00:00+00:00", "undone_at": nil, "personal": false}
		for k, v := range more {
			row[k] = v
		}
		raw, err := json.Marshal(row)
		must(t, err)
		must(t, gdb.Exec("INSERT INTO "+removal.SinceTable+" (line) VALUES (?)", string(raw)).Error)
	}
	const tenant, person = identity.RemovalTenant, identity.RemovalPerson
	say(person, closed, "closed", after(18), after(25), map[string]any{"hash": "link", "snapshot": `{"deleted":[5001]}`})
	say(tenant, bakery, "closed", after(18), after(78), nil)
	say(person, done, "undone", after(1), after(7), nil) // changed their mind, and went after all
	say(person, done, "done", after(10), after(9), map[string]any{"snapshot": `{"tenants":[77]}`})
	say(tenant, books, "running", after(3), after(63), nil)
	say(person, back, "undone", after(2), after(7), nil)
	say(tenant, cafe, "undone", after(2), after(60), nil)
	say(person, asked, "asked", after(3), after(10), nil)
	say(person, unknown, "done", after(12), after(11), nil) // came after the backup
	say(tenant, newer, "closed", after(12), after(72), nil)

	if n, err := removal.ApplySince(ctx, gdb); err != nil || n != 6 {
		t.Fatal("applied", n, err)
	}
	var left int64
	must(t, gdb.Table(removal.SinceTable).Count(&left).Error)
	if left != 0 {
		t.Error("the list still has", left)
	}
	row := func(kind string, subject uint64) (r identity.Removal) {
		t.Helper()
		must(t, gdb.Where("kind = ? AND subject = ?", kind, subject).Limit(1).Find(&r).Error)
		return r
	}
	for _, w := range []struct {
		kind    string
		subject uint64
		state   string
	}{{person, closed, "closed"}, {tenant, bakery, "closed"}, {person, done, "running"}, {tenant, books, "closed"}, {person, back, "undone"}, {tenant, cafe, "undone"},
		{person, asked, ""}, {person, unknown, ""}, {tenant, newer, ""}, {person, stays, ""}, {tenant, garden, ""}} {
		if r := row(w.kind, w.subject); r.State != w.state {
			t.Errorf("%s %d is %q, not %q", w.kind, w.subject, r.State, w.state)
		}
	}
	off := func(user uint64) bool {
		var u identity.User
		must(t, gdb.First(&u, user).Error)
		return u.Disabled
	}
	for user, want := range map[uint64]bool{closed: true, done: true, back: false, only: false, stays: false, asked: false} {
		if off(user) != want {
			t.Errorf("person %d is disabled: %v", user, !want)
		}
	}
	var there []uint64
	must(t, gdb.Model(&identity.Tenant{}).Order("id").Pluck("id", &there).Error)
	if !slices.Equal(there, []uint64{cafe, garden}) {
		t.Error("the tenants there are", there)
	}
	var signedIn []uint64
	must(t, gdb.Model(&identity.RefreshToken{}).Where("revoked_at IS NULL").Pluck("user_id", &signedIn).Error)
	if len(signedIn) != 0 { // the bakery was everybody's, but back's went on the day
		t.Error("still signed in:", signedIn)
	}
	r := row(person, closed)
	if r.Hash != "link" || !r.RemoveAt.Equal(after(25)) || !slices.Equal(r.ReadPerson().Deleted, []uint64{bakery}) || r.Name == "" {
		t.Errorf("their link and day are not what they were told: %+v", r)
	}
	if _, ok := row(tenant, bakery).ReadSnapshot(); !ok || !row(tenant, bakery).RemoveAt.Equal(after(78)) {
		t.Error("the bakery cannot be brought back in its time")
	}
	if r := row(tenant, books); r.Snapshot != "" || r.OrderedBy == 0 {
		t.Errorf("the books were being removed, and can be brought back now: %+v", r)
	}
	p := row(person, done).ReadPerson()
	if !p.Told || !slices.Contains(p.Tenants, 77) || !slices.Contains(p.Tenants, garden) {
		t.Errorf("what is removed again is %+v", p)
	}

	// Another restore with the same list, and another process, change nothing
	say(person, closed, "closed", after(18), after(25), nil)
	say(person, back, "undone", after(2), after(7), nil)
	if n, err := removal.ApplySince(ctx, gdb); n != 0 || err != nil {
		t.Fatal("applied again", n, err)
	}
	if gdb.Dialector.Name() == "postgres" { // as the deploy's script writes them
		var before, now []identity.Removal
		must(t, gdb.Order("id").Find(&before).Error)
		must(t, gdb.Exec("INSERT INTO "+removal.SinceTable+" (line) SELECT to_jsonb(r)::text FROM removals r").Error)
		must(t, gdb.Exec("UPDATE removals SET state_at = state_at - interval '1 day' WHERE state = 'undone'").Error)
		if n, err := removal.ApplySince(ctx, gdb); n != 0 || err != nil {
			t.Fatal("applied its own", n, err)
		}
		must(t, gdb.Order("id").Find(&now).Error)
		if len(now) != len(before) {
			t.Error("its own rows changed")
		}
	}
	// A line nobody can read is said, and the others are done
	must(t, gdb.Exec("INSERT INTO "+removal.SinceTable+" (line) VALUES ('{')").Error)
	say(person, only, "closed", after(19), after(26), nil)
	if n, err := removal.ApplySince(ctx, gdb); n != 1 || err == nil || !off(only) {
		t.Fatal("a bad line stopped the rest", n, err)
	}

	// The sweep goes on by itself with what had begun
	reg := extensions.NewRegistry()
	quiet, gone := []uint64{}, []uint64{}
	removal.Parts.Register(reg, removal.Part{Descriptor: extensions.Descriptor{ID: "x"}, Title: "x",
		Quiet:  func(_ context.Context, id uint64) error { quiet = append(quiet, id); return nil },
		Remove: func(_ context.Context, id uint64) error { gone = append(gone, id); return nil }})
	var of [][]uint64
	removal.People.Register(reg, removal.PersonPart{Descriptor: extensions.Descriptor{ID: "x"}, Title: "x",
		Remove: func(_ context.Context, p removal.Person) error {
			of = append(of, append([]uint64{p.ID}, p.Tenants...))
			return nil
		}})
	clock := time.Now().UTC()
	told := 0
	s := &removal.Remover{DB: gdb, Registry: reg, Now: func() time.Time { return clock }, Tell: func(context.Context, identity.User) error { told++; return nil }}
	for range 6 {
		must(t, s.Sweep(ctx))
		clock = clock.Add(time.Minute)
	}
	if !slices.Contains(quiet, books) || !slices.Contains(gone, books) || slices.Contains(gone, bakery) || row(tenant, books).State != "done" {
		t.Errorf("stopped %v, removed %v", quiet, gone)
	}
	if row(person, done).State != "done" || told != 0 || len(of) == 0 || of[0][0] != done || !slices.Contains(of[0], garden) || slices.Contains(of[0], bakery) {
		t.Errorf("removed of people %v, %d letters", of, told)
	}

	// The bakery is brought back: what the person had in it goes then
	of = nil
	must(t, gdb.Transaction(func(tx *gorm.DB) error {
		snap, _ := row(tenant, bakery).ReadSnapshot()
		must(t, snap.PutBack(tx))
		must(t, tx.Model(&identity.Removal{}).Where("kind = ? AND subject = ?", tenant, bakery).Update("state", "undone").Error)
		return identity.RemoveAgain(tx, snap, clock)
	}))
	for range 6 {
		must(t, s.Sweep(ctx))
		clock = clock.Add(time.Minute)
	}
	if row(person, done).State != "done" || row(person, stays).ID != 0 || len(of) == 0 || !slices.Contains(of[0], bakery) {
		t.Errorf("after the bakery came back: %v", of)
	}
}
