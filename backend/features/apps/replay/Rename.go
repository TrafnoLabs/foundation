package replay

import (
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

// Renamed is something a change made under another id than it had, since
// the newer version has used that id for something of its own.
type Renamed struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	From string `json:"from"`
	To   string `json:"to"`
}

var graphNode = regexp.MustCompile(`^n[0-9]+$`)

// chosen reports whether a node's key is one its command chooses: its
// type's name, or that and a number.
func chosen(key, typ string) bool {
	typ, _, _ = strings.Cut(typ, "@")
	base := typ[strings.LastIndex(typ, ".")+1:]
	n, ok := strings.CutPrefix(key, base+"_")
	_, err := strconv.Atoi(n)
	return key == base || ok && err == nil
}

// rename gives the nodes a change made new ids where the newer version, ours,
// holds others under the same: two people adding a button to one page both
// make the node button. Only ids a command chose are renamed; one a person or
// a model gave is taken as meaning the same thing on both sides.
func rename(ops []Op, p *Part, ours map[string]any) []Renamed {
	if p.Type != "prefab" && p.Type != "graph" || ours == nil {
		return nil
	}
	base, end := object(p.Base), object(p.End)
	if base == nil || end == nil {
		return nil
	}
	for _, op := range ops {
		if _, ok := whole[op.Command]; ok && op.part() == p.Key() && !op.adopts {
			return nil // it names every id itself
		}
	}
	had, has, held := nodes(p.Type, base), nodes(p.Type, end), nodes(p.Type, ours)
	taken := map[string]bool{}
	for _, m := range []map[string]map[string]any{had, has, held} {
		for k := range m {
			taken[k] = true
		}
	}
	made := map[string]string{} // id → its type
	for _, op := range ops {
		if op.part() != p.Key() {
			continue
		}
		args := object(op.Args)
		switch op.Command {
		case "prefab.insertNode", "prefab.wrapNodes":
			arg := map[string]string{"prefab.insertNode": "node", "prefab.wrapNodes": "wrapper"}[op.Command]
			walk(args[arg], func(n map[string]any) { made[text(n, "key")] = text(n, "type") })
		case "bp.addNode":
			made[text(args, "id")] = text(args, "type")
		case "bp.paste":
			for _, it := range list(args["nodes"]) {
				n, _ := it.(map[string]any)
				made[text(n, "id")] = text(n, "type")
			}
		}
	}
	names := map[string]string{}
	var out []Renamed
	for _, id := range sorted(made) {
		n, clash := held[id]
		if _, was := had[id]; was || !clash {
			continue
		}
		if e, ok := has[id]; ok && same(e, n) {
			continue // both made the same
		}
		var next string
		if p.Type == "graph" {
			if !graphNode.MatchString(id) {
				continue
			}
			for i := 1; next == "" || taken[next]; i++ {
				next = "n" + strconv.Itoa(i)
			}
		} else {
			if !chosen(id, made[id]) {
				continue
			}
			stem := id
			if i := strings.LastIndex(id, "_"); i > 0 {
				if _, err := strconv.Atoi(id[i+1:]); err == nil {
					stem = id[:i]
				}
			}
			for i := 2; next == "" || taken[next]; i++ {
				next = fmt.Sprintf("%s_%d", stem, i)
			}
		}
		taken[next] = true
		names[id] = next
		out = append(out, Renamed{Type: p.Type, ID: p.ID, From: id, To: next})
	}
	if len(names) == 0 {
		return nil
	}
	p.End = marshal(renamed(p.Type, end, names))
	for i := range ops {
		if ops[i].part() == p.Key() {
			ops[i] = renamedOp(ops[i], names)
		}
	}
	return out
}

// same reports whether two nodes are alike, wherever a graph's are drawn.
func same(a, b map[string]any) bool {
	strip := func(m map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range m {
			if k != "position" {
				out[k] = v
			}
		}
		return out
	}
	return reflect.DeepEqual(strip(a), strip(b))
}

// nodes are a definition's nodes by key or id.
func nodes(typ string, def map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	if typ == "prefab" {
		walk(def["template"], func(n map[string]any) { out[text(n, "key")] = n })
		return out
	}
	for _, it := range list(def["nodes"]) {
		n, _ := it.(map[string]any)
		out[text(n, "id")] = n
	}
	return out
}

// walk visits a template node and those under it.
func walk(v any, fn func(n map[string]any)) {
	n, ok := v.(map[string]any)
	if !ok {
		return
	}
	fn(n)
	for _, c := range list(n["children"]) {
		walk(c, fn)
	}
	slots, _ := n["slots"].(map[string]any)
	for _, s := range sorted(slots) {
		for _, c := range list(slots[s]) {
			walk(c, fn)
		}
	}
}

func to(names map[string]string, id string) string {
	if n, ok := names[id]; ok {
		return n
	}
	return id
}

// renamed is a definition with its nodes renamed; def is changed.
func renamed(typ string, def map[string]any, names map[string]string) map[string]any {
	if typ == "prefab" {
		walk(def["template"], func(n map[string]any) { n["key"] = to(names, text(n, "key")) })
		return def
	}
	graphRefs(def, names)
	return def
}

// graphRefs renames the nodes in lists of nodes and edges.
func graphRefs(m map[string]any, names map[string]string) {
	for i, it := range list(m["nodes"]) {
		switch n := it.(type) {
		case string:
			list(m["nodes"])[i] = to(names, n)
		case map[string]any:
			n["id"] = to(names, text(n, "id"))
		}
	}
	for _, it := range list(m["edges"]) {
		e, _ := it.(map[string]any)
		edgeRefs(e, names)
	}
}

func edgeRefs(e map[string]any, names map[string]string) {
	for _, end := range []string{"from", "to"} {
		if pin, ok := e[end].(map[string]any); ok {
			pin["node"] = to(names, text(pin, "node"))
		}
	}
}

func renamedOp(op Op, names map[string]string) Op {
	args := object(op.Args)
	path := func(p string) string {
		keys := strings.Split(p, "/")
		for i := range keys {
			keys[i] = to(names, keys[i])
		}
		return strings.Join(keys, "/")
	}
	if op.Type == "prefab" {
		for _, k := range []string{"path", "parentPath", "key"} {
			if s, ok := args[k].(string); ok {
				args[k] = path(s)
			}
		}
		for i, p := range list(args["paths"]) {
			s, _ := p.(string)
			list(args["paths"])[i] = path(s)
		}
		for _, k := range []string{"node", "wrapper"} {
			walk(args[k], func(n map[string]any) { n["key"] = to(names, text(n, "key")) })
		}
	} else {
		switch op.Command {
		case "bp.addNode":
			args["id"] = to(names, text(args, "id"))
		case "bp.setConfig":
			args["node"] = to(names, text(args, "node"))
		case "bp.moveNodes":
			for _, it := range list(args["moves"]) {
				if m, ok := it.(map[string]any); ok {
					m["node"] = to(names, text(m, "node"))
				}
			}
		case "bp.connect", "bp.disconnect":
			edgeRefs(args, names)
		case "bp.remove", "bp.paste":
			graphRefs(args, names)
		}
	}
	op.Args = marshal(args)
	paths := make([]string, len(op.Paths))
	for i, p := range op.Paths {
		for _, from := range sorted(names) {
			p = strings.ReplaceAll(p, "["+from+"]", "["+names[from]+"]")
		}
		paths[i] = p
	}
	op.Paths = paths
	if op.Beside != nil {
		op.Beside = &Beside{After: to(names, op.Beside.After), Before: to(names, op.Beside.Before)}
	}
	return op
}
