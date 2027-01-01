package branches

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// BranchView is one branch in app.branches.
type BranchView struct {
	Record
	// Changed are the parts it changed since its head: what a commit now
	// would hold.
	Changed []PartRef `json:"changed"`
}

// Branches is app.branches' result: main first, then the others, newest
// first.
type Branches struct {
	App      string       `json:"app"`
	Branches []BranchView `json:"branches"`
}

// History is app.history's result: commits newest first.
type History struct {
	App     string   `json:"app"`
	Commits []Commit `json:"commits"`
}

func appParam(raw json.RawMessage) (string, string, error) {
	var p struct{ App, Branch string }
	_ = json.Unmarshal(raw, &p)
	if !live.ValidToken(p.App) {
		return "", "", fmt.Errorf("%q is not an app id", p.App)
	}
	return p.App, p.Branch, nil
}

// watchAll follows several projections' keys and calls changed, debounced,
// whenever any moves after they all sent their snapshots.
func watchAll(f live.Feed, store Projections, watches [][2]string, changed func(initial bool, pos live.Position)) error {
	type ev struct {
		e *live.Entry
	}
	merged := make(chan ev)
	for _, w := range watches {
		entries, err := store.WatchDrafts(f.Context(), f.Args().Principal.TenantID, w[0], w[1])
		if err != nil {
			return err
		}
		go func() {
			for e := range entries {
				select {
				case merged <- ev{e}:
				case <-f.Context().Done():
					return
				}
			}
		}()
	}
	pending := len(watches)
	pos := live.Position{}
	var timer <-chan time.Time
	for {
		select {
		case <-f.Context().Done():
			return nil
		case <-timer:
			timer = nil
			changed(false, pos)
		case m := <-merged:
			if m.e == nil {
				if pending--; pending == 0 {
					changed(true, pos)
				}
				continue
			}
			pos = pos.Merge(m.e.Value.Position())
			if pending == 0 && timer == nil {
				timer = time.After(150 * time.Millisecond)
			}
		}
	}
}

// branchesOf reads an app's branches with their changes.
func (r *reader) branchesOf(ctx context.Context, tenant uint64, app string) (Branches, error) {
	out := Branches{App: app, Branches: []BranchView{}}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	entries, err := r.deps().Projections.Watch(ctx, tenant, Projector, TargetType+".*")
	if err != nil {
		return out, err
	}
	var recs []Record
	for e := range entries {
		if e == nil {
			break
		}
		// What is being taken in from a repository is shown as its merge
		if rec, err := decode[Record](e.Value.Value); err == nil && rec.App == app && rec.Origin != OriginGit {
			recs = append(recs, rec)
		}
	}
	if !slices.ContainsFunc(recs, func(r Record) bool { return r.Name == live.Main }) {
		recs = append(recs, Record{App: app, Name: live.Main, Status: StatusOpen, Origin: OriginManual})
	}
	slices.SortFunc(recs, func(a, b Record) int {
		switch {
		case a.Name == live.Main:
			return -1
		case b.Name == live.Main:
			return 1
		}
		return b.CreatedAt.Compare(a.CreatedAt)
	})
	for _, rec := range recs {
		v := BranchView{Record: rec, Changed: []PartRef{}}
		if rec.Status == StatusOpen && (rec.Head != "" || rec.Name != live.Main) {
			if v.Changed, err = r.Changes(ctx, tenant, rec.Branch(), rec.Head); err != nil {
				return out, err
			}
		}
		out.Branches = append(out.Branches, v)
	}
	return out, nil
}

// historyOf is an app's commits, newest first; with branch, only those
// its head reaches.
func (r *reader) historyOf(ctx context.Context, tenant uint64, app, branch string) (History, error) {
	out := History{App: app, Commits: []Commit{}}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	entries, err := r.deps().Projections.Watch(ctx, tenant, CommitProjector, CommitType+".*")
	if err != nil {
		return out, err
	}
	byID := map[string]Commit{}
	for e := range entries {
		if e == nil {
			break
		}
		if c, err := decode[Commit](e.Value.Value); err == nil && c.App == app {
			byID[c.ID] = c
		}
	}
	keep := func(Commit) bool { return true }
	if branch != "" {
		reach := map[string]bool{}
		if rec, ok := r.record(ctx, tenant, app, branch); ok {
			var walk func(id string)
			walk = func(id string) {
				for id != "" && !reach[id] {
					reach[id] = true
					c := byID[id]
					walk(c.MergeParent)
					id = c.Parent
				}
			}
			walk(rec.Head)
		}
		keep = func(c Commit) bool { return reach[c.ID] }
	}
	for _, c := range byID {
		if keep(c) {
			out.Commits = append(out.Commits, c)
		}
	}
	slices.SortFunc(out.Commits, func(a, b Commit) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	return out, nil
}

func contributeQueries(reg *extensions.Registry, r *reader, o Owner) {
	resource := func(p features.Principal, params json.RawMessage) string {
		app, _, _ := appParam(o.named(params))
		return o.resource(p, app)
	}
	param := func(f live.Feed) (string, string, error) {
		app, branch, err := appParam(o.named(f.Params()))
		if err == nil && !o.has(reg, app) {
			err = fmt.Errorf("%q is not %s id", o.id(app), aOr(o.ID))
		}
		return app, branch, err
	}
	// An owner's own queries have its words
	register := func(q live.Query) {
		if !o.isApp() {
			text, ok := o.Queries[strings.TrimPrefix(q.ID, "app.")]
			if !ok {
				return
			}
			q.ID, q.Source = o.ID+strings.TrimPrefix(q.ID, "app"), o.Source
			q.Title, q.Description, q.Params, q.Examples = text.Title, text.Description, json.RawMessage(text.Args), []json.RawMessage{json.RawMessage(text.Example)}
			q.Action = o.Read
		}
		live.Queries.Register(reg, q)
	}
	drafts := func() [][2]string {
		var out [][2]string
		for _, held := range o.parts(reg) {
			out = append(out, [2]string{held[0], held[1] + ".*"})
		}
		return out
	}
	register(live.Query{
		Descriptor: extensions.Descriptor{ID: "app.branches", Source: "apps"}, Title: "An app's branches",
		Description: "An app's branches, main first: {app, branches: [{app, name, title, base: {branch, commit}, status (open, merged, abandoned), origin (manual, builder, requirements, merge), requirements, head, commits, mergedInto, createdBy, createdAt, changed: [{type, id, target, seq, removed}]}]}. changed are the parts a branch changed since its head, which app.commit would commit; main's head is empty until it is first committed or branched from.",
		Params:      json.RawMessage(`{"type":"object","properties":{"app":{"type":"string","description":"The app's id"}},"required":["app"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"app":"tasks"}`)},
		Action:      "app.read", Resource: resource,
		Model: live.ModelMay,
		Run: func(f live.Feed) error {
			app, _, err := param(f)
			if err != nil {
				return err
			}
			last := ""
			watches := append([][2]string{{Projector, TargetType + ".*"}, {CommitProjector, CommitType + ".*"}}, drafts()...)
			return watchAll(f, r.deps().Projections, watches, func(initial bool, pos live.Position) {
				v, err := r.branchesOf(f.Context(), f.Args().Principal.TenantID, app)
				if err != nil {
					log.Error(f.Context(), err, "cannot read the branches of %s", app)
					return
				}
				raw, _ := json.Marshal(v)
				switch {
				case initial:
					f.Snapshot(v, pos)
				case string(raw) != last:
					f.Change(live.Delta{Op: "replace", Value: raw}, pos)
				default:
					f.Change(live.Reached, pos)
				}
				last = string(raw)
			})
		},
	})
	register(live.Query{
		Descriptor: extensions.Descriptor{ID: "app.partAt", Source: "apps"}, Title: "A part at a commit",
		Description: "One part of an app as a commit froze it, read-only: {commit, type, id, seq, value}, value its draft's state then (a prefab's, graph's, entity type's or the manifest's view, as prefab.describe, cognition.graph, entity.describe or app.describe give a draft), or null when the commit does not hold it. A commit never changes, so the snapshot is all.",
		Params:      json.RawMessage(`{"type":"object","properties":{"commit":{"type":"string","description":"The commit's id (app.history)"},"type":{"type":"string","description":"The part's type: app, prefab, graph, entity, or another kind of part the app owns"},"id":{"type":"string","description":"The part's id"}},"required":["commit","type","id"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"commit":"tasks-c01M8D1GHEX9QY","type":"prefab","id":"myTasks"}`)},
		Action:      "app.read",
		Resource: func(p features.Principal, raw json.RawMessage) string {
			var a struct{ Commit string }
			_ = json.Unmarshal(raw, &a)
			return o.resource(p, AppOfCommit(a.Commit))
		},
		Model: live.ModelMay,
		Run: func(f live.Feed) error {
			var a struct{ Commit, Type, ID string }
			_ = json.Unmarshal(f.Params(), &a)
			if !live.ValidToken(a.Commit) || !live.ValidToken(a.ID) || !o.holds(reg, a.Type) || !o.has(reg, AppOfCommit(a.Commit)) {
				return fmt.Errorf("give a commit of %s, a part's type and its id", aOr(o.ID))
			}
			v, ok, err := r.PartAt(f.Context(), f.Args().Principal.TenantID, a.Commit, live.Target{Area: live.AreaDefinitions, Type: a.Type, ID: a.ID})
			if err != nil {
				return err
			}
			out := map[string]any{"commit": a.Commit, "type": a.Type, "id": a.ID, "value": nil}
			if ok {
				out["seq"], out["value"] = v.Seq, v.Value
			}
			f.Snapshot(out, nil)
			<-f.Context().Done()
			return nil
		},
	})
	register(live.Query{
		Descriptor: extensions.Descriptor{ID: "app.changes", Source: "apps"}, Title: "What changed in an app",
		Description: "What changed in an app, part by part, as it goes on: {app, branch, from (the commit compared with), to (the commit compared, empty for the branch as it is now), parts: [{type, id, title, state (added, removed, changed), changes: [{path, kind, before, after}]}]}. With commit, what that commit changed; with merge, what landing that merge changes on the branch merged into; with since main, all a branch changed since it parted from main, committed or not; else what a branch changed since its last commit.",
		Params:      json.RawMessage(`{"type":"object","properties":{"app":{"type":"string","description":"The app's id"},` + changesParams + `},"required":["app"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"app":"tasks","branch":"refund-limits","since":"main"}`)},
		Action:      "app.read", Resource: resource,
		Model: live.ModelMay,
		Run: func(f live.Feed) error {
			app, _, err := param(f)
			if err != nil {
				return err
			}
			var a changesArgs
			_ = json.Unmarshal(f.Params(), &a)
			if a.Commit != "" && (!live.ValidToken(a.Commit) || AppOfCommit(a.Commit) != app) {
				return fmt.Errorf("%q is not a commit of the %s", a.Commit, o.who(app))
			}
			if a.Branch != "" && a.Branch != live.Main && !live.ValidBranchName(a.Branch) {
				return fmt.Errorf("%q is not a branch's name", a.Branch)
			}
			if a.Merge != "" && (!live.ValidToken(a.Merge) || AppOfMerge(a.Merge) != app) {
				return fmt.Errorf("%q is not a merge of the %s", a.Merge, o.who(app))
			}
			last := ""
			watches := append([][2]string{{Projector, TargetType + ".*"}}, drafts()...)
			if a.Merge != "" {
				watches = [][2]string{{MergeProjector, MergeType + "." + a.Merge}}
			}
			if a.Commit != "" {
				watches = [][2]string{{CommitProjector, CommitType + "." + a.Commit}} // it never changes
			}
			return watchAll(f, r.deps().Projections, watches, func(initial bool, pos live.Position) {
				v, err := r.compare(f.Context(), f.Args().Principal.TenantID, app, a, o)
				if err != nil {
					log.Error(f.Context(), err, "cannot read what changed in %s", app)
					if initial {
						f.Snapshot(nil, pos)
					}
					return
				}
				raw, _ := json.Marshal(v)
				switch {
				case initial:
					f.Snapshot(v, pos)
				case string(raw) != last:
					f.Change(live.Delta{Op: "replace", Value: raw}, pos)
				default:
					f.Change(live.Reached, pos)
				}
				last = string(raw)
			})
		},
	})
	register(live.Query{
		Descriptor: extensions.Descriptor{ID: "app.merges", Source: "apps"}, Title: "An app's merges",
		Description: "An app's merges of one branch into another, newest first: {app, merges: [{id, source, target, base, sourceHead, targetHead, status (conflicts, ready, landed, merged), open, kinds, approved, waiting, approvals, commit, parts: [{type, id, both, removed, conflicts: [{path, base, ours, theirs, absent}], resolutions, changes}]}]}. A merge whose branches were committed since it was prepared is stale: request it again.",
		Params:      json.RawMessage(`{"type":"object","properties":{"app":{"type":"string","description":"The app's id"}},"required":["app"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"app":"tasks"}`)},
		Action:      "app.read", Resource: resource,
		Model: live.ModelMay,
		Run: func(f live.Feed) error {
			app, _, err := param(f)
			if err != nil {
				return err
			}
			last := ""
			return watchAll(f, r.deps().Projections, [][2]string{{MergeProjector, MergeType + ".*"}, {Projector, TargetType + ".*"}}, func(initial bool, pos live.Position) {
				v, err := r.mergesOf(f.Context(), f.Args().Principal.TenantID, app)
				if err != nil {
					log.Error(f.Context(), err, "cannot read the merges of %s", app)
					return
				}
				raw, _ := json.Marshal(v)
				switch {
				case initial:
					f.Snapshot(v, pos)
				case string(raw) != last:
					f.Change(live.Delta{Op: "replace", Value: raw}, pos)
				default:
					f.Change(live.Reached, pos)
				}
				last = string(raw)
			})
		},
	})
	register(live.Query{
		Descriptor: extensions.Descriptor{ID: "app.history", Source: "apps"}, Title: "An app's history",
		Description: "An app's commits, newest first: {app, commits: [{id, app, branch, parent, mergeParent, parts, message, author, createdAt, structured, semantic, approvals}]}. With branch, only the commits its head reaches (through merges too).",
		Params:      json.RawMessage(`{"type":"object","properties":{"app":{"type":"string","description":"The app's id"},"branch":{"type":"string","description":"Only the commits this branch's head reaches"}},"required":["app"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"app":"tasks"}`)},
		Action:      "app.read", Resource: resource,
		Model: live.ModelMay,
		Run: func(f live.Feed) error {
			app, branch, err := param(f)
			if err != nil {
				return err
			}
			last := ""
			return watchAll(f, r.deps().Projections, [][2]string{{Projector, TargetType + ".*"}, {CommitProjector, CommitType + ".*"}}, func(initial bool, pos live.Position) {
				v, err := r.historyOf(f.Context(), f.Args().Principal.TenantID, app, branch)
				if err != nil {
					log.Error(f.Context(), err, "cannot read the history of %s", app)
					return
				}
				raw, _ := json.Marshal(v)
				switch {
				case initial:
					f.Snapshot(v, pos)
				case string(raw) != last:
					f.Change(live.Delta{Op: "replace", Value: raw}, pos)
				default:
					f.Change(live.Reached, pos)
				}
				last = string(raw)
			})
		},
	})
}

// MergeView is a merge as app.merges lists it: Stale when a branch was
// committed since it was prepared.
type MergeView struct {
	Merge
	Stale bool `json:"stale,omitempty"`
	// From is what the branch merged from holds, when it holds what a git
	// repository had: main in owner/name (forge 393h-3)
	From string `json:"from,omitempty"`
}

// Merges is app.merges' result.
type Merges struct {
	App    string      `json:"app"`
	Merges []MergeView `json:"merges"`
}

// mergesOf reads an app's merges, newest first.
func (r *reader) mergesOf(ctx context.Context, tenant uint64, app string) (Merges, error) {
	out := Merges{App: app, Merges: []MergeView{}}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	entries, err := r.deps().Projections.Watch(ctx, tenant, MergeProjector, MergeType+".*")
	if err != nil {
		return out, err
	}
	for e := range entries {
		if e == nil {
			break
		}
		m, err := decode[Merge](e.Value.Value)
		if err != nil || m.App != app {
			continue
		}
		v := MergeView{Merge: m}
		src, _ := r.record(ctx, tenant, app, m.Source)
		if src.Origin == OriginGit {
			v.From = src.Title
		}
		if m.Status != MergeMerged {
			tgt, _ := r.record(ctx, tenant, app, m.Target)
			v.Stale = src.Head != m.SourceHead || tgt.Head != m.TargetHead
		}
		out.Merges = append(out.Merges, v)
	}
	slices.SortFunc(out.Merges, func(a, b MergeView) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}
