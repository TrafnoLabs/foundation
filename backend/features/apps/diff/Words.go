package diff

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Changes and conflicts in words, for someone who decides on an update of
// an app without ever having opened an editor (forge 97a-1): what a path
// names, never the path.

// singles are what one item of a definition's list is called.
var singles = map[string]string{
	"pages": "page", "nav": "menu entry", "editorKinds": "tab", "commands": "command", "queries": "query", "roles": "role",
	"triggers": "trigger", "connectors": "connector", "tools": "tool", "projectors": "projection", "ephemeral": "signal", "panels": "panel",
	"entities": "record type", "fields": "field", "indexes": "index", "nodes": "step", "variables": "variable", "variants": "variant",
	"slots": "slot", "events": "event", "state": "value", "props": "setting", "options": "option",
}

// plain are the names of fields people meet.
var plain = map[string]string{
	"access": "who may read and change its records", "helpText": "help text", "sx": "styling", "on": "what it does when used", "bind": "where its value comes from",
	"nav": "the menu", "home": "the page it opens at", "frame": "the frame around its pages", "requires": "the applications it needs", "reach": "who is offered it", "phone": "how a phone lays it out",
	"settings": "its settings", "template": "layout", "config": "configuration", "titleField": "the field that names a record", "graphs": "the blueprints it uses",
	"entities": "the record types it uses",
}

// PartName is what a part is called: its own name, else its id.
func PartName(typ, id string, states ...json.RawMessage) string {
	kind := map[string]string{"prefab": "Page part", "graph": "Blueprint", "entity": "Record type", "app": "Application"}[typ]
	if k, ok := declaredKind(typ); ok {
		kind = k.Name
	}
	for _, raw := range states {
		def := definition(typ, raw)
		for _, k := range []string{"title", "name"} {
			if s, ok := def[k].(string); ok && s != "" {
				return strings.TrimSpace(kind + " " + s)
			}
		}
	}
	return strings.TrimSpace(kind + " " + id)
}

// step is one piece of a path: a key, or an item of a list by its key.
type step struct {
	key  string
	item bool
}

// steps reads a path after its part: .fields.limit.name, .pages[/orders].title.
func steps(path string) []step {
	var out []step
	for path != "" {
		switch path[0] {
		case '.':
			path = path[1:]
			n := strings.IndexAny(path, ".[")
			if n < 0 {
				n = len(path)
			}
			out = append(out, step{key: path[:n]})
			path = path[n:]
		case '[':
			depth, n := 0, len(path)
			for i, r := range path {
				if r == '[' {
					depth++
				} else if r == ']' {
					if depth--; depth == 0 {
						n = i
						break
					}
				}
			}
			out = append(out, step{key: strings.TrimPrefix(path[:n], "["), item: true})
			path = path[min(n+1, len(path)):]
		default:
			return append(out, step{key: path})
		}
	}
	return out
}

func quote(s string) string { return "“" + s + "”" }

func named(key string) string {
	if n, ok := plain[key]; ok {
		return n
	}
	// maxWidth reads as max width
	var b strings.Builder
	for i, r := range key {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return strings.ToLower(b.String())
}

// Where is what a path of a part names, such as the text of “title”; ""
// for the part itself.
func Where(typ, id, path string) string {
	rest, ok := strings.CutPrefix(path, typ+":"+id)
	if !ok || rest == "" {
		return ""
	}
	var all []step
	if tree, ok := strings.CutPrefix(rest, ".tree."); ok && typ == "prefab" {
		// A template's node by its key path, whose last key is its name
		at, fields, _ := strings.Cut(tree, ".")
		all = append(all, step{key: "children"}, step{key: at[strings.LastIndex(at, "/")+1:], item: true})
		if fields != "" {
			all = append(all, steps("."+fields)...)
		}
	} else {
		all = steps(rest)
	}
	thing := ""
	var fields []string
	for i := 0; i < len(all); i++ {
		s := all[i]
		switch {
		case s.item:
			list := ""
			if i > 0 {
				list = all[i-1].key
			}
			if len(fields) > 0 {
				fields = fields[:len(fields)-1] // the list's own name
			}
			if typ == "prefab" && (list == "children" || thing == "" && list == "") {
				thing, fields = quote(s.key), nil // the innermost node is what it is about
				continue
			}
			what := "the "
			if one := singles[list]; one != "" {
				what += one + " "
			}
			if thing != "" {
				what = "in " + thing + ", " + what
			}
			thing, fields = what+quote(s.key), nil
		case (s.key == "fields" && typ == "entity" || s.key == "nodes" && typ == "graph") && i+1 < len(all) && !all[i+1].item:
			thing, fields = "the "+singles[s.key]+" "+quote(all[i+1].key), nil
			i++
		case s.key == "edges" && typ == "graph":
			if i+1 < len(all) {
				from, to, _ := strings.Cut(all[i+1].key, "->")
				from, _, _ = strings.Cut(from, ".")
				to, _, _ = strings.Cut(to, ".")
				thing = "the connection from " + quote(from) + " to " + quote(to)
				i++
			}
		case s.key == "template" || s.key == "tree" || s.key == "children":
			if i == len(all)-1 {
				fields = append(fields, s.key)
			}
		default:
			fields = append(fields, s.key)
		}
	}
	// props.text of a node is its text
	if len(fields) > 1 && fields[0] == "props" {
		fields = fields[1:]
	}
	if len(fields) == 0 {
		return thing
	}
	field := named(fields[len(fields)-1])
	if thing == "" {
		if len(fields) > 1 {
			return field + " in " + named(fields[0])
		}
		return field
	}
	return field + " of " + thing
}

// Value is a value as a person reads it.
func Value(v any) string {
	switch x := v.(type) {
	case nil:
		return "nothing"
	case bool:
		if x {
			return "yes"
		}
		return "no"
	case string:
		if x == "" {
			return "nothing"
		}
		return quote(cut(x))
	case float64, json.Number, int:
		return fmt.Sprint(x)
	case []any: // a list of words, such as the applications it needs
		var words []string
		for _, w := range x {
			if s, ok := w.(string); ok && s != "" {
				words = append(words, s)
			}
		}
		if len(words) == len(x) {
			if len(words) == 0 {
				return "nothing"
			}
			return cut(strings.Join(words, ", "))
		}
	case map[string]any:
		for _, k := range []string{"title", "name", "text", "label"} {
			if s, ok := x[k].(string); ok && s != "" {
				return quote(cut(s))
			}
		}
		if props, ok := x["props"].(map[string]any); ok {
			if s, ok := props["text"].(string); ok && s != "" {
				return quote(cut(s))
			}
		}
	}
	raw, _ := json.Marshal(v)
	return cut(string(raw))
}

// ValueBeside is v as a person reads it beside what it is compared with: a
// long text begins shortly before it differs, so that both do not read the
// same.
func ValueBeside(v, other any) string {
	s, ok := v.(string)
	o, both := other.(string)
	a, b := []rune(s), []rune(o)
	if !ok || !both || s == o || len(a) <= shown && len(b) <= shown {
		return Value(v)
	}
	at := 0
	for at < len(a) && at < len(b) && a[at] == b[at] {
		at++
	}
	if at < shown/2 || at == len(a) {
		return Value(v)
	}
	from := at - shown/4
	for from < at && a[from-1] != ' ' {
		from++
	}
	return quote("…" + cut(string(a[from:])))
}

const shown = 120 // the most of a text that is shown, in characters

func cut(s string) string {
	if r := []rune(s); len(r) > shown {
		return string(r[:shown]) + "…"
	}
	return s
}

// Say is one change of a part in words.
func Say(typ, id string, c Change) string {
	if k, ok := declaredKind(typ); ok && k.Say != nil {
		if s := k.Say(id, c); s != "" {
			return s
		}
	}
	where := Where(typ, id, c.Path)
	if where == "" {
		switch c.Kind {
		case Added:
			return "New"
		case Removed:
			return "Removed"
		}
		return "Changed"
	}
	if r := []rune(where); r[0] != '“' {
		where = strings.ToUpper(string(r[0])) + string(r[1:])
	}
	switch c.Kind {
	case Added:
		if c.After != nil && strings.Contains(where, " of ") {
			return where + ": " + Value(c.After)
		}
		return where + " added"
	case Removed:
		return where + " removed"
	case Moved:
		return where + " moved"
	}
	return fmt.Sprintf("%s: %s, was %s", where, ValueBeside(c.After, c.Before), ValueBeside(c.Before, c.After))
}
