package supporthelp

import (
	"encoding/base64"
	"fmt"
	"maps"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// picture is one an article holds.
type picture struct {
	Type string
	Data []byte
}

// kinds are the pictures passed on: never SVG, which can hold a program.
var kinds = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

func pictureOf(src string) (picture, bool) {
	head, body, ok := strings.Cut(src, ",")
	t, isData := strings.CutPrefix(head, "data:")
	t, is64 := strings.CutSuffix(t, ";base64")
	if !ok || !isData || !is64 || !kinds[t] {
		return picture{}, false
	}
	raw, err := base64.StdEncoding.DecodeString(body)
	return picture{Type: t, Data: raw}, err == nil && len(raw) > 0
}

// publicly makes an article's document fit for the page: its headings one
// level down, since the page's title is the first; each picture it holds at
// an address of its own (at), one from elsewhere only over https and any
// other left out; and a link to another page of Docs to its article (link,
// empty when it has none, which leaves the words).
func publicly(doc prosemirror.Node, at func(n int) string, link func(page string) (to, title string)) (prosemirror.Node, []picture) {
	var pictures []picture
	var walk func(n prosemirror.Node) (prosemirror.Node, bool)
	walk = func(n prosemirror.Node) (prosemirror.Node, bool) {
		n.Attrs = maps.Clone(n.Attrs)
		attr := func(k string) string { s, _ := n.Attrs[k].(string); return s }
		switch n.Type {
		case "heading", "toggle":
			if l := number(n.Attrs["level"]); l > 0 {
				n.Attrs["level"] = float64(min(l+1, 6))
			} else if n.Type == "heading" {
				n.Attrs = map[string]any{"level": 2.0}
			}
		case "title":
			return n, false // the page's own, drawn from the article
		case "image":
			src := attr("src")
			if p, ok := pictureOf(src); ok {
				pictures = append(pictures, p)
				n.Attrs["src"] = at(len(pictures))
			} else if !strings.HasPrefix(strings.ToLower(src), "https://") {
				return n, false
			}
		case "pageLink":
			// the title of a page that is not public is nobody's outside
			to, title := link(attr("page"))
			if to == "" {
				return n, false
			}
			return prosemirror.Node{Type: "embed", Attrs: map[string]any{"title": title, "href": to}}, true
		case "fileBlock":
			if !strings.HasPrefix(attr("url"), "https://") && !strings.HasPrefix(attr("href"), "https://") {
				return n, false // a file of Axiom's inside
			}
		}
		if len(n.Marks) > 0 {
			marks := make([]prosemirror.Mark, 0, len(n.Marks))
			for _, m := range n.Marks {
				if m.Type == "link" {
					href, _ := m.Attrs["href"].(string)
					if page := pageOf(href); page != "" {
						to, _ := link(page)
						if to == "" {
							continue
						}
						m.Attrs = map[string]any{"href": to}
					}
				}
				marks = append(marks, m)
			}
			n.Marks = marks
		}
		var content []prosemirror.Node
		for _, c := range n.Content {
			if c, ok := walk(c); ok {
				content = append(content, c)
			}
		}
		n.Content = content
		return n, true
	}
	out, _ := walk(doc)
	return out, pictures
}

func number(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}

// pageOf is the page of Docs that a link inside Axiom leads to.
func pageOf(href string) string {
	_, id, _ := strings.Cut(href, "workbench:docsPage/")
	id, _, _ = strings.Cut(id, "?")
	id, _, _ = strings.Cut(id, "#")
	return id
}

// pictureAt is where an article's nth picture is: another address for every
// time it was published, so that a browser keeps it.
func pictureAt(h centre, a article, n int) string {
	return fmt.Sprintf("%s/%s/i/%d?v=%s", h.path(), a.ID, n, a.file())
}
