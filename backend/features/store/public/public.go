package storepublic

import (
	"context"
	"crypto/subtle"
	"encoding/xml"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/authz"
	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	gtmbook "github.com/SgtFlame/foundation/backend/features/gtm/book"
	gtmlanding "github.com/SgtFlame/foundation/backend/features/gtm/landing"
	gtmprefs "github.com/SgtFlame/foundation/backend/features/gtm/prefs"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/store/etsy"
	"github.com/SgtFlame/foundation/backend/features/store/listing"
	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
	"github.com/SgtFlame/foundation/backend/features/text/picture"
	"github.com/SgtFlame/foundation/backend/features/text/storehtml"
	"github.com/gin-gonic/gin"
)

var log = logging.In("store")

// Deps are what a shop is served with.
type Deps struct {
	Records   data.Deps
	JetStream gtmprefs.JetStreamFor
	Base      gtmlanding.Base
	// Files opens the pictures' files and Resize makes them small enough
	// for a page; without Resize a picture is sent as it is.
	Files  gtmlanding.Opener
	Resize picture.Resizer
	// Bring is what Bring picture fetches a seller's own pictures with (forge
	// 74e-1)
	Bring etsy.Deps
	// Listing is what the shop helper's nodes work with (forge 74e-2)
	Listing listing.Deps
	// Script, Joins and Assets are what a landing page's sections use, for
	// the shop's front page; nil for none.
	Script func(ctx context.Context, tenant uint64) string
	Joins  gtmlanding.Joins
	Assets gtmlanding.AssetsFunc
	// Book reaches the booking pages services are sold on (forge 74c-3)
	Book func() gtmbook.Deps
	// Links reaches the booking links people have in Calendar, which a shop
	// sells times of without Go to market (forge 28n-5)
	Links func() calendarbook.Personal
	Call  Caller           // reaches Stripe through Billing's connection
	Now   func() time.Time // time.Now when nil, for tests
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d Deps) base(ctx context.Context, tenant uint64) string {
	if d.Base == nil {
		return ""
	}
	return strings.TrimSpace(d.Base(ctx, tenant))
}

type server struct{ deps func() Deps }

// Register adds the shop's public routes, outside /api/v1: no session.
func Register(router gin.IRouter, deps func() Deps) {
	s := &server{deps: deps}
	at := router.Group(Path + ":tenant/:shop")
	at.GET("", s.page(front))
	at.GET("/all", s.page(func(v *visit) { v.list(nil) }))
	at.GET("/c/:slug", s.page(aCollection))
	at.GET("/p/:slug", s.page(aProduct))
	at.GET("/p/:slug/times", s.page(pickTime))
	at.GET("/policies/:slug", s.page(aPolicy))
	at.GET("/sitemap.xml", s.page(sitemap))
	at.GET("/i/:product/:file", s.picture)
	at.GET("/a/:asset", s.asset)
	at.GET("/cart", s.page(cartPage))
	at.POST("/cart", s.form("cart", 1, 40, changeCart))
	at.POST("/cart/add", s.form("cart", 1, 40, addToCart))
	at.POST("/checkout", s.form("checkout", 1.0/120, 8, checkout))
	at.GET("/o/:order", s.page(orderPage))
	at.GET("/o/:order/pay", s.page(payPage))
	at.POST("/o/:order/pay", s.form("checkout", 1.0/120, 8, payElsewhere))
	at.GET("/o/:order/receipt", s.page(orderReceipt))
	at.GET("/o/:order/time/:line", s.page(newTime))
	at.POST("/o/:order/time/:line", s.form("time", 1.0/30, 10, moveTime))
	at.POST("/o/:order/off/:line", s.form("time", 1.0/30, 10, callOff))
	at.POST("/o/:order/brief/:line", s.form("time", 1.0/30, 10, sendBrief))
	at.GET("/d/:token/:file", s.download)
	at.HEAD("/d/:token/:file", s.download)
	at.POST("/d/:token/ask", s.form("ask", 1.0/60, 5, askAgain))
}

// visit is one request for a page of an open shop.
type visit struct {
	*shop
	c      *gin.Context
	d      Deps
	tenant uint64
	base   string
}

// reach finds the open shop a request names, answering itself when there is
// none, when it is called something else now or when the visitor asks too
// often. A shop that is closed is not told from one that never was.
func (s *server) reach(c *gin.Context, d Deps, kind string, rate, burst float64) *visit {
	ctx := c.Request.Context()
	tenant, err := strconv.ParseUint(c.Param("tenant"), 10, 64)
	slug, key, sandbox := strings.Cut(c.Param("shop"), "~")
	none := func() *visit {
		say(c, http.StatusNotFound, storehtml.Site{}, "Shop not found", "There is no shop here, or it is closed for now.")
		return nil
	}
	if err != nil || tenant == 0 || !gtmlanding.ValidSlug(slug) {
		return none()
	}
	side := Main
	if sandbox {
		side = Sandbox
	}
	if !allow(c, d, tenant, kind, rate, burst) {
		return nil
	}
	v := &visit{c: c, d: d, tenant: tenant, base: d.base(ctx, tenant)}
	if v.shop, err = open(asVisitor(ctx, tenant), d.Records, v.base, side, false); err != nil {
		trouble(c, err)
		return nil
	}
	if v.shop == nil {
		return none()
	}
	held := authz.HeldWhy(tenant, App) != ""                     // its subscription ended: neither side sells
	browsing := c.Param("order") == "" && c.Param("token") == "" // a buyer keeps their order's page and its files, whatever became of the shop
	rest := strings.TrimPrefix(c.Request.URL.EscapedPath(), Path+c.Param("tenant")+"/"+c.Param("shop"))
	if q := c.Request.URL.RawQuery; q != "" {
		rest += "?" + q
	}
	if sandbox { // open to whoever has its address, whether the shop is or not
		if v.SandboxKey == "" || subtle.ConstantTimeCompare([]byte(key), []byte(v.SandboxKey)) != 1 || held && browsing {
			return none()
		}
		if v.Slug != slug { // the shop has another address since
			away(c, v.home+rest)
			return nil
		}
		return v
	}
	if (!v.Open || held) && browsing {
		return none()
	}
	if v.Slug == slug {
		return v
	}
	if old := moved[shopRecord](v.shop, entityShop, "s", slug); old != nil {
		away(c, v.home+rest)
		return nil
	}
	return none()
}

func (s *server) page(draw func(*visit)) gin.HandlerFunc {
	return func(c *gin.Context) {
		if v := s.reach(c, s.deps(), "view", 3, 60); v != nil {
			draw(v)
		}
	}
}

func away(c *gin.Context, to string) {
	c.Header("Cache-Control", "public, max-age=3600")
	c.Redirect(http.StatusMovedPermanently, to)
}

// send answers with a page, unless something could not be read for it.
func (v *visit) send(res landinghtml.Result, script string) {
	if v.failed != nil {
		trouble(v.c, v.failed)
		return
	}
	gtmlanding.Headers(v.c, script, v.base, len(res.Forms) > 0)
	if v.sells() { // Add to cart
		h := v.c.Writer.Header()
		h.Set("Content-Security-Policy", strings.Replace(h.Get("Content-Security-Policy"), "form-action 'none'", "form-action 'self'", 1))
	}
	if v.sandboxed() {
		v.c.Header("Cache-Control", "no-store") // somebody is trying what they just changed
		v.c.Header("X-Robots-Tag", "noindex")
	}
	v.c.String(http.StatusOK, res.HTML)
}

func (v *visit) dressed() storehtml.Site {
	theme := landinghtml.Theme{}
	if v.Published != nil {
		theme = v.Published.Theme
	}
	site := v.site(theme)
	if v.d.Script != nil && !v.sandboxed() { // a trial is no visit
		site.Script = v.d.Script(v.c.Request.Context(), v.tenant)
	}
	return site
}

func (v *visit) missing(what string) {
	if v.failed != nil {
		trouble(v.c, v.failed)
		return
	}
	say(v.c, http.StatusNotFound, v.dressed(), what+" not found", "It may have been taken off the shop. Have a look at what else there is.")
}

func front(v *visit) {
	ctx, site, d := v.c.Request.Context(), v.dressed(), v.design()
	site.FormBase = gtmlanding.FormBase(v.base)
	if ids := gtmlanding.InvitesOf(d.Sections); v.d.Joins != nil && len(ids) > 0 {
		site.Joins = v.d.Joins(ctx, v.tenant, ids)
	}
	if ids := landinghtml.Assets(d.Sections); v.d.Assets != nil && len(ids) > 0 {
		site.Assets = map[string]string{}
		for id := range v.d.Assets(ctx, v.tenant, ids) {
			site.Assets[id] = v.home + "/a/" + id
		}
	}
	v.send(storehtml.Home(site, landinghtml.Plain(v.Intro, 300), d.Sections), site.Script)
}

func (v *visit) list(c *collection) {
	page := 1
	if q := v.c.Query("page"); q != "" {
		if n, err := strconv.Atoi(q); err == nil {
			page = min(max(n, 1), maxPages)
		}
	}
	l := v.shop.list(c, page)
	if page > 1 && len(l.Cards) == 0 {
		v.missing("Page")
		return
	}
	site := v.dressed()
	v.send(storehtml.Listing(site, l), site.Script)
}

func aCollection(v *visit) {
	slug := v.c.Param("slug")
	if c := bySlug[collection](v.shop, entityCollection, slug); c != nil {
		v.list(c)
		return
	}
	if c := moved[collection](v.shop, entityCollection, "c", slug); c != nil {
		away(v.c, v.at("c", c.Slug))
		return
	}
	v.missing("Collection")
}

func aProduct(v *visit) {
	slug := v.c.Param("slug")
	if p := bySlug[product](v.shop, entityProduct, slug); p != nil && p.visible() {
		site := v.dressed()
		v.send(storehtml.Page(site, v.shop.page(*p)), site.Script)
		return
	}
	if p := moved[product](v.shop, entityProduct, "p", slug); p != nil && p.visible() && p.Slug != slug {
		away(v.c, v.at("p", p.Slug))
		return
	}
	v.missing("Product")
}

func aPolicy(v *visit) {
	for _, p := range v.policies() {
		if p.id == v.c.Param("slug") {
			site := v.dressed()
			v.send(storehtml.Policy(site, p.title, p.text, v.at("policies", p.id)), site.Script)
			return
		}
	}
	v.missing("Page")
}

func sitemap(v *visit) {
	if v.sandboxed() {
		v.missing("Page")
		return
	}
	type entry struct {
		Loc string `xml:"loc"`
	}
	urls := []entry{{v.home}, {v.home + "/all"}}
	for _, c := range v.collections(200) {
		urls = append(urls, entry{v.at("c", c.Slug)})
	}
	for _, p := range v.products(perPage * maxPages) {
		urls = append(urls, entry{v.at("p", p.Slug)})
	}
	for _, p := range v.policies() {
		urls = append(urls, entry{v.at("policies", p.id)})
	}
	raw, err := xml.Marshal(struct {
		XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []entry  `xml:"url"`
	}{URLs: urls})
	if v.failed != nil || err != nil {
		if err == nil {
			err = v.failed
		}
		trouble(v.c, err)
		return
	}
	v.c.Header("Cache-Control", "public, max-age=3600")
	v.c.Header("X-Content-Type-Options", "nosniff")
	v.c.Data(http.StatusOK, "application/xml; charset=utf-8", append([]byte(xml.Header), raw...))
}

// asset serves an uploaded marketing image the published front page names.
func (s *server) asset(c *gin.Context) {
	d := s.deps()
	v := s.reach(c, d, "image", 20, 200)
	if v == nil {
		return
	}
	id := c.Param("asset")
	if d.Files == nil || !slices.Contains(landinghtml.Assets(v.design().Sections), id) {
		c.Status(http.StatusNotFound)
		return
	}
	gtmlanding.ServeAsset(c, d.Records, d.Files, v.tenant, id)
}

// say answers with a page of words; search engines leave it out.
func say(c *gin.Context, status int, site storehtml.Site, title, text string) {
	gtmlanding.Headers(c, "", "", false)
	site.Script = ""
	c.Header("Cache-Control", "no-store")
	c.String(status, storehtml.Message(site, title, text).HTML)
}

// trouble answers when the shop could not be read, so that nobody is told
// that something is gone which is only out of reach for a moment.
func trouble(c *gin.Context, err error) {
	if c.Request.Context().Err() == nil {
		log.Error(c.Request.Context(), err, "a shop's page could not be read")
	}
	c.Header("Retry-After", "10")
	say(c, http.StatusServiceUnavailable, storehtml.Site{}, "Try again in a moment", "The shop cannot be reached just now.")
}

// allow takes one of the visitor's tokens, shared by every process.
func allow(c *gin.Context, d Deps, tenant uint64, kind string, rate, burst float64) bool {
	ctx := c.Request.Context()
	if d.JetStream == nil {
		return true
	}
	js, err := d.JetStream(ctx, tenant)
	if err != nil {
		return true
	}
	kv, err := calendarbook.RateBucket(ctx, js, fmt.Sprintf("store_rate_%d", tenant), "Public shops' rate limits (forge 74a-2)")
	if err != nil {
		return true
	}
	ok, wait, err := calendarbook.Take(ctx, kv, kind+"."+calendarbook.ClientKey(c), rate, burst, d.now())
	if err != nil || ok {
		return true
	}
	c.Header("Retry-After", fmt.Sprint(int(math.Ceil(wait.Seconds()))))
	c.String(http.StatusTooManyRequests, "Too many requests. Wait a minute and try again.")
	return false
}
