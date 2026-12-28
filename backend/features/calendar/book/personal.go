package calendarbook

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/calendar"
	"github.com/SgtFlame/foundation/backend/features/calendar/ical"
	"github.com/SgtFlame/foundation/backend/features/calendar/when"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/nats-io/nats.go/jetstream"
)

// App is the Calendar library app, whose principal reads and books people's
// own pages.
const App = "calendar"

// PersonalLetter starts the tokens of people's own booking pages.
const PersonalLetter = "m"

// Personal is people's own booking pages (forge 28n-2). Its token is signed
// for one page and its linkVersion, so a new link stops the old one.
type Personal struct {
	Records   data.Deps
	JetStream JetStreamFor
	// Tools gives the tools a principal's tenant has (tools.Available).
	Tools func(args features.ServiceArgs) []tools.Tool
	// On is whether the tenant lets people have booking links; nil is yes.
	On func(ctx context.Context, tenant uint64) bool
}

// Key is the tenant's key for signing people's booking links: made once,
// shared by every process.
func Key(ctx context.Context, js JetStreamFor, tenant uint64) ([]byte, error) {
	if js == nil {
		return nil, errors.New("no JetStream")
	}
	s, err := js(ctx, tenant)
	if err != nil {
		return nil, err
	}
	bucket := fmt.Sprintf("calendar_keys_%d", tenant)
	kv, err := s.KeyValue(ctx, bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = s.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: bucket, History: 1, Description: "Booking links' signing key (forge 28n-2)"}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = s.KeyValue(ctx, bucket)
		}
	}
	if err != nil {
		return nil, err
	}
	if e, err := kv.Get(ctx, "book"); err == nil {
		return e.Value(), nil
	} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, err
	}
	k := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, k); err != nil {
		return nil, err
	}
	if _, err := kv.Create(ctx, "book", k); err != nil && !errors.Is(err, jetstream.ErrKeyExists) {
		return nil, err
	}
	e, err := kv.Get(ctx, "book")
	if err != nil {
		return nil, err
	}
	return e.Value(), nil
}

func sign(k []byte, tenant uint64, page string, version int) string {
	h := hmac.New(sha256.New, k)
	fmt.Fprintf(h, "calendar|%d|%s|%d", tenant, page, version)
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil)[:18])
}

// Link is the address of a person's booking page under base.
func Link(ctx context.Context, js JetStreamFor, base string, tenant uint64, page string, version int) (string, error) {
	if !ValidID(page) {
		return "", errors.New("not a booking page's id")
	}
	k, err := Key(ctx, js, tenant)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(base, "/") + Path + PersonalLetter + strconv.FormatUint(tenant, 10) + "." + page + "." + sign(k, tenant, page, version), nil
}

// As is the Calendar app in a tenant, who reads and books.
func As(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, App)}
}

func (Personal) as(ctx context.Context, tenant uint64) features.ServiceArgs { return As(ctx, tenant) }

// ForShop is a booking link whose times a shop sells (forge 28n-5), or nil
// when there is none any more.
func (k Personal) ForShop(ctx context.Context, tenant uint64, id string) *Page {
	if !ValidID(id) {
		return nil
	}
	p, r, open := k.read(ctx, tenant, id)
	if p == nil || Str(r, "status") == "closed" {
		return nil
	}
	p.Active = p.Active && open
	return p
}

func (Personal) Letter() string { return PersonalLetter }

func (Personal) Bucket(tenant uint64) string { return fmt.Sprintf("calendar_book_rate_%d", tenant) }

// read is a page as its record says, with whether it is open to anybody:
// its owner still a member, and the tenant wanting such pages.
func (k Personal) read(ctx context.Context, tenant uint64, id string) (*Page, data.Record, bool) {
	r := Get(k.as(ctx, tenant), k.Records, "calBookingPage", id)
	if r == nil {
		return nil, nil, false
	}
	p := &Page{Tenant: tenant, ID: id, Name: Str(r, "name"), Intro: Str(r, "intro"), Minutes: Num(r, "minutes", 30), Move: true, File: true,
		Mails: Str(r, "connection") != "" && Str(r, "from") != "", Phone: Str(r, "where") == "phone", Active: Str(r, "status") == "active", Sold: strings.TrimSpace(string(r["forShop"])) == "true"}
	switch Str(r, "where") {
	case "link":
		p.Where = "online"
	case "phone":
		p.Where = "by phone"
	case "place":
		p.Where = Str(r, "whereText")
	}
	_ = json.Unmarshal(r["questions"], &p.Questions)
	open := Str(r, "status") != "closed" && authz.HeldWhy(tenant, App) == "" && (k.On == nil || k.On(ctx, tenant))
	if k.Records.Members != nil {
		// nobody has an account while one person uses the server alone
		if l := k.Records.Members(tenant); len(l) > 0 {
			at := slices.IndexFunc(l, func(m data.Member) bool { return !m.Guest && fmt.Sprint(m.ID) == Str(r, "owner") })
			if at >= 0 {
				p.Who = strings.TrimSpace(l[at].DisplayName)
				if p.Who == "" {
					p.Who = l[at].Username
				}
			}
			open = open && at >= 0
		}
	}
	return p, r, open
}

func (k Personal) Open(ctx context.Context, tenant uint64, id, mac string) (*Page, error) {
	key, err := Key(ctx, k.JetStream, tenant)
	if err != nil {
		return nil, err
	}
	p, r, open := k.read(ctx, tenant, id)
	if p == nil || !open || !hmac.Equal([]byte(mac), []byte(sign(key, tenant, id, Num(r, "linkVersion", 1)))) {
		return nil, ErrGone
	}
	return p, nil
}

func (k Personal) Times(ctx context.Context, p *Page, from, to time.Time, count int, moving *Held) ([]Free, string, error) {
	in := map[string]any{"page": p.ID, "count": count}
	if !from.IsZero() {
		in["from"] = Instant(from)
	}
	if !to.IsZero() {
		in["to"] = Instant(to)
	}
	if moving != nil {
		in["booking"] = moving.ID
	}
	out, err := CallTool(k.Tools, k.as(ctx, p.Tenant), "calendar.bookingTimes", in)
	if err != nil {
		return nil, "", err
	}
	return FreeFrom(out)
}

func (k Personal) send(ctx context.Context, tenant uint64, id, typ, booking string, args map[string]any) error {
	raw, _ := json.Marshal(args)
	return RefusalOf(k.Records.Bus.Execute(bus.Request{ServiceArgs: k.as(ctx, tenant), ID: id, Type: typ, Target: booking, Args: raw}).Common)
}

func (k Personal) Book(ctx context.Context, p *Page, b Booking) error {
	return k.send(ctx, p.Tenant, "book-"+b.ID, "calendar.booking.make", b.ID, map[string]any{"page": p.ID, "start": Instant(b.Start), "name": b.Name, "email": b.Email,
		"phone": b.Phone, "zone": b.Zone, "answers": b.Answers, "secret": b.Secret, "manageUrl": b.URL})
}

// Held opens a booking by its secret alone: a link that was replaced, or a
// page that is closed, still lets whoever booked cancel.
func (k Personal) Held(ctx context.Context, tenant uint64, id, _, booking, secret string) (*Page, *Held, error) {
	p, _, open := k.read(ctx, tenant, id)
	if p == nil {
		return nil, nil, ErrGone
	}
	r := Get(k.as(ctx, tenant), k.Records, "calBooking", booking)
	if r == nil || Str(r, "page") != id || Str(r, "secret") == "" || !hmac.Equal([]byte(Str(r, "secret")), []byte(secret)) {
		return nil, nil, ErrGone
	}
	p.Active = p.Active && open
	h := &Held{ID: booking, Secret: secret, Name: Str(r, "name"), Zone: Str(r, "zone"), Person: Str(r, "owner"), Cancelled: Str(r, "status") == "cancelled"}
	h.Start, _ = time.Parse(time.RFC3339, Str(r, "start"))
	h.End, _ = time.Parse(time.RFC3339, Str(r, "end"))
	return p, h, nil
}

func (k Personal) Cancel(ctx context.Context, p *Page, h *Held, reason string) error {
	return k.send(authz.DespiteHolds(ctx), p.Tenant, "book-cancel-"+h.ID, "calendar.booking.cancel", h.ID, map[string]any{"secret": h.Secret, "reason": reason})
}

func (k Personal) Move(ctx context.Context, p *Page, h *Held, start time.Time) error {
	return k.send(ctx, p.Tenant, fmt.Sprintf("book-move-%d", features.NewTSID()), "calendar.booking.move", h.ID, map[string]any{"secret": h.Secret, "start": Instant(start)})
}

func (k Personal) File(ctx context.Context, p *Page, h *Held) (string, error) {
	loc := ZoneOr(h.Zone)
	at := func(t time.Time) when.Zoned {
		return when.Zoned{Local: t.In(loc).Format("2006-01-02T15:04:05"), Zone: loc.String()}
	}
	e := calendar.Event{ID: "cb-" + h.ID, ICalUID: "cb-" + h.ID + "@axiom", Title: p.Name, Start: at(h.Start), End: at(h.End), Status: "confirmed", Transparency: "opaque"}
	if p.Who != "" {
		e.Title += " with " + p.Who
	}
	if r := Get(k.as(ctx, p.Tenant), k.Records, "calBookingPage", p.ID); r != nil {
		switch Str(r, "where") {
		case "link":
			e.Location, e.VideoLink = Str(r, "whereText"), Str(r, "whereText")
		case "place":
			e.Location = Str(r, "whereText")
		}
	}
	if b := Get(k.as(ctx, p.Tenant), k.Records, "calBooking", h.ID); b != nil {
		if u := Str(b, "manageUrl"); u != "" {
			e.Description = "Move or cancel: " + u
		}
	}
	return ical.Compose(ical.MethodPublish, []calendar.Event{e}, ical.ComposeOptions{})
}
