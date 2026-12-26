package lancetable

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/db"
)

// Current gives the embedding model in use now.
type Current func(ctx context.Context) (Model, error)

// Fixed is a Current that never changes.
func Fixed(m Model) Current {
	return func(context.Context) (Model, error) { return m, nil }
}

// InUse is the model of the embedding service that service gives; an error
// until the server has made it.
func InUse(service func() embedservice.Service) Current {
	return func(ctx context.Context) (Model, error) {
		s := service()
		if s == nil {
			return Model{}, errors.New("embedding is not ready")
		}
		d := s.Describe(embedservice.DescribeArgs{ServiceArgs: features.BackgroundArgs(ctx)})
		if d.Common.Code >= 300 {
			return Model{}, errors.New(d.Common.Message)
		}
		return Model{Name: d.Model, Dimensions: d.Dimensions}, nil
	}
}

// Store is one tenant's table of one model.
type Store interface {
	Close() error
	// Retire ends the table's upkeep: its model is no longer in use.
	Retire()
	// DropOthers drops the tenant's tables of other models.
	DropOthers(ctx context.Context) error
}

// closeAfter is how long a store stays open once its model is no longer in
// use, for the searches and writes that still hold it.
const closeAfter = 2 * time.Minute

type key struct {
	tenant uint64
	model  Model
}

// Tenants keeps each tenant's tables in its own LanceDB directory
// (db.TenantDir, forge 68s-1), and opens the one of the embedding model in
// use when it is first asked for.
type Tenants[S Store] struct {
	root    string
	current Current
	open    func(ctx context.Context, dir string, model Model) (S, error)

	mu     sync.Mutex
	stores map[key]S
}

// NewTenants keeps the tenants' tables under root (<data-dir>/lancedb).
func NewTenants[S Store](root string, current Current, open func(ctx context.Context, dir string, model Model) (S, error)) *Tenants[S] {
	return &Tenants[S]{root: root, current: current, open: open, stores: map[key]S{}}
}

// Root is the LanceDB root.
func (t *Tenants[S]) Root() string { return t.root }

// Current is the embedding model in use now.
func (t *Tenants[S]) Current(ctx context.Context) (Model, error) { return t.current(ctx) }

// For is the tenant's table of the model in use, created on first use.
func (t *Tenants[S]) For(ctx context.Context, tenant uint64) (S, error) {
	model, err := t.current(ctx)
	if err != nil {
		var none S
		return none, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	k := key{tenant, model}
	if s, ok := t.stores[k]; ok {
		return s, nil
	}
	s, err := t.open(ctx, db.TenantDir(t.root, tenant), model)
	if err != nil {
		var none S
		return none, err
	}
	t.stores[k] = s
	// The table of a model no longer in use is opened anew should the model
	// come back, since it may have been dropped meanwhile
	for other, old := range t.stores {
		if other.tenant == tenant && other != k {
			delete(t.stores, other)
			old.Retire()
			time.AfterFunc(closeAfter, func() { _ = old.Close() })
		}
	}
	return s, nil
}

// All is the table of every tenant with a directory.
func (t *Tenants[S]) All(ctx context.Context) ([]S, error) {
	tenants, err := db.TenantDirs(t.root)
	if err != nil {
		return nil, err
	}
	out := make([]S, 0, len(tenants))
	for _, id := range tenants {
		s, err := t.For(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// Settle drops the tenant's tables of other models than the one named, once
// everything is embedded with it. It does nothing when the model in use has
// changed since: the reindex that change started settles.
func (t *Tenants[S]) Settle(ctx context.Context, tenant uint64, model Model) error {
	now, err := t.current(ctx)
	if err != nil || now != model {
		return err
	}
	s, err := t.For(ctx, tenant)
	if err != nil {
		return err
	}
	return s.DropOthers(ctx)
}

// Close closes every opened table.
func (t *Tenants[S]) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	var errs []error
	for k, s := range t.stores {
		errs = append(errs, s.Close())
		delete(t.stores, k)
	}
	return errors.Join(errs...)
}
