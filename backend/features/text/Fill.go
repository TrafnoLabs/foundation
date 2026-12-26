package text

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// fieldMark is a merge field in a template: {{firstName}}, spaces allowed
// inside the braces.
var fieldMark = regexp.MustCompile(`\{\{\s*([A-Za-z][A-Za-z0-9_]*)\s*\}\}`)

// maxFieldValue cuts a value that is no name: they come from public forms.
const maxFieldValue = 200

// Filled is a template with its merge fields filled.
type Filled struct {
	Text string
	// Fields are the fields the template names, once each, in order.
	Fields []string
	// Missing are the fields known but blank and without a fallback, Unknown
	// those that neither values nor fallbacks name; both are left in the text.
	Missing []string
	Unknown []string
}

// Fill puts values in the place of a template's {{fields}} (forge 7r-1). A
// value that is blank uses the field's fallback. Values are data, never
// markup: they become one line, the characters that would make Markdown or
// HTML of them are escaped (unless plain, for a subject), and fields written
// inside a value are not filled.
func Fill(template string, values, fallbacks map[string]string, plain bool) Filled {
	out := Filled{}
	note := func(list *[]string, name string) {
		if !slices.Contains(*list, name) {
			*list = append(*list, name)
		}
	}
	out.Text = fieldMark.ReplaceAllStringFunc(template, func(mark string) string {
		name := fieldMark.FindStringSubmatch(mark)[1]
		note(&out.Fields, name)
		value, known := values[name]
		fallback, falls := fallbacks[name]
		value = oneLine(value)
		if value == "" {
			value = oneLine(fallback)
		}
		switch {
		case value != "" && plain:
			return value
		case value != "":
			return escapeValue(value)
		case known || falls:
			note(&out.Missing, name)
		default:
			note(&out.Unknown, name)
		}
		return mark
	})
	return out
}

// oneLine is a value with its line breaks, control and invisible formatting
// characters taken out, at most maxFieldValue characters.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r), unicode.IsControl(r):
			return ' '
		case r == '\u200d', r == '\u200c':
			return r // joins emoji and letters of some scripts
		case unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxFieldValue {
		s = strings.TrimSpace(string(r[:maxFieldValue]))
	}
	return s
}

var (
	urlStart  = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*):(//|\\/)`)
	wwwStart  = regexp.MustCompile(`(?i)\bwww\.`)
	listStart = regexp.MustCompile(`^(\d{1,9})([.)])`)
)

// escapeValue escapes what Markdown would read as markup, and leaves the
// punctuation names and addresses have (O'Brien, Smith-Jones, Acme, Inc.) so
// that a filled letter still reads well where its Markdown is shown.
func escapeValue(s string) string {
	runes := []rune(s)
	word := func(i int) bool {
		return i >= 0 && i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]))
	}
	var b strings.Builder
	for i, r := range runes {
		switch {
		case strings.ContainsRune("\\`*{}[]|<>~", r),
			r == '_' && !(word(i-1) && word(i+1)),
			r == '&' && i+1 < len(runes) && (word(i+1) || runes[i+1] == '#') && strings.ContainsRune(string(runes[i:]), ';'),
			i == 0 && strings.ContainsRune("-+#=", r):
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	out := urlStart.ReplaceAllString(b.String(), `$1\:$2`)
	out = wwwStart.ReplaceAllStringFunc(out, func(m string) string { return m[:3] + `\.` })
	return listStart.ReplaceAllString(out, `$1\$2`)
}
