package diff

import (
	"fmt"
	"slices"
	"strings"
)

// Missing is the value of a place that has none, for MergeAt.
var Missing any = missing

// MergeAt is Merge3 of one place in a part of type typ, at a path as
// Merge3 writes it (prefab:row.template.props.columns), with its lists put
// in order (MergeOrdered). Missing is no value (forge 97c-3).
func MergeAt(typ, path string, base, ours, theirs any) (merged any, conflicts []Conflict) {
	m := &merger{keys: keysFor(typ), conflicts: []Conflict{}}
	v := m.merge(path, base, ours, theirs)
	a := &arranger{keys: m.keys}
	v = a.arrange(path, base, ours, theirs, v)
	return v, append(m.conflicts, a.conflicts...)
}

// MergeOrdered is Merge3 whose keyed lists are in the order both sides gave
// them: Merge3 keeps ours' order, so a list that only theirs put in another
// order would lose that. A list both sides put in different orders is a
// conflict at its path, its values the keys in each order.
func MergeOrdered(typ, id string, base, ours, theirs map[string]any) (map[string]any, []Conflict) {
	v, conflicts := MergeAt(typ, typ+":"+id, orMissing(base), orMissing(ours), orMissing(theirs))
	out, _ := v.(map[string]any)
	return out, conflicts
}

// unordered are the lists whose order says nothing.
func unordered(path string) bool {
	return strings.HasSuffix(path, ".edges") || strings.HasSuffix(path, ".variables") || (strings.HasPrefix(path, "graph:") && strings.HasSuffix(path, ".nodes"))
}

type arranger struct {
	keys      keyOf
	conflicts []Conflict
}

// arrange is a merged value with its lists in order.
func (a *arranger) arrange(path string, b, o, t, v any) any {
	if m, ok := asMap(v); ok {
		bm, _ := asMap(b)
		om, _ := asMap(o)
		tm, _ := asMap(t)
		out := make(map[string]any, len(m))
		for _, k := range union(m, nil) {
			out[k] = a.arrange(path+"."+k, get(bm, k), get(om, k), get(tm, k), m[k])
		}
		return out
	}
	l, ok := asList(v)
	key := a.keys(path)
	if !ok || key == nil || !keyed(l, key) {
		return v
	}
	sides := [3][]any{}
	idx := [3]map[string]int{}
	for i, s := range []any{b, o, t} {
		sl, _ := asList(s)
		if !keyed(sl, key) {
			return v
		}
		sides[i], idx[i] = sl, index(sl, key)
	}
	at := func(side int, k string) any {
		if i, ok := idx[side][k]; ok {
			return sides[side][i]
		}
		return missing
	}
	items := map[string]any{}
	for _, it := range l {
		k := key(it)
		items[k] = a.arrange(fmt.Sprintf("%s[%s]", path, k), at(0, k), at(1, k), at(2, k), it)
	}
	var order []string
	if unordered(path) {
		for _, it := range l {
			order = append(order, key(it))
		}
	} else {
		order = a.order(path, items, keysOf(sides[0], key), keysOf(sides[1], key), keysOf(sides[2], key))
	}
	out := make([]any, 0, len(l))
	for _, k := range order {
		out = append(out, items[k])
	}
	return out
}

func keysOf(l []any, key func(any) string) []string {
	out := make([]string, 0, len(l))
	for _, it := range l {
		out = append(out, key(it))
	}
	return out
}

// among keeps the keys that every other list holds.
func among(keys []string, others ...[]string) []string {
	return slices.DeleteFunc(slices.Clone(keys), func(k string) bool {
		return slices.ContainsFunc(others, func(l []string) bool { return !slices.Contains(l, k) })
	})
}

// order is the order of the merged items: that of the side that moved
// something, each item only the other side has after the one it follows
// there.
func (a *arranger) order(path string, items map[string]any, b, o, t []string) []string {
	bc, oc, tc := among(b, o, t), among(o, b, t), among(t, b, o)
	lead, other := o, t
	switch {
	case slices.Equal(oc, tc) || slices.Equal(bc, tc):
	case slices.Equal(bc, oc):
		lead, other = t, o
	default:
		a.conflicts = append(a.conflicts, Conflict{Path: path, Base: bc, Ours: oc, Theirs: tc})
	}
	var out []string
	for _, k := range lead {
		if _, ok := items[k]; ok {
			out = append(out, k)
		}
	}
	for i, k := range other {
		if _, ok := items[k]; !ok || slices.Contains(out, k) {
			continue
		}
		at := 0
		for j := i - 1; j >= 0; j-- {
			if p := slices.Index(out, other[j]); p >= 0 {
				at = p + 1
				break
			}
		}
		out = slices.Insert(out, at, k)
	}
	return out
}

// Touched is where two definitions of a part differ, as the paths Merge3's
// conflicts are at, and the keyed lists whose items, among those of among
// when it is given, are in another order. A graph node's position is not a
// difference.
func Touched(typ, id string, a, b, among map[string]any) (paths, reordered []string) {
	t := &toucher{keys: keysFor(typ), all: among == nil}
	t.walk(typ+":"+id, orMissing(a), orMissing(b), orMissing(among))
	return t.paths, t.reordered
}

type toucher struct {
	keys             keyOf
	all              bool
	paths, reordered []string
}

func (t *toucher) walk(path string, a, b, base any) {
	if eq(a, b) || strings.HasSuffix(path, ".position") {
		return
	}
	am, aok := asMap(a)
	bm, bok := asMap(b)
	if aok && bok {
		base, _ := asMap(base)
		for _, k := range union(am, bm) {
			t.walk(path+"."+k, get(am, k), get(bm, k), get(base, k))
		}
		return
	}
	al, aok := asList(a)
	bl, bok := asList(b)
	if a == missing || b == missing || empty(a) || empty(b) {
		// An empty list and one with items differ by the items
		aok, bok = aok || a == missing || a == nil, bok || b == missing || b == nil
	}
	key := t.keys(path)
	if !aok || !bok || (len(al) == 0 && len(bl) == 0) || key == nil || !keyed(al, key) || !keyed(bl, key) {
		t.paths = append(t.paths, path)
		return
	}
	ak, bk := keysOf(al, key), keysOf(bl, key)
	kept := [][]string{}
	basel, _ := asList(base)
	if !t.all {
		kept = append(kept, keysOf(basel, key))
	}
	if !unordered(path) && !slices.Equal(among(ak, append(kept, bk)...), among(bk, append(kept, ak)...)) {
		t.reordered = append(t.reordered, path)
	}
	ai, bi, basei := index(al, key), index(bl, key), index(basel, key)
	at := func(l []any, idx map[string]int, k string) any {
		if i, ok := idx[k]; ok {
			return l[i]
		}
		return missing
	}
	for _, k := range slices.Concat(ak, without(bk, ai)) {
		t.walk(fmt.Sprintf("%s[%s]", path, k), at(al, ai, k), at(bl, bi, k), at(basel, basei, k))
	}
}

// without are the keys not in idx.
func without(keys []string, idx map[string]int) []string {
	return slices.DeleteFunc(slices.Clone(keys), func(k string) bool { _, ok := idx[k]; return ok })
}
