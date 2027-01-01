package manifests

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

func publishSpec() spec {
	return spec{
		id: "app.publish", title: "Publish an app", events: []string{EventPublished}, action: "app.publish",
		description: "Publishes the app as a new version, which installs and upgrades take: the manifest as main's head commit froze it (commit), or, for an app that has never been committed, as it was at rev (the draft's rev its publisher last saw), with the published version of every part it uses pinned. Once an app has commits only a commit on main is published, and main must have no uncommitted changes. Publishing a commit publishes the app's own parts it changed with it, in the same commit (a prefab change that breaks another published prefab is refused by name). Otherwise every page's prefab, the frame, the prefabs they render, the command and query graphs and the entity types must be published already, and all are checked as published; a part published again later reaches the app's users only by publishing the app again and upgrading.",
		args:        `{"type":"object","properties":{"rev":{"type":"integer","description":"The draft's rev as last seen (app.* results and app.describe give it), for an app with no commits"},"commit":{"type":"string","description":"Main's head commit (app.branches), for an app with commits"},"once":{"type":"boolean","description":"Publish nothing when the last version is of that commit already"}}}`,
		example:     `{"rev":14}`,
		decide: func(c *decision) ([]live.NewEvent, []live.Problem) {
			a, problems := args[struct {
				Rev    int
				Commit string
				Once   bool
			}](c)
			if problems != nil {
				return nil, problems
			}
			commit, problems := c.publishCommit(a.Commit)
			if problems != nil {
				return nil, problems
			}
			if n := len(c.draft.Versions); a.Once && commit != "" && n > 0 && c.draft.Versions[n-1].Commit == commit {
				return nil, nil
			}
			var parts []live.NewEvent
			if commit != "" {
				a.Rev = c.draft.Rev // main has nothing past its head: the draft is the commit
				// Its parts are published with it, in this one batch
				if parts, problems = c.publishParts(); problems != nil {
					return nil, problems
				}
			}
			if a.Rev < 1 || a.Rev > c.draft.Rev {
				return nil, problem("args.rev", fmt.Sprintf("the draft has no rev %d: it is at rev %d", a.Rev, c.draft.Rev), "publish rev "+strconv.Itoa(c.draft.Rev))
			}
			d, err := c.draftAt(a.Rev)
			if err != nil {
				return nil, problem("args.rev", "the draft at that rev cannot be read: "+err.Error(), "publish rev "+strconv.Itoa(c.draft.Rev))
			}
			v, problems := c.pin(d.Manifest)
			if problems != nil {
				return nil, problems
			}
			more, problems := c.pinKinds(&v)
			if problems != nil {
				return nil, problems
			}
			parts = append(parts, more...)
			// The versions' projection and their copy into the tenant
			// database run before the event lands
			if _, _, err := c.deps.Projections.Get(c.Context(), c.Principal.TenantID, VersionProjector, VersionTargetType+".-"); err != nil {
				return nil, problem("", "the published versions cannot be kept: "+err.Error(), "")
			}
			if err := FollowVersions(c.ServiceArgs, c.deps); err != nil {
				return nil, problem("", "the published versions cannot be kept: "+err.Error(), "")
			}
			v.App, v.Version, v.Rev, v.Commit = c.Target.ID, c.draft.Published+1, a.Rev, commit
			v.Manifest.Version = v.Version
			v.Seed = d.Seed
			v.PublishedBy, v.PublishedAt = c.Principal.UserID, time.Now().UTC()
			target := live.Target{Area: live.AreaDefinitions, Type: VersionTargetType, ID: apps.VersionID(v.App, v.Version)}
			return slices.Concat([]live.NewEvent{
				{Type: EventPublished, Data: Published{Version: v.Version, Rev: a.Rev, Commit: commit}},
			}, parts, []live.NewEvent{
				{Type: EventPublished, Data: v, Target: &target},
			}), nil
		},
	}
}

// publishCommit checks what a publish names against main's commits (forge
// 19c, iteration question 6): an app with commits publishes only main's
// head, and only while main has no uncommitted changes; an app never
// committed publishes a rev as before. It gives the commit published, ""
// for a rev.
func (c *decision) publishCommit(commit string) (string, []live.Problem) {
	app := c.Target.ID
	// Without app branches (a server or test that does not contribute
	// them) no app has commits: a rev is published as before 19c
	if !branchesHere(c.reg) {
		if commit != "" {
			return "", []live.Problem{{Code: "app_commit_not_head", Path: "args.commit", Message: fmt.Sprintf("%s has no commits: app branches are not available here", app), Fix: "publish a rev"}}
		}
		return "", nil
	}
	store, ok := c.deps.Projections.(branches.Projections)
	if !ok {
		return "", problem("", "the app's commits cannot be read here", "")
	}
	// The heads as every commit so far left them
	if err := store.Settle(c.Context(), c.Principal.TenantID, branches.Projector); err != nil {
		return "", problem("", "the app's commits cannot be read: "+err.Error(), "")
	}
	rec, committed := branches.GetRecord(c.Context(), c.deps.Projections, c.Principal.TenantID, app, live.Main)
	committed = committed && rec.Head != ""
	switch {
	case commit == "" && committed:
		return "", []live.Problem{{Code: "app_commit_required", Path: "args.commit", Message: fmt.Sprintf("%s has commits: only a commit on main is published", app), Fix: fmt.Sprintf("publish main's head with app.publish {commit: %q}", rec.Head)}}
	case commit == "":
		return "", nil
	case !committed:
		return "", []live.Problem{{Code: "app_commit_not_head", Path: "args.commit", Message: fmt.Sprintf("%s has no commits on main", app), Fix: fmt.Sprintf("commit main with app.commit {app: %q, message}", app)}}
	case commit != rec.Head:
		if cm, ok := branches.GetCommit(c.Context(), c.deps.Projections, c.Principal.TenantID, commit); !ok || cm.App != app {
			return "", []live.Problem{{Code: "app_commit_not_found", Path: "args.commit", Message: fmt.Sprintf("%s has no commit %q", app, commit), Fix: fmt.Sprintf("publish main's head, %s", rec.Head)}}
		}
		return "", []live.Problem{{Code: "app_commit_not_head", Path: "args.commit", Message: fmt.Sprintf("%s is not main's head: only main's head is published", commit), Fix: fmt.Sprintf("publish main's head, %s", rec.Head)}}
	}
	changes, err := branches.ChangesOf(c.reg, func() branches.Deps { return branches.Deps{Projections: store} })(c.ServiceArgs, live.Branch{App: app}, rec.Head)
	if err != nil {
		return "", problem("", "main's changes cannot be read: "+err.Error(), "")
	}
	if len(changes) > 0 {
		var names []string
		for _, p := range changes {
			names = append(names, p.Key())
		}
		return "", []live.Problem{{Code: "app_uncommitted", Path: "args.commit", Message: fmt.Sprintf("main has changes after %s: %s", rec.Head, strings.Join(names, ", ")), Fix: fmt.Sprintf("commit them with app.commit {app: %q, message}, then publish the new head", app)}}
	}
	return commit, nil
}

// draftAt is the draft as it was at rev: the draft itself when rev is
// its last, else its events folded again up to rev.
func (c *decision) draftAt(rev int) (Draft, error) {
	if rev == c.draft.Rev {
		return c.draft, nil
	}
	var d Draft
	var failed error
	err := c.deps.Projections.History(c.Context(), c.Principal.TenantID, c.Target, func(e live.Event) bool {
		if failed = Apply(&d, e); failed != nil {
			return false
		}
		return d.Rev < rev
	})
	if err == nil {
		err = failed
	}
	if err == nil && d.Rev != rev {
		err = fmt.Errorf("only %d events were found", d.Rev)
	}
	return d, err
}

// published reads a part's last published version: the one this publish
// gives it, when it does.
func (c *decision) published(projector, key string, v any) bool {
	if raw, ok := c.overlay[projector+"/"+key]; ok {
		return raw != nil && json.Unmarshal(raw, v) == nil
	}
	raw, ok := get(c.Context(), c.deps.Projections, c.Principal.TenantID, projector, key)
	return ok && json.Unmarshal(raw, v) == nil
}

// publishedGraph is a graph as it runs: its published version, else the
// built-in.
func (c *decision) publishedGraph(id string) (cognition.Graph, bool) {
	var g cognition.Graph
	if live.ValidToken(id) && c.published(drafts.PublishedProjector, drafts.TargetType+"."+id, &g) {
		return g, true
	}
	built := cognition.Graphs.All(c.reg)
	if i := slices.IndexFunc(built, func(b cognition.BuiltIn) bool { return b.ID == id }); i >= 0 {
		return built[i].Graph, true
	}
	return cognition.Graph{}, false
}

func (c *decision) publishedPrefab(id string) (ui.Prefab, bool) {
	var p ui.Prefab
	return p, live.ValidToken(id) && c.published(prefabs.PublishedProjector, prefabs.TargetType+"."+id, &p)
}

func (c *decision) publishedEntity(id string) (records.EntityType, bool) {
	var e records.EntityType
	ok := live.ValidToken(id) && c.published(entities.PublishedProjector, entities.TargetType+"."+id, &e)
	return e, ok && !e.Hidden
}

// pin checks a manifest against the published versions of its parts and
// pins them: the version a publish would freeze, or the problems that
// stop it.
func (c *decision) pin(m apps.Manifest) (apps.Version, []live.Problem) {
	v := apps.Version{Manifest: m, Prefabs: map[string]int{}, Entities: map[string]int{}, Graphs: map[string]cognition.Graph{}}
	var problems []live.Problem
	unpublished := func(path, what, fix string) {
		problems = append(problems, live.Problem{Code: "app_unpublished", Path: path, Message: what + " is not published", Fix: fix})
	}
	// Parts not published yet are named first, plainly
	for _, n := range named(m)["prefab"] {
		if _, ok := c.publishedPrefab(n); !ok {
			unpublished("parts.prefab["+n+"]", "the prefab "+n, "publish it with prefab.publish")
		}
	}
	for _, n := range named(m)["graph"] {
		if _, ok := c.publishedGraph(n); !ok {
			unpublished("parts.graph["+n+"]", "the graph "+n, "publish it with bp.publish")
		}
	}
	for _, n := range named(m)["entity"] {
		if _, ok := c.publishedEntity(n); !ok {
			unpublished("parts.entity["+n+"]", "the entity type "+n, "publish it with entity.publish")
		}
	}
	if problems != nil {
		return v, problems
	}
	env := apps.Env{Catalog: ui.Catalog(c.reg), Prefab: c.publishedPrefab, Graph: c.publishedGraph, Entity: c.publishedEntity, Contract: apps.BuiltinContracts(c.reg)}
	for _, p := range apps.CheckManifest(m, env) {
		p.Path = strings.TrimSuffix("manifest."+p.Path, ".")
		problems = append(problems, p)
	}
	if problems != nil {
		return v, problems
	}

	// Every prefab the pages and frame render, and those they render
	var queue []string
	if id, ok := strings.CutPrefix(m.Frame, "prefab."); ok {
		queue = append(queue, id)
	}
	for _, p := range m.Pages {
		queue = append(queue, p.Prefab)
	}
	for _, p := range m.Panels {
		queue = append(queue, p.Prefab)
	}
	queue = append(queue, m.PhonePrefabs()...) // forge 87a-1
	used := map[string]ui.Prefab{}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if _, seen := used[id]; seen {
			continue
		}
		p, ok := c.publishedPrefab(id)
		if !ok {
			unpublished("parts.prefab["+id+"]", "the prefab "+id+", which the app's pages or panels render,", "publish it with prefab.publish")
			continue
		}
		used[id] = p
		v.Prefabs[id] = p.Version
		queue = append(queue, ui.PrefabsUsed(p.Template)...)
	}
	// The instances in its pages are checked as published (left by forge 4a)
	penv := c.prefabEnv(m)
	for id, p := range used {
		for _, pr := range ui.CheckPrefab(p, penv) {
			pr.Path = "parts.prefab[" + id + "]." + pr.Path
			problems = append(problems, pr)
		}
		for _, g := range p.Graphs {
			if pg, ok := c.publishedGraph(g); ok {
				v.Graphs[g] = pg
			}
		}
	}
	for _, cmd := range m.Commands {
		v.Graphs[cmd.Graph], _ = c.publishedGraph(cmd.Graph)
	}
	for _, q := range m.Queries {
		v.Graphs[q.Graph], _ = c.publishedGraph(q.Graph)
	}
	for _, t := range m.Triggers {
		if t.Graph != "" {
			v.Graphs[t.Graph], _ = c.publishedGraph(t.Graph)
		}
	}
	for _, g := range m.ConnectorGraphs() {
		v.Graphs[g], _ = c.publishedGraph(g)
	}
	for _, g := range m.ToolGraphs() {
		v.Graphs[g], _ = c.publishedGraph(g)
	}
	for _, g := range m.ProjectorGraphs() {
		v.Graphs[g], _ = c.publishedGraph(g)
	}
	// The app's own graphs those name in a node's config (a job's graph,
	// Call graph's), so a trigger or command runs its version's copies too
	// (forge 07a)
	for queue := slices.Collect(maps.Keys(v.Graphs)); len(queue) > 0; {
		id := queue[0]
		queue = queue[1:]
		for _, ref := range apps.GraphsNamed(v.Graphs[id]) {
			if _, have := v.Graphs[ref]; have {
				continue
			}
			if g, ok := c.publishedGraph(ref); ok && g.Owner == apps.Owner(m.ID) {
				v.Graphs[ref] = g
				queue = append(queue, ref)
			}
		}
	}
	for _, e := range m.Entities {
		et, _ := c.publishedEntity(e)
		v.Entities[e] = et.Version
		if et.Owner == apps.Owner(m.ID) {
			v.Owned = append(v.Owned, e)
		} else if app, ok := strings.CutPrefix(et.Owner, "app:"); ok && m.Requires.Uses(app) {
			if v.Required == nil {
				v.Required = map[string]string{}
			}
			v.Required[e] = app
		}
	}
	slices.SortFunc(problems, func(a, b live.Problem) int { return strings.Compare(a.Path, b.Path) })
	return v, problems
}

// pinKinds asks every registered kind of part which of its parts the
// version holds, at which version, and gives the events they add to the
// publish.
func (c *decision) pinKinds(v *apps.Version) ([]live.NewEvent, []live.Problem) {
	var events []live.NewEvent
	var problems []live.Problem
	for _, k := range apps.PartKinds.All(c.reg) {
		if k.Pin == nil {
			continue
		}
		pinned := k.Pin(apps.Pinning{PartReader: apps.PartReader{Args: c.ServiceArgs, Get: c.published}, App: c.Target.ID, Version: c.draft.Published + 1, Manifest: v.Manifest, Graphs: v.Graphs})
		for _, p := range pinned.Problems {
			p.Path = "parts." + k.ID + "." + p.Path
			problems = append(problems, p)
		}
		if len(pinned.Versions) > 0 {
			if v.Parts == nil {
				v.Parts = map[string]map[string]int{}
			}
			v.Parts[k.ID] = pinned.Versions
		}
		events = append(events, pinned.Events...)
	}
	return events, problems
}

// prefabEnv checks published prefabs against published ones only.
func (c *decision) prefabEnv(m apps.Manifest) ui.PrefabEnv {
	return ui.PrefabEnv{
		Catalog: ui.Catalog(c.reg),
		Prefab:  c.publishedPrefab,
		Uses: func(id string) []string {
			p, _ := c.publishedPrefab(id)
			return ui.PrefabsUsed(p.Template)
		},
		Version: func(id string, version int) (ui.Prefab, bool) {
			return PrefabVersion(c.ServiceArgs, c.deps, id, version)
		},
		Entity: func(id string) bool { _, ok := c.publishedEntity(id); return ok },
		Query: func(name string) bool {
			if slices.ContainsFunc(m.Queries, func(q apps.Query) bool { return q.Name == name }) ||
				slices.ContainsFunc(live.Queries.All(c.reg), func(q live.Query) bool { return q.ID == name }) {
				return true
			}
			_, ok := c.publishedGraph(livenodes.QueryGraphID(name))
			return ok
		},
		Graph: func(id string) (string, bool) {
			g, ok := c.publishedGraph(id)
			return g.Kind, ok
		},
	}
}

// foldVersion is the apps.version projector's fold: a version, once
// published, never changes.
func foldVersion(f live.Fold) (json.RawMessage, error) {
	if f.Event.Type != EventPublished || f.State != nil {
		return f.State, nil
	}
	return f.Event.Data, nil
}

// GetDraft reads an app's draft in a tenant.
func GetDraft(ctx context.Context, store live.Store, tenant uint64, app string) (Draft, bool) {
	raw, ok := get(ctx, store, tenant, DraftProjector, TargetType+"."+app)
	var d Draft
	if !ok || json.Unmarshal(raw, &d) != nil {
		return Draft{}, false
	}
	apps.Normalize(&d.Manifest)
	return d, true
}

// GetVersion reads a published version of an app; version 0 is its last.
func GetVersion(args features.ServiceArgs, store live.Store, app string, version int) (apps.Version, bool) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	raw, ok := get(ctx, store, tenant, DraftProjector, TargetType+"."+app)
	var d Draft
	if !ok || json.Unmarshal(raw, &d) != nil || d.Published == 0 || version > d.Published {
		return apps.Version{}, false
	}
	if version == 0 {
		version = d.Published
	}
	key := VersionTargetType + "." + apps.VersionID(app, version)
	raw, ok = get(ctx, store, tenant, VersionProjector, key)
	if s, settles := store.(settler); !ok && settles {
		// The draft has it: the versions' projector is catching up, as
		// after a restart
		_ = s.Settle(ctx, tenant, VersionProjector)
		raw, ok = get(ctx, store, tenant, VersionProjector, key)
	}
	var v apps.Version
	return v, ok && json.Unmarshal(raw, &v) == nil
}

// settler is a store that can wait until a projector has folded its
// stream.
type settler interface {
	Settle(ctx context.Context, tenant uint64, projector string) error
}

// branchesHere reports whether app branches' projector is contributed.
func branchesHere(reg *extensions.Registry) bool {
	if reg == nil {
		return false
	}
	for _, p := range live.Projectors.All(reg) {
		if p.ID == branches.Projector {
			return true
		}
	}
	return false
}
