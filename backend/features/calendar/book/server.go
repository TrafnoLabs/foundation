package calendarbook

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/gin-gonic/gin"
)

var log = logging.In("calendar").Tags("book")

// Question is one a page asks.
type Question struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"`
	Options  []string `json:"options"`
	Required bool     `json:"required"`
}

// Page is a booking page as a visitor sees it.
type Page struct {
	Tenant    uint64
	ID, Token string
	Name      string
	Who       string // whose it is, when it says so
	Intro     string
	Minutes   int
	Where     string // how or where they meet, when it says so
	Questions []Question
	Active    bool // whether it takes bookings
	Company   bool // asks for a company
	Phone     bool // asks for a phone number
	Move      bool // a booking may be moved
	File      bool // gives a file for the visitor's calendar
	Mails     bool // confirms by mail
	Sold      bool // its times are sold in the shop, not booked here
}

// Booking is what a visitor sends.
type Booking struct {
	ID, Secret string
	URL        string // where it is cancelled, empty without a public address
	Start      time.Time
	Person     string
	Name       string
	Email      string
	Phone      string
	Company    string
	Zone       string
	Answers    map[string]string
	Visitor    string // what the page was opened with as ?axv=
}

// Held is a booking its secret opened.
type Held struct {
	ID, Secret string
	Name       string
	Start, End time.Time
	Zone       string
	Person     string
	Cancelled  bool
}

// ErrGone is a link that does not work, whatever the reason.
var ErrGone = errors.New("this link does not work")

// Refusal is a booking refused, in words for the visitor; Taken when it is
// because somebody else has the time.
type Refusal struct {
	Text  string
	Taken bool
}

func (r *Refusal) Error() string { return r.Text }

// RefusalOf turns a refused command's answer into a Refusal, or an error of
// ours past 500.
func RefusalOf(c features.ServiceResponse) error {
	switch {
	case c.Code < 300:
		return nil
	case c.ErrorCode == "slot_taken" || strings.Contains(c.Message, "already a record"):
		return &Refusal{Text: "That time was just taken. Choose another.", Taken: true}
	case c.Code >= 500:
		return errors.New(c.Message)
	}
	return &Refusal{Text: sentence(c.Message)}
}

// Kind is a family of booking pages.
type Kind interface {
	// Letter starts the kind's tokens.
	Letter() string
	// Bucket names the tenant's rate limits.
	Bucket(tenant uint64) string
	// Open gives the page a token names, ErrGone when its mac is not right
	// or the page is closed.
	Open(ctx context.Context, tenant uint64, id, mac string) (*Page, error)
	// Times are its free times; moving is the booking that is to move.
	Times(ctx context.Context, p *Page, from, to time.Time, count int, moving *Held) ([]Free, string, error)
	// Book makes a booking: nil, a *Refusal, or an error of ours.
	Book(ctx context.Context, p *Page, b Booking) error
	// Held gives the booking a visitor's own link names, with its page;
	// ErrGone when the secret is not right.
	Held(ctx context.Context, tenant uint64, id, mac, booking, secret string) (*Page, *Held, error)
	Cancel(ctx context.Context, p *Page, h *Held, reason string) error
	Move(ctx context.Context, p *Page, h *Held, start time.Time) error
	// File is the booking as an .ics.
	File(ctx context.Context, p *Page, h *Held) (string, error)
}

// Host is what every kind's pages stand on.
type Host struct {
	JetStream JetStreamFor
	// Base is the tenant's public address, for the links to cancel.
	Base func(ctx context.Context, tenant uint64) string
	// Now is the clock (time.Now when nil), for tests.
	Now   func() time.Time
	Kinds []Kind
}

// Server serves booking pages.
type Server struct{ host func() Host }

// Register adds the booking routes to router (outside /api/v1: no session).
func Register(router gin.IRouter, host func() Host) {
	s := &Server{host}
	router.GET(Path+":token", s.page)
	router.GET(Path+":token/times", s.times)
	router.POST(Path+":token", s.book)
	router.GET(Path+":token/c/:cancel", s.heldPage)
	router.POST(Path+":token/c/:cancel", s.cancel)
	router.GET(Path+":token/c/:cancel/times", s.heldTimes)
	router.POST(Path+":token/c/:cancel/move", s.move)
	router.GET(Path+":token/c/:cancel/meeting.ics", s.file)
}

//go:embed templates/*.html
var files embed.FS

var pages = template.Must(template.New("").ParseFS(files, "templates/*.html"))

const later = "Try again in a minute."

// visit is one request, for a page its token names.
type visit struct {
	c    *gin.Context
	host Host
	kind Kind
	page *Page
	held *Held
	json bool
}

// say answers with an error, as the caller reads it.
func (v *visit) say(status int, msg string) {
	if v.json {
		if msg == "" {
			msg = "This link does not work."
		}
		v.c.JSON(status, gin.H{"error": msg})
		return
	}
	render(v.c, status, view{State: "gone", Error: msg})
}

// open reads the page a request names, and the booking when it names one;
// it answers the request itself when it is refused.
func (s *Server) open(c *gin.Context, asJSON, held bool) (*visit, bool) {
	v := &visit{c: c, host: s.host(), json: asJSON}
	letter, tenant, id, mac, ok := Split(c.Param("token"))
	at := slices.IndexFunc(v.host.Kinds, func(k Kind) bool { return k.Letter() == letter })
	if !ok || at < 0 {
		v.say(http.StatusNotFound, "")
		return nil, false
	}
	v.kind = v.host.Kinds[at]
	var err error
	if held {
		b, secret, _ := strings.Cut(c.Param("cancel"), ".")
		if !ValidID(b) || secret == "" {
			v.say(http.StatusNotFound, "")
			return nil, false
		}
		v.page, v.held, err = v.kind.Held(c.Request.Context(), tenant, id, mac, b, secret)
	} else {
		v.page, err = v.kind.Open(c.Request.Context(), tenant, id, mac)
	}
	switch {
	case errors.Is(err, ErrGone):
		v.say(http.StatusNotFound, "")
		return nil, false
	case err != nil:
		log.Error(c.Request.Context(), log.Wrap(err), "cannot read a booking page")
		v.say(http.StatusServiceUnavailable, "This page cannot be shown right now. "+later)
		return nil, false
	}
	v.page.Token = c.Param("token")
	for i := range v.page.Questions {
		if v.page.Questions[i].Kind == "" {
			v.page.Questions[i].Kind = "text"
		}
	}
	return v, true
}

func (v *visit) here() string { return Path + v.page.Token + "/c/" + v.c.Param("cancel") }

// page draws the booking page; the times come from /times in the
// visitor's zone.
func (s *Server) page(c *gin.Context) {
	v, ok := s.open(c, false, false)
	if !ok {
		return
	}
	w := view{State: "book", Page: v.page, Embed: c.Query("embed") == "1", Times: Path + v.page.Token + "/times"}
	if !v.page.Active {
		w.State = "paused"
	} else if v.page.Sold {
		w.State = "sold"
	}
	render(c, http.StatusOK, w)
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

func (s *Server) times(c *gin.Context) {
	if v, ok := s.open(c, true, false); ok {
		if v.page.Sold { // the shop shows them
			v.say(http.StatusNotFound, "These times are booked in the shop.")
			return
		}
		v.times()
	}
}

func (s *Server) heldTimes(c *gin.Context) {
	if v, ok := s.open(c, true, true); ok {
		v.times()
	}
}

// times answers the free times as days in the visitor's zone.
func (v *visit) times() {
	c := v.c
	if !v.allow("times", 2, 30) {
		return
	}
	loc := ZoneOr(c.Query("zone"))
	free, problem, err := v.kind.Times(c.Request.Context(), v.page, time.Time{}, time.Time{}, 400, v.held)
	if err != nil {
		log.Error(c.Request.Context(), log.Wrap(err), "cannot read a booking page's times")
		v.say(http.StatusServiceUnavailable, "The times cannot be shown right now. "+later)
		return
	}
	slices.SortStableFunc(free, func(a, b Free) int { return a.Start.Compare(b.Start) })
	var days []day
	for _, f := range free {
		l := f.Start.In(loc)
		date := l.Format("2006-01-02")
		if len(days) == 0 || days[len(days)-1].Date != date {
			days = append(days, day{Date: date, Label: l.Format("Monday, January 2")})
		}
		d := &days[len(days)-1]
		d.Times = append(d.Times, slot{Start: Instant(f.Start), Rep: f.Person, Time: l.Format("3:04 PM")})
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"zone": loc.String(), "days": days, "problem": problem})
}

type bookArgs struct {
	Start   string            `json:"start"`
	Rep     string            `json:"rep"`
	Name    string            `json:"name"`
	Email   string            `json:"email"`
	Phone   string            `json:"phone"`
	Company string            `json:"company"`
	Zone    string            `json:"zone"`
	Answers map[string]string `json:"answers"`
	Website string            `json:"website"` // a field people never see: bots fill it
	Visitor string            `json:"visitor"`
}

// asked reads the body and the time it names.
func (v *visit) asked() (a bookArgs, at time.Time, ok bool) {
	if err := json.NewDecoder(http.MaxBytesReader(v.c.Writer, v.c.Request.Body, 32<<10)).Decode(&a); err != nil {
		v.say(http.StatusBadRequest, "The booking could not be read. Reload the page and try again.")
		return a, at, false
	}
	at, err := time.Parse(time.RFC3339, a.Start)
	if err != nil || !v.page.Active {
		v.say(http.StatusBadRequest, "Choose one of the times shown.")
		return a, at, false
	}
	return a, at.UTC(), true
}

// offered is whether the page offers a time now, with whom it offers it; it
// answers itself when not.
func (v *visit) offered(at time.Time, person string) bool {
	free, _, err := v.kind.Times(v.c.Request.Context(), v.page, at.Add(-time.Second), at.Add(time.Duration(v.page.Minutes+1)*time.Minute), 50, v.held)
	if err != nil {
		log.Error(v.c.Request.Context(), log.Wrap(err), "cannot check a booking's time")
		v.say(http.StatusServiceUnavailable, "The booking cannot be made right now. "+later)
		return false
	}
	if !slices.ContainsFunc(free, func(f Free) bool { return f.Start.Equal(at) && f.Person == person }) {
		v.refuse(&Refusal{Text: "That time was just taken. Choose another.", Taken: true})
		return false
	}
	return true
}

// refuse answers for a booking that was not made.
func (v *visit) refuse(err error) {
	var r *Refusal
	switch {
	case errors.As(err, &r) && r.Taken:
		v.c.JSON(http.StatusConflict, gin.H{"error": r.Text, "taken": true})
	case errors.As(err, &r):
		v.say(http.StatusBadRequest, r.Text)
	default:
		log.Error(v.c.Request.Context(), log.Wrap(err), "cannot book")
		v.say(http.StatusServiceUnavailable, "The booking cannot be made right now. "+later)
	}
}

// said is a time as the visitor reads it.
func said(at time.Time, loc *time.Location) string {
	return at.In(loc).Format("Monday, January 2 at 3:04 PM") + " (" + loc.String() + ")"
}

// book books a time the page offers.
func (s *Server) book(c *gin.Context) {
	v, ok := s.open(c, true, false)
	if !ok || !v.allow("book", 0.1, 5) {
		return
	}
	a, at, ok := v.asked()
	if !ok {
		return
	}
	loc := ZoneOr(a.Zone)
	if a.Website != "" {
		c.JSON(http.StatusOK, gin.H{"ok": true, "when": said(at, loc)})
		return
	}
	// Only a time the page offers now, with whom it offers it
	if !v.offered(at, a.Rep) {
		return
	}
	b := Booking{ID: fmt.Sprint(features.NewTSID()), Secret: Secret(), Start: at, Person: a.Rep, Name: limit(a.Name, 200), Email: limit(a.Email, 254),
		Phone: limit(a.Phone, 40), Company: limit(a.Company, 200), Zone: loc.String(), Answers: map[string]string{}, Visitor: a.Visitor}
	own := Path + v.page.Token + "/c/" + b.ID + "." + b.Secret
	if v.host.Base != nil {
		if base := strings.TrimRight(strings.TrimSpace(v.host.Base(c.Request.Context(), v.page.Tenant)), "/"); base != "" {
			b.URL = base + own
		}
	}
	for _, q := range v.page.Questions {
		if x := limit(a.Answers[q.ID], 2000); x != "" {
			b.Answers[q.ID] = x
		}
	}
	if err := v.kind.Book(c.Request.Context(), v.page, b); err != nil {
		v.refuse(err)
		return
	}
	out := gin.H{"ok": true, "when": said(at, loc), "cancelUrl": b.URL}
	if v.page.File {
		out["cancelUrl"], out["file"] = own, own+"/meeting.ics"
	}
	c.JSON(http.StatusOK, out)
}

func limit(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return strings.ToValidUTF8(s[:n], "")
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

// heldPage shows a visitor their booking, to cancel or move it.
func (s *Server) heldPage(c *gin.Context) {
	if v, ok := s.open(c, false, true); ok {
		render(c, http.StatusOK, v.view())
	}
}

func (v *visit) view() view {
	w := view{State: "cancel", Page: v.page, Name: v.held.Name, Action: v.here(), Times: v.here() + "/times",
		Moves: v.page.Move && v.page.Active && !v.held.Cancelled && v.host.now().Before(v.held.Start), Zone: v.held.Zone}
	if !v.held.Start.IsZero() {
		w.When = said(v.held.Start, ZoneOr(v.held.Zone))
	}
	if v.held.Cancelled {
		w.State = "cancelled"
	}
	return w
}

func (h Host) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (s *Server) cancel(c *gin.Context) {
	v, ok := s.open(c, false, true)
	if !ok || !v.allow("cancel", 0.1, 5) {
		return
	}
	w := v.view()
	if !v.held.Cancelled {
		if err := v.kind.Cancel(c.Request.Context(), v.page, v.held, limit(c.PostForm("reason"), 500)); err != nil {
			status := http.StatusServiceUnavailable
			w.Error = "The booking could not be cancelled right now. " + later
			var r *Refusal
			if errors.As(err, &r) {
				status, w.Error = http.StatusConflict, r.Text
			} else {
				log.Error(c.Request.Context(), log.Wrap(err), "cannot cancel a booking")
			}
			render(c, status, w)
			return
		}
	}
	w.State = "cancelled"
	render(c, http.StatusOK, w)
}

// move moves a booking to another time the page offers.
func (s *Server) move(c *gin.Context) {
	v, ok := s.open(c, true, true)
	if !ok {
		return
	}
	if !v.page.Move {
		v.say(http.StatusNotFound, "")
		return
	}
	if !v.allow("move", 0.1, 5) {
		return
	}
	a, at, ok := v.asked()
	if !ok {
		return
	}
	if v.held.Cancelled {
		v.say(http.StatusBadRequest, "This booking is cancelled.")
		return
	}
	if !v.offered(at, a.Rep) {
		return
	}
	if err := v.kind.Move(c.Request.Context(), v.page, v.held, at); err != nil {
		v.refuse(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "when": said(at, ZoneOr(a.Zone)), "cancelUrl": v.here(), "file": v.here() + "/meeting.ics"})
}

// file gives a booking for the visitor's calendar.
func (s *Server) file(c *gin.Context) {
	v, ok := s.open(c, false, true)
	if !ok {
		return
	}
	if !v.page.File || v.held.Cancelled {
		v.say(http.StatusNotFound, "")
		return
	}
	text, err := v.kind.File(c.Request.Context(), v.page, v.held)
	if err != nil {
		log.Error(c.Request.Context(), log.Wrap(err), "cannot write a booking's calendar file")
		v.say(http.StatusServiceUnavailable, "The file cannot be made right now. "+later)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Disposition", `attachment; filename="meeting.ics"`)
	c.Data(http.StatusOK, "text/calendar; charset=utf-8", []byte(text))
}

type view struct {
	State  string // book, paused, cancel, cancelled or gone
	Page   *Page
	Embed  bool
	When   string
	Name   string
	Action string // where the booking is changed
	Times  string // where the free times are read
	Moves  bool   // whether it may be moved
	Zone   string // the zone it was booked in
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
func (v *visit) allow(what string, rate, burst float64) bool {
	ctx := v.c.Request.Context()
	if v.host.JetStream == nil {
		return true
	}
	js, err := v.host.JetStream(ctx, v.page.Tenant)
	if err != nil {
		return true
	}
	kv, err := RateBucket(ctx, js, v.kind.Bucket(v.page.Tenant), "Booking pages' rate limits (forge 62g-2)")
	if err != nil {
		return true
	}
	ok, wait, err := Take(ctx, kv, what+"."+v.page.ID+"."+ClientKey(v.c), rate, burst, v.host.now())
	if err != nil || ok {
		return true
	}
	v.c.Header("Retry-After", fmt.Sprint(int(math.Ceil(wait.Seconds()))))
	v.c.JSON(http.StatusTooManyRequests, gin.H{"error": "Too many tries. Wait a minute and try again."})
	return false
}
