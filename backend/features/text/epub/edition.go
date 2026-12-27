package epub

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// An edition is a book as it is published (forge 81d-2): its details for a
// shop, the pages before and after the text, contents of its own, a design
// and pictures.

// The designs. A reader's device has the last word on fonts and sizes, so
// they differ in how titles, paragraphs and breaks stand.
const (
	DesignClassic  = "classic"
	DesignLiterary = "literary" // a large first letter
	DesignModern   = "modern"   // titles on the left, a space between paragraphs
	DesignPlain    = "plain"    // as little as can be said
)

// Designs are all of them.
var Designs = []string{DesignClassic, DesignLiterary, DesignModern, DesignPlain}

// How deep the contents go.
const (
	DepthParts    = "parts"
	DepthChapters = "chapters"
	DepthScenes   = "scenes" // the scenes that have titles
)

// Ornaments are what can stand between two scenes, by name: characters that
// every reader's fonts have.
var Ornaments = map[string]string{"stars": "* * *", "dots": "• • •", "line": "———", "tilde": "~", "space": "\u00a0"}

// Picture is a picture that is not in the text.
type Picture struct {
	Data    []byte
	Alt     string // what it shows, for somebody who cannot see it
	Caption string
}

// SceneTitle is a scene in the contents.
type SceneTitle struct{ ID, Title string }

// Person is somebody named with the author.
type Person struct {
	Name string
	Role string // a MARC relator code, such as ill; empty when none fits
}

// Matter is one page of front or back matter.
type Matter struct {
	Kind  string // of pageTypes, or anything else
	Title string
	// Headed prints the title over it, Listed has it in the contents
	Headed, Listed bool
	HTML           string // written by us, before Doc
	Doc            prosemirror.Node
	Picture        *Picture
}

// pageTypes are the names the EPUB structural vocabulary has for them.
var pageTypes = map[string]string{"title": "titlepage", "copyright": "copyright-page", "dedication": "dedication", "epigraph": "epigraph", "foreword": "foreword", "acknowledgements": "acknowledgments"}

func (p Matter) name() string {
	if p.Title != "" {
		return p.Title
	}
	return "Page"
}

var kindName = regexp.MustCompile(`^[a-z]+$`)

func (p Matter) html(pictures func(string) string, figure func(*Picture, string) string) string {
	out := "<section"
	if t := pageTypes[p.Kind]; t != "" {
		out += ` epub:type="` + t + `"`
	}
	if kindName.MatchString(p.Kind) {
		out += ` class="matter ` + p.Kind + `-page"`
	}
	out += ">"
	if p.Headed {
		out += `<h1 class="chapter-title">` + esc(p.name()) + `</h1>`
	}
	out += p.HTML + figure(p.Picture, "page")
	if len(p.Doc.Content) > 0 {
		out += pictures(prosemirror.HTML(p.Doc))
	}
	return out + "</section>"
}

// Edition is how a book is published.
type Edition struct {
	Subtitle    string
	Series      string
	Number      string // its place in the series
	Others      []Person
	Publisher   string
	ISBN        string // 13 digits or 10; see ISBN
	Description string
	Subjects    []string
	Rights      string

	Front, Back   []Matter
	Depth         string // of the contents; to the chapters when empty
	PrintContents bool   // whether they are a page of the book too
	Design        string // classic when empty
	Ornament      string // of Ornaments; stars when empty
	Break         *Picture
	// Described tells that every picture has words for who cannot see it,
	// which the book then says of itself.
	Described bool
}

func esc(s string) string {
	return html.EscapeString(strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' && r != '\n' || r == 0xFFFE || r == 0xFFFF {
			return -1
		}
		return r
	}, s))
}

var rule = regexp.MustCompile(`<hr(?: id="([^"]*)")?/>`)

// breaks puts the ornament where scenes meet. It is a paragraph: many
// readers draw a rule their own way whatever the book says.
func (e *Edition) breaks(body string, pictures func(string) string) string {
	return rule.ReplaceAllStringFunc(body, func(tag string) string {
		id := ""
		if m := rule.FindStringSubmatch(tag); m[1] != "" {
			id = ` id="` + m[1] + `"`
		}
		if e.Break != nil {
			if ct := pictureType(e.Break.Data); ct != "" {
				return `<p class="break"` + id + `>` + pictures(`<img src="`+DataURL(ct, e.Break.Data)+`" alt="`+esc(e.Break.Alt)+`"/>`) + `</p>`
			}
		}
		mark, ok := Ornaments[e.Ornament]
		if !ok {
			mark = Ornaments["stars"]
		}
		return `<p class="break"` + id + `>` + mark + `</p>`
	})
}

var firstLine = regexp.MustCompile(`^(<p(?: style="[^"]*")?>(?:<(?:em|strong|u)>)*)((?:&#34;|&#39;|[“‘«„"'])?\p{L})`)

// firstLetter makes the first letter of a chapter stand out, with the
// quotation mark before it.
func firstLetter(body string) string {
	return firstLine.ReplaceAllString(body, `$1<span class="first">$2</span>`)
}

// metadata is what a shop reads.
func (e *Edition) metadata(b Book) string {
	var o strings.Builder
	o.WriteString(`<meta refines="#title" property="title-type">main</meta>`)
	if e.Subtitle != "" {
		o.WriteString(`<dc:title id="subtitle">` + esc(e.Subtitle) + `</dc:title><meta refines="#subtitle" property="title-type">subtitle</meta>`)
	}
	if b.Author != "" {
		o.WriteString(`<meta refines="#author" property="role" scheme="marc:relators">aut</meta>`)
	}
	for i, p := range e.Others {
		fmt.Fprintf(&o, `<dc:contributor id="person%d">%s</dc:contributor>`, i+1, esc(p.Name))
		if p.Role != "" {
			fmt.Fprintf(&o, `<meta refines="#person%d" property="role" scheme="marc:relators">%s</meta>`, i+1, esc(p.Role))
		}
	}
	if n, ok := ISBN(e.ISBN); ok {
		o.WriteString(`<dc:identifier id="isbn">urn:isbn:` + n + `</dc:identifier>`)
	}
	put := func(tag, v string) {
		if v = strings.TrimSpace(v); v != "" {
			o.WriteString("<dc:" + tag + ">" + esc(v) + "</dc:" + tag + ">")
		}
	}
	put("publisher", e.Publisher)
	put("description", e.Description)
	for _, s := range e.Subjects {
		put("subject", s)
	}
	put("rights", e.Rights)
	if e.Series != "" {
		o.WriteString(`<meta property="belongs-to-collection" id="series">` + esc(e.Series) + `</meta><meta refines="#series" property="collection-type">series</meta>`)
		if groupPosition.MatchString(e.Number) {
			o.WriteString(`<meta refines="#series" property="group-position">` + e.Number + `</meta>`)
		}
	}
	meta := func(property, v string) { o.WriteString(`<meta property="schema:` + property + `">` + v + `</meta>`) }
	meta("accessMode", "textual")
	meta("accessMode", "visual")
	meta("accessibilityFeature", "tableOfContents")
	meta("accessibilityFeature", "readingOrder")
	meta("accessibilityFeature", "structuralNavigation")
	if e.Described {
		meta("accessibilityFeature", "alternativeText")
		meta("accessModeSufficient", "textual")
	}
	meta("accessibilityHazard", "none")
	return o.String()
}

var groupPosition = regexp.MustCompile(`^\d+(\.\d+)*$`)

// ISBN is an ISBN's digits when it is one: its last says whether the others
// were typed right.
func ISBN(s string) (string, bool) {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "", "ISBN", "", "isbn", "", ":", "").Replace(strings.TrimSpace(s)))
	sum := 0
	switch len(s) {
	case 13:
		if !strings.HasPrefix(s, "978") && !strings.HasPrefix(s, "979") {
			return "", false
		}
		for i, r := range s {
			if r < '0' || r > '9' {
				return "", false
			}
			sum += int(r-'0') * (1 + i%2*2)
		}
		return s, sum%10 == 0
	case 10:
		for i, r := range s {
			n := int(r - '0')
			if r == 'X' && i == 9 {
				n = 10
			} else if r < '0' || r > '9' {
				return "", false
			}
			sum += n * (10 - i)
		}
		return s, sum%11 == 0
	}
	return "", false
}

func pictureType(raw []byte) string {
	switch {
	case bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(raw, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg"
	case bytes.HasPrefix(raw, []byte("GIF8")):
		return "image/gif"
	case len(raw) > 12 && string(raw[:4]) == "RIFF" && string(raw[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

func (e *Edition) css() string {
	switch e.Design {
	case DesignModern:
		return editionCSS + modernCSS
	case DesignPlain:
		return editionCSS + plainCSS
	case DesignLiterary:
		return editionCSS + classicCSS + literaryCSS
	}
	return editionCSS + classicCSS
}

const editionCSS = `.break { margin: 1.4em 0; text-align: center; text-indent: 0; }
.break img { max-height: 3em; max-width: 60%; }
h1.chapter-title { margin-top: 2.5em; margin-bottom: 1.5em; line-height: 1.25; }
figure.head + h1.chapter-title { margin-top: 1em; }
.above { font-size: 0.7em; font-weight: normal; }
.title-page { text-align: center; }
.title-page h1 { margin-top: 4em; margin-bottom: 0.6em; text-align: center; }
.title-page p { text-indent: 0; text-align: center; margin: 0.6em 0; }
.title-page .by { margin-top: 2em; font-size: 1.15em; }
.title-page .publisher { margin-top: 5em; }
.copyright-page { font-size: 0.85em; }
.copyright-page p { text-indent: 0; margin: 0 0 0.8em; }
.dedication-page { text-align: center; font-style: italic; margin-top: 6em; }
.dedication-page p { text-indent: 0; text-align: center; }
.epigraph-page { margin: 6em 2em 0; font-style: italic; }
.epigraph-page p { text-indent: 0; }
.also-page p { text-align: center; text-indent: 0; margin: 0.4em 0; }
nav ol { list-style: none; padding-left: 1.2em; }
nav > ol { padding-left: 0; }
nav li { margin: 0.4em 0; }
nav a { text-decoration: none; }
`

const classicCSS = `p { margin: 0; text-indent: 1.4em; }
h1 + p, h2 + p, h3 + p, .break + p, figure + p, blockquote p { text-indent: 0; }
h1, h2, h3 { text-align: center; }
`

const literaryCSS = `h1.chapter-title { font-weight: normal; font-variant: small-caps; font-size: 1.7em; margin-top: 3.5em; margin-bottom: 2em; }
.first { font-size: 2.8em; line-height: 1; }
`

const modernCSS = `p { margin: 0 0 0.9em; text-indent: 0; }
h1, h2, h3 { text-align: left; font-family: sans-serif; }
h1.chapter-title { font-size: 1.9em; margin-top: 1.5em; margin-bottom: 1.2em; }
nav h1 { text-align: left; }
`

const plainCSS = `p { margin: 0; text-indent: 1.2em; }
h1 + p, h2 + p, .break + p, figure + p { text-indent: 0; }
h1.chapter-title { font-size: 1.3em; margin-top: 1.5em; margin-bottom: 1em; }
`
