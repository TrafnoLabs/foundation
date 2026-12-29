package diff

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func parse(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func want(t *testing.T, got []Change, expect ...Change) {
	t.Helper()
	if len(got) != len(expect) {
		t.Fatalf("got %d changes, want %d: %+v", len(got), len(expect), got)
	}
	for i, e := range expect {
		if got[i].Path != e.Path || got[i].Kind != e.Kind {
			t.Errorf("change %d: got %s %s, want %s %s", i, got[i].Kind, got[i].Path, e.Kind, e.Path)
		}
	}
}

// A field renamed keeps its id, so it is changed, not removed and added.
func TestEntityFieldRenamed(t *testing.T) {
	a := parse(t, `{"id":"refund","name":"Refund","fields":{"limit":{"id":"limit","name":"Limit","type":"number"}}}`)
	b := parse(t, `{"id":"refund","name":"Refund","fields":{"limit":{"id":"limit","name":"Cap","type":"number"},"note":{"id":"note","name":"Note","type":"text"}}}`)
	got := Definitions("entity", "refund", a, b)
	want(t, got,
		Change{Path: "entity:refund.fields.limit.name", Kind: Changed},
		Change{Path: "entity:refund.fields.note", Kind: Added})
	if got[0].Before != "Limit" || got[0].After != "Cap" {
		t.Errorf("rename: %v -> %v", got[0].Before, got[0].After)
	}
}

// A graph node only repositioned is moved; edges are known by their ends.
func TestGraphNodeMoved(t *testing.T) {
	a := parse(t, `{"id":"g","nodes":[{"id":"n1","type":"event","position":{"x":0,"y":0}},{"id":"n2","type":"math","position":{"x":100,"y":0}}],
		"edges":[{"from":{"node":"n1","pin":"exec"},"to":{"node":"n2","pin":"exec"}}]}`)
	b := parse(t, `{"id":"g","nodes":[{"id":"n1","type":"event","position":{"x":0,"y":50}},{"id":"n2","type":"math","position":{"x":100,"y":0},"config":{"op":"add"}},{"id":"n3","type":"return","position":{"x":200,"y":0}}],
		"edges":[{"from":{"node":"n2","pin":"exec"},"to":{"node":"n3","pin":"exec"}}]}`)
	want(t, Definitions("graph", "g", a, b),
		Change{Path: "graph:g.nodes.n1", Kind: Moved},
		Change{Path: "graph:g.nodes.n2.config", Kind: Added},
		Change{Path: "graph:g.nodes.n3", Kind: Added},
		Change{Path: "graph:g.edges[n1.exec->n2.exec]", Kind: Removed},
		Change{Path: "graph:g.edges[n2.exec->n3.exec]", Kind: Added})
}

// A subtree moved under another parent is one move; a sibling inserted
// moves nothing; a node removed with its parent is one removal.
func TestPrefabSubtreeMoved(t *testing.T) {
	a := parse(t, `{"id":"row","name":"Row","template":{"key":"root","type":"mui.stack","children":[
		{"key":"title","type":"mui.typography"},
		{"key":"actions","type":"mui.stack","children":[{"key":"edit","type":"mui.button"},{"key":"del","type":"mui.button"}]},
		{"key":"footer","type":"mui.box","children":[{"key":"hint","type":"mui.typography"}]}]}}`)
	b := parse(t, `{"id":"row","name":"Row","template":{"key":"root","type":"mui.stack","children":[
		{"key":"badge","type":"mui.chip"},
		{"key":"title","type":"mui.typography","props":{"variant":"h6"}},
		{"key":"side","type":"mui.box","children":[
			{"key":"actions","type":"mui.stack","children":[{"key":"edit","type":"mui.button"},{"key":"del","type":"mui.button"}]}]}]}}`)
	want(t, Definitions("prefab", "row", a, b),
		Change{Path: "prefab:row.tree.root/footer", Kind: Removed},
		Change{Path: "prefab:row.tree.root/badge", Kind: Added},
		Change{Path: "prefab:row.tree.root/side", Kind: Added},
		Change{Path: "prefab:row.tree.root/side/actions", Kind: Moved},
		Change{Path: "prefab:row.tree.root/title.props", Kind: Added})
}

// A manifest's keyed lists are diffed by key.
func TestManifestPages(t *testing.T) {
	a := parse(t, `{"id":"shop","name":"Shop","pages":[{"route":"/orders","prefab":"orders","title":"Orders"},{"route":"/old","prefab":"old"}]}`)
	b := parse(t, `{"id":"shop","name":"Shop","pages":[{"route":"/orders","prefab":"orders","title":"All orders"},{"route":"/new","prefab":"new"}]}`)
	want(t, Definitions("app", "shop", a, b),
		Change{Path: "app:shop.pages[/old]", Kind: Removed},
		Change{Path: "app:shop.pages[/orders].title", Kind: Changed},
		Change{Path: "app:shop.pages[/new]", Kind: Added})
}

// A part made or removed (the branch tombstone) is one change.
func TestPartAddedRemoved(t *testing.T) {
	draft := json.RawMessage(`{"prefab":{"id":"x","name":"X"},"rev":3}`)
	want(t, Part("prefab", "x", nil, draft), Change{Path: "prefab:x", Kind: Added})
	want(t, Part("prefab", "x", draft, json.RawMessage(`{"$removed":true}`)), Change{Path: "prefab:x", Kind: Removed})
	want(t, Part("prefab", "x", draft, draft))
}

// Names, titles and descriptions alone are trivial; anything else is not.
func TestTrivial(t *testing.T) {
	a := parse(t, `{"id":"row","name":"Row","description":"A row","template":{"key":"root","type":"mui.box"}}`)
	b := parse(t, `{"id":"row","name":"Order row","description":"One order","template":{"key":"root","type":"mui.box"}}`)
	if !Trivial(Definitions("prefab", "row", a, b)) {
		t.Error("a renamed prefab is not trivial")
	}
	c := parse(t, `{"id":"row","name":"Row","template":{"key":"root","type":"mui.stack"}}`)
	if Trivial(Definitions("prefab", "row", a, c)) {
		t.Error("a changed component is trivial")
	}
}

func obj(t *testing.T, s string) map[string]any {
	t.Helper()
	m, _ := parse(t, s).(map[string]any)
	return m
}

// Two prefab subtrees changed apart merge; the same prop set twice
// conflicts until resolved.
func TestMergePrefab(t *testing.T) {
	base := obj(t, `{"id":"row","template":{"key":"root","type":"mui.stack","children":[{"key":"title","type":"mui.typography"},{"key":"actions","type":"mui.stack","children":[{"key":"edit","type":"mui.button"}]}]}}`)
	ours := obj(t, `{"id":"row","template":{"key":"root","type":"mui.stack","children":[{"key":"title","type":"mui.typography","props":{"variant":"h6"}},{"key":"actions","type":"mui.stack","children":[{"key":"edit","type":"mui.button"}]}]}}`)
	theirs := obj(t, `{"id":"row","template":{"key":"root","type":"mui.stack","children":[{"key":"title","type":"mui.typography"},{"key":"actions","type":"mui.stack","children":[{"key":"edit","type":"mui.button"},{"key":"del","type":"mui.button"}]}]}}`)
	merged, conflicts := Merge3("prefab", "row", base, ours, theirs, nil)
	if len(conflicts) != 0 {
		t.Fatalf("conflicts: %+v", conflicts)
	}
	want(t, Definitions("prefab", "row", ours, merged), Change{Path: "prefab:row.tree.root/actions/del", Kind: Added})

	theirs2 := obj(t, `{"id":"row","template":{"key":"root","type":"mui.stack","children":[{"key":"title","type":"mui.typography","props":{"variant":"h4"}},{"key":"actions","type":"mui.stack","children":[{"key":"edit","type":"mui.button"}]}]}}`)
	_, conflicts = Merge3("prefab", "row", base, ours, theirs2, nil)
	if len(conflicts) != 1 || conflicts[0].Path != "prefab:row.template.children[title].props.variant" {
		t.Fatalf("conflicts: %+v", conflicts)
	}
	merged, conflicts = Merge3("prefab", "row", base, ours, theirs2, map[string]Resolution{conflicts[0].Path: {Take: "theirs"}})
	if len(conflicts) != 0 || len(Definitions("prefab", "row", theirs2, merged)) != 0 {
		t.Fatalf("resolved: %+v %+v", conflicts, Definitions("prefab", "row", theirs2, merged))
	}
}

// A field's type set two ways conflicts; a field renamed on one side and
// used in a new row rule on the other merges (ids never change).
func TestMergeEntity(t *testing.T) {
	base := obj(t, `{"id":"order","fields":{"limit":{"id":"limit","name":"Limit","type":"number"}}}`)
	ours := obj(t, `{"id":"order","fields":{"limit":{"id":"limit","name":"Limit","type":"decimal"}}}`)
	theirs := obj(t, `{"id":"order","fields":{"limit":{"id":"limit","name":"Limit","type":"text"}}}`)
	if _, c := Merge3("entity", "order", base, ours, theirs, nil); len(c) != 1 || c[0].Path != "entity:order.fields.limit.type" {
		t.Fatalf("type conflict: %+v", c)
	}
	ours = obj(t, `{"id":"order","fields":{"limit":{"id":"limit","name":"Cap","type":"number"}}}`)
	theirs = obj(t, `{"id":"order","fields":{"limit":{"id":"limit","name":"Limit","type":"number"}},"access":{"read":"record.limit < 100"}}`)
	merged, c := Merge3("entity", "order", base, ours, theirs, nil)
	fields := merged["fields"].(map[string]any)["limit"].(map[string]any)
	if len(c) != 0 || fields["name"] != "Cap" || merged["access"] == nil {
		t.Fatalf("rename and rule: %+v %+v", merged, c)
	}
}

// A graph node removed on one side and changed on the other conflicts; a
// node moved on both sides does not.
func TestMergeGraph(t *testing.T) {
	base := obj(t, `{"id":"g","nodes":[{"id":"n1","type":"math","position":{"x":0,"y":0}},{"id":"n2","type":"math","position":{"x":0,"y":0}}],"edges":[]}`)
	ours := obj(t, `{"id":"g","nodes":[{"id":"n1","type":"math","position":{"x":5,"y":0}}],"edges":[]}`)
	theirs := obj(t, `{"id":"g","nodes":[{"id":"n1","type":"math","position":{"x":9,"y":9}},{"id":"n2","type":"math","config":{"op":"add"},"position":{"x":0,"y":0}}],"edges":[]}`)
	_, c := Merge3("graph", "g", base, ours, theirs, nil)
	if len(c) != 1 || c[0].Path != "graph:g.nodes[n2]" || !slices.Equal(c[0].Absent, []string{"ours"}) {
		t.Fatalf("conflicts: %+v", c)
	}
}

// Where a piece of an area stands is one value: moved on both sides it is one
// conflict, whose sides are whole places, and moved on one while it is
// another piece on the other it goes together. What was chosen is told.
func TestMergePlace(t *testing.T) {
	area := func(pieces string) map[string]any {
		return obj(t, `{"id":"yard","pieces":{`+pieces+`}}`)
	}
	base := area(`"w":{"id":"w","piece":"wheel","x":1,"z":1,"rot":0},"t":{"id":"t","piece":"tree","x":5,"z":5,"rot":0}`)
	ours := area(`"w":{"id":"w","piece":"wheel","x":4,"z":1,"rot":0},"t":{"id":"t","piece":"fir","x":5,"z":5,"rot":0}`)
	theirs := area(`"w":{"id":"w","piece":"wheel","x":1,"z":7,"rot":0},"t":{"id":"t","piece":"tree","x":5,"z":6,"rot":1}`)
	path := "gameArea:yard.pieces.w.place"
	piece := func(m map[string]any, id string) map[string]any {
		return m["pieces"].(map[string]any)[id].(map[string]any)
	}
	merged, open, settled := Merge3Settled("gameArea", "yard", base, ours, theirs, nil)
	if len(open) != 1 || open[0].Path != path || open[0].Theirs.(map[string]any)["z"] != 7.0 || len(settled) != 0 {
		t.Fatalf("one place: %+v %+v", open, settled)
	}
	if tree := piece(merged, "t"); tree["piece"] != "fir" || tree["z"] != 6.0 || tree["rot"] != 1.0 {
		t.Errorf("the tree: %+v", tree)
	}
	for take, want := range map[string][2]any{"ours": {4.0, 1.0}, "theirs": {1.0, 7.0}, "base": {1.0, 1.0}} {
		merged, open, settled = Merge3Settled("gameArea", "yard", base, ours, theirs, map[string]Resolution{path: {Take: take}})
		if w := piece(merged, "w"); len(open) != 0 || w["x"] != want[0] || w["z"] != want[1] {
			t.Errorf("%s: %+v %+v", take, w, open)
		}
		if len(settled) != 1 || settled[0].Take != take || settled[0].Ours == nil || settled[0].Theirs == nil {
			t.Errorf("%s chosen: %+v", take, settled)
		}
	}
}

// Lists merged in order keep what either side moved, and what each added
// stays after what it followed there; moved on both sides, they conflict.
func TestMergeOrdered(t *testing.T) {
	page := func(keys ...string) map[string]any {
		var l []any
		for _, k := range keys {
			l = append(l, map[string]any{"key": k, "type": "mui.text"})
		}
		return map[string]any{"id": "p", "template": map[string]any{"key": "root", "type": "mui.stack", "children": l}}
	}
	keys := func(m map[string]any) string {
		out := ""
		for _, n := range m["template"].(map[string]any)["children"].([]any) {
			out += n.(map[string]any)["key"].(string)
		}
		return out
	}
	for _, c := range []struct{ name, base, ours, theirs, want string }{
		{"theirs moved one", "abc", "abc", "cab", "cab"},
		{"ours moved one", "abc", "bca", "abc", "bca"},
		{"theirs moved, ours added", "abc", "xabc", "cab", "xcab"},
		{"both added in one place", "abc", "axbc", "aybc", "ayxbc"},
		{"theirs added after what ours moved", "abc", "cab", "abcy", "cyab"},
		{"ours removed, theirs moved the rest", "abcd", "abd", "dabc", "dab"},
		{"both moved the same", "abc", "cab", "cab", "cab"},
		{"both moved differently", "abc", "cab", "bac", ""},
	} {
		split := func(s string) []string {
			var out []string
			for _, r := range s {
				out = append(out, string(r))
			}
			return out
		}
		merged, conflicts := MergeOrdered("prefab", "p", page(split(c.base)...), page(split(c.ours)...), page(split(c.theirs)...))
		if c.want == "" {
			if len(conflicts) != 1 || conflicts[0].Path != "prefab:p.template.children" {
				t.Errorf("%s: %+v", c.name, conflicts)
			}
			continue
		}
		if got := keys(merged); got != c.want || len(conflicts) != 0 {
			t.Errorf("%s: %s, not %s; %+v", c.name, got, c.want, conflicts)
		}
	}
}

func TestTouched(t *testing.T) {
	a := obj(t, `{"id":"g","name":"G","nodes":[{"id":"n1","type":"math","position":{"x":0,"y":0}},{"id":"n2","type":"math"}],"edges":[]}`)
	b := obj(t, `{"id":"g","name":"H","nodes":[{"id":"n1","type":"math","position":{"x":7,"y":0}},{"id":"n3","type":"math"}],"edges":[]}`)
	paths, reordered := Touched("graph", "g", a, b, nil)
	slices.Sort(paths)
	if !slices.Equal(paths, []string{"graph:g.name", "graph:g.nodes[n2]", "graph:g.nodes[n3]"}) || len(reordered) != 0 {
		t.Errorf("a node's position is no difference: %v %v", paths, reordered)
	}
	a = obj(t, `{"id":"p","template":{"key":"root","type":"s","children":[{"key":"a","type":"t"},{"key":"b","type":"t"},{"key":"new","type":"t"}]}}`)
	b = obj(t, `{"id":"p","template":{"key":"root","type":"s","children":[{"key":"new","type":"t"},{"key":"a","type":"t"},{"key":"b","type":"t"}]}}`)
	base := obj(t, `{"id":"p","template":{"key":"root","type":"s","children":[{"key":"a","type":"t"},{"key":"b","type":"t"}]}}`)
	if paths, reordered = Touched("prefab", "p", a, b, nil); len(paths) != 0 || !slices.Equal(reordered, []string{"prefab:p.template.children"}) {
		t.Errorf("another order: %v %v", paths, reordered)
	}
	if _, reordered = Touched("prefab", "p", a, b, base); len(reordered) != 0 {
		t.Errorf("an item that is new has no place to keep: %v", reordered)
	}
}

// What one side moved or added stands where it put it, beside what the
// other changed; an order both changed stays ours (forge 97e-1).
func TestMergeOrder(t *testing.T) {
	part := func(keys ...string) map[string]any {
		l := []string{}
		for _, k := range keys {
			l = append(l, fmt.Sprintf(`{"key":%q,"type":"mui.box"}`, k))
		}
		return obj(t, `{"id":"row","template":{"key":"root","type":"mui.stack","children":[`+strings.Join(l, ",")+`]}}`)
	}
	for name, c := range map[string]struct{ base, ours, theirs, want []string }{
		"theirs moved, ours added": {[]string{"a", "b", "c"}, []string{"a", "own", "b", "c"}, []string{"c", "a", "b"}, []string{"c", "a", "own", "b"}},
		"ours moved, theirs added": {[]string{"a", "b", "c"}, []string{"c", "a", "b"}, []string{"a", "new", "b", "c"}, []string{"c", "a", "new", "b"}},
		"both moved":               {[]string{"a", "b", "c"}, []string{"c", "a", "b"}, []string{"b", "a", "c"}, []string{"c", "a", "b"}},
	} {
		merged, conflicts := Merge3("prefab", "row", part(c.base...), part(c.ours...), part(c.theirs...), nil)
		got := []string{}
		for _, n := range merged["template"].(map[string]any)["children"].([]any) {
			got = append(got, n.(map[string]any)["key"].(string))
		}
		if len(conflicts) != 0 || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v %+v, want %v", name, got, conflicts, c.want)
		}
	}
}

// Two hills made in different corners of an area are both there, and one
// corner raised two ways is asked about (forge 394g-2)
func TestLandMerges(t *testing.T) {
	area := func(heights string) map[string]any {
		return obj(t, `{"id":"yard","land":{"heights":`+heights+`}}`)
	}
	base := area(`[[0,0,0],[0,0,0]]`)
	merged, open := Merge3("gameArea", "yard", base, area(`[[9,0,0],[0,0,0]]`), area(`[[0,0,0],[0,0,7]]`), nil)
	if len(open) != 0 || !reflect.DeepEqual(merged, area(`[[9,0,0],[0,0,7]]`)) {
		t.Errorf("merged %v, open %v", merged, open)
	}
	_, open = Merge3("gameArea", "yard", base, area(`[[9,0,0],[0,0,0]]`), area(`[[5,0,0],[0,0,7]]`), nil)
	if len(open) != 1 || open[0].Path != "gameArea:yard.land.heights" {
		t.Errorf("open %v", open)
	}
}
