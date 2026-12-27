package prosemirror

import (
	"fmt"
	"html"
	"strings"
)

// HTML is a document as XHTML body content (forge 35d-1, for EPUB): well
// formed, every element closed, with suggestions rejected like the derived
// text. Footnotes are numbered links to an aside at the end; links keep
// only http, https and mailto; a chip is its label; a page's own atoms
// (page links, files, embeds) are links with their titles.
func HTML(doc Node) string {
	doc = RejectSuggestions(doc)
	h := &htmlRenderer{}
	var b strings.Builder
	for _, n := range doc.Content {
		h.block(&b, n)
	}
	if len(h.notes) > 0 {
		b.WriteString(`<aside epub:type="footnotes" class="footnotes"><ol>`)
		for i, note := range h.notes {
			fmt.Fprintf(&b, `<li id="fn%d" epub:type="footnote">%s</li>`, i+1, note)
		}
		b.WriteString(`</ol></aside>`)
	}
	return b.String()
}

type htmlRenderer struct {
	notes []string
}

func esc(s string) string { return html.EscapeString(stripControls(s)) }

func stripControls(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r != 0xFFFE && r != 0xFFFF {
			return r
		}
		return -1
	}, s)
}

func align(n Node) string {
	switch a := n.attr("textAlign"); a {
	case "center", "right", "justify":
		return ` style="text-align: ` + a + `"`
	}
	return ""
}

func (h *htmlRenderer) blocks(b *strings.Builder, nodes []Node) {
	for _, n := range nodes {
		h.block(b, n)
	}
}

func (h *htmlRenderer) block(b *strings.Builder, n Node) {
	switch n.Type {
	case "paragraph":
		b.WriteString("<p" + align(n) + ">" + h.inline(n.Content) + "</p>")
	case "heading", "title":
		level := min(max(n.intAttr("level", 1), 1), 6)
		fmt.Fprintf(b, "<h%d%s>%s</h%d>", level, align(n), h.inline(n.Content), level)
	case "poem":
		b.WriteString(`<div class="poem" style="white-space: pre-wrap; text-align: left">`)
		h.blocks(b, n.Content)
		b.WriteString("</div>")
	case "blockquote", "callout":
		b.WriteString("<blockquote>")
		h.blocks(b, n.Content)
		b.WriteString("</blockquote>")
	case "codeBlock", "code_block":
		b.WriteString("<pre><code>" + esc(plain(n)) + "</code></pre>")
	case "horizontalRule", "horizontal_rule", "pageBreak", "sectionBreak":
		if id := n.attr("anchor"); id != "" { // a place a book's contents lead to
			b.WriteString(`<hr id="` + esc(id) + `"/>`)
			return
		}
		b.WriteString("<hr/>")
	case "bulletList", "bullet_list", "taskList":
		b.WriteString("<ul>")
		for _, item := range n.Content {
			b.WriteString("<li>")
			if n.Type == "taskList" {
				if checked, _ := item.Attrs["checked"].(bool); checked {
					b.WriteString("☑ ")
				} else {
					b.WriteString("☐ ")
				}
			}
			h.blocks(b, item.Content)
			b.WriteString("</li>")
		}
		b.WriteString("</ul>")
	case "orderedList", "ordered_list":
		fmt.Fprintf(b, `<ol start="%d">`, n.intAttr("start", 1))
		for _, item := range n.Content {
			b.WriteString("<li>")
			h.blocks(b, item.Content)
			b.WriteString("</li>")
		}
		b.WriteString("</ol>")
	case BoundTable, BoundFigure:
		h.bound(b, n)
	case "table":
		b.WriteString("<table>")
		for _, row := range n.Content {
			b.WriteString("<tr>")
			for _, cell := range row.Content {
				tag := "td"
				if cell.Type == "tableHeader" {
					tag = "th"
				}
				span := ""
				if c := cell.intAttr("colspan", 1); c > 1 {
					span += fmt.Sprintf(` colspan="%d"`, c)
				}
				if r := cell.intAttr("rowspan", 1); r > 1 {
					span += fmt.Sprintf(` rowspan="%d"`, r)
				}
				b.WriteString("<" + tag + span + ">")
				h.blocks(b, cell.Content)
				b.WriteString("</" + tag + ">")
			}
			b.WriteString("</tr>")
		}
		b.WriteString("</table>")
	case "image":
		src, caption, place := n.attr("src"), n.attr("caption"), n.attr("place")
		switch place {
		case "page", "left", "right": // forge 81d-2
		default:
			place = "image"
		}
		switch {
		case src == "":
		case caption == "" && place == "image":
			fmt.Fprintf(b, `<p class="image"><img src="%s" alt="%s"/></p>`, esc(src), esc(n.attr("alt")))
		default:
			fmt.Fprintf(b, `<figure class="%s"><img src="%s" alt="%s"/>`, place, esc(src), esc(n.attr("alt")))
			if caption != "" {
				b.WriteString("<figcaption>" + esc(caption) + "</figcaption>")
			}
			b.WriteString("</figure>")
		}
	case "mathBlock", "math_display", "blockMath":
		b.WriteString(`<pre class="math">` + esc(latex(n)) + `</pre>`)
	case "tableOfContents":
	case "toggle":
		title, body := toggleParts(n)
		if level := n.intAttr("level", 0); level > 0 {
			fmt.Fprintf(b, "<h%d>%s</h%d>", min(level, 6), h.inline(title), min(level, 6))
		} else {
			b.WriteString("<p><strong>" + h.inline(title) + "</strong></p>")
		}
		h.blocks(b, body)
	case "columns", "column":
		h.blocks(b, n.Content)
	case "pageLink":
		b.WriteString("<p>" + esc(linkText(n.attr("title"), "Untitled")) + "</p>")
	case "fileBlock", "embed":
		label := linkText(n.attr("name"), linkText(n.attr("title"), n.attr("href")))
		href := n.attr("url")
		if href == "" {
			href = n.attr("href")
		}
		b.WriteString("<p>" + h.link(href, esc(label)) + "</p>")
	default:
		if len(n.Content) == 0 {
			return
		}
		if isInline(n.Content[0]) {
			b.WriteString("<p>" + h.inline(n.Content) + "</p>")
		} else {
			h.blocks(b, n.Content)
		}
	}
}

func safeLink(href string) bool {
	l := strings.ToLower(strings.TrimSpace(href))
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "mailto:")
}

func (h *htmlRenderer) link(href, inner string) string {
	if !safeLink(href) {
		return inner
	}
	return `<a href="` + esc(href) + `">` + inner + `</a>`
}

func (h *htmlRenderer) inline(nodes []Node) string {
	var b strings.Builder
	for _, n := range nodes {
		switch n.Type {
		case "text":
			s := esc(n.Text)
			for _, m := range n.Marks {
				switch m.Type {
				case "bold", "strong":
					s = "<strong>" + s + "</strong>"
				case "italic", "em":
					s = "<em>" + s + "</em>"
				case "underline":
					s = "<u>" + s + "</u>"
				case "strike", "strikethrough":
					s = "<s>" + s + "</s>"
				case "code":
					s = "<code>" + s + "</code>"
				case "superscript":
					s = "<sup>" + s + "</sup>"
				case "subscript":
					s = "<sub>" + s + "</sub>"
				}
			}
			for _, m := range n.Marks {
				if m.Type == "link" {
					s = h.link(m.attr("href"), s)
				}
			}
			b.WriteString(s)
		case "hardBreak", "hard_break":
			b.WriteString("<br/>")
		case "footnote", "footnoteReference":
			h.notes = append(h.notes, h.inline(n.Content))
			k := len(h.notes)
			fmt.Fprintf(&b, `<a epub:type="noteref" href="#fn%d"><sup>%d</sup></a>`, k, k)
		case "mention":
			b.WriteString(esc("@" + linkText(n.attr("label"), n.attr("id"))))
		case "chip":
			b.WriteString(esc(ChipText(n)))
		case "mathInline", "math_inline", "inlineMath":
			b.WriteString("<code>" + esc(latex(n)) + "</code>")
		case "image":
			fmt.Fprintf(&b, `<img src="%s" alt="%s"/>`, esc(n.attr("src")), esc(n.attr("alt")))
		default:
			b.WriteString(esc(atomText(n)))
		}
	}
	return b.String()
}
