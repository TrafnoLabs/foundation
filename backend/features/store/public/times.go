package storepublic

import (
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	"github.com/SgtFlame/foundation/backend/features/decimal"
	gtmbook "github.com/SgtFlame/foundation/backend/features/gtm/book"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text/storehtml"
)

// Services (forge 74c-3). A service with a time is sold with one: the buyer
// picks it from the business's booking page before they pay, it is held as
// they go to pay, and the Go to market app books it once they have. The
// holding is done here, and what follows an order by that app's triggers.

const (
	zoneCookie = "shop_zone"
	maxTimes   = 1000 // free times read at once
	daysShown  = 7    // days with a free time on one page

	// how long a time is held: past the payment page's own half hour, so
	// that a payment made in its last minute still finds it
	holdFor = 65 * time.Minute
)

// pick is a time a buyer chose, and whose it is.
type pick struct {
	start time.Time
	rep   string
}

func (p pick) String() string { return strconv.FormatInt(p.start.Unix(), 10) + ":" + p.rep }

// readPick reads a time as the cookie and the forms write it; what is not
// one is none.
func readPick(s string) pick {
	at, rep, ok := strings.Cut(s, ":")
	n, err := strconv.ParseInt(at, 10, 64)
	if !ok || err != nil || n <= 0 || n > 1<<33 || !idPattern.MatchString(rep) {
		return pick{}
	}
	return pick{time.Unix(n, 0).UTC(), rep}
}

// booked is the time an order's line bought.
type booked struct {
	Page    string  `json:"page"`
	Rep     string  `json:"rep"`
	Start   string  `json:"start"`
	Minutes float64 `json:"minutes"`
	Zone    string  `json:"zone"`
	URL     string  `json:"url"`
	Notice  float64 `json:"notice"`
	State   string  `json:"state"` // held, booked, lost or off
	Booking string  `json:"booking"`
	Off     *struct {
		By     string `json:"by"`
		InTime bool   `json:"inTime"`
	} `json:"off"`
}

func (b *booked) start() time.Time {
	t, _ := time.Parse(time.RFC3339, b.Start)
	return t.UTC()
}

func (b *booked) is(p pick) bool { return b.Rep == p.rep && b.start().Equal(p.start) }

// deposit is the part of a price paid at once, as store.checkout.start
// works it out.
func deposit(price *big.Rat, percent int) *big.Rat {
	return decimal.Round(new(big.Rat).Mul(price, big.NewRat(int64(percent), 100)), 2, decimal.HalfUp)
}

// when is a time as its buyer reads it.
func when(at time.Time, l *time.Location) string {
	return at.In(l).Format("Monday, January 2 at 3:04 PM") + ", " + zoneName(l)
}

// zones are those a visitor may see times in; any other they came with, or
// the shop's own, is added.
var zones = []storehtml.Link{
	{Title: "Eastern Time, New York", Href: "America/New_York"}, {Title: "Central Time, Chicago", Href: "America/Chicago"}, {Title: "Mountain Time, Denver", Href: "America/Denver"},
	{Title: "Arizona, Phoenix", Href: "America/Phoenix"}, {Title: "Pacific Time, Los Angeles", Href: "America/Los_Angeles"}, {Title: "Alaska, Anchorage", Href: "America/Anchorage"}, {Title: "Hawaii, Honolulu", Href: "Pacific/Honolulu"},
	{Title: "Atlantic Time, Halifax", Href: "America/Halifax"}, {Title: "Newfoundland, St. John's", Href: "America/St_Johns"}, {Title: "Mexico City", Href: "America/Mexico_City"}, {Title: "São Paulo", Href: "America/Sao_Paulo"}, {Title: "Buenos Aires", Href: "America/Argentina/Buenos_Aires"},
	{Title: "London, Dublin and Lisbon", Href: "Europe/London"}, {Title: "Paris, Berlin, Madrid and Rome", Href: "Europe/Paris"}, {Title: "Athens, Helsinki and Kyiv", Href: "Europe/Athens"}, {Title: "Istanbul", Href: "Europe/Istanbul"},
	{Title: "Lagos", Href: "Africa/Lagos"}, {Title: "Johannesburg", Href: "Africa/Johannesburg"}, {Title: "Nairobi", Href: "Africa/Nairobi"}, {Title: "Dubai", Href: "Asia/Dubai"}, {Title: "Karachi", Href: "Asia/Karachi"}, {Title: "India, Kolkata", Href: "Asia/Kolkata"},
	{Title: "Bangkok and Jakarta", Href: "Asia/Bangkok"}, {Title: "Singapore, Hong Kong and Manila", Href: "Asia/Singapore"}, {Title: "Tokyo and Seoul", Href: "Asia/Tokyo"}, {Title: "Perth", Href: "Australia/Perth"}, {Title: "Sydney and Melbourne", Href: "Australia/Sydney"}, {Title: "Auckland", Href: "Pacific/Auckland"},
	{Title: "UTC", Href: "UTC"},
}

func zoneName(l *time.Location) string {
	for _, z := range zones {
		if z.Href == l.String() {
			return z.Title
		}
	}
	return strings.ReplaceAll(l.String(), "_", " ")
}

func zonesWith(l *time.Location) []storehtml.Link {
	if slices.ContainsFunc(zones, func(z storehtml.Link) bool { return z.Href == l.String() }) {
		return zones
	}
	return append([]storehtml.Link{{Title: zoneName(l), Href: l.String()}}, zones...)
}

// zoned is the zone this visitor reads times in: the one they chose, or the
// shop's.
func (v *visit) zoned() *time.Location {
	kept, _ := v.c.Cookie(zoneCookie)
	for _, s := range []string{v.c.Query("zone"), v.c.PostForm("zone"), kept, v.zone} {
		if l := calendarbook.Zone(s); l != nil {
			return l
		}
	}
	return time.UTC
}

func (v *visit) book() (gtmbook.Deps, bool) {
	if v.d.Book == nil {
		return gtmbook.Deps{}, false
	}
	return v.d.Book(), true
}

// bookingPage is where a product's times come from, or nil when there is
// no such page any more.
func (v *visit) bookingPage(p product) *gtmbook.Page {
	d, ok := v.book()
	if !ok || !p.timed() {
		return nil
	}
	return gtmbook.Read(v.args.Context(), d, v.tenant, p.BookingPage)
}

// free is whether a time can still be had for a product: it is offered, or
// it is held for this visitor's own unpaid order.
func (v *visit) free(p product, at pick, own *order) (bool, error) {
	if own != nil && own.Payment == "pending" {
		for _, l := range own.Lines {
			if l.Time != nil && l.Time.Page == p.BookingPage && l.Time.is(at) && at.start.After(v.d.now()) {
				return true, nil
			}
		}
	}
	page := v.bookingPage(p)
	d, ok := v.book()
	if page == nil || !ok || !page.Active {
		return false, nil
	}
	return v.offered(d, page, at)
}

func (v *visit) offered(d gtmbook.Deps, page *gtmbook.Page, at pick) (bool, error) {
	l, err := gtmbook.Times(v.args.Context(), d, v.tenant, page.ID, at.rep, at.start.Add(-time.Second), at.start.Add(time.Duration(page.Minutes+1)*time.Minute), 50)
	return slices.ContainsFunc(l, func(f gtmbook.Free) bool { return f.Person == at.rep && f.Start.Equal(at.start) }), err
}

const goneTime = "That time was just taken. Choose another: nothing was charged."

func holdKey(order string, i int) string { return order + "-" + strconv.Itoa(i+1) }

// hold holds the times of a cart that is about to be paid, giving what each
// line keeps of its own; when one is gone it says so, and holds none.
func (v *visit) hold(id string, p priced) (map[int]map[string]any, string) {
	out := map[int]map[string]any{}
	drop := func() {
		for i := range out {
			v.unhold(id, i)
		}
	}
	for i, x := range p.items {
		if x.at.rep == "" {
			continue
		}
		var of variant
		var what product
		if ok, err := one(v.shop, entityVariant, x.variant, &of); err != nil || !ok {
			drop()
			return nil, goneTime
		}
		if ok, err := one(v.shop, entityProduct, of.Product, &what); err != nil || !ok {
			drop()
			return nil, goneTime
		}
		page := v.bookingPage(what)
		if page == nil || !v.sandboxed() && !v.take(holdKey(id, i), page.ID, x.at) {
			drop()
			return nil, goneTime
		}
		out[i] = map[string]any{"page": page.ID, "rep": x.at.rep, "start": x.at.start.Format(time.RFC3339), "minutes": page.Minutes, "zone": v.zoned().String(), "url": v.home + "/o/" + id}
	}
	return out, ""
}

func (v *visit) take(key, page string, at pick) bool {
	res := v.asBooking("gtm.slot.hold", key, map[string]any{"page": page, "rep": at.rep, "start": at.start.Format(time.RFC3339), "until": v.d.now().Add(holdFor).UTC().Format(time.RFC3339)})
	if res != nil {
		log.With("hold", key).Info(v.args.Context(), "a time could not be held: %v", res)
	}
	return res == nil
}

func (v *visit) unhold(order string, i int) {
	if v.sandboxed() { // a trial holds no real time
		return
	}
	if err := v.asBooking("gtm.slot.release", holdKey(order, i), map[string]any{}); err != nil {
		// it is free again by itself when its hold runs out
		log.With("order", order).Warn(v.args.Context(), "a held time was not let go: %v", err)
	}
}

// asBooking sends a command as the Go to market app, whose the times are.
func (v *visit) asBooking(typ, target string, args map[string]any) error {
	res := v.sendAs(gtmbook.As(v.args.Context(), v.tenant), gtmbook.App, typ, target, args)
	if res.Common.Code >= 300 {
		return errors.New(res.Common.Message)
	}
	return nil
}

// described is a line on Stripe's page: what was chosen, when, and that it
// is a deposit.
func (l orderLine) described(zone *time.Location) string {
	var out []string
	if l.Options != "" {
		out = append(out, l.Options)
	}
	if l.Time != nil {
		out = append(out, when(l.Time.start(), zone))
	}
	if l.Rest != "" {
		out = append(out, fmt.Sprintf("Deposit of %d%%, the rest comes as an invoice", int(l.Deposit)))
	}
	return strings.Join(out, ". ")
}

// choose fills the days of a page of times.
func (v *visit) choose(t *storehtml.Times, page *gtmbook.Page, rep, here string) {
	d, ok := v.book()
	l := v.zoned()
	t.Zone, t.Zones = l.String(), zonesWith(l)
	t.None = "There is no free time just now. Come back later"
	if v.Email != "" {
		t.None += ", or write to " + v.Email
	}
	t.None += "."
	if page == nil || !ok || !page.Active {
		return
	}
	times, err := gtmbook.Times(v.args.Context(), d, v.tenant, page.ID, rep, time.Time{}, time.Time{}, maxTimes)
	if err != nil {
		v.fail(err)
		return
	}
	slices.SortStableFunc(times, func(a, b gtmbook.Free) int { return a.Start.Compare(b.Start) })
	link := func(after string) string {
		q := url.Values{"zone": {l.String()}}
		for _, h := range t.Hidden {
			q.Set(h.Title, h.Href)
		}
		if after != "" {
			q.Set("after", after)
		}
		return here + "?" + q.Encode()
	}
	after, last, seen := v.c.Query("after"), "", time.Time{}
	for _, f := range times {
		at := f.Start.In(l)
		day := at.Format("2006-01-02")
		if day <= after || f.Start.Equal(seen) { // one of those who are free then is enough
			continue
		}
		if day != last {
			if len(t.Days) == daysShown {
				t.Later = link(last)
				break
			}
			t.Days, last = append(t.Days, storehtml.Day{Label: at.Format("Monday, January 2")}), day
		}
		seen = f.Start
		x := &t.Days[len(t.Days)-1]
		x.Times = append(x.Times, storehtml.Link{Title: at.Format("3:04 PM"), Href: pick{f.Start, f.Person}.String()})
	}
	if after != "" {
		t.Earlier = link("")
	}
}

func (v *visit) drawTimes(t storehtml.Times) {
	if v.failed != nil {
		trouble(v.c, v.failed)
		return
	}
	v.keepZone()
	res := storehtml.TimesPage(v.dressed(), t)
	v.own("same-origin", "'self'")
	v.c.String(http.StatusOK, res.HTML)
}

func (v *visit) keepZone() {
	for _, s := range []string{v.c.Query("zone"), v.c.PostForm("zone")} {
		if l := calendarbook.Zone(s); l != nil {
			v.keep(zoneCookie, l.String(), 365*24*time.Hour)
			return
		}
	}
}

// pickTime is where a buyer chooses the time of a service.
func pickTime(v *visit) {
	p := bySlug[product](v.shop, entityProduct, v.c.Param("slug"))
	if p == nil || !p.visible() || !p.timed() || !v.sells() {
		v.missing("Product")
		return
	}
	var x variant
	id := v.c.Query("variant")
	if !idPattern.MatchString(id) {
		v.to(v.at("p", p.Slug))
		return
	}
	ok, err := one(v.shop, entityVariant, id, &x)
	if err != nil {
		v.fail(err)
	}
	if !ok || x.Product != p.ID || !x.Active {
		v.missing("Product")
		return
	}
	t := storehtml.Times{Title: p.Title, Back: v.at("p", p.Slug), Post: v.home + "/cart/add", Hidden: []storehtml.Link{{Title: "variant", Href: id}}}
	if o := x.options(); o != "" {
		t.Title += ", " + o
	}
	page := v.bookingPage(*p)
	if page != nil {
		t.Lead = fmt.Sprintf("It takes %d minutes. It is kept for you while you pay.", page.Minutes)
	}
	v.choose(&t, page, "", v.at("p", p.Slug)+"/times")
	v.drawTimes(t)
}

// lineOf is the line of an order a request names, when it has a time or a
// question to change; it answers itself when there is none.
func (v *visit) lineOf() (*order, int) {
	o := v.order(v.c.Param("order"))
	n, err := strconv.Atoi(v.c.Param("line"))
	if o == nil || err != nil || n < 1 || n > len(o.Lines) || o.Payment != "paid" && o.Payment != "partRefunded" || int(o.Lines[n-1].Back) >= int(o.Lines[n-1].Quantity) {
		v.missing("Order")
		return nil, 0
	}
	return o, n - 1
}

// moves is whether a time can be changed by its buyer now: until the
// notice, or at once when the one they paid for was gone.
func (b *booked) moves(now time.Time) bool {
	return b != nil && (b.State == "lost" || b.State == "booked" && b.Off == nil && !now.Add(time.Duration(b.Notice)*time.Hour).After(b.start()))
}

// newTime is where a buyer moves the time they booked, or chooses another
// when the one they paid for was gone.
func newTime(v *visit) {
	o, i := v.lineOf()
	if o == nil {
		return
	}
	l := o.Lines[i]
	home := v.home + "/o/" + o.ID
	if !l.Time.moves(v.d.now()) {
		v.to(home)
		return
	}
	here := home + "/time/" + strconv.Itoa(i+1)
	t := storehtml.Times{Title: l.Title, Back: home, Post: here}
	rep := ""
	if l.Time.State == "booked" {
		t.Lead = "It is on " + when(l.Time.start(), v.zoned()) + ". Choose when it shall be instead."
		rep = l.Time.Rep // a booking stays with whom it is with
	}
	if v.c.Query("said") == "taken" {
		t.Note = "That time was just taken. Choose another."
	}
	page := v.bookingPage(product{Kind: "service", ServiceHow: "book", BookingPage: l.Time.Page})
	v.choose(&t, page, rep, here)
	v.drawTimes(t)
}

func moveTime(v *visit, f url.Values) {
	o, i := v.lineOf()
	if o == nil {
		return
	}
	l := o.Lines[i]
	home := v.home + "/o/" + o.ID
	here := home + "/time/" + strconv.Itoa(i+1)
	at := readPick(f.Get("at"))
	if at.rep == "" || !l.Time.moves(v.d.now()) {
		v.to(home)
		return
	}
	d, ok := v.book()
	page := v.bookingPage(product{Kind: "service", ServiceHow: "book", BookingPage: l.Time.Page})
	if !ok || page == nil {
		v.to(home)
		return
	}
	v.keepZone()
	free, err := v.offered(d, page, at)
	if err != nil {
		trouble(v.c, err)
		return
	}
	start := at.start.Format(time.RFC3339)
	key := holdKey(o.ID, i)
	switch {
	case !free || v.sandboxed(): // a trial books nothing
	case l.Time.State == "booked":
		free = at.rep == l.Time.Rep && v.asBooking("gtm.booking.move", l.Time.Booking, map[string]any{"start": start, "token": key}) == nil
	default:
		if free = v.take(key, page.ID, at); free {
			// paid already, so it is booked on the spot
			l.Time.Booking = "so-" + key
			if err := v.asBooking("gtm.booking.make", l.Time.Booking, map[string]any{"page": page.ID, "rep": at.rep, "start": start, "name": o.buyer(), "email": o.Email, "zone": v.zoned().String(),
				"cancelToken": key, "cancelUrl": home, "heldFor": key, "order": o.ID, "line": i + 1}); err != nil {
				v.unhold(o.ID, i)
				log.With("order", o.ID).Error(v.args.Context(), err, "a time chosen again was not booked")
				free = false
			}
		}
	}
	if !free {
		v.to(here + "?said=taken")
		return
	}
	// the Go to market app tells the order too; this way the page that
	// comes next has it already
	v.told(v.command("store.order.timed", o.ID, map[string]any{"line": i + 1, "state": "booked", "booking": l.Time.Booking, "start": start, "rep": at.rep}), home)
}

func (o *order) buyer() string {
	if n := strings.TrimSpace(o.Name); n != "" {
		return n
	}
	return "A buyer"
}

func callOff(v *visit, _ url.Values) {
	o, i := v.lineOf()
	if o == nil {
		return
	}
	v.told(v.command("store.order.callOff", o.ID, map[string]any{"line": i + 1}), v.home+"/o/"+o.ID)
}

func sendBrief(v *visit, f url.Values) {
	o, i := v.lineOf()
	if o == nil {
		return
	}
	answers := f["a"]
	if len(answers) > len(o.Lines[i].Asks) {
		answers = answers[:len(o.Lines[i].Asks)]
	}
	if answers == nil {
		answers = []string{}
	}
	v.told(v.command("store.order.brief", o.ID, map[string]any{"line": i + 1, "answers": answers}), v.home+"/o/"+o.ID)
}

// invoice is where the rest of a deposit is paid, as Billing has it.
type invoice struct {
	Status      string `json:"status"`
	Balance     string `json:"balance"`
	CheckoutURL string `json:"checkoutUrl"`
}

// service is what a buyer sees of a service they bought, and whether the
// page should look again by itself.
func (v *visit) service(o *order, i int, line *storehtml.OrderLine) (waits bool) {
	l := o.Lines[i]
	if int(l.Back) >= int(l.Quantity) {
		if t := l.Time; t != nil && t.Start != "" && (t.State == "off" || t.Off != nil) { // the page says above that the money went back
			line.Service = &storehtml.Service{Says: "It was to be on " + when(t.start(), v.zoned()) + ", and was called off."}
		}
		return false
	}
	s, n, home := &storehtml.Service{}, strconv.Itoa(i+1), v.home+"/o/"+o.ID
	line.Service = s
	if t := l.Time; t != nil {
		now := v.d.now()
		switch {
		case t.State == "off" || t.Off != nil:
			s.Says = "It was called off. The shop writes to you."
			if t.Off != nil && t.Off.InTime {
				s.Says, waits = "You called it off. Your money is on its way back.", true
			} else if t.Off != nil && t.Off.By == "buyer" {
				s.Says = "You called it off. The shop decides about your money, and writes to you."
			}
		case t.State == "lost":
			s.Says, s.Move = "The time you chose was gone when your payment came. We are sorry: choose another, or write to the shop to have your money back.", home+"/time/"+n
		case t.State == "booked":
			s.Time = when(t.start(), v.zoned())
			if t.Minutes > 0 {
				s.Time += fmt.Sprintf(", %d minutes", int(t.Minutes))
			}
			switch {
			case !t.start().After(now):
				s.Says = "It has begun, or is over."
			case t.moves(now):
				s.Says, s.Move, s.Off = storehtml.NoticeWords(int(t.Notice)), home+"/time/"+n, home+"/off/"+n
			default:
				s.Says, s.Off, s.Late = "It is too late to move it.", home+"/off/"+n, true
			}
		default:
			s.Time, s.Says, waits = when(t.start(), v.zoned()), "It is being booked.", true
		}
	}
	if len(l.Asks) > 0 {
		s.Asks, s.Told = home+"/brief/"+n, l.Brief != nil
		for j, q := range l.Asks {
			x := storehtml.Question{Q: q}
			if l.Brief != nil && j < len(l.Brief.Answers) {
				x.A = l.Brief.Answers[j].A
			}
			s.Questions = append(s.Questions, x)
		}
	}
	if l.Rest != "" {
		rest := storehtml.Money(l.Rest, o.Currency)
		s.Rest = fmt.Sprintf("You paid a deposit of %d%%. The rest, %s, comes as an invoice.", int(l.Deposit), rest)
		if l.Invoice != "" {
			var inv invoice
			if _, err := one(v.shop, "billingInvoice", l.Invoice, &inv); err != nil {
				v.fail(err)
			}
			switch {
			case inv.Status == "paid":
				s.Rest = "The rest, " + rest + ", is paid too. Thank you."
			case (inv.Status == "open" || inv.Status == "partial") && strings.HasPrefix(inv.CheckoutURL, "https://"):
				s.Rest, s.Pay = "The rest is "+storehtml.Money(inv.Balance, o.Currency)+" with its tax.", inv.CheckoutURL
			}
		}
	}
	return waits
}

// told goes back to a page once it shows what a command did, or says why it
// did not.
func (v *visit) told(res bus.Result, home string) {
	code, why := res.Common.Code, res.Common.Message
	if code >= 500 {
		trouble(v.c, errors.New(why))
		return
	}
	if code >= 300 {
		say(v.c, http.StatusConflict, v.dressed(), "That did not work", sentence(why)+" Go back to your order's page and look again.")
		return
	}
	_ = v.d.Records.Projections.Settle(v.args.Context(), v.tenant, data.Projector)
	v.to(home)
}
