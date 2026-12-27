package gamebuild

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"

	gamerepo "github.com/SgtFlame/foundation/backend/features/game/repo"
)

// passage is a piece of a design text: what stands under one heading, or a
// part of it when that is long.
type passage struct {
	Path     string
	Heading  string // the headings it stands under, outermost first
	Text     string
	From, To int // its lines, from 1
}

const maxPassage = 2400 // characters

var headingLine = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)

// passagesOf cuts a text at its headings, and a long piece between
// paragraphs.
func passagesOf(t gamerepo.Text) []passage {
	var out []passage
	var under [6]string
	var lines []string
	from, size, fenced := 1, 0, false
	end := func(to int) {
		text := strings.TrimRight(strings.Join(lines, "\n"), "\n ")
		if strings.TrimSpace(text) != "" {
			var h []string
			for _, u := range under {
				if u != "" {
					h = append(h, u)
				}
			}
			out = append(out, passage{Path: t.Path, Heading: strings.Join(h, " › "), Text: text, From: from, To: to})
		}
		lines, from, size = nil, to+1, 0
	}
	for i, l := range strings.Split(strings.ReplaceAll(t.Content, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fenced = !fenced
		}
		if m := headingLine.FindStringSubmatch(l); m != nil && !fenced {
			end(i)
			under[len(m[1])-1] = m[2]
			for d := len(m[1]); d < len(under); d++ {
				under[d] = ""
			}
		} else if size > maxPassage || size > maxPassage/2 && strings.TrimSpace(l) == "" {
			end(i)
		}
		lines = append(lines, l)
		size += len(l) + 1
	}
	end(from + len(lines) - 1)
	return out
}

func wordsOf(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// common are words that say nothing of what is looked for.
var common = map[string]bool{"the": true, "and": true, "for": true, "are": true, "was": true, "who": true, "what": true, "that": true, "with": true, "does": true, "how": true, "his": true, "her": true, "its": true, "they": true, "this": true, "from": true}

// find are the passages that say most about words, best first: a rare word
// counts more than a common one, and one in a heading or a file's name more
// than one in the text.
func find(all []passage, words string, limit int) []passage {
	var want []string
	for _, w := range wordsOf(words) {
		if len([]rune(w)) > 2 && !common[w] && !slices.Contains(want, w) {
			want = append(want, w)
		}
	}
	if len(want) == 0 {
		return nil
	}
	// A word is found in one that begins with it, so farm finds farmhouse;
	// a plural's s is left off
	has := func(in []string, w string) float64 {
		n := 0.0
		if s := strings.TrimSuffix(w, "s"); len(s) > 2 {
			w = s
		}
		for _, x := range in {
			if strings.HasPrefix(x, w) {
				n++
			}
		}
		return n
	}
	type counted struct {
		p     passage
		n     []float64
		score float64
	}
	in := make([]float64, len(want))
	rows := make([]counted, 0, len(all))
	for _, p := range all {
		text, head := wordsOf(p.Text), wordsOf(p.Heading+" "+p.Path)
		c := counted{p: p, n: make([]float64, len(want))}
		for i, w := range want {
			c.n[i] = has(text, w) + 3*has(head, w)
			if c.n[i] > 0 {
				in[i]++
			}
		}
		rows = append(rows, c)
	}
	for r := range rows {
		for i, n := range rows[r].n {
			if n > 0 {
				rows[r].score += math.Log(1+float64(len(all))/in[i]) * (1 + math.Log(n)/2)
			}
		}
	}
	slices.SortStableFunc(rows, func(a, b counted) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return 0
	})
	var out []passage
	for _, c := range rows {
		if c.score == 0 || len(out) == limit {
			break
		}
		out = append(out, c.p)
	}
	return out
}
