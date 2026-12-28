package pages

import (
	"fmt"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
)

func TestTextOfPages(t *testing.T) {
	line := func(text string, top int, heading int) pdfread.Line {
		return pdfread.Line{Text: text, Heading: heading, Words: []pdfread.Word{{0, 1000, top, 9000, top + 100}}}
	}
	joined := line("ground", 1300, 0)
	joined.Joins = true
	doc := pdfread.Doc{Count: 5, Pages: []pdfread.Page{
		{Kind: pdfread.Text, Lines: []pdfread.Line{line("A long", 1000, 1), line("title", 1110, 1), joined, line("work goes on", 1420, 0)}},
		{Kind: pdfread.Text, Lines: []pdfread.Line{line("over the page.", 1000, 0)}},
		{Kind: pdfread.Unreadable},
		{Kind: pdfread.Text, Lines: []pdfread.Line{line("The end.", 1000, 0)}},
	}}
	kept, state := TextOf(doc, nil)
	if want := "# A long title\n\ngroundwork goes on\nover the page.\n\nThe end.\n"; kept.Text != want {
		t.Errorf("text %q", kept.Text)
	}
	if fmt.Sprint(kept.Pages) != "[1 4 6 6]" || state.State != volumeservice.Partly || fmt.Sprint(state.Unread) != "[3 5]" {
		t.Errorf("pages %v, %+v", kept.Pages, state)
	}
	if _, state = TextOf(pdfread.Doc{Count: 1, Pages: []pdfread.Page{{Kind: pdfread.Empty}}}, nil); state.State != volumeservice.Empty {
		t.Errorf("a blank file is %s", state.State)
	}
}

func TestTextOfScans(t *testing.T) {
	line := pdfread.Line{Text: "It ends here.", Words: []pdfread.Word{{0, 1000, 1000, 9000, 1100}}}
	doc := pdfread.Doc{Count: 5, Pages: []pdfread.Page{
		{Kind: pdfread.Scan}, {Kind: pdfread.Text, Lines: []pdfread.Line{line}}, {Kind: pdfread.Unreadable}, {Kind: pdfread.Scan}, {Kind: pdfread.Scan}}}
	kept, state := TextOf(doc, map[int]string{1: "# Lease\n\nRent is ![x](http://a.test) due.", 2: "not a scan", 3: "```\ncode", 4: ""})
	if want := "# Lease\n\nRent is !\\[x](http://a.test) due.\n\nIt ends here.\n\n```\ncode\n```\n"; kept.Text != want {
		t.Errorf("text %q", kept.Text)
	}
	if fmt.Sprint(kept.Pages, kept.Scans, state.Scans, state.Unread)+state.State != "[1 5 7 10 10] [1 3] [1 3 4] [5]partly" {
		t.Errorf("%v %v, %+v", kept.Pages, kept.Scans, state)
	}
	if _, state = TextOf(doc, map[int]string{1: "a", 3: "b", 4: "", 5: "c"}); state.State != volumeservice.Ready {
		t.Errorf("all read is %+v", state)
	}
	if _, state = TextOf(pdfread.Doc{Count: 1, Pages: doc.Pages[:1]}, map[int]string{1: ""}); state.State != volumeservice.Empty {
		t.Errorf("a blank scan is %+v", state)
	}
	if fmt.Sprint(ForModel(doc)) != "[1 3 4 5]" {
		t.Error(ForModel(doc))
	}
}

// TestCitedScan: a passage a model read from a scan is on a page, with nothing
// to mark there, also after the file's lines moved.
func TestCitedScan(t *testing.T) {
	doc := pdfread.Doc{Count: 3, Pages: []pdfread.Page{{Kind: pdfread.Scan}, {Kind: pdfread.Scan}, {Kind: pdfread.Text, Lines: []pdfread.Line{{Text: "It ends here.", Words: []pdfread.Word{{0, 1000, 1000, 9000, 1100}}}}}}}
	long := "Whoever leaves the crane last sets its brake and hangs the lantern."
	o := &Opened{Doc: doc, Scans: map[int]string{1: "# Log", 2: "# Log\n\n" + long}, cited: true}
	for _, c := range []struct {
		from, to int
		starts   string
		page     int
	}{{1, 1, "# Log", 1}, {3, 5, "# Log " + long[:30] + "…", 2}, {5, 7, long + " It ends", 2}, {1, 1, long, 2}, {1, 1, "gone from here", 0}, {1, 1, "It ends", 0}} {
		if page, marks, said := o.Passage(c.from, c.to, c.starts, "the crane"); page != c.page || len(marks)+len(said) != 0 {
			t.Errorf("%+v: page %d, %v %v", c, page, marks, said)
		}
	}
	if page, marks, _ := o.Passage(7, 7, "It", ""); page != 3 || len(marks) != 1 {
		t.Errorf("text beside scans: page %d, %v", page, marks)
	}
}
