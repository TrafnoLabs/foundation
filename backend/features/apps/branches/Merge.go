package branches

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// A merge of one branch into another (forge 19e): the parts the source
// changed since the two branches' common ancestor, each with its
// candidate (the source's state, or both sides' changes merged
// structurally), the conflicts left and how they are resolved.
const (
	MergeType      = "appMerge" // id: <app>-m<tsid>
	MergeProjector = "apps.merge"
)

// Merge statuses.
const (
	MergeConflicts = "conflicts" // conflicts are open
	MergeReady     = "ready"     // no conflict open; waits for approval
	MergeLanded    = "landed"    // the candidates are the target's drafts; app.commit {merge} commits them
	MergeMerged    = "merged"
)

// Events on a merge.
const (
	EventMergeUpdated = "updated" // {parts}
	EventMergeLanded  = "landed"  // {}
	EventMergeDone    = "merged"  // {commit}
)

// MergePart is one part a merge brings.
type MergePart struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	// Both is true when the target changed it too, so it was merged
	// structurally; else the candidate is the source's state.
	Both        bool                       `json:"both,omitempty"`
	Removed     bool                       `json:"removed,omitempty"` // the candidate removes it
	Candidate   json.RawMessage            `json:"candidate,omitempty"`
	Conflicts   []diff.Conflict            `json:"conflicts"`
	Resolutions map[string]diff.Resolution `json:"resolutions,omitempty"`
	// Settled are the conflicts the resolutions settled, both sides with
	// them, so that one can be chosen again (forge 393h-3)
	Settled []diff.Settled `json:"settled,omitempty"`
	// Changes are what landing the candidate changes on the target
	Changes []diff.Change `json:"changes"`
	// Wrong says why the two sides' changes, though nowhere the same,
	// cannot stand together (forge 393c-4: two pieces of an area on one
	// cell): it does not land.
	Wrong string `json:"wrong,omitempty"`
}

// Merge is a merge of a branch into another, the apps.merge projection's
// value.
type Merge struct {
	ID         string      `json:"id"`
	App        string      `json:"app"`
	Source     string      `json:"source"`
	Target     string      `json:"target"`
	Base       string      `json:"base"` // the common ancestor commit
	SourceHead string      `json:"sourceHead"`
	TargetHead string      `json:"targetHead"`
	Parts      []MergePart `json:"parts"`
	Status     string      `json:"status"`
	Commit     string      `json:"commit,omitempty"` // the merge commit, once merged
	Approvals  []Approval  `json:"approvals,omitempty"`
	Kinds      []string    `json:"kinds,omitempty"`
	Approved   bool        `json:"approved,omitempty"`
	// Free is true when landing it needs no approval, as a game's does not
	Free bool `json:"free,omitempty"`
	// Vendor is true for a merge of the app's own versions (forge 97a-1):
	// what they no longer hold stays, and the branch stays open.
	Vendor bool `json:"vendor,omitempty"`
	// Whole takes every part as the source has it, whatever the target
	// changed: the app back as it is shipped (forge 97a-1).
	Whole     bool      `json:"whole,omitempty"`
	Waiting   []string  `json:"waiting,omitempty"`
	Open      int       `json:"open"` // conflicts open
	CreatedBy uint64    `json:"createdBy,string"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func mergeTarget(id string) live.Target {
	return live.Target{Area: live.AreaDefinitions, Type: MergeType, ID: id}
}

// AppOfMerge is a merge id's app: <app>-m<tsid>.
func AppOfMerge(id string) string {
	if i := strings.LastIndex(id, "-m"); i > 0 {
		return id[:i]
	}
	return id
}

// GetMerge is a merge as projected.
func GetMerge(ctx context.Context, store live.Store, tenant uint64, id string) (Merge, bool) {
	v, ok, err := store.Get(ctx, tenant, MergeProjector, MergeType+"."+id)
	if err != nil || !ok || v.Value == nil {
		return Merge{}, false
	}
	m, err := decode[Merge](v.Value)
	return m, err == nil
}

// settle sets what follows from a merge's parts and approvals.
func (m *Merge) settle() {
	m.Open = 0
	var pd []PartDiff
	for _, p := range m.Parts {
		m.Open += len(p.Conflicts)
		// An open conflict needs its part kind approved as much as a change
		changes := slices.Clone(p.Changes)
		for _, c := range p.Conflicts {
			changes = append(changes, diff.Change{Path: c.Path, Kind: "conflict"})
		}
		pd = append(pd, PartDiff{Type: p.Type, ID: p.ID, Changes: changes})
	}
	raw, _ := json.Marshal(pd)
	m.Kinds = KindsOf(Commit{Structured: raw})
	m.Approved, m.Waiting = ApprovalStatus(Commit{Structured: raw, Approvals: m.Approvals})
	if m.Free {
		m.Approved, m.Waiting = true, nil
	}
	if m.Status == MergeLanded || m.Status == MergeMerged {
		return
	}
	m.Status = MergeReady
	if m.Open > 0 {
		m.Status = MergeConflicts
	}
}

func foldMerge(f live.Fold) (json.RawMessage, error) {
	var m Merge
	if f.State != nil {
		if err := json.Unmarshal(f.State, &m); err != nil {
			return nil, err
		}
	}
	e := f.Event
	switch e.Type {
	case EventCreated:
		v, err := decode[Merge](e.Data)
		if err != nil {
			return nil, err
		}
		m = v
		m.CreatedBy, m.CreatedAt = e.UserID, e.Time
	case EventMergeUpdated:
		v, err := decode[struct{ Parts []MergePart }](e.Data)
		if err != nil {
			return nil, err
		}
		m.Parts = v.Parts
	case EventApproved:
		v, err := decode[Approval](e.Data)
		if err != nil {
			return nil, err
		}
		v.By, v.At = e.UserID, e.Time
		m.Approvals = append(m.Approvals, v)
	case EventMergeLanded:
		m.Status = MergeLanded
	case EventMergeDone:
		v, err := decode[struct{ Commit string }](e.Data)
		if err != nil {
			return nil, err
		}
		m.Status, m.Commit = MergeMerged, v.Commit
	default:
		return f.State, nil
	}
	m.UpdatedAt = e.Time
	m.settle()
	return json.Marshal(m)
}

// ancestor is the nearest commit both heads reach: the target's commits,
// nearest first, searched among every commit the source reaches.
func (r *reader) ancestor(ctx context.Context, tenant uint64, source, target string) (string, error) {
	reach := func(head string, fn func(string) bool) error {
		queue, seen := []string{head}, map[string]bool{}
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			if !fn(id) {
				return nil
			}
			c, ok := r.commit(ctx, tenant, id)
			if !ok {
				return fmt.Errorf("there is no commit %q", id)
			}
			queue = append(queue, c.Parent, c.MergeParent)
		}
		return nil
	}
	of := map[string]bool{}
	if err := reach(source, func(id string) bool { of[id] = true; return true }); err != nil {
		return "", err
	}
	found := ""
	err := reach(target, func(id string) bool {
		if of[id] {
			found = id
			return false
		}
		return true
	})
	return found, err
}

func sameRef(a, b PartRef, aok, bok bool) bool {
	if !aok || !bok {
		return aok == bok
	}
	return a.Target == b.Target && a.Seq == b.Seq
}

// state is a part's draft state at a commit, nil when the commit does not
// hold it.
func (r *reader) state(ctx context.Context, tenant uint64, commit string, typ, id string) (json.RawMessage, error) {
	if commit == "" {
		return nil, nil
	}
	v, ok, err := r.PartAt(ctx, tenant, commit, live.Target{Area: live.AreaDefinitions, Type: typ, ID: id})
	if err != nil || !ok {
		return nil, err
	}
	return v.Value, nil
}

// prepare works out a merge of source into target at their heads: the
// parts the source changed since the base, each merged with the target's
// changes, keeping the resolutions given (by part key, then path) whose
// paths still conflict.
func (r *reader) prepare(ctx context.Context, tenant uint64, m *Merge, keep map[string]map[string]diff.Resolution) error {
	base, err := r.baseOf(ctx, tenant, m)
	if err != nil {
		return err
	}
	m.Base = base
	source, undoes := m.SourceHead, false
	if m.Vendor && !m.Whole {
		was, before, err := r.undone(ctx, tenant, m.App, m.SourceHead, m.TargetHead)
		if err != nil {
			return err
		}
		if undoes = was != ""; undoes {
			base, source = was, before
		}
	}
	pb, err := r.partsAt(ctx, tenant, base)
	if err != nil {
		return err
	}
	ps, err := r.partsAt(ctx, tenant, source)
	if err != nil {
		return err
	}
	pt, err := r.partsAt(ctx, tenant, m.TargetHead)
	if err != nil {
		return err
	}
	keys := map[string]PartRef{}
	for k, p := range pb {
		keys[k] = p
	}
	for k, p := range ps {
		keys[k] = p
	}
	m.Parts = []MergePart{}
	o := ownerNamed(r.reg, m.App)
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for k := range keys {
			if !yield(k) {
				return
			}
		}
	}) {
		ref := keys[k]
		b, bok := pb[k]
		s, sok := ps[k]
		t, tok := pt[k]
		if sameRef(s, b, sok, bok) && !m.Whole {
			continue // the source did not change it
		}
		sState, err := r.state(ctx, tenant, source, ref.Type, ref.ID)
		if err != nil {
			return err
		}
		tState, err := r.state(ctx, tenant, m.TargetHead, ref.Type, ref.ID)
		if err != nil {
			return err
		}
		if m.Vendor && diff.Definition(ref.Type, sState) == nil {
			continue // no longer shipped: it stays, as something may use it
		}
		both := !m.Whole && !sameRef(t, b, tok, bok)
		var bState json.RawMessage
		if both {
			if bState, err = r.state(ctx, tenant, base, ref.Type, ref.ID); err != nil {
				return err
			}
			if m.Vendor && !undoes {
				if of, err := r.copyBase(ctx, tenant, ref.Type, tState); err != nil {
					return err
				} else if of != nil {
					bState = of
				}
			}
		}
		part, err := mergePart(ref.Type, ref.ID, bState, tState, sState, both, keep[k])
		if err != nil {
			return err
		}
		// One whose conflicts all went the target's way stays, or what was
		// chosen for it would be asked again
		if len(part.Changes) == 0 && len(part.Conflicts) == 0 && len(part.Settled) == 0 {
			continue // both sides made the same change
		}
		if !o.isApp() {
			if part.Both && part.Candidate != nil && o.Wrong != nil {
				part.Wrong = o.Wrong(live.Target{Area: live.AreaDefinitions, Type: ref.Type, ID: ref.ID}, part.Candidate)
			}
			if !part.Both {
				part.Candidate = nil // as the source's head has it, read there when it lands
			}
		}
		m.Parts = append(m.Parts, part)
	}
	return nil
}

// undone is what a vendor commit that takes an update back undoes on main:
// main's commit that merged the update, and main before it. What the update
// changed goes back to what stood there, the tenant's own too where they
// had taken the update's instead. "" for any other commit, and where main
// held nothing before.
func (r *reader) undone(ctx context.Context, tenant uint64, app, source, target string) (was, before string, err error) {
	v, _, ok := r.vendor(ctx, tenant, app)
	if !ok || v.Head != source || !strings.HasPrefix(v.Shipped, BackDigest) {
		return "", "", nil
	}
	c, ok := r.commit(ctx, tenant, source)
	if !ok || c.Parent == "" {
		return "", "", nil
	}
	return r.merged(ctx, tenant, c.Parent, target)
}

// merged is the commit before target that merged a vendor's commit, and the
// one before it; "" when there is none.
func (r *reader) merged(ctx context.Context, tenant uint64, update, target string) (was, before string, err error) {
	err = r.chain(ctx, tenant, target, func(c Commit) bool {
		if c.MergeParent == update && c.Parent != "" {
			was, before = c.ID, c.Parent
		}
		return was == ""
	})
	return was, before, err
}

// baseOf is the commit a merge's two sides are compared with: their common
// ancestor, or, for the app's own versions merged the first time, the
// version the tenant had taken before, their branch's first commit.
func (r *reader) baseOf(ctx context.Context, tenant uint64, m *Merge) (string, error) {
	base, err := r.ancestor(ctx, tenant, m.SourceHead, m.TargetHead)
	if err != nil {
		return "", err
	}
	if base == "" && m.Vendor {
		err = r.chain(ctx, tenant, m.SourceHead, func(c Commit) bool { base = c.ID; return true })
	}
	if err == nil && base == "" {
		err = fmt.Errorf("the branches %s and %s share no commit", m.Source, m.Target)
	}
	return base, err
}

// mergePart merges one part the source changed: base, ours (the target's)
// and theirs (the source's) are its states, nil for none. Unless both
// changed it, the candidate is theirs.
func mergePart(typ, id string, base, ours, theirs json.RawMessage, both bool, resolved map[string]diff.Resolution) (MergePart, error) {
	part := MergePart{Type: typ, ID: id, Conflicts: []diff.Conflict{}}
	candidate := theirs
	if both {
		part.Both, part.Resolutions = true, resolved
		merged, conflicts, settled := diff.Merge3Settled(typ, id, diff.Definition(typ, base), diff.Definition(typ, ours), diff.Definition(typ, theirs), resolved)
		part.Conflicts, part.Settled = conflicts, settled
		candidate = nil
		if merged != nil {
			wrap := ours
			if diff.Definition(typ, wrap) == nil {
				wrap = theirs
			}
			var err error
			if candidate, err = diff.WithDefinition(typ, wrap, merged); err != nil {
				return part, err
			}
		}
	}
	if diff.Definition(typ, candidate) == nil {
		candidate, part.Removed = nil, true
	}
	part.Candidate = candidate
	part.Changes = diff.Part(typ, id, ours, candidate)
	return part, nil
}

func newMergeID(app string) string { return fmt.Sprintf("%s-m%d", app, features.NewTSID()) }

func contributeMergeProjector(reg *extensions.Registry) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: MergeProjector, Source: "apps"}, Title: "App merges",
		Description: "Every merge of one app branch into another, keyed appMerge.<app>-m<n>: {id, app, source, target, base, sourceHead, targetHead, parts: [{type, id, both, removed, candidate, conflicts, resolutions, changes}], status (conflicts, ready, landed, merged), commit, approvals, kinds, approved, waiting, open}",
		Area:        live.AreaDefinitions, Types: []string{MergeType}, Fold: foldMerge,
	})
}

// contributeMerge registers the merge commands of one kind of owner.
func contributeMerge(reg *extensions.Registry, r *reader, o Owner) {
	register := func(c live.Command, newTarget func(args features.ServiceArgs, raw json.RawMessage) string, decide func(d live.Decision, m Merge, has bool) ([]live.NewEvent, []live.Problem)) {
		c.Area, c.TargetType, c.Projection, c.NoBranch = live.AreaDefinitions, MergeType, MergeProjector, true
		if !o.isApp() {
			text, ok := o.Commands[strings.TrimPrefix(c.ID, "app.")]
			if !ok {
				return
			}
			c.ID, c.Source = o.ID+strings.TrimPrefix(c.ID, "app"), o.Source
			c.Title, c.Description, c.Args, c.Examples = text.Title, text.Description, json.RawMessage(text.Args), []json.RawMessage{json.RawMessage(text.Example)}
			c.Action = o.Write
		}
		c.NewTargetFor = func(args features.ServiceArgs, raw json.RawMessage) string { return newTarget(args, o.named(raw)) }
		c.Resource = func(p features.Principal, t live.Target) string { return o.resource(p, AppOfMerge(t.ID)) }
		c.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
			d.Args = o.named(d.Args)
			if !o.has(reg, AppOfMerge(d.Target.ID)) {
				return nil, problem("merge_not_found", "merge", fmt.Sprintf("there is no such merge of %s", aOr(o.ID)), "")
			}
			var m Merge
			has := d.State != nil && json.Unmarshal(d.State, &m) == nil && m.ID != ""
			if has && m.Vendor && m.Free && d.Principal.Kind != features.PrincipalService {
				return nil, problem("merge_update", "merge", "the merge is an update of the app", "update the app under Administration › Tenants › Applications")
			}
			events, problems := decide(d, m, has)
			if problems != nil {
				return nil, problems
			}
			d.NoUndo(AppOfMerge(d.Target.ID), "merges are kept for the history")
			return events, nil
		}
		live.Commands.Register(reg, c)
	}
	byMerge := func(_ features.ServiceArgs, raw json.RawMessage) string {
		var a struct{ Merge string }
		_ = json.Unmarshal(raw, &a)
		return a.Merge
	}
	need := func(m Merge, has bool, statuses ...string) []live.Problem {
		if !has {
			return problem("merge_not_found", "merge", "there is no such merge", "")
		}
		if !slices.Contains(statuses, m.Status) {
			return problem("merge_"+m.Status, "merge", fmt.Sprintf("the merge is %s", m.Status), "")
		}
		return nil
	}

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "app.merge.request", Source: "apps"}, Title: "Request an app merge",
		Description: "Prepares a merge of one app branch (source) into another (target, main by default) at their heads: every part the source changed since the two branches' common ancestor, as the source has it when the target did not change it, else both sides' changes merged structurally (apps.merge3: changes at different paths merge; one value set two ways, or an item removed on one side and changed on the other, is a conflict). Resolve conflicts with app.merge.resolve, approve with app.merge.approve, land with app.merge.complete and commit with app.commit {merge}. again names an earlier merge of the same branches whose resolutions are kept where their paths still conflict (a stale merge prepared again).",
		Args:        json.RawMessage(`{"type":"object","properties":{"app":{"type":"string","description":"The app's id"},"source":{"type":"string","description":"The branch merged from"},"target":{"type":"string","description":"The branch merged into; main when left out"},"again":{"type":"string","description":"An earlier merge whose resolutions are kept"},"whole":{"type":"boolean","description":"The server's own: every part as the source has it"}},"required":["app","source"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"app":"tasks","source":"refund-limits"}`)},
		Events:      []string{EventCreated}, Action: "app.write",
	}, func(args features.ServiceArgs, raw json.RawMessage) string {
		var a struct{ App string }
		_ = json.Unmarshal(raw, &a)
		return newMergeID(a.App)
	}, func(d live.Decision, _ Merge, has bool) ([]live.NewEvent, []live.Problem) {
		var a struct {
			App, Source, Target, Again string
			Whole                      bool
		}
		_ = json.Unmarshal(d.Args, &a)
		if has {
			return nil, problem("", "target", "a merge is requested once", "leave the target out")
		}
		if a.Target == "" {
			a.Target = live.Main
		}
		if a.Source == a.Target {
			return nil, problem("", "source", "a branch is not merged into itself", "")
		}
		ctx, tenant := d.Context(), d.Principal.TenantID
		src, ok := r.record(ctx, tenant, a.App, a.Source)
		if !ok || src.Status != StatusOpen {
			return nil, problem("branch_not_found", "source", fmt.Sprintf("the %s has no open branch %q", o.who(a.App), a.Source), "")
		}
		tgt, ok := r.record(ctx, tenant, a.App, a.Target)
		if !ok || tgt.Status != StatusOpen {
			return nil, problem("branch_not_found", "target", fmt.Sprintf("the %s has no open branch %q", o.who(a.App), a.Target), "")
		}
		if tgt.Origin == OriginVendor {
			return nil, vendorOnly(a.Target)
		}
		if a.Whole && d.Principal.Kind != features.PrincipalService {
			return nil, problem("", "whole", "only the server takes an app back as it is shipped", "reset it under Administration › Tenants › Applications")
		}
		if o.Keeps != nil {
			if problems := o.Keeps(d, o.id(a.App), a.Target, d.Target.ID); problems != nil {
				return nil, problems
			}
		}
		if src.Head == "" || src.Head == src.Base.Commit && src.Commits == 0 {
			return nil, problem("nothing_to_merge", "source", fmt.Sprintf("the branch %s has no commit of its own", a.Source), "commit it first")
		}
		keep := map[string]map[string]diff.Resolution{}
		if a.Again != "" {
			old, ok := GetMerge(ctx, r.deps().Projections, tenant, a.Again)
			if !ok || old.Source != a.Source || old.Target != a.Target {
				return nil, problem("merge_not_found", "again", fmt.Sprintf("there is no merge %q of %s into %s", a.Again, a.Source, a.Target), "")
			}
			for _, p := range old.Parts {
				if len(p.Resolutions) > 0 {
					keep[p.Type+"."+p.ID] = p.Resolutions
				}
			}
		}
		m := Merge{ID: d.Target.ID, App: a.App, Source: a.Source, Target: a.Target, SourceHead: src.Head, TargetHead: tgt.Head, Free: !o.isApp(), Vendor: src.Origin == OriginVendor, Whole: a.Whole}
		// An update is taken by whoever installs apps, not by an approver
		m.Free = m.Free || m.Vendor && d.Principal.Kind == features.PrincipalService
		if err := r.prepare(ctx, tenant, &m, keep); err != nil {
			return nil, problem("", "source", err.Error(), "")
		}
		if len(m.Parts) == 0 {
			return nil, problem("nothing_to_merge", "source", fmt.Sprintf("%s holds nothing %s does not", a.Source, a.Target), "")
		}
		m.settle()
		return []live.NewEvent{{Type: EventCreated, Data: m}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "app.merge.resolve", Source: "apps"}, Title: "Resolve a merge conflict",
		Description: "Resolves one conflict of a merge: the path takes ours (the target's), theirs (the source's), base (the common ancestor's) or a value given (null removes it); the part's candidate is merged again with every resolution it holds.",
		Args:        json.RawMessage(`{"type":"object","properties":{"merge":{"type":"string","description":"The merge's id"},"type":{"type":"string","description":"The part's type: app, prefab, graph, entity, or another kind of part the app owns"},"id":{"type":"string","description":"The part's id"},"path":{"type":"string","description":"The conflict's path, as the merge lists it"},"take":{"type":"string","enum":["ours","theirs","base","value"],"description":"What the path takes"},"value":{"description":"With take value: the value it takes"}},"required":["merge","type","id","path","take"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"merge":"tasks-m123","type":"entity","id":"order","path":"entity:order.fields.limit.type","take":"theirs"}`)},
		Events:      []string{EventMergeUpdated}, Action: "app.write",
	}, byMerge, func(d live.Decision, m Merge, has bool) ([]live.NewEvent, []live.Problem) {
		if p := need(m, has, MergeConflicts, MergeReady); p != nil {
			return nil, p
		}
		var a struct {
			Type, ID, Path, Take string
			Value                any
		}
		_ = json.Unmarshal(d.Args, &a)
		i := slices.IndexFunc(m.Parts, func(p MergePart) bool { return p.Type == a.Type && p.ID == a.ID })
		if i < 0 || !m.Parts[i].Both {
			return nil, problem("", "id", fmt.Sprintf("the merge does not merge %s %s structurally", a.Type, a.ID), "")
		}
		part := m.Parts[i]
		_, open := part.Resolutions[a.Path]
		if !open && !slices.ContainsFunc(part.Conflicts, func(c diff.Conflict) bool { return c.Path == a.Path }) {
			return nil, problem("", "path", fmt.Sprintf("%s has no conflict at %s", a.Type+" "+a.ID, a.Path), "use a path the merge lists")
		}
		res := map[string]diff.Resolution{}
		for k, v := range part.Resolutions {
			res[k] = v
		}
		res[a.Path] = diff.Resolution{Take: a.Take, Value: a.Value}
		ctx, tenant := d.Context(), d.Principal.TenantID
		again := Merge{App: m.App, Source: m.Source, Target: m.Target, SourceHead: m.SourceHead, TargetHead: m.TargetHead, Vendor: m.Vendor, Whole: m.Whole}
		keep := map[string]map[string]diff.Resolution{}
		for _, p := range m.Parts {
			keep[p.Type+"."+p.ID] = p.Resolutions
		}
		keep[a.Type+"."+a.ID] = res
		if err := r.prepare(ctx, tenant, &again, keep); err != nil {
			return nil, problem("", "", err.Error(), "")
		}
		return []live.NewEvent{{Type: EventMergeUpdated, Data: map[string]any{"parts": again.Parts}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "app.merge.approve", Source: "apps"}, Title: "Approve an app merge",
		Description: "Approves a merge for the part kinds the sender approves among those it changes on the target (entities, pages, access, graphs), as app.approve does a commit. A merge lands once every kind is approved and no conflict is open.",
		Args:        json.RawMessage(`{"type":"object","properties":{"merge":{"type":"string","description":"The merge's id"},"comment":{"type":"string","description":"What the approver says"}},"required":["merge"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"merge":"tasks-m123","comment":"Both changes read well together"}`)},
		Events:      []string{EventApproved}, Action: "app.read",
	}, byMerge, func(d live.Decision, m Merge, has bool) ([]live.NewEvent, []live.Problem) {
		if p := need(m, has, MergeConflicts, MergeReady); p != nil {
			return nil, p
		}
		var a struct{ Comment string }
		_ = json.Unmarshal(d.Args, &a)
		mine := ApproverKinds(d.ServiceArgs, m.App)
		var kinds []string
		for _, k := range m.Kinds {
			if slices.Contains(mine, k) && slices.Contains(m.Waiting, k) {
				kinds = append(kinds, k)
			}
		}
		if len(kinds) == 0 {
			return nil, problem("app_not_approver", "merge", fmt.Sprintf("you approve none of what the merge still needs approved (%s)", strings.Join(m.Waiting, ", ")), "ask an approver of the app")
		}
		return []live.NewEvent{{Type: EventApproved, Data: Approval{Kinds: kinds, Comment: strings.TrimSpace(a.Comment)}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "app.merge.complete", Source: "apps"}, Title: "Land an app merge",
		Description: "Lands an approved merge with no open conflict: in one batch, every candidate becomes the target branch's draft of its part. Refused with merge_stale when either branch committed since the merge was prepared (request it again with again set) and with app_uncommitted when the target has uncommitted changes. Then commit the target with app.commit {app, branch: target, message, merge}, which records the source's head as the commit's second parent and marks the source merged.",
		Args:        json.RawMessage(`{"type":"object","properties":{"merge":{"type":"string","description":"The merge's id"}},"required":["merge"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"merge":"tasks-m123"}`)},
		Events:      []string{EventMergeLanded, live.EventBranched}, Action: "app.write",
	}, byMerge, func(d live.Decision, m Merge, has bool) ([]live.NewEvent, []live.Problem) {
		if p := need(m, has, MergeConflicts, MergeReady); p != nil {
			return nil, p
		}
		switch {
		case m.Open > 0:
			return nil, problem("merge_conflicts", "merge", fmt.Sprintf("%d conflicts are open", m.Open), fmt.Sprintf("resolve them with %s.merge.resolve", o.ID))
		case !m.Approved:
			return nil, problem("merge_not_approved", "merge", fmt.Sprintf("the merge waits for approval of %s", strings.Join(m.Waiting, ", ")), "ask its approvers")
		}
		if o.Keeps != nil {
			if problems := o.Keeps(d, o.id(m.App), m.Target, m.ID); problems != nil {
				return nil, problems
			}
		}
		ctx, tenant := d.Context(), d.Principal.TenantID
		var tgt, src Record
		if ok, err := readInto(d, Projector, branchTarget(m.App, m.Target), &tgt); err != nil || !ok {
			return nil, problem("branch_not_found", "merge", "the target branch is gone", "")
		}
		if ok, err := readInto(d, Projector, branchTarget(m.App, m.Source), &src); err != nil || !ok {
			return nil, problem("branch_not_found", "merge", "the source branch is gone", "")
		}
		if tgt.Head != m.TargetHead || src.Head != m.SourceHead {
			return nil, problem("merge_stale", "merge", "a branch was committed since the merge was prepared", "request the merge again with again: "+m.ID)
		}
		for _, p := range m.Parts {
			if p.Wrong != "" {
				return nil, problem("merge_wrong", "merge", fmt.Sprintf("%s cannot be both as %s and as %s have it: %s", p.ID, m.Source, m.Target, p.Wrong), fmt.Sprintf("change it on %s, commit, and request the merge again", m.Source))
			}
		}
		tb := live.Branch{App: m.App, Name: m.Target}
		// The drafts it writes are read through the decision before the
		// check that nothing on the target is uncommitted: read after it,
		// a merge that landed in between passed the check and was then
		// written over (forge 97c-3)
		for _, p := range m.Parts {
			if pr, ok := r.projectorOf(p.Type); ok {
				if _, err := d.Read(pr.ID, live.Target{Area: live.AreaDefinitions, Type: p.Type, ID: p.ID}.OnBranch(tb)); err != nil {
					return nil, problem("", "", err.Error(), "")
				}
			}
		}
		changes, err := r.Changes(ctx, tenant, tb, tgt.Head)
		if err != nil {
			return nil, problem("", "", err.Error(), "")
		}
		if len(changes) > 0 {
			return nil, problem(o.ID+"_uncommitted", "merge", fmt.Sprintf("%s has uncommitted changes", m.Target), "commit or discard them first")
		}
		events := []live.NewEvent{}
		for _, p := range m.Parts {
			draft := live.Target{Area: live.AreaDefinitions, Type: p.Type, ID: p.ID}.OnBranch(tb)
			state := p.Candidate
			if o.Land != nil {
				var err error
				if state, err = r.landing(d, o, m, p, draft); err != nil {
					return nil, problem("", "", err.Error(), "")
				}
			} else if p.Removed {
				if tb.IsMain() {
					return nil, problem("merge_removes_on_main", "merge", fmt.Sprintf("the merge removes %s %s, which main removes only by its own command", p.Type, p.ID), "delete it on main with its delete command, commit, and request the merge again")
				}
				state = live.Removed
			} else {
				var err error
				if state, err = r.asKept(d, m, p, draft); err != nil {
					return nil, problem("", "", err.Error(), "")
				}
			}
			events = append(events, live.NewEvent{Type: live.EventBranched, Target: &draft, Data: live.Branched{State: state}})
		}
		return append(events, live.NewEvent{Type: EventMergeLanded, Data: map[string]any{}}), nil
	})
}

// readInto reads a target's projected value through a decision.
func readInto(d live.Decision, projector string, t live.Target, v any) (bool, error) {
	raw, err := d.Read(projector, t)
	if err != nil || raw == nil {
		return false, err
	}
	return true, json.Unmarshal(raw, v)
}

// asKept is a merge's candidate for a part of an app, with what the target
// keeps about the part (its rev, and what was published of it) as the
// target has it: a source branched before a version was published would
// else take the part back to an earlier one, and the next version would
// be numbered as one there is (forge 97a-1).
func (r *reader) asKept(d live.Decision, m Merge, p MergePart, draft live.Target) (json.RawMessage, error) {
	pr, ok := r.projectorOf(p.Type)
	if !ok {
		return nil, fmt.Errorf("%s is not a part", p.Type)
	}
	// Read through the decision, so a change made meanwhile refuses the commit
	now, err := d.Read(pr.ID, draft)
	if err != nil {
		return nil, err
	}
	if now == nil || live.IsRemoved(now) {
		if now, err = r.state(d.Context(), d.Principal.TenantID, m.TargetHead, p.Type, p.ID); err != nil {
			return nil, err
		}
	}
	return Rekept(p.Type, p.Candidate, now)
}

// Rekept is state with the bookkeeping of now, the same part's state where
// it goes (nil where there is none yet): its rev after now's, and the
// versions published there.
func Rekept(typ string, state, now json.RawMessage) (json.RawMessage, error) {
	var s, n map[string]any
	if err := json.Unmarshal(state, &s); err != nil {
		return nil, err
	}
	if len(now) > 0 {
		if err := json.Unmarshal(now, &n); err != nil {
			return nil, err
		}
	}
	// A part of a feature's own kind keeps what its feature says is kept
	// about it (diff.Declare)
	for _, k := range append([]string{"published", "publishedRev", "versions", "createdBy"}, diff.KeptOf(typ)...) {
		delete(s, k)
		if v, ok := n[k]; ok {
			s[k] = v
		}
	}
	rev, _ := n["rev"].(float64)
	s["rev"] = rev + 1
	if def, ok := s[diff.Inner[typ]].(map[string]any); ok {
		delete(def, "version")
		if was, ok := n[diff.Inner[typ]].(map[string]any); ok && was["version"] != nil {
			def["version"] = was["version"]
		}
	}
	diff.Landed(typ, s, n)
	return json.Marshal(s)
}

// landing is the state a merge gives a part whose owner says how it lands:
// the candidate's, else as the source's head has it, over what the target
// holds now.
func (r *reader) landing(d live.Decision, o Owner, m Merge, p MergePart, draft live.Target) (json.RawMessage, error) {
	pr, ok := r.projectorOf(p.Type)
	if !ok {
		return nil, fmt.Errorf("%s is not a part", p.Type)
	}
	// Read through the decision, so a change made meanwhile refuses the commit
	now, err := d.Read(pr.ID, draft)
	if err != nil {
		return nil, err
	}
	if now == nil || live.IsRemoved(now) {
		if now, err = r.state(d.Context(), d.Principal.TenantID, m.TargetHead, p.Type, p.ID); err != nil {
			return nil, err
		}
	}
	state := p.Candidate
	if state == nil && !p.Removed {
		if state, err = r.state(d.Context(), d.Principal.TenantID, m.SourceHead, p.Type, p.ID); err != nil {
			return nil, err
		}
	}
	return o.Land(p.Type, state, now)
}
