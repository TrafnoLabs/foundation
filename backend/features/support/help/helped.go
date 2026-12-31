package supporthelp

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features"
	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/gin-gonic/gin"
)

func send(ctx context.Context, d Deps, tenant uint64, typ, target string, args map[string]any) error {
	r := d.Records.Bus.Execute(bus.Request{ServiceArgs: as(ctx, tenant), ID: fmt.Sprintf("help-%d", features.NewTSID()), Type: "support." + typ, Target: target, Args: quote(args)})
	if r.Common.Code >= 300 {
		return errors.New(r.Common.Message)
	}
	return nil
}

// may takes one of a visitor's few turns at something that is kept: burst at
// once and as many again in an hour.
func (s *Server) may(c *gin.Context, d Deps, tenant uint64, what string, burst float64) bool {
	return s.turn(c, d, tenant, what, burst/3600, burst)
}

// turn takes one of so many turns at what, rate more a second. Without
// somewhere to count there is none.
func (s *Server) turn(c *gin.Context, d Deps, tenant uint64, what string, rate, burst float64) bool {
	ctx := c.Request.Context()
	if d.JetStream == nil {
		return false
	}
	js, err := d.JetStream(ctx, tenant)
	if err != nil {
		return false
	}
	kv, err := calendarbook.RateBucket(ctx, js, fmt.Sprintf("sup_help_rate_%d", tenant), "Help pages' rate limits")
	if err != nil {
		return false
	}
	ok, _, err := calendarbook.Take(ctx, kv, what, rate, burst, d.now())
	return ok && err == nil
}

// helped takes the answer to Did this help?, or the words after it, from the
// form on an article, and goes back there.
func (s *Server) helped(c *gin.Context) {
	d := s.Deps()
	ctx := c.Request.Context()
	h, ok := s.open(c, d)
	if !ok {
		return
	}
	a, ok := one(ctx, d, h.tenant, c.Param("article"))
	if !ok || c.Param("title") != "helped" {
		s.gone(c, h)
		return
	}
	c.Header("Cache-Control", "no-store")
	if o := c.GetHeader("Origin"); o != "" { // another site's page answers for nobody
		if u, err := url.Parse(o); err != nil || !strings.EqualFold(u.Host, c.Request.Host) {
			c.String(http.StatusForbidden, "Answer on the page itself.")
			return
		}
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	answer, text := c.PostForm("answer"), strings.TrimSpace(c.PostForm("words"))
	if utf8.RuneCountInString(text) > 1000 {
		text = string([]rune(text)[:1000])
	}
	thanks := "words"
	var err error
	who := a.ID + "." + calendarbook.ClientKey(c)
	switch {
	case answer == "yes" || answer == "no":
		thanks = answer
		if s.may(c, d, h.tenant, "helped."+who, 1) {
			err = send(ctx, d, h.tenant, "article.helped", a.ID, map[string]any{"yes": answer == "yes"})
		}
	case text != "":
		if s.may(c, d, h.tenant, "words."+who, 3) {
			err = send(ctx, d, h.tenant, "article.helped", a.ID, map[string]any{"words": text})
		}
	default:
		thanks = "no"
	}
	if err != nil {
		s.trouble(c, err, "a reader's answer was refused")
		return
	}
	c.Redirect(http.StatusSeeOther, (&url.URL{Path: h.at(a), RawQuery: "thanks=" + thanks, Fragment: "helped"}).String())
}

// miss keeps what was looked for in vain.
func (s *Server) miss(c *gin.Context, d Deps, h centre, q string) {
	words, id := missed(q)
	if id == "" || !s.may(c, d, h.tenant, "miss."+calendarbook.ClientKey(c), 20) || !s.may(c, d, h.tenant, "misses", 300) {
		return
	}
	if err := send(c.Request.Context(), d, h.tenant, "help.missed", id, map[string]any{"words": words}); err != nil {
		log.Error(c.Request.Context(), err, "a search in vain was not kept")
	}
}

type siteURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

// sitemap lists the pages for search engines, when they may list them.
func (s *Server) sitemap(c *gin.Context, d Deps, h centre) {
	articles, err := public(c.Request.Context(), d, h.tenant)
	if err != nil {
		s.trouble(c, err, "the public articles could not be read")
		return
	}
	origin := originOf(c)
	out := struct {
		XMLName xml.Name  `xml:"urlset"`
		NS      string    `xml:"xmlns,attr"`
		URLs    []siteURL `xml:"url"`
	}{NS: "http://www.sitemaps.org/schemas/sitemap/0.9", URLs: []siteURL{{Loc: origin + h.path()}}}
	for _, a := range articles {
		day, _, _ := strings.Cut(a.PublishedAt, "T")
		out.URLs = append(out.URLs, siteURL{origin + (&url.URL{Path: h.at(a)}).String(), day})
	}
	raw, err := xml.Marshal(out)
	if err != nil {
		s.trouble(c, err, "the list of pages could not be written")
		return
	}
	c.Header("Cache-Control", "public, max-age=3600")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/xml; charset=utf-8", append([]byte(xml.Header), raw...))
}
