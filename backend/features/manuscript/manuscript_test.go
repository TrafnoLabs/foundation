package manuscript

import (
	"fmt"
	"strings"
	"testing"
)

func TestOutlines(t *testing.T) {
	page := func(id, parent, rank string, words int) map[string]any {
		return map[string]any{"_id": id, "parent": parent, "rank": rank, "title": id, "words": float64(words)}
	}
	pages := []map[string]any{
		page("scene2", "ch1", "b", 20), page("book", "", "a", 5), page("ch1", "part", "a", 1), page("scene1", "ch1", "a", 10),
		page("part", "book", "b", 0), page("notes", "book", "a", 100), page("ch2", "part", "b", 7), page("deep", "notes", "a", 50),
		page("tie2", "ch2", "a", 0), page("tie1", "ch2", "a", 0),
		page("other", "", "b", 3), page("theirs", "other", "a", 4),
		// a page in a circle of its own is in no book, and is not followed
		page("x", "y", "a", 9), page("y", "x", "a", 9),
	}
	sections := []map[string]any{
		{"_id": "part", "kind": KindPart, "export": true}, {"_id": "notes", "kind": KindMatter, "export": false}, {"_id": "scene2", "kind": KindScene, "status": "done", "target": 25.0},
	}
	got := Outlines([]string{"book", "other"}, pages, sections)
	var lines []string
	for _, s := range got[0].Sections {
		lines = append(lines, fmt.Sprintf("%d %s %s n%d w%d t%d %v", s.Depth, s.Kind, s.ID, s.Number, s.Words, s.Total, s.InBook))
	}
	want := `0 matter notes n0 w100 t150 false
1 matter deep n0 w50 t50 false
0 part part n1 w0 t38 true
1 chapter ch1 n1 w1 t31 true
2 scene scene1 n0 w10 t10 true
2 scene scene2 n0 w20 t20 true
1 chapter ch2 n2 w7 t7 true
2 scene tie1 n0 w0 t0 true
2 scene tie2 n0 w0 t0 true`
	if g := strings.Join(lines, "\n"); g != want {
		t.Errorf("got\n%s\nwant\n%s", g, want)
	}
	if o := got[0]; o.Words != 43 || o.Outside != 150 || o.Counts[KindChapter] != 2 || o.Sections[5].Target != 25 || o.Sections[4].Status != "drafted" || o.Sections[7].Status != "idea" {
		t.Errorf("%+v", o)
	}
	if o := got[1]; o.Words != 7 || len(o.Sections) != 1 {
		t.Errorf("the other book: %+v", o)
	}
}
