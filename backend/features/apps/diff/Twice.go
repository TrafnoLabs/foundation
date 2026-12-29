package diff

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Two sides that never touched one place may still say the same thing: the
// tenant puts "You are all caught up" in a line of its own, the update puts it
// in a new block, and the merged page says it twice (part 97h-1). A sentence
// that only ours says at one place and only theirs at another is a conflict at
// ours' place, settled as any: ours keeps both, theirs takes ours away.

// wordy are the props of a node that hold words a person reads.
var wordy = []string{"text", "title", "subtitle", "label", "heading"}

// twiceWords is how many words a sentence has at least to count: "Save" or
// "Due date" may well stand in two places.
const twiceWords = 3

// saying is one text of a prefab's tree.
type saying struct {
	node, prop string // the node's path, and which prop of it
	text       string
	set        func(v any) // gives the prop, or takes it away
	drop       func()      // takes the node away; nil for the root
}

func (s saying) path() string { return s.node + ".props." + s.prop }

// sentences are a text's, as they are compared.
func sentences(text string) []string {
	if strings.HasPrefix(text, "=") {
		return nil
	}
	var out []string
	for _, s := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(".!?\n;:", r) }) {
		if words := strings.Fields(strings.ToLower(s)); len(words) >= twiceWords {
			out = append(out, strings.Join(words, " "))
		}
	}
	return out
}

// sayings are the texts under a node, or a list of them, at path.
func sayings(path string, v any, keys keyOf, drop func()) []saying {
	n, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	var out []saying
	if props, ok := n["props"].(map[string]any); ok {
		for _, p := range wordy {
			if text, ok := props[p].(string); ok && text != "" {
				out = append(out, saying{node: path, prop: p, text: text, drop: drop, set: func(v any) {
					if v == missing {
						delete(props, p)
						return
					}
					props[p] = v
				}})
			}
		}
	}
	list := func(at string, in map[string]any, k string) {
		l, _ := in[k].([]any)
		key := keys(at)
		if key == nil || !keyed(l, key) {
			return
		}
		for _, c := range l {
			id := key(c)
			out = append(out, sayings(fmt.Sprintf("%s[%s]", at, id), c, keys, func() {
				now, _ := in[k].([]any)
				in[k] = slices.DeleteFunc(slices.Clone(now), func(x any) bool { return key(x) == id })
			})...)
		}
	}
	list(path+".children", n, "children")
	if slots, ok := n["slots"].(map[string]any); ok {
		for _, s := range union(slots, nil) {
			list(path+".slots."+s, slots, s)
		}
	}
	return out
}

// apart reports whether two places are never shown together: one in the then
// and one in the else of the same when.
func apart(a, b string) bool {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	cut := strings.LastIndexAny(a[:i], ".[") + 1
	side := func(s string) string { s, _, _ = strings.Cut(s[cut:], "["); return s }
	x, y := side(a), side(b)
	return strings.HasSuffix(a[:cut], ".slots.") && (x == "then" && y == "else" || x == "else" && y == "then")
}

// copied is v with maps and lists of its own.
func copied(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, v := range x {
			out[k] = copied(v)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = copied(v)
		}
		return out
	}
	return v
}

// twice is a merged prefab with what both sides came to say in it settled as
// resolved.
func (m *merger) twice(path string, o, t, merged any) any {
	merged = copied(merged) // it shares what it is made of with both sides
	root := func(v any) any {
		def, _ := v.(map[string]any)
		return def["template"]
	}
	at := path + ".template"
	index := func(v any) (nodes map[string]bool, says map[string]saying) {
		nodes, says = map[string]bool{}, map[string]saying{}
		for _, s := range sayings(at, root(v), m.keys, nil) {
			nodes[s.node] = true
			says[s.path()] = s
		}
		return
	}
	_, ours := index(o)
	nodes, theirs := index(t)
	holds := func(says map[string]saying, s saying, sentence string) bool {
		x, ok := says[s.path()]
		return ok && slices.Contains(sentences(x.text), sentence)
	}
	anywhere := func(says map[string]saying, sentence string) int {
		n := 0
		for _, s := range says {
			if slices.Contains(sentences(s.text), sentence) {
				n++
			}
		}
		return n
	}
	all := sayings(at, root(merged), m.keys, nil)
	for _, a := range all {
		for _, sentence := range sentences(a.text) {
			// Said here by ours alone, and only once
			if !holds(ours, a, sentence) || holds(theirs, a, sentence) || anywhere(ours, sentence) != 1 {
				continue
			}
			i := slices.IndexFunc(all, func(b saying) bool {
				return b.path() != a.path() && holds(theirs, b, sentence) && !holds(ours, b, sentence) && !apart(a.node, b.node)
			})
			if i < 0 {
				continue
			}
			where, was := a.path(), any(missing)
			if x, ok := theirs[where]; ok {
				was = x.text
			} else if !nodes[a.node] && a.drop != nil {
				where = a.node // a node of ours: all of it goes
			}
			if slices.ContainsFunc(m.conflicts, func(c Conflict) bool { return c.Path == where }) || slices.ContainsFunc(m.settled, func(c Settled) bool { return c.Path == where }) {
				break // asked about already
			}
			before := len(m.conflicts)
			took := m.conflict(where, was, a.text, was)
			if len(m.conflicts) > before {
				m.conflicts[before].Twice = all[i].node
			}
			switch {
			case took == missing && where == a.node:
				a.drop()
			case took != any(a.text):
				a.set(took)
			}
			break
		}
	}
	return merged
}

// SaidTwice is a sentence a template says at two places that are shown
// together.
type SaidTwice struct {
	Text  string
	Nodes [2]string // the nodes' paths in the template, each other's twin
}

// Repeats are the sentences a prefab's template says twice, which a page
// somebody changed for one sentence must not come to do.
func Repeats(template any) []SaidTwice {
	raw, err := json.Marshal(template)
	if err != nil {
		return nil
	}
	var tree any
	if json.Unmarshal(raw, &tree) != nil {
		return nil
	}
	var out []SaidTwice
	first := map[string][]string{}
	for _, s := range sayings(".template", tree, prefabKeys, nil) {
		for _, sentence := range sentences(s.text) {
			i := slices.IndexFunc(first[sentence], func(at string) bool { return !apart(at, s.node) })
			if i >= 0 {
				out = append(out, SaidTwice{Text: sentence, Nodes: [2]string{first[sentence][i], s.node}})
			}
			first[sentence] = append(first[sentence], s.node)
		}
	}
	return out
}
