package epub

import (
	"strings"
)

// line is a line of the contents before its page is known.
type line struct {
	title, file, id string
	level           int
}

// contents reads a book's contents: its navigation document, else the NCX
// of an older one.
func (b *opening) contents(nav, ncx string) []line {
	var out []line
	if nav != "" {
		if raw, err := b.doc(nav); err == nil {
			if root, err := parse(raw); err == nil {
				var navs []*node
				root.all("nav", &navs)
				for _, n := range navs {
					if strings.Contains(n.attrs["epub:type"], "toc") || len(navs) == 1 {
						out = navLines(nav, n, 0, out)
						break
					}
				}
			}
		}
	}
	if len(out) == 0 && ncx != "" {
		if raw, err := b.doc(ncx); err == nil {
			if root, err := parseXML(raw); err == nil {
				if m := root.find("navmap"); m != nil {
					out = ncxLines(ncx, m, 0, out)
				}
			}
		}
	}
	return out
}

func navLines(file string, n *node, level int, out []line) []line {
	for _, k := range n.kids {
		switch k.tag {
		case "ol", "ul":
			out = navLines(file, k, level+1, out)
		case "li":
			for _, x := range k.kids {
				if (x.tag == "a" || x.tag == "span") && len(out) < maxEntries {
					l := line{title: short(x.words(), 200), level: max(level-1, 0)}
					if x.attrs["href"] != "" {
						l.file, l.id = resolve(file, x.attrs["href"])
					}
					out = append(out, l)
				}
			}
			out = navLines(file, k, level, out)
		}
	}
	return out
}

func ncxLines(file string, n *node, level int, out []line) []line {
	for _, k := range n.kids {
		if k.tag != "navpoint" || len(out) >= maxEntries {
			continue
		}
		l := line{level: level}
		for _, x := range k.kids {
			switch x.tag {
			case "navlabel":
				l.title = short(x.words(), 200)
			case "content":
				l.file, l.id = resolve(file, x.attrs["src"])
			}
		}
		out = ncxLines(file, k, level+1, append(out, l))
	}
	return out
}

// at is the page of a place in the book: its id's, else its file's first.
func (b *opening) at(file, id string) (place, bool) {
	if p, ok := b.places[file+"#"+id]; ok && id != "" {
		return p, p.page < len(b.out.Pages)
	}
	n, ok := b.starts[file]
	return place{page: n}, ok && n < len(b.out.Pages)
}

// link gives the contents and every link in the text its page, and a page
// the title the contents have for it.
func (b *opening) link(contents []line) {
	titled := map[int]bool{}
	for i, l := range contents {
		p, ok := b.at(l.file, l.id)
		if l.title == "" || !ok && l.file != "" {
			continue
		}
		if l.file == "" {
			// a heading over others goes where the first of them does
			for _, next := range contents[i+1:] {
				if next.level <= l.level {
					break
				}
				if p, ok = b.at(next.file, next.id); ok && next.file != "" {
					break
				}
			}
			if !ok {
				continue
			}
		}
		b.out.Contents = append(b.out.Contents, Entry{Title: l.title, Page: p.page, ID: p.id, Level: min(l.level, 5)})
		if !titled[p.page] {
			titled[p.page] = true
			b.out.Pages[p.page].Title = l.title
		}
	}
	for i := range b.out.Pages {
		b.out.Pages[i].HTML = b.linked(b.out.Pages[i].HTML)
	}
	if len(b.out.Contents) > 0 {
		return
	}
	for i, p := range b.out.Pages {
		if p.Title != "" {
			b.out.Contents = append(b.out.Contents, Entry{Title: p.Title, Page: i})
		}
	}
}

// linked puts pages in the place of the files that links were written to.
func (b *opening) linked(s string) string {
	const mark = `href="` + PageLink
	var out strings.Builder
	for {
		i := strings.Index(s, mark)
		if i < 0 {
			out.WriteString(s)
			return out.String()
		}
		out.WriteString(s[:i])
		s = s[i+len(mark):]
		j := strings.IndexByte(s, '"')
		file, id, _ := strings.Cut(unescape(s[:j]), "#")
		s = s[j+1:]
		if p, ok := b.at(file, id); ok {
			out.WriteString(mark + itoa(p.page))
			if p.id != "" {
				out.WriteString("#" + p.id)
			}
			out.WriteByte('"')
		}
	}
}
