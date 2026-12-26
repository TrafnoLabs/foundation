package layout

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// doc writes a manuscript a line a block: "H1 " to "H3 " headings, "C " a
// centred line, "PB" a page break, "HR" a rule, "" an empty paragraph.
func doc(lines ...string) []prosemirror.Node {
	var out []prosemirror.Node
	for _, l := range lines {
		n := prosemirror.Node{Type: "paragraph"}
		switch {
		case l == "PB":
			out = append(out, prosemirror.Node{Type: "pageBreak"})
			continue
		case l == "HR":
			out = append(out, prosemirror.Node{Type: "horizontalRule"})
			continue
		case len(l) > 3 && l[0] == 'H' && l[2] == ' ':
			n.Type, n.Attrs, l = "heading", map[string]any{"level": float64(l[1] - '0')}, l[3:]
		case strings.HasPrefix(l, "C "):
			n.Attrs, l = map[string]any{"textAlign": "center"}, l[2:]
		}
		if l != "" {
			n.Content = []prosemirror.Node{{Type: "text", Text: l}}
		}
		out = append(out, n)
	}
	return out
}

// shown is a layout to read: a line a book and a line a section.
func shown(l Layout) string {
	var b strings.Builder
	for _, k := range l.Books {
		fmt.Fprintf(&b, "= %s\n", k.Title)
		for _, s := range k.Sections {
			indent := map[string]string{"part": "", "chapter": " ", "scene": "  ", "matter": ""}[s.Kind]
			fmt.Fprintf(&b, "%s%s: %s [%d]\n", indent, s.Kind, s.Title, s.Words)
		}
	}
	for _, o := range l.Out {
		fmt.Fprintf(&b, "- %s: %s [%d]\n", o.File, o.Why, o.Words)
	}
	return strings.TrimSpace(b.String())
}

const (
	p1 = "The ferry came in late, with no lights."
	p2 = "Nobody on the quay spoke of it."
	p3 = "Part one of the plan had failed already."
	p4 = "“Chapter and verse,” said the harbour master."
	p5 = "In 1912 the wall was moved again."
)

func TestOneFile(t *testing.T) {
	for _, c := range []struct {
		name  string
		lines []string
		rules [2]string
		want  string
	}{
		{"headings", []string{"H1 The Salt Road", "By A. Writer", "H2 Chapter One", p1, p2, "H2 Chapter Two", p3, p4}, [2]string{ByHeadings, ByNothing}, `
= The Salt Road
matter: Title page [6]
 chapter: Chapter One [15]
 chapter: Chapter Two [15]`},
		{"parts, chapters and scenes in headings", []string{"H1 Part One", "H2 Arrival", "H3 The quay", p1, "H3 The wall", p2, "H1 Part Two", "H2 Return", p3}, [2]string{ByHeadings, ByHeadings}, `
= book
part: Part One [0]
 chapter: Arrival [0]
  scene: The quay [8]
  scene: The wall [7]
part: Part Two [0]
 chapter: Return [8]`},
		{"chapter words and stars", []string{"Prologue", p5, "Chapter One", "", "C The Crossing", "", p1, "* * *", p2, "***", p3, "CHAPTER TWO: THE WALL", p4, "THE END"}, [2]string{ByWords, ByMarks}, `
= book
 chapter: Prologue [7]
 chapter: Chapter One: The Crossing [0]
  scene: The ferry came in late, with no lights [8]
  scene: Nobody on the quay spoke of it [7]
  scene: Part one of the plan had failed already [8]
 chapter: CHAPTER TWO: THE WALL [9]`},
		{"roman numerals alone", []string{"I", p1, "II", p2, "III", p3, "IV", p4}, [2]string{ByNumbers, ByNothing}, `
= book
 chapter: I [8]
 chapter: II [7]
 chapter: III [8]
 chapter: IV [7]`},
		{"numbers inside chapters are scenes", []string{"H1 Arrival", "1", p1, "2", p2, "H1 Return", "1", p3, "2", p4}, [2]string{ByHeadings, ByNumbers}, `
= book
 chapter: Arrival [0]
  scene: 1 [8]
  scene: 2 [7]
 chapter: Return [0]
  scene: 1 [8]
  scene: 2 [7]`},
		{"a hash, and a mark at the end", []string{"Chapter 1", p1, "#", p2, "Chapter 2", p3, "###"}, [2]string{ByWords, ByMarks}, `
= book
 chapter: Chapter 1 [0]
  scene: The ferry came in late, with no lights [8]
  scene: Nobody on the quay spoke of it [7]
 chapter: Chapter 2 [8]`},
		{"wide gaps where every paragraph has one line between", []string{"Chapter One", "", p1, "", p2, "", "", p3, "", p4}, [2]string{ByWords, ByGaps}, `
= book
 chapter: Chapter One [0]
  scene: The ferry came in late, with no lights [15]
  scene: Part one of the plan had failed already [15]`},
		{"one empty line where paragraphs have none", []string{"Chapter One", p1, p2, p5, "", p3, p4, p1, p2}, [2]string{ByWords, ByGaps}, `
= book
 chapter: Chapter One [0]
  scene: The ferry came in late, with no lights [22]
  scene: Part one of the plan had failed already [30]`},
		{"page breaks alone", []string{p1, p2, "PB", p3, "PB", p4}, [2]string{ByPages, ByNothing}, `
= book
 chapter: The ferry came in late, with no lights [15]
 chapter: Part one of the plan had failed already [8]
 chapter: “Chapter and verse,” said the harbour master [7]`},
		{"headings that number and name on two lines", []string{"H1 1", "H2 The Quay", p1, "H1 2", "H2 The Wall", p2}, [2]string{ByHeadings, ByNothing}, `
= book
 chapter: 1: The Quay [8]
 chapter: 2: The Wall [7]`},
		{"nothing marks anything", []string{p1, p2, p3, p4, p5}, [2]string{ByNothing, ByNothing}, `
= book
 chapter: book [37]`},
		{"a dedication, and rules between scenes", []string{"Dedication", "For the ferrymen.", "Part the First", "Chapter Twenty-One", p1, "HR", p2, "Epilogue", p5, "Acknowledgements", "Thanks to all."}, [2]string{ByWords, ByMarks}, `
= book
matter: Dedication [3]
part: Part the First [0]
 chapter: Chapter Twenty-One [0]
  scene: The ferry came in late, with no lights [8]
  scene: Nobody on the quay spoke of it [7]
 chapter: Epilogue [7]
matter: Acknowledgements [3]`},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := File{ID: "f", Name: "book.docx", Blocks: doc(c.lines...)}
			l := Guess([]File{f})
			if bad := Check(l, []File{f}); len(bad) > 0 {
				t.Errorf("the layout does not hold: %s", strings.Join(bad, "; "))
			}
			if got := shown(l); got != strings.TrimSpace(c.want) {
				t.Errorf("got\n%s\nwant%s", got, c.want)
			}
			if r := l.Rules[0]; r.Chapters != c.rules[0] || r.Scenes != c.rules[1] {
				t.Errorf("rules: %+v, want %v", r, c.rules)
			}
			counted(t, l, []File{f})
		})
	}
}

// counted fails unless every word of the files is in a section, its title
// or what was left out.
func counted(t *testing.T, l Layout, files []File) {
	t.Helper()
	byID := map[string]File{}
	all, placed := 0, 0
	for _, f := range files {
		byID[f.ID] = f
		all += Words(f.Blocks)
	}
	for _, b := range l.Books {
		for _, s := range b.Sections {
			f := byID[s.File]
			placed += Words(Blocks(s, f)) + Words(f.Blocks[s.From:s.From+s.Head])
		}
	}
	for _, o := range l.Out {
		placed += Words(byID[o.File].Blocks[o.From:o.To])
	}
	if all != placed {
		t.Errorf("%d words in the files, %d in the books", all, placed)
	}
}

func TestFolders(t *testing.T) {
	file := func(folder, name string, lines ...string) File {
		return File{ID: folder + "/" + name, Folder: folder, Name: name, Blocks: doc(lines...)}
	}
	book := []string{"Chapter One", p1, "Chapter Two", p2}
	for _, c := range []struct {
		name  string
		files []File
		want  string
	}{
		{"a file a chapter, numbered", []File{
			file("The Salt Road", "10 - Home.docx", p5), file("The Salt Road", "2 - The Quay.docx", p2, "***", p3),
			file("The Salt Road", "1 - Arrival.docx", p1), file("The Salt Road", "Character notes.docx", p4), file("The Salt Road", "Prologue.docx", p3),
		}, `
= The Salt Road
 chapter: Prologue [8]
 chapter: Arrival [8]
 chapter: The Quay [0]
  scene: Nobody on the quay spoke of it [7]
  scene: Part one of the plan had failed already [8]
 chapter: Home [7]
- The Salt Road/Character notes.docx: notes [7]`},
		{"number words in names", []File{
			file("", "Chapter Two.docx", p2), file("", "Chapter Ten.docx", p5), file("", "Chapter One.docx", "Chapter One", p1), file("", "Epilogue.docx", p3),
		}, `
= Untitled
 chapter: Chapter One [8]
 chapter: Chapter Two [7]
 chapter: Chapter Ten [7]
 chapter: Epilogue [8]`},
		{"a file a book", []File{file("Series", "Book Two.docx", book...), file("Series", "Book One.docx", append([]string{p5}, book...)...)}, `
= Book One
matter: Front matter [7]
 chapter: Chapter One [8]
 chapter: Chapter Two [7]
= Book Two
 chapter: Chapter One [8]
 chapter: Chapter Two [7]`},
		{"part and chapter folders, a file a scene", []File{
			file("Two Moons/Part One/Chapter 1", "1.docx", p1), file("Two Moons/Part One/Chapter 1", "2.docx", p2),
			file("Two Moons/Part One/Chapter 2", "1.docx", p3), file("Two Moons/Part Two/Chapter 3", "1.docx", p5),
		}, `
= Two Moons
part: Part One [0]
 chapter: Chapter 1 [0]
  scene: 1 [8]
  scene: 2 [7]
 chapter: Chapter 2 [0]
  scene: 1 [8]
part: Part Two [0]
 chapter: Chapter 3 [0]
  scene: 1 [7]`},
		{"a copy and an empty file", []File{file("B", "a.docx", p1), file("B", "b.docx", p1), file("B", "c.docx", "")}, `
= B
 chapter: a [8]
- B/b.docx: same [8]
- B/c.docx: empty [0]`},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := Guess(c.files)
			if bad := Check(l, c.files); len(bad) > 0 {
				t.Errorf("the layout does not hold: %s", strings.Join(bad, "; "))
			}
			if got := shown(l); got != strings.TrimSpace(c.want) {
				t.Errorf("got\n%s\nwant%s", got, c.want)
			}
			counted(t, l, c.files)
		})
	}
}

func TestCheckRefuses(t *testing.T) {
	f := File{ID: "f", Name: "book.docx", Blocks: doc("Chapter One", p1, "Chapter Two", p2)}
	good := Guess([]File{f})
	for name, change := range map[string]func(*Layout){
		"no place":     func(l *Layout) { l.Books[0].Sections = l.Books[0].Sections[:1] },
		"used 2 times": func(l *Layout) { l.Out = []Span{{File: "f", From: 1, To: 2}} },
		"lose text":    func(l *Layout) { l.Books[0].Sections[0].Head = 2 },
		"not in the":   func(l *Layout) { l.Books[0].Sections[0].File = "other" },
		"which has 4":  func(l *Layout) { l.Books[0].Sections[1].To = 9 },
		"no such kind": func(l *Layout) { l.Books[0].Sections[1].Kind = "verse" },
	} {
		l := Guess([]File{f})
		change(&l)
		if got := strings.Join(Check(l, []File{f}), "; "); !strings.Contains(got, name) {
			t.Errorf("%s: %q", name, got)
		}
	}
	if bad := Check(good, []File{f}); len(bad) != 0 {
		t.Errorf("a good layout: %v", bad)
	}
}

func TestNumbers(t *testing.T) {
	for s, want := range map[string]int{"12": 12, "twelve": 12, "Twenty-One": 21, "twenty one": 21, "XIV": 14, "ill": 0, "mix": 0, "one hundred and five": 105, "First": 1, "of": 0, "": 0, "ninety": 90} {
		if got := numberOf(s); got != want {
			t.Errorf("%q is %d, want %d", s, got, want)
		}
	}
	for s, want := range map[string]string{"Chapter 7": "chapter", "chapter ix. The Fall": "chapter", "Chapter and verse": "", "Part One": "part", "Part one of the plan had failed already.": "", "Book Two: Ash": "part", "The Second Part": "", "Second Part": "part", "Prologue": "chapter", "Prologues are hard.": "", "Dedication": "matter", "Scene 3": "scene"} {
		if got, _ := lineKind(s); got != want {
			t.Errorf("%q is %q, want %q", s, got, want)
		}
	}
}

// What a title cannot hold stays in the text: a heading with a tracked
// change, and a paragraph that is only a suggestion.
func TestTrackedChangesStay(t *testing.T) {
	word := func(s string, marks ...string) prosemirror.Node {
		n := prosemirror.Node{Type: "text", Text: s}
		for _, m := range marks {
			n.Marks = append(n.Marks, prosemirror.Mark{Type: m})
		}
		return n
	}
	f := File{ID: "f1", Name: "Book.docx", Blocks: []prosemirror.Node{
		{Type: "heading", Attrs: map[string]any{"level": 1}, Content: []prosemirror.Node{word("Chapter One")}},
		{Type: "paragraph", Content: []prosemirror.Node{word("It was late.")}},
		{Type: "paragraph", Content: []prosemirror.Node{word("Very late.", "insertion")}},
		{Type: "heading", Attrs: map[string]any{"level": 1}, Content: []prosemirror.Node{word("Chapter Two"), word(" Again", "insertion")}},
		{Type: "paragraph", Content: []prosemirror.Node{word("It was early.")}},
	}}
	l := Guess([]File{f})
	if p := Check(l, []File{f}); len(p) > 0 {
		t.Fatal(p)
	}
	s := l.Books[0].Sections
	if len(s) != 2 || len(Blocks(s[0], f)) != 2 || s[1].Title != "Chapter Two" || len(Blocks(s[1], f)) != 2 {
		t.Fatalf("%+v", s)
	}
}
