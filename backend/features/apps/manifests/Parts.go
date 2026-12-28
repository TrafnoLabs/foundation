package manifests

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

// partFamily is how a part type is drafted and published.
type partFamily struct {
	typ, draft, published, command string
}

// partFamilies are the part types a commit publishes, entity types first:
// what the others read.
var partFamilies = []partFamily{
	{entities.TargetType, entities.DraftProjector, entities.PublishedProjector, "entity.publish"},
	{drafts.TargetType, drafts.DraftProjector, drafts.PublishedProjector, "bp.publish"},
	{prefabs.TargetType, prefabs.DraftProjector, prefabs.PublishedProjector, "prefab.publish"},
}

// waiting is a part whose draft differs from its published version.
type waiting struct {
	family partFamily
	target live.Target
	cmd    live.Command
	state  json.RawMessage // its draft, its published version put right
	rev    int
	was    json.RawMessage // its published version, nil for none
	events []live.NewEvent
}

// publishParts publishes, with the app's commit, every part of the app
// whose draft is not what it was last published as (forge 97a-1, defect
// 099-093): the events its own publish command would commit, so that they
// and the app's version are one commit and one refusal leaves everything
// as it was. The parts are checked as they will all be, not one after
// another: a prefab that loses a prop is published together with the one
// that stopped using it.
func (c *decision) publishParts() ([]live.NewEvent, []live.Problem) {
	store, ok := c.deps.Projections.(branches.Projections)
	if !ok {
		return nil, problem("", "the app's parts cannot be read here", "")
	}
	all, err := branches.DraftsOf(c.reg, func() branches.Deps { return branches.Deps{Projections: store} })(c.ServiceArgs, live.Branch{App: c.Target.ID})
	if err != nil {
		return nil, problem("", "the app's parts cannot be read: "+err.Error(), "")
	}
	// The published versions as every publish so far left them
	for _, f := range partFamilies {
		if err := store.Settle(c.Context(), c.Principal.TenantID, f.published); err != nil {
			return nil, problem("", "the published parts cannot be read: "+err.Error(), "")
		}
	}
	var parts []*waiting
	for _, d := range all {
		i := slices.IndexFunc(partFamilies, func(f partFamily) bool { return f.typ == d.Type })
		if i < 0 || d.Removed || !publishes(d.Type, d.Value) {
			continue
		}
		f := partFamilies[i]
		was, _ := get(c.Context(), c.deps.Projections, c.Principal.TenantID, f.published, f.typ+"."+d.ID)
		if was != nil && samePart(f.typ, was, d.Value) {
			continue
		}
		cmd, ok := commandNamed(c, f.command)
		if !ok {
			return nil, problem("", fmt.Sprintf("%s is not available here", f.command), "")
		}
		t := live.Target{Area: live.AreaDefinitions, Type: f.typ, ID: d.ID}
		// Read through the decision, so a change made meanwhile is not
		// published unseen
		state, err := c.Read(f.draft, t)
		if err != nil || !branches.Equal(state, d.Value) {
			return nil, problem("args.commit", fmt.Sprintf("%s %s changed since the commit", f.typ, d.ID), "commit it, then publish the new head")
		}
		w := &waiting{family: f, target: t, cmd: cmd, was: was}
		if w.state, w.rev, err = numbered(state, was); err != nil {
			return nil, problem("parts."+f.typ+"["+d.ID+"]", err.Error(), "")
		}
		parts = append(parts, w)
	}
	if len(parts) == 0 {
		return nil, nil
	}
	// What they will be published as, for the others that read them
	c.overlay = map[string]json.RawMessage{}
	for _, w := range parts {
		var state map[string]json.RawMessage
		_ = json.Unmarshal(w.state, &state)
		c.overlay[w.family.published+"/"+w.target.Key()] = state[diff.Inner[w.family.typ]]
	}
	// An entity type's computed fields take their types from the others'
	// published ones, so the types are gone through again while one more of
	// them is worked out
	var problems []live.Problem
	for round := 0; round <= len(parts); round++ {
		problems = nil
		moved := false
		for _, w := range parts {
			if round > 0 && w.family.typ != entities.TargetType {
				continue
			}
			refused, changed := c.publishPart(w)
			problems = append(problems, refused...)
			moved = moved || changed && w.family.typ == entities.TargetType
		}
		if !moved {
			break
		}
	}
	if problems == nil {
		// Again with the entity types as they came out, for those refused
		for _, w := range parts {
			if w.events == nil {
				refused, _ := c.publishPart(w)
				problems = append(problems, refused...)
			}
		}
	}
	if len(problems) > 0 {
		slices.SortStableFunc(problems, func(a, b live.Problem) int { return strings.Compare(a.Path, b.Path) })
		return nil, problems
	}
	var events []live.NewEvent
	for _, w := range parts {
		events = append(events, w.events...)
	}
	return events, nil
}

// publishPart decides one part's publish command against the others as
// they will be published, and keeps its events; changed tells that what it
// is published as is not what the others last saw.
func (c *decision) publishPart(w *waiting) (problems []live.Problem, changed bool) {
	at := "parts." + w.family.typ + "[" + w.target.ID + "]"
	resource := authz.Tenant(c.Principal)
	if w.cmd.Resource != nil {
		resource = w.cmd.Resource(c.Principal, w.target)
	}
	if err := authz.Check(c.Context(), c.Principal, w.cmd.Action, resource).Err(w.cmd.Action, resource); err != nil {
		return []live.Problem{{Code: "forbidden", Path: at, Message: fmt.Sprintf("you may not publish the %s %s", w.family.typ, w.target.ID), Fix: "ask someone who may publish it to publish the app"}}, false
	}
	args, _ := json.Marshal(map[string]any{"rev": w.rev})
	d := live.Decision{ServiceArgs: c.ServiceArgs, Target: w.target, State: w.state, Args: args, Command: w.cmd.ID, Op: &live.OpInfo{}, Outbox: &live.Outbox{}}
	own := w.family.published + "/" + w.target.Key()
	d.Read = func(projector string, t live.Target) (json.RawMessage, error) {
		key := projector + "/" + t.Key()
		if key == own {
			return w.was, nil // its last version, which the new one is held against
		}
		if v, ok := c.overlay[key]; ok {
			return v, nil
		}
		return c.Read(projector, t)
	}
	events, refused := w.cmd.Decide(d)
	for _, p := range refused {
		p.Path = strings.TrimSuffix(at+"."+p.Path, ".")
		problems = append(problems, p)
	}
	if problems != nil {
		return problems, false
	}
	for i := range events {
		if events[i].Target == nil {
			t := w.target
			events[i].Target = &t
		}
	}
	w.events = events
	now, err := c.foldPublished(w)
	if err != nil {
		return []live.Problem{{Path: at, Message: err.Error()}}, false
	}
	changed = string(now) != string(c.overlay[own])
	c.overlay[own] = now
	return nil, changed
}

// foldPublished is a part's published version once its events are folded.
func (c *decision) foldPublished(w *waiting) (json.RawMessage, error) {
	all := live.Projectors.All(c.reg)
	i := slices.IndexFunc(all, func(p live.Projector) bool { return p.ID == w.family.published })
	if i < 0 {
		return nil, fmt.Errorf("the published versions are not kept here")
	}
	state := w.was
	for _, e := range w.events {
		data, err := json.Marshal(e.Data)
		if err != nil {
			return nil, err
		}
		next, skip, err := all[i].Apply(live.Fold{Key: w.target.Key(), State: state, Event: live.Event{Type: e.Type, Target: *e.Target, Data: data, UserID: c.Principal.UserID, TenantID: c.Principal.TenantID}})
		if err != nil {
			return nil, err
		}
		if !skip {
			state = next
		}
	}
	return state, nil
}

// commandNamed is a registered command.
func commandNamed(c *decision, id string) (live.Command, bool) {
	for _, cmd := range live.Commands.All(c.reg) {
		if cmd.ID == id {
			return cmd, true
		}
	}
	return live.Command{}, false
}

// publishes reports whether a draft is of a part a publish publishes: not
// one that is deleted, nor an entity type a running app made for a record
// of its users (forge 35c-1), which is part of no version.
func publishes(typ string, state json.RawMessage) bool {
	def := diff.Definition(typ, state)
	if def == nil {
		return false
	}
	return typ != entities.TargetType || def["hidden"] != true && def["userDefined"] != true
}

// samePart reports whether a published version is what a draft says,
// leaving out what publishing works out itself.
func samePart(typ string, published, draft json.RawMessage) bool {
	var was map[string]any
	if json.Unmarshal(published, &was) != nil {
		return false
	}
	delete(was, "version")
	now := diff.Definition(typ, draft)
	if typ == entities.TargetType {
		for _, def := range []map[string]any{was, now} {
			fields, _ := def["fields"].([]any)
			for _, f := range fields {
				if m, ok := f.(map[string]any); ok {
					delete(m, "returns")
				}
			}
		}
	}
	a, _ := json.Marshal(was)
	b, _ := json.Marshal(now)
	return string(a) == string(b)
}

// numbered is a draft's state whose published version is never behind the
// part's: a merge before 97a-1 could take it back.
func numbered(state, published json.RawMessage) (json.RawMessage, int, error) {
	var s map[string]any
	if err := json.Unmarshal(state, &s); err != nil {
		return nil, 0, err
	}
	rev, _ := s["rev"].(float64)
	var was struct{ Version int }
	_ = json.Unmarshal(published, &was)
	if n, _ := s["published"].(float64); int(n) < was.Version {
		s["published"] = was.Version
	}
	out, err := json.Marshal(s)
	return out, int(rev), err
}
