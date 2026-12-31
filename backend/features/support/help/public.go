package supporthelp

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/gin-gonic/gin"
)

//go:embed static/*
var files embed.FS

var pages = template.Must(template.ParseFS(files, "static/*.html"))

// Server serves the help pages.
type Server struct{ Deps func() Deps }

// Register adds the public routes to router (outside /api/v1: no session).
func Register(router gin.IRouter, deps func() Deps) {
	s := &Server{Deps: deps}
	router.GET(Path+":tenant", s.front)
	router.GET(Path+":tenant/:article", s.article)
	router.GET(Path+":tenant/:article/:title", s.article)
	router.GET(Path+":tenant/:article/:title/:n", s.picture) // :title is "i"
	router.POST(Path+":tenant/:article/:title", s.helped)    // :title is "helped"
	router.POST(Path+":tenant/:article", s.offer)            // :article is "offer"
}

type view struct {
	Title, Intro, Site, SiteName, Home, Origin string
	Back, Front                                template.CSS
	Found, Gone                                bool
	// the front page
	Shelves []shelfView
	// an article
	Name, Summary, Section, Date, At string
	Body                             template.HTML
	Near                             []linkView
	// Did this help? (forge 60k-2): where it goes, and what was answered
	Helped, Thanks string
	// a search: what was looked for, and what answers it
	Search bool
	Query  string
	Hits   []hitView
}

type hitView struct {
	linkView
	Around []piece
}

type shelfView struct {
	Name, Description string
	Articles          []linkView
}

type linkView struct{ Title, Summary, At string }

var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (h centre) colours() (back, front string) {
	back = strings.TrimSpace(h.Colour)
	if !hexColour.MatchString(back) {
		back = "#1c5fd4"
	}
	var r, g, b int
	_, _ = fmt.Sscanf(back, "#%02x%02x%02x", &r, &g, &b)
	if (299*r+587*g+114*b)/1000 > 150 {
		return back, "#111111"
	}
	return back, "#ffffff"
}

// site is the business's own, where the pages lead back to.
func (h centre) site() (at, name string) {
	u, err := url.Parse(strings.TrimSpace(h.Site))
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.User != nil {
		return "", ""
	}
	return u.String(), strings.TrimPrefix(u.Host, "www.")
}

func (h centre) view(c *gin.Context) view {
	back, front := h.colours()
	at, name := h.site()
	return view{Title: h.title(), Intro: strings.TrimSpace(h.Intro), Site: at, SiteName: name, Home: h.path(), Origin: originOf(c), Back: template.CSS(back), Front: template.CSS(front), Found: h.Found}
}

func originOf(c *gin.Context) string {
	scheme := "https"
	if c.Request.TLS == nil && !strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
		scheme = "http"
	}
	return scheme + "://" + c.Request.Host
}

// open is the help centre an address names, for a visitor who has not asked
// too often; it has answered when there is none.
func (s *Server) open(c *gin.Context, d Deps) (centre, bool) {
	tenant, err := strconv.ParseUint(c.Param("tenant"), 10, 64)
	if err != nil {
		s.gone(c, centre{})
		return centre{}, false
	}
	h, ok := find(c.Request.Context(), d, tenant)
	if !ok {
		s.gone(c, centre{})
		return centre{}, false
	}
	return h, s.allow(c, d, tenant)
}

func (s *Server) allow(c *gin.Context, d Deps, tenant uint64) bool {
	ctx := c.Request.Context()
	if d.JetStream == nil {
		return true
	}
	js, err := d.JetStream(ctx, tenant)
	if err != nil {
		return true
	}
	kv, err := calendarbook.RateBucket(ctx, js, fmt.Sprintf("sup_help_rate_%d", tenant), "Help pages' rate limits")
	if err != nil {
		return true
	}
	ok, wait, err := calendarbook.Take(ctx, kv, "view."+calendarbook.ClientKey(c), 5, 120, d.now())
	if err != nil || ok {
		return true
	}
	c.Header("Retry-After", fmt.Sprint(int(math.Ceil(wait.Seconds()))))
	c.Header("Cache-Control", "no-store")
	c.String(http.StatusTooManyRequests, "Too many requests. Wait a minute and try again.")
	return false
}

func (s *Server) draw(c *gin.Context, status int, name string, v view) {
	var b bytes.Buffer
	if err := pages.ExecuteTemplate(&b, name, v); err != nil {
		log.Error(c.Request.Context(), err, "cannot draw a help page")
		c.Status(http.StatusInternalServerError)
		return
	}
	if status == http.StatusOK && !v.Search {
		c.Header("Cache-Control", "public, max-age=60")
	} else {
		c.Header("Cache-Control", "no-store")
	}
	if status != http.StatusOK || !v.Found || v.Search {
		c.Header("X-Robots-Tag", "noindex")
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
	c.Header("Content-Security-Policy", "default-src 'none'; img-src 'self' https:; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'self'")
	c.Data(status, "text/html; charset=utf-8", b.Bytes())
}

// gone says that there is no such page, with the way to the others when the
// help centre is there.
func (s *Server) gone(c *gin.Context, h centre) {
	v := h.view(c)
	v.Gone = true
	if h.tenant == 0 {
		v.Home, v.Title = "", "Help"
	}
	s.draw(c, http.StatusNotFound, "gone.html", v)
}

func (s *Server) trouble(c *gin.Context, err error, what string) {
	log.With("what", what).Error(c.Request.Context(), err, "a help page could not be shown")
	c.Header("Cache-Control", "no-store")
	c.String(http.StatusServiceUnavailable, "This page cannot be shown just now. Try again in a moment.")
}

// front lists the articles in their sections.
func (s *Server) front(c *gin.Context) {
	d := s.Deps()
	h, ok := s.open(c, d)
	if !ok {
		return
	}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		s.look(c, d, h, q)
		return
	}
	all, err := shelves(c.Request.Context(), d, h.tenant)
	if err != nil {
		s.trouble(c, err, "the public articles could not be read")
		return
	}
	v := h.view(c)
	for _, sh := range all {
		out := shelfView{Name: strings.TrimSpace(sh.Section.Name), Description: strings.TrimSpace(sh.Section.Description)}
		for _, a := range sh.Articles {
			out.Articles = append(out.Articles, linkView{a.title(), strings.TrimSpace(a.Summary), h.at(a)})
		}
		v.Shelves = append(v.Shelves, out)
	}
	s.draw(c, http.StatusOK, "front.html", v)
}

// look shows what answers a search.
func (s *Server) look(c *gin.Context, d Deps, h centre, q string) {
	if r := []rune(q); len(r) > 200 {
		q = string(r[:200])
	}
	hits, err := search(c.Request.Context(), d, h.tenant, q, 30)
	if err != nil {
		s.trouble(c, err, "the public articles could not be searched")
		return
	}
	v := h.view(c)
	v.Search, v.Query = true, q
	for _, f := range hits {
		v.Hits = append(v.Hits, hitView{linkView{f.Article.title(), strings.TrimSpace(f.Article.Summary), h.at(f.Article)}, f.Around})
	}
	if len(hits) == 0 {
		s.miss(c, d, h, q)
	}
	s.draw(c, http.StatusOK, "search.html", v)
}

// read is an article's document, fit for the page, with its pictures.
func (s *Server) read(ctx context.Context, d Deps, h centre, a article, origin string, others []article) (prosemirror.Node, []picture, error) {
	doc, err := document(ctx, d, h.tenant, a)
	if err != nil {
		return prosemirror.Node{}, nil, err
	}
	doc, pictures := publicly(doc, func(n int) string { return pictureAt(h, a, n) }, func(page string) (string, string) {
		for _, o := range others {
			if o.Page == page && page != "" {
				return origin + h.at(o), o.title()
			}
		}
		return "", ""
	})
	return doc, pictures, nil
}

func (s *Server) article(c *gin.Context) {
	d := s.Deps()
	ctx := c.Request.Context()
	h, ok := s.open(c, d)
	if !ok {
		return
	}
	if c.Param("article") == "sitemap.xml" && c.Param("title") == "" && h.Found {
		s.sitemap(c, d, h)
		return
	}
	a, ok := one(ctx, d, h.tenant, c.Param("article"))
	if !ok {
		s.gone(c, h)
		return
	}
	if c.Param("title") != Slug(a.title()) { // renamed since, or cut short
		c.Header("Cache-Control", "no-store")
		c.Redirect(http.StatusFound, (&url.URL{Path: h.at(a)}).String())
		return
	}
	all, err := shelves(ctx, d, h.tenant)
	if err != nil {
		s.trouble(c, err, "the public articles could not be read")
		return
	}
	v := h.view(c)
	v.Name, v.Summary, v.At = a.title(), strings.TrimSpace(a.Summary), h.at(a)
	v.Helped = h.path() + "/" + a.ID + "/helped"
	if t := c.Query("thanks"); t == "yes" || t == "no" || t == "words" {
		v.Thanks = t
	}
	if at, err := time.Parse(time.RFC3339Nano, a.PublishedAt); err == nil {
		v.Date = at.UTC().Format("January 2, 2006")
	}
	var others []article
	for _, sh := range all {
		others = append(others, sh.Articles...)
		here := false
		for _, o := range sh.Articles {
			here = here || o.ID == a.ID
		}
		if !here {
			continue
		}
		v.Section = strings.TrimSpace(sh.Section.Name)
		for _, o := range sh.Articles {
			if o.ID != a.ID && len(v.Near) < 8 {
				v.Near = append(v.Near, linkView{o.title(), "", h.at(o)})
			}
		}
	}
	doc, _, err := s.read(ctx, d, h, a, v.Origin, others)
	if err != nil {
		s.trouble(c, err, "a public article could not be read")
		return
	}
	// prosemirror.HTML escapes every text and keeps only safe links
	v.Body = template.HTML(prosemirror.HTML(doc))
	s.draw(c, http.StatusOK, "article.html", v)
}

func (s *Server) picture(c *gin.Context) {
	d := s.Deps()
	ctx := c.Request.Context()
	n, err := strconv.Atoi(c.Param("n"))
	tenant, _ := strconv.ParseUint(c.Param("tenant"), 10, 64)
	h, ok := find(ctx, d, tenant)
	if !ok || err != nil || c.Param("title") != "i" {
		c.Status(http.StatusNotFound)
		return
	}
	a, ok := one(ctx, d, h.tenant, c.Param("article"))
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	_, pictures, err := s.read(ctx, d, h, a, "", nil)
	if err != nil {
		s.trouble(c, err, "a public article's picture could not be read")
		return
	}
	if n < 1 || n > len(pictures) {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "public, max-age=300")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'")
	c.Data(http.StatusOK, pictures[n-1].Type, pictures[n-1].Data)
}
