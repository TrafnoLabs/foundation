package layout

import (
	"fmt"
	"strings"
	"testing"
)

// prose is n sentences nobody else's text has, told from seed.
func prose(seed string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("In %s the %dth bell rang over %s while keeper %d%s counted the %d boats of %s.", seed, i, seed, i, seed, i*7+3, seed)
	}
	return out
}

func in(id, folder, name string, lines ...string) File {
	return File{ID: id, Folder: folder, Name: name, Blocks: doc(lines...)}
}

func with(lines []string, more ...string) []string {
	return append(append([]string{}, lines...), more...)
}

// Eight folders as authors keep them, each with what a helper is told that
// settles it, a plan that is right and the books it makes (forge 81a-5).
func TestPlans(t *testing.T) {
	one, two, three := prose("Arran", 20), prose("Brill", 20), prose("Corve", 20)
	revised := with(one[:15], "The new ending came at dawn, and everyone was kinder than before.")
	dated := func(f File, at string) File { f.Modified = at; return f }
	for _, c := range []struct {
		name  string
		files []File
		tells []string // of Look
		plan  Plan
		want  string
	}{
		{"one file a chapter", []File{in("f1", "Tide", "01 Arrival.docx", p1), in("f2", "Tide", "02 The Quay.docx", p2)},
			[]string{"f1 | Tide/01 Arrival.docx | 8 words", "book “Tide”: f1, f2"},
			Plan{Books: []PlanBook{{Title: "Tide", Why: "numbered 01 to 02", Files: []PlanFile{{File: "f1", As: AsRead}, {File: "f2", As: "chapter"}}}}}, `
= Tide
 chapter: Arrival [8]
 chapter: The Quay [7]`},
		{"one file a book", []File{in("f1", "", "Tide.docx", "Chapter One", p1, "Chapter Two", p2)},
			[]string{"read as 2 sections (chapters by words", "at 2 chapter “Chapter Two”"},
			Plan{Books: []PlanBook{{Title: "Tide", Files: []PlanFile{{File: "f1"}}}}}, `
= Tide
 chapter: Chapter One [8]
 chapter: Chapter Two [7]`},
		{"scenes by number, with a part that is only a folder", []File{in("f1", "Tide/Two", "1.docx", p1), in("f2", "Tide/Two", "2.docx", p2)},
			[]string{"f2 | Tide/Two/2.docx"},
			Plan{Books: []PlanBook{{Title: "Tide", Files: []PlanFile{
				{File: "f1", As: "scene", Title: "The lights", Under: []PlanHead{{"part", "Two"}, {"chapter", "The Quay"}}}, {File: "f2", As: "scene"}}}}}, `
= Tide
part: Two [0]
 chapter: The Quay [0]
  scene: The lights [8]
  scene: 2 [7]`},
		{"names with no order in them", []File{in("f1", "Tide", "Storm.docx", p2), in("f2", "Tide", "Ferry.docx", p1), in("f3", "Tide", "Ash.docx", p3)},
			[]string{"the rules could not settle: Nothing says where in “Tide” these come: “Ash.docx”, “Ferry.docx” and “Storm.docx”"},
			Plan{Books: []PlanBook{{Title: "Tide", Files: []PlanFile{{File: "f2"}, {File: "f1"}, {File: "f3"}}}}}, `
= Tide
 chapter: Ferry [8]
 chapter: Storm [7]
 chapter: Ash [8]`},
		{"two drafts of a chapter", []File{dated(in("f1", "Tide", "Ferry.docx", one...), "2026-01-02T00:00:00Z"), dated(in("f2", "Tide", "Ferry v2.docx", revised...), "2026-05-06T00:00:00Z"), in("f3", "Tide", "Quay 3.docx", two...)},
			[]string{"much the same text as f2 (", "changed 2026-05-06", "one may be an older draft"},
			Plan{Books: []PlanBook{{Title: "Tide", Files: []PlanFile{{File: "f2", Title: "Ferry"}, {File: "f3"}}}}, Out: []PlanOut{{File: "f1", Why: WhyOlder, Say: "the January draft of Ferry v2"}}}, `
= Tide
 chapter: Ferry [267]
 chapter: Quay 3 [340]
- f1: older [340]`},
		{"notes mixed in", []File{in("f1", "Tide", "1.docx", p1), in("f2", "Tide", "Marit and Jon.docx", "Marit: tall, forty."), in("f3", "Tide", "2.docx", p2)},
			[]string{"begins: Marit: tall, forty."},
			Plan{Books: []PlanBook{{Title: "Tide", Files: []PlanFile{{File: "f1"}, {File: "f3"}}}}, Out: []PlanOut{{File: "f2", Why: WhyNotes, Holds: "characters"}}}, `
= Tide
 chapter: 1 [8]
 chapter: 2 [7]
- f2: notes [3]`},
		{"two books, the second set earlier", []File{in("f1", "Tide", "The Ferry.docx", "Chapter 1", p1, "Chapter 2", p2), in("f2", "Tide", "Before the Wall.docx", "Chapter 1", p5, "Chapter 2", p3)},
			[]string{"the rules could not settle: Nothing says which of the books comes first"},
			Plan{Books: []PlanBook{{Title: "The Ferry", Story: 2, Files: []PlanFile{{File: "f1"}}}, {Title: "Before the Wall", Story: 1, Files: []PlanFile{{File: "f2"}}}}}, `
= The Ferry
 chapter: Chapter 1 [8]
 chapter: Chapter 2 [7]
= Before the Wall
 chapter: Chapter 1 [7]
 chapter: Chapter 2 [8]`},
		{"in no order at all, so it asks", []File{in("f1", "", "untitled.docx", one...), in("f2", "", "new.docx", two...), in("f3", "", "asdf.docx", three...)},
			[]string{"could not settle: Nothing says where"},
			Plan{Books: []PlanBook{{Title: "Untitled", Files: []PlanFile{{File: "f2"}, {File: "f1"}, {File: "f3"}}}},
				Questions: []Question{{Ask: "Which comes first?", Options: []string{"The one about Brill", "The one about Arran"}, Pick: "The one about Brill"}}}, `
= Untitled
 chapter: new [340]
 chapter: untitled [340]
 chapter: asdf [340]`},
	} {
		t.Run(c.name, func(t *testing.T) {
			look := Look(c.files, Guess(c.files))
			for _, w := range c.tells {
				if !strings.Contains(look, w) {
					t.Errorf("it is not told %q:\n%s", w, look)
				}
			}
			l, bad := Arrange(c.files, c.plan)
			if len(bad) > 0 {
				t.Fatalf("refused: %s", strings.Join(bad, "; "))
			}
			if got := shown(l); got != strings.TrimSpace(c.want) {
				t.Errorf("got\n%s\nwant%s", got, c.want)
			}
			if len(l.Questions) != len(c.plan.Questions) || l.Books[0].Why != c.plan.Books[0].Why || l.Books[0].Story != c.plan.Books[0].Story {
				t.Errorf("what it says is lost: %+v", l)
			}
			counted(t, l, c.files)
		})
	}
}

// A plan's breaks cut a file where no rule could, and leave part of it out.
func TestPlanBreaks(t *testing.T) {
	f := in("f1", "", "Tide.docx", "PB", "The Ferry", p1, "* * *", p2, "", "A note to myself", p4, "The Wall", p5)
	breaks := func(b ...PlanBreak) Plan {
		return Plan{Books: []PlanBook{{Title: "Tide", Files: []PlanFile{{File: "f1", Breaks: b}}}}}
	}
	l, bad := Arrange([]File{f}, breaks(PlanBreak{8, "chapter", "The Wall"}, PlanBreak{0, "chapter", "The Ferry"}, PlanBreak{3, "scene", ""}, PlanBreak{6, "out", "a note"}))
	if len(bad) > 0 {
		t.Fatal(bad)
	}
	if got, want := shown(l), "= Tide\n chapter: The Ferry [8]\n  scene: Nobody on the quay spoke of it [7]\n chapter: The Wall [7]\n- f1: other [11]"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	counted(t, l, []File{f})
	for want, p := range map[string]Plan{
		"paragraphs 0 to 2 come before its first break": breaks(PlanBreak{3, "scene", ""}),
		"there is no paragraph 90":                      breaks(PlanBreak{0, "chapter", "A"}, PlanBreak{90, "chapter", "B"}),
		"two breaks are at paragraph 4":                 breaks(PlanBreak{0, "chapter", "A"}, PlanBreak{4, "chapter", "B"}, PlanBreak{4, "scene", "C"}),
		"not \"verse\"":                                 breaks(PlanBreak{0, "verse", "A"}),
		"put the file in out instead":                   breaks(PlanBreak{0, "out", "A"}),
	} {
		if _, bad := Arrange([]File{f}, p); !strings.Contains(strings.Join(bad, "; "), want) {
			t.Errorf("want %q, got %v", want, bad)
		}
	}
}

// A plan that leaves a file out or uses one twice is refused, naming it.
func TestPlanRefusals(t *testing.T) {
	files := []File{in("f1", "", "1.docx", p1), in("f2", "Old", "2.docx", p2), in("f3", "", "3.docx", "")}
	_, bad := Arrange(files, Plan{Books: []PlanBook{{Title: "A", Files: []PlanFile{{File: "f1"}, {File: "f1"}, {File: "f9"}}}, {Title: "B"}}, Out: []PlanOut{}})
	got := strings.Join(bad, "\n")
	for _, w := range []string{"f1 (1.docx) is placed twice", `"f9", which is no file`, `books.1 ("B") has no file`, "f2 (Old/2.docx) is placed nowhere"} {
		if !strings.Contains(got, w) {
			t.Errorf("not told %q in\n%s", w, got)
		}
	}
	if strings.Contains(got, "f3") {
		t.Errorf("an empty file is nothing to ask about:\n%s", got)
	}
	if _, bad := Arrange(nil, Plan{Books: []PlanBook{{Title: "A", Files: []PlanFile{{File: "f1"}}}}}); len(bad) != 1 || bad[0] != NoFiles {
		t.Errorf("an import that is not there: %v", bad)
	}
	// a title that does not say the file's heading leaves the heading in the text
	h := []File{in("f1", "", "1.docx", "Chapter One", p1)}
	l, bad := Arrange(h, Plan{Books: []PlanBook{{Title: "A", Files: []PlanFile{{File: "f1", As: "chapter", Title: "Landfall"}}}}})
	if s := l.Books[0].Sections[0]; len(bad) > 0 || s.Head != 0 || s.Words != 10 {
		t.Errorf("the heading is lost: %+v, %v", s, bad)
	}
}

// What a helper is told of many long files stays short, and a passage
// reads on where the last one ended.
func TestLookIsShort(t *testing.T) {
	var files []File
	for i := range 300 {
		files = append(files, in(fmt.Sprintf("f%d", i+1), "A long folder name", fmt.Sprintf("%03d A chapter with a name.docx", i), prose(fmt.Sprintf("Place%d", i), 30)...))
	}
	if look := Look(files, Guess(files)); len(look) > maxLook || !strings.Contains(look, "f300 | ") {
		t.Errorf("%d characters for 300 files", len(look))
	}
	read, at := "", 0
	for at < 30 {
		text, next := Passage(files[0], at, 0, 1000)
		if next <= at || len(text) > 1100 {
			t.Fatalf("from %d to %d, %d characters", at, next, len(text))
		}
		read, at = read+text, next
	}
	if strings.Count(read, "\n") != 30 || !strings.HasPrefix(read, "[0] In Place0") {
		t.Errorf("read:\n%s", read)
	}
}
