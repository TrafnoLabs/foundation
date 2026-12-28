package branches

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

// An app's own copy of a prefab of the tenant's library (app.adopt, forge
// 97a-1) follows that prefab: what it is compared with is the version it
// was made of, or last merged with, not what a commit held.

// CopyOf is what a part's state says it is a copy of, nil for one that is
// none.
func CopyOf(typ string, state json.RawMessage) *ui.PrefabFrom {
	if typ != prefabs.TargetType || state == nil {
		return nil
	}
	var d prefabs.Draft
	if json.Unmarshal(state, &d) != nil {
		return nil
	}
	return d.Prefab.From
}

// AsCopy is a published prefab as a draft of the copy made of it would be,
// unchanged.
func AsCopy(of ui.Prefab, id, owner string) (json.RawMessage, error) {
	p := of
	p.From = &ui.PrefabFrom{Prefab: of.ID, Version: of.Version}
	p.ID, p.Owner, p.Version = id, owner, 0
	return json.Marshal(prefabs.Draft{Prefab: p})
}

// copyBase is the version a copy last took, as an unchanged copy; nil when
// the part is no copy or its prefab has no such version.
func (r *reader) copyBase(ctx context.Context, tenant uint64, typ string, state json.RawMessage) (json.RawMessage, error) {
	from := CopyOf(typ, state)
	if from == nil {
		return nil, nil
	}
	var d prefabs.Draft
	if err := json.Unmarshal(state, &d); err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%d/%s/v%d", tenant, from.Prefab, from.Version)
	r.mu.Lock()
	raw, ok := r.cache[key]
	r.mu.Unlock()
	if !ok {
		t := live.Target{Area: live.AreaDefinitions, Type: prefabs.TargetType, ID: from.Prefab}
		err := r.deps().Projections.History(ctx, tenant, t, func(e live.Event) bool {
			if e.Type != prefabs.EventPublished {
				return true
			}
			var pub struct {
				Version int
				Prefab  json.RawMessage
			}
			if json.Unmarshal(e.Data, &pub) == nil && pub.Version == from.Version {
				raw = pub.Prefab
			}
			return raw == nil
		})
		if err != nil || raw == nil {
			return nil, err
		}
		r.mu.Lock()
		r.cache[key] = raw
		r.mu.Unlock()
	}
	var of ui.Prefab
	if err := json.Unmarshal(raw, &of); err != nil {
		return nil, err
	}
	of.ID, of.Version = from.Prefab, from.Version
	return AsCopy(of, d.Prefab.ID, d.Prefab.Owner)
}
