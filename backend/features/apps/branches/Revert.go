package branches

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// revert is app.branch.revert (forge 97c-2): the parts a commit changed, as
// its parent had them, on a branch that stands at the commit. Merged into
// main from there, the merge's base is the commit itself, so what changed
// since on main stays, and what stands on the commit is a conflict.
func revert(c *command) ([]live.NewEvent, []live.Problem) {
	var a struct{ App, Branch, Commit string }
	_ = json.Unmarshal(c.Args, &a)
	switch {
	case !c.has || c.rec.Name == live.Main:
		return nil, problem("branch_not_found", "branch", fmt.Sprintf("the %s has no branch %q", c.o.who(a.App), a.Branch), "make it with app.branch.create and at")
	case c.rec.Origin == OriginVendor:
		return nil, vendorOnly(c.rec.Name)
	case c.rec.Status != StatusOpen:
		return nil, problem("branch_closed", "branch", fmt.Sprintf("the branch is %s", c.rec.Status), "")
	case c.rec.Head != a.Commit:
		return nil, problem("not_at_commit", "commit", fmt.Sprintf("the branch stands at %s, not %s", c.rec.Head, a.Commit), "make a branch from the commit")
	}
	ctx, tenant := c.Context(), c.Principal.TenantID
	cm, ok := c.r.commit(ctx, tenant, a.Commit)
	if !ok || cm.App != a.App || cm.Parent == "" {
		return nil, problem("commit_not_found", "commit", fmt.Sprintf("%s is no commit that can be taken back", a.Commit), "")
	}
	b := live.Branch{App: a.App, Name: a.Branch}
	copies, err := c.copiesOf(cm)
	if err != nil {
		return nil, problem("", "", err.Error(), "")
	}
	var events []live.NewEvent
	for _, p := range cm.Parts {
		now, err := c.r.state(ctx, tenant, cm.ID, p.Type, p.ID)
		if err != nil {
			return nil, problem("", "", err.Error(), "")
		}
		before, err := c.r.state(ctx, tenant, cm.Parent, p.Type, p.ID)
		if err != nil {
			return nil, problem("", "", err.Error(), "")
		}
		if before == nil {
			if before, err = c.r.copyBase(ctx, tenant, p.Type, now); err != nil {
				return nil, problem("", "", err.Error(), "")
			}
		}
		if diff.Definition(p.Type, before) == nil {
			continue // the commit made it: left, with nothing using it
		}
		if before, err = usingCopies(before, p.Type, copies); err != nil {
			return nil, problem("", "", err.Error(), "")
		}
		state, err := Rekept(p.Type, before, now)
		if err != nil {
			return nil, problem("", "", err.Error(), "")
		}
		if len(diff.Part(p.Type, p.ID, now, state)) == 0 {
			continue
		}
		t := live.Target{Area: live.AreaDefinitions, Type: p.Type, ID: p.ID}.OnBranch(b)
		events = append(events, live.NewEvent{Type: live.EventBranched, Target: &t, Data: live.Branched{State: state}})
	}
	return events, nil
}

// copiesOf are the shared prefabs a commit gave the app its own copy of, and
// the copies. A copy stays, as it was made: what landed later may be in it,
// and an unchanged copy draws what the shared one does.
func (c *command) copiesOf(cm Commit) (map[string]string, error) {
	out := map[string]string{}
	for _, p := range cm.Parts {
		now, err := c.r.state(c.Context(), c.Principal.TenantID, cm.ID, p.Type, p.ID)
		if err != nil {
			return nil, err
		}
		from := CopyOf(p.Type, now)
		if from == nil {
			continue
		}
		before, err := c.r.state(c.Context(), c.Principal.TenantID, cm.Parent, p.Type, p.ID)
		if err != nil {
			return nil, err
		}
		if before == nil {
			out[from.Prefab] = p.ID
		}
	}
	return out, nil
}

// usingCopies is a part's state with an app's copies in place of the shared
// prefabs they are of.
func usingCopies(state json.RawMessage, typ string, copies map[string]string) (json.RawMessage, error) {
	if len(copies) == 0 {
		return state, nil
	}
	var v map[string]any
	d := json.NewDecoder(bytes.NewReader(state))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	instance := func(s string) string {
		if id, ok := strings.CutPrefix(s, "prefab."); ok {
			id, _, _ = strings.Cut(id, "@")
			if to := copies[id]; to != "" {
				return "prefab." + to
			}
		}
		return s
	}
	var walk func(v any) any
	walk = func(v any) any {
		switch v := v.(type) {
		case map[string]any:
			for k, x := range v {
				s, text := x.(string)
				switch {
				case k == "from": // what the part itself is a copy of
				case text && (k == "type" || k == "frame"):
					v[k] = instance(s)
				case text && k == "prefab" && copies[s] != "":
					v[k] = copies[s]
				default:
					v[k] = walk(x)
				}
			}
		case []any:
			for i := range v {
				v[i] = walk(v[i])
			}
		}
		return v
	}
	walk(v)
	if to := copies[apps.DefaultFrame]; to != "" && typ == appType {
		if m, _ := v["manifest"].(map[string]any); m != nil && (m["frame"] == nil || m["frame"] == "") {
			m["frame"] = "prefab." + to
		}
	}
	return json.Marshal(v)
}
