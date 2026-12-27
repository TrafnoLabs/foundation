// Package epub writes EPUB 3 books (forge 35d-1, 35f-3 question 5): a zip
// of XHTML chapters, one per page, a navigation document from their
// headings, the cover and images, and metadata. Check holds the EPUBCheck
// rules the books it writes must pass, as the tests' fixtures.
package epub

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// Chapter is one page of the book: its title and its document.
type Chapter struct {
	ID    string // whatever its caller knows it by; it is not in the book
	Title string
	Doc   prosemirror.Node
	// Level is how deep it is in a novel's contents: 1 for a chapter in a
	// part, 0 for anything else.
	Level int
	// Above is a line over the title, such as Chapter 3; it is before the
	// title in the contents too.
	Above string
	// Short is its title in the contents, when another than the one over
	// it; Hidden leaves it out of them.
	Short  string
	Hidden bool
	// Picture stands over the title (forge 81d-2).
	Picture *Picture
	// Scenes are the titled scenes of the contents, each at a break of Doc:
	// a horizontalRule with the scene's id as its "anchor", or the
	// chapter's beginning when ID is empty.
	Scenes []SceneTitle
}

// Book is what Write takes.
type Book struct {
	Title    string
	Author   string
	Language string // a BCP 47 tag; "en" when empty
	ID       string // a stable identifier (a page's id); one from the title when empty
	Cover    []byte // a PNG or JPEG cover, optional
	Chapters []Chapter
	Modified time.Time
	// Novel sets the text as a novel is: a title page, first lines indented
	// with no room between paragraphs, stars between scenes, and only the
	// chapters in the contents, never a heading inside one (forge 81n-4).
	Novel bool
	// Edition is how a published book is made; nil for a plain copy to
	// read (forge 81d-2).
	Edition *Edition
}

// Written is a book and what it could not hold.
type Written struct {
	Bytes    []byte
	Warnings []string
	// Chapters is which page of the book each of its chapters is, from 0
	Chapters []int
}

var imageExt = map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp"}

type item struct {
	id, href, mediaType, props string
	data                       []byte
}

// Write writes a book.
func Write(b Book) (Written, error) {
	if b.Language == "" {
		b.Language = "en"
	}
	if b.Modified.IsZero() {
		b.Modified = time.Now()
	}
	if b.Title == "" {
		b.Title = "Untitled"
	}
	if b.ID == "" {
		sum := sha256.Sum256([]byte(b.Title + "\x00" + b.Author))
		b.ID = fmt.Sprintf("%x", sum[:16])
	}
	var warnings []string
	warned := map[string]bool{}
	warn := func(s string) {
		if !warned[s] {
			warned[s] = true
			warnings = append(warnings, s)
		}
	}
	var items []item
	images := 0
	type tocEntry struct {
		file, id, title string
		level           int
	}
	var toc []tocEntry
	var spine []string
	var chapters []int
	begins := "" // where the text itself does
	page := func(id, title, body string, linear bool) {
		items = append(items, item{id: id, href: id + ".xhtml", mediaType: "application/xhtml+xml", data: []byte(xhtml(title, b.Language, body))})
		if linear {
			spine = append(spine, id)
		}
	}
	if b.Novel && b.Edition == nil {
		body := `<section epub:type="titlepage" class="title-page"><h1>` + html.EscapeString(b.Title) + `</h1>`
		if b.Author != "" {
			body += `<p>` + html.EscapeString(b.Author) + `</p>`
		}
		page("title", b.Title, body+`</section>`, true)
	}
	var kept map[string]string // the pictures in the book, by their hash
	picture := func(data []byte, ct string) string {
		sum := fmt.Sprintf("%x", sha256.Sum256(data))
		if name := kept[sum]; name != "" {
			return name
		}
		if kept == nil {
			kept = map[string]string{}
		}
		images++
		name := fmt.Sprintf("images/img%d.%s", images, imageExt[ct])
		items = append(items, item{id: fmt.Sprintf("img%d", images), href: name, mediaType: ct, data: data})
		kept[sum] = name
		return name
	}
	// images: data URLs become files of the book; anything else is left
	// out (a book holds its resources)
	pictures := func(body string) string {
		body = eachImage(body, func(src string) string {
			ct, data, ok := dataURL(html.UnescapeString(src))
			if !ok || imageExt[ct] == "" {
				warn("left out a picture that is not part of the page")
				return ""
			}
			return picture(data, ct)
		})
		return noPicture.ReplaceAllString(body, "")
	}
	figure := func(p *Picture, class string) string {
		if p == nil {
			return ""
		}
		ct := pictureType(p.Data)
		if ct == "" {
			warn("left out a picture that is no PNG, JPEG, GIF or WebP")
			return ""
		}
		out := `<figure class="` + class + `"><img src="` + picture(p.Data, ct) + `" alt="` + esc(p.Alt) + `"/>`
		if p.Caption != "" {
			out += `<figcaption>` + esc(p.Caption) + `</figcaption>`
		}
		return out + `</figure>`
	}
	ed := b.Edition
	set := func(body string) string { return ed.breaks(pictures(body), pictures) }
	if ed != nil {
		// what stands before the contents, then the contents, when they are
		// printed, then what is listed in them
		listed := slices.IndexFunc(ed.Front, func(p Matter) bool { return p.Listed })
		if listed < 0 {
			listed = len(ed.Front)
		}
		for i, p := range append(slices.Clone(ed.Front), Matter{}) {
			if i == listed && ed.PrintContents {
				spine = append(spine, "nav")
			}
			if i == len(ed.Front) {
				break
			}
			id := fmt.Sprintf("front%d", i+1)
			page(id, p.name(), p.html(set, figure), true)
			if p.Listed {
				toc = append(toc, tocEntry{file: id + ".xhtml", title: p.name()})
			}
		}
	}
	for i, ch := range b.Chapters {
		body := prosemirror.HTML(ch.Doc)
		body = pictures(body)
		file := fmt.Sprintf("chapter%d.xhtml", i+1)
		h := 0
		body = heading.ReplaceAllStringFunc(body, func(tag string) string {
			h++
			return tag[:3] + fmt.Sprintf(` id="h%d"`, h) + tag[3:]
		})
		title := ch.Title
		heads := ""
		switch {
		case title == "" && b.Novel:
			title = "Beginning" // text before the first chapter has no title over it
		case title == "":
			title = "Untitled"
			fallthrough
		default:
			heads = `<h1 class="chapter-title">` + html.EscapeString(title) + `</h1>`
		}
		if ch.Above != "" {
			heads = `<h1 class="chapter-title"><span class="above">` + html.EscapeString(ch.Above) + `</span><br/>` + html.EscapeString(title) + `</h1>`
			title = ch.Above + ": " + title
		}
		level := ch.Level
		if ed != nil {
			body = ed.breaks(body, pictures)
			if ed.Design == DesignLiterary && title != "" {
				body = firstLetter(body)
			}
			heads = figure(ch.Picture, "head") + heads
			if ch.Title == "" {
				heads = ""
			}
		}
		if ch.Short != "" {
			title = ch.Short
		}
		if !ch.Hidden && (ed == nil || ed.Depth != DepthParts || level == 0) {
			toc = append(toc, tocEntry{file: file, title: title, level: level})
		}
		if ed != nil && ed.Depth == DepthScenes {
			for _, sc := range ch.Scenes {
				toc = append(toc, tocEntry{file: file, id: sc.ID, title: sc.Title, level: level + 1})
			}
		}
		for _, m := range headingText.FindAllStringSubmatch(body, -1) {
			level := int(m[1][0] - '0')
			if level <= 2 && !b.Novel {
				toc = append(toc, tocEntry{file: file, id: m[2], title: html.UnescapeString(tagText.ReplaceAllString(m[3], "")), level: level})
			}
		}
		doc := xhtml(title, b.Language, `<section epub:type="chapter">`+heads+body+`</section>`)
		if i == 0 {
			begins = file
		}
		items = append(items, item{id: fmt.Sprintf("ch%d", i+1), href: file, mediaType: "application/xhtml+xml", data: []byte(doc)})
		chapters = append(chapters, len(spine))
		spine = append(spine, fmt.Sprintf("ch%d", i+1))
	}
	if ed != nil {
		for i, p := range ed.Back {
			id := fmt.Sprintf("back%d", i+1)
			page(id, p.name(), p.html(set, figure), true)
			if p.Listed {
				toc = append(toc, tocEntry{file: id + ".xhtml", title: p.name()})
			}
		}
	}
	// the navigation document: chapters, each with its first two levels of
	// headings, or with its scenes
	var nav strings.Builder
	nav.WriteString(`<nav epub:type="toc" id="toc"><h1>Contents</h1>`)
	depth := -1 // of the entry written last
	for _, e := range toc {
		link := e.file
		if e.id != "" {
			link += "#" + e.id
		}
		level := min(e.level, depth+1) // none is deeper than the one it is under
		if level > depth {
			nav.WriteString(`<ol>`)
		} else {
			nav.WriteString(`</li>` + strings.Repeat(`</ol></li>`, depth-level))
		}
		nav.WriteString(`<li><a href="` + html.EscapeString(link) + `">` + html.EscapeString(e.title) + `</a>`)
		depth = level
	}
	if depth < 0 {
		// a list may not be empty
		nav.WriteString(`<ol><li><a href="` + begins + `">` + html.EscapeString(b.Title) + `</a>`)
		depth = 0
	}
	nav.WriteString(`</li>` + strings.Repeat(`</ol></li>`, depth) + `</ol></nav>`)
	if ed != nil && begins != "" {
		// where a reader opens the book the first time
		nav.WriteString(`<nav epub:type="landmarks" hidden="hidden"><h2>Guide</h2><ol>`)
		if ed.PrintContents { // else it is no page to go to
			nav.WriteString(`<li><a epub:type="toc" href="nav.xhtml">Contents</a></li>`)
		}
		nav.WriteString(`<li><a epub:type="bodymatter" href="` + begins + `">Beginning</a></li></ol></nav>`)
	}
	items = append(items, item{id: "nav", href: "nav.xhtml", mediaType: "application/xhtml+xml", props: "nav", data: []byte(xhtml("Contents", b.Language, nav.String()))})
	css := styleCSS
	if b.Novel {
		css += novelCSS
	}
	if ed != nil {
		css = styleCSS + ed.css()
	}
	items = append(items, item{id: "css", href: "style.css", mediaType: "text/css", data: []byte(css)})
	if len(b.Cover) > 0 {
		ct := "image/png"
		ext := "png"
		if bytes.HasPrefix(b.Cover, []byte{0xFF, 0xD8}) {
			ct, ext = "image/jpeg", "jpg"
		}
		items = append(items, item{id: "cover", href: "images/cover." + ext, mediaType: ct, props: "cover-image", data: b.Cover})
	}

	var opf strings.Builder
	opf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid" xml:lang="` + html.EscapeString(b.Language) + `">`)
	opf.WriteString(`<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">`)
	opf.WriteString(`<dc:identifier id="bookid">urn:axiom:` + html.EscapeString(b.ID) + `</dc:identifier>`)
	opf.WriteString(`<dc:title id="title">` + html.EscapeString(b.Title) + `</dc:title>`)
	opf.WriteString(`<dc:language>` + html.EscapeString(b.Language) + `</dc:language>`)
	if b.Author != "" {
		opf.WriteString(`<dc:creator id="author">` + html.EscapeString(b.Author) + `</dc:creator>`)
	}
	if ed != nil {
		opf.WriteString(ed.metadata(b))
	}
	opf.WriteString(`<meta property="dcterms:modified">` + b.Modified.UTC().Format("2006-01-02T15:04:05Z") + `</meta>`)
	opf.WriteString(`</metadata><manifest>`)
	for _, it := range items {
		props := ""
		if it.props != "" {
			props = ` properties="` + it.props + `"`
		}
		fmt.Fprintf(&opf, `<item id="%s" href="%s" media-type="%s"%s/>`, it.id, it.href, it.mediaType, props)
	}
	opf.WriteString(`</manifest><spine>`)
	for _, id := range spine {
		fmt.Fprintf(&opf, `<itemref idref="%s"/>`, id)
	}
	opf.WriteString(`</spine></package>`)

	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	// mimetype first and stored, as the container format requires
	w, err := z.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	if err != nil {
		return Written{}, err
	}
	if _, err := w.Write([]byte("application/epub+zip")); err != nil {
		return Written{}, err
	}
	put := func(name string, data []byte) error {
		how := zip.Deflate
		if strings.HasPrefix(name, "OEBPS/images/") {
			how = zip.Store // a picture is compressed already
		}
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: how})
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	}
	if err := put("META-INF/container.xml", []byte(containerXML)); err != nil {
		return Written{}, err
	}
	if err := put("OEBPS/content.opf", []byte(opf.String())); err != nil {
		return Written{}, err
	}
	for _, it := range items {
		if err := put("OEBPS/"+it.href, it.data); err != nil {
			return Written{}, err
		}
	}
	if err := z.Close(); err != nil {
		return Written{}, err
	}
	return Written{Bytes: buf.Bytes(), Warnings: warnings, Chapters: chapters}, nil
}

var (
	heading     = regexp.MustCompile(`<h[1-6]`)
	headingText = regexp.MustCompile(`<h([1-6]) id="(h\d+)"[^>]*>(.*?)</h[1-6]>`)
	noPicture   = regexp.MustCompile(`<p class="image"></p>|<figure class="[^"]*">(<figcaption>[^<]*</figcaption>)?</figure>`)
	tagText     = regexp.MustCompile(`<[^>]*>`)
)

// eachImage gives every image of a body the address to returns for its own,
// and leaves out one it returns none for. An address is the whole picture,
// megabytes of it, so it is found without a regular expression, which took
// a second for a book with ten.
func eachImage(body string, to func(src string) string) string {
	const begins = `<img src="`
	var out strings.Builder
	for {
		before, rest, found := strings.Cut(body, begins)
		src, rest, whole := strings.Cut(rest, `"`)
		more, after, closed := strings.Cut(rest, `/>`)
		if !found || !whole || !closed {
			break
		}
		out.WriteString(before)
		if src = to(src); src != "" {
			out.WriteString(begins + src + `"` + more + `/>`)
		}
		body = after
	}
	out.WriteString(body)
	return out.String()
}

// DataURL is a picture as an address, as documents hold their pictures.
func DataURL(contentType string, data []byte) string {
	return "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func dataURL(s string) (string, []byte, bool) {
	if !strings.HasPrefix(s, "data:") {
		return "", nil, false
	}
	head, payload, ok := strings.Cut(strings.TrimPrefix(s, "data:"), ",")
	if !ok || !strings.HasSuffix(head, ";base64") {
		return "", nil, false
	}
	b, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", nil, false
	}
	return strings.TrimSuffix(head, ";base64"), b, true
}

func xhtml(title, lang, body string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<!DOCTYPE html>` + "\n" +
		`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="` + html.EscapeString(lang) + `" lang="` + html.EscapeString(lang) + `">` +
		`<head><meta charset="utf-8"/><title>` + html.EscapeString(title) + `</title><link rel="stylesheet" type="text/css" href="style.css"/></head><body>` + body + `</body></html>`
}

const containerXML = `<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`

const styleCSS = `body { font-family: serif; line-height: 1.5; }
h1.chapter-title { margin-top: 2em; }
pre { white-space: pre-wrap; font-family: monospace; }
table { border-collapse: collapse; }
td, th { border: 1px solid #888; padding: 0.2em 0.4em; }
blockquote { margin-left: 1.5em; font-style: italic; }
img { max-width: 100%; }
figure { margin: 1.4em 0; text-align: center; page-break-inside: avoid; }
figcaption { font-size: 0.85em; font-style: italic; margin-top: 0.4em; text-align: center; }
figure.left { float: left; width: 45%; margin: 0.3em 1em 0.6em 0; }
figure.right { float: right; width: 45%; margin: 0.3em 0 0.6em 1em; }
figure.page { page-break-before: always; page-break-after: always; margin: 0; }
figure.page img { max-height: 95vh; }
figure.head { margin: 2em 0 1em; }
aside.footnotes { font-size: 0.85em; border-top: 1px solid #888; margin-top: 2em; }
`

const novelCSS = `p { margin: 0; text-indent: 1.4em; }
h1 + p, h2 + p, h3 + p, hr + p, blockquote p { text-indent: 0; }
h1, h2, h3 { text-align: center; }
h1.chapter-title { margin-bottom: 1.5em; page-break-before: always; }
.above { font-size: 0.7em; font-weight: normal; }
hr { border: 0; margin: 1.4em 0; text-align: center; }
hr::after { content: "* * *"; }
.title-page { text-align: center; }
.title-page h1 { margin-top: 5em; margin-bottom: 1em; }
.title-page p { text-indent: 0; }
`

// Check is the EPUBCheck rules a book Write makes must pass: the
// container (mimetype first and stored, container.xml naming the package),
// the package document (identifier, title, language, modified; every
// manifest item present and every file listed; the spine of XHTML items;
// one nav document with a toc), well-formed XHTML, links within the book
// reaching files and ids that exist, and no remote resources. It gives
// the problems found, none for a good book.
func Check(raw []byte) []string {
	var problems []string
	add := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return []string{"not a zip: " + err.Error()}
	}
	if len(z.File) == 0 || z.File[0].Name != "mimetype" || z.File[0].Method != zip.Store {
		add("mimetype is not the first entry, stored")
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		rc, err := f.Open()
		if err != nil {
			add("%s: %v", f.Name, err)
			continue
		}
		var b bytes.Buffer
		_, _ = b.ReadFrom(rc)
		rc.Close()
		files[f.Name] = b.Bytes()
	}
	if string(files["mimetype"]) != "application/epub+zip" {
		add("mimetype does not hold application/epub+zip")
	}
	var container struct {
		Rootfiles []struct {
			Path string `xml:"full-path,attr"`
			Type string `xml:"media-type,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := xml.Unmarshal(files["META-INF/container.xml"], &container); err != nil || len(container.Rootfiles) == 0 {
		add("META-INF/container.xml names no package document")
		return problems
	}
	opfPath := container.Rootfiles[0].Path
	var pkg struct {
		Version  string `xml:"version,attr"`
		UniqueID string `xml:"unique-identifier,attr"`
		Meta     struct {
			IDs   []struct{ ID, Value string } `xml:"identifier"`
			Title []string                     `xml:"title"`
			Lang  []string                     `xml:"language"`
			Metas []struct {
				Property string `xml:"property,attr"`
				Value    string `xml:",chardata"`
			} `xml:"meta"`
		} `xml:"metadata"`
		Items []struct {
			ID    string `xml:"id,attr"`
			Href  string `xml:"href,attr"`
			Type  string `xml:"media-type,attr"`
			Props string `xml:"properties,attr"`
		} `xml:"manifest>item"`
		Spine []struct {
			IDRef string `xml:"idref,attr"`
		} `xml:"spine>itemref"`
	}
	if err := xml.Unmarshal(files[opfPath], &pkg); err != nil {
		add("%s does not parse: %v", opfPath, err)
		return problems
	}
	if pkg.Version != "3.0" {
		add("the package is not version 3.0")
	}
	if len(pkg.Meta.IDs) == 0 || len(pkg.Meta.Title) == 0 || strings.TrimSpace(pkg.Meta.Title[0]) == "" || len(pkg.Meta.Lang) == 0 {
		add("the metadata lacks an identifier, a title or a language")
	}
	modified := false
	for _, m := range pkg.Meta.Metas {
		if m.Property == "dcterms:modified" && regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$`).MatchString(m.Value) {
			modified = true
		}
	}
	if !modified {
		add("the metadata lacks dcterms:modified as CCYY-MM-DDThh:mm:ssZ")
	}
	dir := ""
	if i := strings.LastIndex(opfPath, "/"); i >= 0 {
		dir = opfPath[:i+1]
	}
	byID := map[string]string{}
	listed := map[string]bool{opfPath: true, "mimetype": true, "META-INF/container.xml": true}
	navs := 0
	for _, it := range pkg.Items {
		path := dir + it.Href
		listed[path] = true
		byID[it.ID] = it.Type
		if _, ok := files[path]; !ok {
			add("manifest item %s is missing", it.Href)
		}
		if strings.Contains(it.Href, "://") {
			add("manifest item %s is remote", it.Href)
		}
		if strings.Contains(it.Props, "nav") {
			navs++
			if !bytes.Contains(files[path], []byte(`epub:type="toc"`)) {
				add("the nav document has no toc")
			}
		}
	}
	if navs != 1 {
		add("the package has %d nav documents, not one", navs)
	}
	for name := range files {
		if !listed[name] {
			add("%s is not in the manifest", name)
		}
	}
	if len(pkg.Spine) == 0 {
		add("the spine is empty")
	}
	for _, s := range pkg.Spine {
		if byID[s.IDRef] != "application/xhtml+xml" {
			add("spine item %s is not an XHTML item of the manifest", s.IDRef)
		}
	}
	// XHTML: well formed, links and images within the book
	ids := map[string]map[string]bool{}
	type ref struct{ from, to string }
	var refs []ref
	for _, it := range pkg.Items {
		if it.Type != "application/xhtml+xml" {
			continue
		}
		path := dir + it.Href
		d := xml.NewDecoder(bytes.NewReader(files[path]))
		ids[path] = map[string]bool{}
		for {
			tok, err := d.Token()
			if err != nil {
				if err.Error() != "EOF" {
					add("%s is not well formed: %v", it.Href, err)
				}
				break
			}
			if se, ok := tok.(xml.StartElement); ok {
				for _, a := range se.Attr {
					switch {
					case a.Name.Local == "id":
						ids[path][a.Value] = true
					case a.Name.Local == "href" && se.Name.Local == "a", a.Name.Local == "src":
						refs = append(refs, ref{path, a.Value})
					}
				}
			}
		}
	}
	for _, r := range refs {
		if strings.HasPrefix(r.to, "http://") || strings.HasPrefix(r.to, "https://") || strings.HasPrefix(r.to, "mailto:") {
			if strings.HasPrefix(r.to, "http") && strings.Contains(string(files[r.from]), `src="`+r.to) {
				add("%s uses a remote resource %s", r.from, r.to)
			}
			continue
		}
		if strings.HasPrefix(r.to, "data:") {
			add("%s uses a data URL", r.from)
			continue
		}
		file, frag, _ := strings.Cut(r.to, "#")
		target := r.from
		if file != "" {
			target = dir + file
		}
		if _, ok := files[target]; !ok {
			add("%s links to %s, which is not in the book", r.from, r.to)
			continue
		}
		if frag != "" && !ids[target][frag] {
			add("%s links to %s, which has no such id", r.from, r.to)
		}
	}
	return problems
}
