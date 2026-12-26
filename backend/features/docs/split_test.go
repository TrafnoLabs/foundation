package docs

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

func same(t *testing.T, what string, a, b []byte) {
	t.Helper()
	var x, y any
	_ = json.Unmarshal(a, &x)
	_ = json.Unmarshal(b, &y)
	if !reflect.DeepEqual(x, y) {
		t.Errorf("%s:\n got %s\nwant %s", what, b, a)
	}
}

const scene = `{"format":1,"page":{"size":"a5"},"doc":{"type":"doc","attrs":{"lang":"en"},"content":[
 {"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"The harbour"}]},
 {"type":"paragraph","attrs":{"id":"p1","align":"left"},"content":[
  {"type":"text","text":"She "},{"type":"text","text":"never","marks":[{"type":"italic"}]},{"type":"text","text":" lied 🌙 twice."},
  {"type":"hardBreak"},{"type":"text","text":"Then"}]},
 {"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"rope"}]}]}]},
 {"type":"paragraph","content":[{"type":"text","text":"The end."}]}]}}`

// Split at every place a cursor can be, then joined, a document is as it
// was (81a-1): marks, breaks, emoji and what the file keeps beside it.
func TestSplitThenJoin(t *testing.T) {
	doc, _ := prosemirror.Parse([]byte(scene))
	cuts := 0
	for b := 0; b <= len(doc.Content); b++ {
		length := 0
		if b < len(doc.Content) && textblock(doc.Content[b]) {
			for _, n := range doc.Content[b].Content {
				length += size(n)
			}
		}
		for o := 0; o <= length; o++ {
			head, tail, mid, err := SplitDocument([]byte(scene), Cut{Block: b, Offset: o})
			if err != nil {
				if strings.Contains(err.Error(), "no such place") && b == 1 {
					continue // between an emoji's two halves
				}
				t.Fatalf("%d/%d: %v", b, o, err)
			}
			cuts++
			if mid && !Fits(Seam(head, tail), head, tail) {
				t.Fatalf("%d/%d: the halves do not meet at their seam", b, o)
			}
			back, err := JoinDocuments(head, tail, mid)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := prosemirror.Parse(back)
			a, z := prosemirror.Markdown(doc), prosemirror.Markdown(got)
			if a != z {
				t.Fatalf("%d/%d: %q became %q", b, o, a, z)
			}
			if !mid || o > 0 {
				same(t, fmt.Sprintf("cut at %d/%d", b, o), []byte(scene), back)
			}
			for _, half := range [][]byte{head, tail} {
				if !strings.Contains(string(half), `"size":"a5"`) {
					t.Fatalf("%d/%d: a half lost the page's setup", b, o)
				}
			}
		}
	}
	if cuts < 40 {
		t.Errorf("only %d places tried", cuts)
	}
}

// A place the document no longer has is refused, and so is one inside a
// list; the text before the place must be what the caller saw.
func TestSplitRefused(t *testing.T) {
	for _, c := range []Cut{{Block: 9}, {Block: -1}, {Block: 1, Offset: 900}, {Block: 2, Offset: 2}, {Block: 4, Offset: 1}, {Block: 1, Offset: 4, Before: "He "}} {
		if _, _, _, err := SplitDocument([]byte(scene), c); err == nil {
			t.Errorf("%+v was not refused", c)
		}
	}
	if _, _, mid, err := SplitDocument([]byte(scene), Cut{Block: 1, Offset: 4, Before: "She "}); err != nil || !mid {
		t.Errorf("mid %v, %v", mid, err)
	}
	// the end of a block is between blocks
	if head, _, mid, err := SplitDocument([]byte(scene), Cut{Block: 0, Offset: 11}); err != nil || mid || !strings.Contains(string(head), "harbour") {
		t.Errorf("mid %v, %v", mid, err)
	}
	// both halves of a cut block do not claim one id
	head, tail, _, _ := SplitDocument([]byte(scene), Cut{Block: 1, Offset: 4})
	if !strings.Contains(string(head), `"p1"`) || strings.Contains(string(tail), `"p1"`) || !strings.Contains(string(tail), `"align":"left"`) {
		t.Errorf("ids: %s / %s", head, tail)
	}
}

// Halves something was written between since are not made one paragraph.
func TestSeam(t *testing.T) {
	head, tail, _, _ := SplitDocument([]byte(scene), Cut{Block: 1, Offset: 4})
	seam := Seam(head, tail)
	if seam == "" || !Fits(seam, head, tail) {
		t.Fatalf("seam %q", seam)
	}
	more, _ := JoinDocuments(head, []byte(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Written since."}]}]}`), false)
	if Fits(seam, more, tail) || Fits("", head, tail) || Fits(seam, tail, head) {
		t.Error("a seam that is gone still fits")
	}
}

func TestJoinEmpty(t *testing.T) {
	empty := []byte(`{"format":1,"doc":{"type":"doc","content":[{"type":"paragraph"}]}}`)
	one := []byte(`{"format":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"One."}]}]}}`)
	for _, p := range [][2][]byte{{empty, one}, {one, empty}} {
		got, err := JoinDocuments(p[0], p[1], false)
		if err != nil {
			t.Fatal(err)
		}
		same(t, "with an empty page", one, got)
	}
}

// Words leaves out suggestions nobody accepted and what is not text.
func TestWords(t *testing.T) {
	raw := `{"type":"doc","content":[
	 {"type":"paragraph","content":[{"type":"text","text":"One two"},{"type":"text","text":" added words","marks":[{"type":"insertion","attrs":{"id":"s1"}}]},{"type":"text","text":" three","marks":[{"type":"deletion","attrs":{"id":"s2"}}]}]},
	 {"type":"image","attrs":{"alt":"a map of the two rivers"}},
	 {"type":"paragraph","content":[{"type":"text","text":"four"},{"type":"hardBreak"},{"type":"text","text":"five fi"},{"type":"text","text":"ve","marks":[{"type":"bold"}]}]}]}`
	doc, err := prosemirror.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := Words(doc); got != 6 {
		t.Errorf("%d words, want 6", got)
	}
}
