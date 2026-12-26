package layout

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/manuscript"
)

// What a line of text says it is.

var ones = strings.Fields("zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen")
var tens = strings.Fields("twenty thirty forty fifty sixty seventy eighty ninety")
var ordinals = strings.Fields("zeroth first second third fourth fifth sixth seventh eighth ninth tenth eleventh twelfth")

// numberOf reads a number a writer may use: 12, twelve, twenty-one, XII or
// (for parts) first. Not a number is 0.
func numberOf(s string) int {
	s = strings.ToLower(strings.TrimSpace(s))
	if n, err := strconv.Atoi(s); err == nil && n > 0 && n < 10000 {
		return n
	}
	for i, w := range ones {
		if s == w {
			return i
		}
	}
	for i, w := range ordinals {
		if s == w {
			return i
		}
	}
	for i, w := range tens {
		if s == w {
			return 20 + 10*i
		}
		if rest, ok := strings.CutPrefix(s, w); ok {
			if n := numberOf(strings.TrimLeft(rest, "- ")); n > 0 && n < 10 {
				return 20 + 10*i + n
			}
		}
	}
	if rest, ok := strings.CutPrefix(s, "one hundred"); ok {
		rest = strings.TrimPrefix(strings.TrimSpace(rest), "and ")
		if rest == "" {
			return 100
		}
		if n := numberOf(rest); n > 0 && n < 100 {
			return 100 + n
		}
	}
	return roman(s)
}

func roman(s string) int {
	if s == "" {
		return 0
	}
	values := map[rune]int{'i': 1, 'v': 5, 'x': 10, 'l': 50, 'c': 100}
	total, last := 0, 0
	for _, r := range s {
		v := values[r]
		if v == 0 {
			return 0
		}
		if v > last && last > 0 {
			total -= 2 * last
		}
		total += v
		last = v
	}
	if toRoman(total) != s {
		return 0 // letters that are no numeral, such as "ill"
	}
	return total
}

func toRoman(n int) string {
	var b strings.Builder
	for _, p := range []struct {
		v int
		s string
	}{{100, "c"}, {90, "xc"}, {50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}} {
		for n >= p.v {
			b.WriteString(p.s)
			n -= p.v
		}
	}
	return b.String()
}

const numberWord = `\d{1,4}|[ivxlc]+|(?:one hundred(?: and)? )?(?:twenty|thirty|forty|fifty|sixty|seventy|eighty|ninety)(?:[- ](?:one|two|three|four|five|six|seven|eight|nine))?|one hundred(?: and)?(?: [a-z]+)?|[a-z]+`

var (
	chapterLine = regexp.MustCompile(`(?i)^(chapter|chap\.?|ch\.?)\s*(` + numberWord + `)(?:\s*[.:–—-]\s*(.*)|\s+(.*))?$`)
	partLine    = regexp.MustCompile(`(?i)^(?:(part|book|act)\s+(?:the\s+)?(` + numberWord + `)|(first|second|third|fourth|fifth) (part|act))(?:\s*[.:–—-]\s*(.*)|\s+(.*))?$`)
	sceneLine   = regexp.MustCompile(`(?i)^(scene|sc\.?)\s*(` + numberWord + `)(?:\s*[.:–—-]\s*(.*)|\s+(.*))?$`)
	numberLine  = regexp.MustCompile(`(?i)^[-–—. ]*(` + numberWord + `)[-–—. ]*$`)
	namedLine   = regexp.MustCompile(`(?i)^(prologue|epilogue|interlude|intermission|coda|prelude)\b(?:\s*[.:–—-]\s*.*|\s+(?:\d+|[ivx]+))?$`)
	matterLine  = regexp.MustCompile(`(?i)^(dedication|acknowledge?ments?|epigraph|foreword|preface|afterword|author'?s note|a note (?:from|on) .{1,40}|about the author|also by .{1,60}|copyright|contents|table of contents|glossary|appendix(?: .{1,40})?|dramatis personae)$`)
	markLine    = regexp.MustCompile(`^(?:(?:\*\s*){1,9}|(?:#\s*){1,5}|(?:~\s*){1,9}|(?:[•·⁂❦§◆◇○●♦※]\s*){1,7}|(?:[-–—]\s*){3,30}|(?:_\s*){3,60}|(?:=\s*){3,60}|[oO0]{3}|<\s*>|-\s*[oO0*]\s*-)$`)
)

func isMark(s string) bool { return s != "" && markLine.MatchString(s) }

// lineKind is what a line of text says it begins: a part, chapter, scene
// or matter, with its number (0 when it has none). "" says nothing.
func lineKind(s string) (kind string, n int) {
	if len([]rune(s)) > maxLine {
		return "", 0
	}
	s = strings.Trim(s, " \t\"“”[]")
	if m := chapterLine.FindStringSubmatch(s); m != nil {
		if n := numberOf(m[2]); n > 0 && !sentence(m[3]+m[4]) {
			return manuscript.KindChapter, n
		}
	}
	if m := partLine.FindStringSubmatch(s); m != nil {
		if n := numberOf(m[2] + m[3]); n > 0 && !sentence(m[5]+m[6]) {
			return manuscript.KindPart, n
		}
	}
	if m := sceneLine.FindStringSubmatch(s); m != nil {
		if n := numberOf(m[2]); n > 0 && !sentence(m[3]+m[4]) {
			return manuscript.KindScene, n
		}
	}
	if namedLine.MatchString(s) && !sentence(s) {
		return manuscript.KindChapter, 0
	}
	if matterLine.MatchString(s) {
		return manuscript.KindMatter, 0
	}
	return "", 0
}

// sentence tells whether what follows a heading's number reads as prose
// ("Part one of the plan had failed.") rather than a title.
func sentence(rest string) bool {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return false
	}
	first := []rune(rest)[0]
	return strings.HasSuffix(rest, ".") && len(strings.Fields(rest)) > 3 || first >= 'a' && first <= 'z' && len(strings.Fields(rest)) > 1
}

// lineNumber is the number a line holds and nothing else, or 0.
func lineNumber(s string) int {
	if m := numberLine.FindStringSubmatch(s); m != nil {
		return numberOf(m[1])
	}
	return 0
}

func itoa(n int) string { return strconv.Itoa(n) }

// number is a piece of digits' value, or -1.
func number(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return -1
}
