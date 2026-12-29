package removal_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/logs"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/secrets"
	"github.com/SgtFlame/foundation/backend/features/secrets/vault"
	"github.com/SgtFlame/foundation/backend/features/secrets/vault/vaulttest"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/usage"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"
)

const shop, other uint64 = 700000000000000001, 700000000000000011

var ctx = context.Background()

// world is a server's stores, with a row of every model, streams, keys,
// folders and secrets of two tenants.
type world struct {
	t     *testing.T
	s     removal.Stores
	reg   *extensions.Registry
	dirs  string
	vault *vaulttest.Fake
	n     int
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newWorld(t *testing.T) *world {
	t.Cleanup(func() { tenancy.Set(nil) })
	w := &world{t: t, dirs: t.TempDir(), vault: vaulttest.New(t), reg: extensions.NewRegistry()}
	open := func(name string, models ...any) *gorm.DB {
		gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), name)))
		must(t, err)
		must(t, db.Migrate(gdb, models...))
		return gdb
	}
	app := slices.Concat(identity.Models(), logs.Models(), authz.Models(), secrets.Models(), catalog.Models())
	tenant := slices.Concat(config.Models(), usage.Models(), conversation.Models(), retrieval.Models(), chronicle.Models(), cognition.Models(), tools.Models(), records.Models(), ui.Models(), apps.Models())
	client, err := vault.New(w.vault.URL, w.vault.Token)
	must(t, err)
	kv := client.KV("foundation")
	w.s = removal.Stores{App: open("app.db", app...), Tenant: open("foundation.db", tenant...), JetStream: natsd.StartTest(t).JS(), Vault: &kv,
		Dirs: func(id uint64) []string {
			return []string{db.TenantDir(filepath.Join(w.dirs, "lancedb"), id), db.TenantDir(filepath.Join(w.dirs, "tenants"), id)}
		},
		Roots: func() ([]uint64, error) { return db.TenantDirs(filepath.Join(w.dirs, "lancedb")) }}
	for _, id := range []uint64{shop, other} {
		for _, m := range app {
			w.row(w.s.App, m, id)
		}
		for _, m := range tenant {
			w.row(w.s.Tenant, m, id)
		}
		must(t, w.s.Tenant.Exec(fmt.Sprintf("CREATE TABLE rec_%d_900 (id TEXT, v TEXT)", id)).Error)
		w.streams(id)
		for _, dir := range w.s.Dirs(id) {
			must(t, os.MkdirAll(filepath.Join(dir, "notes"), 0o755))
			must(t, os.WriteFile(filepath.Join(dir, "notes", "a.md"), []byte("hello"), 0o600))
		}
		_, err := kv.Put(ctx, fmt.Sprintf("config/tenant:%d/ai.providers/gemini.apiKey", id), map[string]any{"value": "x"})
		must(t, err)
	}
	must(t, w.s.App.Model(&identity.Suspension{}).Where("1 = 1").Update("lifted_at", time.Now()).Error) // over, or both are closed
	removal.ContributeStores(w.reg, func() removal.Stores { return w.s })
	return w
}

// row writes a row of a model that is the tenant's, every field filled.
func (w *world) row(gdb *gorm.DB, model any, tenant uint64) {
	w.t.Helper()
	w.n++
	stmt := &gorm.Statement{DB: gdb}
	must(w.t, stmt.Parse(model))
	v := reflect.New(reflect.TypeOf(model).Elem())
	for _, f := range stmt.Schema.Fields {
		if f.DBName == "" {
			continue
		}
		var x any
		switch {
		case f.DBName == "tenant_id" || f.DBName == "last_tenant_id":
			x = tenant
		case f.DBName == "scope" && f.Schema.Table == "configurations":
			x = fmt.Sprintf("tenant:%d", tenant)
		case f.DBName == "resource":
			x = fmt.Sprintf("tenant:%d/volume:4", tenant)
		case f.Schema.Table == "tenants" && f.DBName == "id":
			x = tenant
		case f.DBName == "id" || f.DBName == "group_id" || f.DBName == "program_id" || f.DBName == "configuration_id":
			x = tenant - 700000000000000000 // the same everywhere: a row's parent is there
		case f.IndirectFieldType.Kind() == reflect.String:
			x = fmt.Sprintf("v%d", w.n)
		case f.IndirectFieldType.Kind() == reflect.Uint64 || f.IndirectFieldType.Kind() == reflect.Int64 || f.IndirectFieldType.Kind() == reflect.Int:
			x = w.n
		default:
			continue
		}
		must(w.t, f.Set(ctx, v, x))
	}
	if stmt.Schema.Table == (identity.Removal{}).TableName() {
		return
	}
	must(w.t, gdb.Create(v.Interface()).Error)
}

func (w *world) streams(id uint64) {
	w.t.Helper()
	js := w.s.JetStream
	_, err := js.CreateStream(ctx, jetstream.StreamConfig{Name: fmt.Sprintf("EVT_%d_def", id), Subjects: []string{fmt.Sprintf("evt.%d.def.>", id)}})
	must(w.t, err)
	_, err = js.Publish(ctx, fmt.Sprintf("evt.%d.def.app.x.made", id), []byte("{}"))
	must(w.t, err)
	put := func(bucket, key, value string) {
		kv, err := js.CreateOrUpdateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: bucket})
		must(w.t, err)
		_, err = kv.PutString(ctx, key, value)
		must(w.t, err)
	}
	put(fmt.Sprintf("PRJ_%d_records_record", id), "note.1", "{}")
	put("cx_sources", fmt.Sprintf("%d.mail", id), "{}")
	put("cx_hooks", fmt.Sprintf("hook%d", id%100), fmt.Sprintf(`{"tenant":"%d","connection":"c"}`, id))
	put("nexus_invite_codes", fmt.Sprintf("code.A%d", id%100), fmt.Sprintf(`{"tenant":%d}`, id))
	put("PRJ_3_records_record", fmt.Sprintf("infraAICredit.t%d", id), "{}") // the root tenant's own records
	put("mailTries_3", fmt.Sprintf("t%d", id), "1")
	o, err := js.CreateObjectStore(ctx, jetstream.ObjectStoreConfig{Bucket: fmt.Sprintf("FILES_%d", id)})
	must(w.t, err)
	_, err = o.PutString(ctx, "f", "a file")
	must(w.t, err)
}

// find lists everywhere the tenant's id still is, by looking at every
// column of every row, every subject and value, every folder and secret.
func (w *world) find(tenant uint64) []string {
	w.t.Helper()
	id := strconv.FormatUint(tenant, 10)
	var out []string
	for _, gdb := range []*gorm.DB{w.s.App, w.s.Tenant} {
		tables, err := gdb.Migrator().GetTables()
		must(w.t, err)
		for _, table := range tables {
			if strings.Contains(table, id) {
				out = append(out, table)
			}
			var rows []map[string]any
			must(w.t, gdb.Table(table).Find(&rows).Error)
			for _, r := range rows {
				if strings.Contains(fmt.Sprint(r), id) {
					out = append(out, table)
				}
			}
		}
	}
	names := w.s.JetStream.StreamNames(ctx)
	for name := range names.Name() {
		s, err := w.s.JetStream.Stream(ctx, name)
		must(w.t, err)
		info, err := s.Info(ctx, jetstream.WithSubjectFilter(">"))
		must(w.t, err)
		if strings.Contains(name, id) {
			out = append(out, name)
			continue
		}
		for subject := range info.State.Subjects {
			m, err := s.GetLastMsgForSubject(ctx, subject)
			must(w.t, err)
			if strings.Contains(subject, id) || strings.Contains(string(m.Data), id) {
				out = append(out, name)
			}
		}
	}
	must(w.t, filepath.WalkDir(w.dirs, func(path string, _ os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, id) {
			out = append(out, "folder")
		}
		return err
	}))
	secrets, err := w.s.Vault.Walk(ctx, "config/tenant:"+id)
	must(w.t, err)
	out = append(out, secrets...)
	slices.Sort(out)
	return out
}

func (w *world) delete(tenant uint64, at time.Time) {
	w.t.Helper()
	snap, _ := json.Marshal(identity.Snapshot{Tenant: identity.Tenant{Model: db.Model{ID: tenant}, Name: "Shop"}})
	must(w.t, w.s.App.Delete(&identity.Tenant{}, tenant).Error)
	must(w.t, w.s.App.Create(&identity.Removal{Kind: identity.RemovalTenant, Subject: tenant, Name: "Shop", State: identity.RemovalClosed, Snapshot: string(snap),
		AskedAt: at, StateAt: at, RemoveAt: at.Add(identity.KeepDeleted)}).Error)
}

func (w *world) removal(tenant uint64) (r identity.Removal) {
	w.t.Helper()
	must(w.t, w.s.App.Where("subject = ?", tenant).First(&r).Error)
	return r
}

// A deleted tenant is untouched for 60 days, goes by itself only where
// that is allowed, and then nothing anywhere names it but the row that says
// so and what was paid; the tenant beside it keeps everything.
func TestRemove(t *testing.T) {
	w := newWorld(t)
	beside, before := w.find(other), w.find(shop)
	if len(before) < 40 {
		t.Fatalf("the test's tenant is in %d places only: %v", len(before), before)
	}
	now := time.Now().UTC().Truncate(time.Second)
	quiet, automatic := 0, false
	removal.Parts.Register(w.reg, removal.Part{Descriptor: extensions.Descriptor{ID: "outside", Order: 1}, Title: "Outside",
		Quiet: func(context.Context, uint64) error { quiet++; return nil }})
	process := func() *removal.Remover {
		return &removal.Remover{DB: w.s.App, Registry: w.reg, Now: func() time.Time { return now }, Automatic: func(context.Context) bool { return automatic }}
	}
	one, two := process(), process()
	sweep := func() {
		t.Helper()
		must(t, one.Sweep(ctx))
		must(t, two.Sweep(ctx))
	}
	w.delete(shop, now)
	sweep()
	if !tenancy.Closed(shop) || tenancy.Gone(shop) || quiet != 1 || !w.removal(shop).Quiet {
		t.Fatalf("just deleted: %+v, stopped %d times", w.removal(shop), quiet)
	}
	now = now.Add(identity.KeepDeleted + time.Minute)
	sweep()
	if r := w.removal(shop); r.State != identity.RemovalClosed || r.Snapshot == "" || len(w.find(shop)) < len(before)-1 {
		t.Fatalf("it went by itself where that is not allowed: %+v", r)
	}

	automatic = true
	sweep()
	if r := w.removal(shop); r.State != identity.RemovalRunning || r.Snapshot != "" || !tenancy.Gone(shop) {
		t.Fatalf("it did not begin: %+v", r)
	}
	if _, err := natsd.For(ctx, nil, w.s.JetStream, shop); err != tenancy.ErrGone {
		t.Fatalf("something may still write for it: %v", err)
	}
	if len(w.streamsOf(shop)) == 0 {
		t.Fatal("it was removed before every process heard of it")
	}
	for range 8 {
		now = now.Add(31 * time.Second)
		sweep()
	}
	r := w.removal(shop)
	if r.State != identity.RemovalDone || r.Name != "" || r.DoneAt == nil || r.Error != "" {
		t.Fatalf("not done: %+v", r)
	}
	// Kept: the row itself, what was paid, a yes to being charged, and the root tenant's records
	if got := w.find(shop); !slices.Equal(got, []string{"KV_PRJ_3_records_record", "app_entitlements", "removals", "sign_ups"}) {
		t.Fatalf("still there: %v", got)
	}
	if got := w.find(other); !slices.Equal(got, beside) {
		t.Fatalf("the tenant beside it lost something:\n%v\n%v", beside, got)
	}
	if tenancy.Closed(other) {
		t.Fatal("the tenant beside it is closed")
	}
}

// A part that fails is tried again later, the others' work is kept, and a
// row that names a tenant that is there removes nothing.
func TestFailures(t *testing.T) {
	w := newWorld(t)
	now, fails := time.Now().UTC(), true
	removal.Parts.Register(w.reg, removal.Part{Descriptor: extensions.Descriptor{ID: "outside", Order: 1}, Title: "Its mail",
		Remove: func(context.Context, uint64) error {
			if fails {
				return fmt.Errorf("no answer")
			}
			return nil
		}})
	p := &removal.Remover{DB: w.s.App, Registry: w.reg, Now: func() time.Time { return now }}
	w.delete(shop, now)
	must(t, w.s.App.Model(&identity.Removal{}).Where("subject = ?", shop).Update("ordered_by", 1).Error)
	must(t, p.Sweep(ctx)) // quiet
	must(t, p.Sweep(ctx)) // begins, without waiting for 60 days
	now = now.Add(time.Minute)
	if err := p.Sweep(ctx); err == nil || !strings.Contains(w.removal(shop).Error, "Its mail: no answer") {
		t.Fatalf("%v, %+v", err, w.removal(shop))
	}
	if len(w.streamsOf(shop)) == 0 {
		t.Fatal("it went on past what failed")
	}
	fails = false
	must(t, p.Sweep(ctx))
	if w.removal(shop).State != identity.RemovalRunning || w.removal(shop).Attempts != 1 {
		t.Fatal("it was tried again at once")
	}
	for range 8 {
		now = now.Add(2 * time.Minute)
		must(t, p.Sweep(ctx))
	}
	if w.removal(shop).State != identity.RemovalDone {
		t.Fatalf("%+v", w.removal(shop))
	}

	// A restored database may say a tenant is being removed that is there
	before := w.find(other)
	must(t, w.s.App.Create(&identity.Removal{Kind: identity.RemovalTenant, Subject: other, State: identity.RemovalRunning, AskedAt: now, StateAt: now}).Error)
	now = now.Add(time.Hour)
	folders := w.s.Dirs(other)
	if err := p.Sweep(ctx); err == nil || !strings.Contains(err.Error(), "is there") {
		t.Fatalf("it removed a tenant that is there: %v", err)
	}
	if _, err := os.Stat(folders[0]); err != nil || len(w.find(other)) != len(before)+1 {
		t.Fatal("something of a tenant that is there is gone")
	}
}

// What earlier deleted tenants left is listed, and waits for a person's
// word whatever is allowed by itself.
func TestLeftovers(t *testing.T) {
	w := newWorld(t)
	must(t, w.s.App.Delete(&identity.Tenant{}, shop).Error)
	now := time.Now().UTC()
	for _, want := range []int{1, 0} {
		if n, err := removal.Leftovers(ctx, w.s, now); err != nil || n != want {
			t.Fatalf("found %d, %v; want %d", n, err, want)
		}
	}
	p := &removal.Remover{DB: w.s.App, Registry: w.reg, Now: func() time.Time { return now.AddDate(1, 0, 0) }, Automatic: func(context.Context) bool { return true }}
	for range 4 {
		must(t, p.Sweep(ctx))
	}
	if r := w.removal(shop); r.State != identity.RemovalClosed || len(w.streamsOf(shop)) == 0 {
		t.Fatalf("it went without a word: %+v", r)
	}
}

func (w *world) streamsOf(tenant uint64) []string {
	w.t.Helper()
	names, err := natsd.StreamsOf(ctx, w.s.JetStream, tenant)
	must(w.t, err)
	return names
}
