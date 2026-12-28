// Package retired hides what an application written in Go left in the
// tenants once the application is gone from Axiom (forge 099-090): the
// prefabs, graphs and entity types it owned. Nothing is erased. Records
// stay with their entity type, and each thing can be restored where it is
// edited, which this never undoes.
package retired

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

var log = logging.In("retired")

// Apps are the ids of the applications Axiom no longer has. The browser
// closes their saved tabs (frontend common, ui/retired.ts).
var Apps = []string{"hello"}

// within is how long one tenant's reads may take.
const within = time.Minute

// part is one definition as it is now.
type part struct {
	kind, id string // kind is the target type: prefab, graph or entity
	owner    string
	raw      string
}

func (p part) key() string { return p.kind + "." + p.id }

// Request is the operation log's request an app's parts are hidden under.
func Request(app string) string { return "retire-" + app }

// Hide hides, in one tenant, what each retired app owns there. It runs at
// every start and in every process: a part hidden once is never hidden
// again, so what a person restored stays. A part something else uses is
// left as it is.
func Hide(ctx context.Context, store live.Store, b *bus.Bus, tenant uint64) error {
	st, ok := store.(ops.Store)
	if !ok || b == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	for _, app := range Apps {
		if err := hide(ctx, st, b, tenant, app); err != nil {
			return err
		}
	}
	return nil
}

func hide(ctx context.Context, store ops.Store, b *bus.Bus, tenant uint64, app string) error {
	// A person's own application may have the same id: its parts are theirs
	if _, own, err := store.Get(ctx, tenant, manifests.DraftProjector, manifests.TargetType+"."+app); err != nil || own {
		return err
	}
	all, err := parts(ctx, store, tenant)
	if err != nil {
		return err
	}
	owned := func(p part) bool { return p.owner == "app:"+app }
	if !slices.ContainsFunc(all, owned) {
		return nil
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
	done, err := ops.Entries(args, store, app)
	if err != nil {
		return err
	}
	before := map[string]bool{}
	for _, e := range done {
		if e.Request == Request(app) {
			before[e.TargetType+"."+e.Target] = true
		}
	}
	var left, rest []part
	for _, p := range all {
		switch {
		case !owned(p):
			rest = append(rest, p)
		case !before[p.key()]:
			left = append(left, p)
		}
	}
	apps, err := appEntities(ctx, store, tenant)
	if err != nil {
		return err
	}
	hidden := 0
	send := func(p part, command string) error {
		res := b.Execute(bus.Request{ServiceArgs: args, ID: Request(app) + "-" + p.kind + "-" + p.id, Type: command, Target: p.id,
			RequestID: Request(app), App: app, Args: json.RawMessage(`{}`)})
		if res.Common.Code >= 300 {
			return log.Code("not_hidden").Errorf("%s", res.Common.Message)
		}
		hidden++
		return nil
	}
	// A prefab another one uses is refused until that one is hidden, so the
	// prefabs are tried until none more can be
	waiting := filter(left, prefabs.TargetType)
	for len(waiting) > 0 {
		var refused []part
		var why error
		for _, p := range waiting {
			if err := send(p, "prefab.delete"); err != nil {
				refused, why = append(refused, p), err
			}
		}
		if len(refused) == len(waiting) {
			for _, p := range refused {
				log.With("tenant", tenant, "prefab", p.id, "app", app).Warn(ctx, "a retired app's prefab stays: %v", why)
				rest = append(rest, p)
			}
			break
		}
		waiting = refused
		if len(waiting) == 0 {
			break
		}
		// a hidden prefab no longer counts as using another
		if err := store.Settle(ctx, tenant, prefabs.DraftProjector); err != nil {
			return err
		}
	}
	for _, p := range filter(left, drafts.TargetType) {
		if err := send(p, "bp.delete"); err != nil {
			log.With("tenant", tenant, "graph", p.id, "app", app).Warn(ctx, "a retired app's graph stays: %v", err)
			rest = append(rest, p)
		}
	}
	for _, p := range filter(left, entities.TargetType) {
		if slices.Contains(apps, p.id) || slices.ContainsFunc(rest, func(o part) bool { return uses(o, p.id) }) {
			log.With("tenant", tenant, "entity", p.id, "app", app).Info(ctx, "a retired app's entity type is used elsewhere and stays")
			continue
		}
		if err := send(p, "entity.delete"); err != nil {
			log.With("tenant", tenant, "entity", p.id, "app", app).Warn(ctx, "a retired app's entity type stays: %v", err)
		}
	}
	if hidden == 0 {
		return nil
	}
	log.With("tenant", tenant, "app", app, "parts", hidden).Info(ctx, "hid what a retired app left")
	return nil
}

// uses reports whether a definition names an entity type.
func uses(p part, entity string) bool {
	return strings.Contains(p.raw, `"entity":"`+entity+`"`) || strings.Contains(p.raw, `entity:`+entity+`"`)
}

func filter(all []part, kind string) (out []part) {
	for _, p := range all {
		if p.kind == kind {
			out = append(out, p)
		}
	}
	return out
}

// parts are the tenant's prefabs, graphs and entity types that are not
// hidden; drafts on app branches are left out.
func parts(ctx context.Context, store ops.Store, tenant uint64) ([]part, error) {
	var out []part
	err := each(ctx, store, tenant, prefabs.DraftProjector, prefabs.TargetType, func(id string, v live.Projected) {
		var d prefabs.Draft
		if json.Unmarshal(v.Value, &d) == nil && !d.Deleted {
			d.Prefab.Preview = ui.PrefabPreview{} // sample data may name any entity type
			raw, _ := json.Marshal(d.Prefab)
			out = append(out, part{prefabs.TargetType, id, d.Prefab.Owner, string(raw)})
		}
	})
	if err != nil {
		return nil, err
	}
	err = each(ctx, store, tenant, drafts.DraftProjector, drafts.TargetType, func(id string, v live.Projected) {
		var d drafts.Draft
		if json.Unmarshal(v.Value, &d) == nil {
			out = append(out, part{drafts.TargetType, id, d.Graph.Owner, string(v.Value)})
		}
	})
	if err != nil {
		return nil, err
	}
	err = each(ctx, store, tenant, entities.DraftProjector, entities.TargetType, func(id string, v live.Projected) {
		var d entities.Draft
		if json.Unmarshal(v.Value, &d) == nil && !d.Entity.Hidden {
			out = append(out, part{entities.TargetType, id, d.Entity.Owner, string(v.Value)})
		}
	})
	return out, err
}

// appEntities are the entity types the tenant's applications list.
func appEntities(ctx context.Context, store ops.Store, tenant uint64) ([]string, error) {
	var out []string
	err := each(ctx, store, tenant, manifests.DraftProjector, manifests.TargetType, func(_ string, v live.Projected) {
		var d manifests.Draft
		if json.Unmarshal(v.Value, &d) == nil {
			out = append(out, d.Manifest.Entities...)
		}
	})
	return out, err
}

// each calls fn for every value of a projection once it has folded what
// was committed before.
func each(ctx context.Context, store ops.Store, tenant uint64, projector, targetType string, fn func(id string, v live.Projected)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := store.Settle(ctx, tenant, projector); err != nil {
		return err
	}
	ch, err := store.Watch(ctx, tenant, projector, targetType+".*")
	if err != nil {
		return err
	}
	for e := range ch {
		if e == nil {
			return nil
		}
		if !e.Deleted {
			fn(strings.TrimPrefix(e.Key, targetType+"."), e.Value)
		}
	}
	return ctx.Err()
}
