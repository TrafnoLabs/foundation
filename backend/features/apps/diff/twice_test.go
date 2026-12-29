package diff

import "testing"

// A page on which both sides came to say one thing, each at its own place, is
// asked about: keeping both, or taking ours away.
func TestMergeSaysTwice(t *testing.T) {
	page := func(day string) map[string]any {
		return obj(t, `{"id":"day","template":{"key":"root","type":"mui.stack","children":[{"key":"title","type":"mui.text","props":{"text":"My day"}},`+day+`]}}`)
	}
	const line = `{"key":"none","type":"mui.text","props":{"text":"Nothing due today"}}`
	const block = `{"key":"empty","type":"mui.empty","props":{"title":"You are all caught up.","text":""}}`
	base := page(line)
	ours := page(line + `,{"key":"caught","type":"mui.text","props":{"text":"You are all caught up"}}`)
	theirs := page(block)
	const at = "prefab:day.template.children[caught]"

	merged, conflicts := Merge3("prefab", "day", base, ours, theirs, nil)
	if len(conflicts) != 1 || conflicts[0].Path != at || conflicts[0].Twice != "prefab:day.template.children[empty]" {
		t.Fatalf("conflicts: %+v", conflicts)
	}
	if len(sayings("", merged["template"], prefabKeys, nil)) != 3 {
		t.Fatalf("until it is settled ours stays: %+v", merged)
	}
	merged, conflicts = Merge3("prefab", "day", base, ours, theirs, map[string]Resolution{at: {Take: "theirs"}})
	if len(conflicts) != 0 || len(Definitions("prefab", "day", theirs, merged)) != 0 {
		t.Fatalf("ours taken away: %+v %+v", conflicts, Definitions("prefab", "day", theirs, merged))
	}
	if merged, conflicts = Merge3("prefab", "day", base, ours, theirs, map[string]Resolution{at: {Take: "ours"}}); len(conflicts) != 0 || len(sayings("", merged["template"], prefabKeys, nil)) != 3 {
		t.Fatalf("both kept: %+v %+v", conflicts, merged)
	}

	// Words of ours in a place theirs has too go back to theirs
	ours = page(`{"key":"none","type":"mui.text","props":{"text":"Nothing due today. You are all caught up!"}}`)
	theirs = page(line + "," + block)
	const text = "prefab:day.template.children[none].props.text"
	if _, conflicts = Merge3("prefab", "day", base, ours, theirs, nil); len(conflicts) != 1 || conflicts[0].Path != text {
		t.Fatalf("conflicts: %+v", conflicts)
	}
	if merged, _ = Merge3("prefab", "day", base, ours, theirs, map[string]Resolution{text: {Take: "theirs"}}); len(Definitions("prefab", "day", theirs, merged)) != 0 {
		t.Fatalf("the words taken away: %+v", merged)
	}

	// Never shown together, too short to tell, or said at one place by both
	for name, sides := range map[string][2]string{
		"either or": {`{"key":"w","type":"when","slots":{"then":[{"key":"a","type":"mui.text","props":{"text":"You are all caught up"}}],"else":[]}},` + line, `{"key":"w","type":"when","slots":{"then":[],"else":[{"key":"b","type":"mui.text","props":{"text":"You are all caught up"}}]}},` + line},
		"short":     {line + `,{"key":"a","type":"mui.button","props":{"label":"Add task"}}`, line + `,{"key":"b","type":"mui.button","props":{"label":"Add task"}}`},
		"the same":  {line + "," + block, line + "," + block},
	} {
		if _, conflicts = Merge3("prefab", "day", base, page(sides[0]), page(sides[1]), nil); len(conflicts) != 0 {
			t.Errorf("%s: %+v", name, conflicts)
		}
	}
}

// A page says a sentence twice when both places are shown together.
func TestRepeats(t *testing.T) {
	tree := func(kids string) any {
		return obj(t, `{"key":"root","type":"mui.stack","children":[`+kids+`]}`)
	}
	const a, b = `{"key":"a","type":"mui.empty","props":{"title":"You are all caught up","text":""}}`, `{"key":"b","type":"mui.text","props":{"text":"You are all caught up! Coming up is below."}}`
	if r := Repeats(tree(a + "," + b)); len(r) != 1 || r[0].Text != "you are all caught up" || r[0].Nodes != [2]string{".template.children[a]", ".template.children[b]"} {
		t.Fatalf("repeats: %+v", r)
	}
	if r := Repeats(tree(`{"key":"w","type":"when","slots":{"then":[` + a + `],"else":[` + b + `]}}`)); len(r) != 0 {
		t.Fatalf("never shown together: %+v", r)
	}
}
