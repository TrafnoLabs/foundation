package diff

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func def(t *testing.T, s string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// TestSome: a release without some of what it changed, one place at a time
// and all of them.
func TestSome(t *testing.T) {
	from := def(t, `{"id":"card","template":{"key":"root","type":"mui.stack","props":{"gap":1},"children":[
		{"key":"title","type":"mui.text","props":{"text":"=props.t"}},
		{"key":"status","type":"mui.chip"},
		{"key":"old","type":"mui.text"}]}}`)
	to := def(t, `{"id":"card","template":{"key":"root","type":"mui.stack","props":{"gap":2,"wrap":true},"children":[
		{"key":"status","type":"mui.chip"},
		{"key":"title","type":"mui.text","props":{"text":"=props.t","bold":true}},
		{"key":"foot","type":"mui.stack","children":[{"key":"estimate","type":"mui.text"},{"key":"who","type":"mui.text"}]}]}}`)
	at := "prefab:card.template"
	places := Places("prefab", "card", from, to)
	want := []string{at + ".children[foot]", at + ".children[old]", at + ".children[title].props.bold", at + ".children#order", at + ".props.gap", at + ".props.wrap"}
	slices.Sort(places)
	slices.Sort(want)
	if !slices.Equal(places, want) {
		t.Fatalf("places %v", places)
	}
	some := func(leave ...string) map[string]any {
		got, left := Some("prefab", "card", from, to, leave)
		for _, l := range leave {
			if _, ok := left[l]; !ok {
				t.Fatalf("%s was not left: %v", l, left)
			}
		}
		// What is left is what still differs from the release
		for _, p := range Places("prefab", "card", got, to) {
			if !slices.ContainsFunc(leave, func(l string) bool { return Within(p, l) }) {
				t.Fatalf("leaving %v also left %s", leave, p)
			}
		}
		return got
	}
	if got := some(); !reflect.DeepEqual(got, to) {
		t.Fatalf("with everything: %v", got)
	}
	if got := some(places...); !reflect.DeepEqual(got, from) {
		t.Fatalf("with nothing: %v", got)
	}
	for _, p := range places {
		some(p)
	}
	kids := func(v map[string]any) []string {
		return keysOf(v["template"].(map[string]any)["children"].([]any), by("key"))
	}
	if k := kids(some(at + ".children[old]")); !slices.Equal(k, []string{"status", "old", "title", "foot"}) {
		t.Fatalf("what is not removed stays where it was: %v", k)
	}
	if k := kids(some(at + ".children#order")); !slices.Equal(k, []string{"title", "foot", "status"}) {
		t.Fatalf("the order left: %v", k)
	}
	inner := some(at + ".children[foot].children[estimate]")
	foot := inner["template"].(map[string]any)["children"].([]any)[2].(map[string]any)
	if k := keysOf(foot["children"].([]any), by("key")); !slices.Equal(k, []string{"who"}) {
		t.Fatalf("something added without what is in it: %v", k)
	}
	if got, _ := Some("prefab", "card", nil, to, []string{"prefab:card"}); got != nil {
		t.Fatalf("a new part left: %v", got)
	}
	if got, _ := Some("prefab", "card", from, nil, nil); got != nil {
		t.Fatalf("a part removed: %v", got)
	}
}
