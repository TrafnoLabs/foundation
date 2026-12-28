package replay

import (
	"encoding/json"
	"slices"

	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

// Two changes to what a shared prefab draws each begin with the app's own
// copy of it (app.adopt), made on their own branches. The copy is the same
// thing in both, so what a change did is what it did to the copy (forge
// 97c-2): where the newer version has the copy already the change goes into
// that one, and where it has none the copy is made of the shared prefab as
// it is published now.

// adopted sets a copy up to be compared: its base is the copy as it was
// made, and what the branch has is its own copy, else a new one.
func (r *run) adopted(t *target) error {
	at := slices.IndexFunc(r.ops, func(o Op) bool { return o.part() == t.Key() && o.Command == "prefab.import" })
	from := copyOf(object(t.Copied))
	if at < 0 || from == "" {
		return nil
	}
	if t.now == nil {
		def, err := r.copyNow(t, from)
		if err != nil || def == nil {
			return err // no longer shared: made as it was then
		}
		args := object(r.ops[at].Args)
		args["prefab"] = def
		r.ops[at].Args = marshal(args)
		t.now, t.copy = def, true
	} else if copyOf(t.now) != from {
		return nil // something else of that name, which the change does not fit
	}
	t.Base, r.ops[at].adopts = t.Copied, true
	return nil
}

// copyOf is the shared prefab a definition is a copy of, "" for none.
func copyOf(def map[string]any) string {
	from, _ := def["from"].(map[string]any)
	id, _ := from["prefab"].(string)
	return id
}

// copyNow is a new copy of a shared prefab as it is published now, nil when
// it is not shared any more.
func (r *run) copyNow(t *target, shared string) (map[string]any, error) {
	v, ok, err := r.deps.Projections.Get(r.args.Context(), r.args.Principal.TenantID, prefabs.PublishedProjector, prefabs.TargetType+"."+shared)
	if err != nil || !ok {
		return nil, err
	}
	var of ui.Prefab
	if err := json.Unmarshal(v.Value, &of); err != nil {
		return nil, err
	}
	if of.Owner != "" {
		return nil, nil
	}
	of.ID = shared
	owner, _ := object(t.Copied)["owner"].(string)
	state, err := branches.AsCopy(of, t.ID, owner)
	if err != nil {
		return nil, err
	}
	return definition(t.Type, state), nil
}
