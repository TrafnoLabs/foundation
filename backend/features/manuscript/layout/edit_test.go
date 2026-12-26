package layout

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

func editFiles() []File {
	return []File{
		{ID: "a", Name: "The Quay.docx", Blocks: doc("H1 Chapter One", p1, "* * *", p2, "H1 Chapter Two", p3, "", "* * *", p4)},
		{ID: "b", Name: "The Wall.docx", Blocks: doc("H1 Prologue", p5, "H1 Chapter One", p2, p1)},
		{ID: "n", Name: "notes.txt", Blocks: doc(p3, "Ask about the wall.")},
	}
}

func TestEdit(t *testing.T) {
	files := editFiles()
	l := Guess(files)
	do := func(c Change) {
		t.Helper()
		got, bad := Edit(l, c)
		if bad != "" {
			t.Fatalf("%+v: %s", c, bad)
		}
		if bad := Check(got, files); len(bad) != 0 {
			t.Fatalf("%+v: %v\n%s", c, bad, shown(got))
		}
		Fill(&got, files)
		l = got
	}
	if at := shown(l); !strings.HasPrefix(at, "= The Quay\n chapter: Chapter One") {
		t.Fatalf("the start: %s", at)
	}
	before := l
	kept := shown(before)
	do(Change{Action: EditBook, Book: 0, Value: "Quayside"})
	last := len(l.Books[0].Sections) - 1
	words := l.Books[0].Sections[last].Words + l.Books[0].Sections[last-1].Words
	do(Change{Action: EditJoin, Book: 0, Section: last})
	if s := l.Books[0].Sections[last-1]; s.Words != words {
		t.Fatalf("joined, %d words of %d", s.Words, words)
	}
	do(Change{Action: EditTitle, Book: 1, Section: 1, Value: "Chapter One: The Wall"})
	if s := l.Books[1].Sections[1]; s.Head != 1 {
		t.Fatalf("a longer title keeps its heading out of the text: %+v", s)
	}
	do(Change{Action: EditTitle, Book: 1, Section: 1, Value: "The Wall"})
	if s := l.Books[1].Sections[1]; s.Head != 0 {
		t.Fatalf("the heading no title says is lost: %+v", s)
	}
	do(Change{Action: EditUp, Book: 1, Section: 1})
	do(Change{Action: EditKind, Book: 1, Section: 1, Value: "matter"})
	do(Change{Action: EditOut, Book: 1, Section: 0})
	do(Change{Action: EditOut, Book: 1, Section: 0}) // and the book is gone
	if len(l.Books) != 1 || len(l.Out) != 3 {
		t.Fatalf("a book left out: %s", shown(l))
	}
	if _, bad := Edit(l, Change{Action: EditOut, Book: 0, Section: 0, File: "a", From: 99}); bad == "" {
		t.Fatal("a section that is not there any more is left out")
	}
	if _, bad := Edit(l, Change{Action: EditBack, Book: 0, Section: 0, File: "a", From: 99, Value: "Notes"}); bad == "" {
		t.Fatal("something else is put back")
	}
	do(Change{Action: EditBack, Book: 0, Section: 0, File: l.Out[0].File, From: l.Out[0].From, Value: "Notes"})
	if shown(before) != kept {
		t.Fatalf("a change reached the layout it was given:\n%s", shown(before))
	}
	for want, c := range map[string]Change{
		"directly follows": {Action: EditJoin, Section: 0}, "at the end": {Action: EditUp, Section: 0},
		"no such change": {Action: "burn"}, "is a part": {Action: EditKind, Value: "verse"},
		"any more": {Action: EditTitle, Book: 7}, "section is not": {Action: EditOut, Section: 99}, "left out any more": {Action: EditBack, Section: 9},
	} {
		if got, bad := Edit(l, c); !strings.Contains(bad, want) || !reflect.DeepEqual(got.Books, l.Books) {
			t.Errorf("%+v: %q", c, bad)
		}
	}
}

// Whatever an author presses, in whatever order, no word loses its place.
func TestEditsKeepEveryWord(t *testing.T) {
	files := editFiles()
	r := rand.New(rand.NewPCG(1, 2))
	actions := []string{EditBook, EditTitle, EditKind, EditJoin, EditUp, EditDown, EditOut, EditBack}
	values := []string{"", "Chapter One", "The Wall", "part", "chapter", "scene", "matter"}
	done := 0
	for range 100 {
		l := Guess(files)
		for range 40 {
			got, bad := Edit(l, Change{Action: actions[r.IntN(len(actions))], Book: r.IntN(3), Section: r.IntN(6), Value: values[r.IntN(len(values))]})
			if bad != "" {
				continue
			}
			if wrong := Check(got, files); len(wrong) != 0 {
				t.Fatalf("%v\nfrom %s\nto %s", wrong, shown(l), shown(got))
			}
			l = got
			done++
		}
	}
	if done < 1000 {
		t.Fatalf("only %d changes were made", done)
	}
}
