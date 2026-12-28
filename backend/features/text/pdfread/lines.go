package pdfread

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/klippa-app/go-pdfium/responses"
)

// broken are what the engine gives for the hyphen of a word broken over two
// lines.
func broken(r rune) bool { return r == 0x02 || r == 0xfffe || r == 0xad }

// linesOf puts a page's characters, which the engine gives in reading order
// with the spaces and line ends it worked out, in lines.
func linesOf(chars []*responses.GetPageTextStructuredChar, place func(x, y float64) (int, int)) []Line {
	var out []Line
	var line Line
	var text []rune
	var word *Word
	sizes := map[float64]int{}
	bold := 0
	endWord := func() {
		if word != nil {
			line.Words, word = append(line.Words, *word), nil
		}
	}
	endLine := func(joins bool) {
		endWord()
		if s := strings.TrimRight(string(text), " "); s != "" {
			line.Text, line.Joins = s, joins
			most, n := 0.0, 0
			for size, times := range sizes {
				if n += times; times > sizes[most] || times == sizes[most] && size > most {
					most = size
				}
			}
			line.Size, line.Bold = most, bold*2 > n
			out = append(out, line)
		}
		line, text, bold = Line{}, nil, 0
		clear(sizes)
	}
	box := func(c *responses.GetPageTextStructuredChar) Box {
		x0, y0 := place(c.PointPosition.Left, c.PointPosition.Top)
		x1, y1 := place(c.PointPosition.Right, c.PointPosition.Bottom)
		return Box{min(x0, x1), min(y0, y1), max(x0, x1), max(y0, y1)}
	}
	for i, c := range chars {
		if c.Text == "" {
			continue
		}
		r := []rune(c.Text)[0]
		switch {
		case r == '\r' || r == '\n':
			endLine(false)
			continue
		case broken(r):
			// The engine goes on in the next line without saying so; a soft
			// hyphen inside a line is not drawn
			if word == nil || endsLine(chars[i+1:], *word, box) {
				endLine(word != nil)
			}
			continue
		case unicode.IsSpace(r):
			endWord()
			if len(text) > 0 && text[len(text)-1] != ' ' {
				text = append(text, ' ')
			}
			continue
		}
		at := box(c)
		if at[0] >= Scale || at[1] >= Scale || at[2] <= 0 || at[3] <= 0 {
			continue // outside the page, such as what a printer notes there
		}
		at = Box{within(at[0]), within(at[1]), within(at[2]), within(at[3])}
		if word == nil {
			word = &Word{len(text), at[0], at[1], at[2], at[3]}
		} else if at[2] > at[0] || at[3] > at[1] {
			word[1], word[2], word[3], word[4] = min(word[1], at[0]), min(word[2], at[1]), max(word[3], at[2]), max(word[4], at[3])
		}
		if f := c.FontInformation; f != nil && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			sizes[round(f.RenderedSize)]++
			if f.Weight >= 600 || strings.Contains(strings.ToLower(f.Name), "bold") {
				bold++
			}
		}
		if !unicode.IsControl(r) || r == 0 {
			text = append(text, r)
		} else {
			text = append(text, unicode.ReplacementChar) // a letter that is none, counted by count
		}
	}
	endLine(false)
	return out
}

// endsLine is whether what comes after a word is no longer beside it.
func endsLine(chars []*responses.GetPageTextStructuredChar, word Word, box func(*responses.GetPageTextStructuredChar) Box) bool {
	for _, c := range chars {
		switch c.Text {
		case "", " ":
			continue
		case "\r", "\n":
			return true
		}
		next, at := box(c), word.Box()
		beside := next[1] < at[3] && next[3] > at[1] && next[2] > at[0]
		upright := next[0] < at[2] && next[2] > at[0] && next[1] >= at[1] && at[3]-at[1] > 3*(at[2]-at[0])
		return !beside && !upright
	}
	return true
}

type counted struct{ all, letters, bad, inWords int }

// count is what a page's characters are.
func count(lines []Line) (n counted) {
	for _, l := range lines {
		for _, w := range strings.Fields(l.Text) {
			run := 0
			for _, r := range w {
				n.all++
				switch {
				case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
					n.letters++
					run++
				case r == unicode.ReplacementChar || unicode.Is(unicode.Co, r) || !unicode.IsGraphic(r) && !unicode.Is(unicode.Cf, r):
					n.bad++
				}
			}
			if run >= 3 || run > 0 && wide(w) {
				n.inWords += run
			}
		}
	}
	return n
}

// wide is a word of a script written without spaces.
func wide(w string) bool {
	return strings.ContainsFunc(w, func(r rune) bool {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Thai)
	})
}

// nonsense is whether a page's letters are not the ones it shows: its fonts
// do not say which they are.
func (n counted) nonsense() bool {
	if n.all < 20 {
		return false
	}
	return n.bad*5 > n.all || n.all > 400 && n.letters*4 < n.all && n.inWords*10 < n.all
}

// plain is text without the characters that show nothing.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) && r != unicode.ReplacementChar && r != 0xfeff {
			return r
		}
		return -1
	}, strings.ToValidUTF8(s, ""))
}

// finish does what needs all the pages: a line repeated at the top or bottom
// of most of them goes, and headings are found.
func finish(d *Doc) {
	repeated(d.Pages)
	if listed(d) < 3 {
		headings(d.Pages)
	}
	for i := range d.Pages {
		for j := range d.Pages[i].Lines {
			l := &d.Pages[i].Lines[j]
			if strings.ContainsRune(l.Text, unicode.ReplacementChar) {
				l.Text = strings.ReplaceAll(l.Text, string(unicode.ReplacementChar), "?") // as long as before, for Words
			}
		}
	}
}

// edge is how many lines at the top and at the bottom of a page may be a
// running title or a page's number.
const edge = 2

var number = regexp.MustCompile(`\d+`)

// runs are what a line may be repeated as on page n: itself, and, where it
// holds a number that may count the pages, itself with how far that number is
// from n. A sum at the foot of each page is so never taken for one.
func runs(s string, n int) []string {
	s = strings.ToLower(strings.TrimSpace(s))
	if !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return []string{""} // an ornament, whichever
	}
	out := []string{s}
	for _, at := range number.FindAllStringIndex(s, 4) {
		if v, err := strconv.Atoi(s[at[0]:at[1]]); err == nil {
			out = append(out, fmt.Sprintf("%s\x00%d\x00%s", s[:at[0]], v-n, s[at[1]:]))
		}
	}
	return out
}

// repeated takes out running titles and page numbers.
func repeated(pages []Page) {
	edges := func(p Page) []int {
		type at struct{ i, top int }
		var ys []at
		for i, l := range p.Lines {
			ys = append(ys, at{i, l.Box()[1]})
		}
		sortBy(ys, func(a at) int { return a.top })
		var out []int
		for i, y := range ys {
			if i < edge || i >= len(ys)-edge {
				out = append(out, y.i)
			}
		}
		return out
	}
	// On the left and the right pages of a book they differ, so a third of
	// the pages is most
	seen, texts := map[string]int{}, 0
	for n, p := range pages {
		if p.Kind != Text || len(p.Lines) == 0 {
			continue
		}
		texts++
		on := map[string]bool{}
		for _, i := range edges(p) {
			for _, k := range runs(p.Lines[i].Text, n) {
				on[k] = true
			}
		}
		for k := range on {
			seen[k]++
		}
	}
	if texts < 4 {
		return
	}
	for n := range pages {
		p := &pages[n]
		drop := map[int]bool{}
		for _, i := range edges(*p) {
			for _, k := range runs(p.Lines[i].Text, n) {
				if times := seen[k]; times >= 3 && times*3 >= texts {
					drop[i] = true
				}
			}
		}
		if len(drop) == 0 || len(drop) == len(p.Lines) {
			continue
		}
		kept := p.Lines[:0]
		for i, l := range p.Lines {
			if !drop[i] {
				kept = append(kept, l)
			}
		}
		p.Lines = kept
	}
}

// listed marks the lines the file's own contents name, and counts them.
func listed(d *Doc) (found int) {
	fold := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, s)
	}
	for _, e := range d.Outline {
		if e.Page >= len(d.Pages) {
			continue
		}
		want := fold(e.Title)
		if want == "" {
			continue
		}
		lines := d.Pages[e.Page].Lines
	from:
		for i := range lines {
			// The title may go on over a few lines
			got := ""
			for j := i; j < len(lines) && j < i+4; j++ {
				got += fold(lines[j].Text)
				if got == "" || !strings.HasPrefix(want, got) && !strings.HasSuffix(got, want) {
					break
				}
				if strings.HasSuffix(got, want) && len(got) <= len(want)+8 { // "3.1 " before it
					for k := i; k <= j; k++ {
						lines[k].Heading = min(e.Level, 6)
					}
					found++
					break from
				}
			}
		}
	}
	return found
}

// headings marks lines clearly larger than, or larger and bold beside, the text around them.
func headings(pages []Page) {
	weight, total := map[float64]int{}, 0
	for _, p := range pages {
		for _, l := range p.Lines {
			weight[l.Size] += len(l.Text)
			total += len(l.Text)
		}
	}
	if total < 400 {
		return // too little to tell
	}
	body, most := 0.0, 0
	for size, n := range weight {
		if n > most || n == most && size < body {
			body, most = size, n
		}
	}
	is := func(l Line) bool {
		return l.Heading == 0 && (l.Size >= body*1.3 || l.Bold && l.Size >= body*1.1) && len(l.Text) <= 150 && letters(l.Text) >= 3
	}
	sizes, n, lines := map[float64]int{}, 0, 0
	for _, p := range pages {
		for _, l := range p.Lines {
			lines++
			if is(l) {
				sizes[l.Size]++
				n++
			}
		}
	}
	if n*5 > lines {
		return // a poster, not a text with headings
	}
	var order []float64
	for s := range sizes {
		order = append(order, s)
	}
	slices.SortFunc(order, func(a, b float64) int {
		if a > b {
			return -1
		}
		return 1
	})
	for i := range pages {
		for j := range pages[i].Lines {
			if l := &pages[i].Lines[j]; is(*l) {
				l.Heading = min(slices.Index(order, l.Size)+1, 4)
			}
		}
	}
}

func letters(s string) (n int) {
	for _, r := range s {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

func within(v int) int { return min(max(v, 0), Scale) }

func round(v float64) float64 { return math.Round(v*10) / 10 }

func sortBy[T any](s []T, key func(T) int) {
	slices.SortStableFunc(s, func(a, b T) int { return key(a) - key(b) })
}
