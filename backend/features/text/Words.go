package text

import (
	"strings"
	"unicode"
)

// CountWords counts a text's words as a word processor and an editor do
// (forge 81a-1): what stands between white space or a dash (an em or en
// dash, or two or more hyphens) and holds a letter or a digit. A hyphenated
// word, one with an apostrophe, a number with its separators (3,000 or
// 10:30) and an abbreviation (e.g.) are one word each; an ellipsis parts
// two words with no space between them. Chinese and Japanese characters,
// written without spaces, count one each.
func CountWords(s string) int {
	n := 0
	word := false // the word being read holds a letter or a digit
	end := func() {
		if word {
			n++
		}
		word = false
	}
	s = strings.ReplaceAll(s, "...", "…")
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana):
			end()
			n++
		case unicode.IsSpace(r), r == '—', r == '–' && !digits(rs, i), r == '…', r == '\u200b':
			end()
		case r == '-' && (i+1 < len(rs) && rs[i+1] == '-' || i > 0 && rs[i-1] == '-'):
			end()
		case unicode.IsLetter(r), unicode.IsDigit(r):
			word = true
		}
	}
	end()
	return n
}

// digits tells whether a dash stands between two digits: 1914–1918 is one
// word, as 1914-1918 is.
func digits(rs []rune, i int) bool {
	return i > 0 && i+1 < len(rs) && unicode.IsDigit(rs[i-1]) && unicode.IsDigit(rs[i+1])
}
