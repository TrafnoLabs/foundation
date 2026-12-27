package epub

import (
	"html"
	"regexp"
	"strconv"
	"strings"
)

// What of a book's styles is kept: the shape of its text, never its colours,
// fonts, sizes in points, or whether its lines are even on both sides, which
// are the reader's own, and nothing with an
// address in it. Each rule is written again from the few parts known here.

const (
	classPrefix = "c-" // a book's class is never one of the reader's page
	idPrefix    = "n-"
	maxRules    = 4000
	maxStyles   = 200 << 10
)

func unescape(s string) string { return html.UnescapeString(s) }
func itoa(n int) string        { return strconv.Itoa(n) }

var (
	identRE  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,80}$`)
	simpleRE = regexp.MustCompile(`^([a-z][a-z0-9]*)?((?:[.#][A-Za-z_][A-Za-z0-9_-]*)*)$`)
	partRE   = regexp.MustCompile(`[.#][A-Za-z_][A-Za-z0-9_-]*`)
	comments = regexp.MustCompile(`(?s)/\*.*?(\*/|$)`)
	lengthRE = regexp.MustCompile(`^-?(\d{1,3}(\.\d{1,4})?|\.\d{1,4})(em|rem|%|ex)?$`)
	pointsRE = regexp.MustCompile(`^-?(\d{1,3}(?:\.\d{1,4})?|\.\d{1,4})(px|pt)$`)
	perEm    = map[string]float64{"px": 16, "pt": 12}
	oneOf    = map[string]map[string]bool{
		"text-align":      set("right center end"),
		"font-style":      set("normal italic oblique"),
		"font-weight":     set("normal bold bolder lighter 400 500 600 700 800"),
		"font-variant":    set("normal small-caps"),
		"text-transform":  set("none uppercase lowercase capitalize"),
		"text-decoration": set("none underline line-through"),
		"vertical-align":  set("baseline sub super top middle bottom"),
		"white-space":     set("normal pre pre-wrap nowrap"),
		"list-style-type": set("none disc circle square decimal lower-alpha upper-alpha lower-roman upper-roman"),
	}
	lengths = set("text-indent margin margin-top margin-bottom margin-left margin-right padding padding-left padding-right letter-spacing font-size")
)

func ident(s string) bool { return identRE.MatchString(s) }

// styled tells whether a book's styles may name an id. Which do is known
// only when they are read, so every one that could be is kept.
func (b *opening) styled(id string) bool { return id != "" }

// declarations are what is kept of a style's declarations.
func declarations(s string) string {
	var out []string
	for _, d := range strings.Split(s, ";") {
		k, v, ok := strings.Cut(d, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(strings.ToLower(v), "!important", "")))
		if k == "font-variant-caps" {
			k = "font-variant"
		}
		switch {
		case oneOf[k][v]:
			out = append(out, k+":"+v)
		case lengths[k]:
			if v = lengthsOf(k, v); v != "" {
				out = append(out, k+":"+v)
			}
		}
	}
	return strings.Join(out, ";")
}

// lengthsOf are lengths that follow the reader's own size of text: points
// and pixels are made so.
func lengthsOf(k, v string) string {
	var out []string
	for _, p := range strings.Fields(v) {
		if m := pointsRE.FindStringSubmatch(p); m != nil {
			f, _ := strconv.ParseFloat(m[1], 64)
			if p[0] == '-' {
				f = -f
			}
			p = strconv.FormatFloat(f/perEm[m[2]], 'f', 3, 64) + "em"
		}
		if p != "auto" && !lengthRE.MatchString(p) || len(out) == 4 {
			return ""
		}
		out = append(out, p)
	}
	if len(out) == 0 || len(out) > 1 && k != "margin" && k != "padding" {
		return ""
	}
	if k == "font-size" {
		// headings larger than the text, and never text too small to read
		f, err := strconv.ParseFloat(strings.TrimRight(out[0], "%emrx"), 64)
		if strings.HasSuffix(out[0], "%") {
			f /= 100
		} else if !strings.HasSuffix(out[0], "em") {
			return ""
		}
		if err != nil || f < 0.8 || f > 3 {
			return ""
		}
	}
	return strings.Join(out, " ")
}

// selector is a selector as the reader's page has it, or "" for one that is
// not read: an element, classes and ids, one inside another.
func selector(s string) string {
	var out []string
	for _, part := range strings.Fields(strings.ReplaceAll(s, ">", " > ")) {
		if part == ">" {
			out = append(out, part)
			continue
		}
		m := simpleRE.FindStringSubmatch(part)
		if m == nil || part == "" {
			return ""
		}
		t := m[1]
		if t == "body" || t == "html" {
			if m[2] != "" || len(out) > 0 {
				return ""
			}
			continue
		}
		if t != "" && !block[t] && !holder[t] && !inline[t] && !inTable[t] && t != "a" && t != "img" {
			return ""
		}
		t = name(t)
		for _, x := range partRE.FindAllString(m[2], -1) {
			if x[0] == '.' {
				t += "." + classPrefix + x[1:]
			} else {
				t += "." + idPrefix + x[1:]
			}
		}
		out = append(out, t)
	}
	if len(out) == 0 || len(out) > 8 || out[0] == ">" || out[len(out)-1] == ">" {
		return ""
	}
	return "#book " + strings.Join(out, " ")
}

// styles are a book's style sheets, written again.
func (b *opening) styles(sheets []string) string {
	var out strings.Builder
	rules := 0
	for _, name := range sheets {
		raw, err := b.doc(name)
		if err != nil {
			continue
		}
		s := comments.ReplaceAllString(strings.ToValidUTF8(string(raw), ""), "")
		for rules < maxRules && out.Len() < maxStyles {
			open := strings.IndexByte(s, '{')
			if open < 0 {
				break
			}
			head := s[:open]
			if i := strings.LastIndexByte(head, ';'); i >= 0 {
				head = head[i+1:] // @import and @charset
			}
			body, rest := blockOf(s[open+1:])
			s = rest
			if head = strings.TrimSpace(head); strings.HasPrefix(head, "@") {
				continue // for print, for other widths, fonts
			}
			kept := declarations(body)
			if kept == "" {
				continue
			}
			var all []string
			for _, x := range strings.Split(head, ",") {
				if x = selector(x); x != "" {
					all = append(all, x)
				}
			}
			if len(all) > 0 {
				out.WriteString(strings.Join(all, ",") + "{" + kept + "}\n")
				rules++
			}
		}
	}
	return out.String()
}

// blockOf is what is inside braces already opened, and what comes after.
func blockOf(s string) (body, rest string) {
	depth := 1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return s[:i], s[i+1:]
			}
		}
	}
	return s, ""
}
