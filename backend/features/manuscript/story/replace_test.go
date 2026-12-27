package story

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

func textDoc(paragraphs ...string) prosemirror.Node {
	doc := prosemirror.Node{Type: "doc"}
	for _, p := range paragraphs {
		doc.Content = append(doc.Content, prosemirror.Node{Type: "paragraph", Content: []prosemirror.Node{{Type: "text", Text: p}}})
	}
	return doc
}

func all(string) bool { return true }

func read_(doc prosemirror.Node) string {
	var out []string
	for _, b := range prosemirror.TextBlocks(doc) {
		out = append(out, b.Text)
	}
	return strings.Join(out, "\n")
}

func TestReplaceAndPutBack(t *testing.T) {
	doc := textDoc("Sela ran. Selah did not. “Sela!” SELA. Sela’s hand, Sela-born, and sela.", "Sela, Sela, Sela.", "Nothing here.")
	f := Swap{Words: "Sela", With: "Sella"}
	next, changes := f.replaceIn(doc, all)
	want := "Sella ran. Selah did not. “Sella!” SELLA. Sella’s hand, Sella-born, and sella.\nSella, Sella, Sella.\nNothing here."
	want = strings.Replace(want, "and sella.", "and Sella.", 1) // it was typed with a capital
	if got := read_(next); got != want || len(changes) != 9 {
		t.Fatalf("%d changes:\n%s", len(changes), got)
	}
	back, n := f.putBack(next, changes)
	if read_(back) != read_(doc) || n != 9 {
		t.Fatalf("%d put back:\n%s", n, read_(back))
	}
	a, _ := json.Marshal(back)
	b, _ := json.Marshal(doc)
	if string(a) != string(b) {
		t.Fatalf("the document is not as it was: %s", a)
	}
}

func TestPutBackAfterMoreWriting(t *testing.T) {
	doc := textDoc("Sela ran down to the harbour, where the ships of three towns lay side by side in the evening light, and there Sela stopped.", "Sela slept.")
	f := Swap{Words: "sela", With: "Mara"}
	next, changes := f.replaceIn(doc, all)
	// One place is written anew, another Mara is somebody's own, and a paragraph is put before
	next.Content[1].Content[0].Text = "Mara lay awake."
	next.Content = append([]prosemirror.Node{textDoc("Mara was another.").Content[0]}, next.Content...)
	back, n := f.putBack(next, changes)
	want := "Mara was another.\n" + strings.SplitN(read_(doc), "\n", 2)[0] + "\nMara lay awake."
	if got := read_(back); got != want || n != 2 {
		t.Fatalf("%d put back:\n%s", n, got)
	}
}

func TestReplaceChosen(t *testing.T) {
	doc := textDoc("The cat saw the catalogue. The Cat sat.")
	if n := len(placesIn(doc, Swap{Words: "cat"})); n != 2 {
		t.Fatalf("%d whole words", n)
	}
	if n := len(placesIn(doc, Swap{Words: "cat", Parts: true})); n != 3 {
		t.Fatalf("%d with parts", n)
	}
	if n := len(placesIn(doc, Swap{Words: "Cat", Exact: true})); n != 1 {
		t.Fatalf("%d exact", n)
	}
	f := Swap{Words: "cat", With: "dog"}
	first := placesIn(doc, f)[0].key
	next, changes := f.replaceIn(doc, func(key string) bool { return key != first })
	if got := read_(next); got != "The cat saw the catalogue. The Dog sat." || len(changes) != 1 || changes[0].Was != "Cat" {
		t.Fatalf("%s %+v", got, changes)
	}
	// What could not be found again to undo it is left: here two would run together
	runs := Swap{Words: "b", With: "aa", Parts: true}
	next, changes = runs.replaceIn(textDoc("abab"), all)
	if back, _ := runs.putBack(next, changes); read_(back) != "abab" {
		t.Fatalf("%s became %s", read_(next), read_(back))
	}
}
