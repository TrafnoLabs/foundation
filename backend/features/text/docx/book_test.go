package docx

import (
	"os"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

func prose(lines ...string) prosemirror.Node {
	d := prosemirror.Node{Type: "doc"}
	for _, l := range lines {
		n := prosemirror.Node{Type: "paragraph"}
		if l != "" {
			n.Content = []prosemirror.Node{{Type: "text", Text: l}}
		}
		d.Content = append(d.Content, n)
	}
	return d
}

func sampleBook(standard bool) Book {
	long := strings.Repeat("The ferry came in late, with no lights, and nobody on the quay spoke of it. ", 9)
	suggested := prose("The wall was moved again.")
	suggested.Content[0].Content = append(suggested.Content[0].Content,
		prosemirror.Node{Type: "text", Text: " Nobody accepted this.", Marks: []prosemirror.Mark{{Type: "insertion", Attrs: map[string]any{"id": "round-1.1"}}}},
		prosemirror.Node{Type: "text", Text: " Yellow.", Marks: []prosemirror.Mark{{Type: "highlight"}, {Type: "italic"}}})
	return Book{Title: "The Salt Road", Byline: "A. Writer", Standard: standard,
		Contact: []string{"Anna Writer", "1 Quay Street", "Harbour Town", "anna@example.com"}, Words: "about 91,000 words", Header: "Writer / SALT ROAD",
		End: map[bool]string{true: "END"}[standard],
		Sections: []BookSection{
			{ID: "10", Heading: []string{"Part One: The Coast"}, Level: 1, NewPage: true},
			{ID: "11", Heading: []string{"Chapter 1", "Arrival"}, Level: 2, NewPage: true, Doc: prose("", long, "“Late,” she said.", long, "")},
			{ID: "12", Doc: prose("The second scene.", long)},
			{ID: "13", Doc: prose("")},
			{ID: "14", Heading: []string{"Chapter 2"}, Level: 2, NewPage: true, Doc: suggested},
		}}
}

func TestWriteBook(t *testing.T) {
	for _, standard := range []bool{true, false} {
		w, err := WriteBook(sampleBook(standard))
		if err != nil {
			t.Fatal(err)
		}
		if out := os.Getenv("BOOK_OUT"); out != "" { // to look at
			_ = os.WriteFile(out+map[bool]string{true: "/standard.docx", false: "/plain.docx"}[standard], w.Bytes, 0o644)
		}
		r, err := Read(w.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := prosemirror.Parse(r.File)
		if err != nil {
			t.Fatal(err)
		}
		text := prosemirror.PlainText(doc)
		for _, bad := range []string{"Nobody accepted", "round-1"} {
			if strings.Contains(text, bad) {
				t.Errorf("standard %v: the file has %q", standard, bad)
			}
		}
		headings := 0
		for _, n := range doc.Content {
			if n.Type == "heading" {
				headings++
			}
		}
		mark, other := "#", "* * *"
		if !standard {
			mark, other = other, mark
		}
		if headings != 3 || strings.Count(text, mark) != 1 || strings.Contains(text, other) || strings.Contains(text, "\nEND") != standard || strings.Contains(text, "about 91,000 words") != standard {
			t.Errorf("standard %v: %d headings, in\n%s", standard, headings, text)
		}
	}
}
