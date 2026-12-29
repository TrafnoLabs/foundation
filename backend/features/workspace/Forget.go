package workspace

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/project"
)

// Forget erases a person's workspaces in a tenant (forge 88k-9b): their
// account was deleted, and nobody else ever sees them.
func Forget(ctx context.Context, p *project.Projections, tenant, user uint64) error {
	ids, err := Kept(ctx, p, tenant, user)
	if err != nil || len(ids) == 0 {
		return err
	}
	return p.EraseTargets(ctx, tenant, Projector, TypeOf(user), ids, true)
}

// Kept are the ids of the workspaces a tenant still knows of that are a
// person's, those they deleted among them.
func Kept(ctx context.Context, p *project.Projections, tenant, user uint64) (ids []string, err error) {
	err = p.Known(ctx, tenant, Area, TypeOf(user), "", func(id string, _ live.Event) error {
		ids = append(ids, id)
		return nil
	})
	return ids, err
}
