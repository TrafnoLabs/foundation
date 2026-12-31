// Package public serves published public forms at /f/<token> (forge 45b):
// Axiom's first page for visitors who have no account. Pages are rendered
// on the server with html/template and work without JavaScript; a
// submission is sent as form.submit by the submitter principal, which may
// do nothing else. Spam is held back by a honeypot, a signed render time
// with a nonce that is used once, and per-visitor rate limits kept in
// JetStream so every process shares them (Forms.md › Built in forge 45b).
package public

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/forms"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
)

var log = logging.In("forms").Tags("public")

// Path is where public forms are served; a form's link is Path + token.
const Path = forms.LinkPath

// Limits are what a public form allows. The zero value is the defaults.
type Limits struct {
	// PerVisitor is how many submissions one visitor (an address hash) may
	// send a form a minute, with a burst of as many (5).
	PerVisitor float64
	// PerForm is how many submissions a form takes a second from everyone,
	// with a burst of ten seconds' worth (50).
	PerForm float64
	// MinFill is the least time between rendering a page and submitting it
	// that a person takes (3 s); faster is discarded as a bot.
	MinFill time.Duration
	// MaxAge is how long a rendered page may be submitted (6 h).
	MaxAge time.Duration
	// MaxBody is the largest form body taken, in bytes (256 KiB), files
	// aside.
	MaxBody int64
	// MaxFile is the largest file a visitor may attach (10 MiB), and
	// MaxFiles how many one submission may carry (5).
	MaxFile  int64
	MaxFiles int
}

func (l Limits) withDefaults() Limits {
	if l.PerVisitor <= 0 {
		l.PerVisitor = 5
	}
	if l.PerForm <= 0 {
		l.PerForm = 50
	}
	if l.MinFill == 0 {
		l.MinFill = 3 * time.Second
	}
	if l.MaxAge <= 0 {
		l.MaxAge = 6 * time.Hour
	}
	if l.MaxBody <= 0 {
		l.MaxBody = 256 << 10
	}
	if l.MaxFile <= 0 {
		l.MaxFile = 10 << 20
	}
	if l.MaxFiles <= 0 {
		l.MaxFiles = 5
	}
	return l
}

// Deps are what the server reads and writes through.
type Deps struct {
	Records data.Deps
	// JetStream is a tenant's JetStream (project.Projections.JetStreamFor),
	// where the signing key, used nonces and rate limits are kept.
	JetStream func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	Limits    Limits
	// Now is the clock (time.Now when nil), for tests.
	Now func() time.Time
	// Settings reads a tenant's forms section (branding, its Turnstile
	// key); without it none is set.
	Settings func(ctx context.Context, tenant uint64) Settings
	// Offer is where a page asks for something to read that may answer what
	// is being written on a form that makes records of an entity type, and
	// the one field of that type, besides the long ones, that says it; empty,
	// or without it, nothing is offered (forge 60k-3).
	Offer func(ctx context.Context, tenant uint64, entity string) (path, field string)
	// TurnstileURL replaces Cloudflare's siteverify address and HTTP the
	// client asking it, for tests.
	TurnstileURL string
	HTTP         *http.Client
}

// settingsOf is a tenant's forms section, or none.
func settingsOf(ctx context.Context, d Deps, tenant uint64) Settings {
	if d.Settings == nil {
		return Settings{}
	}
	return d.Settings(ctx, tenant)
}

// Spam is a form's own spam settings (formsForm.spam): captcha false
// turns the tenant's Turnstile off for this form, and ratePerMinute
// replaces how many submissions one visitor may send a minute.
type Spam struct {
	Captcha       *bool   `json:"captcha"`
	RatePerMinute float64 `json:"ratePerMinute"`
}

func spamOf(p published) Spam {
	var sp Spam
	_ = json.Unmarshal(p.form["spam"], &sp)
	if sp.RatePerMinute < 0 || sp.RatePerMinute > 600 {
		sp.RatePerMinute = 0
	}
	return sp
}

// turnstileFor is the tenant's Turnstile key when this form asks it.
func turnstileFor(st Settings, p published) (Turnstile, bool) {
	sp := spamOf(p)
	if !st.Turnstile.on() || (sp.Captcha != nil && !*sp.Captcha) {
		return Turnstile{}, false
	}
	return st.Turnstile, true
}

// Server serves the public forms.
type Server struct {
	Deps func() Deps
}

// Register adds the public routes to router (outside /api/v1: no session),
// and the one for files of a form filled in inside the app, which needs one.
func Register(router gin.IRouter, deps func() Deps) {
	s := &Server{Deps: deps}
	router.GET(Path+":token", s.get)
	router.POST(Path+":token", s.post)
	router.POST(Path+":token/upload", s.upload)
	router.GET(Path+":token/embed.js", s.embed)
	router.POST(MemberFiles, rest.RequireUser(), s.memberUpload)
}

//go:embed templates/*.html static/*.js
var files embed.FS

// script is the page's script: the conditions, then the behaviour.
var script = func() template.JS {
	a, _ := files.ReadFile("static/conditions.js")
	b, _ := files.ReadFile("static/page.js")
	return template.JS(string(a) + "\n" + string(b))
}()

var pages = template.Must(template.New("").Funcs(template.FuncMap{
	"json": func(v any) string { b, _ := json.Marshal(v); return string(b) },
	"inc":  func(i int) int { return i + 1 },
}).ParseFS(files, "templates/*.html"))

func (s *Server) now(d Deps) time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// published is a public form found by its token.
type published struct {
	tenant uint64
	form   data.Record
	def    forms.Definition
}

// find reads the published public form a token names, as the forms
// service; anything else (unknown, unpublished, internal) is not found.
func find(ctx context.Context, d Deps, token string) (published, bool) {
	tenant, ok := forms.TenantOfToken(token)
	if !ok || authz.HeldWhy(tenant, "forms") != "" {
		return published{}, false
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenant, "forms")}
	raw, _ := json.Marshal(token)
	res, err := data.Find(args, d.Records, data.Query{Entity: forms.EntityForm, Where: map[string]json.RawMessage{"token": raw}, Limit: 1})
	if err != nil || len(res.Records) == 0 {
		return published{}, false
	}
	r := res.Records[0]
	var audience string
	_ = json.Unmarshal(r["audience"], &audience)
	var def forms.Definition
	if audience != "public" || len(r["published"]) == 0 || json.Unmarshal(r["published"], &def) != nil || def.Entity == "" {
		return published{}, false
	}
	return published{tenant: tenant, form: r, def: def}, true
}

// view is what the page template draws.
type view struct {
	Title, Description, Action, Upload, Stamp, Error, Message string
	// SubmitText is the text of the button that sends the form
	SubmitText string
	Script     template.JS
	// Branding: the tenant's name and logo, the form's theme tokens
	Brand string
	// Logo is checked by logoOf (https, or a data: image other than SVG)
	Logo  template.URL
	Theme template.CSS
	// Pow is the challenge's difficulty in bits (0: no attack seen)
	Pow int
	// Wait is how many milliseconds page.js holds a page that is sent
	// sooner than a person is believed to take (MinFill)
	Wait int64
	// TurnstileKey is the tenant's Turnstile site key when the form asks it
	TurnstileKey string
	// Offer is where the page asks for something to read while it is filled
	// in (Deps.Offer)
	Offer string
	// Pages are the form's steps; a form without pages has one, untitled
	Pages  []pageView
	Errors []problemView
	Done   bool
	// Next is where a confirmation goes on to
	Next *forms.Redirect
	// Multipart is set when the form has a file field
	Multipart bool
}

// pageView is one step of a form.
type pageView struct {
	Title  string
	Index  int
	Fields []fieldView
}

type fieldView struct {
	ID, Kind, Input, Label, Help, Value string
	Required, Checked, Layout           bool
	Asks                                bool // its words are looked up (view.Offer)
	// a file field: what it takes, and the file attached already
	Accept, FileName, FileSize string
	Options                    []optionView
	Condition                  string // JSON, for the page's script
	Error                      string
}

type optionView struct {
	ID, Name string
	Selected bool
}

type problemView struct{ Field, Message string }

// inputOf is the HTML input a field kind is drawn with.
func inputOf(kind string) string {
	switch kind {
	case "number", "decimal", "money":
		return "number"
	case "bool":
		return "checkbox"
	case "date":
		return "date"
	case "dateTime":
		return "datetime-local"
	case "longText", "markdown", "richText":
		return "textarea"
	case "enum":
		return "select"
	case "multiEnum", "tags":
		return "checkboxes"
	case forms.KindFile:
		return "file"
	}
	if strings.Contains(strings.ToLower(kind), "email") {
		return "email"
	}
	return "text"
}

func (s *Server) render(c *gin.Context, status int, d Deps, p published, values url.Values, probs []forms.Problem, msg string) {
	v := view{Title: p.def.Title, Action: c.Request.URL.RequestURI(), Upload: Path + c.Param("token") + "/upload", Error: msg, Script: script, Wait: d.Limits.withDefaults().MinFill.Milliseconds()}
	_ = json.Unmarshal(p.form["description"], &v.Description)
	v.SubmitText = forms.SubmitTextOf(p.form["submitText"])
	ctx := c.Request.Context()
	st := settingsOf(ctx, d, p.tenant)
	s.brand(&v, st, p)
	if t, ok := turnstileFor(st, p); ok {
		v.TurnstileKey = t.SiteKey
	}
	v.Pow = s.difficulty(ctx, d, p)
	stamp, err := s.stamp(ctx, d, p, v.Pow)
	if err != nil {
		log.Error(c.Request.Context(), err, "forms: cannot sign a public page")
		c.String(http.StatusServiceUnavailable, "This form cannot be shown right now.")
		return
	}
	v.Stamp = stamp
	k, _ := key(c.Request.Context(), d, p.tenant)
	offerField := ""
	if d.Offer != nil {
		v.Offer, offerField = d.Offer(ctx, p.tenant, p.def.Entity)
	}
	pageAt := map[string]int{}
	for _, pg := range p.def.Pages {
		pageAt[pg.ID] = len(v.Pages)
		v.Pages = append(v.Pages, pageView{Title: pg.Title, Index: len(v.Pages)})
	}
	rest := -1 // the page of fields on no known page
	byField := map[string]string{}
	for _, pr := range probs {
		id := strings.TrimPrefix(pr.Path, "answers.")
		byField[id] = pr.Message
		v.Errors = append(v.Errors, problemView{Field: id, Message: pr.Message})
	}
	for _, f := range p.def.Order() {
		if f.Kind == forms.KindHidden || f.Kind == forms.KindPageBreak {
			continue
		}
		fv := fieldView{ID: f.ID, Kind: f.Kind, Input: inputOf(f.Kind), Label: f.Label, Help: f.Help, Required: f.Required, Layout: !forms.Holds(f.Kind), Error: byField[f.ID]}
		if f.Kind == forms.KindFile {
			v.Multipart = true
			fv.Accept = acceptAttr(f)
			if ref, ok := readRef(k, p.def.ID, values.Get(f.ID)); ok && values != nil {
				fv.FileName, fv.FileSize = ref.Name, sizeText(ref.Size)
			} else {
				fv.Value = ""
			}
		}
		fv.Asks = v.Offer != "" && (fv.Input == "textarea" || offerField != "" && f.Target != nil && f.Target.Field == offerField)
		if f.Condition != nil {
			b, _ := json.Marshal(f.Condition)
			fv.Condition = string(b)
		}
		if values != nil {
			fv.Value = values.Get(f.ID)
			fv.Checked = fv.Value != ""
		}
		chosen := map[string]bool{}
		for _, x := range values[f.ID] {
			chosen[x] = true
		}
		for _, o := range f.Options {
			name := o.Name
			if name == "" {
				name = o.ID
			}
			fv.Options = append(fv.Options, optionView{ID: o.ID, Name: name, Selected: chosen[o.ID]})
		}
		at, ok := pageAt[f.Page]
		if !ok {
			if rest < 0 {
				rest = len(v.Pages)
				v.Pages = append(v.Pages, pageView{Index: rest})
			}
			at = rest
		}
		v.Pages[at].Fields = append(v.Pages[at].Fields, fv)
	}
	// steps without fields are left out
	kept := v.Pages[:0]
	for _, pg := range v.Pages {
		if len(pg.Fields) > 0 {
			pg.Index = len(kept)
			kept = append(kept, pg)
		}
	}
	v.Pages = kept
	page(c, status, v)
}

// brand puts the tenant's name and logo and the form's theme on a page.
func (s *Server) brand(v *view, st Settings, p published) {
	v.Brand = strings.TrimSpace(st.Name)
	v.Logo = template.URL(logoOf(st.Logo))
	var t Theme
	if json.Unmarshal(p.form["theme"], &t) == nil {
		v.Theme = template.CSS(t.css())
	}
}

// difficulty is the challenge a page drawn now carries: 0 unless the
// form's bucket for everyone runs low (an attack).
func (s *Server) difficulty(ctx context.Context, d Deps, p published) int {
	l := d.Limits.withDefaults()
	kv, err := rates(ctx, d, p.tenant)
	if err != nil {
		return 0
	}
	tokens, err := peek(ctx, kv, "form."+p.def.ID, l.PerForm, l.PerForm*10, s.now(d))
	if err != nil {
		return 0
	}
	return difficultyFor(tokens, l.PerForm*10)
}

func page(c *gin.Context, status int, v view) {
	csp := "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src data:; form-action 'self'; frame-ancestors *; base-uri 'none'"
	if v.Logo != "" && strings.HasPrefix(string(v.Logo), "https://") {
		if u, err := url.Parse(string(v.Logo)); err == nil && u.Host != "" {
			csp = strings.Replace(csp, "img-src data:", "img-src data: https://"+u.Host, 1)
		}
	}
	if v.TurnstileKey != "" {
		csp = strings.Replace(csp, "script-src 'unsafe-inline'", "script-src 'unsafe-inline' https://challenges.cloudflare.com", 1)
		csp = strings.Replace(csp, "connect-src 'self'", "connect-src 'self' https://challenges.cloudflare.com; frame-src https://challenges.cloudflare.com", 1)
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
	c.Header("Content-Security-Policy", csp)
	c.Status(status)
	if err := pages.ExecuteTemplate(c.Writer, "form.html", v); err != nil {
		log.Error(c.Request.Context(), err, "forms: cannot render a public page")
	}
}

func notFound(c *gin.Context) {
	page(c, http.StatusNotFound, view{Title: "Form not found", Message: "This form does not exist or is not taking answers.", Done: true})
}

func (s *Server) get(c *gin.Context) {
	d := s.Deps()
	p, ok := find(c.Request.Context(), d, c.Param("token"))
	if !ok {
		notFound(c)
		return
	}
	s.render(c, http.StatusOK, d, p, startsWith(p.def, c.Request.URL.Query()), nil, "")
}

// startsWith is what the link fills in for the visitor to see and change
// (forge 88k-1): each drawn field with a fromQuery starts with the link's
// value, as a hidden one is filled by it. Nothing else of the query is
// shown; a file never comes from a link. nil when the link says nothing.
func startsWith(def forms.Definition, query url.Values) url.Values {
	var out url.Values
	for _, f := range def.Fields {
		if f.FromQuery == "" || !forms.Holds(f.Kind) || f.Kind == forms.KindHidden || f.Kind == forms.KindFile {
			continue
		}
		vs := query[f.FromQuery]
		if len(vs) == 0 || vs[0] == "" {
			continue
		}
		if out == nil {
			out = url.Values{}
		}
		if inputOf(f.Kind) != "checkboxes" {
			vs = vs[:1]
		}
		for _, v := range vs {
			if len(v) <= 500 {
				out.Add(f.ID, v)
			}
		}
	}
	return out
}

// Honeypot is the name of the field people never see or fill.
const Honeypot = "website"

// StampField carries the signed render time and nonce.
const StampField = "_stamp"

func (s *Server) post(c *gin.Context) {
	d := s.Deps()
	l := d.Limits.withDefaults()
	ctx := c.Request.Context()
	p, ok := find(ctx, d, c.Param("token"))
	if !ok {
		notFound(c)
		return
	}
	multi := strings.HasPrefix(c.ContentType(), "multipart/")
	limit := l.MaxBody
	if multi {
		limit += int64(l.MaxFiles)*l.MaxFile + 64<<10
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	var err error
	if multi {
		err = c.Request.ParseMultipartForm(1 << 20)
		if c.Request.MultipartForm != nil {
			defer c.Request.MultipartForm.RemoveAll()
		}
	} else {
		err = c.Request.ParseForm()
	}
	if err != nil {
		page(c, http.StatusRequestEntityTooLarge, view{Title: p.def.Title, Message: "That was too much to send.", Done: true})
		return
	}
	values := c.Request.PostForm
	visitor := visitorOf(c, p.tenant)
	now := s.now(d)
	perVisitor := l.PerVisitor
	if r := spamOf(p).RatePerMinute; r > 0 {
		perVisitor = r
	}
	stamp, stamped := readStamp(ctx, d, p, values.Get(StampField))
	solved := stamped && stamp.difficulty > 0 && Solves(stamp.raw, stamp.difficulty, values.Get(SolutionField))
	allowed, err := s.allow(ctx, d, l, p, "visitor."+p.def.ID+"."+visitor, perVisitor, now)
	if err == nil && allowed {
		allowed, err = s.allowForm(ctx, d, l, p, now)
		// under attack, a page whose challenge was solved still gets in
		if err == nil && !allowed && solved {
			allowed = true
		}
	}
	if err == nil && !allowed {
		c.Header("Retry-After", "60")
		page(c, http.StatusTooManyRequests, view{Title: p.def.Title, Message: "Too many submissions. Please wait a minute and try again.", Done: true})
		return
	}
	if err != nil {
		log.Error(ctx, err, "forms: rate limits unavailable")
		c.String(http.StatusServiceUnavailable, "This form cannot take answers right now.")
		return
	}
	confirm := func() { s.confirm(c, p) }
	// A filled honeypot, a page sent too fast or too late, or a page sent
	// twice is thanked and dropped, so a bot learns nothing
	if values.Get(Honeypot) != "" {
		confirm()
		return
	}
	if !stamped || !stamp.fresh(now, l) {
		confirm()
		return
	}
	// a page drawn under attack must carry its challenge's solution: a
	// person whose browser did not solve it is asked to send again
	if stamp.difficulty > 0 && !solved {
		s.render(c, http.StatusUnprocessableEntity, d, p, values, nil, "This form is very busy. Please wait a moment and send it again (your browser needs JavaScript for this).")
		return
	}
	if t, ok := turnstileFor(settingsOf(ctx, d, p.tenant), p); ok {
		ip := c.ClientIP()
		if !verifyTurnstile(ctx, d, t.SecretKey, values.Get(TurnstileField), ip) {
			s.render(c, http.StatusUnprocessableEntity, d, p, values, nil, "Please complete the check above the Send button, then send again.")
			return
		}
	}
	if !useStamp(ctx, d, p, stamp, l) {
		confirm()
		return
	}
	answers := answersOf(p.def, values)
	fileAnswers, refs, fileProbs, err := s.files(ctx, d, l, p, c.Request.MultipartForm, values)
	if err != nil {
		log.Error(ctx, err, "forms: cannot keep a visitor's files")
		c.String(http.StatusServiceUnavailable, "This form cannot take files right now.")
		return
	}
	for id, a := range fileAnswers {
		answers[id] = a
	}
	// what is drawn again: the signed references in place of the files
	for id, r := range refs {
		values[id] = []string{r}
	}
	if len(fileProbs) > 0 {
		s.render(c, http.StatusUnprocessableEntity, d, p, values, fileProbs, "")
		return
	}
	query := map[string]string{}
	for k, vs := range c.Request.URL.Query() {
		if len(vs) > 0 {
			query[k] = vs[0]
		}
	}
	source := map[string]any{"referrer": c.Request.Referer(), "ipHash": visitor}
	if v := query["axv"]; visitorRE.MatchString(v) {
		source["visitor"] = v // the tracking snippet's visitor id (forge 62f-2)
		if pg := pageOf(query["axp"]); pg != "" {
			source["page"] = pg // the page the snippet found the form on (forge 62f-4)
		}
	}
	if utm := utmOf(query); len(utm) > 0 {
		source["utm"] = utm // the campaign of the link they came by (forge 88k-8)
	}
	args, _ := json.Marshal(map[string]any{"form": p.def.ID, "answers": answers, "query": query, "source": source})
	sa := features.ServiceArgs{Ctx: ctx, Principal: features.SubmitterPrincipal(p.tenant, p.def.ID)}
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: sa, ID: "submit-" + randomHex(12), Type: forms.SubmitID, Args: args})
	if res.Common.Code < 300 {
		confirm()
		return
	}
	var probs []forms.Problem
	msg := ""
	for _, pr := range res.Problems {
		if strings.HasPrefix(pr.Path, "answers.") {
			probs = append(probs, forms.Problem{Path: pr.Path, Code: pr.Code, Message: pr.Message})
		} else if msg == "" {
			msg = pr.Message
		}
	}
	if len(probs) == 0 && msg == "" {
		msg = "Your answers could not be sent. Please try again."
		log.With("code", res.Common.Code).Warn(ctx, "forms: a public submission failed: %s", res.Common.Message)
	}
	s.render(c, http.StatusUnprocessableEntity, d, p, values, probs, msg)
}

// confirm shows the form's confirmation. With a redirect the page counts
// its seconds down and goes there (page.js; a refresh without scripts):
// never a 303, which form-action 'self' stops when it leaves this site.
func (s *Server) confirm(c *gin.Context, p published) {
	conf := forms.ConfirmationOf(p.form["confirmation"])
	if conf.Message == "" {
		conf.Message = "Thank you. Your answers were sent."
	}
	page(c, http.StatusOK, view{Title: p.def.Title, Message: conf.Message, Done: true, Next: conf.Next(), Script: script})
}

// answersOf reads a form body into answers by field id, by each field's
// kind: a checkbox is true or false, numbers are numbers, several choices
// a list, the rest text; empty answers are left out.
func answersOf(def forms.Definition, values url.Values) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	put := func(id string, v any) { out[id], _ = json.Marshal(v) }
	for _, f := range def.Fields {
		if !forms.Holds(f.Kind) || f.Kind == forms.KindHidden || f.Kind == forms.KindFile {
			continue
		}
		vs := values[f.ID]
		switch inputOf(f.Kind) {
		case "checkbox":
			put(f.ID, len(vs) > 0 && vs[0] != "")
		case "checkboxes":
			var list []string
			for _, x := range vs {
				if x != "" {
					list = append(list, x)
				}
			}
			if len(list) > 0 {
				put(f.ID, list)
			}
		case "number":
			x := strings.TrimSpace(values.Get(f.ID))
			if x == "" {
				continue
			}
			if f.Kind == "number" {
				if n, err := strconv.ParseFloat(x, 64); err == nil && !math.IsInf(n, 0) && !math.IsNaN(n) {
					put(f.ID, n)
					continue
				}
			}
			put(f.ID, x)
		default:
			if x := strings.TrimSpace(values.Get(f.ID)); x != "" {
				put(f.ID, x)
			}
		}
	}
	return out
}

// visitorOf is a visitor's address hashed with the tenant, so no address
// is kept: the client IP the server sees (behind a proxy, gin's trusted
// headers decide).
// visitorRE is a tracking visitor id as the Go to market snippet makes it
// (forge 62f-2), passed to an embedded form as ?axv=.
var visitorRE = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// pageOf is the page an embedded form was on, as the tracking snippet
// passes it (?axp=, forge 62f-4): an http or https address without a
// user, query or fragment, at most 500 bytes; anything else is "".
func pageOf(v string) string {
	if v == "" || len(v) > 500 {
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	u.RawQuery, u.Fragment = "", ""
	return u.String()
}

// utmOf is the campaign a form's link names (utm_source and the like, forge
// 88k-8), each without line breaks and at most 100 characters, by its name
// without utm_.
func utmOf(query map[string]string) map[string]string {
	out := map[string]string{}
	for _, name := range []string{"source", "medium", "campaign", "term", "content"} {
		v := []rune(strings.Join(strings.Fields(strings.ToValidUTF8(query["utm_"+name], "")), " "))
		if len(v) > 100 {
			v = v[:100]
		}
		if len(v) > 0 {
			out[name] = string(v)
		}
	}
	return out
}

// visitorOf tells one visitor of a tenant's forms from another, without
// keeping their address.
func visitorOf(c *gin.Context, tenant uint64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("forms|%d|%s", tenant, rest.Visitor(c))))
	return hex.EncodeToString(sum[:12])
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Buckets, per tenant (the tenant id first among the names' numbers).
func keysBucket(tenant uint64) string   { return fmt.Sprintf("forms_keys_%d", tenant) }
func noncesBucket(tenant uint64) string { return fmt.Sprintf("forms_nonces_%d", tenant) }
func ratesBucket(tenant uint64) string  { return fmt.Sprintf("forms_rates_%d", tenant) }

func kvOf(ctx context.Context, d Deps, tenant uint64, bucket, about string, ttl time.Duration) (jetstream.KeyValue, error) {
	js, err := d.JetStream(ctx, tenant)
	if err != nil {
		return nil, err
	}
	kv, err := js.KeyValue(ctx, bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: bucket, History: 1, TTL: ttl, Description: about}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = js.KeyValue(ctx, bucket)
		}
	}
	return kv, err
}

func rates(ctx context.Context, d Deps, tenant uint64) (jetstream.KeyValue, error) {
	return kvOf(ctx, d, tenant, ratesBucket(tenant), "Public forms' rate limits", 10*time.Minute)
}

// key is the tenant's key for signing public pages: made once, shared by
// every process.
func key(ctx context.Context, d Deps, tenant uint64) ([]byte, error) {
	kv, err := kvOf(ctx, d, tenant, keysBucket(tenant), "Public forms' signing key", 0)
	if err != nil {
		return nil, err
	}
	if e, err := kv.Get(ctx, "signing"); err == nil {
		return e.Value(), nil
	} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, err
	}
	k := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, k); err != nil {
		return nil, err
	}
	if _, err := kv.Create(ctx, "signing", k); err != nil && !errors.Is(err, jetstream.ErrKeyExists) {
		return nil, err
	}
	e, err := kv.Get(ctx, "signing")
	if err != nil {
		return nil, err
	}
	return e.Value(), nil
}

// stamp signs the render time, a fresh nonce and the challenge's
// difficulty for one form: "<unix ms>.<nonce>.<difficulty>.<mac>".
func (s *Server) stamp(ctx context.Context, d Deps, p published, difficulty int) (string, error) {
	k, err := key(ctx, d, p.tenant)
	if err != nil {
		return "", err
	}
	body := strconv.FormatInt(s.now(d).UnixMilli(), 10) + "." + randomHex(12) + "." + strconv.Itoa(difficulty)
	return body + "." + mac(k, p.def.ID, body), nil
}

func mac(k []byte, form, body string) string {
	h := hmac.New(sha256.New, k)
	h.Write([]byte(form + "|" + body))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// stampOf is a page's stamp read back.
type stampOf struct {
	raw        string
	at         time.Time
	nonce      string
	difficulty int
}

// readStamp reads a stamp signed for this form, or reports it forged.
func readStamp(ctx context.Context, d Deps, p published, st string) (stampOf, bool) {
	parts := strings.Split(st, ".")
	if len(parts) != 4 {
		return stampOf{}, false
	}
	k, err := key(ctx, d, p.tenant)
	if err != nil {
		return stampOf{}, false
	}
	body := strings.Join(parts[:3], ".")
	if !hmac.Equal([]byte(mac(k, p.def.ID, body)), []byte(parts[3])) {
		return stampOf{}, false
	}
	ms, err1 := strconv.ParseInt(parts[0], 10, 64)
	diff, err2 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil {
		return stampOf{}, false
	}
	return stampOf{raw: st, at: time.UnixMilli(ms), nonce: parts[1], difficulty: diff}, true
}

// fresh reports whether a stamp was rendered at least MinFill and at
// most MaxAge ago.
func (st stampOf) fresh(now time.Time, l Limits) bool {
	age := now.Sub(st.at)
	return age >= l.MinFill && age <= l.MaxAge
}

// use uses a stamp's nonce up: false when it was used before.
func useStamp(ctx context.Context, d Deps, p published, st stampOf, l Limits) bool {
	kv, err := kvOf(ctx, d, p.tenant, noncesBucket(p.tenant), "Public forms' used page nonces", l.MaxAge+time.Minute)
	if err != nil {
		return false
	}
	_, err = kv.Create(ctx, st.nonce, []byte(p.def.ID))
	return err == nil
}

// allow takes one from a visitor's bucket of perMinute a minute (burst as
// many), shared by every process.
func (s *Server) allow(ctx context.Context, d Deps, l Limits, p published, key string, perMinute float64, now time.Time) (bool, error) {
	kv, err := rates(ctx, d, p.tenant)
	if err != nil {
		return false, err
	}
	ok, _, err := take(ctx, kv, key, perMinute/60, perMinute, now)
	return ok, err
}

// allowForm takes one from the form's bucket for everyone.
func (s *Server) allowForm(ctx context.Context, d Deps, l Limits, p published, now time.Time) (bool, error) {
	kv, err := rates(ctx, d, p.tenant)
	if err != nil {
		return false, err
	}
	ok, _, err := take(ctx, kv, "form."+p.def.ID, l.PerForm, l.PerForm*10, now)
	return ok, err
}
