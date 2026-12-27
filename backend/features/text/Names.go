package text

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// NamePair is two names too alike to tell apart on the page (forge
// 35f-3), with why.
type NamePair struct {
	A, B string
	Why  string
}

// foldName is a name lower-cased without accents, spaces or punctuation.
func foldName(s string) []rune {
	var out []rune
	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			out = append(out, unicode.ToLower(r))
		}
	}
	return out
}

func editDistance(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// Alike says why two names are too alike to tell apart, empty when they
// are not: one or two letters apart for their length (one under seven
// letters, two from seven), or one the other's start (Kael and Kaelen),
// ignoring case and accents. A name is not alike to itself.
func Alike(x, y string) string {
	a, b := foldName(x), foldName(y)
	short := min(len(a), len(b))
	if short < 3 || string(a) == string(b) {
		return ""
	}
	limit := 1
	if short >= 7 {
		limit = 2
	}
	switch d := editDistance(a, b); {
	case d == 1:
		return "one letter apart"
	case d <= limit:
		return "two letters apart"
	case short >= 4 && (strings.HasPrefix(string(a), string(b)) || strings.HasPrefix(string(b), string(a))):
		return "one begins the other"
	}
	return ""
}

// SimilarNames are the pairs of names that are Alike, each pair once, in
// the names' order; the same name twice is not a pair.
func SimilarNames(names []string) []NamePair {
	var out []NamePair
	seen := map[string]bool{}
	var kept []string
	for _, n := range names {
		n = strings.TrimSpace(n)
		if k := string(foldName(n)); !seen[k] {
			seen[k] = true
			kept = append(kept, n)
		}
	}
	for i, a := range kept {
		for _, b := range kept[i+1:] {
			if why := Alike(a, b); why != "" {
				out = append(out, NamePair{A: a, B: b, Why: why})
			}
		}
	}
	return out
}
