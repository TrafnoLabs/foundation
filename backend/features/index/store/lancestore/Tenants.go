package lancestore

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/db/lancetable"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
)

// Tenants keeps each tenant's chunks in its own LanceDB directory (forge
// 68s-1), a table per embedding model (lancetable, forge 099-073).
type Tenants struct {
	*lancetable.Tenants[*Store]
}

// OpenTenants keeps the tenants' chunk tables under root (the LanceDB root,
// <data-dir>/lancedb), of the embedding model current gives.
func OpenTenants(root string, current lancetable.Current) *Tenants {
	return &Tenants{lancetable.NewTenants(root, current, Open)}
}

// For opens tenant's table of the model in use, creating it on first use.
func (t *Tenants) For(ctx context.Context, tenant uint64) (indexservice.Store, error) {
	s, err := t.Tenants.For(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// Settle drops tenant's chunks of other models than the one named, once
// every file is indexed with it (indeximpl.WithSettle).
func (t *Tenants) Settle(ctx context.Context, tenant uint64, model string, dimensions int) error {
	return t.Tenants.Settle(ctx, tenant, lancetable.Model{Name: model, Dimensions: dimensions})
}
