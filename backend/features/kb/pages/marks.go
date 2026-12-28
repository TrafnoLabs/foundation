package pages

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
)

// token is a word on a page. One broken over two lines is two of them, the
// first with joins.
type token struct {
	page, line int // from 0
	text       string
	box        pdfread.Box
	joins      bool
}

// tokensOf are a page's words in reading order.
func tokensOf(n int, p pdfread.Page, from, to int) (out []token) {
	for i := max(from, 0); i <= to && i < len(p.Lines); i++ {
		l := p.Lines[i]
		runes := []rune(l.Text)
		for k, w := range l.Words {
			if w[0] < 0 || w[0] >= len(runes) {
				continue
			}
			end := w[0]
			for end < len(runes) && !unicode.IsSpace(runes[end]) {
				end++
			}
			if end > w[0] {
				out = append(out, token{page: n, line: i, text: string(runes[w[0]:end]), box: w.Box(), joins: l.Joins && k == len(l.Words)-1})
			}
		}
	}
	return out
}

// marksOf are the places of words, those beside each other on a line as one.
func marksOf(tokens []token) []volumeservice.Mark {
	out := []volumeservice.Mark{}
	for i, t := range tokens {
		if i > 0 && tokens[i-1].page == t.page && tokens[i-1].line == t.line {
			m := &out[len(out)-1]
			m.Box = [4]int{min(m.Box[0], t.box[0]), min(m.Box[1], t.box[1]), max(m.Box[2], t.box[2]), max(m.Box[3], t.box[3])}
			continue
		}
		out = append(out, volumeservice.Mark{Page: t.page + 1, Box: t.box})
	}
	return out
}

// flat is words as one text to look in, with where each starts.
type flat struct {
	text   string
	starts []int
}

// flatten joins the words with a space between two, or with none and only
// their letters and digits, all in lower case.
func flatten(tokens []token, letters bool) flat {
	var b strings.Builder
	f := flat{starts: make([]int, len(tokens))}
	for i, t := range tokens {
		f.starts[i] = b.Len()
		if letters {
			b.WriteString(lettersOf(t.text))
			continue
		}
		b.WriteString(strings.ToLower(t.text))
		if !t.joins {
			b.WriteByte(' ')
		}
	}
	f.text = b.String()
	return f
}

func lettersOf(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// at are the words from and to that hold the text from a to b.
func (f flat) at(a, b int) (from, to int) {
	for i, s := range f.starts {
		if s <= a {
			from = i
		}
		if s < b {
			to = i
		}
	}
	return from, to
}

// MaxFound is the most places Find gives.
const MaxFound = 500

// find are the places query is at, in any case and over the end of a line,
// each as the marks of its words.
func find(d pdfread.Doc, query string) (out [][]volumeservice.Mark, more bool) {
	out = [][]volumeservice.Mark{}
	query = strings.ToLower(strings.Join(strings.Fields(query), " "))
	if query == "" {
		return out, false
	}
	for n, p := range d.Pages {
		tokens := tokensOf(n, p, 0, len(p.Lines))
		f := flatten(tokens, false)
		for at := 0; ; {
			i := strings.Index(f.text[at:], query)
			if i < 0 {
				break
			}
			if len(out) == MaxFound {
				return out, true
			}
			from, to := f.at(at+i, at+i+len(query))
			out = append(out, marksOf(tokens[from:to+1]))
			at += i + len(query)
		}
	}
	return out, false
}

// passage are the words of the lines from and to of a file's text (from 1),
// nil when those lines do not hold what starts says, wherever else in the
// file it is: a file may have been replaced since it was cited.
func passage(d pdfread.Doc, scans map[int]string, from, to int, starts string) []token {
	_, _, origins := textOf(d, scans)
	take := func(from, to int) (out []token) {
		for _, o := range origins[max(from, 1)-1 : min(max(to, 0), len(origins))] {
			if o.page > 0 {
				out = append(out, tokensOf(o.page-1, d.Pages[o.page-1], o.from, o.to)...)
			}
		}
		return out
	}
	if from > len(origins) || from > to {
		return nil
	}
	return placed(take(from, to), func() []token { return take(1, len(origins)) }, starts)
}

// scanned is the page, from 1, that a passage a model read from a scan is on,
// 0 when it is on none: where its words are there is not known.
func scanned(d pdfread.Doc, scans map[int]string, from int, starts string) int {
	kept, _, _ := textOf(d, scans)
	var b strings.Builder
	at := make([]int, len(d.Pages)) // where each page's letters start
	cited := 0                      // the page the lines are of
	for n := range d.Pages {
		at[n] = b.Len()
		if n < len(kept.Pages) && kept.Pages[n] <= from {
			cited = n
		}
		if text, ok := scans[n+1]; ok {
			b.WriteString(lettersOf(text))
			continue
		}
		for _, l := range d.Pages[n].Lines {
			b.WriteString(lettersOf(l.Text))
		}
	}
	pageOf := func(i int) (page int) {
		for n, start := range at {
			if start <= i {
				page = n
			}
		}
		return page
	}
	page, want := cited, lettersOf(strings.TrimSuffix(starts, "…"))
	if want != "" && len(at) > 0 {
		if i := strings.Index(b.String()[at[cited]:], want); i < 0 || pageOf(at[cited]+i) != cited {
			i = strings.Index(b.String(), want)
			if i < 0 || utf8.RuneCountInString(want) < 40 {
				return 0
			}
			page = pageOf(i)
		}
	}
	if _, ok := scans[page+1]; !ok {
		return 0
	}
	return page + 1
}

// placed are the words cited when they hold what starts says, else those of
// the whole file that do, nil when there are none.
func placed(cited []token, all func() []token, starts string) []token {
	want := lettersOf(strings.TrimSuffix(starts, "…"))
	if want == "" || strings.Contains(flatten(cited, true).text, want) {
		return cited
	}
	if utf8.RuneCountInString(want) < 40 {
		return nil // too little to tell it from another place
	}
	tokens := all()
	f := flatten(tokens, true)
	i := strings.Index(f.text, want)
	if i < 0 {
		return nil
	}
	a, b := f.at(i, i+len(want))
	return tokens[a : b+1]
}

// sentences are where each sentence of the words ends, the word after its
// last. A heading and a paragraph end one too.
// apart tells whether what follows a word on another line of its page begins
// something else.
func sentences(tokens []token, apart func(t, next token) bool) (ends []int) {
	for i, t := range tokens {
		if i+1 == len(tokens) {
			return append(ends, i+1)
		}
		next := tokens[i+1]
		if t.page == next.page && t.line != next.line && apart(t, next) {
			ends = append(ends, i+1)
			continue
		}
		last := strings.TrimRight(t.text, `"')]”’»`)
		if last == "" || !strings.ContainsRune(".!?;。！？", []rune(last)[len([]rune(last))-1]) {
			continue
		}
		first, _ := utf8.DecodeRuneInString(strings.TrimLeft(next.text, `"'([“‘«`))
		// "No. 7" goes on; "Smith v. Jones" is cut, and then only half of it
		// is marked
		if unicode.IsDigit(first) && len(lettersOf(last)) > 3 || !unicode.IsDigit(first) && !unicode.IsLower(first) {
			ends = append(ends, i+1)
		}
	}
	return ends
}

// stem is what two forms of a word share, near enough: notice and notices.
func stem(word string) string {
	r := []rune(lettersOf(word))
	if len(r) > 6 && !unicode.IsDigit(r[0]) {
		r = r[:6]
	} else if len(r) > 3 && r[len(r)-1] == 's' {
		r = r[:len(r)-1]
	}
	return string(r)
}

// Of a claim's words, by how telling each is, a sentence must hold this much
// to be the one that is marked.
const enough = 0.4

// sentenceFor is the sentence of a passage that says what claim does, nil
// when none clearly does. It goes by the words they share, a word that is in
// every sentence telling little: no model is asked, and when unsure the
// whole passage is what is marked.
func sentenceFor(tokens []token, apart func(t, next token) bool, claim string) []token {
	wanted := map[string]int{}
	for _, w := range strings.Fields(claim) {
		s := stem(w)
		switch {
		case s != "" && unicode.IsDigit([]rune(s)[0]):
			wanted[s] = 2 // a figure or a date tells more
		case utf8.RuneCountInString(s) > 3: // "the" and "may" are everywhere
			wanted[s] = 1
		}
	}
	type one struct {
		from, to int
		has      map[string]bool
	}
	var all []one
	in, from := map[string]int{}, 0
	for _, to := range sentences(tokens, apart) {
		s := one{from, to, map[string]bool{}}
		word := ""
		for _, t := range tokens[from:to] {
			word += t.text
			if t.joins {
				continue
			}
			if w := stem(word); wanted[w] > 0 && !s.has[w] {
				s.has[w] = true
				in[w]++
			}
			word = ""
		}
		all = append(all, s)
		from = to
	}
	var whole float64
	for w := range wanted {
		whole += 1 / float64(max(in[w], 1))
	}
	var best one
	var most float64
	for _, s := range all {
		var has float64
		var words int
		for w := range s.has {
			has += 1 / float64(in[w])
			words += wanted[w]
		}
		if words >= 3 && has > most {
			best, most = s, has
		}
	}
	if whole == 0 || most/whole < enough {
		return nil
	}
	return tokens[best.from:best.to]
}
