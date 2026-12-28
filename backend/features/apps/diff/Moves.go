package diff

import (
	"maps"
	"slices"
)

// A block of a page that one side moved and the other changed where it
// stood (forge 97g) is one block, known by its key: it goes where the one
// put it, as the other left it. The merge knows a place by its path, so
// such a move is taken back before it and made again on what was merged.

// spot is where a block of a template stands.
type spot struct {
	parent, slot string
	before       []string // the keys that stand before it there, nearest last
}

// blockMove is a block one side put under another parent.
type blockMove struct {
	key string
	to  spot
}

// followMoves gives ours and theirs with the moves of blocks the other side
// changed taken back, and what makes them again on the merged definition.
func followMoves(typ string, base, ours, theirs any) (o, t any, again func(any) any) {
	o, t, again = ours, theirs, func(v any) any { return v }
	b, bok := asMap(base)
	om, ook := asMap(ours)
	tm, tok := asMap(theirs)
	if typ != "prefab" || !bok || !ook || !tok {
		return
	}
	var moves []blockMove
	back := func(mover, other map[string]any) map[string]any {
		out := maps.Clone(mover)
		for _, k := range sortedByPath(flatten(b["template"])) {
			bt, mt, ot := flatten(b["template"]), flatten(out["template"]), flatten(other["template"])
			was, now, there := bt[k], mt[k], ot[k]
			if now.path == "" || there.path == "" || was.parentKey == "" ||
				!samePlace(was, there) || samePlace(was, now) || mt[was.parentKey].path == "" {
				continue
			}
			if eq(blockOf(b["template"], k), blockOf(other["template"], k)) || within(mt, was.parentKey, k) {
				continue // the other side left it alone, or it now holds what held it
			}
			moves = append(moves, blockMove{key: k, to: spotOf(out["template"], k)})
			out["template"] = moveBlock(out["template"], k, spotOf(b["template"], k))
		}
		return out
	}
	o, t = back(om, tm), back(tm, om)
	return o, t, func(v any) any {
		m, ok := asMap(v)
		if !ok || len(moves) == 0 {
			return v
		}
		out := maps.Clone(m)
		for _, x := range slices.Backward(moves) {
			nodes := flatten(out["template"])
			if nodes[x.key].path == "" || nodes[x.to.parent].path == "" || within(nodes, x.to.parent, x.key) {
				continue // it, or where it went, is gone
			}
			out["template"] = moveBlock(out["template"], x.key, x.to)
		}
		return out
	}
}

func samePlace(a, b treeNode) bool { return a.parentKey == b.parentKey && a.slot == b.slot }

// within reports whether the block k is the block in or stands in it.
func within(nodes map[string]treeNode, k, in string) bool {
	for n := 0; k != "" && n <= len(nodes); n++ {
		if k == in {
			return true
		}
		k = nodes[k].parentKey
	}
	return false
}

// blockOf is the block k of a template with all it holds.
func blockOf(tree any, k string) any {
	var found any = missing
	eachList(tree, func(_ map[string]any, _ string, l []any) []any {
		for _, c := range l {
			if m, ok := c.(map[string]any); ok && m["key"] == k {
				found = c
			}
		}
		return l
	})
	return found
}

func spotOf(tree any, k string) spot {
	var out spot
	eachList(tree, func(n map[string]any, slot string, l []any) []any {
		keys := keysOf(l, by("key"))
		if i := slices.Index(keys, k); i >= 0 {
			key, _ := n["key"].(string)
			out = spot{parent: key, slot: slot, before: keys[:i]}
		}
		return l
	})
	return out
}

// moveBlock is a template with the block k at a spot of it.
func moveBlock(tree any, k string, to spot) any {
	block := blockOf(tree, k)
	if block == missing {
		return tree
	}
	out := eachList(tree, func(_ map[string]any, _ string, l []any) []any {
		return slices.DeleteFunc(slices.Clone(l), func(c any) bool {
			m, ok := c.(map[string]any)
			return ok && m["key"] == k
		})
	})
	return eachNode(out, func(n map[string]any) map[string]any {
		if n["key"] != to.parent {
			return n
		}
		put := func(l []any) []any {
			keys, at := keysOf(l, by("key")), 0
			for _, b := range slices.Backward(to.before) {
				if i := slices.Index(keys, b); i >= 0 {
					at = i + 1
					break
				}
			}
			return slices.Insert(slices.Clone(l), at, block)
		}
		n = maps.Clone(n)
		if to.slot == "" {
			n["children"] = put(list(n["children"]))
			return n
		}
		slots, _ := n["slots"].(map[string]any)
		if slots = maps.Clone(slots); slots == nil {
			slots = map[string]any{}
		}
		slots[to.slot] = put(list(slots[to.slot]))
		n["slots"] = slots
		return n
	})
}

// eachNode is a template with each block as f gives it, outermost first.
func eachNode(tree any, f func(map[string]any) map[string]any) any {
	n, ok := tree.(map[string]any)
	if !ok {
		return tree
	}
	return eachList(f(n), func(_ map[string]any, _ string, l []any) []any {
		out := make([]any, len(l))
		for i, c := range l {
			out[i] = c
			if m, ok := c.(map[string]any); ok {
				out[i] = f(m)
			}
		}
		return out
	})
}

// eachList is a template with each list of blocks in it as f gives it, for
// the block that holds it and the slot ("" for its children).
func eachList(tree any, f func(n map[string]any, slot string, l []any) []any) any {
	n, ok := tree.(map[string]any)
	if !ok {
		return tree
	}
	in := func(slot string, v any) any {
		l, ok := asList(v)
		if !ok {
			return v
		}
		l = f(n, slot, l)
		out := make([]any, len(l))
		for i, c := range l {
			out[i] = eachList(c, f)
		}
		return out
	}
	out := maps.Clone(n)
	if c, ok := n["children"]; ok {
		out["children"] = in("", c)
	}
	if slots, ok := n["slots"].(map[string]any); ok {
		s := make(map[string]any, len(slots))
		for k, v := range slots {
			s[k] = in(k, v)
		}
		out["slots"] = s
	}
	return out
}
