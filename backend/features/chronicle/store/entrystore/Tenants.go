package entrystore

import (
	"context"
	"fmt"
	"maps"

	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/db/lancetable"
)

// Tenants implements chronicle.Store over one entries table per tenant and
// embedding model (lancetable, forge 099-073), each in the tenant's own
// LanceDB directory (db.TenantDir), opened when first used. Writes and searches go to the row's or owner's tenant; Hashes and
// Delete, which name no tenant, cover every tenant with a directory.
type Tenants struct {
	*lancetable.Tenants[*Store]
}

// OpenTenants keeps the tenants' entries tables under root (the LanceDB
// root, <data-dir>/lancedb), of the embedding model current gives.
func OpenTenants(root string, current lancetable.Current) *Tenants {
	return &Tenants{lancetable.NewTenants(root, current, Open)}
}

// Dimensions are those of the embedding model in use, 0 when it can't be
// told.
func (t *Tenants) Dimensions() int {
	model, err := t.Current(context.Background())
	if err != nil {
		return 0
	}
	return model.Dimensions
}

// Settle drops every tenant's entries of other models than the one named,
// once they are all embedded with it (chronicle.Settler).
func (t *Tenants) Settle(ctx context.Context, model string, dimensions int) error {
	tenants, err := db.TenantDirs(t.Root())
	if err != nil {
		return err
	}
	for _, id := range tenants {
		if err := t.Tenants.Settle(ctx, id, lancetable.Model{Name: model, Dimensions: dimensions}); err != nil {
			return err
		}
	}
	return nil
}

func (t *Tenants) Put(ctx context.Context, row chronicle.Row) error {
	s, err := t.For(ctx, row.TenantID)
	if err != nil {
		return err
	}
	if row.Model != "" && row.Model != s.model.Name {
		return fmt.Errorf("entrystore: the embedding model changed from %s to %s", row.Model, s.model.Name)
	}
	return s.Put(ctx, row)
}

func (t *Tenants) Delete(ctx context.Context, entryID uint64) error {
	stores, err := t.All(ctx)
	if err != nil {
		return err
	}
	for _, s := range stores {
		if err := s.Delete(ctx, entryID); err != nil {
			return err
		}
	}
	return nil
}

func (t *Tenants) Hashes(ctx context.Context) (map[uint64]string, error) {
	stores, err := t.All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[uint64]string{}
	for _, s := range stores {
		h, err := s.Hashes(ctx)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, h)
	}
	return out, nil
}

func (t *Tenants) VectorSearch(ctx context.Context, owner chronicle.Owner, vector []float32, k int) ([]chronicle.Match, error) {
	s, err := t.For(ctx, owner.TenantID)
	if err != nil {
		return nil, err
	}
	return s.VectorSearch(ctx, owner, vector, k)
}

func (t *Tenants) KeywordSearch(ctx context.Context, owner chronicle.Owner, query string, k int) ([]chronicle.Match, error) {
	s, err := t.For(ctx, owner.TenantID)
	if err != nil {
		return nil, err
	}
	return s.KeywordSearch(ctx, owner, query, k)
}
