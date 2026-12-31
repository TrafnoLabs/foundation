package changes

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/apps/replay"
	"github.com/SgtFlame/foundation/backend/features/authz"
)

// Named is a change that is in use and has its sentence: what it did is
// nobody's change made by hand.
type Named struct {
	ID  string        `json:"id"`
	Did replay.Change `json:"change"`
}

// Place is one place of an app's part.
type Place struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Path string `json:"path"`
}

// Hand is one thing of an app that somebody changed by hand: it differs
// from the version last taken, and no change in use says so.
type Hand struct {
	// ID is the same for as long as the same places differ, whatever they
	// hold: what was said about it stays said while somebody goes on with it.
	ID   string `json:"id"`
	Type string `json:"type"`
	Part string `json:"part"`
	// Name is what the part is called, Thing the thing in it, "" for all of
	// the part, and Lines what differs, in words.
	Name  string   `json:"name"`
	Thing string   `json:"thing"`
	Lines []string `json:"lines"`
	// Hash changes whenever what the places hold does: something said about
	// it earlier may no longer be true.
	Hash string `json:"hash"`
	// Pointed is the thing as pointing at it in the running app names it,
	// "<prefab>:<key path>", or "" for what cannot be pointed at.
	Pointed string        `json:"pointed"`
	Places  []Place       `json:"places"`
	Changes []diff.Change `json:"changes"`
	// By is the person who changed it last, as text, or Agent the agent, ""
	// when that cannot be told; Actor who did it for them, such as the chat; At when.
	By    string    `json:"by"`
	Agent string    `json:"agent"`
	Actor string    `json:"actor"`
	At    time.Time `json:"at"`
	// Did is the operations that made it, to keep with its sentence.
	Did replay.Change `json:"change"`
	// Data says that it changes what is kept, Removes that it takes
	// something away.
	Data    bool `json:"data"`
	Removes bool `json:"removes"`
}

// thing is the part of a path that names one thing of a part: a node of a
// template, a field, an item of a list. All of a graph is one thing.
func thing(typ, id, path string) string {
	root := typ + ":" + id
	rest, ok := strings.CutPrefix(path, root)
	if !ok || rest == "" || typ == "graph" {
		return root
	}
	if tree, ok := strings.CutPrefix(rest, ".tree."); ok {
		at, _, _ := strings.Cut(tree, ".")
		return root + ".tree." + at
	}
	if i := strings.LastIndex(rest, "]"); i >= 0 {
		return root + rest[:i+1]
	}
	if fields, ok := strings.CutPrefix(rest, ".fields."); ok {
		at, _, _ := strings.Cut(fields, ".")
		return root + ".fields." + at
	}
	at, _, _ := strings.Cut(rest[1:], ".")
	return root + "." + at
}

// ByHand works out what of an app was changed by hand: everything in which
// its main differs from the version last taken, without what the changes
// named did. It is worked out each time it is asked, from the app itself,
// so nothing is kept that could say otherwise. Nothing is written.
func ByHand(args features.ServiceArgs, d Deps, app string, named []Named) ([]Hand, error) {
	resource := apps.Resource(args.Principal, app)
	if err := authz.Check(args.Context(), args.Principal, "app.read", resource).Err("app.read", resource); err != nil {
		return nil, err
	}
	ctx, tenant := args.Context(), args.Principal.TenantID
	a, err := branches.AppOf(ctx, d.Projections, tenant, app)
	if err != nil {
		return nil, log.Wrap(err)
	}
	out := []Hand{}
	if len(a.Taken.Parts) == 0 {
		// Made here and taken from nowhere: there is no version to tell
		// what was changed by hand from
		return out, nil
	}
	now := map[string]branches.Draft{}
	for _, x := range a.Now {
		now[x.Key()] = x
	}
	said := func(typ, id, path string) bool {
		return slices.ContainsFunc(named, func(n Named) bool { return n.Did.Touches(typ, id, path) })
	}
	for _, o := range a.Own {
		k := o.Type + "." + o.ID
		base, end := diff.Definition(o.Type, a.Taken.Parts[k].Value), diff.Definition(o.Type, now[k].Value)
		// The places as merges and operations name them, each with the
		// thing it is in
		all := diff.Places(o.Type, o.ID, base, end)
		var order []string
		groups := map[string][]string{}
		for _, p := range all {
			if said(o.Type, o.ID, strings.TrimSuffix(p, "#order")) {
				continue
			}
			t := thing(o.Type, o.ID, strings.TrimSuffix(p, "#order"))
			if _, ok := groups[t]; !ok {
				order = append(order, t)
			}
			groups[t] = append(groups[t], p)
		}
		if len(order) == 0 {
			continue
		}
		done, err := replay.OnMain(ctx, d.replay().Projections, tenant, o.Type, o.ID)
		if err != nil {
			return nil, log.Wrapf(err, "cannot read what was done to %s %s", o.Type, o.ID)
		}
		name := diff.PartName(o.Type, o.ID, now[k].Value, a.Taken.Parts[k].Value)
		for _, t := range order {
			h := Hand{Type: o.Type, Part: o.ID, Name: name, Thing: diff.Where(o.Type, o.ID, t), Lines: []string{}, Changes: []diff.Change{},
				Data: o.Type == "entity", Did: replay.Change{App: app, Ops: []replay.Op{}, Parts: []replay.Part{}}}
			// In words: the part as it was taken with this thing alone as
			// it is now, beside the part as it was taken
			only := end
			if base != nil && end != nil {
				only, _ = diff.Some(o.Type, o.ID, base, end, slices.DeleteFunc(slices.Clone(all), func(p string) bool { return slices.Contains(groups[t], p) }))
			}
			sum := sha256.New()
			for _, p := range groups[t] {
				h.Places = append(h.Places, Place{Type: o.Type, ID: o.ID, Path: p})
			}
			for _, c := range diff.Definitions(o.Type, o.ID, orNone(base), orNone(only)) {
				h.Changes = append(h.Changes, c)
				h.Lines = append(h.Lines, diff.Say(o.Type, o.ID, c))
				h.Removes = h.Removes || c.Kind == diff.Removed
				sum.Write([]byte(c.Path + "\x00" + c.Kind + "\x00" + diff.Value(c.After) + "\x00"))
			}
			h.ID = handID(o.Type, o.ID, t)
			h.Pointed = pointed(o, t)
			h.Hash = hex.EncodeToString(sum.Sum(nil))[:16]
			for _, op := range done {
				if op.By == 0 && op.Agent == 0 {
					continue // the server's own, such as seeding: part of what was taken
				}
				one := replay.Change{Ops: []replay.Op{op.Op}}
				if !slices.ContainsFunc(h.Places, func(x Place) bool { return one.Touches(x.Type, x.ID, strings.TrimSuffix(x.Path, "#order")) }) {
					continue
				}
				h.Did.Ops = append(h.Did.Ops, op.Op)
				h.By, h.Agent, h.Actor, h.At = "", "", op.Actor, op.At
				if op.By != 0 {
					h.By = strconv.FormatUint(op.By, 10)
				}
				if op.Agent != 0 {
					h.Agent = strconv.FormatUint(op.Agent, 10)
				}
			}
			h.Did.Parts = append(h.Did.Parts, replay.Part{Type: o.Type, ID: o.ID, Base: raw(base), End: raw(end)})
			out = append(out, h)
		}
	}
	return out, nil
}

// pointed is a template's node as pointing at it names it: its key path,
// which the part's own changes hold, found by the node's key.
func pointed(o branches.PartDiff, thing string) string {
	if o.Type != "prefab" || !strings.HasSuffix(thing, "]") {
		return ""
	}
	key := thing[strings.LastIndex(thing, "[")+1 : len(thing)-1]
	for _, c := range o.Changes {
		_, tree, ok := strings.Cut(c.Path, ".tree.")
		if !ok {
			continue
		}
		at, _, _ := strings.Cut(tree, ".")
		if at == key || strings.HasSuffix(at, "/"+key) {
			return o.ID + ":" + at
		}
	}
	return ""
}

// orNone is a definition, or nothing where there is none.
func orNone(def map[string]any) any {
	if def == nil {
		return nil
	}
	return def
}

func raw(def map[string]any) json.RawMessage {
	if def == nil {
		return nil
	}
	out, _ := json.Marshal(def)
	return out
}

// handID names a thing changed by hand, in letters a record id may hold.
func handID(typ, id, thing string) string {
	sum := sha256.Sum256([]byte(typ + "." + id + "\x00" + thing))
	return "h" + hex.EncodeToString(sum[:])[:15]
}
