package ops

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// Item is one thing an op changes (forge 06b question 1): a prefab node by
// key path (its subtree with it), an entity field or index by id, a
// manifest list item by key, a graph node, edge or variable by id, or a
// scalar field by name. Kind "" is the whole target: an op that makes,
// replaces, deletes or restores it.
type Item struct {
	Target string `json:"target"` // <targetType>:<id>
	Kind   string `json:"kind,omitempty"`
	Key    string `json:"key,omitempty"`
}

func (i Item) String() string {
	if i.Kind == "" {
		return i.Target
	}
	return i.Target + " " + i.Kind + " " + i.Key
}

// Overlaps reports whether two items are the same thing, or one holds the
// other: the whole target holds every item, and a node its subtree.
func (i Item) Overlaps(o Item) bool {
	if i.Target != o.Target {
		return false
	}
	if i.Kind == "" || o.Kind == "" {
		return true
	}
	if i.Kind != o.Kind {
		return false
	}
	if i.Key == o.Key {
		return true
	}
	if i.Kind == "land" {
		return landMeets(i.Key, o.Key)
	}
	return i.Kind == "node" && (strings.HasPrefix(i.Key, o.Key+"/") || strings.HasPrefix(o.Key, i.Key+"/"))
}

// allLand is the land under an area as a whole: its water and every corner.
const allLand = "all"

// landMeets says whether two changes to the land under an area touch: each is
// all of it, its water, or the corners in a rectangle ("2,1 to 5,4").
func landMeets(a, b string) bool {
	if a == allLand || b == allLand {
		return true
	}
	var p, q [4]int
	if n, _ := fmt.Sscanf(a, landBox, &p[0], &p[1], &p[2], &p[3]); n != 4 {
		return false
	}
	if n, _ := fmt.Sscanf(b, landBox, &q[0], &q[1], &q[2], &q[3]); n != 4 {
		return false
	}
	return p[0] <= q[2] && q[0] <= p[2] && p[1] <= q[3] && q[1] <= p[3]
}

const landBox = "%d,%d to %d,%d"

// landItems are what a change to land touches: a stroke says it only in its
// inverse, which names the corners it moved.
func landItems(name string, raw json.RawMessage, add func(kind, key string)) {
	var in struct {
		Land    json.RawMessage `json:"land"`
		Corners [][3]int        `json:"corners"`
		Water   *int            `json:"water"`
		Dry     bool            `json:"dry"`
		Flat    bool            `json:"flat"`
	}
	_ = json.Unmarshal(raw, &in)
	if name == "beginLand" || len(in.Land) > 0 || in.Flat {
		add("land", allLand)
		return
	}
	if in.Water != nil || in.Dry {
		add("land", "water")
	}
	if len(in.Corners) > 0 {
		box := [4]int{in.Corners[0][0], in.Corners[0][1], in.Corners[0][0], in.Corners[0][1]}
		for _, c := range in.Corners {
			box = [4]int{min(box[0], c[0]), min(box[1], c[1]), max(box[2], c[0]), max(box[3], c[1])}
		}
		add("land", fmt.Sprintf(landBox, box[0], box[1], box[2], box[3]))
	}
}

// Items are what an entry changes, read from its arguments and from its
// inverse's (which name what it made: the key a node got, a new field's id).
func Items(e Entry) []Item {
	target := e.TargetType + ":" + e.Target
	var out []Item
	add := func(kind, key string) {
		it := Item{Target: target, Kind: kind, Key: key}
		if (kind == "" || key != "") && !slices.Contains(out, it) {
			out = append(out, it)
		}
	}
	itemsOf(e.Command, e.Args, add)
	for _, inv := range e.Inverse {
		if inv.Target == e.Target {
			itemsOf(inv.Command, inv.Args, add)
		}
	}
	// A game's part is also something in its game, so making or deleting
	// the game overlaps it (forge 393c-1); its key is the op's own, so two
	// ops on parts meet only in the parts themselves
	if e.TargetType == "gamePart" {
		game, _, _ := strings.Cut(e.Target, "_")
		out = append(out, Item{Target: "game:" + game, Kind: "part", Key: fmt.Sprintf("%s@%d", e.Target, e.Seq)})
	}
	// Laying out a game's areas makes areas and links doors of others: what
	// it changed are those, as its inverse names them (forge 393c-2)
	if e.Command == "game.layOutAreas" {
		for _, inv := range e.Inverse {
			itemsOf(inv.Command, inv.Args, func(kind, key string) {
				out = append(out, Item{Target: "gameArea:" + inv.Target, Kind: kind, Key: key})
			})
		}
	}
	// Changing a game's files, or bringing some back, changes the parts its inverse names, and the
	// areas laid out anew (forge 393c-3)
	if e.Command == "game.putFiles" || e.Command == "game.bringBack" {
		for _, inv := range e.Inverse {
			if inv.Command != "game.putFiles" { // an area's
				out = append(out, Item{Target: "gameArea:" + inv.Target})
				continue
			}
			var a struct {
				Files map[string]json.RawMessage `json:"files"`
			}
			_ = json.Unmarshal(inv.Args, &a)
			for path := range a.Files {
				if k, id, ok := story.PartOf(path); ok {
					out = append(out, Item{Target: "gamePart:" + game.PartID(e.Target, k.ID, id)})
				} else {
					out = append(out, Item{Target: target, Kind: "field", Key: "title"}, Item{Target: target, Kind: "field", Key: "description"})
				}
			}
		}
		out = append(out, Item{Target: target, Kind: "part", Key: fmt.Sprintf("files@%d", e.Seq)})
	}
	return out
}

// leaves are the paths of what a merge patch sets.
func leaves(path string, patch map[string]any, add func(path string)) {
	for k, v := range patch {
		at := strings.TrimPrefix(path+"/"+k, "/")
		if m, ok := v.(map[string]any); ok && len(m) > 0 {
			leaves(at, m, add)
		} else {
			add(at)
		}
	}
}

// whole are the commands that make, replace, delete or restore a target.
var whole = []string{"create", "import", "delete", "restore", "setManifest"}

func itemsOf(command string, raw json.RawMessage, add func(kind, key string)) {
	family, name, _ := strings.Cut(command, ".")
	if slices.Contains(whole, name) {
		add("", "")
		return
	}
	var a map[string]any
	_ = json.Unmarshal(raw, &a)
	str := func(k string) string { s, _ := a[k].(string); return s }
	strs := func(k string) []string {
		var out []string
		list, _ := a[k].([]any)
		for _, v := range list {
			switch v := v.(type) {
			case string:
				out = append(out, v)
			case map[string]any:
				if id, ok := v["id"].(string); ok {
					out = append(out, id)
				}
			}
		}
		return out
	}
	fields := func(kind string) {
		for k := range a {
			add(kind, k)
		}
	}
	switch family {
	case "game": // game worlds (forge 360 V1) and areas (375 S1): made, deleted and restored whole, changed per field or piece
		switch name {
		case "createWorld", "deleteWorld", "restoreWorld", "createArea", "deleteArea", "restoreArea", "layArea", "layPlace":
			add("", "")
		case "placePiece", "movePiece", "removePiece": // areas (forge 375 S1): per placed piece
			add("piece", str("id"))
		case "linkDoor": // doors (forge 375 S3): a piece's link
			add("piece", str("id"))
			add("thing", str("id")) // or that of one of the game's models (forge 394g-4)
		case "placeThing", "moveThing", "removeThing":
			add("thing", str("id"))
		case "placeNpc", "moveNpc", "removeNpc": // people (forge 375 S3): per person
			add("npc", str("id"))
		case "setAir": // its light and weather (forge 394g-5): one value
			add("air", "air")
		case "shapeLand", "setLand", "beginLand": // the land under it (forge 394g-2)
			landItems(name, raw, add)
		case "setArea":
			for _, k := range []string{"name", "width", "depth", "game", "part"} {
				if _, ok := a[k]; ok {
					add("field", k)
				}
			}
		case "set": // a game's title and description (forge 393c-1)
			fields("field")
		case "putPart", "removePart": // a game's part, whole
			add("", "")
		case "changePart": // per field of it, however deep: two nodes of one dialogue are two things
			set, _ := a["set"].(map[string]any)
			leaves("", set, func(path string) { add("node", path) })
		default:
			if g, ok := a["generator"].(map[string]any); ok {
				for k := range g {
					add("field", "generator."+k)
				}
			}
			if _, ok := a["name"]; ok {
				add("field", "name")
			}
		}
	case "prefab":
		switch name {
		case "setInfo":
			fields("info")
		case "setInterface":
			fields("interface")
		case "attachGraph", "detachGraph":
			add("graph", str("name"))
		case "setPreview":
			add("preview", "props")
		case "setVariants":
			add("variants", "variants")
		case "insertNode":
			if n, ok := a["node"].(map[string]any); ok {
				key, _ := n["key"].(string)
				add("node", strings.TrimPrefix(str("parentPath")+"/"+key, "/"))
			}
		default:
			add("node", str("path"))
			for _, p := range strs("paths") {
				add("node", p)
			}
		}
	case "bp":
		switch name {
		case "setInfo":
			fields("info")
		case "addVariable", "removeVariable":
			add("variable", str("id"))
		case "addNode", "setConfig":
			add("node", str("id"))
			add("node", str("node"))
		case "moveNodes":
			list, _ := a["moves"].([]any)
			for _, m := range list {
				if m, ok := m.(map[string]any); ok {
					node, _ := m["node"].(string)
					add("node", node)
				}
			}
		case "connect", "disconnect":
			add("edge", edgeKey(a["from"], a["to"]))
		case "remove", "paste":
			for _, id := range strs("nodes") {
				add("node", id)
			}
			list, _ := a["edges"].([]any)
			for _, x := range list {
				if x, ok := x.(map[string]any); ok {
					add("edge", edgeKey(x["from"], x["to"]))
				}
			}
		}
	case "entity":
		switch name {
		case "setInfo":
			fields("info")
		case "setAccess":
			add("access", "access")
		case "addField":
			add("field", str("id"))
		case "addIndex":
			add("index", str("id"))
		default:
			add("field", str("field"))
			add("index", str("index"))
		}
	case "app":
		switch {
		case name == "setInfo":
			fields("info")
		case name == "setNav":
			add("nav", "nav")
		case name == "setPhone":
			add("phone", "phone")
		case name == "setSettingsSchema":
			add("settings", "settings")
		case name == "setSeed":
			add("seed", "seed")
		case strings.HasSuffix(name, "Entity"):
			add("entity", str("entity"))
		default:
			for _, verb := range []string{"add", "update", "remove"} {
				item, ok := strings.CutPrefix(name, verb)
				if !ok || item == "" {
					continue
				}
				item = strings.ToLower(item[:1]) + item[1:]
				l, ok := manifests.ListOf(item)
				if !ok {
					continue
				}
				arg := l.Key
				if arg == "" {
					arg = l.Arg
				}
				add(item, str(arg))
				add(item, str("rename"))
			}
		}
	case "guide": // guides (forge 170k-6): the info by field, everything else by step
		switch name {
		case "setInfo":
			fields("field")
		case "addStep":
			if st, ok := a["step"].(map[string]any); ok {
				id, _ := st["id"].(string)
				add("step", id)
			}
		case "updateStep", "moveStep", "removeStep":
			add("step", str("id"))
		default:
			add("step", str("step"))
		}
	case "theme": // themes people make (forge 82g-1): per token
		switch name {
		case "set":
			tokens, _ := a["tokens"].(map[string]any)
			for k := range tokens {
				add("token", k)
			}
		case "duplicate":
			add("", "")
		default:
			fields("field")
		}
	case "ui":
		if n, ok := a["node"].(map[string]any); ok {
			key, _ := n["key"].(string)
			add("node", key)
		}
		add("node", str("key"))
	}
}

func edgeKey(from, to any) string {
	pin := func(v any) string {
		m, _ := v.(map[string]any)
		return fmt.Sprintf("%v:%v", m["node"], m["pin"])
	}
	return pin(from) + ">" + pin(to)
}
