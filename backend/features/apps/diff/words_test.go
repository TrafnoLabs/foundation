package diff

import "testing"

// What changed is told in words: no path, no JSON for what has a name.
func TestSay(t *testing.T) {
	for _, c := range []struct {
		typ, id string
		c       Change
		want    string
	}{
		{"prefab", "row", Change{Path: "prefab:row.tree.root/head/title.props.text", Kind: Changed, Before: "Mine", After: "My work"}, "Text of “title”: “My work”, was “Mine”"},
		{"prefab", "row", Change{Path: "prefab:row.tree.root/note", Kind: Added, After: "mui.typography"}, "“note” added"},
		{"prefab", "row", Change{Path: "prefab:row.tree.root/note", Kind: Moved}, "“note” moved"},
		{"prefab", "row", Change{Path: "prefab:row.template.children[head].children[title].props.maxWidth", Kind: Changed, Before: 1.0, After: 2.0}, "Max width of “title”: 2, was 1"},
		{"entity", "order", Change{Path: "entity:order.fields.limit.name", Kind: Changed, Before: "Limit", After: "Cap"}, "Name of the field “limit”: “Cap”, was “Limit”"},
		{"entity", "order", Change{Path: "entity:order.fields.limit", Kind: Removed}, "The field “limit” removed"},
		{"graph", "g", Change{Path: "graph:g.nodes.n2.config", Kind: Added, After: map[string]any{"op": "add"}}, "Configuration of the step “n2”: {\"op\":\"add\"}"},
		{"graph", "g", Change{Path: "graph:g.edges[n1.exec->n2.exec]", Kind: Removed}, "The connection from “n1” to “n2” removed"},
		{"app", "shop", Change{Path: "app:shop.pages[/orders].title", Kind: Changed, Before: "Orders", After: "All orders"}, "Title of the page “/orders”: “All orders”, was “Orders”"},
		{"app", "shop", Change{Path: "app:shop.name", Kind: Changed, Before: "Shop", After: "Store"}, "Name: “Store”, was “Shop”"},
		{"prefab", "row", Change{Path: "prefab:row", Kind: Added}, "New"},
	} {
		if got := Say(c.typ, c.id, c.c); got != c.want {
			t.Errorf("%s: %q, want %q", c.c.Path, got, c.want)
		}
	}
}
