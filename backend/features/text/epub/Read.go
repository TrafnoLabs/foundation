package epub

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
	"unicode/utf8"
)

// Limits on a book that is read.
const (
	MaxBytes   = 64 << 20  // the file itself
	maxFiles   = 20000     // in it
	maxDoc     = 16 << 20  // one of its documents
	maxDocs    = 96 << 20  // all of them
	maxImage   = 12 << 20  // one picture
	maxImages  = 96 << 20  // all of them
	maxPages   = 5000      // the pages it is cut into
	maxEntries = 5000      // in its contents
	pageBytes  = 180 << 10 // a page is cut at the next paragraph past this
	headBytes  = 40 << 10  // and before a heading past this
)

// Why a book does not open. The texts are for the person who opens it.
var (
	ErrNotBook  = errors.New("This file is not an EPUB book, or it is damaged.")
	ErrLocked   = errors.New("This book is locked by the shop it came from, so it opens only in that shop's own app.")
	ErrFixed    = errors.New("This book has pages of a fixed size, like a comic or a picture book, which this reader cannot show yet.")
	ErrTooLarge = errors.New("This book is too large to open here.")
)

// Opened is a book made ready to read (forge 81n-1): its text as HTML of a
// short list of elements and attributes, cut into pages of a size an old
// phone draws at once, its pictures, and what of its styles is about the
// shape of the text. Nothing in it runs and nothing is fetched.
type Opened struct {
	Title    string  `json:"title"`
	Author   string  `json:"author,omitempty"`
	Language string  `json:"language,omitempty"`
	RTL      bool    `json:"rtl,omitempty"`
	Cover    string  `json:"cover,omitempty"` // a picture's id
	Pages    []Page  `json:"pages"`
	Contents []Entry `json:"contents,omitempty"`
	Images   []Image `json:"images,omitempty"`
	Styles   string  `json:"styles,omitempty"`
	// Warnings say what the reader leaves out.
	Warnings []string `json:"warnings,omitempty"`
}

// Page is a chapter, or a piece of a long one. Its paragraphs and the like
// have the ids b0, b1, ...; Blocks is their text.
type Page struct {
	Title  string   `json:"title,omitempty"`
	HTML   string   `json:"html"`
	Words  int      `json:"words"`
	Blocks []string `json:"blocks,omitempty"`
	// Part is which file of the book, in reading order from 0, the page is
	// of: a long one is several pages.
	Part int `json:"part"`
}

// Entry is a line of the contents: the page, and the id on it to go to.
type Entry struct {
	Title string `json:"title"`
	Page  int    `json:"page"`
	ID    string `json:"id,omitempty"`
	Level int    `json:"level,omitempty"`
}

// Image is a picture of a book.
type Image struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data []byte `json:"data"`
}

// PageLink is how a page's HTML names another page, before the reader's
// address is known: href="page:<n>#<id>"; ImageLink the same for a picture,
// src="image:<id>".
const (
	PageLink  = "page:"
	ImageLink = "image:"
)

type container struct {
	Rootfiles []struct {
		Path string `xml:"full-path,attr"`
		Type string `xml:"media-type,attr"`
	} `xml:"rootfiles>rootfile"`
}

type packageDoc struct {
	Meta struct {
		Title    []string `xml:"title"`
		Creator  []string `xml:"creator"`
		Language []string `xml:"language"`
		Metas    []struct {
			Property string `xml:"property,attr"`
			Name     string `xml:"name,attr"`
			Content  string `xml:"content,attr"`
			Value    string `xml:",chardata"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Items []struct {
		ID    string `xml:"id,attr"`
		Href  string `xml:"href,attr"`
		Type  string `xml:"media-type,attr"`
		Props string `xml:"properties,attr"`
	} `xml:"manifest>item"`
	Spine struct {
		Toc       string `xml:"toc,attr"`
		Direction string `xml:"page-progression-direction,attr"`
		Refs      []struct {
			IDRef string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

type encryption struct {
	Data []struct {
		Method struct {
			Algorithm string `xml:"Algorithm,attr"`
		} `xml:"EncryptionMethod"`
	} `xml:"EncryptedData"`
}

// fontMasks are the two ways a book hides its fonts from being copied out
// of it, which lock nothing else.
var fontMasks = map[string]bool{"http://www.idpf.org/2008/embedding": true, "http://ns.adobe.com/pdf/enc#RC": true}

// opening is a book being read.
type opening struct {
	files  map[string]*zip.File // by path, lower case too
	docs   int64
	types  map[string]string // a file's media type
	images map[string]string // a picture's path to its id
	size   int64
	out    *Opened
	warned map[string]bool
	// where every id somebody links to is, by file and id
	places map[string]place
	wanted map[string]bool
	starts map[string]int // the first page of a file
}

type place struct {
	page int
	id   string
}

func unmarshal(raw []byte, v any) error {
	d := xml.NewDecoder(bytes.NewReader(raw))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = charset
	return d.Decode(v)
}

// charset takes the encodings a book may name: what it says is UTF-8 or
// ASCII is read as it is, and Latin-1 is made into UTF-8.
func charset(label string, in io.Reader) (io.Reader, error) {
	switch strings.ToLower(label) {
	case "utf-8", "utf8", "us-ascii", "ascii":
		return in, nil
	case "iso-8859-1", "latin1", "windows-1252":
		raw, err := io.ReadAll(in)
		if err != nil {
			return nil, err
		}
		var b strings.Builder
		for _, c := range raw {
			b.WriteRune(rune(c))
		}
		return strings.NewReader(b.String()), nil
	}
	return nil, fmt.Errorf("the encoding %s is not read", label)
}

func (b *opening) warn(s string) {
	if !b.warned[s] {
		b.warned[s] = true
		b.out.Warnings = append(b.out.Warnings, s)
	}
}

// read is a file's bytes, at most limit.
func (b *opening) read(name string, limit int64) ([]byte, error) {
	f := b.files[name]
	if f == nil {
		f = b.files[strings.ToLower(name)]
	}
	if f == nil {
		return nil, fmt.Errorf("%s is not in the book", name)
	}
	if f.Flags&1 != 0 {
		return nil, ErrLocked
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, ErrTooLarge
	}
	return raw, nil
}

func (b *opening) doc(name string) ([]byte, error) {
	raw, err := b.read(name, maxDoc)
	if b.docs += int64(len(raw)); b.docs > maxDocs {
		return nil, ErrTooLarge
	}
	return bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), err
}

// resolve is the path in the book of an address written in one of its
// files, with its fragment; "" for one outside the book.
func resolve(from, href string) (file, id string) {
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" {
		return "", ""
	}
	if u.Path == "" {
		return from, u.Fragment
	}
	p := path.Clean(path.Join(path.Dir(from), u.Path))
	if strings.HasPrefix(u.Path, "/") {
		p = strings.TrimPrefix(path.Clean(u.Path), "/")
	}
	if p == "." || p == ".." || strings.HasPrefix(p, "../") {
		return "", ""
	}
	return p, u.Fragment
}

// Open reads a book that may come from anybody. A server opens one only in
// a child process (ChildReader).
func Open(raw []byte) (Opened, error) {
	if len(raw) > MaxBytes {
		return Opened{}, ErrTooLarge
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return Opened{}, ErrNotBook
	}
	if len(z.File) > maxFiles {
		return Opened{}, ErrTooLarge
	}
	out := Opened{Pages: []Page{}}
	b := &opening{files: map[string]*zip.File{}, types: map[string]string{}, images: map[string]string{}, out: &out,
		warned: map[string]bool{}, places: map[string]place{}, wanted: map[string]bool{}, starts: map[string]int{}}
	for _, f := range z.File {
		// the first of two files with one name
		for _, name := range []string{f.Name, strings.ToLower(f.Name)} {
			if b.files[name] == nil {
				b.files[name] = f
			}
		}
	}
	if err := b.locked(); err != nil {
		return Opened{}, err
	}
	var c container
	if raw, err := b.doc("META-INF/container.xml"); err != nil || unmarshal(raw, &c) != nil || len(c.Rootfiles) == 0 {
		return Opened{}, ErrNotBook
	}
	opf := path.Clean(c.Rootfiles[0].Path)
	var pkg packageDoc
	if raw, err := b.doc(opf); err != nil || unmarshal(raw, &pkg) != nil || len(pkg.Items) == 0 {
		return Opened{}, ErrNotBook
	}
	out.Title, out.Author = first(pkg.Meta.Title), strings.Join(cleaned(pkg.Meta.Creator), ", ")
	out.Language, out.RTL = langOf(first(pkg.Meta.Language)), pkg.Spine.Direction == "rtl"
	if out.Title == "" {
		out.Title = "Untitled"
	}
	coverID := ""
	for _, m := range pkg.Meta.Metas {
		if m.Property == "rendition:layout" && strings.TrimSpace(m.Value) == "pre-paginated" || m.Name == "fixed-layout" && m.Content == "true" {
			return Opened{}, ErrFixed
		}
		if m.Name == "cover" {
			coverID = m.Content
		}
	}

	byID := map[string]string{}
	nav, ncx, cover := "", "", ""
	var sheets []string
	for _, it := range pkg.Items {
		p, _ := resolve(opf, it.Href)
		if p == "" {
			continue
		}
		byID[it.ID], b.types[p] = p, strings.ToLower(it.Type)
		props := strings.Fields(it.Props)
		switch {
		case has(props, "nav"):
			nav = p
		case it.ID == pkg.Spine.Toc || ncx == "" && it.Type == "application/x-dtbncx+xml":
			ncx = p
		case it.Type == "text/css":
			sheets = append(sheets, p)
		}
		if has(props, "cover-image") || cover == "" && it.ID == coverID && coverID != "" {
			cover = p
		}
	}

	// the trees first, to know which ids are linked to
	var trees []tree
	seen := map[string]bool{}
	for at, ref := range pkg.Spine.Refs {
		p := byID[ref.IDRef]
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		raw, err := b.doc(p)
		switch {
		case errors.Is(err, ErrLocked), errors.Is(err, ErrTooLarge):
			return Opened{}, err
		case err != nil:
			b.warn("A chapter named in the book is missing from the file.")
			continue
		}
		root, err := parse(raw)
		if err != nil {
			b.warn("A chapter is damaged and is left out.")
			continue
		}
		trees = append(trees, tree{p, root, at})
	}
	contents := b.contents(nav, ncx)
	for _, e := range contents {
		b.wanted[e.file+"#"+e.id] = true
	}
	for _, t := range trees {
		b.want(t.file, t.root)
	}
	for _, t := range trees {
		if err := b.pages(t); err != nil {
			return Opened{}, err
		}
	}
	words := 0
	for _, p := range out.Pages {
		words += p.Words
	}
	if len(out.Pages) == 0 || words == 0 && len(out.Images) == 0 {
		return Opened{}, ErrNotBook
	}
	b.link(contents)
	if cover != "" {
		out.Cover = b.image(cover)
	}
	out.Styles = b.styles(sheets)
	return out, nil
}

type tree struct {
	file string
	root *node
	at   int
}

// locked tells a book whose text is encrypted.
func (b *opening) locked() error {
	raw, err := b.doc("META-INF/encryption.xml")
	if errors.Is(err, ErrLocked) {
		return err
	}
	if err != nil {
		return nil
	}
	var e encryption
	if unmarshal(raw, &e) != nil {
		return ErrLocked
	}
	for _, d := range e.Data {
		if !fontMasks[d.Method.Algorithm] {
			return ErrLocked
		}
	}
	return nil
}

// image takes a picture into the book and gives its id; "" for one that is
// not there, or no kind of picture every browser draws.
func (b *opening) image(file string) string {
	if id, ok := b.images[file]; ok {
		return id
	}
	b.images[file] = ""
	raw, err := b.read(file, maxImage)
	kind := pictureKind(raw)
	if err != nil || kind == "" || b.size+int64(len(raw)) > maxImages {
		b.warn("Some pictures cannot be shown.")
		return ""
	}
	b.size += int64(len(raw))
	id := fmt.Sprintf("i%d", len(b.out.Images)+1)
	b.out.Images = append(b.out.Images, Image{ID: id, Type: kind, Data: raw})
	b.images[file] = id
	return id
}

// pictureKind tells a picture by its bytes, never by what the book says.
func pictureKind(raw []byte) string {
	switch {
	case bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(raw, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	case bytes.HasPrefix(raw, []byte("GIF87a")), bytes.HasPrefix(raw, []byte("GIF89a")):
		return "image/gif"
	case len(raw) > 12 && string(raw[:4]) == "RIFF" && string(raw[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func cleaned(all []string) []string {
	var out []string
	for _, s := range all {
		if s = short(s, 300); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func first(all []string) string {
	if c := cleaned(all); len(c) > 0 {
		return c[0]
	}
	return ""
}

// short is text on one line, at most n bytes of it.
func short(s string, n int) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}

// langOf is a language tag, or "" for anything else.
func langOf(s string) string {
	if len(s) > 35 || s == "" {
		return ""
	}
	for _, c := range s {
		if !(c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return ""
		}
	}
	return s
}
