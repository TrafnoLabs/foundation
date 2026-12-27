package epub

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/SgtFlame/foundation/backend/features/text"
	xhtmlparser "golang.org/x/net/html"
)

// node is an element, or text when tag is "".
type node struct {
	tag   string
	text  string
	attrs map[string]string
	kids  []*node
}

// maxDepth is how deep elements may be in one another.
const maxDepth = 200

var errDeep = errors.New("the elements are too deep in one another")

var selfClosed = regexp.MustCompile(`<(title|script|style|iframe|textarea|noscript|select|canvas|video|audio|object|a|p|div|span|b|i|em|strong|td|th|li)(\s[^<>]*)?/>`)

// parse reads a document: as XML, which it should be, and as HTML where it
// is broken, as other readers do.
func parse(raw []byte) (*node, error) {
	n, err := parseXML(raw)
	if err == nil || errors.Is(err, errDeep) {
		return n, err
	}
	// HTML knows no <title/>: it would take all that follows as the title
	raw = selfClosed.ReplaceAll(raw, []byte("<$1$2></$1>"))
	doc, err := xhtmlparser.Parse(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	return fromHTML(doc, 0)
}

func parseXML(raw []byte) (*node, error) {
	d := xml.NewDecoder(bytes.NewReader(raw))
	d.Entity = xml.HTMLEntity
	d.CharsetReader = charset
	root := &node{tag: "#doc"}
	stack := []*node{root}
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			if len(stack) != 1 || len(root.kids) == 0 {
				return nil, errors.New("the document ends early")
			}
			return root, nil
		}
		if err != nil {
			return nil, err
		}
		top := stack[len(stack)-1]
		switch t := t.(type) {
		case xml.StartElement:
			if len(stack) > maxDepth {
				return nil, errDeep
			}
			n := &node{tag: strings.ToLower(t.Name.Local), attrs: map[string]string{}}
			for _, a := range t.Attr {
				key := strings.ToLower(a.Name.Local)
				if key == "type" && a.Name.Space != "" {
					key = "epub:type"
				}
				n.attrs[key] = a.Value
			}
			top.kids = append(top.kids, n)
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			top.kids = append(top.kids, &node{text: string(t)})
		}
	}
}

func fromHTML(h *xhtmlparser.Node, depth int) (*node, error) {
	if depth > maxDepth {
		return nil, errDeep
	}
	n := &node{tag: "#doc"}
	switch h.Type {
	case xhtmlparser.TextNode:
		return &node{text: h.Data}, nil
	case xhtmlparser.ElementNode:
		n = &node{tag: strings.ToLower(h.Data), attrs: map[string]string{}}
		for _, a := range h.Attr {
			n.attrs[strings.TrimPrefix(strings.ToLower(a.Key), "xlink:")] = a.Val
		}
	case xhtmlparser.DocumentNode:
	default:
		return nil, nil
	}
	for c := h.FirstChild; c != nil; c = c.NextSibling {
		k, err := fromHTML(c, depth+1)
		if err != nil {
			return nil, err
		}
		if k != nil {
			n.kids = append(n.kids, k)
		}
	}
	return n, nil
}

func (n *node) find(tag string) *node {
	if n.tag == tag {
		return n
	}
	for _, k := range n.kids {
		if f := k.find(tag); f != nil {
			return f
		}
	}
	return nil
}

func (n *node) all(tag string, out *[]*node) {
	for _, k := range n.kids {
		if k.tag == tag {
			*out = append(*out, k)
		}
		k.all(tag, out)
	}
}

// words is an element's text on one line.
func (n *node) words() string {
	var b strings.Builder
	n.write(&b)
	return strings.Join(strings.Fields(b.String()), " ")
}

func (n *node) write(b *strings.Builder) {
	if n.tag == "" {
		b.WriteString(n.text)
		return
	}
	if gone[n.tag] {
		return
	}
	if n.tag == "br" || block[n.tag] || holder[n.tag] {
		b.WriteByte(' ')
	}
	for _, k := range n.kids {
		k.write(b)
	}
	if block[n.tag] || holder[n.tag] {
		b.WriteByte(' ')
	}
}

func set(names string) map[string]bool {
	out := map[string]bool{}
	for _, n := range strings.Fields(names) {
		out[n] = true
	}
	return out
}

var (
	// gone are left out with all that is in them
	gone = set("script style head title link meta base iframe object embed applet input button select textarea audio video source track canvas noscript template math frame frameset map area dialog")
	// block are what a page is numbered and cut by
	block = set("p h1 h2 h3 h4 h5 h6 pre dt dd figure table hr")
	// holder hold blocks
	holder  = set("div section article header footer aside main nav blockquote ul ol dl li center figcaption address details summary")
	inline  = set("span em i strong b u s small sub sup q cite code kbd samp var abbr time mark ins del ruby rt rp rb dfn bdi bdo big tt font strike")
	inTable = set("caption thead tbody tfoot tr td th colgroup col")
	// as are the old names of others
	as   = map[string]string{"center": "div", "big": "span", "tt": "code", "font": "span", "strike": "s", "details": "div", "summary": "div", "address": "div", "main": "div", "nav": "div"}
	void = set("hr br img col")
)

// want notes the ids that a document's links lead to.
func (b *opening) want(file string, n *node) {
	if n.tag == "a" {
		if f, id := resolve(file, n.attrs["href"]); f != "" && n.attrs["href"] != "" {
			b.wanted[f+"#"+id] = true
		}
	}
	for _, k := range n.kids {
		b.want(file, k)
	}
}

// writer writes one file's pages.
type writer struct {
	b     *opening
	file  string
	html  strings.Builder
	open  []string // the holders open now, as they are opened again
	tags  []string
	page  Page
	texts strings.Builder // the text of the block being written
	block int             // how deep in blocks
}

func (b *opening) pages(t tree) error {
	body := t.root.find("body")
	if body == nil {
		body = t.root
	}
	w := &writer{b: b, file: t.file, page: Page{Part: t.at}}
	b.starts[t.file] = len(b.out.Pages)
	w.anchor(body)
	w.kids(body)
	w.endLoose()
	w.end()
	if len(b.out.Pages) == b.starts[t.file] {
		// a file of nothing: what links to it goes to what comes next
		return nil
	}
	if len(b.out.Pages) > maxPages {
		return ErrTooLarge
	}
	return nil
}

// end ends the page and begins the next one, inside the same holders.
func (w *writer) end() {
	for i := len(w.tags) - 1; i >= 0; i-- {
		w.html.WriteString("</" + w.tags[i] + ">")
	}
	w.page.HTML = w.html.String()
	if len(w.page.Blocks) > 0 || strings.Contains(w.page.HTML, "<img") {
		w.b.out.Pages = append(w.b.out.Pages, w.page)
	}
	w.page = Page{Part: w.page.Part}
	w.html.Reset()
	for _, o := range w.open {
		w.html.WriteString(o)
	}
}

// anchor marks a place that something links to.
func (w *writer) anchor(n *node) {
	id := n.attrs["id"]
	if id == "" && n.tag == "a" {
		id = n.attrs["name"]
	}
	if id == "" || !w.b.wanted[w.file+"#"+id] {
		return
	}
	if _, twice := w.b.places[w.file+"#"+id]; twice {
		return
	}
	at := fmt.Sprintf("x%d", len(w.b.places)+1)
	w.b.places[w.file+"#"+id] = place{len(w.b.out.Pages), at}
	w.html.WriteString(`<span id="` + at + `"></span>`)
}

func (w *writer) kids(n *node) {
	for _, k := range n.kids {
		w.node(k)
	}
}

// start begins a block; loose text straight in a holder is one too.
func (w *writer) start(tag string, n *node) {
	head := len(tag) == 2 && tag[0] == 'h' && tag != "hr"
	if len(w.page.Blocks) > 0 && (w.html.Len() > pageBytes || head && w.html.Len() > headBytes) {
		w.end()
	}
	w.html.WriteString("<" + tag + ` id="b` + strconv.Itoa(len(w.page.Blocks)) + `"`)
	if n != nil {
		w.attrs(n)
	}
	w.html.WriteString(">")
	w.block = 1
	w.texts.Reset()
}

func (w *writer) finish(tag string) {
	if !void[tag] {
		w.html.WriteString("</" + tag + ">")
	}
	t := strings.Join(strings.Fields(w.texts.String()), " ")
	w.page.Blocks = append(w.page.Blocks, t)
	w.page.Words += text.CountWords(t)
	if w.page.Title == "" && len(tag) == 2 && tag[0] == 'h' && tag != "hr" {
		w.page.Title = short(t, 160)
	}
	w.block = 0
}

// endLoose ends a block that loose text began.
func (w *writer) endLoose() {
	if w.block == -1 {
		w.finish("p")
	}
}

func (w *writer) loose() {
	if w.block == 0 {
		w.start("p", nil)
		w.block = -1
	}
}

func (w *writer) node(n *node) {
	tag := n.tag
	switch {
	case tag == "":
		if w.block == 0 && strings.TrimSpace(n.text) == "" {
			return
		}
		w.loose()
		w.html.WriteString(html.EscapeString(strings.ToValidUTF8(n.text, "")))
		w.texts.WriteString(n.text)
	case tag == "svg":
		w.svg(n)
	case gone[tag]:
		if tag == "audio" || tag == "video" || tag == "math" {
			w.b.warn("Sound, video and formulas in this book are left out.")
		}
	case tag == "img" || tag == "image":
		src := n.attrs["src"]
		if src == "" {
			src = n.attrs["href"]
		}
		w.picture(src, n.attrs["alt"])
	case tag == "br":
		if w.block != 0 {
			w.html.WriteString("<br>")
			w.texts.WriteByte(' ')
		}
	case tag == "a":
		w.link(n)
	case holder[tag] && w.block > 0, block[tag] && w.block > 0:
		// a block in a block, such as a paragraph in a table's cell
		w.wrap(name(tag), n)
	case holder[tag]:
		w.endLoose()
		t := name(tag)
		at := w.html.Len()
		w.html.WriteString("<" + t)
		w.attrs(n)
		w.html.WriteString(">")
		w.open, w.tags = append(w.open, w.html.String()[at:]), append(w.tags, t)
		w.anchor(n)
		w.kids(n)
		w.endLoose()
		w.open, w.tags = w.open[:len(w.open)-1], w.tags[:len(w.tags)-1]
		w.html.WriteString("</" + t + ">")
	case block[tag]:
		w.endLoose()
		if tag != "hr" && !n.holds() {
			// an empty paragraph is a space between two others
			w.anchor(n)
			w.html.WriteString("<br>")
			return
		}
		w.start(tag, n)
		if tag != "hr" {
			if tag != "table" {
				w.anchor(n)
			}
			w.kids(n)
		}
		w.finish(tag)
	case inline[tag], inTable[tag] && w.block > 0:
		if w.block == 0 && !n.holds() {
			w.anchor(n)
			return
		}
		if w.block == 0 && n.blocks() {
			// an inline element around paragraphs, as broken books have
			w.kids(n)
			return
		}
		w.loose()
		w.wrap(name(tag), n)
	default:
		w.anchor(n)
		w.kids(n)
	}
}

// holds tells whether an element has something to see in it.
func (n *node) holds() bool {
	if n.tag == "" {
		return strings.TrimFunc(n.text, func(r rune) bool { return unicode.IsSpace(r) || r == '\u200b' || r == '\ufeff' }) != ""
	}
	if gone[n.tag] {
		return false
	}
	if n.tag == "img" || n.tag == "image" || n.tag == "hr" {
		return true
	}
	for _, k := range n.kids {
		if k.holds() {
			return true
		}
	}
	return false
}

// blocks tells whether an element has blocks or holders in it.
func (n *node) blocks() bool {
	for _, k := range n.kids {
		if block[k.tag] || holder[k.tag] || k.blocks() {
			return true
		}
	}
	return false
}

func name(tag string) string {
	if t, ok := as[tag]; ok {
		return t
	}
	return tag
}

func (w *writer) wrap(t string, n *node) {
	w.html.WriteString("<" + t)
	w.attrs(n)
	w.html.WriteString(">")
	if void[t] {
		return
	}
	if !inTable[t] || t == "td" || t == "th" || t == "caption" {
		w.anchor(n)
	}
	w.texts.WriteByte(' ')
	if inline[t] {
		// a word may be half in italics
		s := strings.TrimSuffix(w.texts.String(), " ")
		w.texts.Reset()
		w.texts.WriteString(s)
	}
	w.kids(n)
	if !inline[t] {
		w.texts.WriteByte(' ')
	}
	w.html.WriteString("</" + t + ">")
}

// link writes a link: to a place in the book, or out of it.
func (w *writer) link(n *node) {
	if w.block == 0 && n.blocks() {
		w.anchor(n)
		w.kids(n)
		return
	}
	if !n.holds() {
		if w.block > 0 || n.attrs["id"] != "" || n.attrs["name"] != "" {
			w.anchor(n)
		}
		return
	}
	w.loose()
	w.anchor(n)
	href := strings.TrimSpace(n.attrs["href"])
	low := strings.ToLower(href)
	switch file, id := resolve(w.file, href); {
	case strings.HasPrefix(low, "https://"), strings.HasPrefix(low, "http://"):
		w.html.WriteString(`<a href="` + html.EscapeString(href) + `" target="_blank" rel="noopener noreferrer">`)
	case href != "" && file != "":
		// which page that is comes when all are written
		note := ""
		if strings.Contains(n.attrs["epub:type"], "noteref") {
			note = ` class="noteref"`
		}
		w.html.WriteString(`<a` + note + ` href="` + PageLink + html.EscapeString(file+"#"+id) + `">`)
	default:
		w.kids(n)
		return
	}
	w.kids(n)
	w.html.WriteString("</a>")
}

func (w *writer) picture(src, alt string) {
	file, _ := resolve(w.file, src)
	if file == "" {
		w.b.warn("Pictures kept on the internet are left out.")
		return
	}
	id := w.b.image(file)
	if id == "" {
		if alt = short(alt, 500); alt != "" {
			w.loose()
			w.html.WriteString("[" + html.EscapeString(alt) + "]")
		}
		return
	}
	if w.block == 0 {
		w.start("figure", nil)
		defer w.finish("figure")
	}
	w.html.WriteString(`<img src="` + ImageLink + id + `" alt="` + html.EscapeString(short(alt, 500)) + `">`)
}

// svg takes the picture out of a drawing that only holds one, as covers are
// often made; a drawing of its own is left out.
func (w *writer) svg(n *node) {
	var all []*node
	n.all("image", &all)
	if len(all) != 1 {
		w.b.warn("Drawings in this book are left out.")
		return
	}
	w.picture(all[0].attrs["href"], n.attrs["aria-label"])
}

// attrs writes what is kept of an element's attributes.
func (w *writer) attrs(n *node) {
	put := func(k, v string) { w.html.WriteString(" " + k + `="` + html.EscapeString(v) + `"`) }
	var classes []string
	for _, c := range strings.Fields(n.attrs["class"]) {
		if len(classes) < 12 && ident(c) {
			classes = append(classes, classPrefix+c)
		}
	}
	if id := n.attrs["id"]; ident(id) && w.b.styled(id) {
		classes = append(classes, idPrefix+id)
	}
	if len(classes) > 0 {
		put("class", strings.Join(classes, " "))
	}
	if n.tag == "center" {
		put("style", "text-align:center")
	} else if s := declarations(n.attrs["style"]); s != "" {
		put("style", s)
	}
	if l := langOf(n.attrs["lang"]); l != "" {
		put("lang", l)
	}
	if d := n.attrs["dir"]; d == "ltr" || d == "rtl" {
		put("dir", d)
	}
	for _, k := range []string{"colspan", "rowspan", "start"} {
		if v, err := strconv.Atoi(n.attrs[k]); err == nil && v > 0 && v < 1000 {
			put(k, strconv.Itoa(v))
		}
	}
}
