package search_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/db/lancetable"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	"github.com/SgtFlame/foundation/backend/features/records/search"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
)

const dims = 16

// queries counts the texts embedded to search with.
var queries atomic.Int64

// embed is a stand-in embedder: a unit vector of the text's hashed words.
func embed(_ features.ServiceArgs, text, _ string, query bool) ([]float32, error) {
	if query {
		queries.Add(1)
	}
	v := make([]float32, dims)
	for _, w := range strings.Fields(strings.ToLower(text)) {
		h := fnv.New32a()
		_, _ = h.Write([]byte(w))
		v[h.Sum32()%dims]++
	}
	var n float64
	for _, x := range v {
		n += float64(x * x)
	}
	if n == 0 {
		v[0], n = 1, 1
	}
	for i := range v {
		v[i] /= float32(math.Sqrt(n))
	}
	return v, nil
}

type fixture struct {
	t         *testing.T
	bus       *bus.Bus
	subs      *subscribe.Subscriptions
	index     *search.Index
	deps      data.Deps
	reg       *extensions.Registry
	n         atomic.Int64
	model     atomic.Pointer[lancetable.Model]
	embedding atomic.Pointer[search.Embed] // in place of embed
}

func setup(t *testing.T) *fixture {
	reg := extensions.NewRegistry()
	f := &fixture{t: t, reg: reg}
	f.model.Store(&lancetable.Model{Name: "words", Dimensions: dims})
	var entityDeps entities.Deps
	entities.Contribute(reg, func() entities.Deps { return entityDeps })
	data.Contribute(reg, func() data.Deps { return f.deps })
	search.Contribute(reg, func() *search.Index { return f.index })
	srv := natsd.StartTest(t)
	p := project.New(srv.JS(), reg)
	t.Cleanup(p.Close)
	f.bus, f.subs = bus.New(p), subscribe.New(p, reg)
	f.index = search.New(t.TempDir(), func(context.Context) (lancetable.Model, error) { return *f.model.Load(), nil }, func(args features.ServiceArgs, text, title string, query bool) ([]float32, error) {
		if e := f.embedding.Load(); e != nil {
			return (*e)(args, text, title, query)
		}
		return embed(args, text, title, query)
	}, func() data.Deps { return f.deps })
	t.Cleanup(f.index.Close)
	f.deps = data.Deps{Projections: p, Bus: f.bus, Search: f.index}
	entityDeps = entities.Deps{Projections: p, OnPublish: func(args features.ServiceArgs) error { return data.Follow(args, f.deps) }}
	return f
}

func as(user uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: features.LocalTenantID}}
}

func (f *fixture) ok(typ, target string, a any) bus.Result {
	f.t.Helper()
	raw, _ := json.Marshal(a)
	res := f.bus.Execute(bus.Request{ServiceArgs: as(1), ID: fmt.Sprintf("c%d", f.n.Add(1)), Type: typ, Target: target, Args: raw})
	if res.Common.Code >= 300 {
		f.t.Fatalf("%s: %s %+v", typ, res.Common.Message, res.Problems)
	}
	return res
}

// found is the ids a search finds for user.
func (f *fixture) found(user uint64, q data.SearchQuery) []string {
	f.t.Helper()
	res, err := data.SearchRecords(as(user), f.deps, q)
	if err != nil {
		f.t.Fatal(err)
	}
	var ids []string
	for _, r := range res.Records {
		var id string
		_ = json.Unmarshal(r[data.MetaID], &id)
		ids = append(ids, id)
	}
	return ids
}

// eventually waits until cond holds.
func (f *fixture) eventually(what string, cond func() bool) {
	f.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !cond(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			f.t.Fatalf("%s did not happen", what)
		}
	}
}

func doc(text string) map[string]any {
	return map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text}}}}}
}

func TestSearchFollowsTheRecords(t *testing.T) {
	f := setup(t)
	f.ok("entity.create", "page", map[string]any{"name": "Page", "fields": []any{
		map[string]any{"name": "title", "type": "text", "searchable": true},
		map[string]any{"name": "body", "type": "richText", "searchable": true},
		map[string]any{"name": "note", "type": "text"},
		map[string]any{"name": "owner", "type": "relation", "relation": map[string]any{"entity": "user"}},
	}})
	f.ok("entity.setAccess", "page", map[string]any{"access": map[string]any{"read": "record.owner == principal.user"}})
	f.ok("entity.publish", "page", map[string]any{"rev": 2})
	f.eventually("publishing", func() bool { _, problems := data.Entity(as(1), f.deps.Projections, "page"); return problems == nil })

	zebra := f.ok("record.create", "", map[string]any{"entity": "page", "values": map[string]any{"title": "Zebra crossing", "body": doc("black and white stripes"), "note": "giraffe", "owner": "1"}}).Target
	other := f.ok("record.create", "", map[string]any{"entity": "page", "values": map[string]any{"title": "Zebra of user 2", "owner": "2"}}).Target
	f.ok("record.create", "", map[string]any{"entity": "page", "values": map[string]any{"title": "Lion", "owner": "1"}})

	// A word in a searchable field finds the record, rich text included;
	// a field not marked searchable is not searched
	f.eventually("finding zebra", func() bool {
		return slices.Equal(f.found(1, data.SearchQuery{Entity: "page", Text: "zebra"}), []string{zebra})
	})
	if got := f.found(1, data.SearchQuery{Text: "stripes"}); !slices.Equal(got, []string{zebra}) {
		t.Errorf("stripes found %v", got)
	}
	if got := f.found(1, data.SearchQuery{Text: "giraffe"}); len(got) != 0 {
		t.Errorf("an unsearchable field was searched: %v", got)
	}
	// A filter keeps the hits whose fields match, as records.find's does
	// (forge 7o); it needs the entity type
	giraffe := &data.Filter{Field: "note", Op: "eq", Value: json.RawMessage(`"giraffe"`)}
	if got := f.found(1, data.SearchQuery{Entity: "page", Text: "zebra", Filter: giraffe}); !slices.Equal(got, []string{zebra}) {
		t.Errorf("zebra with note giraffe found %v", got)
	}
	if got := f.found(1, data.SearchQuery{Entity: "page", Text: "zebra", Filter: &data.Filter{Field: "note", Op: "eq", Value: json.RawMessage(`"okapi"`)}}); len(got) != 0 {
		t.Errorf("zebra with note okapi found %v", got)
	}
	if _, err := data.SearchRecords(as(1), f.deps, data.SearchQuery{Text: "zebra", Filter: giraffe}); err == nil {
		t.Error("a filter without an entity type was taken")
	}
	// The row rule hides user 2's page from user 1, and user 1's from 2
	if got := f.found(2, data.SearchQuery{Text: "zebra"}); !slices.Equal(got, []string{other}) {
		t.Errorf("user 2 found %v", got)
	}
	// Toward meaning, records without the word may join it
	if got := f.found(1, data.SearchQuery{Text: "zebra", LexicalSemantic: 5}); !slices.Contains(got, zebra) {
		t.Errorf("a semantic search found %v", got)
	}

	// Like a record: those nearest to it, itself left out, with no text
	// embedded, and nothing for who may not read it (forge 73b-2)
	stripes := f.ok("record.create", "", map[string]any{"entity": "page", "values": map[string]any{"title": "Zebra crossing at night", "body": doc("black and white stripes"), "owner": "1"}}).Target
	f.eventually("indexing it", func() bool {
		return slices.Contains(f.found(1, data.SearchQuery{Entity: "page", Text: "night"}), stripes)
	})
	asked := queries.Load()
	if got := f.found(1, data.SearchQuery{Entity: "page", Like: zebra}); len(got) != 2 || got[0] != stripes {
		t.Errorf("like zebra found %v", got)
	}
	if queries.Load() != asked {
		t.Error("finding records like another embedded a text")
	}
	if got := f.found(2, data.SearchQuery{Entity: "page", Like: zebra}); len(got) != 0 {
		t.Errorf("user 2 found %v like a page hidden from them", got)
	}
	if _, err := data.SearchRecords(as(1), f.deps, data.SearchQuery{Like: zebra}); err == nil {
		t.Error("records like another were sought without its entity type")
	}
	f.ok("record.delete", stripes, map[string]any{"entity": "page"})
	f.eventually("forgetting it", func() bool { return len(f.found(1, data.SearchQuery{Entity: "page", Text: "night"})) == 0 })

	// A live search sees the record leave when the word does
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sink := &listSink{}
	a := as(1)
	a.Ctx = ctx
	if fail := f.subs.Open(subscribe.OpenArgs{ServiceArgs: a, Query: "records.search", Params: json.RawMessage(`{"entity":"page","text":"zebra"}`), Sink: sink}); fail != nil {
		t.Fatal(fail.Message)
	}
	f.eventually("the live search's snapshot", func() bool { return slices.Equal(sink.ids(), []string{"page." + zebra}) })

	f.ok("record.update", zebra, map[string]any{"entity": "page", "set": map[string]any{"title": "Pedestrian crossing"}})
	f.eventually("losing zebra", func() bool { return len(f.found(1, data.SearchQuery{Entity: "page", Text: "zebra"})) == 0 })
	f.eventually("the live search's remove", func() bool { return len(sink.ids()) == 0 })
	if got := f.found(1, data.SearchQuery{Text: "pedestrian"}); !slices.Equal(got, []string{zebra}) {
		t.Errorf("the new word found %v", got)
	}
	// And joins it again when a record gains it
	lion := f.ok("record.create", "", map[string]any{"entity": "page", "values": map[string]any{"title": "Zebra-striped lion", "owner": "1"}}).Target
	f.eventually("the live search's insert", func() bool { return slices.Equal(sink.ids(), []string{"page." + lion}) })

	// A deleted record is not found
	f.ok("record.delete", lion, map[string]any{"entity": "page"})
	f.eventually("forgetting a deleted record", func() bool { return len(f.found(1, data.SearchQuery{Text: "lion"})) == 1 })
	// Until taking the deletion back makes it again (forge 77b-2)
	f.ok(data.PutBackCommand, lion, map[string]any{"entity": "page", "exists": true, "values": map[string]any{"title": "Zebra-striped lion", "owner": "1"}})
	f.eventually("finding it again", func() bool { return slices.Contains(f.found(1, data.SearchQuery{Entity: "page", Text: "zebra"}), lion) })

	// Records are a retrieval source chat searches only when switched on
	var src retrieval.Source
	for _, s := range retrieval.Sources.All(f.reg) {
		if s.ID == search.SourceID {
			src = s
		}
	}
	if !src.Optional {
		t.Fatalf("the records source is not optional: %+v", src)
	}
	segs, err := src.KeywordSearch(as(1).CallContext(), "pedestrian", 5, retrieval.Filter{})
	if err != nil || len(segs) != 1 || segs[0].Location.RecordID != zebra || !strings.Contains(segs[0].Title, "Pedestrian crossing") {
		t.Errorf("the source found %+v (%v)", segs, err)
	}
	if segs, _ := src.KeywordSearch(as(2).CallContext(), "pedestrian", 5, retrieval.Filter{}); len(segs) != 0 {
		t.Errorf("the source showed user 2 a hidden record: %+v", segs)
	}
}

// listSink keeps a live list's keys in order.
type listSink struct {
	mu   sync.Mutex
	keys []string
}

func (s *listSink) ids() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.keys)
}

func (s *listSink) Snapshot(d any, _ live.Position) {
	raw, _ := json.Marshal(d)
	var res data.SearchResult
	_ = json.Unmarshal(raw, &res)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = nil
	for _, r := range res.Records {
		var id, entity string
		_ = json.Unmarshal(r[data.MetaID], &id)
		_ = json.Unmarshal(r[data.MetaEntity], &entity)
		s.keys = append(s.keys, entity+"."+id)
	}
}

func (s *listSink) Change(d live.Delta, _ live.Position) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch d.Op {
	case "insert":
		s.keys = slices.Insert(s.keys, *d.Index, d.Key)
	case "remove":
		s.keys = slices.DeleteFunc(s.keys, func(k string) bool { return k == d.Key })
	case "move":
		s.keys = slices.DeleteFunc(s.keys, func(k string) bool { return k == d.Key })
		s.keys = slices.Insert(s.keys, *d.Index, d.Key)
	}
}

func (s *listSink) Failed(resp features.ServiceResponse) { panic(resp.Message) }

// Who reads the changes stops when their context ends: a reader left
// waiting kept its whole page in memory (forge 72f-2).
func TestChangesEnd(t *testing.T) {
	x := search.New(t.TempDir(), lancetable.Fixed(lancetable.Model{}), nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	ch := x.Changes(ctx, 1)
	cancel()
	select {
	case _, open := <-ch:
		if open {
			t.Fatal("a change nobody made")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still open")
	}
}

// Switching the embedding model finds records by keywords at once, and by
// meaning again once Reindex has gone through them, also when the new model
// makes vectors of another size or answers late (forge 099-073).
func TestSwitchingTheEmbeddingModel(t *testing.T) {
	f := setup(t)
	f.ok("entity.create", "page", map[string]any{"name": "Page", "fields": []any{map[string]any{"name": "title", "type": "text", "searchable": true}}})
	f.ok("entity.publish", "page", map[string]any{"rev": 1})
	f.eventually("publishing", func() bool { _, problems := data.Entity(as(1), f.deps.Projections, "page"); return problems == nil })
	add := func(title string) string {
		return f.ok("record.create", "", map[string]any{"entity": "page", "values": map[string]any{"title": title}}).Target
	}
	byMeaning := func(text string) []string {
		return f.found(1, data.SearchQuery{Entity: "page", Text: text, LexicalSemantic: 5})
	}
	zebra := add("Zebra crossing")
	f.eventually("finding zebra", func() bool { return slices.Contains(byMeaning("zebra"), zebra) })

	// Another model, of another size, that is out of reach
	const wide = 24
	var calls atomic.Int64
	down := search.Embed(func(features.ServiceArgs, string, string, bool) ([]float32, error) {
		calls.Add(1)
		return nil, errors.New("out of reach")
	})
	f.embedding.Store(&down)
	f.model.Store(&lancetable.Model{Name: "wide", Dimensions: wide})
	if got := f.found(1, data.SearchQuery{Entity: "page", Text: "zebra"}); !slices.Equal(got, []string{zebra}) {
		t.Fatalf("by keywords at once: %v", got)
	}
	lion := add("Lion")
	f.eventually("finding lion by keywords", func() bool {
		return slices.Equal(f.found(1, data.SearchQuery{Entity: "page", Text: "lion"}), []string{lion})
	})
	ctx := context.Background()
	if err := f.index.Reindex(ctx, features.LocalTenantID, false); err == nil || !strings.Contains(err.Error(), "out of reach") {
		t.Fatalf("a reindex that could not embed: %v", err)
	}

	// It answers: only what has no vector of it is embedded
	calls.Store(0)
	up := search.Embed(func(args features.ServiceArgs, text, title string, query bool) ([]float32, error) {
		calls.Add(1)
		v, err := embed(args, text, title, query)
		return append(v, make([]float32, wide-dims)...), err
	})
	f.embedding.Store(&up)
	for _, want := range []int64{2, 0} {
		calls.Store(0)
		if err := f.index.Reindex(ctx, features.LocalTenantID, false); err != nil || calls.Load() != want {
			t.Fatalf("reindex: %d embedded, not %d; %v", calls.Load(), want, err)
		}
	}
	if got := byMeaning("zebra"); !slices.Contains(got, zebra) {
		t.Fatalf("by meaning again: %v", got)
	}
	calls.Store(0)
	if err := f.index.Reindex(ctx, features.LocalTenantID, true); err != nil || calls.Load() != 2 {
		t.Fatalf("everything again: %d embedded, %v", calls.Load(), err)
	}

	// Back to a model of the first one's size: its vectors are not the first's
	f.embedding.Store(nil)
	f.model.Store(&lancetable.Model{Name: "words-2", Dimensions: dims})
	if err := f.index.Reindex(ctx, features.LocalTenantID, false); err != nil {
		t.Fatal(err)
	}
	if got := byMeaning("lion"); !slices.Contains(got, lion) {
		t.Fatalf("by meaning: %v", got)
	}
}
