package replay

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// pinned is an operation's arguments with what its command chose when it
// ran, read from the event it committed: the keys, ids and positions of
// what it made.
func pinned(e live.Event) json.RawMessage {
	args, data := object(e.Op.Args), object(e.Data)
	if args == nil {
		args = map[string]any{}
	}
	take := func(arg, from string) {
		if v, ok := data[from]; ok {
			args[arg] = v
		}
	}
	made := func(from string, fields ...string) {
		it, _ := data[from].(map[string]any)
		for _, f := range fields {
			if v, ok := it[f]; ok {
				args[f] = v
			}
		}
	}
	switch e.Op.Command {
	case "prefab.insertNode":
		take("node", "node")
	case "prefab.wrapNodes":
		take("wrapper", "wrapper")
	case "prefab.import":
		take("prefab", "prefab")
	case "bp.import":
		take("graph", "graph")
	case "entity.import":
		take("entity", "entity")
	case "bp.addNode":
		made("node", "id", "position", "config")
	case "bp.setConfig":
		take("config", "config")
	case "bp.addVariable":
		made("variable", "id")
	case "entity.addField":
		made("field", "id")
	case "entity.addIndex":
		made("index", "id")
	}
	return marshal(args)
}

// place is an argument that replaces a whole value of its part: which
// argument, where the value is, and what is there now.
type place struct {
	arg  []string
	path string
	now  any // diff.Missing for none
}

// whole are the arguments that hold a part's whole definition.
var whole = map[string]string{"prefab.import": "prefab", "bp.import": "graph", "entity.import": "entity", "app.setManifest": "manifest"}

// sections are the arguments that replace a value of the definition, by
// command: argument → its path in the definition.
var sections = map[string]map[string]string{
	"prefab.setInterface":   {"props": "props", "events": "events", "slots": "slots", "state": "state", "queries": "queries"},
	"prefab.setVariants":    {"variants": "variants"},
	"prefab.setPreview":     {"props": "preview.props"},
	"app.setNav":            {"nav": "nav"},
	"app.setPhone":          {"phone": "phone"},
	"app.setSettingsSchema": {"schema": "settings.schema", "defaults": "settings.defaults"},
	"app.setSeed":           {"seed": "seed"},
	"app.setInfo":           {"requires": "requires"},
	"entity.setAccess":      {"access": "access"},
	"bp.setInfo":            {"spec": "spec"},
}

// DeclareSections says which arguments of a command of a feature's own
// replace a value of its part's definition whole, argument → its path in
// the definition, so a change done again merges that value with what is
// there now instead of writing over it. Called from the feature's wiring,
// before anything is done again.
func DeclareSections(command string, args map[string]string) {
	sections[command] = args
}

// places are the values an operation's arguments replace whole, as def, the
// part's definition, has them now. Two versions of such a value are merged,
// so what one side added to it stays.
func places(op Op, args, def map[string]any) []place {
	if def == nil {
		return nil
	}
	root := op.Type + ":" + op.Target
	at := func(v any, path string) any {
		for _, k := range strings.Split(path, ".") {
			m, _ := v.(map[string]any)
			x, ok := m[k]
			if !ok {
				return diff.Missing
			}
			v = x
		}
		return v
	}
	var out []place
	if arg, ok := whole[op.Command]; ok {
		now := maps.Clone(def)
		if op.Command == "app.setManifest" {
			delete(now, "seed") // app.setSeed's
		}
		if given, ok := args[arg].(map[string]any); ok {
			delete(given, "version")
		}
		return []place{{arg: []string{arg}, path: root, now: now}}
	}
	for _, arg := range sorted(sections[op.Command]) {
		if _, ok := args[arg]; ok {
			path := sections[op.Command][arg]
			out = append(out, place{arg: []string{arg}, path: root + "." + path, now: at(def, path)})
		}
	}
	switch op.Command {
	case "bp.setConfig":
		id := text(args, "node")
		if n := item(def["nodes"], "id", id); n != nil && args["config"] != nil {
			out = append(out, place{arg: []string{"config"}, path: fmt.Sprintf("%s.nodes[%s].config", root, id), now: at(n, "config")})
		}
	case "entity.updateField":
		id := text(args, "field")
		if f := item(def["fields"], "id", id); f != nil {
			for _, k := range sorted(args) {
				if list(args[k]) != nil {
					out = append(out, place{arg: []string{k}, path: fmt.Sprintf("%s.fields[%s].%s", root, id, k), now: at(f, k)})
				}
			}
		}
	case "prefab.updateNode":
		n, path := node(def, text(args, "path"))
		if n == nil {
			break
		}
		props, _ := args["props"].(map[string]any)
		for _, k := range sorted(props) {
			switch props[k].(type) {
			case []any, map[string]any:
				now := diff.Missing
				if held, ok := n["props"].(map[string]any); ok {
					if v, ok := held[k]; ok {
						now = v
					}
				}
				out = append(out, place{arg: []string{"props", k}, path: fmt.Sprintf("%s.%s.props.%s", root, path, k), now: now})
			}
		}
	}
	return out
}

// note keeps on an operation what it was done against.
func note(op *Op, before map[string]any) {
	args := object(op.Args)
	for _, p := range places(*op, args, before) {
		if p.now == diff.Missing {
			continue
		}
		if op.Was == nil {
			op.Was = map[string]json.RawMessage{}
		}
		op.Was[strings.Join(p.arg, ".")] = marshal(p.now)
	}
	keys, i, ok := siblings(*op, args, before)
	if !ok {
		return
	}
	if i < 0 || i > len(keys) {
		i = len(keys)
	}
	op.Beside = &Beside{}
	if i > 0 {
		op.Beside.After = keys[i-1]
	}
	if i < len(keys) {
		op.Beside.Before = keys[i]
	}
}

// siblings are the keys of the list an operation puts something in at an
// index, without what it moves, and the index; ok is false for an operation
// that names none.
func siblings(op Op, args, def map[string]any) (keys []string, index int, ok bool) {
	at, given := args["index"].(float64)
	if !given || def == nil {
		return nil, 0, false
	}
	if name, isAdd := strings.CutPrefix(op.Command, "app.add"); isAdd && name != "" {
		l, found := manifests.ListOf(strings.ToLower(name[:1]) + name[1:])
		if !found {
			return nil, 0, false
		}
		for _, it := range list(def[l.Field]) {
			if s, isText := it.(string); isText {
				keys = append(keys, s)
			} else {
				m, _ := it.(map[string]any)
				keys = append(keys, text(m, l.Key))
			}
		}
		return keys, int(at), true
	}
	if op.Command != "prefab.insertNode" && op.Command != "prefab.moveNode" {
		return nil, 0, false
	}
	parent, _ := node(def, text(args, "parentPath"))
	if parent == nil {
		return nil, 0, false
	}
	in := list(parent["children"])
	if slot := text(args, "slot"); slot != "" {
		slots, _ := parent["slots"].(map[string]any)
		in = list(slots[slot])
	}
	moved, _ := node(def, text(args, "path"))
	for _, c := range in {
		n, _ := c.(map[string]any)
		if op.Command == "prefab.moveNode" && moved != nil && text(n, "key") == text(moved, "key") && text(args, "path") == text(args, "parentPath")+"/"+text(n, "key") {
			continue
		}
		keys = append(keys, text(n, "key"))
	}
	return keys, int(at), true
}

// index is where something that went beside b goes in keys: after what it
// followed, else before what it preceded, else where it was.
func (b Beside) index(keys []string, was int) int {
	if i := slices.Index(keys, b.After); b.After != "" && i >= 0 {
		return i + 1
	}
	if i := slices.Index(keys, b.Before); b.Before != "" && i >= 0 {
		return i
	}
	return min(max(was, 0), len(keys))
}

// node is a template's node at a key path, and its path as diff writes it.
func node(def map[string]any, path string) (map[string]any, string) {
	n, _ := def["template"].(map[string]any)
	keys := strings.Split(path, "/")
	if n == nil || text(n, "key") != keys[0] {
		return nil, ""
	}
	at := "template"
next:
	for _, k := range keys[1:] {
		if c := item(n["children"], "key", k); c != nil {
			n, at = c, fmt.Sprintf("%s.children[%s]", at, k)
			continue
		}
		slots, _ := n["slots"].(map[string]any)
		for _, s := range sorted(slots) {
			if c := item(slots[s], "key", k); c != nil {
				n, at = c, fmt.Sprintf("%s.slots.%s[%s]", at, s, k)
				continue next
			}
		}
		return nil, ""
	}
	return n, at
}

func item(l any, key, value string) map[string]any {
	i := slices.IndexFunc(list(l), func(it any) bool { m, _ := it.(map[string]any); return m != nil && text(m, key) == value })
	if i < 0 {
		return nil
	}
	return list(l)[i].(map[string]any)
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func text(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func sorted[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
