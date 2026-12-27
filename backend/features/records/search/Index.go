package search

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/db/lancetable"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	"github.com/SgtFlame/foundation/backend/features/retrieval/fuse"
)

// Indexer is the follower that keeps a tenant's search table: every
// record event, and each publication that changes which fields are
// searched.
const (
	Indexer     = "records.search"
	DefsIndexer = "records.searchDefs"
)

// Embed embeds a text for search, as a document or as a query; an error
// (no key yet) leaves the text to keyword search.
type Embed func(args features.ServiceArgs, text, title string, query bool) ([]float32, error)

// Index is the records' search index, data.Searcher: a Store per tenant
// under the LanceDB root.
type Index struct {
	*lancetable.Tenants[*Store]
	embed Embed
	deps  func() data.Deps

	mu      sync.Mutex
	writing map[uint64]*sync.Mutex // one record of a tenant is indexed at a time, so the latest text wins
	subs    map[uint64]map[chan live.Position]struct{}
}

// ErrNoKey is Embed's error while there is no AI key to embed with: the
// texts wait for one, found by keywords.
var ErrNoKey = errors.New("there is no AI key to embed with")

// ErrRefused is Embed's error for a text the model policy keeps from the
// model: it is found by keywords, and nothing is missing.
var ErrRefused = errors.New("the model policy keeps this text from the embedding model")

// EmbedWith is the Embed of the service that service gives, which may be nil
// until the server has made it.
func EmbedWith(service func() embedservice.Service) Embed {
	return func(args features.ServiceArgs, text, title string, query bool) ([]float32, error) {
		s := service()
		if s == nil {
			return nil, errors.New("embedding is not ready")
		}
		purpose := embedservice.PurposeDocument
		if query {
			purpose = embedservice.PurposeQuery
		}
		args.Meta = args.Meta.WithFeature("records-search")
		resp := s.Embed(embedservice.EmbedArgs{ServiceArgs: args, Texts: []string{text}, Purpose: purpose, Title: title})
		switch {
		case resp.Common.ErrorCode == "provider_not_configured":
			return nil, ErrNoKey
		case resp.Common.ErrorCode == "model_not_allowed":
			return nil, ErrRefused
		case resp.Common.Code != http.StatusOK || len(resp.Vectors) == 0:
			return nil, fmt.Errorf("embedding failed with %d: %s", resp.Common.Code, resp.Common.Message)
		}
		return resp.Vectors[0], nil
	}
}

// New keeps the tenants' search tables under root (<data-dir>/lancedb), one
// per embedding model (lancetable, forge 099-073); embed may be nil, for
// keyword search alone.
func New(root string, current lancetable.Current, embed Embed, deps func() data.Deps) *Index {
	return &Index{Tenants: lancetable.NewTenants(root, current, Open), embed: embed, deps: deps, writing: map[uint64]*sync.Mutex{}, subs: map[uint64]map[chan live.Position]struct{}{}}
}

// Close closes every tenant's table.
func (x *Index) Close() { _ = x.Tenants.Close() }

// Follow starts the indexer in the principal's tenant.
func (x *Index) Follow(args features.ServiceArgs) error {
	d := x.deps()
	tenant := args.Principal.TenantID
	recs := fmt.Sprintf("evt.%d.%s.*.*.*", tenant, live.AreaRecords)
	if err := d.Projections.Follow(args.Context(), tenant, live.AreaRecords, Indexer, "Keeps the search table in step with records.", []string{recs}, x.indexEvent); err != nil {
		return err
	}
	defs := live.Target{Area: live.AreaDefinitions, Type: entities.TargetType, ID: "*"}.Subject(tenant, entities.EventPublished)
	return d.Projections.Follow(args.Context(), tenant, live.AreaDefinitions, DefsIndexer, "Rebuilds the search table when an entity type is published.", []string{defs}, x.republished)
}

// Changes sends the position of each change to tenant's table until ctx
// ends, which closes it.
func (x *Index) Changes(ctx context.Context, tenant uint64) <-chan live.Position {
	ch := make(chan live.Position, 16)
	x.mu.Lock()
	if x.subs[tenant] == nil {
		x.subs[tenant] = map[chan live.Position]struct{}{}
	}
	x.subs[tenant][ch] = struct{}{}
	x.mu.Unlock()
	go func() {
		<-ctx.Done()
		x.mu.Lock()
		delete(x.subs[tenant], ch)
		close(ch) // ends its reader; changed sends only under the lock
		x.mu.Unlock()
	}()
	return ch
}

func (x *Index) changed(tenant uint64, pos live.Position) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for ch := range x.subs[tenant] {
		select {
		case ch <- pos:
		default: // a run is coming anyway
		}
	}
}

func (x *Index) indexEvent(e live.Event) error {
	if e.Target.Type == data.CounterType {
		return nil
	}
	ctx := context.Background()
	d := x.deps()
	if err := data.WaitFolded(ctx, d, e.TenantID, e.Seq); err != nil {
		return err
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(e.TenantID)}
	t, problems := data.Entity(args, d.Projections, e.Target.Type)
	var et *records.EntityType
	if problems == nil {
		et = &t
	}
	changed, _, err := x.indexRecord(args, d, et, e.Target.Type, e.Target.ID, false)
	if err != nil {
		return err
	}
	if changed {
		x.changed(e.TenantID, live.Position{e.Stream: e.Seq})
	}
	return nil
}

// indexRecord brings one record's row up to date: removed when the record
// is gone or has nothing to search, written again when its text or the
// embedding model changed, or in any case with force. e is nil when the type
// has no published version. missed is why the row has no vector.
func (x *Index) indexRecord(args features.ServiceArgs, d data.Deps, e *records.EntityType, entity, id string, force bool) (changed bool, missed, err error) {
	ctx := args.Context()
	tenant := args.Principal.TenantID
	lock := x.lockOf(tenant)
	lock.Lock()
	defer lock.Unlock()
	s, err := x.For(ctx, tenant)
	if err != nil {
		return false, nil, err
	}
	key := data.Key(entity, id)
	var r data.Record
	if e != nil {
		v, ok, err := d.Projections.Get(ctx, tenant, data.Projector, key)
		if err != nil {
			return false, nil, err
		}
		if ok && v.Value != nil {
			_ = json.Unmarshal(v.Value, &r)
		}
	}
	text, title := "", ""
	if r != nil {
		text, title = records.SearchText(*e, r), records.TitleOf(*e, r)
	}
	if text == "" {
		had, err := s.Hash(ctx, key, false)
		if err != nil || had == "" {
			return false, nil, err
		}
		return true, nil, s.Delete(ctx, key)
	}
	sum := sha256.Sum256([]byte(title + "\n" + text))
	hash := hex.EncodeToString(sum[:8]) + "@" + s.model.Name
	// One closed to AI is not given to the embedding model, and loses the
	// vector it had (forge 81c-1)
	embed := x.embed
	if len(data.KeepOpen(args, d, entity, []data.Record{r})) == 0 {
		embed, hash = nil, hash+"@closed"
	}
	if !force {
		had, err := s.Hash(ctx, key, embed != nil)
		if err != nil {
			return false, nil, err
		}
		if had == hash {
			return false, nil, nil
		}
	}
	row := Row{Entity: entity, RecordID: id, Hash: hash, Title: title, Text: text}
	if embed != nil {
		if row.Vector, missed = embed(args, text, title, false); missed != nil {
			row.Vector = nil
			log.With("entity", entity).Debug(ctx, "record %s is searched by keywords only: %v", id, missed)
		}
		// Vectors go only into their own model's table, which the setting
		// may have changed from while this one was made
		if now, err := x.Current(ctx); err != nil || now != s.model {
			return false, nil, errors.Join(errModelChanged, err)
		}
	}
	return true, missed, s.Put(ctx, row)
}

var errModelChanged = errors.New("the embedding model has just changed")

func (x *Index) lockOf(tenant uint64) *sync.Mutex {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.writing[tenant] == nil {
		x.writing[tenant] = &sync.Mutex{}
	}
	return x.writing[tenant]
}

// maxMissed is how many records in a row may fail to be embedded before a
// reindex gives up: the model is busy or out of reach.
const maxMissed = 3

// Reindex embeds a tenant's records that have no vector or one of another
// model, in the background of what the indexer does. With force it embeds
// every searchable record again, so rows that were lost come back too. Once
// all are embedded, the tables of other models are dropped.
func (x *Index) Reindex(ctx context.Context, tenant uint64, force bool) error {
	d := x.deps()
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
	s, err := x.For(ctx, tenant)
	if err != nil {
		return err
	}
	stale, err := s.Stale(ctx, force)
	if err != nil {
		return err
	}
	if force {
		if stale, err = x.withLost(ctx, d, tenant, stale); err != nil {
			return err
		}
	}
	types := map[string]*records.EntityType{}
	missed, changed := 0, false
	var why error
	for _, r := range stale {
		if err := ctx.Err(); err != nil {
			return err
		}
		et, known := types[r.Entity]
		if !known {
			if t, problems := data.Entity(args, d.Projections, r.Entity); problems == nil {
				et = &t
			}
			types[r.Entity] = et
		}
		if et == nil {
			continue // deleted or not published now; its rows are left as they are
		}
		wrote, miss, err := x.indexRecord(args, d, et, r.Entity, r.RecordID, force)
		if err != nil {
			return err
		}
		changed = changed || wrote
		if miss == nil || errors.Is(miss, ErrRefused) {
			missed = 0
			continue
		}
		if errors.Is(miss, ErrNoKey) {
			return nil // a key set later reindexes
		}
		why = miss
		if missed++; missed == maxMissed {
			break
		}
	}
	if changed {
		x.changed(tenant, live.Position{})
	}
	if why != nil {
		return why
	}
	return x.Settle(ctx, tenant, s.model)
}

// ReindexAll reindexes every tenant tenants lists; the error is the first
// tenant's that has one, the others being reindexed all the same.
func (x *Index) ReindexAll(ctx context.Context, tenants func() ([]uint64, error), force bool) error {
	ids, err := tenants()
	if err != nil {
		return err
	}
	var first error
	for _, id := range ids {
		if err := x.Reindex(ctx, id, force); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Again looks again at the records that belong to Volumes, after one was
// closed to AI or opened (forge 81c-1): those it closed lose their vectors,
// and those it opened get them.
func (x *Index) Again(from features.ServiceArgs) error {
	ctx, tenant := from.Context(), from.Principal.TenantID
	d := x.deps()
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
	types, err := data.PublishedTypes(ctx, d, tenant)
	if err != nil {
		return err
	}
	changed := false
	for _, e := range types {
		if !data.InVolume(e) || !slices.ContainsFunc(e.Visible(), func(f records.Field) bool { return f.Searchable }) {
			continue
		}
		all, err := data.RecordsOf(d, tenant, e.ID)
		if err != nil {
			return err
		}
		for _, r := range all {
			var id string
			_ = json.Unmarshal(r[data.MetaID], &id)
			wrote, _, err := x.indexRecord(args, d, &e, e.ID, id, false)
			if err != nil {
				return err
			}
			changed = changed || wrote
		}
	}
	if changed {
		x.changed(tenant, live.Position{})
	}
	return nil
}

// withLost adds to rows the searchable records that have none.
func (x *Index) withLost(ctx context.Context, d data.Deps, tenant uint64, rows []Match) ([]Match, error) {
	for _, projector := range []string{entities.PublishedProjector, data.Projector} {
		if err := d.Projections.Settle(ctx, tenant, projector); err != nil {
			return nil, err
		}
	}
	types, err := data.PublishedTypes(ctx, d, tenant)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, r := range rows {
		seen[data.Key(r.Entity, r.RecordID)] = true
	}
	for _, e := range types {
		if !slices.ContainsFunc(e.Visible(), func(f records.Field) bool { return f.Searchable }) {
			continue
		}
		all, err := data.RecordsOf(d, tenant, e.ID)
		if err != nil {
			return nil, err
		}
		for _, r := range all {
			var id string
			if json.Unmarshal(r[data.MetaID], &id) == nil && !seen[data.Key(e.ID, id)] {
				rows = append(rows, Match{Entity: e.ID, RecordID: id})
			}
		}
	}
	return rows, nil
}

// republished indexes an entity type's records again when a publication
// changes which of its fields are searched.
func (x *Index) republished(e live.Event) error {
	var p entities.Publication
	if err := json.Unmarshal(e.Data, &p); err != nil {
		return fmt.Errorf("cannot read the publication: %w", err)
	}
	if !p.SearchChanged {
		return nil
	}
	ctx := context.Background()
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(e.TenantID)}
	s, err := x.For(ctx, e.TenantID)
	if err != nil {
		return err
	}
	if err := s.DeleteEntity(ctx, e.Target.ID); err != nil {
		return err
	}
	d := x.deps()
	all, err := data.RecordsOf(d, e.TenantID, e.Target.ID)
	if err != nil {
		return err
	}
	for _, r := range all {
		var id string
		_ = json.Unmarshal(r[data.MetaID], &id)
		if _, _, err := x.indexRecord(args, d, &p.Entity, e.Target.ID, id, false); err != nil {
			return err
		}
	}
	x.changed(e.TenantID, live.Position{})
	return nil
}

// Search ranks the tenant's records for a text. Toward keywords (the dial
// at 0 or below) only records with a keyword match are found, the vectors
// only ordering them; above 0, records near in meaning join them.
func (x *Index) Search(args features.ServiceArgs, q data.SearchQuery) ([]data.SearchHit, error) {
	ctx := args.Context()
	s, err := x.For(ctx, args.Principal.TenantID)
	if err != nil {
		return nil, err
	}
	if q.Like != "" {
		return like(ctx, s, q)
	}
	keyword, err := s.KeywordSearch(ctx, q.Entity, q.Text, q.Limit)
	if err != nil {
		return nil, err
	}
	var vector []Match
	if x.embed != nil && q.LexicalSemantic > -5 {
		if v, err := x.embed(args, q.Text, "", true); err == nil {
			if vector, err = s.VectorSearch(ctx, q.Entity, v, q.Limit); err != nil {
				return nil, err
			}
		}
	}
	weight := float64(max(-5, min(5, q.LexicalSemantic))+5) / 10
	fused := fuse.Fuse(vector, keyword, func(m Match) string { return m.Entity + "." + m.RecordID }, weight, fuse.DefaultK)
	out := make([]data.SearchHit, 0, len(fused))
	for _, f := range fused {
		if q.LexicalSemantic <= 0 && f.KeywordRank == 0 {
			continue
		}
		out = append(out, data.SearchHit{Entity: f.Item.Entity, ID: f.Item.RecordID, Score: f.Score})
	}
	return out, nil
}

// like ranks the records nearest to the one q.Like names, by its own row's
// vector, or by its title's words when it was not embedded.
func like(ctx context.Context, s *Store, q data.SearchQuery) ([]data.SearchHit, error) {
	row, ok, err := s.Get(ctx, data.Key(q.Entity, q.Like))
	if err != nil || !ok {
		return nil, err
	}
	var found []Match
	if row.Vector != nil {
		found, err = s.VectorSearch(ctx, q.Entity, row.Vector, q.Limit+1)
	} else {
		found, err = s.KeywordSearch(ctx, q.Entity, row.Title, q.Limit+1)
	}
	if err != nil {
		return nil, err
	}
	var out []data.SearchHit
	had := map[string]bool{q.Like: true} // two writers at once may leave a record two rows
	for _, m := range found {
		if !had[m.RecordID] {
			had[m.RecordID] = true
			out = append(out, data.SearchHit{Entity: m.Entity, ID: m.RecordID, Score: 1 / float64(fuse.DefaultK+len(out)+1)})
		}
	}
	return out, nil
}
