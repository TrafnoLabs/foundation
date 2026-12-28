package diff

import (
	"encoding/json"
	"strings"
	"testing"
)

// The business puts a page's name in a block of its own with a line under
// it, and the update changes the name where it stood: the page has one name,
// in the new block, as the update says it. The same the other way round.
func TestMergeFollowsMoves(t *testing.T) {
	of := func(tree string) map[string]any {
		return parse(t, `{"id":"p","template":`+tree+`}`).(map[string]any)
	}
	base := of(`{"type":"stack","key":"root","children":[{"type":"stack","key":"head","children":[
		{"type":"heading","key":"title","props":{"text":"Name"}},{"type":"stack","key":"tools"}]},{"type":"board","key":"board"}]}`)
	moved := of(`{"type":"stack","key":"root","children":[{"type":"stack","key":"head","children":[
		{"type":"stack","key":"names","children":[{"type":"heading","key":"title","props":{"text":"Name"}},{"type":"text","key":"purpose"}]},
		{"type":"stack","key":"tools"}]},{"type":"board","key":"board"}]}`)
	changed := of(`{"type":"stack","key":"root","children":[{"type":"stack","key":"head","children":[
		{"type":"heading","key":"title","props":{"text":"Name and key"}},{"type":"text","key":"open"},{"type":"stack","key":"tools"}]},{"type":"board","key":"board"}]}`)
	for _, sides := range [][2]map[string]any{{moved, changed}, {changed, moved}} {
		check := func(how string, got map[string]any, conflicts []Conflict) {
			if len(conflicts) != 0 {
				t.Fatalf("%s: conflicts %+v", how, conflicts)
			}
			nodes := flatten(got["template"])
			if p := nodes["title"].path; p != "root/head/names/title" {
				t.Errorf("%s: the title is at %q", how, p)
			}
			if s := text(t, got); strings.Count(s, `"title"`) != 1 || !strings.Contains(s, "Name and key") {
				t.Errorf("%s: %s", how, s)
			}
			if nodes["title"].place != 0 || nodes["purpose"].place != 1 || nodes["open"].path != "root/head/open" {
				t.Errorf("%s: %+v", how, nodes)
			}
		}
		got, conflicts := Merge3("prefab", "p", base, sides[0], sides[1], nil)
		check("merge", got, conflicts)
		got, conflicts = MergeOrdered("prefab", "p", base, sides[0], sides[1])
		check("ordered", got, conflicts)
	}

	// Changed on both sides it is still asked about, once, and stays one block
	mine := of(`{"type":"stack","key":"root","children":[{"type":"stack","key":"head","children":[
		{"type":"stack","key":"names","children":[{"type":"heading","key":"title","props":{"text":"My name"}}]},{"type":"stack","key":"tools"}]},{"type":"board","key":"board"}]}`)
	_, conflicts := Merge3("prefab", "p", base, mine, changed, nil)
	if len(conflicts) != 1 {
		t.Fatalf("conflicts %+v", conflicts)
	}
	got, conflicts := Merge3("prefab", "p", base, mine, changed, map[string]Resolution{conflicts[0].Path: {Take: "theirs"}})
	if s := text(t, got); len(conflicts) != 0 || strings.Count(s, `"title"`) != 1 || !strings.Contains(s, "Name and key") {
		t.Errorf("%v %s", conflicts, s)
	}

	// Moved and removed is asked about as before
	gone := of(`{"type":"stack","key":"root","children":[{"type":"stack","key":"head","children":[{"type":"stack","key":"tools"}]},{"type":"board","key":"board"}]}`)
	if got, conflicts := Merge3("prefab", "p", base, moved, gone, nil); len(conflicts) != 0 || !strings.Contains(text(t, got), "purpose") {
		t.Errorf("%v %s", conflicts, text(t, got))
	}
}

func text(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
