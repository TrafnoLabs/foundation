package layout

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// written is a chapter's worth of paragraphs nobody else has.
func written(seed uint64, paragraphs int) []string {
	r := rand.New(rand.NewPCG(seed, 81))
	words := strings.Fields("ferry wall quay harbour tide lamp rope salt winter letter coat door hand river stone gull bread fire road captain daughter night morning boat window smoke bell the a of and to in was had with on under against before after no one she he they their never again")
	out := make([]string, paragraphs)
	for i := range out {
		p := make([]string, 30)
		for j := range p {
			p[j] = words[r.IntN(len(words))]
		}
		out[i] = strings.ToUpper(p[0][:1]) + p[0][1:] + " " + strings.Join(p[1:], " ") + "."
	}
	return out
}

func lines(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// A folder with a book whole and in parts makes one book, of the parts.
func TestWholeAndParts(t *testing.T) {
	h := func(s string) []string { return []string{"H1 " + s} }
	c := func(s string) []string { return []string{"H2 " + s} }
	a, b, d, e := written(1, 4), written(2, 4), written(3, 4), written(4, 4)
	f, g := written(5, 4), written(6, 4)
	one, two, three := lines(c("The Quay"), a, c("The Wall"), b), lines(c("The Thaw"), d, c("The Letter"), e), lines(c("The Road"), f, c("Home"), g)
	all := lines(h("Part One: Ice"), one, h("Part Two: Thaw"), two, h("Part Three: Road"), three)
	file := func(name string, l ...[]string) File {
		return File{ID: name, Folder: "Series/The Tally", Name: name + ".docx", Blocks: doc(lines(l...)...)}
	}
	in := func(folder string, f File) File { f.Folder = folder; return f }
	extra := []string{"She kept the tenth boat's number to herself, and told nobody on the wall of it."}
	inParts := `
= The Tally
part: Part 1 - Ice [0]
 chapter: The Quay [120]
 chapter: The Wall [120]
part: Part 2 - Thaw [0]
 chapter: The Thaw [120]
 chapter: The Letter [120]
part: Part 3 - Road [0]
 chapter: The Road [120]
 chapter: Home [120]
`
	for _, x := range []struct {
		name  string
		files []File
		want  string
		say   string
	}{
		{"three parts and all of them", []File{file("The Tally", all), file("Part 1 - Ice", one), file("Part 2 - Thaw", two), file("Part 3 - Road", three)},
			inParts + "- The Tally: whole [740]", "all it says is in the parts"},
		{"the parts in a folder below", []File{in("Series", file("The Tally", all)), file("Part 1 - Ice", one), file("Part 2 - Thaw", two), file("Part 3 - Road", three)},
			inParts + "- The Tally: whole [740]", ""},
		{"two drafts of the whole", []File{file("The Tally", all), file("The Tally v1", all[:len(all)-3]), file("Part 1 - Ice", one), file("Part 2 - Thaw", two), file("Part 3 - Road", three)},
			inParts + "- The Tally v1: whole [650]\n- The Tally: whole [740]", ""},
		{"the parts were written on since, and lost a paragraph", []File{
			file("The Tally", h("Part One: Ice"), c("The Quay"), a, extra, c("The Wall"), b, h("Part Two: Thaw"), two), file("Part 1 - Ice", c("The Quay"), a, written(9, 2), c("The Wall"), b), file("Part 2 - Thaw", two)}, `
= The Tally
part: Part 1 - Ice [0]
 chapter: The Quay [180]
 chapter: The Wall [120]
part: Part 2 - Thaw [0]
 chapter: The Thaw [120]
 chapter: The Letter [120]
- The Tally: whole [510]`, "16 words are in none of the parts, in “The Quay”"},
		{"a part with no file of its own", []File{file("The Tally", all), file("Part 1 - Ice", one), file("Part 3 - Road", three)}, `
= The Tally
part: Part 1 - Ice [0]
 chapter: The Quay [120]
 chapter: The Wall [120]
part: Part Two: Thaw [0]
 chapter: The Thaw [120]
 chapter: The Letter [120]
part: Part 3 - Road [0]
 chapter: The Road [120]
 chapter: Home [120]
- The Tally: whole [247]
- The Tally: whole [246]`, ""},
		{"a part written anew", []File{file("The Tally", all), file("Part 1 - Ice", one), file("Part 2 - Thaw", c("Meltwater"), written(20, 4)), file("Part 3 - Road", three)}, `
= The Tally
part: Part 1 - Ice [0]
 chapter: The Quay [120]
 chapter: The Wall [120]
part: Part 2 - Thaw [0]
 chapter: Meltwater [120]
part: Part 3 - Road [0]
 chapter: The Road [120]
 chapter: Home [120]
- The Tally: whole [740]`, "240 words are in none of the parts, in “The Thaw” and “The Letter”"},
		{"chapters with names alone, in the order of the whole", []File{
			file("The Tally", c("The Quay"), a, c("The Wall"), b, c("Ashes"), d, c("Home"), g), file("Ashes", d), file("Home", g), file("The Quay", a), file("The Wall", b)}, `
= The Tally
 chapter: The Quay [120]
 chapter: The Wall [120]
 chapter: Ashes [120]
 chapter: Home [120]
- The Tally: whole [486]`, ""},
		{"parts whose names say nothing, in the order of the whole", []File{file("The Tally", all), file("a", h("Part Two"), two), file("b", h("Part One"), one)}, `
= The Tally
part: Part One [0]
 chapter: The Quay [120]
 chapter: The Wall [120]
part: Part Two [0]
 chapter: The Thaw [120]
 chapter: The Letter [120]
part: Part Three: Road [0]
 chapter: The Road [120]
 chapter: Home [120]
- The Tally: whole [494]`, ""},
		{"two books, whole and in parts, in one folder", []File{in("Harbour", file("The Tally", all)), in("Harbour", file("Tally part 1", one)), in("Harbour", file("Tally part 2", two, three)),
			in("Harbour", file("The Sluice", c("Low"), written(31, 4), c("High"), written(35, 4), c("Gone"), written(33, 4))),
			in("Harbour", file("Sluice part 1", c("Low"), written(31, 4))), in("Harbour", file("Sluice part 2", c("High"), written(35, 4), c("Gone"), written(33, 4)))}, `
= The Sluice
 chapter: Low [120]
 chapter: High [120]
 chapter: Gone [120]
= The Tally
 chapter: The Quay [120]
 chapter: The Wall [120]
 chapter: The Thaw [120]
 chapter: The Letter [120]
 chapter: The Road [120]
 chapter: Home [120]
- The Sluice: whole [363]
- The Tally: whole [740]`, ""},
		{"a prologue that only the whole has", []File{file("The Tally", []string{"C The Tally", "C by Ruth Vale"}, h("Prologue"), g[:2], h("Part One: Ice"), one, h("Part Two: Thaw"), two), file("Part 1 - Ice", one), file("Part 2 - Thaw", two)}, `
= The Tally
 chapter: Prologue [60]
part: Part 1 - Ice [0]
 chapter: The Quay [120]
 chapter: The Wall [120]
part: Part 2 - Thaw [0]
 chapter: The Thaw [120]
 chapter: The Letter [120]
- The Tally: whole [5]
- The Tally: whole [494]`, ""},
		{"parts named for the book, which the whole has names for", []File{file("The Tally", all), file("Tally pt 1", one), file("Tally pt 2 new", two), file("Tally pt 3", three)}, `
= The Tally
part: Part One: Ice [0]
 chapter: The Quay [120]
 chapter: The Wall [120]
part: Part Two: Thaw [0]
 chapter: The Thaw [120]
 chapter: The Letter [120]
part: Part Three: Road [0]
 chapter: The Road [120]
 chapter: Home [120]
- The Tally: whole [740]`, "all it says is in the parts"},
		{"three novels and one file of all", []File{in("Set", file("The Set", all)), in("Set", file("Book One", one)), in("Set", file("Book Two", two)), in("Set", file("Book Three", three))}, `
= Book One
 chapter: The Quay [120]
 chapter: The Wall [120]
= Book Two
 chapter: The Thaw [120]
 chapter: The Letter [120]
= Book Three
 chapter: The Road [120]
 chapter: Home [120]
- The Set: whole [740]`, ""},
		{"a book and one chapter beside it is left to the author", []File{file("The Tally", all), file("Part 2 - Thaw", two)}, `
= The Tally
part: Part One: Ice [0]
 chapter: The Quay [120]
 chapter: The Wall [120]
part: Part Two: Thaw [0]
 chapter: The Thaw [120]
 chapter: The Letter [120]
part: Part Three: Road [0]
 chapter: The Road [120]
 chapter: Home [120]
= The Tally
part: Part 2 - Thaw [0]
 chapter: The Thaw [120]
 chapter: The Letter [120]`, ""},
		{"two books with one epigraph", []File{file("Ash", extra, one), file("Salt", extra, two)}, `
= Ash
matter: Front matter [16]
 chapter: The Quay [120]
 chapter: The Wall [120]
= Salt
matter: Front matter [16]
 chapter: The Thaw [120]
 chapter: The Letter [120]`, ""},
	} {
		t.Run(x.name, func(t *testing.T) {
			l := Guess(x.files)
			if bad := Check(l, x.files); len(bad) > 0 {
				t.Errorf("the layout does not hold: %s", strings.Join(bad, "; "))
			}
			if got := shown(l); got != strings.TrimSpace(x.want) {
				t.Errorf("got\n%s\nwant%s", got, x.want)
			}
			counted(t, l, x.files)
			if x.say != "" && (len(l.Out) != 1 || l.Out[0].Say != x.say) {
				t.Errorf("says %+v, want %q", l.Out, x.say)
			}
			for _, u := range l.Unsure {
				if len(l.Out) > 0 && strings.Contains(u, "much the same") {
					t.Error(u)
				}
			}
		})
	}
}

// A helper that leaves a whole out does not say itself what is lost with it.
func TestPlanWithWhole(t *testing.T) {
	a, b := written(1, 4), written(2, 4)
	files := []File{{ID: "w", Name: "Tally.docx", Blocks: doc(lines([]string{"H1 One"}, a, []string{"H1 Two"}, b, written(3, 1))...)}, {ID: "1", Name: "1.docx", Blocks: doc(a...)}, {ID: "2", Name: "2.docx", Blocks: doc(b...)}}
	l, bad := Arrange(files, Plan{Books: []PlanBook{{Title: "Tally", Files: []PlanFile{{File: "1"}, {File: "2"}}}}, Out: []PlanOut{{File: "w", Why: WhyWhole, Say: "nothing is lost"}}})
	if len(bad) > 0 || l.Out[0].Say != "30 words are in none of the parts, in “Two”" {
		t.Errorf("%v %+v", bad, l.Out)
	}

	// a part with no file of its own comes from the whole, the rest of which
	// is known for what it is
	l, bad = Arrange(files[:2], Plan{Books: []PlanBook{{Title: "Tally", Files: []PlanFile{{File: "1"}, {File: "w", Breaks: []PlanBreak{{At: 0, Kind: BreakOut, Title: "nothing is lost"}, {At: 5, Kind: "chapter"}}}}}}})
	if len(bad) > 0 || len(l.Out) != 1 || l.Out[0].Why != WhyWhole || l.Out[0].Say != "all it says is in the parts" || l.Books[0].Sections[1].Title != "Two" {
		t.Errorf("%v %+v", bad, l)
	}
}
