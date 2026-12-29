package gtmtrack

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	gtmprefs "github.com/SgtFlame/foundation/backend/features/gtm/prefs"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"github.com/gin-gonic/gin"
)

var log = logging.In("gtm").Tags("track")

//go:embed snippet.js
var snippet string

// Routes.
const (
	ScriptPath  = "/gtm.js"
	CollectPath = "/gtm/c"
)

// App is the Go to market app, whose principal writes touches.
const App = "gtm"

// Entities.
const (
	EntityTouch    = "gtmTouch"
	EntityCampaign = "gtmCampaign"
	EntitySlug     = "gtmLandingSlug"
)

// SectionID is the gtm app's settings section, where tracking is set.
const SectionID = "app.gtm"

// Settings are the tracking settings of the gtm app's section.
type Settings struct {
	// TrackingOn turns tracking on; off, the snippet does nothing and hits
	// are refused.
	TrackingOn bool `json:"trackingOn"`
	// TrackingDomains are the outside sites (and their subdomains) whose
	// pages may send hits; landing pages always may.
	TrackingDomains string `json:"trackingDomains"`
	// TrackingConsent makes the snippet wait for the site's consent (see
	// the snippet) before it keeps a cookie or sends anything.
	TrackingConsent bool `json:"trackingConsent"`
	// TrackingBanner has the snippet draw Axiom's own consent banner while
	// consent is needed and the visitor has not chosen (forge 62f-6).
	TrackingBanner bool `json:"trackingBanner"`
	// BannerText is the banner's sentence; BannerPolicy the privacy
	// policy it links to (https only).
	BannerText   string `json:"bannerText"`
	BannerPolicy string `json:"bannerPolicy"`
}

// DefaultBannerText is the banner's sentence when none is set.
const DefaultBannerText = "We would like to keep a cookie to see which pages you visit here and what brought you, so we can improve them. Nothing is kept unless you accept."

// MaxBannerText is the most of the banner's sentence that is shown.
const MaxBannerText = 400

// Banner is the snippet's banner configuration, or nil when the snippet
// draws none: only while consent is needed and the banner is on. The text
// is cut to MaxBannerText characters and the policy kept only as an https
// address.
func (st Settings) Banner() map[string]any {
	if !st.TrackingConsent || !st.TrackingBanner {
		return nil
	}
	text := strings.TrimSpace(st.BannerText)
	if text == "" {
		text = DefaultBannerText
	}
	if r := []rune(text); len(r) > MaxBannerText {
		text = string(r[:MaxBannerText])
	}
	b := map[string]any{"text": text}
	if u, err := url.Parse(strings.TrimSpace(st.BannerPolicy)); err == nil && u.Scheme == "https" && u.Host != "" && len(st.BannerPolicy) <= 2000 {
		b["policy"] = u.String()
	}
	return b
}

// Deps are what tracking reads and writes through.
type Deps struct {
	Records   data.Deps
	JetStream gtmprefs.JetStreamFor
	// Base is the tenant's public address (landing pages, the snippet).
	Base func(ctx context.Context, tenant uint64) string
	// Settings reads a tenant's tracking settings.
	Settings func(ctx context.Context, tenant uint64) (Settings, error)
	// Now is the clock (time.Now when nil), for tests.
	Now func() time.Time
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d Deps) settings(ctx context.Context, tenant uint64) Settings {
	if d.Settings == nil {
		return Settings{}
	}
	s, err := d.Settings(ctx, tenant)
	if err != nil {
		return Settings{}
	}
	return s
}

func (d Deps) base(ctx context.Context, tenant uint64) string {
	if d.Base == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(d.Base(ctx, tenant)), "/")
}

// Server serves the snippet and takes hits.
type Server struct{ Deps func() Deps }

// Register adds the tracking routes (outside /api/v1: no session).
func Register(router gin.IRouter, deps func() Deps) {
	s := &Server{Deps: deps}
	router.GET(ScriptPath, s.script)
	router.POST(CollectPath, s.collect)
	router.OPTIONS(CollectPath, s.preflight)
}

// ScriptURL is the snippet's address for a tenant, or empty when tracking
// is off or there is no public address.
func ScriptURL(ctx context.Context, d Deps, tenant uint64) string {
	base := d.base(ctx, tenant)
	if base == "" || !d.settings(ctx, tenant).TrackingOn {
		return ""
	}
	k, err := gtmprefs.Key(ctx, d.JetStream, tenant)
	if err != nil {
		return ""
	}
	key, err := SiteKey(k, tenant)
	if err != nil {
		return ""
	}
	return base + ScriptPath + "?k=" + key
}

// Snippet is the tag a site pastes into its pages for a script address.
func Snippet(scriptURL string) string {
	return fmt.Sprintf(`<script async src="%s"></script>`, scriptURL)
}

// tenantOf checks a site key and gives its tenant.
func (d Deps) tenantOf(ctx context.Context, key string) (uint64, bool) {
	tenant, ok := TenantOfKey(key)
	if !ok || tenancy.Closed(tenant) {
		return 0, false
	}
	k, err := gtmprefs.Key(ctx, d.JetStream, tenant)
	if err != nil || !CheckKey(k, tenant, key) {
		return 0, false
	}
	return tenant, true
}

func (s *Server) script(c *gin.Context) {
	d := s.Deps()
	ctx := c.Request.Context()
	c.Header("Content-Type", "application/javascript; charset=utf-8")
	c.Header("X-Content-Type-Options", "nosniff")
	tenant, ok := d.tenantOf(ctx, c.Query("k"))
	st := d.settings(ctx, tenant)
	base := d.base(ctx, tenant)
	if !ok || !st.TrackingOn || base == "" {
		c.Header("Cache-Control", "public, max-age=60")
		c.String(http.StatusOK, "/* Axiom tracking is off for this site */\n")
		return
	}
	cfg, _ := json.Marshal(Config(c.Query("k"), base, st))
	c.Header("Cache-Control", "public, max-age=300")
	c.String(http.StatusOK, strings.Replace(snippet, "__CONFIG__", string(cfg), 1))
}

// Config is the snippet's __CONFIG__: the site key, the collect address,
// whether to wait for consent, the form and booking addresses whose links
// carry the visitor, and the banner (forge 62f-6) when it is drawn.
// json.Marshal escapes <, > and &, so the text cannot end the script.
func Config(key, base string, st Settings) map[string]any {
	cfg := map[string]any{"k": key, "c": base + CollectPath, "consent": st.TrackingConsent, "f": base + "/f/", "b": base + "/book/"}
	if b := st.Banner(); b != nil {
		cfg["banner"] = b
	}
	return cfg
}

func (s *Server) preflight(c *gin.Context) {
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Allow-Methods", "POST")
	c.Header("Access-Control-Allow-Headers", "Content-Type")
	c.Header("Access-Control-Max-Age", "86400")
	c.Status(http.StatusNoContent)
}

// Hit is what the snippet sends.
type Hit struct {
	Key      string `json:"k"`
	Visitor  string `json:"v"`
	URL      string `json:"u"`
	Referrer string `json:"r"`
	Kind     string `json:"t"`
	Event    string `json:"e"`
}

var eventRE = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

func hostOf(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func (s *Server) collect(c *gin.Context) {
	d := s.Deps()
	ctx := c.Request.Context()
	origin := c.GetHeader("Origin")
	if origin != "" && origin != "null" {
		c.Header("Access-Control-Allow-Origin", origin)
		c.Header("Vary", "Origin")
	}
	c.Header("Cache-Control", "no-store")
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 4096))
	var h Hit
	if err != nil || json.Unmarshal(raw, &h) != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	tenant, ok := d.tenantOf(ctx, h.Key)
	if !ok {
		c.Status(http.StatusForbidden)
		return
	}
	st := d.settings(ctx, tenant)
	if !st.TrackingOn {
		c.Status(http.StatusForbidden)
		return
	}
	t, ok := Parse(h.URL, h.Referrer)
	if !ok || !ValidVisitor(h.Visitor) || !eventRE.MatchString(h.Event) || (h.Kind != "" && h.Kind != "view") {
		c.Status(http.StatusBadRequest)
		return
	}
	from := hostOf(origin)
	if from == "" {
		from = hostOf(c.GetHeader("Referer"))
	}
	if from == "" || from != t.Host || !Allowed(from, hostOf(d.base(ctx, tenant)), st.TrackingDomains) {
		c.Status(http.StatusForbidden)
		return
	}
	if !s.allow(c, d, tenant, h.Visitor) {
		return
	}
	if err := Record(ctx, d, tenant, h.Visitor, "view", h.Event, t); err != nil {
		log.Error(ctx, err, "gtm: cannot keep a touch")
		c.Status(http.StatusServiceUnavailable)
		return
	}
	c.Status(http.StatusNoContent)
}

// find reads field of the first record of entity whose key field holds
// value, as args' principal; empty when there is none.
func find(args features.ServiceArgs, d Deps, entity, key, value, field string) string {
	if value == "" {
		return ""
	}
	raw, _ := json.Marshal(value)
	res, err := data.Find(args, d.Records, data.Query{Entity: entity, Where: map[string]json.RawMessage{key: raw}, Limit: 1})
	if err != nil || len(res.Records) == 0 {
		return ""
	}
	var out string
	_ = json.Unmarshal(res.Records[0][field], &out)
	return out
}

var landingRE = regexp.MustCompile(`^/p/(\d+)/([a-z0-9-]{1,60})/?$`)

// Record keeps one touch as the app: a gtmTouch with its campaign (by the
// UTM campaign code) and landing page (by its address), once per event id.
func Record(ctx context.Context, d Deps, tenant uint64, visitor, kind, event string, t Touch) error {
	as := features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, App)}
	values := map[string]any{
		"visitor": visitor, "kind": kind, "at": d.now().UTC().Format(time.RFC3339),
		"url": t.URL, "host": t.Host, "path": t.Path, "referrer": t.Referrer, "refHost": t.RefHost,
		"utmSource": t.UTMSource, "utmMedium": t.UTMMedium, "utmCampaign": t.UTMCampaign, "utmTerm": t.UTMTerm, "utmContent": t.UTMContent,
		"source": t.Source, "label": t.Label,
	}
	if id := find(as, d, EntityCampaign, "utm", t.UTMCampaign, "_id"); id != "" {
		values["campaign"] = id
	}
	if m := landingRE.FindStringSubmatch(t.Path); m != nil && m[1] == strconv.FormatUint(tenant, 10) && t.Host == hostOf(d.base(ctx, tenant)) {
		if id := find(as, d, EntitySlug, "_id", m[2], "page"); id != "" {
			values["landingPage"] = id
		}
	}
	args, _ := json.Marshal(map[string]any{"entity": EntityTouch, "values": values})
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: as, ID: "touch-" + event, Type: "record.create", Args: args})
	if res.Common.Code >= 300 && res.Common.Code != http.StatusConflict {
		return fmt.Errorf("record.create: %d %s", res.Common.Code, res.Common.Message)
	}
	return nil
}

// allow takes one of the visitor's and one of the site's tokens, in the
// tenant's JetStream so every process shares the limits.
func (s *Server) allow(c *gin.Context, d Deps, tenant uint64, visitor string) bool {
	ctx := c.Request.Context()
	if d.JetStream == nil {
		return true
	}
	js, err := d.JetStream(ctx, tenant)
	if err != nil {
		return true
	}
	kv, err := calendarbook.RateBucket(ctx, js, fmt.Sprintf("gtm_track_rate_%d", tenant), "Tracking's rate limits (forge 62f-2)")
	if err != nil {
		return true
	}
	now := d.now()
	for _, b := range []struct {
		id          string
		rate, burst float64
	}{{"visitor." + visitor, 1, 30}, {"addr." + calendarbook.ClientKey(c), 3, 120}, {"site", 50, 2000}} {
		ok, _, err := calendarbook.Take(ctx, kv, b.id, b.rate, b.burst, now)
		if err == nil && !ok {
			c.Status(http.StatusTooManyRequests)
			return false
		}
	}
	return true
}
