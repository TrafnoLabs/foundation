package diff

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// Conflict is one place where both sides changed a part differently since
// their base (forge 19e): the base's value and each side's, absent ones
// left out. Ours is the side merged into (the target), theirs the side
// merged from (the source).
type Conflict struct {
	Path   string `json:"path"`
	Base   any    `json:"base,omitempty"`
	Ours   any    `json:"ours,omitempty"`
	Theirs any    `json:"theirs,omitempty"`
	// Absent names the sides that have no value there: base, ours, theirs
	Absent []string `json:"absent,omitempty"`
	// Twice is where theirs says the words that ours says here, when that is
	// the conflict: neither changed the other's place (part 97h-1)
	Twice string `json:"twice,omitempty"`
}

// Resolution is what a conflict's path takes: ours, theirs, base, or a
// value given.
type Resolution struct {
	Take  string `json:"take"` // ours, theirs, base or value
	Value any    `json:"value,omitempty"`
}

// missing marks a value a side does not have.
type missingT struct{}

var missing = missingT{}

// Merge3 is the structural three-way merge of a part's definitions (forge
// 19e): base, ours and theirs (nil for no part). Changes at different
// paths merge; changes at one path that agree merge; a graph node's
// position never conflicts, nor does an order both sides changed (ours
// wins); an item theirs moved or added stands where it does there; other disagreements, a value set
// two ways or an item removed on one side and changed on the other, are
// conflicts, which take ours in merged until resolved. resolved gives the
// value a conflict's path takes. merged is nil when the part is gone.
func Merge3(typ, id string, base, ours, theirs map[string]any, resolved map[string]Resolution) (merged map[string]any, conflicts []Conflict) {
	merged, conflicts, _ = Merge3Settled(typ, id, base, ours, theirs, resolved)
	return merged, conflicts
}

// Settled is a conflict with what was chosen for it, for a person to see
// and to choose again (forge 393h-3).
type Settled struct {
	Conflict
	Resolution
}

// Merge3Settled is Merge3 that also tells the conflicts its resolutions
// settled.
func Merge3Settled(typ, id string, base, ours, theirs map[string]any, resolved map[string]Resolution) (merged map[string]any, conflicts []Conflict, settled []Settled) {
	m := &merger{resolved: resolved, conflicts: []Conflict{}, settled: []Settled{}}
	if typ == "gameArea" {
		m.together = placeKeys
	}
	m.keys = keysFor(typ)
	b := orMissing(base)
	o, t, again := followMoves(typ, b, orMissing(ours), orMissing(theirs))
	v := m.merge(typ+":"+id, b, o, t)
	// Its lists in the order both sides gave them (forge 97e-1). Where both
	// put one list in another order ours stays: an order is nothing a
	// person could be asked to choose by its keys
	v = (&arranger{keys: m.keys}).arrange(typ+":"+id, b, o, t, v)
	if typ == "prefab" && b != missing && o != missing && t != missing && v != missing {
		v = m.twice(typ+":"+id, o, t, v)
	}
	v = again(v)
	out, _ := v.(map[string]any)
	return out, m.conflicts, m.settled
}

// keysFor is how the lists of a part of type typ are keyed.
func keysFor(typ string) keyOf {
	switch typ {
	case "app":
		return func(path string) func(any) string {
			if k := manifestKeys(path); k != nil {
				return k
			}
			return genericKeys(path)
		}
	case "graph":
		return graphKeys
	case "prefab":
		return prefabKeys
	}
	if k, ok := declaredKind(typ); ok {
		return declaredKeys(k)
	}
	return genericKeys
}

func orMissing(v map[string]any) any {
	if v == nil {
		return missing
	}
	return v
}

type merger struct {
	keys keyOf
	// together names the keys of the object at a path that are one value,
	// and what that value is called
	together  func(path string) (name string, keys []string)
	resolved  map[string]Resolution
	conflicts []Conflict
	settled   []Settled
}

// placeKeys keeps where a piece, a person or a thing of an area stands one value: half
// of one side's place and half of the other's is where neither put it.
func placeKeys(path string) (string, []string) {
	if s := strings.Split(path, "."); len(s) == 3 && (s[1] == "pieces" || s[1] == "npcs" || s[1] == "things") {
		return "place", []string{"x", "z", "rot", "facing"}
	}
	return "", nil
}

// one merges the keys of an object that are one value, and tells which.
func (m *merger) one(path string, b, o, t map[string]any, out map[string]any) []string {
	if m.together == nil {
		return nil
	}
	name, keys := m.together(path)
	if name == "" {
		return nil
	}
	of := func(v map[string]any) any {
		only := map[string]any{}
		for _, k := range keys {
			if x, ok := v[k]; ok {
				only[k] = x
			}
		}
		return only
	}
	var took any
	switch bv, ov, tv := of(b), of(o), of(t); {
	case eq(ov, tv), eq(bv, tv):
		took = ov
	case eq(bv, ov):
		took = tv
	default:
		if len(b) == 0 {
			bv = missing
		}
		took = m.conflict(path+"."+name, bv, ov, tv)
	}
	only, ok := took.(map[string]any)
	if !ok {
		only, _ = of(o).(map[string]any) // it stands somewhere, whatever was given
	}
	maps.Copy(out, only)
	return keys
}

func eq(a, b any) bool {
	if a == missing || b == missing {
		return a == b
	}
	if empty(a) && empty(b) {
		return true
	}
	return reflect.DeepEqual(a, b)
}

func (m *merger) merge(path string, b, o, t any) any {
	switch {
	case eq(o, t):
		return o
	case eq(b, o):
		return t
	case eq(b, t):
		return o
	}
	if strings.HasSuffix(path, ".position") {
		return o // layout never conflicts: the target's position wins
	}
	bm, bok := asMap(b)
	om, ook := asMap(o)
	tm, tok := asMap(t)
	if b == missing && ook && tok {
		bm, bok = map[string]any{}, true // both added it: merge what each holds
	}
	if bok && ook && tok {
		out := map[string]any{}
		one := m.one(path, bm, om, tm, out)
		for _, k := range unionOf(bm, om, tm) {
			if slices.Contains(one, k) {
				continue
			}
			v := m.merge(path+"."+k, get(bm, k), get(om, k), get(tm, k))
			if v != missing {
				out[k] = v
			}
		}
		return out
	}
	bl, bok := asList(b)
	ol, ook := asList(o)
	tl, tok := asList(t)
	if b == missing && ook && tok {
		bl, bok = []any{}, true
	}
	if bok && ook && tok {
		if key := m.keys(path); key != nil && keyed(bl, key) && keyed(ol, key) && keyed(tl, key) {
			return m.list(path, bl, ol, tl, key)
		}
		if strings.HasPrefix(path, "gameArea:") && strings.HasSuffix(path, ".land.heights") {
			if v, ok := corners(bl, ol, tl); ok {
				return v
			}
		}
	}
	return m.conflict(path, b, o, t)
}

// corners merges the heights under an area corner by corner, so that a hill
// made on one side and a harbour on the other are both there; not ok where
// both changed one corner two ways, or its size.
func corners(b, o, t []any) (any, bool) {
	if len(b) != len(o) || len(b) != len(t) {
		return nil, false
	}
	out := make([]any, len(o))
	for z := range o {
		br, bok := b[z].([]any)
		or, ook := o[z].([]any)
		tr, tok := t[z].([]any)
		if !bok || !ook || !tok || len(br) != len(or) || len(br) != len(tr) {
			return nil, false
		}
		row := slices.Clone(or)
		for x := range row {
			switch {
			case or[x] == tr[x], tr[x] == br[x]:
			case or[x] == br[x]:
				row[x] = tr[x]
			default:
				return nil, false
			}
		}
		out[z] = row
	}
	return out, true
}

// list merges a keyed list: ours' order, theirs' new items after them.
func (m *merger) list(path string, b, o, t []any, key func(any) string) any {
	bi, oi, ti := index(b, key), index(o, key), index(t, key)
	at := func(l []any, idx map[string]int, k string) any {
		if i, ok := idx[k]; ok {
			return l[i]
		}
		return missing
	}
	out := []any{}
	seen := map[string]bool{}
	var order []string
	for _, it := range o {
		order = append(order, key(it))
	}
	for _, it := range t {
		if _, ok := oi[key(it)]; !ok {
			order = append(order, key(it))
		}
	}
	for _, it := range b {
		if k := key(it); !slices.Contains(order, k) {
			order = append(order, k) // removed on both sides: merges to nothing
		}
	}
	for _, k := range order {
		if seen[k] {
			continue
		}
		seen[k] = true
		v := m.merge(fmt.Sprintf("%s[%s]", path, k), at(b, bi, k), at(o, oi, k), at(t, ti, k))
		if v != missing {
			out = append(out, v)
		}
	}
	return out
}

func (m *merger) conflict(path string, b, o, t any) any {
	c := Conflict{Path: path}
	for _, side := range []struct {
		name string
		v    any
		set  *any
	}{{"base", b, &c.Base}, {"ours", o, &c.Ours}, {"theirs", t, &c.Theirs}} {
		if side.v == missing {
			c.Absent = append(c.Absent, side.name)
		} else {
			*side.set = side.v
		}
	}
	if r, ok := m.resolved[path]; ok {
		m.settled = append(m.settled, Settled{Conflict: c, Resolution: r})
		switch r.Take {
		case "theirs":
			return t
		case "base":
			return b
		case "value":
			if r.Value == nil {
				return missing
			}
			return r.Value
		}
		return o
	}
	m.conflicts = append(m.conflicts, c)
	return o
}

func asMap(v any) (map[string]any, bool) {
	if v == missing {
		return nil, false
	}
	x, ok := v.(map[string]any)
	return x, ok
}

func asList(v any) ([]any, bool) {
	if v == missing {
		return nil, false
	}
	x, ok := v.([]any)
	return x, ok
}

func get(m map[string]any, k string) any {
	if v, ok := m[k]; ok {
		return v
	}
	return missing
}

func unionOf(ms ...map[string]any) []string {
	keys := map[string]any{}
	for _, m := range ms {
		for k := range m {
			keys[k] = true
		}
	}
	return union(keys, nil)
}

// genericKeys keys lists of objects that all have an id or a key.
func genericKeys(path string) func(any) string {
	return by("id", "key")
}

func graphKeys(path string) func(any) string {
	if strings.HasSuffix(path, ".edges") {
		return func(e any) string {
			m, _ := e.(map[string]any)
			end := func(k string) string {
				x, _ := m[k].(map[string]any)
				return fmt.Sprintf("%v.%v", x["node"], x["pin"])
			}
			return end("from") + "->" + end("to")
		}
	}
	return by("id", "name")
}

func prefabKeys(path string) func(any) string {
	return by("key", "id", "name")
}

// Definition is a part's definition in a draft state (nil for none or
// a removed part), as plain JSON values, for Merge3.
func Definition(typ string, raw json.RawMessage) map[string]any { return definition(typ, raw) }

// WithDefinition is a draft state with its definition replaced by def.
func WithDefinition(typ string, state json.RawMessage, def map[string]any) (json.RawMessage, error) {
	var v map[string]any
	if kept, ok := isBare(typ); ok && json.Unmarshal(state, &v) == nil {
		out := maps.Clone(def)
		for _, k := range kept {
			if was, ok := v[k]; ok {
				out[k] = was
			}
		}
		return json.Marshal(out)
	}
	if len(state) > 0 && json.Unmarshal(state, &v) == nil && v[Inner[typ]] != nil {
		// The version it was published as is the state's, not a definition's
		if was, ok := v[Inner[typ]].(map[string]any); ok && was["version"] != nil && def["version"] == nil {
			def = maps.Clone(def)
			def["version"] = was["version"]
		}
		v[Inner[typ]] = def
		return json.Marshal(v)
	}
	return json.Marshal(def)
}
