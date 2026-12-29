package ops

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/SgtFlame/foundation/backend/features/live/project"
)

// Forget takes the ops on these targets of a tenant out of the operation log
// (forge 88k-9b): what they changed was one person's own, and is erased. Ops
// on what others use stay, by their person's number.
func Forget(ctx context.Context, p *project.Projections, tenant uint64, types, targets []string) error {
	if err := p.Settle(ctx, tenant, Projector); err != nil {
		return err
	}
	in, cancel := context.WithCancel(ctx)
	defer cancel()
	entries, err := p.Watch(in, tenant, Projector, ">")
	if err != nil {
		return err
	}
	var keys []string
	for e := range entries {
		if e == nil {
			return p.Drop(ctx, tenant, Projector, keys)
		}
		var op Entry
		if !e.Deleted && json.Unmarshal(e.Value.Value, &op) == nil && slices.Contains(types, op.TargetType) && slices.Contains(targets, op.Target) {
			keys = append(keys, e.Key)
		}
	}
	return log.Code("ops_cut_off").Errorf("the operation log ended before its last op")
}
