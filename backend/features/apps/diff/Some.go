package diff

import (
	"fmt"
	"slices"
	"strings"
)

// OrderOf is the place of a keyed list's order, as Places and Some write it.
func OrderOf(path string) string { return path + "#order" }

// Places are where two definitions of a part differ: Touched's paths, and
// the lists in another order as OrderOf them.
func Places(typ, id string, a, b map[string]any) []string {
	paths, reordered := Touched(typ, id, a, b, nil)
	for _, p := range reordered {
		paths = append(paths, OrderOf(p))
	}
	return paths
}

// Some is from with what to changed, but for the places in leave, which
// stay as from has them (forge 97d-1): a release without the changes a
// tenant declined. A place is one Places gives, one that holds several of
// them, or one within something to adds, which is then added without it.
// left are the places that were left and the value each would have had.
func Some(typ, id string, from, to map[string]any, leave []string) (_ map[string]any, left map[string]any) {
	s := &some{keys: keysFor(typ), leave: leave, left: map[string]any{}}
	out, _ := s.walk(typ+":"+id, orMissing(from), orMissing(to)).(map[string]any)
	return out, s.left
}

type some struct {
	keys  keyOf
	leave []string
	left  map[string]any
}

// covered tells whether path is one to leave, or in one.
func (s *some) covered(path string) bool {
	return slices.ContainsFunc(s.leave, func(p string) bool { return Within(path, p) })
}

// holds tells whether something within path is to be left.
func (s *some) holds(path string) bool {
	return slices.ContainsFunc(s.leave, func(p string) bool { return p != path && Within(p, path) })
}

// Within tells whether a place is another, or in it.
func Within(path, in string) bool {
	rest, ok := strings.CutPrefix(path, in)
	return ok && (rest == "" || rest[0] == '.' || rest[0] == '[' || rest[0] == '#')
}

func (s *some) walk(path string, a, b any) any {
	switch {
	case eq(a, b), strings.HasSuffix(path, ".position"):
		return b
	case s.covered(path):
		if b == missing {
			s.left[path] = nil
		} else {
			s.left[path] = b
		}
		return a
	}
	am, aok := asMap(a)
	bm, bok := asMap(b)
	if a == missing && bok && s.holds(path) {
		am, aok = map[string]any{}, true
	}
	if aok && bok {
		out := map[string]any{}
		for _, k := range union(am, bm) {
			if v := s.walk(path+"."+k, get(am, k), get(bm, k)); v != missing {
				out[k] = v
			}
		}
		return out
	}
	al, aok := asList(a)
	bl, bok := asList(b)
	if a == missing || b == missing || empty(a) || empty(b) {
		aok, bok = aok || a == missing || a == nil, bok || b == missing || b == nil
	}
	key := s.keys(path)
	if !aok || !bok || len(al) == 0 && len(bl) == 0 || key == nil || !keyed(al, key) || !keyed(bl, key) {
		return b
	}
	return s.list(path, a, b, al, bl, key)
}

// list is to's list, in its order unless that is left, with the items it
// took away and that stay where from had them.
func (s *some) list(path string, a, b any, al, bl []any, key func(any) string) any {
	ak, bk := keysOf(al, key), keysOf(bl, key)
	ai, bi := index(al, key), index(bl, key)
	items := map[string]any{}
	for _, k := range slices.Concat(ak, without(bk, ai)) {
		var x, y any = missing, missing
		if i, ok := ai[k]; ok {
			x = al[i]
		}
		if i, ok := bi[k]; ok {
			y = bl[i]
		}
		if v := s.walk(fmt.Sprintf("%s[%s]", path, k), x, y); v != missing {
			items[k] = v
		}
	}
	if len(items) == 0 {
		if len(bl) == 0 {
			return b
		}
		return a
	}
	lead, other := bk, ak
	if in := among(bk, ak); s.covered(OrderOf(path)) && !slices.Equal(among(ak, bk), in) {
		lead, other = ak, bk
		s.left[OrderOf(path)] = in
	}
	out := make([]any, 0, len(items))
	for _, k := range woven(items, lead, other) {
		out = append(out, items[k])
	}
	return out
}

// woven are the items' keys in lead's order, each that only other has after
// the one it follows there.
func woven(items map[string]any, lead, other []string) []string {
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
