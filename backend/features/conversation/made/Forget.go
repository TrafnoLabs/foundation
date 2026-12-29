package made

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/project"
)

// Forget erases the chat modes a person made and never shared, with the
// graph made beside each (forge 88k-9b): their account was deleted. One they
// shared stays for whoever uses it. Before the last trace goes, also is given
// their ids, for what else names them.
func Forget(ctx context.Context, p *project.Projections, tenant, user uint64, also func(ids []string) error) error {
	modes, err := Kept(ctx, p, tenant, user)
	if err != nil || len(modes) == 0 {
		return err
	}
	waited, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := p.Passed(waited, tenant, live.AreaDefinitions); err != nil {
		return err
	}
	if err := also(modes); err != nil {
		return err
	}
	var graphs []string
	for _, id := range modes {
		if strings.HasPrefix(id, idPrefix) {
			graphs = append(graphs, id)
		}
	}
	// The modes last, since they say whose the graphs are
	for _, projector := range []string{drafts.PublishedProjector, drafts.TrashProjector, drafts.DraftProjector} {
		if err := p.EraseTargets(ctx, tenant, projector, drafts.TargetType, graphs, true); err != nil {
			return err
		}
	}
	return p.EraseTargets(ctx, tenant, Projector, TargetType, modes, true)
}

// Kept are the ids of the modes a tenant still knows of that are a person's
// alone, those they deleted among them.
func Kept(ctx context.Context, p *project.Projections, tenant, user uint64) (ids []string, err error) {
	err = p.Known(ctx, tenant, live.AreaDefinitions, TargetType, EventAdded, func(id string, e live.Event) error {
		var c struct{ Mode Mode }
		if json.Unmarshal(e.Data, &c) != nil || c.Mode.Owner != user {
			return nil
		}
		v, ok, err := p.Get(ctx, tenant, Projector, TargetType+"."+id)
		if err != nil {
			return err
		}
		var now Mode
		if ok && json.Unmarshal(v.Value, &now) == nil && now.Shared {
			return nil
		}
		ids = append(ids, id)
		return nil
	})
	return ids, err
}
