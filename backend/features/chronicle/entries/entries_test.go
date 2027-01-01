package entries_test

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/entries"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	chronicleimpl "github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice/impl"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/changes"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"
)

// index is the entries table in memory.
type index struct {
	mu   sync.Mutex
	rows map[uint64]chronicle.Row
}

func (m *index) Settle(context.Context, string, int) error { return nil }
func (m *index) Dimensions() int                           { return 2 }
func (m *index) Put(_ context.Context, r chronicle.Row) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[r.EntryID] = r
	return nil
}
func (m *index) Delete(_ context.Context, id uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, id)
	return nil
}
func (m *index) Hashes(context.Context) (map[uint64]string, error) { return nil, nil }
func (m *index) VectorSearch(context.Context, chronicle.Owner, []float32, int) ([]chronicle.Match, error) {
	return nil, nil
}
func (m *index) KeywordSearch(context.Context, chronicle.Owner, string, int) ([]chronicle.Match, error) {
	return nil, nil
}

func (m *index) has(id string) bool {
	n, _ := strconv.ParseUint(id, 10, 64)
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.rows[n]
	return ok
}

type embedder struct{ embedservice.Service }

func (embedder) Embed(a embedservice.EmbedArgs) embedservice.EmbedResponse {
	out := embedservice.EmbedResponse{Common: features.OK()}
	for range a.Texts {
		out.Vectors = append(out.Vectors, []float32{1, 0})
	}
	return out
}
func (embedder) Describe(embedservice.DescribeArgs) embedservice.DescribeResponse {
	return embedservice.DescribeResponse{Common: features.OK(), Model: "m"}
}

type stack struct {
	t       *testing.T
	s       chronicleservice.Service
	index   *index
	deps    changes.Deps
	bus     *bus.Bus
	gdb     *gorm.DB
	changes *chronicle.Changes
}

func user(id uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: 1}}
}

func start(t *testing.T) *stack {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, append(chronicle.Models(), conversation.Models()...)...); err != nil {
		t.Fatal(err)
	}
	f := &stack{t: t, index: &index{rows: map[uint64]chronicle.Row{}}, gdb: gdb, changes: chronicle.NewChanges()}
	f.s = chronicleimpl.CreateService(chronicleimpl.WithDB(gdb), chronicleimpl.WithStore(f.index), chronicleimpl.WithEmbedder(embedder{}), chronicleimpl.WithChanges(f.changes))
	reg := extensions.NewRegistry()
	var d entries.Deps
	entries.Contribute(reg, func() entries.Deps { return d })
	srv := natsd.StartTest(t)
	p := project.New(srv.JS(), reg)
	t.Cleanup(p.Close)
	d = entries.Deps{Entries: f.s, Projections: p, Changes: f.changes}
	f.bus = bus.New(p)
	f.deps = changes.Deps{Bus: f.bus, Reg: reg, Records: data.Deps{Projections: p, Bus: f.bus}, Areas: map[live.Area]changes.Area{live.AreaMemory: entries.Area(func() entries.Deps { return d })},
		JetStream: func(ctx context.Context, tenant uint64) (jetstream.JetStream, error) {
			return p.JetStreamFor(ctx, tenant)
		},
		TenantName: func(context.Context, uint64) string { return "Home" }}
	return f
}

func (f *stack) preview(who uint64, command string, args any) changes.Preview {
	f.t.Helper()
	raw, _ := json.Marshal(args)
	p, fail := changes.Show(user(who), f.deps, changes.PreviewArgs{Title: "Remember", Commands: []changes.Command{{Command: command, Args: raw}}})
	if fail != nil {
		f.t.Fatalf("%s: %+v", command, fail)
	}
	return p
}

func (f *stack) apply(who uint64, p changes.Preview) changes.Applied {
	f.t.Helper()
	if p.Status != "ready" {
		f.t.Fatalf("not ready: %+v", p)
	}
	a, fail := changes.Apply(user(who), f.deps, changes.ApplyArgs{Preview: p.ID, Summary: p.Summary})
	if fail != nil {
		f.t.Fatalf("apply: %+v", fail)
	}
	return a
}

func (f *stack) back(who uint64, request string) changes.Preview {
	f.t.Helper()
	p, fail := changes.TakeBack(user(who), f.deps, changes.TakeBackArgs{Request: request})
	if fail != nil {
		f.t.Fatalf("take back: %+v", fail)
	}
	return p
}

func (f *stack) get(who uint64, id string) (chronicle.Entry, []chronicle.EntryLink, bool) {
	n, _ := strconv.ParseUint(id, 10, 64)
	r := f.s.Get(chronicleservice.GetArgs{ServiceArgs: user(who), ID: n})
	return r.Entry, r.Links, r.Common.Code == http.StatusOK
}

func (f *stack) indexed(id string, want bool) {
	f.t.Helper()
	for end := time.Now().Add(5 * time.Second); f.index.has(id) != want; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			f.t.Fatalf("entry %s in the index: %v", id, !want)
		}
	}
}

func refused(t *testing.T, p changes.Preview, part string) {
	t.Helper()
	if p.Status != "refused" || !strings.Contains(p.Problems[0].Message, part) {
		t.Fatalf("want a refusal with %q: %+v", part, p)
	}
}

func fieldOf(p changes.Preview, name string) changes.Field {
	for _, f := range p.Changes[0].Fields {
		if f.Field == name {
			return f
		}
	}
	return changes.Field{}
}

type m = map[string]any

// The service is one for the process, so both share it.
func TestEntries(t *testing.T) {
	f := start(t)
	defer testRevision(t, f) // the service is one for the whole run
	t.Run("remember", func(t *testing.T) { remember(t, f) })
	t.Run("refused", func(t *testing.T) { refuses(t, f) })
	t.Run("deleted", func(t *testing.T) { deletes(t, f) })
}

func deletes(t *testing.T, f *stack) {
	const dana = 27
	p := f.preview(dana, entries.Create, m{"type": "note", "title": "Invoices", "shortSummary": "On the first.", "active": true})
	id := p.Changes[0].ID
	f.apply(dana, p)

	// One with something under it stays
	p = f.preview(dana, entries.Create, m{"type": "note", "title": "Northwind", "shortSummary": "On the fifteenth.", "parent": id, "active": true})
	under := p.Changes[0].ID
	f.apply(dana, p)
	refused(t, f.preview(dana, entries.Delete, m{"entry": id}), "others are under it")
	refused(t, f.preview(28, entries.Delete, m{"entry": under}), "no such entry")

	// The other goes, also from the index, and comes back as it was
	p = f.preview(dana, entries.Delete, m{"entry": under})
	if !strings.Contains(p.Summary, `deletes 1 Chronicle ("Northwind")`) {
		t.Fatalf("shown %+v", p)
	}
	gone := f.apply(dana, p)
	if _, _, ok := f.get(dana, under); ok {
		t.Fatal("still there")
	}
	f.indexed(under, false)
	f.apply(dana, f.back(dana, gone.Request))
	if e, _, ok := f.get(dana, under); !ok || e.Status != chronicle.StatusActive || e.ShortSummary != "On the fifteenth." || strconv.FormatUint(e.ParentID, 10) != id {
		t.Fatalf("back %+v", e)
	}

	// What a command could not put back whole is the person's to delete
	n, _ := strconv.ParseUint(under, 10, 64)
	if r := f.s.Share(chronicleservice.ShareArgs{ServiceArgs: user(dana), ID: n, Target: chronicle.SharedTenant}); r.Common.Code >= 300 {
		t.Fatal(r.Common)
	}
	refused(t, f.preview(dana, entries.Delete, m{"entry": under}), "it is shared")
}

func remember(t *testing.T, f *stack) {
	const dana = 7

	// A new one is shown, then made, and waits to be accepted
	p := f.preview(dana, entries.Create, m{"type": "event", "title": "Moved to Leeds", "shortSummary": "We moved in May.", "fields": m{"date": "2026-05-02"}})
	if p.Summary != `In Home: makes 1 proposed Chronicle ("Moved to Leeds"); deletes nothing` || p.Changes[0].Name != "Moved to Leeds" || fieldOf(p, "date").After != "2026-05-02" || !strings.Contains(fieldOf(p, "Use").After, "once this person accepts it") {
		t.Fatalf("shown %+v", p)
	}
	id := p.Changes[0].ID
	if _, _, ok := f.get(dana, id); ok {
		t.Fatal("a preview made it")
	}
	made := f.apply(dana, p)
	if again := f.apply(dana, p); !again.Already {
		t.Fatalf("applied twice: %+v", again)
	}
	e, _, ok := f.get(dana, id)
	if !ok || e.Status != chronicle.StatusProposed || e.ShortSummary != "We moved in May." || e.OwnerID != dana {
		t.Fatalf("made %+v", e)
	}

	// An active one is told apart, and the index follows
	p = f.preview(dana, entries.Create, m{"type": "note", "title": "Office", "shortSummary": "In Leeds.", "active": true, "related": []string{id}})
	if !strings.Contains(p.Summary, "makes 1 active Chronicle") || !strings.Contains(fieldOf(p, "Related to").After, "Moved to Leeds") {
		t.Fatalf("shown %+v", p)
	}
	office := p.Changes[0].ID
	f.apply(dana, p)
	f.indexed(office, true)
	if _, links, _ := f.get(dana, office); len(links) != 1 {
		t.Fatalf("links %+v", links)
	}

	// A change shows old and new, and changes nothing else
	p = f.preview(dana, entries.Update, m{"entry": office, "shortSummary": "In Leeds, on Park Row.", "unrelated": []string{id}})
	if got := fieldOf(p, "Short summary"); got.Before != "In Leeds." || got.After != "In Leeds, on Park Row." || !strings.Contains(p.Summary, `changes 1 Chronicle ("Office")`) {
		t.Fatalf("shown %+v", p)
	}
	changed := f.apply(dana, p)
	e, links, _ := f.get(dana, office)
	if e.ShortSummary != "In Leeds, on Park Row." || e.Title != "Office" || len(links) != 0 || e.Status != chronicle.StatusActive {
		t.Fatalf("changed %+v %+v", e, links)
	}

	// Taken back it is as it was, but for what a person changed elsewhere in it
	title := "The office"
	f.s.Change(chronicleservice.ChangeArgs{ServiceArgs: user(dana), ID: e.ID, Title: &title})
	f.apply(dana, f.back(dana, changed.Request))
	e, links, _ = f.get(dana, office)
	if e.ShortSummary != "In Leeds." || e.Title != title || len(links) != 1 {
		t.Fatalf("taken back %+v %+v", e, links)
	}

	// What was made goes, and the taking back can itself be taken back
	undone := f.apply(dana, f.back(dana, made.Request))
	if _, _, ok := f.get(dana, id); ok {
		t.Fatal("still there")
	}
	f.indexed(id, false)
	f.apply(dana, f.back(dana, undone.Request))
	if e, _, ok := f.get(dana, id); !ok || e.Status != chronicle.StatusProposed || !strings.Contains(e.Fields, "2026-05-02") {
		t.Fatalf("made again %+v", e)
	}
}

func refuses(t *testing.T, f *stack) {
	const dana, sam = 17, 18
	make1 := func(who uint64, in chronicleservice.EntryInput) string {
		r := f.s.Create(chronicleservice.CreateArgs{ServiceArgs: user(who), EntryInput: in})
		if r.Common.Code >= 300 {
			t.Fatal(r.Common)
		}
		return strconv.FormatUint(r.Entry.ID, 10)
	}
	mine := make1(dana, chronicleservice.EntryInput{Type: "note", Title: "Mine", ShortSummary: "One."})
	theirs := make1(sam, chronicleservice.EntryInput{Type: "note", Title: "Theirs", ShortSummary: "Secret plan."})
	n, _ := strconv.ParseUint(theirs, 10, 64)
	if r := f.s.Share(chronicleservice.ShareArgs{ServiceArgs: user(sam), ID: n, Target: chronicle.SharedTenant}); r.Common.Code >= 300 {
		t.Fatal(r.Common)
	}
	if _, _, ok := f.get(dana, theirs); !ok {
		t.Fatal("the shared entry cannot be read")
	}

	// Another's shared entry, and one in a book, are not told of
	chronicle.SetProjectAccess(func(context.Context, features.Principal) []chronicle.ProjectGrant {
		return []chronicle.ProjectGrant{{Scope: "project:9", Write: true}}
	})
	t.Cleanup(func() { chronicle.SetProjectAccess(nil) })
	book := make1(dana, chronicleservice.EntryInput{Type: "note", Title: "The heir", Scope: "project:9"})
	for _, other := range []string{theirs, book, "12"} {
		p := f.preview(dana, entries.Update, m{"entry": other, "title": "Changed"})
		refused(t, p, "no such entry")
		if raw, _ := json.Marshal(p); strings.Contains(string(raw), "Secret") || strings.Contains(string(raw), "heir") {
			t.Fatalf("told of it: %s", raw)
		}
		refused(t, f.preview(dana, entries.Update, m{"entry": mine, "related": []string{other}}), "no such entry")
		refused(t, f.preview(dana, entries.Create, m{"type": "note", "title": "x", "shortSummary": "x", "parent": other}), "no such entry")
	}

	// One switched off for AI is refused to a connected program, not to the
	// person; naming it says only its id
	off, _ := strconv.ParseUint(mine, 10, 64)
	chronicle.SetSwitched(func(features.ServiceArgs) (map[uint64]bool, error) { return map[uint64]bool{off: true}, nil })
	t.Cleanup(func() { chronicle.SetSwitched(nil) })
	program := func(command string, args any) changes.Preview {
		who, raw := user(dana), []byte(nil)
		who.Ctx = dataclass.ForModel(who.Ctx)
		raw, _ = json.Marshal(args)
		p, fail := changes.Show(who, f.deps, changes.PreviewArgs{Title: "Remember", Commands: []changes.Command{{Command: command, Args: raw}}})
		if fail != nil {
			t.Fatalf("%s: %+v", command, fail)
		}
		if raw, _ := json.Marshal(p); strings.Contains(string(raw), "Mine") || strings.Contains(string(raw), "One.") {
			t.Errorf("told of it: %s", raw)
		}
		return p
	}
	refused(t, program(entries.Update, m{"entry": mine, "title": "Changed"}), "switched off")
	refused(t, program(entries.Create, m{"type": "note", "title": "x", "shortSummary": "x", "parent": mine}), "switched off")
	if p := f.preview(dana, entries.Update, m{"entry": mine, "title": "Changed"}); p.Status != "ready" {
		t.Errorf("for the person: %+v", p)
	}
	chronicle.SetSwitched(nil)

	p := f.preview(dana, entries.Create, m{"type": "recipe", "title": "x", "shortSummary": "x"})
	refused(t, p, `no entry type "recipe"`)
	if !strings.Contains(p.Problems[0].Fix, "note") {
		t.Fatalf("no types named: %+v", p.Problems)
	}
	refused(t, f.preview(dana, entries.Create, m{"type": "event", "title": "x", "shortSummary": "x", "fields": m{"order": "third"}}), "order")

	// Changed by a person since the preview, it is not made
	p = f.preview(dana, entries.Update, m{"entry": mine, "shortSummary": "Two."})
	e, _, _ := f.get(dana, mine)
	three := "Three."
	f.s.Change(chronicleservice.ChangeArgs{ServiceArgs: user(dana), ID: e.ID, ShortSummary: &three})
	if _, fail := changes.Apply(user(dana), f.deps, changes.ApplyArgs{Preview: p.ID, Summary: p.Summary}); fail == nil || fail.ErrorCode != changes.CodeStale {
		t.Fatalf("made over a person's change: %+v", fail)
	}

	// Nor taken back over one
	p = f.preview(dana, entries.Update, m{"entry": mine, "shortSummary": "Four."})
	done := f.apply(dana, p)
	f.s.Change(chronicleservice.ChangeArgs{ServiceArgs: user(dana), ID: e.ID, ShortSummary: &three})
	refused(t, f.back(dana, done.Request), "was changed since")

	// A shared one of one's own is said to be, and twice in one is refused
	f.s.Share(chronicleservice.ShareArgs{ServiceArgs: user(dana), ID: e.ID, Target: chronicle.SharedTenant})
	if p = f.preview(dana, entries.Update, m{"entry": mine, "title": "Ours"}); !strings.Contains(p.Summary, "shared Chronicle") {
		t.Fatalf("sharing is not told: %+v", p)
	}
	raw, _ := json.Marshal(m{"entry": mine, "title": "Ours"})
	raw2, _ := json.Marshal(m{"entry": mine, "shortSummary": "Five."})
	twice, _ := changes.Show(user(dana), f.deps, changes.PreviewArgs{Title: "x", Commands: []changes.Command{{Command: entries.Update, Args: raw}, {Command: entries.Update, Args: raw2}}})
	refused(t, twice, "once")

	// Sent straight, as the chat's tool does, it is written too; an agent has none
	res := f.bus.Execute(bus.Request{ServiceArgs: user(dana), ID: "direct-1", Type: entries.Update, Args: raw})
	if res.Common.Code >= 300 {
		t.Fatal(res)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if e, _, _ := f.get(dana, mine); e.Title == "Ours" {
			break
		} else if time.Now().After(end) {
			t.Fatalf("not written: %+v", e)
		}
	}
	agent := user(dana)
	agent.Principal = features.AgentPrincipal(1, 99, dana)
	if res := f.bus.Execute(bus.Request{ServiceArgs: agent, ID: "direct-2", Type: entries.Update, Args: raw}); res.Common.Code < 300 {
		t.Fatal("an agent changed a Chronicle")
	}
}
