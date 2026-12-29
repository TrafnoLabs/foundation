package copyto

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/SgtFlame/foundation/backend/features/text/sheet"
)

// cleaner takes out of a text what names something in the tenant it is in,
// and counts what it took out, for the person to be told.
type cleaner struct {
	host     string // this server's, whose own pages' addresses are links into it
	links    int    // links to things there, now plain words
	pictures int    // pictures kept there, not in the text
	files    int
	tables   int // tables and figures of an app's data, now as they last were
	linked   int // tables of apps' in a sheet
	formulas int // of a sheet, that read such a table
}

func (s side) cleaner() *cleaner {
	c := &cleaner{}
	if s.Base != nil {
		if u, err := url.Parse(s.Base(s.Context())); err == nil {
			c.host = strings.ToLower(u.Host)
		}
	}
	return c
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// stays tells what was taken out.
func (c *cleaner) stays() (out []string) {
	if c.links > 0 {
		out = append(out, "Links to things here: "+count(c.links, "becomes plain words", "become plain words"))
	}
	if c.pictures > 0 {
		out = append(out, count(c.pictures, "picture kept beside the text", "pictures kept beside the text"))
	}
	if c.files > 0 {
		out = append(out, count(c.files, "file in the text, whose name stays in its place", "files in the text, whose names stay in their place"))
	}
	if c.tables > 0 {
		out = append(out, count(c.tables, "live table or figure goes", "live tables and figures go")+" with the numbers of now, and no longer follows them")
	}
	if c.linked > 0 {
		out = append(out, count(c.linked, "table of an application in it", "tables of applications in it"))
	}
	if c.formulas > 0 {
		out = append(out, count(c.formulas, "cell that reads an app's table", "cells that read an app's table"))
	}
	return out
}

// inside tells whether an address leads to something in the tenant.
func (c *cleaner) inside(href string) bool {
	href = strings.TrimSpace(href)
	u, err := url.Parse(href)
	if err != nil {
		return strings.HasPrefix(strings.ToLower(href), "workbench:")
	}
	if strings.EqualFold(u.Scheme, "workbench") {
		return true
	}
	if u.Host != "" && !strings.EqualFold(u.Host, c.host) {
		return false
	}
	if u.Scheme != "" && u.Host == "" { // mailto:, data:
		return false
	}
	return strings.HasPrefix(u.Path, "/workbench") || strings.HasPrefix(u.Path, "/api/")
}

// Attributes that name a thing, a place in a room or a person.
var naming = []string{"id", "blockId", "author", "authorId", "user", "userId", "by", "thread", "comment", "entity", "record", "page"}

var marksOut = []string{"comment", "insertion", "deletion", "mention", "suggestion"}

// blocks may not be left without content.
var blocks = []string{"doc", "blockquote", "callout", "column", "listItem", "taskItem", "tableCell", "tableHeader"}

var paragraph = prosemirror.Node{Type: "paragraph"}

func words(text string, marks []prosemirror.Mark) []prosemirror.Node {
	if text == "" {
		return nil
	}
	return []prosemirror.Node{{Type: "text", Text: text, Marks: marks}}
}

func str(m map[string]any, key string) string { s, _ := m[key].(string); return s }

// Document cleans a document whole: suggestions nobody accepted are left out.
func (c *cleaner) document(n prosemirror.Node) prosemirror.Node {
	return c.node(prosemirror.RejectSuggestions(n))
}

func (c *cleaner) node(n prosemirror.Node) prosemirror.Node {
	n.Attrs, n.Marks = c.attrs(n.Attrs), c.marks(n.Marks)
	had := len(n.Content) > 0
	inline := n.Type == "paragraph" || n.Type == "heading"
	var out []prosemirror.Node
	for _, x := range n.Content {
		out = append(out, c.replaced(x, inline)...)
	}
	n.Content = out
	if had && (len(out) == 0 && slices.Contains(blocks, n.Type) || n.Type == "toggle" && len(out) == 1) {
		n.Content = append(n.Content, paragraph)
	}
	return n
}

// replaced is what stands in the copy where x stood.
func (c *cleaner) replaced(x prosemirror.Node, inline bool) []prosemirror.Node {
	para := func(text string) []prosemirror.Node {
		if inline {
			return words(text, nil)
		}
		p := paragraph
		p.Content = words(text, nil)
		return []prosemirror.Node{p}
	}
	switch x.Type {
	case prosemirror.BoundTable, prosemirror.BoundFigure:
		c.tables++
		var out []prosemirror.Node
		for _, b := range prosemirror.BoundBlocks(x) {
			out = append(out, c.node(b))
		}
		return out
	case "chip":
		if str(x.Attrs, "kind") == "date" {
			return []prosemirror.Node{{Type: "chip", Marks: c.marks(x.Marks), Attrs: map[string]any{"kind": "date", "date": x.Attrs["date"], "label": x.Attrs["label"]}}}
		}
		c.links++
		if str(x.Attrs, "label") == "" { // its text would be its id
			return nil
		}
		return words(prosemirror.ChipText(x), c.marks(x.Marks))
	case "mention":
		c.links++
		if l := str(x.Attrs, "label"); l != "" {
			return words("@"+l, c.marks(x.Marks))
		}
		return nil
	case "pageLink":
		c.links++
		return para(str(x.Attrs, "title"))
	case "embed":
		if c.inside(str(x.Attrs, "href")) {
			c.links++
			return para(str(x.Attrs, "title"))
		}
	case "fileBlock":
		if u := str(x.Attrs, "url"); u == "" || c.inside(u) {
			c.files++
			return para(str(x.Attrs, "name"))
		}
	case "image":
		if c.inside(str(x.Attrs, "src")) {
			c.pictures++
			text := str(x.Attrs, "caption")
			if text == "" {
				text = str(x.Attrs, "alt")
			}
			return para(text)
		}
	}
	return []prosemirror.Node{c.node(x)}
}

func (c *cleaner) marks(ms []prosemirror.Mark) (out []prosemirror.Mark) {
	for _, m := range ms {
		if slices.Contains(marksOut, m.Type) {
			continue
		}
		if m.Type == "link" && c.inside(str(m.Attrs, "href")) {
			c.links++
			continue
		}
		m.Attrs = c.attrs(m.Attrs)
		out = append(out, m)
	}
	return out
}

// attrs are a node's, and a document's own: its header and footer are
// documents themselves.
func (c *cleaner) attrs(a map[string]any) map[string]any {
	if a == nil {
		return nil
	}
	out := map[string]any{}
	for k, v := range a {
		if slices.Contains(naming, k) {
			if _, setup := v.(map[string]any); !setup { // a document's page is its paper
				continue
			}
		}
		if v, keep := c.value(v); keep {
			out[k] = v
		}
	}
	return out
}

func (c *cleaner) value(v any) (any, bool) {
	switch x := v.(type) {
	case string:
		return x, !c.inside(x)
	case []any:
		out := []any{}
		for _, y := range x {
			if y, keep := c.value(y); keep {
				out = append(out, y)
			}
		}
		return out, true
	case map[string]any:
		if _, isNode := x["type"].(string); isNode {
			raw, _ := json.Marshal(x)
			var n prosemirror.Node
			if json.Unmarshal(raw, &n) == nil {
				return c.document(n), true
			}
		}
		return c.attrs(x), true
	}
	return v, true
}

// rich cleans a document file, or a bare document as a record keeps one.
func (c *cleaner) rich(raw []byte) (doc prosemirror.Node, err error) {
	n, err := prosemirror.Parse(raw)
	if err != nil {
		return n, err
	}
	return c.document(n), nil
}

func envelope(doc prosemirror.Node) ([]byte, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return prosemirror.Envelope(raw)
}

var (
	mdLink = regexp.MustCompile(`(!?)\[((?:[^\[\]\\]|\\.|\[[^\[\]]*\])*)\]\(\s*<?([^\s)>]+)>?(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)`)
	mdRef  = regexp.MustCompile(`(?m)^ {0,3}\[[^\]\n]+\]:\s*<?([^\s>]+)>?.*\n?`)
	mdAuto = regexp.MustCompile(`<?\b(?:workbench:|https?://)[^\s<>()\[\]"']+>?`)
	mdBare = regexp.MustCompile(`(?m)(^|[\s"'(=])(/(?:workbench|api/v1)[/?][^\s<>()\[\]"']*)`)
)

// markdown cleans a Markdown text.
func (c *cleaner) markdown(md string) string {
	md = mdLink.ReplaceAllStringFunc(md, func(s string) string {
		m := mdLink.FindStringSubmatch(s)
		if !c.inside(m[3]) {
			if strings.Contains(m[2], "](") { // a picture that is a link
				return strings.Replace(s, m[2], c.markdown(m[2]), 1)
			}
			return s
		}
		if m[1] == "!" {
			c.pictures++
		} else {
			c.links++
		}
		return m[2]
	})
	md = mdRef.ReplaceAllStringFunc(md, func(s string) string {
		if !c.inside(mdRef.FindStringSubmatch(s)[1]) {
			return s
		}
		c.links++
		return ""
	})
	md = mdAuto.ReplaceAllStringFunc(md, func(s string) string {
		if !c.inside(strings.Trim(s, "<>")) {
			return s
		}
		c.links++
		return ""
	})
	return mdBare.ReplaceAllStringFunc(md, func(s string) string {
		c.links++
		return mdBare.FindStringSubmatch(s)[1]
	})
}

// sheet cleans a spreadsheet: tables of apps', what a model proposed, and
// formulas that read such a table are left out.
func (c *cleaner) sheet(raw []byte) ([]byte, error) {
	f, err := sheet.Parse(raw)
	if err != nil {
		return nil, err
	}
	var names []string // of rows that name a record
	for i := range f.Sheets {
		s := &f.Sheets[i]
		tables := s.Linked()
		c.tablesGone(s, tables)
		for _, r := range s.Rows {
			if slices.ContainsFunc(tables, func(l sheet.Linked) bool { return strings.HasPrefix(r, l.ID+"-") }) {
				names = append(names, r)
			}
		}
	}
	out, err := json.Marshal(f)
	if err != nil || len(names) == 0 {
		return out, err
	}
	// The longest first, so that none is taken for the start of another
	slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) })
	var pairs []string
	for i, n := range names {
		pairs = append(pairs, n, fmt.Sprintf("k%x%x", features.NewTSID()&0xffffff, i))
	}
	return []byte(strings.NewReplacer(pairs...).Replace(string(out))), nil
}

func (c *cleaner) tablesGone(s *sheet.Sheet, tables []sheet.Linked) {
	for _, l := range tables {
		delete(s.Extras, l.ID)
		delete(s.Extras, l.ID+"/cols")
	}
	for k := range s.Extras {
		if strings.HasPrefix(k, "~") {
			delete(s.Extras, k)
		}
	}
	for row, cells := range s.Cells {
		for col, cell := range cells {
			if cell.Lent {
				c.formulas++
				delete(cells, col)
			} else if slices.ContainsFunc(tables, func(l sheet.Linked) bool { return l.Holds(row, col) }) {
				delete(cells, col)
			}
		}
		if len(cells) == 0 {
			delete(s.Cells, row)
		}
	}
	c.linked += len(tables)
}
