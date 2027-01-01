package reader

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/SgtFlame/foundation/backend/features/text/epub"
)

//go:embed pages/*.html
var pageFiles embed.FS

//go:embed assets/* fonts/*.woff2 fonts/*.txt
var assetFiles embed.FS

var pages = template.Must(template.New("").ParseFS(pageFiles, "pages/*.html"))

// AssetsPath is where the script, the styles and the fonts are: the same
// for everybody, so a browser keeps them.
const AssetsPath = "/api/v1/reader/"

// assets is the address of this build's own files, which changes with them.
var assets = func() string {
	h := sha256.New()
	_ = fs.WalkDir(assetFiles, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := assetFiles.ReadFile(p)
		h.Write([]byte(p))
		h.Write(raw)
		return err
	})
	return AssetsPath + hex.EncodeToString(h.Sum(nil))[:12]
}()

var assetTypes = map[string]string{".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".woff2": "font/woff2", ".txt": "text/plain; charset=utf-8"}

// RegisterAssets serves the reader's own files, which say nothing of
// anybody's book.
func RegisterAssets(router gin.IRouter) {
	router.GET(AssetsPath+":build/:file", func(c *gin.Context) {
		name := path.Base(c.Param("file"))
		for _, dir := range []string{"assets/", "fonts/"} {
			if raw, err := assetFiles.ReadFile(dir + name); err == nil {
				c.Header("Cache-Control", "public, max-age=31536000, immutable")
				c.Header("X-Content-Type-Options", "nosniff")
				send(c, http.StatusOK, assetTypes[path.Ext(name)], raw)
				return
			}
		}
		c.Status(http.StatusNotFound)
	})
}

// send writes what an old phone on a slow line gets sooner when packed.
func send(c *gin.Context, status int, kind string, raw []byte) {
	if strings.HasPrefix(kind, "text/") && len(raw) > 1024 {
		c.Header("Vary", "Accept-Encoding")
		if strings.Contains(c.GetHeader("Accept-Encoding"), "gzip") {
			var b bytes.Buffer
			z := gzip.NewWriter(&b)
			_, _ = z.Write(raw)
			_ = z.Close()
			c.Header("Content-Encoding", "gzip")
			raw = b.Bytes()
		}
	}
	c.Data(status, kind, raw)
}

// frame is what every page has.
type frame struct {
	Assets, Base, Title, Author, Language string
	Dir                                   string
	Refresh                               string
	Look                                  Look
	Here                                  string // the page to come back to
}

func (s *Server) draw(c *gin.Context, status int, name string, data any) {
	var b bytes.Buffer
	if err := pages.ExecuteTemplate(&b, name, data); err != nil {
		log.Error(c.Request.Context(), log.Wrap(err), "cannot draw a page of a book")
		c.Status(http.StatusInternalServerError)
		return
	}
	// The one script is this build's own file: a script in a book was taken
	// out when it was opened, and would not run here if it had not been. A
	// book's pictures come from here alone, so opening it tells nobody.
	h := "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self'; font-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'self'"
	c.Header("Content-Security-Policy", h)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "same-origin")
	c.Header("X-Robots-Tag", "noindex")
	c.Header("Cache-Control", "no-store")
	send(c, status, "text/html; charset=utf-8", b.Bytes())
}

func (s *Server) frame(c *gin.Context, v Visit, b *opened) frame {
	f := frame{Assets: assets, Base: v.Base, Title: b.Title, Author: b.Author, Language: b.Language, Refresh: v.Refresh, Look: s.look(c.Request.Context(), v), Here: c.Request.URL.Path}
	if b.RTL {
		f.Dir = "rtl"
	}
	return f
}

// Refuse says why a book is not shown, for a feature's own pages about it.
func (s *Server) Refuse(c *gin.Context, err error) { s.refuse(c, err) }

// refuse says why a book is not shown.
func (s *Server) refuse(c *gin.Context, err error) {
	r := Refusal{}
	if !errors.As(err, &r) {
		log.Error(c.Request.Context(), log.Wrap(err), "cannot show a book")
		r = Refusal{Status: http.StatusInternalServerError, Message: "The book cannot be opened just now. Try again in a minute."}
	}
	s.draw(c, r.Status, "message.html", struct {
		frame
		Message string
	}{frame{Assets: assets, Title: "Reader", Refresh: r.Refresh, Look: firstLook()}, r.Message})
}

var notPage = Refusal{Status: http.StatusNotFound, Message: "This book has no such page."}

// Welcome is the first thing somebody sees who was sent a book.
type Welcome struct {
	Many bool   // for anybody: it names no reader, and the browser keeps the place
	To   string // whom it is for, or empty
	From string // who sent it, or empty
}

// Welcome opens a book at a link somebody was sent: one page with a button
// that starts it, and from then on the place its reader left it at.
func (s *Server) Welcome(find func(c *gin.Context) (Visit, Welcome, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		v, w, err := find(c)
		if err != nil {
			s.refuse(c, err)
			return
		}
		b, err := s.shelf.open(c.Request.Context(), s.deps().Read, v)
		if err != nil {
			s.refuse(c, err)
			return
		}
		if _, started := s.place(c.Request.Context(), v, b); started {
			s.start(c, v, b)
			return
		}
		s.draw(c, http.StatusOK, "welcome.html", struct {
			frame
			Welcome
			Told  string
			Cover bool
			Home  string
		}{s.frame(c, v, b), w, v.Note, b.Cover != "", home(c)})
	}
}

// home is how to put the page beside a phone's apps, in its browser's own
// words, or "" where it is no phone.
func home(c *gin.Context) string {
	switch a := c.GetHeader("User-Agent"); {
	case strings.Contains(a, "iPhone"), strings.Contains(a, "iPad"):
		return "To keep the book beside your apps: press the share button (a square with an arrow up), then “Add to Home Screen”."
	case strings.Contains(a, "Android"):
		return "To keep the book beside your apps: open the browser's menu, then “Add to Home screen”."
	}
	return ""
}

// homeFor is home for a book with an address of its own.
func homeFor(c *gin.Context, v Visit) string {
	if v.Book == "" {
		return ""
	}
	return home(c)
}

// start opens a book where its reader left it.
func (s *Server) start(c *gin.Context, v Visit, b *opened) {
	to := v.Base + "/p/0"
	if p, ok := s.place(c.Request.Context(), v, b); ok {
		to = fmt.Sprintf("%s/p/%d?at=%d#b%d", v.Base, p.Page, p.Block, p.Block)
	}
	c.Header("Cache-Control", "no-store")
	c.Redirect(http.StatusSeeOther, to)
}

type pageData struct {
	frame
	N, Block   int
	Chapter    string
	HTML       template.HTML
	Prev, Next string
	Percent    int
	Before     int
	Words      int
	All        int
	Found      bool
	Quote      string // where a passage is quoted; empty where none is
	Last       string // what stands after the last page
}

func (s *Server) page(c *gin.Context, v Visit, b *opened) {
	n, err := strconv.Atoi(c.Param("page"))
	if err != nil || n < 0 || n >= len(b.Pages) {
		s.refuse(c, notPage)
		return
	}
	at, _ := strconv.Atoi(c.Query("at"))
	p := b.Pages[n]
	d := pageData{frame: s.frame(c, v, b), N: n, Block: min(max(at, 0), max(len(p.Blocks)-1, 0)), Chapter: b.chapter(n), Before: b.before[n], Words: p.Words, All: b.words, Found: c.Query("found") != ""}
	d.Percent = b.percent(n, b.at(n, d.Block))
	d.HTML = template.HTML(strings.NewReplacer(`href="`+epub.PageLink, `href="`+v.Base+`/p/`, `src="`+epub.ImageLink, `src="`+v.Base+`/i/`).Replace(p.HTML))
	if n > 0 {
		d.Prev = fmt.Sprintf("%s/p/%d", v.Base, n-1)
	}
	if n+1 < len(b.Pages) {
		d.Next = fmt.Sprintf("%s/p/%d", v.Base, n+1)
	} else {
		d.Last = v.Last
	}
	if v.Quote != nil {
		d.Quote = fmt.Sprintf("%s/quote?page=%d", v.Base, n)
	}
	if v.Opened != nil {
		v.Opened(c.Request.Context(), p.Part)
	}
	// with no script this is all that is known of the place
	if err := s.keepPlace(c.Request.Context(), v, b, n, d.Block, -1); err != nil {
		log.Warn(c.Request.Context(), "cannot keep a reader's place: %v", err)
	}
	s.draw(c, http.StatusOK, "page.html", d)
}

// chapter is the name of the chapter a page is of: its own, else the last
// one before it.
func (b *opened) chapter(n int) string {
	for i := n; i >= 0; i-- {
		if t := b.Pages[i].Title; t != "" {
			return t
		}
	}
	return ""
}

func (s *Server) image(c *gin.Context, _ Visit, b *opened) {
	b.picture(c, c.Param("image"))
}

func (s *Server) cover(c *gin.Context, _ Visit, b *opened) { b.picture(c, b.Cover) }

func (b *opened) picture(c *gin.Context, id string) {
	for _, i := range b.Images {
		if i.ID == id {
			tag := `"` + b.Key + "-" + id + `"`
			// asked for again each time, so it goes when the book does
			c.Header("Cache-Control", "private, no-cache")
			c.Header("ETag", tag)
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
			if c.GetHeader("If-None-Match") == tag {
				c.Status(http.StatusNotModified)
				return
			}
			c.Data(http.StatusOK, i.Type, i.Data)
			return
		}
	}
	c.Status(http.StatusNotFound)
}

func (s *Server) styles(c *gin.Context, _ Visit, b *opened) {
	c.Header("Cache-Control", "private, no-cache")
	c.Header("X-Content-Type-Options", "nosniff")
	send(c, http.StatusOK, "text/css; charset=utf-8", []byte(b.Styles))
}

// About is what a card says of a book.
type About struct {
	Title   string `json:"title"`
	Author  string `json:"author,omitempty"`
	Cover   bool   `json:"cover"`
	Started bool   `json:"started"`
	Percent int    `json:"percent"`
	Adult   bool   `json:"adult,omitempty"`
}

func (s *Server) about(c *gin.Context, v Visit, b *opened) {
	a := About{Title: b.Title, Author: b.Author, Cover: b.Cover != "", Adult: v.Adult}
	if p, ok := s.place(c.Request.Context(), v, b); ok {
		a.Started, a.Percent = true, b.percent(p.Page, b.at(p.Page, p.Block))
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, a)
}

type contentsLine struct {
	epub.Entry
	Href string
	Here bool
}

func (s *Server) contents(c *gin.Context, v Visit, b *opened) {
	var lines []contentsLine
	p, started := s.place(c.Request.Context(), v, b)
	here := -1
	for i, e := range b.Contents {
		l := contentsLine{Entry: e, Href: fmt.Sprintf("%s/p/%d", v.Base, e.Page)}
		if e.ID != "" {
			l.Href += "#" + e.ID
		}
		lines = append(lines, l)
		if started && e.Page <= p.Page {
			here = i
		}
	}
	if here >= 0 {
		lines[here].Here = true
	}
	s.draw(c, http.StatusOK, "contents.html", struct {
		frame
		Lines    []contentsLine
		Started  bool
		Percent  int
		Cover    bool
		Warnings []string
		Note     string
		Download string
		Home     string
	}{s.frame(c, v, b), lines, started, b.percent(p.Page, b.at(p.Page, p.Block)), b.Cover != "", b.Warnings, v.Note, v.Download, homeFor(c, v)})
}

// found is one place a search found.
type found struct {
	Href, Chapter        string
	Before, Match, After string
}

const maxFound = 200

func (s *Server) search(c *gin.Context, v Visit, b *opened) {
	q := strings.Join(strings.Fields(c.Query("q")), " ")
	if len(q) > 200 {
		q = strings.ToValidUTF8(q[:200], "")
	}
	d := struct {
		frame
		Query string
		Found []found
		More  bool
	}{frame: s.frame(c, v, b), Query: q}
	if q != "" {
		d.Found, d.More = b.find(q, v.Base)
	}
	s.draw(c, http.StatusOK, "search.html", d)
}

// plain is a letter as a search compares it: small, with straight quotes.
func plain(r rune) rune {
	switch r {
	case '‘', '’', 'ʼ':
		return '\''
	case '“', '”':
		return '"'
	case '\u00a0':
		return ' '
	case '–', '—':
		return '-'
	}
	return unicode.ToLower(r)
}

func (b *opened) find(q, base string) ([]found, bool) {
	want := strings.Map(plain, q)
	var out []found
	for n, p := range b.Pages {
		for k, t := range p.Blocks {
			// a letter for a letter, so a place in one is a place in the other
			low := strings.Map(plain, t)
			for from := 0; ; {
				i := strings.Index(low[from:], want)
				if i < 0 {
					break
				}
				if len(out) == maxFound {
					return out, true
				}
				i += from
				from = i + len(want)
				start := utf8.RuneCountInString(low[:i])
				r := []rune(t)
				end := start + utf8.RuneCountInString(want)
				a, z := max(start-60, 0), min(end+80, len(r))
				f := found{Href: fmt.Sprintf("%s/p/%d?at=%d&found=1#b%d", base, n, k, k), Chapter: b.chapter(n), Before: string(r[a:start]), Match: string(r[start:end]), After: string(r[end:z])}
				// whole words at both ends
				if a > 0 {
					if i := strings.IndexByte(f.Before, ' '); i >= 0 {
						f.Before = f.Before[i+1:]
					}
					f.Before = "… " + f.Before
				}
				if z < len(r) {
					if i := strings.LastIndexByte(f.After, ' '); i > 0 {
						f.After = f.After[:i]
					}
					f.After += " …"
				}
				out = append(out, f)
			}
		}
	}
	return out, false
}

// ours tells that a change comes from the reader's own page.
func ours(c *gin.Context) bool {
	if o := c.GetHeader("Origin"); o != "" {
		u, err := url.Parse(o)
		return err == nil && u.Host == c.Request.Host
	}
	return true
}

func (s *Server) saveLook(c *gin.Context, v Visit, _ *opened) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	if !ours(c) || c.Request.ParseForm() != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	if err := s.keepLook(c.Request.Context(), v, lookFrom(c.Request.PostForm)); err != nil {
		s.refuse(c, err)
		return
	}
	if c.Request.PostForm.Get("script") != "" {
		c.Status(http.StatusNoContent)
		return
	}
	to := c.Request.PostForm.Get("here")
	if !strings.HasPrefix(to, v.Base+"/") || strings.ContainsAny(to, "\\\r\n") || path.Clean(to) != to {
		to = v.Base
	}
	c.Redirect(http.StatusSeeOther, to)
}

func (s *Server) savePlace(c *gin.Context, v Visit, b *opened) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<10)
	if !ours(c) || c.Request.ParseForm() != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	page, err := strconv.Atoi(c.Request.PostForm.Get("page"))
	block, blockErr := strconv.Atoi(c.Request.PostForm.Get("block"))
	if err != nil || blockErr != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	percent := -1 // as the page has it, which knows how much of the text is on the screen
	if n, err := strconv.Atoi(c.Request.PostForm.Get("percent")); err == nil && n >= 0 && n <= 100 {
		percent = n
	}
	if err := s.keepPlace(c.Request.Context(), v, b, page, block, percent); err != nil {
		s.refuse(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
