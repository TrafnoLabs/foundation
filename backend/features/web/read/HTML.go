package read

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"
)

// jsonLDKinds are the JSON-LD types a page keeps: who a company is and
// what it announced.
var jsonLDKinds = map[string]bool{
	"Organization": true, "Corporation": true, "LocalBusiness": true, "NGO": true, "EducationalOrganization": true,
	"WebSite": true, "NewsArticle": true, "Article": true, "BlogPosting": true, "PressRelease": true,
	"Report": true, "Event": true, "Product": true, "Service": true, "SoftwareApplication": true,
}

// dropped are elements never part of a page's content.
var dropped = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Template: true, atom.Svg: true,
	atom.Iframe: true, atom.Object: true, atom.Embed: true, atom.Canvas: true, atom.Form: true,
	atom.Button: true, atom.Select: true, atom.Input: true, atom.Textarea: true, atom.Dialog: true,
}

// chrome are elements that frame a page rather than say what it says.
var chrome = map[atom.Atom]bool{atom.Nav: true, atom.Header: true, atom.Footer: true, atom.Aside: true}

// boilerplate matches class and id values of a page's chrome.
var boilerplate = regexp.MustCompile(`(?i)(^|[-_ ])(cookie|consent|gdpr|banner|navbar|nav|menu|breadcrumb|footer|sidebar|share|social|newsletter|subscribe|popup|modal|skip|search|toolbar|advert|promo)([-_ ]|$)`)

// HTML reads a page: its metadata from the whole document, its links with
// the area each sits in, and its main content as text and Markdown.
func HTML(raw []byte, pageURL, contentType string) (*Page, error) {
	r, err := charset.NewReader(bytes.NewReader(raw), contentType)
	if err != nil {
		r = bytes.NewReader(raw)
	}
	doc, err := html.Parse(io.LimitReader(r, MaxInput))
	if err != nil {
		return nil, err
	}
	base, _ := url.Parse(pageURL)
	p := &Page{Meta: Meta{OG: map[string]string{}}}
	var body *html.Node
	walk(doc, func(n *html.Node) bool {
		if n.Type != html.ElementNode {
			return true
		}
		switch n.DataAtom {
		case atom.Html:
			p.Lang = strings.TrimSpace(attr(n, "lang"))
		case atom.Base:
			if href := attr(n, "href"); href != "" && base != nil {
				if b, err := base.Parse(href); err == nil {
					base = b
				}
			}
		case atom.Title:
			if p.Title == "" {
				p.Title = clean(textOf(n))
			}
		case atom.Meta:
			meta(p, n)
		case atom.Link:
			rel := strings.ToLower(attr(n, "rel"))
			typ := strings.ToLower(attr(n, "type"))
			if strings.Contains(rel, "alternate") && (strings.Contains(typ, "rss") || strings.Contains(typ, "atom")) {
				if u := resolve(base, attr(n, "href")); u != "" {
					p.Feeds = append(p.Feeds, Link{URL: u, Text: clean(attr(n, "title")), Rel: typ})
				}
			}
		case atom.Script:
			if strings.Contains(strings.ToLower(attr(n, "type")), "ld+json") && len(p.Meta.JSONLD) < MaxJSONLD {
				jsonLD(p, textOf(n))
			}
			return false
		case atom.Body:
			body = n
		}
		return true
	})
	if t := p.Meta.OG["og:title"]; p.Title == "" && t != "" {
		p.Title = t
	}
	if d := p.Meta.OG["og:description"]; p.Description == "" && d != "" {
		p.Description = d
	}
	if len(p.Meta.OG) == 0 {
		p.Meta.OG = nil
	}
	if body == nil {
		body = doc
	}
	p.Links = links(body, base)
	root := mainOf(body)
	var md markdown
	md.base = base
	md.block(root)
	p.Markdown = md.String()
	p.Text = plain(p.Markdown)
	p.Headings = md.headings
	if len(p.Markdown) > MaxText {
		p.Markdown, p.Truncated = cut(p.Markdown, MaxText), true
	}
	if len(p.Text) > MaxText {
		p.Text, p.Truncated = cut(p.Text, MaxText), true
	}
	if p.Published == "" {
		p.Published = firstTime(root)
	}
	return p, nil
}

func meta(p *Page, n *html.Node) {
	name := strings.ToLower(attr(n, "name"))
	prop := strings.ToLower(attr(n, "property"))
	item := strings.ToLower(attr(n, "itemprop"))
	content := clean(attr(n, "content"))
	if content == "" {
		return
	}
	switch {
	case name == "description":
		p.Description = content
	case strings.HasPrefix(prop, "og:") && len(p.Meta.OG) < 30:
		p.Meta.OG[prop] = content
	case prop == "article:published_time" || item == "datepublished" || name == "date" || name == "pubdate":
		if p.Published == "" {
			p.Published = Time(content)
		}
	case prop == "article:modified_time" || item == "datemodified" || name == "last-modified":
		if p.Modified == "" {
			p.Modified = Time(content)
		}
	}
}

// jsonLD keeps the objects of the kinds research uses, flattening @graph.
func jsonLD(p *Page, text string) {
	var v any
	if json.Unmarshal([]byte(strings.TrimSpace(text)), &v) != nil {
		return
	}
	var keep func(v any)
	keep = func(v any) {
		if len(p.Meta.JSONLD) >= MaxJSONLD {
			return
		}
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				keep(e)
			}
		case map[string]any:
			if g, ok := x["@graph"]; ok {
				keep(g)
			}
			if kindOf(x["@type"]) {
				if b, err := json.Marshal(x); err == nil && len(b) < 32<<10 {
					p.Meta.JSONLD = append(p.Meta.JSONLD, b)
				}
				if p.Published == "" {
					if s, ok := x["datePublished"].(string); ok {
						p.Published = Time(s)
					}
				}
			}
		}
	}
	keep(v)
}

func kindOf(t any) bool {
	switch x := t.(type) {
	case string:
		return jsonLDKinds[x]
	case []any:
		for _, e := range x {
			if s, ok := e.(string); ok && jsonLDKinds[s] {
				return true
			}
		}
	}
	return false
}

// links lists the page's links once each, with the area they sit in.
func links(body *html.Node, base *url.URL) []Link {
	var out []Link
	seen := map[string]bool{}
	var visit func(n *html.Node, area string)
	visit = func(n *html.Node, area string) {
		if len(out) >= MaxLinks {
			return
		}
		if n.Type == html.ElementNode {
			switch n.DataAtom {
			case atom.Nav, atom.Header, atom.Footer:
				if area == "main" {
					area = n.Data
				}
			case atom.A:
				if u := resolve(base, attr(n, "href")); u != "" && !seen[u] {
					seen[u] = true
					text := clean(textOf(n))
					if text == "" {
						text = clean(attr(n, "title"))
						if text == "" {
							text = clean(attr(n, "aria-label"))
						}
					}
					l := Link{URL: u, Text: cut(text, 200), Rel: attr(n, "rel"), Area: area}
					if to, err := url.Parse(u); err == nil && area == "main" && base != nil && to.Host != base.Host {
						l.Near = near(n)
					}
					out = append(out, l)
				}
				return
			}
			if role := attr(n, "role"); role == "navigation" && area == "main" {
				area = "nav"
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c, area)
		}
	}
	visit(body, "main")
	return out
}

// near is the text of the smallest block round a link that says something
// besides its links, or "" when that is more than a card's worth.
func near(a *html.Node) string {
	for n := a.Parent; n != nil && n.Type == html.ElementNode && n.DataAtom != atom.Body && n.DataAtom != atom.Main; n = n.Parent {
		said := clean(ownText(n))
		if len([]rune(said)) < 4 { // nothing, or what stands between links
			continue
		}
		if said = clean(textOf(n)); len(said) > MaxNear {
			return ""
		}
		return said
	}
	return ""
}

// ownText is a block's text but for its links'.
func ownText(n *html.Node) string {
	var b strings.Builder
	walk(n, func(c *html.Node) bool {
		if c.Type == html.TextNode {
			b.WriteString(c.Data + " ")
		}
		return c.Type != html.ElementNode || (c.DataAtom != atom.A && !dropped[c.DataAtom])
	})
	return b.String()
}

// mainOf finds the page's main content: <main>, role=main or the one
// <article>; else the body, whose chrome the Markdown writer skips.
func mainOf(body *html.Node) *html.Node {
	var mains, articles []*html.Node
	walk(body, func(n *html.Node) bool {
		if n.Type != html.ElementNode {
			return true
		}
		if dropped[n.DataAtom] {
			return false
		}
		if n.DataAtom == atom.Main || attr(n, "role") == "main" {
			mains = append(mains, n)
			return false
		}
		if n.DataAtom == atom.Article {
			articles = append(articles, n)
			return false
		}
		return true
	})
	for _, list := range [][]*html.Node{mains, articles} {
		if len(list) == 1 && len(clean(textOf(list[0]))) >= 200 {
			return list[0]
		}
	}
	return body
}

// skip tells whether a node is chrome or not content at all.
func skip(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return n.Type == html.CommentNode
	}
	if dropped[n.DataAtom] || chrome[n.DataAtom] {
		return true
	}
	if attr(n, "hidden") != "" || strings.EqualFold(attr(n, "aria-hidden"), "true") {
		return true
	}
	switch attr(n, "role") {
	case "navigation", "banner", "contentinfo", "search", "dialog", "complementary":
		return true
	}
	if style := strings.ReplaceAll(strings.ToLower(attr(n, "style")), " ", ""); strings.Contains(style, "display:none") {
		return true
	}
	return boilerplate.MatchString(attr(n, "class")) || boilerplate.MatchString(attr(n, "id"))
}

// markdown writes a node tree as Markdown.
type markdown struct {
	b        strings.Builder
	base     *url.URL
	headings []Heading
	list     []bool // ordered, per open list
	counts   []int
}

func (m *markdown) String() string {
	out := regexp.MustCompile(`\n{3,}`).ReplaceAllString(m.b.String(), "\n\n")
	return strings.TrimSpace(out)
}

func (m *markdown) br() {
	s := m.b.String()
	if s != "" && !strings.HasSuffix(s, "\n\n") {
		if strings.HasSuffix(s, "\n") {
			m.b.WriteString("\n")
		} else {
			m.b.WriteString("\n\n")
		}
	}
}

func (m *markdown) block(n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		m.node(c)
		if m.b.Len() > MaxText+1024 {
			return
		}
	}
}

func (m *markdown) node(n *html.Node) {
	if skip(n) {
		return
	}
	if n.Type == html.TextNode {
		m.text(n.Data)
		return
	}
	if n.Type != html.ElementNode {
		m.block(n)
		return
	}
	switch n.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		level := int(n.Data[1] - '0')
		text := clean(textOf(n))
		if text == "" {
			return
		}
		m.br()
		m.b.WriteString(strings.Repeat("#", level) + " " + text)
		m.br()
		m.headings = append(m.headings, Heading{Level: level, Text: text})
	case atom.P, atom.Div, atom.Section, atom.Article, atom.Main, atom.Blockquote, atom.Figure, atom.Address, atom.Dl:
		m.br()
		m.block(n)
		m.br()
	case atom.Br:
		m.b.WriteString("\n")
	case atom.Hr:
		m.br()
	case atom.Ul, atom.Ol:
		m.br()
		m.list = append(m.list, n.DataAtom == atom.Ol)
		m.counts = append(m.counts, 0)
		m.block(n)
		m.list, m.counts = m.list[:len(m.list)-1], m.counts[:len(m.counts)-1]
		m.br()
	case atom.Li:
		depth := len(m.list)
		if depth == 0 {
			depth = 1
			m.list, m.counts = append(m.list, false), append(m.counts, 0)
			defer func() { m.list, m.counts = m.list[:0], m.counts[:0] }()
		}
		s := m.b.String()
		if s != "" && !strings.HasSuffix(s, "\n") {
			m.b.WriteString("\n")
		}
		m.b.WriteString(strings.Repeat("  ", depth-1))
		if m.list[depth-1] {
			m.counts[depth-1]++
			m.b.WriteString(itoa(m.counts[depth-1]) + ". ")
		} else {
			m.b.WriteString("- ")
		}
		m.b.WriteString(clean(inline(n, m.base)))
		m.b.WriteString("\n")
	case atom.Dt, atom.Dd, atom.Figcaption, atom.Caption:
		m.b.WriteString("\n")
		m.b.WriteString(clean(inline(n, m.base)))
		m.b.WriteString("\n")
	case atom.Pre:
		m.br()
		m.b.WriteString("```\n" + strings.Trim(textOf(n), "\n") + "\n```")
		m.br()
	case atom.Table:
		m.br()
		m.table(n)
		m.br()
	case atom.A:
		text := clean(textOf(n))
		if u := resolve(m.base, attr(n, "href")); u != "" && text != "" {
			m.text("[" + text + "](" + u + ")")
		} else {
			m.text(text)
		}
	case atom.Strong, atom.B:
		if text := clean(textOf(n)); text != "" {
			m.text("**" + text + "**")
		}
	case atom.Img:
		if alt := clean(attr(n, "alt")); alt != "" {
			m.text(" " + alt + " ")
		}
	default:
		m.block(n)
	}
}

func (m *markdown) text(s string) {
	s = spaces.ReplaceAllString(s, " ")
	if strings.TrimSpace(s) == "" {
		if m.b.Len() > 0 && !strings.HasSuffix(m.b.String(), " ") && !strings.HasSuffix(m.b.String(), "\n") {
			m.b.WriteString(" ")
		}
		return
	}
	cur := m.b.String()
	if cur == "" || strings.HasSuffix(cur, "\n") {
		s = strings.TrimLeft(s, " ")
	}
	m.b.WriteString(s)
}

func (m *markdown) table(t *html.Node) {
	var rows [][]string
	walk(t, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.DataAtom == atom.Tr {
			var cells []string
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.ElementNode && (c.DataAtom == atom.Td || c.DataAtom == atom.Th) {
					cells = append(cells, strings.ReplaceAll(clean(textOf(c)), "|", "/"))
				}
			}
			if len(cells) > 0 {
				rows = append(rows, cells)
			}
			return false
		}
		return true
	})
	for i, r := range rows {
		m.b.WriteString("| " + strings.Join(r, " | ") + " |\n")
		if i == 0 {
			m.b.WriteString("|" + strings.Repeat(" --- |", len(r)) + "\n")
		}
	}
}

// inline writes a node's text with its links as Markdown links.
func inline(n *html.Node, base *url.URL) string {
	var b strings.Builder
	var visit func(n *html.Node)
	visit = func(n *html.Node) {
		if skip(n) {
			return
		}
		switch {
		case n.Type == html.TextNode:
			b.WriteString(n.Data)
		case n.Type == html.ElementNode && n.DataAtom == atom.A:
			text := clean(textOf(n))
			if u := resolve(base, attr(n, "href")); u != "" && text != "" {
				b.WriteString("[" + text + "](" + u + ")")
			} else {
				b.WriteString(text)
			}
		case n.Type == html.ElementNode && (n.DataAtom == atom.Ul || n.DataAtom == atom.Ol):
			// nested lists are flattened into the item's text
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				b.WriteString("; ")
				visit(c)
			}
		case n.Type == html.ElementNode && n.DataAtom == atom.Br:
			b.WriteString(" ")
		case n.Type == html.ElementNode && (n.DataAtom == atom.Strong || n.DataAtom == atom.B):
			if text := clean(textOf(n)); text != "" {
				b.WriteString("**" + text + "**")
			}
		default:
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				visit(c)
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		visit(c)
	}
	return b.String()
}

var (
	spaces   = regexp.MustCompile(`[\s\x{00a0}]+`)
	mdLink   = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	mdMarker = regexp.MustCompile(`(?m)^(#{1,6} |\s*- |\s*\d+\. |\| --- .*\n)`)
)

// plain is Markdown without its link targets and markers.
func plain(md string) string {
	s := mdLink.ReplaceAllString(md, "$1")
	s = mdMarker.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "```\n", "")
	s = strings.ReplaceAll(s, "**", "")
	s = regexp.MustCompile(` {2,}`).ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// firstTime is the first <time datetime> in the content, as RFC 3339.
func firstTime(root *html.Node) string {
	var out string
	walk(root, func(n *html.Node) bool {
		if out != "" {
			return false
		}
		if n.Type == html.ElementNode && n.DataAtom == atom.Time {
			if t := Time(attr(n, "datetime")); t != "" {
				out = t
			} else if t := Time(clean(textOf(n))); t != "" {
				out = t
			}
		}
		return true
	})
	return out
}

var layouts = []string{
	time.RFC3339, time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02",
	time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST",
	"2 Jan 2006", "02 Jan 2006", "January 2, 2006", "Jan 2, 2006", "2 January 2006", "January 2006", "2006/01/02", "01/02/2006",
}

// Time reads a date or time in the common forms of web pages and feeds as
// RFC 3339 in UTC; "" when it is none of them.
func Time(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 64 {
		return ""
	}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			if t.Year() < 1990 || t.Year() > 2100 {
				return ""
			}
			return t.UTC().Format(time.RFC3339)
		}
	}
	return ""
}

func walk(n *html.Node, fn func(*html.Node) bool) {
	if !fn(n) {
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, fn)
	}
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func textOf(n *html.Node) string {
	var b strings.Builder
	var visit func(n *html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteString(" ")
			return
		}
		if n.Type == html.ElementNode && dropped[n.DataAtom] && n.DataAtom != atom.Script {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(n)
	return b.String()
}

func clean(s string) string { return strings.TrimSpace(spaces.ReplaceAllString(s, " ")) }

// resolve makes an http(s) link absolute without its fragment; "" for any
// other scheme.
func resolve(base *url.URL, href string) string {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "#") {
		return ""
	}
	var u *url.URL
	var err error
	if base != nil {
		u, err = base.Parse(href)
	} else {
		u, err = url.Parse(href)
	}
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	u.Fragment = ""
	return u.String()
}

// cut shortens s to at most n bytes at a rune boundary.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return itoa(i/10) + string(rune('0'+i%10))
}
