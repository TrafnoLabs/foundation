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
	kept, state := TextOf(doc)
	if want := "# A long title\n\ngroundwork goes on\nover the page.\n\nThe end.\n"; kept.Text != want {
		t.Errorf("text %q", kept.Text)
	}
	if fmt.Sprint(kept.Pages) != "[1 4 6 6]" || state.State != volumeservice.Partly || fmt.Sprint(state.Unread) != "[3 5]" {
		t.Errorf("pages %v, %+v", kept.Pages, state)
	}
	if _, state = TextOf(pdfread.Doc{Count: 1, Pages: []pdfread.Page{{Kind: pdfread.Empty}}}); state.State != volumeservice.Empty {
		t.Errorf("a blank file is %s", state.State)
	}
}
