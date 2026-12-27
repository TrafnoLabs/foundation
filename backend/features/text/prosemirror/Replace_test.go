package prosemirror

import (
	"encoding/json"
	"testing"
)

func TestReplaceText(t *testing.T) {
	var doc Node
	const before = `{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"The harbour"}]},{"type":"blockquote","content":[{"type":"paragraph","content":[{"type":"text","text":"To the "},{"type":"text","text":"harb","marks":[{"type":"italic"}]},{"type":"text","text":"our, and "},{"type":"hardBreak"},{"type":"text","text":"back","marks":[{"type":"bold"}]}]}]}]}`
	if err := json.Unmarshal([]byte(before), &doc); err != nil {
		t.Fatal(err)
	}
	blocks := TextBlocks(doc)
	if len(blocks) != 2 || blocks[1].Text != "To the harbour, and "+object+"back" {
		t.Fatalf("blocks %+v", blocks)
	}
	next, ok := ReplaceText(doc, blocks[1], 3, 14, "Marrowmere")
	raw, _ := json.Marshal(next)
	const want = `{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"The harbour"}]},{"type":"blockquote","content":[{"type":"paragraph","content":[{"type":"text","text":"To Marrowmere, and "},{"type":"hardBreak"},{"type":"text","marks":[{"type":"bold"}],"text":"back"}]}]}]}`
	var a, b any
	_ = json.Unmarshal(raw, &a)
	_ = json.Unmarshal([]byte(want), &b)
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	if !ok || string(x) != string(y) {
		t.Errorf("it is\n%s\nnot\n%s", x, y)
	}
	if raw, _ := json.Marshal(doc); len(raw) == 0 || TextBlocks(doc)[1].Text != blocks[1].Text {
		t.Error("the document given was changed")
	}
	if _, ok := ReplaceText(doc, blocks[1], 15, 24, "x"); ok {
		t.Error("a line break was replaced")
	}
	if _, ok := ReplaceText(next, blocks[1], 3, 14, "x"); ok {
		t.Error("a block that has changed was replaced in")
	}
}
