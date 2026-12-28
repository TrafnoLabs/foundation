package storepublic

import (
	"errors"
	"strconv"
	"strings"
	"time"

	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	gtmbook "github.com/SgtFlame/foundation/backend/features/gtm/book"
)

// linkPrefix starts a product's bookingPage, and the page of an order's
// time, when the times are a person's booking link (Calendar, forge 28n-5);
// without it they are a booking page of Go to market (forge 74c-3).
const linkPrefix = "calendar:"

// source is where a service's times come from.
type source struct {
	ref     string // as the product and the order name it
	minutes int
	active  bool
	link    *calendarbook.Page // a person's booking link, or nil
}

func (v *visit) links() (calendarbook.Personal, bool) {
	if v.d.Links == nil {
		return calendarbook.Personal{}, false
	}
	return v.d.Links(), true
}

func (v *visit) book() (gtmbook.Deps, bool) {
	if v.d.Book == nil {
		return gtmbook.Deps{}, false
	}
	return v.d.Book(), true
}

func (v *visit) sourceOf(p product) *source {
	if !p.timed() {
		return nil
	}
	return v.source(p.BookingPage)
}

// source reads where times come from, or gives nil when it is there no more.
func (v *visit) source(ref string) *source {
	if id, ok := strings.CutPrefix(ref, linkPrefix); ok {
		k, on := v.links()
		if !on {
			return nil
		}
		p := k.ForShop(v.args.Context(), v.tenant, id)
		if p == nil {
			return nil
		}
		return &source{ref: ref, minutes: p.Minutes, active: p.Active, link: p}
	}
	d, on := v.book()
	if !on {
		return nil
	}
	p := gtmbook.Read(v.args.Context(), d, v.tenant, ref)
	if p == nil {
		return nil
	}
	return &source{ref: ref, minutes: p.Minutes, active: p.Active}
}

// freeTimes are what a source offers between two instants, zero for as early
// or as late as it allows, at most count of them; with rep only theirs.
func (v *visit) freeTimes(src *source, rep string, from, to time.Time, count int) ([]calendarbook.Free, error) {
	if src.link == nil {
		d, _ := v.book()
		return gtmbook.Times(v.args.Context(), d, v.tenant, src.ref, rep, from, to, count)
	}
	k, _ := v.links()
	l, _, err := k.Times(v.args.Context(), src.link, from, to, count, nil)
	return l, err
}

// take holds a time while its buyer pays; key is what it is held for.
func (v *visit) take(key, ref string, at pick) bool {
	args := map[string]any{"start": at.start.Format(time.RFC3339), "until": v.d.now().Add(holdFor).UTC().Format(time.RFC3339)}
	id, link := strings.CutPrefix(ref, linkPrefix)
	args["page"] = id
	if !link {
		args["rep"] = at.rep
	}
	err := v.asBooking(link, "slot.hold", key, args)
	if err != nil {
		log.With("hold", key).Info(v.args.Context(), "a time could not be held: %v", err)
	}
	return err == nil
}

func (v *visit) unhold(ref, order string, i int) {
	if v.sandboxed() { // a trial holds no real time
		return
	}
	if err := v.asBooking(strings.HasPrefix(ref, linkPrefix), "slot.release", holdKey(order, i), map[string]any{}); err != nil {
		// it is free again by itself when its hold runs out
		log.With("order", order).Warn(v.args.Context(), "a held time was not let go: %v", err)
	}
}

func (v *visit) moveBooking(src *source, booking, key, start string) error {
	secret := "token"
	if src.link != nil {
		secret = "secret"
	}
	return v.asBooking(src.link != nil, "booking.move", booking, map[string]any{"start": start, secret: key})
}

// makeBooking books a time held for a paid order's line and gives its id,
// the one the triggers would give it.
func (v *visit) makeBooking(src *source, o *order, i int, at pick) (string, error) {
	key, home := holdKey(o.ID, i), v.home+"/o/"+o.ID
	args := map[string]any{"start": at.start.Format(time.RFC3339), "name": o.buyer(), "email": o.Email, "zone": v.zoned().String(), "heldFor": key, "order": o.ID, "line": i + 1}
	if src.link != nil {
		args["page"], args["secret"], args["manageUrl"] = src.link.ID, key, home
		// people read it in Calendar and models are given it, so it is not
		// the order's own id, which opens the buyer's page
		id := "shop-" + strconv.Itoa(int(o.Number)) + "-" + strconv.Itoa(i+1)
		return id, v.asBooking(true, "booking.make", id, args)
	}
	args["page"], args["rep"], args["cancelToken"], args["cancelUrl"] = src.ref, at.rep, key, home
	return "so-" + key, v.asBooking(false, "booking.make", "so-"+key, args)
}

// asBooking sends a command as the app whose the times are: Calendar for a
// person's booking link, else Go to market.
func (v *visit) asBooking(link bool, typ, target string, args map[string]any) error {
	as, app := gtmbook.As(v.args.Context(), v.tenant), gtmbook.App
	if link {
		as, app = calendarbook.As(v.args.Context(), v.tenant), calendarbook.App
	}
	res := v.sendAs(as, app, app+"."+typ, target, args)
	if res.Common.Code >= 300 {
		return errors.New(res.Common.Message)
	}
	return nil
}
