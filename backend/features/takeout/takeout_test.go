package takeout_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/takeout"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"
)

const shop, olive, max = 5000, 3, 4

type fixture struct {
	t     *testing.T
	db    *gorm.DB
	reg   *extensions.Registry
	js    jetstream.JetStream
	told  []bool
	now   time.Time
	write func(j *takeout.Job) error
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) *fixture {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	must(t, err)
	must(t, db.Migrate(gdb, identity.Models()...))
	f := &fixture{t: t, db: gdb, reg: extensions.NewRegistry(), js: natsd.StartTest(t).JS(), now: time.Now().UTC()}
	t.Cleanup(func() { tenancy.Set(nil) })
	for _, row := range []any{&identity.Tenant{Model: db.Model{ID: shop}, Name: "Shop"},
		&identity.User{Model: db.Model{ID: olive}, Username: "olive", PasswordHash: "secret-hash"}, &identity.User{Model: db.Model{ID: max}, Username: "max"},
		&identity.Membership{TenantID: shop, UserID: olive}, &identity.Membership{TenantID: shop, UserID: max}} {
		must(t, gdb.Create(row).Error)
	}
	f.write = func(j *takeout.Job) error {
		for range 2 {
			w, err := j.Create("Notes/../a:b/One.txt", f.now)
			if err != nil {
				return err
			}
			j.Items++
			if _, err := io.WriteString(w, "hello"); err != nil {
				return err
			}
		}
		return nil
	}
	takeout.Parts.Register(f.reg, takeout.Part{Descriptor: extensions.Descriptor{ID: "notes", Source: "test"}, Title: "Notes", About: "**Notes**: notes.", Write: func(j *takeout.Job) error { return f.write(j) }})
	takeout.Parts.Register(f.reg, takeout.Part{Descriptor: extensions.Descriptor{ID: "whole", Source: "test"}, Title: "Whole", About: "**Whole**: all.", Whole: true, Write: func(j *takeout.Job) error {
		j.Items++
		_, err := j.Create("Whole.txt", f.now)
		return err
	}})
	return f
}

func (f *fixture) maker() *takeout.Maker {
	return &takeout.Maker{DB: f.db, Registry: f.reg, Now: func() time.Time { return f.now }, Lease: time.Second,
		JetStream: func(context.Context, uint64) (jetstream.JetStream, error) { return f.js, nil },
		Ready:     func(_ context.Context, _ identity.Export, ok bool) { f.told = append(f.told, ok) }}
}

func (f *fixture) ask(user uint64, mine bool) uint64 {
	f.t.Helper()
	e := identity.Export{TenantID: shop, UserID: user, Mine: mine, State: identity.ExportWaiting, AskedAt: f.now}
	must(f.t, f.db.Create(&e).Error)
	return e.ID
}

func (f *fixture) row(id uint64) (e identity.Export) {
	f.t.Helper()
	must(f.t, f.db.First(&e, id).Error)
	return e
}

// names are what is in the zip.
func (f *fixture) files(id uint64) map[string]string {
	f.t.Helper()
	r, ok, err := f.maker().Open(context.Background(), f.row(id))
	if err != nil || !ok {
		f.t.Fatal("the file is not there", ok, err)
	}
	defer r.Close()
	raw, err := io.ReadAll(r)
	must(f.t, err)
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	must(f.t, err)
	out := map[string]string{}
	for _, x := range z.File {
		c, err := x.Open()
		must(f.t, err)
		b, err := io.ReadAll(c)
		must(f.t, err)
		out[x.Name] = string(b)
	}
	return out
}

func names(m map[string]string) (out []string) {
	for n := range m {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

func TestMade(t *testing.T) {
	f := setup(t)
	mine, all := f.ask(max, true), f.ask(olive, false)
	must(t, f.maker().Sweep(context.Background()))
	got := f.files(mine)
	if n := names(got); !slices.Equal(n, []string{"Notes/Untitled/a b/One (2).txt", "Notes/Untitled/a b/One.txt", "Read me first.md", "Your account.json"}) {
		t.Fatalf("what they made: %q", n)
	}
	if !bytes.Contains([]byte(got["Your account.json"]), []byte(`"username": "max"`)) || bytes.Contains([]byte(f.files(all)["Your account.json"]), []byte("secret-hash")) {
		t.Fatalf("the account: %s", got["Your account.json"])
	}
	if _, ok := f.files(all)["Whole.txt"]; !ok {
		t.Fatal("everything leaves out a whole part")
	}
	if e := f.row(mine); e.State != identity.ExportReady || e.Size == 0 || e.Items != 2 || !slices.Equal(f.told, []bool{true, true}) {
		t.Fatalf("%+v %v", e, f.told)
	}
	// Its 7 days are over
	f.now = f.now.Add(identity.KeepExport + time.Minute)
	must(t, f.maker().Sweep(context.Background()))
	var n int64
	must(t, f.db.Model(&identity.Export{}).Count(&n).Error)
	if n != 0 {
		t.Fatalf("%d are kept past their time", n)
	}
	b, err := f.js.ObjectStore(context.Background(), "EXPORTS_5000")
	must(t, err)
	if s, err := b.Status(context.Background()); err != nil || s.TTL() != identity.KeepParting {
		t.Fatal("the files are kept past their time", err)
	}
	if _, err := b.GetInfo(context.Background(), strconv.FormatUint(mine, 10)); !errors.Is(err, jetstream.ErrObjectNotFound) {
		t.Fatal("a file is kept past its 7 days", err)
	}
}

// Several processes make one file, also when the first stops in the middle.
func TestOnce(t *testing.T) {
	f := setup(t)
	id := f.ask(max, true)
	write := f.write
	begun := make(chan struct{})
	f.write = func(j *takeout.Job) error {
		close(begun)
		<-j.Context().Done()
		return j.Context().Err()
	}
	first, stop := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- f.maker().Sweep(first) }()
	<-begun
	var made atomic.Int32
	must(t, f.maker().Sweep(context.Background())) // it is another's: nothing to do
	if e := f.row(id); e.Attempts != 1 {
		t.Fatalf("two at a time: %+v", e)
	}
	stop()
	must(t, <-done)
	f.write = func(j *takeout.Job) error { made.Add(1); return write(j) }
	f.now = f.now.Add(2 * time.Second) // its lease is over
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { _ = f.maker().Sweep(context.Background()) })
	}
	wg.Wait()
	if e := f.row(id); made.Load() != 1 || e.State != identity.ExportReady || e.Attempts != 2 || len(f.told) != 1 {
		t.Fatalf("made %d times: %+v %v", made.Load(), e, f.told)
	}
	f.files(id)
}

// What somebody made in a personal tenant is made once they are out of it,
// read by what they held, and kept 14 days, also when the tenant closed.
func TestParting(t *testing.T) {
	f := setup(t)
	must(t, f.db.Where("user_id = ?", max).Delete(&identity.Membership{}).Error)
	asked := f.ask(max, true)
	must(t, identity.Part(f.db, identity.Tenant{Model: db.Model{ID: shop}, Name: "Shop"}, max, []authz.RoleGrant{{UserID: max, RoleID: authz.RoleViewer, Resource: "tenant:5000"}}, f.now))
	var e identity.Export
	must(t, f.db.Where("parting = ?", true).First(&e).Error)
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	identity.ContributeAccess(reg)
	must(t, db.Migrate(f.db, authz.Models()...))
	authz.Install(authz.NewPolicy(f.db, reg))
	t.Cleanup(func() { authz.Install(nil) })
	write := f.write
	var read, write2 bool
	f.write = func(j *takeout.Job) error {
		read = authz.Check(j.Context(), j.Principal, "tenant.read", "tenant:5000").Allowed
		write2 = authz.Check(j.Context(), j.Principal, "tenant.update", "tenant:5000").Allowed
		return write(j)
	}
	must(t, f.maker().Sweep(context.Background()))
	if e = f.row(e.ID); e.State != identity.ExportReady || !read || write2 || !slices.Equal(f.told, []bool{true}) {
		t.Fatalf("%+v reads %v, changes %v, told %v", e, read, write2, f.told)
	}
	var n int64
	if f.db.Model(&identity.Export{}).Where("id = ?", asked).Count(&n); n != 0 {
		t.Fatal("what they asked for before is still waiting")
	}
	tenancy.Set([]tenancy.State{{Tenant: shop, Closed: true}})
	f.now = f.now.Add(identity.KeepParting - time.Hour)
	must(t, f.maker().Sweep(context.Background()))
	if len(f.files(e.ID)) != 4 {
		t.Fatal("it is not there for 14 days")
	}
	f.now = f.now.Add(2 * time.Hour)
	must(t, f.maker().Sweep(context.Background()))
	if f.db.Model(&identity.Export{}).Count(&n); n != 0 {
		t.Fatalf("%d are kept past their time", n)
	}
}

func TestNotMade(t *testing.T) {
	f := setup(t)
	f.write = func(*takeout.Job) error { return errors.New("no") }
	id := f.ask(max, true)
	for range 5 {
		_ = f.maker().Sweep(context.Background())
		f.now = f.now.Add(2 * time.Minute)
	}
	if e := f.row(id); e.State != identity.ExportFailed || e.Attempts != 3 || e.Error == "" || !slices.Equal(f.told, []bool{false}) {
		t.Fatalf("%+v %v", e, f.told)
	}
	// Whoever left meanwhile gets nothing
	id = f.ask(max, true)
	must(t, f.db.Where("user_id = ?", max).Delete(&identity.Membership{}).Error)
	must(t, f.maker().Sweep(context.Background()))
	if e := f.row(id); e.State != identity.ExportFailed || e.Error != "You are no longer in this tenant." {
		t.Fatalf("%+v", e)
	}
	// and nothing is made in a tenant that is closed
	id = f.ask(olive, true)
	tenancy.Set([]tenancy.State{{Tenant: shop, Closed: true}})
	must(t, f.maker().Sweep(context.Background()))
	if e := f.row(id); e.State != identity.ExportWaiting {
		t.Fatalf("%+v", e)
	}
}
