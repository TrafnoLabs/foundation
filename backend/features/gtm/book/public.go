package gtmbook

import (
	"context"
	"crypto/hmac"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // every process agrees on the visitor's zone

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	gtmprefs "github.com/SgtFlame/foundation/backend/features/gtm/prefs"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
)

var log = logging.In("gtm").Tags("book")

// App is the Go to market app, whose principal reads and books.
const App = "gtm"

// Deps are what booking pages read and write through.
type Deps struct {
	Records   data.Deps
	JetStream gtmprefs.JetStreamFor
	// Tools gives the tools a principal's tenant has (tools.Available).
	Tools func(args features.ServiceArgs) []tools.Tool
	// Base is the tenant's public address, for cancel links.
	Base func(ctx context.Context, tenant uint64) string
	// Now is the clock (time.Now when nil), for tests.
	Now func() time.Time
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// Server serves booking pages.
type Server struct{ Deps func() Deps }

// Register adds the booking routes to router (outside /api/v1: no session).
func Register(router gin.IRouter, deps func() Deps) {
	s := &Server{Deps: deps}
	router.GET(Path+":token", s.page)
	router.GET(Path+":token/times", s.times)
	router.POST(Path+":token", s.book)
	router.GET(Path+":token/c/:cancel", s.cancelPage)
	router.POST(Path+":token/c/:cancel", s.cancel)
}

//go:embed templates/*.html
var files embed.FS

var pages = template.Must(template.New("").ParseFS(files, "templates/*.html"))

// bookingPage is a page a token names, read as the app.
type bookingPage struct {
	Tenant    uint64
	ID, Token string
	Name      string
	Intro     string
	Minutes   int
	Questions []question
	Active    bool
	as        features.ServiceArgs
}

type question struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"`
	Options  []string `json:"options"`
	Required bool     `json:"required"`
}

func str(r data.Record, field string) string {
	var s string
	_ = json.Unmarshal(r[field], &s)
	return s
}

func get(args features.ServiceArgs, d Deps, entity, id string) data.Record {
	raw, _ := json.Marshal(id)
	res, err := data.Find(args, d.Records, data.Query{Entity: entity, Where: map[string]json.RawMessage{"_id": raw}, Limit: 1})
	if err != nil || len(res.Records) == 0 {
		return nil
	}
	return res.Records[0]
}

// open checks the token and reads its page; it answers the request itself
// when it is refused.
func (s *Server) open(c *gin.Context, asJSON bool) (Deps, *bookingPage, bool) {
	d := s.Deps()
	ctx := c.Request.Context()
	token := c.Param("token")
	refuse := func(status int, msg string) {
		if asJSON {
			c.JSON(status, gin.H{"error": msg})
		} else {
			render(c, status, view{State: "gone", Error: msg})
		}
	}
	tenant, ok := TenantOf(token)
	if !ok {
		refuse(http.StatusNotFound, "")
		return d, nil, false
	}
	k, err := gtmprefs.Key(ctx, d.JetStream, tenant)
	if err != nil {
		log.Error(ctx, log.Wrap(err), "cannot read the booking key")
		refuse(http.StatusServiceUnavailable, "This page cannot be shown right now. Try again in a minute.")
		return d, nil, false
	}
	_, id, err := Parse(k, token)
	if err != nil {
		refuse(http.StatusNotFound, "")
		return d, nil, false
	}
	as := features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, App)}
	r := get(as, d, "gtmBookingPage", id)
	if r == nil {
		refuse(http.StatusNotFound, "")
		return d, nil, false
	}
	p := &bookingPage{Tenant: tenant, ID: id, Token: token, Name: str(r, "name"), Intro: str(r, "intro"), Minutes: 30, Active: str(r, "status") != "paused" && authz.HeldWhy(tenant, App) == "", as: as}
	var mins float64
	if json.Unmarshal(r["durationMinutes"], &mins) == nil && mins > 0 {
		p.Minutes = int(mins)
	}
	_ = json.Unmarshal(r["questions"], &p.Questions)
	for i := range p.Questions {
		if p.Questions[i].Kind == "" {
			p.Questions[i].Kind = "text"
		}
	}
	return d, p, true
}

// call runs one of the app's tools as the app.
func call(d Deps, args features.ServiceArgs, name string, in any) (map[string]any, error) {
	if d.Tools == nil {
		return nil, errors.New("no tools")
	}
	raw, _ := json.Marshal(in)
	for _, t := range d.Tools(args) {
		if t.ID == name {
			res, err := t.Run(tools.Call{ServiceArgs: args, ID: "book", Name: name, Args: raw})
			if err != nil {
				return nil, err
			}
			out, _ := json.Marshal(res.Content)
			var m map[string]any
			_ = json.Unmarshal(out, &m)
			return m, nil
		}
	}
	return nil, fmt.Errorf("the tool %s is not installed", name)
}

// zoneOf is the visitor's zone, UTC when it is not one.
func zoneOf(s string) *time.Location {
	if s = strings.TrimSpace(s); s != "" && len(s) <= 64 {
		if l, err := time.LoadLocation(s); err == nil {
			return l
		}
	}
	return time.UTC
}

type slot struct {
	Start string `json:"start"`
	Rep   string `json:"rep"`
	Time  string `json:"time"`
}

type day struct {
	Date  string `json:"date"`
	Label string `json:"label"`
	Times []slot `json:"times"`
}

// offered are the page's free times from the app's tool.
func offered(d Deps, p *bookingPage, from, to string, count int) ([]slot, string, error) {
	return free(d, p.as, p.ID, "", from, to, count)
}

func free(d Deps, as features.ServiceArgs, page, rep, from, to string, count int) ([]slot, string, error) {
	in := map[string]any{"page": page, "count": count}
	if rep != "" {
		in["rep"] = rep
	}
	if from != "" {
		in["from"] = from
	}
	if to != "" {
		in["to"] = to
	}
	out, err := call(d, as, "gtm.bookingSlots", in)
	if err != nil {
		return nil, "", err
	}
	if e, _ := out["error"].(string); e != "" {
		return nil, "", errors.New(e)
	}
	problem, _ := out["problem"].(string)
	var slots []slot
	raw, _ := out["slots"].([]any)
	for _, x := range raw {
		m, _ := x.(map[string]any)
		start, _ := m["start"].(string)
		rep := fmt.Sprint(m["person"])
		if start != "" && rep != "" {
			slots = append(slots, slot{Start: start, Rep: rep})
		}
	}
	return slots, problem, nil
}

// times answers the free times as days in the visitor's zone.
func (s *Server) times(c *gin.Context) {
	d, p, ok := s.open(c, true)
	if !ok {
		return
	}
	if !s.allow(c, d, p, "times", 2, 30) {
		return
	}
	loc := zoneOf(c.Query("zone"))
	slots, problem, err := offered(d, p, "", "", 400)
	if err != nil {
		log.Error(c.Request.Context(), log.Wrap(err), "cannot read a booking page's times")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "The times cannot be shown right now. Try again in a minute."})
		return
	}
	var days []day
	for _, sl := range slots {
		at, err := time.Parse(time.RFC3339, sl.Start)
		if err != nil {
			continue
		}
		l := at.In(loc)
		date := l.Format("2006-01-02")
		if len(days) == 0 || days[len(days)-1].Date != date {
			days = append(days, day{Date: date, Label: l.Format("Monday, January 2")})
		}
		sl.Time = l.Format("3:04 PM")
		days[len(days)-1].Times = append(days[len(days)-1].Times, sl)
	}
	sort.SliceStable(days, func(i, j int) bool { return days[i].Date < days[j].Date })
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"zone": loc.String(), "days": days, "problem": problem})
}

type bookArgs struct {
	Start   string            `json:"start"`
	Rep     string            `json:"rep"`
	Name    string            `json:"name"`
	Email   string            `json:"email"`
	Company string            `json:"company"`
	Zone    string            `json:"zone"`
	Answers map[string]string `json:"answers"`
	Website string            `json:"website"` // a field people never see: bots fill it
	Visitor string            `json:"visitor"` // the tracking visitor id the snippet passed as ?axv= (forge 62l-2)
}

// book books a time the page offers, as the app.
func (s *Server) book(c *gin.Context) {
	d, p, ok := s.open(c, true)
	if !ok {
		return
	}
	if !s.allow(c, d, p, "book", 0.1, 5) {
		return
	}
	var a bookArgs
	if err := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)).Decode(&a); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The booking could not be read. Reload the page and try again."})
		return
	}
	loc := zoneOf(a.Zone)
	at, err := time.Parse(time.RFC3339, a.Start)
	if err != nil || !p.Active {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Choose one of the times shown."})
		return
	}
	if a.Website != "" {
		c.JSON(http.StatusOK, gin.H{"ok": true, "when": at.In(loc).Format("Monday, January 2 at 3:04 PM")})
		return
	}
	// Only a time the page offers now, with the rep it offers it with
	slots, _, err := offered(d, p, at.Add(-time.Second).UTC().Format(time.RFC3339), at.Add(time.Duration(p.Minutes+1)*time.Minute).UTC().Format(time.RFC3339), 50)
	if err != nil {
		log.Error(c.Request.Context(), log.Wrap(err), "cannot check a booking's time")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "The booking cannot be made right now. Try again in a minute."})
		return
	}
	want := at.UTC().Format(time.RFC3339)
	found := false
	for _, sl := range slots {
		if t, err := time.Parse(time.RFC3339, sl.Start); err == nil && t.UTC().Format(time.RFC3339) == want && sl.Rep == a.Rep {
			found = true
		}
	}
	if !found {
		c.JSON(http.StatusConflict, gin.H{"error": "That time was just taken. Choose another.", "taken": true})
		return
	}
	id := fmt.Sprint(features.NewTSID())
	secret := Secret()
	cancelURL := ""
	if d.Base != nil {
		if b := strings.TrimRight(strings.TrimSpace(d.Base(c.Request.Context(), p.Tenant)), "/"); b != "" {
			cancelURL = b + Path + p.Token + "/c/" + id + "." + secret
		}
	}
	answers := map[string]string{}
	for _, q := range p.Questions {
		if v := strings.TrimSpace(a.Answers[q.ID]); v != "" {
			if len(v) > 2000 {
				v = v[:2000]
			}
			answers[q.ID] = v
		}
	}
	raw, _ := json.Marshal(map[string]any{"page": p.ID, "rep": a.Rep, "start": want, "name": limit(a.Name, 200), "email": limit(a.Email, 254),
		"company": limit(a.Company, 200), "zone": loc.String(), "answers": answers, "cancelToken": secret, "cancelUrl": cancelURL, "visitor": visitorOf(a.Visitor)})
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: p.as, ID: "book-" + id, Type: "gtm.booking.make", Target: id, Args: raw})
	if res.Common.Code >= 300 {
		if res.Common.ErrorCode == "slot_taken" || strings.Contains(res.Common.Message, "already a record") {
			c.JSON(http.StatusConflict, gin.H{"error": "That time was just taken. Choose another.", "taken": true})
			return
		}
		if res.Common.Code >= 500 {
			log.Error(c.Request.Context(), errors.New(res.Common.Message), "cannot book")
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "The booking cannot be made right now. Try again in a minute."})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": sentence(res.Common.Message)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "when": at.In(loc).Format("Monday, January 2 at 3:04 PM") + " (" + loc.String() + ")", "cancelUrl": cancelURL})
}

func limit(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n]
	}
	return s
}

// sentence makes a command's refusal read as a sentence to a visitor.
func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "The booking was refused."
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// held is the booking a cancel link names, when its secret matches.
func held(d Deps, p *bookingPage, cancel string) (string, data.Record, bool) {
	id, secret, ok := strings.Cut(cancel, ".")
	if !ok || !validID(id) || secret == "" {
		return "", nil, false
	}
	r := get(p.as, d, "gtmBooking", id)
	if r == nil || str(r, "page") != p.ID || str(r, "cancelToken") == "" || !hmac.Equal([]byte(str(r, "cancelToken")), []byte(secret)) {
		return "", nil, false
	}
	return secret, r, true
}

func whenOf(r data.Record) string {
	at, err := time.Parse(time.RFC3339, str(r, "start"))
	if err != nil {
		return ""
	}
	loc := zoneOf(str(r, "zone"))
	return at.In(loc).Format("Monday, January 2 at 3:04 PM") + " (" + loc.String() + ")"
}

func (s *Server) cancelPage(c *gin.Context) {
	d, p, ok := s.open(c, false)
	if !ok {
		return
	}
	_, r, ok := held(d, p, c.Param("cancel"))
	if !ok {
		render(c, http.StatusNotFound, view{State: "gone"})
		return
	}
	v := view{State: "cancel", Page: p, When: whenOf(r), Name: str(r, "name"), Action: Path + p.Token + "/c/" + c.Param("cancel")}
	if str(r, "status") == "cancelled" {
		v.State = "cancelled"
	}
	render(c, http.StatusOK, v)
}

func (s *Server) cancel(c *gin.Context) {
	d, p, ok := s.open(c, false)
	if !ok {
		return
	}
	if !s.allow(c, d, p, "cancel", 0.1, 5) {
		return
	}
	secret, r, ok := held(d, p, c.Param("cancel"))
	if !ok {
		render(c, http.StatusNotFound, view{State: "gone"})
		return
	}
	v := view{State: "cancelled", Page: p, When: whenOf(r), Name: str(r, "name")}
	if str(r, "status") != "cancelled" {
		raw, _ := json.Marshal(map[string]any{"token": secret, "reason": limit(c.PostForm("reason"), 500)})
		// whoever booked may always cancel
		as := features.ServiceArgs{Ctx: authz.DespiteHolds(c.Request.Context()), Principal: p.as.Principal}
		res := d.Records.Bus.Execute(bus.Request{ServiceArgs: as, ID: "book-cancel-" + str(r, "_id"), Type: "gtm.booking.cancel", Target: str(r, "_id"), Args: raw})
		if res.Common.Code >= 300 && !strings.Contains(res.Common.Message, "already cancelled") {
			v = view{State: "cancel", Page: p, When: v.When, Name: v.Name, Action: Path + p.Token + "/c/" + c.Param("cancel"), Error: "The booking could not be cancelled right now. Try again in a minute."}
			render(c, http.StatusServiceUnavailable, v)
			return
		}
	}
	render(c, http.StatusOK, v)
}

// page draws the booking page; the times come from /times in the
// visitor's zone.
func (s *Server) page(c *gin.Context) {
	_, p, ok := s.open(c, false)
	if !ok {
		return
	}
	v := view{State: "book", Page: p, Embed: c.Query("embed") == "1"}
	if !p.Active {
		v.State = "paused"
	}
	render(c, http.StatusOK, v)
}

type view struct {
	State  string // book, paused, cancel, cancelled or gone
	Page   *bookingPage
	Embed  bool
	When   string
	Name   string
	Action string
	Error  string
	Nonce  string
}

func render(c *gin.Context, status int, v view) {
	v.Nonce = Secret()[:16]
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	frames := "'none'"
	if v.Embed {
		frames = "*"
	} else {
		c.Header("X-Frame-Options", "DENY")
	}
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-"+v.Nonce+"'; connect-src 'self'; form-action 'self'; frame-ancestors "+frames)
	c.Status(status)
	if err := pages.ExecuteTemplate(c.Writer, "book.html", v); err != nil {
		log.Error(c.Request.Context(), log.Wrap(err), "cannot render a booking page")
	}
}

// allow takes one of the visitor's tokens for what, per page and address,
// in the tenant's JetStream so every process shares the limit; it answers
// 429 itself when there is none.
func (s *Server) allow(c *gin.Context, d Deps, p *bookingPage, what string, rate, burst float64) bool {
	ctx := c.Request.Context()
	if d.JetStream == nil {
		return true
	}
	js, err := d.JetStream(ctx, p.Tenant)
	if err != nil {
		return true
	}
	bucket := fmt.Sprintf("gtm_book_rate_%d", p.Tenant)
	kv, err := js.KeyValue(ctx, bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: bucket, History: 1, TTL: time.Hour, Description: "Booking pages' rate limits (forge 62g-2)"}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = js.KeyValue(ctx, bucket)
		}
	}
	if err != nil {
		return true
	}
	key := what + "." + p.ID + "." + ClientKey(c)
	ok, wait, err := take(ctx, kv, key, rate, burst, d.now())
	if err != nil || ok {
		return true
	}
	c.Header("Retry-After", fmt.Sprint(int(math.Ceil(wait.Seconds()))))
	c.JSON(http.StatusTooManyRequests, gin.H{"error": "Too many tries. Wait a minute and try again."})
	return false
}

type tokens struct {
	Tokens float64   `json:"tokens"`
	At     time.Time `json:"at"`
}

// take takes one token from a bucket refilled at rate a second up to
// burst, by compare-and-set.
func take(ctx context.Context, kv jetstream.KeyValue, id string, rate, burst float64, now time.Time) (bool, time.Duration, error) {
	for try := 0; try < 5; try++ {
		b := tokens{Tokens: burst, At: now}
		var rev uint64
		e, err := kv.Get(ctx, id)
		switch {
		case errors.Is(err, jetstream.ErrKeyNotFound):
		case err != nil:
			return false, 0, err
		default:
			rev = e.Revision()
			if json.Unmarshal(e.Value(), &b) != nil {
				b = tokens{Tokens: burst, At: now}
			}
		}
		if dt := now.Sub(b.At).Seconds(); dt > 0 {
			b.Tokens = math.Min(burst, b.Tokens+dt*rate)
		}
		b.At = now
		allowed := b.Tokens >= 1
		if allowed {
			b.Tokens--
		}
		raw, _ := json.Marshal(b)
		if rev == 0 {
			_, err = kv.Create(ctx, id, raw)
		} else {
			_, err = kv.Update(ctx, id, raw, rev)
		}
		if err == nil {
			if allowed {
				return true, 0, nil
			}
			return false, time.Duration((1 - b.Tokens) / rate * float64(time.Second)), nil
		}
	}
	return true, 0, nil
}

// Link is a booking page's address under base.
func Link(ctx context.Context, js gtmprefs.JetStreamFor, base string, tenant uint64, page string) (string, error) {
	k, err := gtmprefs.Key(ctx, js, tenant)
	if err != nil {
		return "", err
	}
	tok, err := Make(k, tenant, page)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(base, "/") + Path + tok, nil
}

// Take takes one token from the bucket id in kv, refilled at rate a second
// up to burst, by compare-and-set; other public pages share it (forge 62f-1).
func Take(ctx context.Context, kv jetstream.KeyValue, id string, rate, burst float64, now time.Time) (bool, time.Duration, error) {
	return take(ctx, kv, id, rate, burst, now)
}

// RateBucket opens (making it when missing) a public page's rate limit
// bucket in a tenant's JetStream, keys living an hour.
func RateBucket(ctx context.Context, js jetstream.JetStream, bucket, description string) (jetstream.KeyValue, error) {
	kv, err := js.KeyValue(ctx, bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: bucket, History: 1, TTL: time.Hour, Description: description}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = js.KeyValue(ctx, bucket)
		}
	}
	return kv, err
}

// ClientKey is a request's address as one KV key token.
func ClientKey(c *gin.Context) string {
	return strings.NewReplacer(".", "_", ":", "_").Replace(rest.Visitor(c))
}

// visitorRE is a tracking visitor id as the snippet makes it (forge 62f-2).
var visitorRE = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// visitorOf keeps a visitor id the booking page was opened with (?axv=,
// forge 62l-2), so the visitor's touches go to the booking's contact;
// anything else is dropped.
func visitorOf(v string) string {
	if visitorRE.MatchString(v) {
		return v
	}
	return ""
}
