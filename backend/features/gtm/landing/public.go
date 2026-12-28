package gtmlanding

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	gtmprefs "github.com/SgtFlame/foundation/backend/features/gtm/prefs"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
	"github.com/gin-gonic/gin"
)

// App is the Go to market app, whose principal reads published pages.
const App = "gtm"

// Entities.
const (
	EntityPage = "gtmLandingPage"
	EntitySlug = "gtmLandingSlug"
)

// Deps are what landing pages read through.
type Deps struct {
	Records   data.Deps
	JetStream gtmprefs.JetStreamFor
	// Base is the tenant's public address, for form links and the
	// canonical address.
	Base Base
	// Script gives the tracking snippet's address for a tenant (forge
	// 62f-2), or empty while tracking is off; nil for none.
	Script func(ctx context.Context, tenant uint64) string
	// Joins gives join sections' links (forge 68u-1); nil for none.
	Joins Joins
	// Assets reads the uploaded images a page names (forge 62f-5), and
	// Files opens their files; nil for none.
	Assets AssetsFunc
	Files  Opener
	// Goods gives products and collection sections what the tenant's shop
	// sells (forge 74a-2); nil for none.
	Goods GoodsFunc
	// Now is the clock (time.Now when nil), for tests.
	Now func() time.Time
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// Server serves landing pages.
type Server struct{ Deps func() Deps }

// Register adds the landing page route (outside /api/v1: no session).
func Register(router gin.IRouter, deps func() Deps) {
	s := &Server{Deps: deps}
	router.GET(Path+":tenant/:slug", s.page)
	router.GET(Path+":tenant/:slug/i/:asset", s.image)
}

// Published is what a published page shows: the design as it was
// published, which later edits do not change until it is published again.
type Published struct {
	Title       string                `json:"title"`
	Description string                `json:"description"`
	Sections    []landinghtml.Section `json:"sections"`
	Theme       landinghtml.Theme     `json:"theme"`
}

func get(args features.ServiceArgs, d Deps, entity, id string) data.Record {
	raw, _ := json.Marshal(id)
	res, err := data.Find(args, d.Records, data.Query{Entity: entity, Where: map[string]json.RawMessage{"_id": raw}, Limit: 1})
	if err != nil || len(res.Records) == 0 {
		return nil
	}
	return res.Records[0]
}

func str(r data.Record, field string) string {
	var s string
	_ = json.Unmarshal(r[field], &s)
	return s
}

// Find reads the page published at slug in tenant, as the app: the slug's
// claim names the page, which must still be published under that slug.
func Find(ctx context.Context, d Deps, tenant uint64, slug string) (string, *Published, bool) {
	if !ValidSlug(slug) || authz.HeldWhy(tenant, App) != "" {
		return "", nil, false
	}
	as := features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, App)}
	claim := get(as, d, EntitySlug, slug)
	if claim == nil {
		return "", nil, false
	}
	id := str(claim, "page")
	r := get(as, d, EntityPage, id)
	if r == nil || str(r, "status") != "published" || str(r, "publishedSlug") != slug {
		return "", nil, false
	}
	var p Published
	if json.Unmarshal(r["published"], &p) != nil {
		return "", nil, false
	}
	return id, &p, true
}

func (s *Server) page(c *gin.Context) {
	d := s.Deps()
	ctx := c.Request.Context()
	tenant, err := strconv.ParseUint(c.Param("tenant"), 10, 64)
	slug := c.Param("slug")
	if err != nil || tenant == 0 || !ValidSlug(slug) {
		notFound(c)
		return
	}
	if !s.allow(c, d, tenant) {
		return
	}
	_, p, ok := Find(ctx, d, tenant, slug)
	if !ok {
		notFound(c)
		return
	}
	base := ""
	if d.Base != nil {
		base = strings.TrimSpace(d.Base(ctx, tenant))
	}
	o := landinghtml.Options{FormBase: FormBase(base)}
	if base != "" {
		o.Canonical = URL(base, tenant, slug)
	}
	script := ""
	if d.Script != nil {
		script = d.Script(ctx, tenant)
	}
	o.Script = script
	if ids := InvitesOf(p.Sections); d.Joins != nil && len(ids) > 0 {
		o.Joins = d.Joins(ctx, tenant, ids)
	}
	if ids := landinghtml.Assets(p.Sections); d.Assets != nil && len(ids) > 0 && base != "" {
		o.Assets = PublicURLs(base, tenant, slug, d.Assets(ctx, tenant, ids))
	}
	o.Goods = d.Goods.of(ctx, tenant, p.Sections)
	res := landinghtml.Render(landinghtml.Page{Title: p.Title, Description: p.Description, Sections: p.Sections, Theme: p.Theme}, o)
	Headers(c, script, base, len(res.Forms) > 0)
	c.String(http.StatusOK, res.HTML)
}

// Headers are what a page drawn by landinghtml is sent with (a shop's too,
// forge 74a-2): it may run the tracking script and frame the tenant's forms,
// and nothing else.
func Headers(c *gin.Context, script, base string, forms bool) {
	scripts, frames := "'none'", "'none'"
	if u, err := url.Parse(script); err == nil && u.Host != "" {
		scripts = u.Scheme + "://" + u.Host
	}
	if u, err := url.Parse(FormBase(base)); err == nil && u.Host != "" && forms {
		frames = u.Scheme + "://" + u.Host
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "public, max-age=60")
	c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; img-src https: http:; style-src 'unsafe-inline'; script-src "+scripts+"; connect-src "+scripts+"; frame-src "+frames+"; form-action 'none'; base-uri 'none'; frame-ancestors 'self'")
}

func notFound(c *gin.Context) {
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	c.String(http.StatusNotFound, `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Page not found</title><style>body{font-family:system-ui,sans-serif;max-width:560px;margin:15vh auto;padding:0 24px;color:#374151}</style></head><body><h1>Page not found</h1><p>This page does not exist or is no longer published.</p></body></html>`)
}

// allow takes one of the visitor's tokens, per tenant and address, in the
// tenant's JetStream so every process shares the limit.
func (s *Server) allow(c *gin.Context, d Deps, tenant uint64) bool {
	ctx := c.Request.Context()
	if d.JetStream == nil {
		return true
	}
	js, err := d.JetStream(ctx, tenant)
	if err != nil {
		return true
	}
	kv, err := calendarbook.RateBucket(ctx, js, fmt.Sprintf("gtm_land_rate_%d", tenant), "Landing pages' rate limits (forge 62f-1)")
	if err != nil {
		return true
	}
	ok, wait, err := calendarbook.Take(ctx, kv, "view."+calendarbook.ClientKey(c), 3, 60, d.now())
	if err != nil || ok {
		return true
	}
	c.Header("Retry-After", fmt.Sprint(int(math.Ceil(wait.Seconds()))))
	c.String(http.StatusTooManyRequests, "Too many requests. Wait a minute and try again.")
	return false
}
