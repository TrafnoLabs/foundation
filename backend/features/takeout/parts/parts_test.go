package parts_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	"github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/takeout"
	"github.com/SgtFlame/foundation/backend/features/takeout/parts"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"
)

const olive, max = 3, 4

// chats and memories are of a person as the real services give them.
type chats struct {
	conversationservice.Service
	all    []conversation.Conversation
	rounds map[uint64][]conversation.Round
}

func (c chats) List(a conversationservice.ListArgs) conversationservice.ListResponse {
	out := conversationservice.ListResponse{Common: features.OK()}
	for _, x := range c.all {
		if x.OwnerID == a.Principal.UserID && (a.Before == 0 || x.ID < a.Before) {
			if len(out.Conversations) > 0 { // one a page
				out.More = true
				break
			}
			out.Conversations = append(out.Conversations, x)
		}
	}
	return out
}

func (c chats) Rounds(a conversationservice.RoundsArgs) conversationservice.RoundsResponse {
	return conversationservice.RoundsResponse{Common: features.OK(), Rounds: c.rounds[a.ConversationID]}
}

type memories struct {
	chronicleservice.Service
	all []chronicle.Entry
}

func (m memories) List(chronicleservice.ListArgs) chronicleservice.ListResponse {
	return chronicleservice.ListResponse{Common: features.OK(), Entries: m.all}
}

type fixture struct {
	t    *testing.T
	p    *project.Projections
	bus  *bus.Bus
	js   jetstream.JetStream
	deps data.Deps
	db   *gorm.DB
	reg  *extensions.Registry
	root string
	n    atomic.Int64
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) *fixture {
	f := &fixture{t: t, reg: extensions.NewRegistry(), root: t.TempDir(), js: natsd.StartTest(t).JS()}
	var entityDeps entities.Deps
	entities.Contribute(f.reg, func() entities.Deps { return entityDeps })
	data.Contribute(f.reg, func() data.Deps { return f.deps })
	f.p = project.New(f.js, f.reg)
	t.Cleanup(f.p.Close)
	f.bus = bus.New(f.p)
	f.deps = data.Deps{Projections: f.p, Bus: f.bus, Files: files.New(f.js), Users: func(_ uint64, ids []uint64) map[uint64]data.User {
		return map[uint64]data.User{olive: {Username: "olive", DisplayName: "Olive O."}, max: {Username: "max"}}
	}}
	entityDeps = entities.Deps{Projections: f.p, OnPublish: func(a features.ServiceArgs) error { return data.Follow(a, f.deps) }}
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	must(t, err)
	must(t, db.Migrate(gdb, identity.Models()...))
	f.db = gdb
	for _, row := range []any{&identity.Tenant{Model: db.Model{ID: 1}, Name: "Shop"}, &identity.User{Model: db.Model{ID: olive}, Username: "olive"}, &identity.User{Model: db.Model{ID: max}, Username: "max"},
		&identity.Membership{TenantID: 1, UserID: olive}, &identity.Membership{TenantID: 1, UserID: max}} {
		must(t, gdb.Create(row).Error)
	}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	c := chats{rounds: map[uint64][]conversation.Round{
		9: {{Text: "How do I bake?", Reply: "With heat."}}, 8: {{Text: "Who won?", Reply: "From Google.", Grounded: "google"}}, 7: {{Text: "Olive's secret"}},
	}, all: []conversation.Conversation{{Model: db.Model{ID: 9, CreatedAt: at}, Owned: db.Owned{OwnerID: max}, Title: "Baking / bread"}, {Model: db.Model{ID: 8, CreatedAt: at}, Owned: db.Owned{OwnerID: max}, Title: "Baking / bread"}, {Model: db.Model{ID: 7, CreatedAt: at}, Owned: db.Owned{OwnerID: olive}, Title: "Hers"}}}
	in := func(user uint64, title string) chronicle.Entry {
		return chronicle.Entry{Tenanted: db.Tenanted{TenantID: 1}, Owned: db.Owned{OwnerID: user}, Type: "person", Title: title, FullSummary: "Known since 2020."}
	}
	parts.Contribute(f.reg, parts.Deps{
		Records:       func() data.Deps { return f.deps },
		Docs:          func() docs.Deps { return docs.Deps{Root: f.root, Records: f.deps} },
		Conversations: func() conversationservice.Service { return c },
		Chronicle: func() chronicleservice.Service {
			return memories{all: []chronicle.Entry{in(max, "Ben"), in(olive, "Shared by Olive")}}
		},
		Root: func() string { return f.root },
	})
	return f
}

func as(user uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: 1}}
}

func (f *fixture) ok(user uint64, typ, target string, a any) string {
	f.t.Helper()
	raw, _ := json.Marshal(a)
	args := as(user)
	if user == 0 {
		args.Principal = features.LocalPrincipal()
	}
	res := f.bus.Execute(bus.Request{ServiceArgs: args, ID: fmt.Sprintf("c%d", f.n.Add(1)), Type: typ, Target: target, Args: raw})
	if res.Common.Code >= 300 {
		f.t.Fatalf("%s: %s %+v", typ, res.Common.Message, res.Problems)
	}
	projector, key := data.Projector, ""
	switch {
	case typ == "entity.publish":
		projector, key = entities.PublishedProjector, "entity."+target
	case strings.HasPrefix(typ, "record."):
		key = data.Key(a.(map[string]any)["entity"].(string), res.Target)
	default:
		return res.Target
	}
	if v, err := f.p.WaitFor(context.Background(), 1, projector, key, res.Seq, 5*time.Second); err != nil || v.Seq < res.Seq {
		f.t.Fatal(typ, err)
	}
	return res.Target
}

func (f *fixture) take(user uint64, mine bool) map[string]string {
	f.t.Helper()
	e := identity.Export{TenantID: 1, UserID: user, Mine: mine, State: identity.ExportWaiting, AskedAt: time.Now().UTC()}
	must(f.t, f.db.Create(&e).Error)
	m := &takeout.Maker{DB: f.db, Registry: f.reg, JetStream: func(context.Context, uint64) (jetstream.JetStream, error) { return f.js, nil }}
	must(f.t, m.Sweep(context.Background()))
	r, ok, err := m.Open(context.Background(), e)
	if err != nil || !ok {
		f.t.Fatal(ok, err)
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

func (f *fixture) names(got map[string]string, want ...string) {
	f.t.Helper()
	slices.Sort(want)
	if n := slices.Sorted(maps.Keys(got)); !slices.Equal(n, want) {
		f.t.Fatalf("got\n%s\nwant\n%s", strings.Join(n, "\n"), strings.Join(want, "\n"))
	}
}

func TestTake(t *testing.T) {
	f := setup(t)
	f.ok(0, "entity.create", "idea", map[string]any{"name": "Idea", "owner": "app:ideas", "fields": []any{
		map[string]any{"name": "title", "type": "text"},
		map[string]any{"name": "keeper", "type": "relation", "relation": map[string]any{"entity": "user"}},
		map[string]any{"name": "stage", "type": "enum", "options": []any{map[string]any{"id": "s1", "name": "Just begun"}}},
		map[string]any{"name": "sketch", "type": "file"},
	}})
	f.ok(0, "entity.setAccess", "idea", map[string]any{"access": records.Access{Read: "record.keeper == principal.user || record.stage == 's1'"}})
	f.ok(0, "entity.publish", "idea", map[string]any{"rev": 2})
	f.ok(0, "entity.create", "docsPage", map[string]any{"name": "Page", "owner": "app:docs", "fields": []any{
		map[string]any{"name": "title", "type": "text"}, map[string]any{"name": "volume", "type": "text"}, map[string]any{"name": "parent", "type": "text"}, map[string]any{"name": "trashedAt", "type": "dateTime"},
	}})
	f.ok(0, "entity.publish", "docsPage", map[string]any{"rev": 1})
	upload := func(user uint64, name string) records.FileRef {
		ref, err := data.Upload(as(user), f.deps, "idea", name, "text/plain", strings.NewReader("by "+name))
		must(t, err)
		return ref
	}
	f.ok(max, "record.create", "", map[string]any{"entity": "idea", "values": map[string]any{"title": "=HYPERLINK(1)", "keeper": "4", "stage": "s1", "sketch": upload(max, "max.txt")}})
	f.ok(olive, "record.create", "", map[string]any{"entity": "idea", "values": map[string]any{"title": "Hers alone", "keeper": "3", "sketch": upload(olive, "olive.txt")}})
	f.ok(max, "record.create", "", map[string]any{"entity": "idea", "values": map[string]any{"title": "Max's alone", "keeper": "4"}})

	// Documents, one under another, and a Volume
	vol := filepath.Join(kbservice.TenantRoot(f.root, 1), "Notes")
	must(t, os.MkdirAll(filepath.Join(vol, "pages"), 0o755))
	must(t, os.MkdirAll(filepath.Join(vol, "Plans"), 0o755))
	must(t, os.WriteFile(filepath.Join(vol, ".volume.json"), []byte(`{"id":"77","created":"2026-12-01T00:00:00Z"}`), 0o600))
	must(t, os.WriteFile(filepath.Join(vol, "Plans", "Year.md"), []byte("# Year"), 0o600))
	must(t, os.WriteFile(filepath.Join(vol, "Plans", ".Year.md.index.json"), []byte("{}"), 0o600))
	page := func(user uint64, title, parent string) string {
		id := f.ok(user, "record.create", "", map[string]any{"entity": "docsPage", "values": map[string]any{"title": title, "volume": "77", "parent": parent}})
		must(t, os.WriteFile(filepath.Join(vol, "pages", id+".doc.json"), []byte(`{"format":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"About `+title+`"}]}]}}`), 0o600))
		return id
	}
	top := page(olive, "Handbook", "")
	page(max, "Ovens", top)

	got := f.take(max, true)
	f.names(got, "Your account.json", "Read me first.md",
		"Records/ideas/Idea.csv", "Records/ideas/Idea.json", "Records/docs/Page.csv", "Records/docs/Page.json",
		"Files/ideas/Idea/=HYPERLINK(1)/max.txt",
		"Documents/Handbook/Ovens.md", "Documents/Handbook/Ovens.doc.json",
		"Chats/2026-12-01 Baking   bread.md", "Chats/2026-12-01 Baking   bread (2).md", "Chronicles/person/Ben.md")
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(got["Records/ideas/Idea.csv"], "\ufeff"))).ReadAll()
	must(t, err)
	slices.SortFunc(rows[1:], func(a, b []string) int { return strings.Compare(a[1], b[1]) })
	if len(rows) != 3 || !slices.Equal(rows[0], []string{"Id", "title", "keeper", "stage", "sketch", "Made by", "Made at", "Changed at"}) ||
		!slices.Equal(rows[1][1:6], []string{"'=HYPERLINK(1)", "max", "Just begun", "max.txt", "max"}) {
		t.Fatalf("%q", rows)
	}
	if n := strings.Count(got["Records/ideas/Idea.json"], "\n"); n != 2 || strings.Contains(fmt.Sprint(got), "Hers alone") {
		t.Fatalf("%d records: %s", n, got["Records/ideas/Idea.json"])
	}
	if got["Files/ideas/Idea/=HYPERLINK(1)/max.txt"] != "by max.txt" || !strings.Contains(got["Documents/Handbook/Ovens.md"], "About Ovens") || !strings.Contains(got["Chats/2026-12-01 Baking   bread.md"], "With heat.") {
		t.Fatalf("%q", got)
	}
	if strings.Contains(fmt.Sprint(got), "From Google.") || strings.Contains(fmt.Sprint(got), "Olive's secret") {
		t.Fatal("a chat holds what is not to be kept, or somebody else's")
	}

	// Everything the Owner may read: Max's private idea is not of it
	got = f.take(olive, false)
	if s := got["Records/ideas/Idea.json"]; strings.Contains(s, "Max's alone") || !strings.Contains(s, "Hers alone") || strings.Count(s, "\n") != 2 {
		t.Fatalf("the Owner's ideas: %s", s)
	}
	for _, n := range []string{"Volumes/Notes/Plans/Year.md", "Documents/Handbook.md", "Documents/Handbook/Ovens.md", "Files/ideas/Idea/Hers alone/olive.txt", "Chronicles/person/Ben.md"} {
		if _, ok := got[n]; !ok {
			t.Errorf("%s is not among %q", n, slices.Sorted(maps.Keys(got)))
		}
	}
	if s := fmt.Sprint(slices.Sorted(maps.Keys(got))); strings.Contains(s, "index.json") || strings.Contains(s, "Notes/pages") {
		t.Fatal(s)
	}
}

// Many records are written without being held in memory.
func TestMany(t *testing.T) {
	f := setup(t)
	f.ok(0, "entity.create", "row", map[string]any{"name": "Row", "fields": []any{map[string]any{"name": "text", "type": "text"}}})
	f.ok(0, "entity.publish", "row", map[string]any{"rev": 1})
	f.ok(max, "record.create", "", map[string]any{"entity": "row", "values": map[string]any{"text": "first"}})
	kv, err := f.p.Bucket(context.Background(), 1, data.Projector)
	must(t, err)
	const n = 100000
	long := strings.Repeat("words ", 170) // 100 MB in all
	for i := range n {
		v, _ := json.Marshal(live.Projected{Stream: "s", Seq: 1, Value: json.RawMessage(fmt.Sprintf(`{"_id":"r%d","_createdBy":4,"text":%q}`, i, long))})
		_, err := f.js.PublishMsgAsync(&nats.Msg{Subject: fmt.Sprintf("$KV.%s.row.r%d", kv.Bucket(), i), Data: v})
		must(t, err)
	}
	<-f.js.PublishAsyncComplete()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	before, most, stop := m.HeapAlloc, uint64(0), make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Millisecond):
				runtime.GC() // what is held, not what is left to collect
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				if m.HeapAlloc > most {
					most = m.HeapAlloc
				}
			}
		}
	}()
	e := identity.Export{TenantID: 1, UserID: max, Mine: true, State: identity.ExportWaiting, AskedAt: time.Now().UTC()}
	must(t, f.db.Create(&e).Error)
	mk := &takeout.Maker{DB: f.db, Registry: f.reg, JetStream: func(context.Context, uint64) (jetstream.JetStream, error) { return f.js, nil }}
	start := time.Now()
	must(t, mk.Sweep(context.Background()))
	close(stop)
	must(t, f.db.First(&e, e.ID).Error)
	t.Logf("%d records in %s, %d MB more at most", e.Items, time.Since(start), (most-min(most, before))>>20)
	if e.Items < n+1 || e.State != identity.ExportReady {
		t.Fatalf("%+v", e)
	}
	if most > before+90<<20 { // NATS and its cache are in this process too
		t.Errorf("%d MB held", (most-before)>>20)
	}
}
