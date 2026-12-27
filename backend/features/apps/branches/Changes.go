package branches

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// What changed, for a person to look at (forge 393h-2): between a branch's
// last commit and now, between where it parted from main and now, or in one
// commit.

// SinceMain compares a branch with where it parted from main.
const SinceMain = "main"

const changesParams = `"branch":{"type":"string","description":"The branch; main when left out"},"since":{"type":"string","enum":["commit","main"],"description":"commit (when left out): what is not committed; main: everything since the branch parted from main"},"commit":{"type":"string","description":"What this commit changed, in place of a branch"}`

type changesArgs struct {
	Branch string `json:"branch"`
	Since  string `json:"since"`
	Commit string `json:"commit"`
}

// ChangedPart is one part that differs.
type ChangedPart struct {
	Type    string        `json:"type"`
	ID      string        `json:"id"`
	Title   string        `json:"title,omitempty"`
	State   string        `json:"state"` // added, removed or changed
	Changes []diff.Change `json:"changes"`
	// Both sides whole, of the types the owner names (Owner.Whole)
	Before json.RawMessage `json:"before,omitempty"`
	After  json.RawMessage `json:"after,omitempty"`
}

// Compared is app.changes' result.
type Compared struct {
	App    string        `json:"app"`
	Branch string        `json:"branch"`
	From   string        `json:"from,omitempty"`
	To     string        `json:"to,omitempty"`
	Parts  []ChangedPart `json:"parts"`
}

func (r *reader) compare(ctx context.Context, tenant uint64, app string, a changesArgs, o Owner) (Compared, error) {
	out := Compared{App: app, Branch: cmp.Or(a.Branch, live.Main), Parts: []ChangedPart{}}
	var parts []PartRef
	if a.Commit != "" {
		c, ok := r.commit(ctx, tenant, a.Commit)
		if !ok {
			return out, fmt.Errorf("there is no commit %q", a.Commit)
		}
		out.Branch, out.From, out.To, parts = c.Branch, c.Parent, c.ID, c.Parts
	} else {
		rec, ok := r.record(ctx, tenant, app, out.Branch)
		if !ok || rec.Status != StatusOpen {
			return out, nil // nothing was committed yet, or the branch is over
		}
		var err error
		if parts, err = r.Changes(ctx, tenant, rec.Branch(), rec.Head); err != nil {
			return out, err
		}
		out.From = rec.Head
		if a.Since == SinceMain && out.Branch != live.Main {
			main, _ := r.record(ctx, tenant, app, live.Main)
			if out.From, err = r.ancestor(ctx, tenant, rec.Head, main.Head); err != nil {
				return out, err
			}
			if parts, err = r.since(ctx, tenant, out.From, rec.Head, parts); err != nil {
				return out, err
			}
		}
	}
	for _, p := range parts {
		before, err := r.state(ctx, tenant, out.From, p.Type, p.ID)
		if err != nil {
			return out, err
		}
		var after json.RawMessage
		if !p.Removed {
			if after, err = r.at(ctx, tenant, live.Target{Area: live.AreaDefinitions, Type: p.Type, ID: p.Target}, p.Seq); err != nil {
				return out, err
			}
		}
		was, now := diff.Definition(p.Type, before), diff.Definition(p.Type, after)
		v := ChangedPart{Type: p.Type, ID: p.ID, State: diff.Changed, Changes: diff.Part(p.Type, p.ID, before, after), Title: cmp.Or(titleOf(now), titleOf(was))}
		switch {
		case len(v.Changes) == 0:
			continue // changed and changed back
		case was == nil:
			v.State = diff.Added
		case now == nil:
			v.State = diff.Removed
		}
		if slices.Contains(o.Whole, p.Type) {
			if was != nil {
				v.Before = before
			}
			if now != nil {
				v.After = after
			}
		}
		out.Parts = append(out.Parts, v)
	}
	return out, nil
}

// since are the parts that differ from the commit base at the commit head
// with what was changed after it.
func (r *reader) since(ctx context.Context, tenant uint64, base, head string, after []PartRef) ([]PartRef, error) {
	was, err := r.partsAt(ctx, tenant, base)
	if err != nil {
		return nil, err
	}
	now, err := r.tree(ctx, tenant, head)
	if err != nil {
		return nil, err
	}
	differ := map[string]PartRef{}
	for key, p := range now {
		old, had := was[key]
		if p.Removed && !had || !p.Removed && had && sameRef(old, p, true, true) {
			continue
		}
		differ[key] = p
	}
	for _, p := range after {
		differ[p.Key()] = p
	}
	out := make([]PartRef, 0, len(differ))
	for _, key := range slices.Sorted(maps.Keys(differ)) {
		out = append(out, differ[key])
	}
	return out, nil
}

func titleOf(def map[string]any) string {
	for _, k := range []string{"title", "name"} {
		if s, _ := def[k].(string); s != "" {
			return s
		}
	}
	return ""
}
