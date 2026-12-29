package changes

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// What a change does to a thing.
const (
	Makes   = "makes"
	Alters  = "changes"
	Deletes = "deletes"
	Revives = "brings back"
)

// Item is one thing a preview makes, changes or deletes.
type Item struct {
	Does string `json:"does"`
	Kind string `json:"kind"`          // what it is, such as Form or blueprint
	App  string `json:"app,omitempty"` // the app it belongs to, by name
	Name string `json:"name,omitempty"`
	Type string `json:"type"` // its target type: an entity type's id, graph, prefab …
	ID   string `json:"id"`
	// Fields are what differs, by name, before and after.
	Fields []Field `json:"fields,omitempty"`
	// Hidden is set when the caller may change it, through an app's
	// command, but not read it: its name and values are left out.
	Hidden bool `json:"hidden,omitempty"`
	// Named has the summary name it when it is made too, for one that the
	// person approves by what it is.
	Named bool `json:"-"`
}

// Field is one value that differs. Long texts are cut.
type Field struct {
	Field  string `json:"field"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	// WorkedOut is set on a field Axiom computes from the others.
	WorkedOut bool `json:"workedOut,omitempty"`
}

// describer names what a plan changes, as the caller may see it.
type describer struct {
	args  features.ServiceArgs
	deps  Deps
	plan  bus.Plan
	ops   []live.Op
	back  bool // it takes a change back
	types map[string]*records.EntityType
	named map[string]string // titles of related records, by <type>.<id>
	apps  map[string]string
}

// items is one entry per thing that differs in the end, in the order the
// commands change them.
func (d *describer) items() []Item {
	d.types, d.named, d.apps = map[string]*records.EntityType{}, map[string]string{}, map[string]string{}
	var order []live.Target
	best := map[live.Target]bus.Changed{}
	for _, c := range d.plan.Changed {
		if strings.HasPrefix(c.Target.Type, "_") {
			continue // Axiom's own, such as a counter
		}
		old, seen := best[c.Target]
		if !seen {
			order = append(order, c.Target)
		}
		// Several projections may keep a target: the one its command
		// decides against is its state
		if !seen || (c.Projector == d.projection(c.Op) && old.Projector != d.projection(old.Op)) {
			best[c.Target] = c
		}
	}
	var out []Item
	for _, t := range order {
		c := best[t]
		if len(c.Before) == 0 && len(c.After) == 0 || bytes.Equal(c.Before, c.After) {
			continue
		}
		if t.Area == live.AreaRecords {
			out = append(out, d.record(c))
		} else {
			out = append(out, d.other(c))
		}
	}
	return out
}

func (d *describer) projection(op int) string {
	cmd, _ := d.deps.Bus.CommandFor(d.args, d.ops[op].Command)
	return cmd.Projection
}

func does(c bus.Changed, gone func(json.RawMessage) bool) string {
	before, after := len(c.Before) > 0 && !gone(c.Before), len(c.After) > 0 && !gone(c.After)
	switch {
	case before && after:
		return Alters
	case before:
		return Deletes
	case len(c.Before) > 0 && after:
		return Revives
	}
	return Makes
}

func (d *describer) entity(id string) *records.EntityType {
	if e, ok := d.types[id]; ok {
		return e
	}
	var out *records.EntityType
	if e, problems := data.Entity(d.args, d.deps.Records.Projections, id); problems == nil {
		out = &e
	}
	d.types[id] = out
	return out
}

// app is an app by its name, from its owner (app:<id>).
func (d *describer) app(owner string) string {
	id, ok := strings.CutPrefix(owner, "app:")
	if !ok || id == "" {
		return ""
	}
	if n, ok := d.apps[id]; ok {
		return n
	}
	name := id
	if in, ok := installs.Get(d.args.Context(), d.deps.Records.Projections, d.args.Principal.TenantID, id); ok && in.Version.Manifest.Name != "" {
		name = in.Version.Manifest.Name
	}
	d.apps[id] = oneLine(name, 60)
	return d.apps[id]
}

func never(json.RawMessage) bool { return false }

func (d *describer) record(c bus.Changed) Item {
	it := Item{Does: does(c, never), Kind: c.Target.Type, Type: c.Target.Type, ID: c.Target.ID}
	e := d.entity(c.Target.Type)
	if e == nil {
		it.Hidden = true
		return it
	}
	it.Kind, it.App = oneLine(e.Name, 60), d.app(e.Owner)
	before, after := recordOf(c.Before), recordOf(c.After)
	if d.back && before == nil {
		it.Does = Revives
	}
	if !d.readable(e, before) || !d.readable(e, after) {
		it.Hidden = true
		return it
	}
	it.Name = d.title(e, after)
	if after == nil {
		it.Name = d.title(e, before)
		return it // what it held goes with it; its name says which
	}
	for _, f := range e.Fields {
		if f.Hidden || bytes.Equal(before[f.ID], after[f.ID]) || (records.IsNull(before[f.ID]) && records.IsNull(after[f.ID])) {
			continue
		}
		it.Fields = append(it.Fields, Field{Field: f.Name, Before: d.shown(f, before[f.ID]), After: d.shown(f, after[f.ID]), WorkedOut: records.IsComputed(f)})
	}
	return it
}

func recordOf(raw json.RawMessage) data.Record {
	if len(raw) == 0 {
		return nil
	}
	var r data.Record
	_ = json.Unmarshal(raw, &r)
	return r
}

// readable applies what every read of a record does: the caller's
// record.read on its type and the type's read rule. An app's command may
// change what its sender may not see, and a preview must not show it.
func (d *describer) readable(e *records.EntityType, r data.Record) bool {
	if r == nil {
		return true
	}
	if !authz.Check(d.args.Context(), d.args.Principal, "record.read", records.Resource(d.args.Principal, e.ID)).Allowed {
		return false
	}
	rule, _ := e.RuleFor(d.args.Context(), d.args.Principal, "read")
	return records.Allows(rule, r, d.args.Principal)
}

func (d *describer) title(e *records.EntityType, r data.Record) string {
	if e.TitleField == "" || records.IsNull(r[e.TitleField]) {
		return ""
	}
	for _, f := range e.Fields {
		if f.ID == e.TitleField {
			return oneLine(d.shown(f, r[f.ID]), 60)
		}
	}
	return ""
}

// shown is a value as a person reads it: an option by its name, a related
// record by its title, a text as it is.
func (d *describer) shown(f records.Field, v json.RawMessage) string {
	if records.IsNull(v) {
		return ""
	}
	var one string
	isText := json.Unmarshal(v, &one) == nil
	name := func(id string) string {
		switch {
		case f.Relation != nil:
			if n := d.related(f.Relation.Entity, id); n != "" {
				return n + " (" + id + ")"
			}
		case len(f.Options) > 0:
			for _, o := range f.Options {
				if o.ID == id {
					return o.Name
				}
			}
		}
		return id
	}
	if isText {
		return cut(name(one))
	}
	var many []string
	if (f.Relation != nil || len(f.Options) > 0) && json.Unmarshal(v, &many) == nil {
		for i := range many {
			many[i] = name(many[i])
		}
		return cut(strings.Join(many, ", "))
	}
	var file struct {
		Name string `json:"name"`
	}
	if f.Type == "file" && json.Unmarshal(v, &file) == nil && file.Name != "" {
		return cut(file.Name)
	}
	return cut(string(v))
}

// related is a related record's title: one the commands make, or one the
// caller may read.
func (d *describer) related(entity, id string) string {
	k := entity + "." + id
	if n, ok := d.named[k]; ok {
		return n
	}
	d.named[k] = ""
	if entity == records.UserEntity {
		n, err := strconv.ParseUint(id, 10, 64)
		if err == nil && d.deps.Records.Users != nil {
			d.named[k] = oneLine(d.deps.Records.Users(d.args.Principal.TenantID, []uint64{n})[n].DisplayName, 60)
		}
		return d.named[k]
	}
	e := d.entity(entity)
	if e == nil {
		return ""
	}
	var r data.Record
	for _, c := range d.plan.Changed {
		if c.Target.Type == entity && c.Target.ID == id && len(c.After) > 0 {
			r = recordOf(c.After)
		}
	}
	if r == nil {
		r, _, _ = data.Get(d.args, d.deps.Records, entity, id)
	}
	if r != nil && d.readable(e, r) {
		d.named[k] = d.title(e, r)
	}
	return d.named[k]
}

// Definitions by their target types, where the type is not its own name.
var kinds = map[string]string{"entity": "entity type", "graph": "blueprint", "appInstall": "installed app", "appVersion": "app version", "appBranch": "app branch"}

// house are a definition's own bookkeeping, left out of what differs.
var house = []string{"rev", "updatedBy", "updatedAt", "createdBy", "createdAt", "publishedBy", "publishedAt", "version", "published", "publishedRev", "problems", "id"}

func (d *describer) other(c bus.Changed) Item {
	flagged := func(raw json.RawMessage) bool {
		m := body(raw)
		return truthy(m["deleted"]) || truthy(m["hidden"])
	}
	it := Item{Does: does(c, flagged), Kind: cmp.Or(kinds[c.Target.Type], words(c.Target.Type)), Type: c.Target.Type, ID: c.Target.ID}
	before, after := body(c.Before), body(c.After)
	state := after
	if len(state) == 0 {
		state = before
	}
	it.App = d.app(text(state["owner"]))
	// The caller may change the target of a command of theirs; what else
	// it changes, and an app's own data, they may not be able to read
	own := slices.ContainsFunc(d.ops, func(o live.Op) bool { return o.Target == c.Target.ID })
	if !own || c.Target.Area != live.AreaDefinitions {
		it.Hidden = true
		return it
	}
	it.Name = oneLine(cmp.Or(text(state["name"]), text(state["title"]), c.Target.ID), 60)
	if it.Does == Deletes {
		return it
	}
	keys := maps.Clone(before)
	if keys == nil {
		keys = map[string]json.RawMessage{}
	}
	maps.Copy(keys, after)
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		if slices.Contains(house, k) || bytes.Equal(before[k], after[k]) || (empty(before[k]) && empty(after[k])) {
			continue
		}
		it.Fields = append(it.Fields, Field{Field: words(k), Before: raw(before[k]), After: raw(after[k])})
	}
	return it
}

// body is a definition's fields: a draft may hold its document under its
// kind beside its rev (a graph's under graph).
func body(state json.RawMessage) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if len(state) == 0 || json.Unmarshal(state, &m) != nil {
		return nil
	}
	if _, named := m["name"]; !named {
		for _, k := range []string{"graph", "prefab", "entity", "app", "manifest", "guide", "definition"} {
			var inner map[string]json.RawMessage
			if json.Unmarshal(m[k], &inner) == nil && len(inner) > 0 {
				for _, flag := range []string{"deleted", "hidden", "owner"} {
					if v, ok := m[flag]; ok && inner[flag] == nil {
						inner[flag] = v
					}
				}
				return inner
			}
		}
	}
	return m
}

func truthy(v json.RawMessage) bool { return string(v) == "true" }

func empty(v json.RawMessage) bool {
	s := string(v)
	return s == "" || s == "null" || s == "[]" || s == "{}" || s == `""` || s == "false"
}

func text(v json.RawMessage) string {
	var s string
	_ = json.Unmarshal(v, &s)
	return s
}

func raw(v json.RawMessage) string {
	if empty(v) {
		return ""
	}
	if s := text(v); s != "" {
		return cut(s)
	}
	return cut(string(v))
}

// words is an id as words: gameWorld is game world.
func words(id string) string {
	var b strings.Builder
	for i, r := range id {
		if unicode.IsUpper(r) && i > 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

const maxText = 600

func cut(s string) string {
	n := utf8.RuneCountInString(s)
	if n <= maxText {
		return s
	}
	return string([]rune(s)[:maxText]) + fmt.Sprintf("… (%d more characters)", n-maxText)
}

// oneLine is a name for the summary: one line, no control characters.
func oneLine(s string, most int) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }), " ")
	if utf8.RuneCountInString(s) > most {
		s = string([]rune(s)[:most-1]) + "…"
	}
	return s
}

// summarize is the line the person approves, which apply is given back
// word for word: the tenant first, what is made, changed and deleted in
// which app, and what they could not take back.
func summarize(tenant string, items []Item, follows []Follow, final bool) string {
	var parts []string
	for _, verb := range []string{Makes, Revives, Alters, Deletes} {
		type group struct{ kind, app string }
		var order []group
		found, named := map[group][]string{}, map[group]bool{}
		for _, it := range items {
			if it.Does != verb {
				continue
			}
			g := group{it.Kind, it.App}
			if found[g] == nil {
				order = append(order, g)
			}
			found[g] = append(found[g], it.Name)
			named[g] = named[g] || it.Named
		}
		if len(order) == 0 {
			if verb == Deletes {
				parts = append(parts, "deletes nothing")
			}
			continue
		}
		var said []string
		for i, g := range order {
			names := found[g]
			kind := counted(g.kind, len(names))
			if named[g] { // Chronicle is its name, not a word for it
				kind = g.kind[:1] + kind[1:]
			}
			s := fmt.Sprintf("%d %s", len(names), kind)
			// What exists already is named where it can be, so the person
			// sees which
			if (verb != Makes || named[g]) && len(names) <= 3 && !slices.Contains(names, "") {
				for j, n := range names { // quoted, so a name cannot pass for more of the line
					names[j] = `"` + strings.ReplaceAll(n, `"`, "'") + `"`
				}
				s += " (" + strings.Join(names, ", ") + ")"
			}
			// An app is named once for the kinds of it that follow each other
			if g.app != "" && (i == len(order)-1 || order[i+1].app != g.app) {
				s += " in " + g.app
			}
			said = append(said, s)
		}
		parts = append(parts, verb+" "+join(said))
	}
	line := "In " + tenant + ": " + strings.Join(parts, "; ")
	if slices.ContainsFunc(follows, func(f Follow) bool { return len(f.Outside) > 0 }) {
		line += "; " + outsideWords
	}
	if final {
		line += "; " + finalWords
	}
	return line
}

func join(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// counted is a kind in the middle of a sentence, for one or several.
func counted(kind string, n int) string {
	r := []rune(kind)
	if len(r) > 1 && unicode.IsUpper(r[0]) && !unicode.IsUpper(r[1]) {
		r[0] = unicode.ToLower(r[0])
	}
	s := string(r)
	if n == 1 || s == "" {
		return s
	}
	switch {
	case strings.HasSuffix(s, "y") && len(r) > 1 && !strings.ContainsRune("aeiou", r[len(r)-2]):
		return s[:len(s)-1] + "ies"
	case strings.HasSuffix(s, "s"), strings.HasSuffix(s, "x"), strings.HasSuffix(s, "ch"), strings.HasSuffix(s, "sh"):
		return s + "es"
	}
	return s + "s"
}
