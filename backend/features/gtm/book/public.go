package gtmbook

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	gtmprefs "github.com/SgtFlame/foundation/backend/features/gtm/prefs"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/gin-gonic/gin"
)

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

// Register serves Go to market's booking pages alone; the server registers
// every kind's together (wiring/calendar.go).
func Register(router gin.IRouter, deps func() Deps) {
	calendarbook.Register(router, func() calendarbook.Host {
		d := deps()
		return calendarbook.Host{JetStream: calendarbook.JetStreamFor(d.JetStream), Base: d.Base, Now: d.Now, Kinds: []calendarbook.Kind{Kind{d}}}
	})
}

// Kind is Go to market's booking pages, whose tokens start with b.
type Kind struct{ Deps Deps }

func (Kind) Letter() string { return "b" }

func (Kind) Bucket(tenant uint64) string { return fmt.Sprintf("gtm_book_rate_%d", tenant) }

func (k Kind) Open(ctx context.Context, tenant uint64, id, sig string) (*calendarbook.Page, error) {
	key, err := gtmprefs.Key(ctx, k.Deps.JetStream, tenant)
	if err != nil {
		return nil, err
	}
	if !hmac.Equal([]byte(sig), []byte(mac(key, tenant, id))) {
		return nil, calendarbook.ErrGone
	}
	r := calendarbook.Get(As(ctx, tenant), k.Deps.Records, "gtmBookingPage", id)
	if r == nil {
		return nil, calendarbook.ErrGone
	}
	p := &calendarbook.Page{Tenant: tenant, ID: id, Name: calendarbook.Str(r, "name"), Intro: calendarbook.Str(r, "intro"), Minutes: calendarbook.Num(r, "durationMinutes", 30),
		Active: calendarbook.Str(r, "status") != "paused" && authz.HeldWhy(tenant, App) == "", Company: true, Mails: true}
	_ = json.Unmarshal(r["questions"], &p.Questions)
	return p, nil
}

func (k Kind) Times(ctx context.Context, p *calendarbook.Page, from, to time.Time, count int, _ *calendarbook.Held) ([]Free, string, error) {
	return free(k.Deps, As(ctx, p.Tenant), p.ID, "", from, to, count)
}

func (k Kind) Book(ctx context.Context, p *calendarbook.Page, b calendarbook.Booking) error {
	raw, _ := json.Marshal(map[string]any{"page": p.ID, "rep": b.Person, "start": calendarbook.Instant(b.Start), "name": b.Name, "email": b.Email,
		"company": b.Company, "zone": b.Zone, "answers": b.Answers, "cancelToken": b.Secret, "cancelUrl": b.URL, "visitor": visitorOf(b.Visitor)})
	return calendarbook.RefusalOf(k.Deps.Records.Bus.Execute(bus.Request{ServiceArgs: As(ctx, p.Tenant), ID: "book-" + b.ID, Type: "gtm.booking.make", Target: b.ID, Args: raw}).Common)
}

func (k Kind) Held(ctx context.Context, tenant uint64, id, sig, booking, secret string) (*calendarbook.Page, *calendarbook.Held, error) {
	p, err := k.Open(ctx, tenant, id, sig)
	if err != nil {
		return nil, nil, err
	}
	r := calendarbook.Get(As(ctx, tenant), k.Deps.Records, "gtmBooking", booking)
	if r == nil || calendarbook.Str(r, "page") != id || calendarbook.Str(r, "cancelToken") == "" || !hmac.Equal([]byte(calendarbook.Str(r, "cancelToken")), []byte(secret)) {
		return nil, nil, calendarbook.ErrGone
	}
	h := &calendarbook.Held{ID: booking, Secret: secret, Name: calendarbook.Str(r, "name"), Zone: calendarbook.Str(r, "zone"), Person: calendarbook.Str(r, "rep"), Cancelled: calendarbook.Str(r, "status") == "cancelled"}
	h.Start, _ = time.Parse(time.RFC3339, calendarbook.Str(r, "start"))
	h.End, _ = time.Parse(time.RFC3339, calendarbook.Str(r, "end"))
	return p, h, nil
}

func (k Kind) Cancel(ctx context.Context, p *calendarbook.Page, h *calendarbook.Held, reason string) error {
	raw, _ := json.Marshal(map[string]any{"token": h.Secret, "reason": reason})
	// whoever booked may always cancel
	res := k.Deps.Records.Bus.Execute(bus.Request{ServiceArgs: As(authz.DespiteHolds(ctx), p.Tenant), ID: "book-cancel-" + h.ID, Type: "gtm.booking.cancel", Target: h.ID, Args: raw}).Common
	if strings.Contains(res.Message, "already cancelled") {
		return nil
	}
	return calendarbook.RefusalOf(res)
}

// Move and File are not offered: a booking of these pages is moved by its
// rep, or by the shop that sold it.
func (Kind) Move(context.Context, *calendarbook.Page, *calendarbook.Held, time.Time) error {
	return calendarbook.ErrGone
}

func (Kind) File(context.Context, *calendarbook.Page, *calendarbook.Held) (string, error) {
	return "", calendarbook.ErrGone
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
	return strings.TrimRight(base, "/") + calendarbook.Path + tok, nil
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
