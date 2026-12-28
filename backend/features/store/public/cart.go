package storepublic

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	mathrand "math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/decimal"
	gtmlanding "github.com/SgtFlame/foundation/backend/features/gtm/landing"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/payments"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/store/postage"
	"github.com/SgtFlame/foundation/backend/features/text/storehtml"
	"github.com/gin-gonic/gin"
)

// The cart, going to pay and the buyer's own page of an order (forge
// 74b-1). The cart is a cookie: which variants and how many, and nothing
// else, so there is nothing in it worth changing. What it costs is worked
// out here to be shown, and again by store.checkout.start, which is what
// counts.

// Caller calls a connector operation, as Dispatcher.Call does.
type Caller func(args features.ServiceArgs, c connectors.Call) (json.RawMessage, *connectors.Error)

const (
	maxLines = 30 // different things in one cart
	maxEach  = 20 // of one of them
	tries    = 12 // how often a command is sent while others change the same thing
	maxLooks = 15 // how often an unpaid order's page looks again by itself

	cartCookie  = "shop_cart"
	orderCookie = "shop_order"

	entityOrder = "storeOrder"
	entityRate  = "billingTaxRate"

	elsewhere = postage.Elsewhere // a buyer in none of the places in the list

	// Stripe's code for what posting is, for the shops whose sales tax
	// Stripe works out
	postTaxCode = "txcd_92010001"
)

var (
	idPattern    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	orderPattern = regexp.MustCompile(`^[a-z2-7]{26}$`)
	wayPattern   = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
)

// cart is what a visitor put in it.
type cart struct {
	place string // TX, in-GB, OTHER or empty
	way   string // how it is sent: a way's id, pickup, or empty for the first
	news  bool
	items []item
}

type item struct {
	variant  string
	quantity int
	at       pick // for a service with a time: the one chosen
}

// readCart is the cart a cookie holds; what is not one is left out.
func readCart(raw string) cart {
	var c cart
	place, rest, _ := strings.Cut(raw, "!")
	place, c.news = strings.CutSuffix(place, "~")
	place, way, _ := strings.Cut(place, "_")
	if country, _ := postage.Split(place); country != "" || place == elsewhere {
		c.place = place
	}
	if wayPattern.MatchString(way) {
		c.way = way
	}
	for _, s := range strings.Split(rest, ".") {
		id, n, _ := strings.Cut(s, ":")
		n, at, _ := strings.Cut(n, ":")
		q, err := strconv.Atoi(n)
		if err == nil && idPattern.MatchString(id) && len(c.items) < maxLines {
			c.set(id, q)
			c.choose(id, readPick(at))
		}
	}
	return c
}

func (c cart) String() string {
	parts := make([]string, len(c.items))
	for i, x := range c.items {
		parts[i] = x.variant + ":" + strconv.Itoa(x.quantity)
		if x.at.rep != "" {
			parts[i] += ":" + x.at.String()
		}
	}
	place := c.place
	if c.way != "" {
		place += "_" + c.way
	}
	if c.news {
		place += "~" // a cookie is read as a query is, where a plus is a space
	}
	return place + "!" + strings.Join(parts, ".")
}

// set puts so many of a variant in the cart; none takes it out.
func (c *cart) set(variant string, n int) {
	i := slices.IndexFunc(c.items, func(x item) bool { return x.variant == variant })
	switch {
	case n < 1:
		c.items = slices.DeleteFunc(c.items, func(x item) bool { return x.variant == variant })
	case i >= 0:
		c.items[i].quantity = min(n, maxEach)
	case len(c.items) < maxLines:
		c.items = append(c.items, item{variant: variant, quantity: min(n, maxEach)})
	}
}

// choose is the time a buyer wants for something in the cart.
func (c *cart) choose(variant string, at pick) {
	for i := range c.items {
		if c.items[i].variant == variant {
			c.items[i].at = at
		}
	}
}

func (c cart) of(variant string) int {
	for _, x := range c.items {
		if x.variant == variant {
			return x.quantity
		}
	}
	return 0
}

func (v *visit) keep(name, value string, age time.Duration) {
	http.SetCookie(v.c.Writer, &http.Cookie{Name: name, Value: value, Path: Path + v.c.Param("tenant") + "/" + v.address(), MaxAge: int(age.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(v.base, "https:")})
}

func (v *visit) cart() cart {
	raw, _ := v.c.Cookie(cartCookie)
	return readCart(raw)
}

func (v *visit) keepCart(c cart) {
	if len(c.items) == 0 && c.place == "" && c.way == "" {
		v.keep(cartCookie, "", -time.Second)
		return
	}
	v.keep(cartCookie, c.String(), 30*24*time.Hour)
}

// order is an order as its buyer's page and the cart read it.
type order struct {
	ID       string      `json:"_id"`
	Shop     string      `json:"shop"`
	Number   float64     `json:"number"`
	Payment  string      `json:"payment"`
	Lines    []orderLine `json:"lines"`
	Post     bool        `json:"post"`
	Subtotal string      `json:"subtotal"`
	Shipping string      `json:"shipping"`
	Discount string      `json:"discount"`
	Tax      string      `json:"tax"`
	TaxHow   string      `json:"taxHow"`
	TaxName  string      `json:"taxName"`
	Place    string      `json:"taxPlace"`
	Total    string      `json:"total"`
	Refunded string      `json:"refunded"`
	Receipt  *fileRef    `json:"receipt"`
	Currency string      `json:"currency"`
	Email    string      `json:"email"`
	Name     string      `json:"name"`
	ShipTo   *struct {
		Address payments.Address `json:"address"`
	} `json:"shipTo"`
	Way        *way     `json:"way"`
	Sent       []parcel `json:"sent"`
	News       bool     `json:"news"`
	Connection string   `json:"connection"`
	Session    string   `json:"session"`
	PayURL     string   `json:"payUrl"`
	ExpiresAt  string   `json:"expiresAt"`
	Delivered  []handed `json:"delivered"`
	Dispute    *struct {
		Status string `json:"status"`
	} `json:"dispute"`
}

// way is how an order reaches its buyer.
type way struct{ ID, Name string }

// parcel is a part of an order that was sent, or all of it.
type parcel struct {
	At       string `json:"at"`
	Carrier  string `json:"carrier"`
	Tracking string `json:"tracking"`
	URL      string `json:"url"`
	Lines    []struct {
		Line     float64 `json:"line"`
		Quantity float64 `json:"quantity"`
	} `json:"lines"`
}

type orderLine struct {
	Variant  string   `json:"variant"`
	Product  string   `json:"product"`
	Title    string   `json:"title"`
	Options  string   `json:"options"`
	Kind     string   `json:"kind"`
	Quantity float64  `json:"quantity"`
	Price    string   `json:"price"`
	Total    string   `json:"total"`
	TaxCode  string   `json:"taxCode"`
	Image    string   `json:"image"`
	Counted  bool     `json:"counted"`
	Back     float64  `json:"back"`
	Full     string   `json:"full"` // with a deposit: the whole price of one
	Rest     string   `json:"rest"` // what is still to pay then
	Deposit  float64  `json:"deposit"`
	Invoice  string   `json:"invoice"`
	Time     *booked  `json:"time"`
	Asks     []string `json:"asks"`
	Brief    *struct {
		Answers []struct{ Q, A string } `json:"answers"`
	} `json:"brief"`
}

// mine is the order this visitor went to pay last, or nil.
func (v *visit) mine() *order {
	id, _ := v.c.Cookie(orderCookie)
	return v.order(id)
}

func (v *visit) order(id string) *order {
	if !orderPattern.MatchString(id) {
		return nil
	}
	var o order
	if ok, err := one(v.shop, entityOrder, id, &o); err != nil {
		v.fail(err)
		return nil
	} else if !ok || (o.Shop == Sandbox) != v.sandboxed() { // each has its own
		return nil
	}
	return &o
}

// priced is the cart with what it costs now.
type priced struct {
	cart
	page     storehtml.Cart
	physical bool
	posted   bool // whether it goes to an address: something posted, not collected
	unsaid   bool // whether the buyer must still say where they are
}

// price works out what the cart costs. What the visitor's own unpaid order
// holds is theirs still, so it counts as in stock.
func (v *visit) price(c cart, own *order) priced {
	out := priced{cart: c, page: storehtml.Cart{Currency: v.currency, News: strings.TrimSpace(v.News), Ticks: c.news, Pays: len(c.items) > 0}}
	if len(c.items) == 0 {
		return out
	}
	held := map[string]int{}
	if own != nil && own.Payment == "pending" {
		for _, l := range own.Lines {
			if l.Counted {
				held[l.Variant] = int(l.Quantity)
			}
		}
	}
	ids := make([]string, len(c.items))
	for i, x := range c.items {
		ids[i] = x.variant
	}
	in := func(entity string, ids []string) data.Query {
		return data.Query{Entity: entity, Filter: &data.Filter{Field: "_id", Op: "in", Value: quote(ids)}, Limit: maxLines}
	}
	variants := map[string]variant{}
	var of []string
	for _, x := range many[variant](v.shop, in(entityVariant, ids)) {
		variants[x.ID] = x
		of = append(of, x.Product)
	}
	products := map[string]product{}
	if len(of) > 0 {
		for _, p := range many[product](v.shop, in(entityProduct, of)) {
			if p.visible() && p.Shop == v.side {
				products[p.ID] = p
			}
		}
	}
	sum, sent, taxable, grams := new(big.Rat), new(big.Rat), new(big.Rat), 0.0
	out.items = nil
	for _, it := range c.items {
		x, ok := variants[it.variant]
		p, sold := products[x.Product]
		if !ok || !sold || !x.Active || x.Price == "" {
			out.page.Note = "Something in your cart is no longer sold, so it was taken out."
			continue
		}
		each, err := decimal.Parse(x.Price)
		if err != nil {
			v.fail(err)
			return out
		}
		most := maxEach
		if p.Kind == "digital" && !x.Keyed {
			most, it.quantity = 1, 1
		}
		price := x.Price
		if part := p.part(); part > 0 {
			price = decimal.String(deposit(each, part), 2)
		}
		l := storehtml.CartLine{Variant: it.variant, Title: p.Title, Options: x.options(), Href: v.at("p", p.Slug), Quantity: it.quantity, Price: price}
		if part := p.part(); part > 0 {
			full := each
			each = deposit(each, part)
			rest := new(big.Rat).Sub(full, each)
			l.Rest = fmt.Sprintf("This is a deposit of %d%%. The rest, %s, comes as an invoice.", part, storehtml.Money(decimal.String(rest.Mul(rest, big.NewRat(int64(it.quantity), 1)), 2), v.currency))
		}
		if p.timed() {
			most, it.quantity = 1, 1
			l.Quantity = 1
			l.Times = v.at("p", p.Slug) + "/times?variant=" + url.QueryEscape(it.variant)
			if it.at.rep == "" {
				l.Wrong = "Choose a time for it to go on."
			} else {
				l.Time = when(it.at.start, v.zoned())
				if free, err := v.free(p, it.at, own); err != nil {
					v.fail(err)
				} else if !free {
					l.Wrong = "That time is taken now. Choose another."
				}
			}
		} else {
			it.at = pick{}
		}
		if x.Stock != nil {
			left := int(*x.Stock) + held[it.variant]
			most = max(1, min(most, left))
			switch {
			case left < 1:
				l.Wrong = "Sold out. Take it out to go on."
			case left < it.quantity:
				l.Wrong = fmt.Sprintf("There are only %d left.", left)
				if left == 1 {
					l.Wrong = "There is only 1 left."
				}
			}
		}
		if p.Status == "soldOut" {
			l.Wrong = "Sold out. Take it out to go on."
		}
		if l.Wrong != "" {
			out.page.Pays = false
		}
		total := new(big.Rat).Mul(each, big.NewRat(int64(it.quantity), 1))
		sum.Add(sum, total)
		if !p.NoTax {
			taxable.Add(taxable, total)
		}
		l.Most, l.Total = most, decimal.String(total, 2)
		if len(p.Images) > 0 {
			l.Image, l.Alt = v.image(p, p.Images[0].ID, sideSmall), p.Alts[p.Images[0].ID]
		}
		if p.Kind == "physical" {
			out.physical = true
			sent.Add(sent, total)
			grams += x.Weight * float64(it.quantity)
		}
		out.items = append(out.items, it)
		out.page.Lines = append(out.page.Lines, l)
	}
	out.page.Pays = out.page.Pays && len(out.items) > 0
	total := new(big.Rat).Set(sum)
	place := v.post(&out, sent, taxable, total, grams)
	switch v.Tax {
	case "rates":
		tax, name := v.tax(place, taxable)
		if tax != nil {
			out.page.Tax, out.page.TaxName = decimal.String(tax, 2), name
			total.Add(total, tax)
		}
		if out.posted || !out.physical {
			out.page.Places = v.places(out.posted)
			out.unsaid = out.cart.place == ""
		}
	case "stripe":
		out.page.Later = append(out.page.Later, "Sales tax, where there is any, is added on the payment page.")
	}
	out.page.Place = out.cart.place
	if out.posted && out.page.Pays {
		out.page.Later = append(out.page.Later, "You give the address it is sent to on the payment page.")
	}
	out.page.Subtotal, out.page.Total = decimal.String(sum, 2), decimal.String(total, 2)
	return out
}

// post works out how the cart reaches its buyer, adds what that costs, and
// gives the place its sales tax is that of.
func (v *visit) post(out *priced, sent, taxable, total *big.Rat, grams float64) (place string) {
	place = out.cart.place
	if !out.physical || len(out.items) == 0 {
		out.cart.way = ""
		return place
	}
	offers, wrong := v.Postage.Offers(place, v.sellsTo(), grams, sent)
	collects := v.Postage.Collects()
	chosen := v.Postage.Choose(offers, out.cart.way)
	if chosen == nil { // a way there is not to this place
		chosen = v.Postage.Choose(offers, "")
	}
	out.posted = chosen == nil || chosen.ID != postage.PickupID
	out.page.Posts = out.posted
	if out.posted {
		out.page.Places = v.places(true)
		out.page.Way = wrong
	}
	for _, o := range offers {
		if len(offers) > 1 || collects {
			w := storehtml.Way{ID: o.ID, Name: o.Name, Price: o.Price, Chosen: chosen != nil && o.ID == chosen.ID}
			if o.ID == postage.PickupID {
				w.Words = v.Postage.Pickup.Words
			}
			out.page.Ways = append(out.page.Ways, w)
		}
	}
	if chosen != nil && len(out.page.Ways) == 0 {
		out.page.Only = chosen.ID
	}
	if chosen == nil {
		out.unsaid = place == "" && len(v.Postage.Zones) > 0
		out.page.Pays = out.page.Pays && out.unsaid
		out.cart.way = ""
		return place
	}
	out.cart.way = chosen.ID
	if !out.posted {
		return v.Postage.Pickup.State
	}
	price, err := decimal.Parse(chosen.Price)
	if err != nil {
		v.fail(err)
		return place
	}
	out.page.Shipping, out.page.ShippingName = chosen.Price, "Postage, "+chosen.Name
	total.Add(total, price)
	// only with goods that are taxed, as store.checkout.start has it
	if taxable.Sign() > 0 && slices.ContainsFunc(v.TaxRates, func(r taxRate) bool { return r.Place == place && r.Postage }) {
		taxable.Add(taxable, price)
	}
	return place
}

// tax is the shop's own sales tax in a state, nil where it charges none.
func (v *visit) tax(place string, on *big.Rat) (*big.Rat, string) {
	for _, r := range v.TaxRates {
		if r.Place != place {
			continue
		}
		var rate struct{ Name, Percent string }
		if ok, err := one(v.shop, entityRate, r.Rate, &rate); err != nil || !ok {
			if err != nil {
				v.fail(err)
			}
			return nil, ""
		}
		p, err := decimal.Parse(rate.Percent)
		if err != nil {
			v.fail(err)
			return nil, ""
		}
		t := new(big.Rat).Mul(on, p)
		return decimal.Round(t.Quo(t, big.NewRat(100, 1)), 2, decimal.HalfUp), rate.Name
	}
	return nil, ""
}

// places are where a buyer may say they are: where the shop posts to, or
// for what is not posted the states it charges sales tax in.
func (v *visit) places(posts bool) []storehtml.Link {
	var out []storehtml.Link
	if posts {
		for _, p := range v.Postage.Places(v.sellsTo()) {
			out = append(out, storehtml.Link{Title: postage.Named(p), Href: p})
		}
		return out
	}
	for _, r := range v.TaxRates {
		if name := postage.States[r.Place]; name != "" {
			out = append(out, storehtml.Link{Title: name, Href: r.Place})
		}
	}
	slices.SortFunc(out, func(a, b storehtml.Link) int { return strings.Compare(a.Title, b.Title) })
	return out
}

// ours tells that a form was sent from the shop's own page.
func ours(c *gin.Context) bool {
	if s := c.GetHeader("Sec-Fetch-Site"); s != "" && s != "same-origin" && s != "none" {
		return false
	}
	if o := c.GetHeader("Origin"); o != "" {
		u, err := url.Parse(o)
		return err == nil && u.Host == c.Request.Host
	}
	return true
}

// form is a page a visitor sends something to.
func (s *server) form(kind string, rate, burst float64, do func(*visit, url.Values)) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
		if !ours(c) || c.Request.ParseForm() != nil {
			say(c, http.StatusBadRequest, storehtml.Site{}, "That did not work", "Go back to the shop and try again.")
			return
		}
		if v := s.reach(c, s.deps(), kind, rate, burst); v != nil {
			do(v, c.Request.PostForm)
		}
	}
}

// to sends the visitor on after a form.
func (v *visit) to(where string) {
	if v.failed != nil {
		trouble(v.c, v.failed)
		return
	}
	v.c.Header("Cache-Control", "no-store")
	v.c.Redirect(http.StatusSeeOther, where)
}

func addToCart(v *visit, f url.Values) {
	id := f.Get("variant")
	var x variant
	if !idPattern.MatchString(id) {
		v.to(v.home + "/cart")
		return
	}
	ok, err := one(v.shop, entityVariant, id, &x)
	if err != nil {
		v.fail(err)
	}
	c := v.cart()
	at := readPick(f.Get("at"))
	if ok && at.rep == "" && v.failed == nil { // a service with a time is not bought without one
		var p product
		if there, err := one(v.shop, entityProduct, x.Product, &p); err != nil {
			v.fail(err)
		} else if !p.visible() || p.Shop != v.side { // a draft's address is nobody's business
			ok = false
		} else if there && p.timed() {
			v.to(v.at("p", p.Slug) + "/times?variant=" + url.QueryEscape(id))
			return
		}
	}
	switch {
	case v.failed != nil:
	case !ok:
		v.missing("Product")
		return
	case c.of(id) == 0 && len(c.items) >= maxLines:
		v.to(v.home + "/cart?said=full")
		return
	default:
		if at.rep != "" {
			c.set(id, 1)
			c.choose(id, at)
			v.keepZone()
		} else {
			c.set(id, c.of(id)+1)
		}
		v.keepCart(c)
	}
	v.to(v.home + "/cart")
}

// typed is the cart as its form says it.
func (v *visit) typed(f url.Values) cart {
	c := v.cart()
	for _, x := range slices.Clone(c.items) {
		if q := f.Get("q-" + x.variant); q != "" {
			if n, err := strconv.Atoi(q); err == nil {
				c.set(x.variant, max(1, n))
			}
		}
	}
	if gone := f.Get("remove"); gone != "" {
		c.set(gone, 0)
	}
	c.news = f.Get("news") == "yes" && strings.TrimSpace(v.News) != ""
	// a cart that is collected asks for no place, and keeps the one it had
	if f.Has("place") {
		c.place = ""
		if p := f.Get("place"); p == elsewhere {
			c.place = p
		} else if country, _ := postage.Split(p); country != "" {
			c.place = p
		}
	}
	if w := f.Get("way"); wayPattern.MatchString(w) {
		c.way = w
	}
	return c
}

func changeCart(v *visit, f url.Values) {
	v.keepCart(v.typed(f))
	v.to(v.home + "/cart")
}

// said are what the cart can say when somebody comes back to it.
var said = map[string]string{
	"full":   "The cart is full: 30 different things at most.",
	"price":  "The total has changed. Look at it, then go on to payment.",
	"place":  "Say where you are, for the sales tax.",
	"where":  "Say where it goes. What posting costs is added then.",
	"post":   "Posting it is in the total now. Look at it, then go on to payment.",
	"later":  "The payment page cannot be reached just now. Nothing was charged: try again in a moment.",
	"late":   "The time to pay ran out, and nothing was charged. What you chose is still here: pay again.",
	"stripe": "Press Pay again. This time you are taken to Stripe's own page.",
	"back":   "You have not paid. What you chose is still here, and is kept for you for half an hour.",
}

func cartPage(v *visit) {
	own := v.mine()
	v.drawCart(v.price(v.cart(), own), said[v.c.Query("said")], http.StatusOK)
}

func (v *visit) drawCart(p priced, note string, status int) {
	if v.failed != nil {
		trouble(v.c, v.failed)
		return
	}
	if note != "" {
		p.page.Note = note
	}
	res := storehtml.CartPage(v.dressed(), p.page)
	v.own("strict-origin-when-cross-origin", "'self' https:")
	v.c.String(status, res.HTML)
}

// own are the headers of a page that is one visitor's.
func (v *visit) own(referrer, forms string) {
	gtmlanding.Headers(v.c, "", v.base, false)
	h := v.c.Writer.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", referrer)
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Content-Security-Policy", strings.Replace(h.Get("Content-Security-Policy"), "form-action 'none'", "form-action "+forms, 1))
}

// checkout takes the visitor to pay: the order is written and what it holds
// taken from stock, then Stripe makes the page it is paid on.
func checkout(v *visit, f url.Values) {
	c := v.typed(f)
	v.keepCart(c)
	own := v.mine()
	p := v.price(c, own)
	switch {
	case v.failed != nil:
		trouble(v.c, v.failed)
		return
	case !v.sells():
		v.drawCart(p, "The shop cannot take cards yet: write to it instead.", http.StatusOK)
		return
	case len(p.items) != len(c.items) || !p.page.Pays:
		v.keepCart(p.cart)
		v.to(v.home + "/cart")
		return
	case p.unsaid:
		said := "place"
		if p.posted {
			said = "where"
		}
		v.to(v.home + "/cart?said=" + said)
		return
	case f.Get("total") != p.page.Total && p.posted && f.Get("way") != p.way:
		v.keepCart(p.cart)
		v.to(v.home + "/cart?said=post")
		return
	case f.Get("total") != p.page.Total:
		v.to(v.home + "/cart?said=price")
		return
	}
	if own != nil && own.Payment == "pending" {
		if own.same(p, v.d.now()) {
			v.to(own.PayURL)
			return
		}
		if paid := v.close(own); paid {
			v.to(v.home + "/o/" + own.ID)
			return
		}
	}
	id := newOrderID()
	items := make([]map[string]any, len(p.items))
	for i, x := range p.items {
		items[i] = map[string]any{"variant": x.variant, "quantity": x.quantity}
	}
	times, no := v.hold(id, p)
	if no != "" {
		v.drawCart(v.price(c, nil), no, http.StatusConflict)
		return
	}
	for i, t := range times {
		items[i]["time"] = t
	}
	letGo := func() {
		for i := range times {
			v.unhold(fmt.Sprint(times[i]["page"]), id, i)
		}
	}
	res := v.command("store.checkout.start", id, map[string]any{"shop": v.side, "items": items, "place": p.place, "way": p.way, "news": c.news, "total": p.page.Total})
	if res.Common.Code >= 300 {
		letGo()
		if res.Common.Code >= 500 {
			trouble(v.c, errors.New(res.Common.Message))
			return
		}
		v.drawCart(v.price(c, nil), sentence(res.Common.Message), http.StatusConflict)
		return
	}
	o := v.written(id)
	if o == nil {
		trouble(v.c, errors.Join(v.failed, errors.New("an order just made could not be read")))
		return
	}
	v.keep(orderCookie, id, 24*time.Hour)
	s, err := v.pay(*o)
	if err != nil {
		log.With("order", id).Error(v.args.Context(), err, "Stripe made no payment page for an order")
		v.command("store.order.release", id, map[string]any{})
		letGo()
		v.to(v.home + "/cart?said=later")
		return
	}
	// Kept for the visitor who comes back; if it cannot be, Stripe's own
	// events still name the order
	if res := v.command("store.checkout.opened", id, map[string]any{"session": s.ID, "url": s.URL}); res.Common.Code >= 300 {
		log.With("order", id).Error(v.args.Context(), errors.New(res.Common.Message), "an order's payment page was not kept")
	}
	v.to(s.URL)
}

func newOrderID() string {
	b := make([]byte, 17)
	_, _ = rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:26]
}

// same is whether an open order is just this cart, so its page still does.
func (o *order) same(p priced, now time.Time) bool {
	until, err := time.Parse(time.RFC3339, o.ExpiresAt)
	// one collected is taxed where the shop is, whatever its buyer's place
	moved := o.Place != p.place && (p.posted || o.TaxHow == "rates" && o.way() != postage.PickupID)
	if err != nil || until.Before(now.Add(2*time.Minute)) || o.PayURL == "" || o.Total != p.page.Total || moved || o.way() != p.way || o.News != p.news || len(o.Lines) != len(p.items) {
		return false
	}
	for _, l := range o.Lines {
		i := slices.IndexFunc(p.items, func(x item) bool { return x.variant == l.Variant })
		if i < 0 || p.items[i].quantity != int(l.Quantity) || (l.Time != nil) != (p.items[i].at.rep != "") || l.Time != nil && !l.Time.is(p.items[i].at) {
			return false
		}
	}
	return true
}

func (o *order) way() string {
	if o.Way == nil {
		return ""
	}
	return o.Way.ID
}

// close ends the visitor's earlier unpaid order, putting back what it held,
// before a new one is made. It tells when it turns out to be finished.
func (v *visit) close(o *order) (finished bool) {
	if o.Session != "" {
		raw, _ := json.Marshal(map[string]any{"id": o.Session})
		if _, e := v.d.Call(v.args, connectors.Call{Contract: payments.ContractRef, Operation: "checkout.expire", Connection: o.Connection, Args: raw}); e != nil {
			// Unreachable, it runs out by itself and its goods come back then
			return e.Code == connectors.CodeConflict
		}
	}
	res := v.command("store.order.release", o.ID, map[string]any{})
	for i, l := range o.Lines {
		if l.Time != nil {
			v.unhold(l.Time.Page, o.ID, i)
		}
	}
	if res.Common.Code < 300 {
		ctx, cancel := context.WithTimeout(v.args.Context(), 5*time.Second)
		defer cancel()
		_ = v.d.Records.Projections.Settle(ctx, v.tenant, data.Projector)
	}
	return false
}

// written is a new order once the records show it. Any version of it will
// do: the command's own sequence is its batch's last event, which is a
// variant's, and waiting for the order to reach that waits in vain.
func (v *visit) written(id string) *order {
	if _, err := v.d.Records.Projections.WaitFor(v.args.Context(), v.tenant, data.Projector, entityOrder+"."+id, 1, 5*time.Second); err != nil {
		v.fail(err)
		return nil
	}
	return v.order(id)
}

// command sends a command as the store app, again when something it counts
// changed meanwhile: two buyers of the last one are told apart by which
// was first.
func (v *visit) command(typ, target string, args map[string]any) bus.Result {
	return v.sendAs(v.args, App, typ, target, args)
}

func (v *visit) sendAs(as features.ServiceArgs, app, typ, target string, args map[string]any) bus.Result {
	raw, _ := json.Marshal(args)
	var res bus.Result
	for try := range tries {
		res = v.d.Records.Bus.Execute(bus.Request{ServiceArgs: as, ID: fmt.Sprintf("shop-%s-%d-%d", target, try, features.NewTSID()), Type: typ, Target: target, Args: raw, App: app})
		if code := res.Common.ErrorCode; res.Common.Code < 300 || code != "record_changed" && code != "conflict" {
			return res
		}
		select {
		case <-v.args.Context().Done():
			return res
		case <-time.After(time.Duration(20*(try+1)+mathrand.IntN(60)) * time.Millisecond):
		}
	}
	// what changed is no use to a buyer, and they need only press again
	res.Common.Message = "a lot of people are buying at this moment: nothing was changed or charged, so try again"
	return res
}

// pay has Stripe make what an order is paid with: its form for the shop's
// own page, or without a publishable key a page of Stripe's.
func (v *visit) pay(o order) (payments.Session, error) {
	var s payments.Session
	in := payments.CheckoutArgs{Key: "store-" + o.ID, Mode: "payment", ClientReference: "store:" + o.ID, Metadata: map[string]string{"storeOrder": o.ID, "shop": v.side},
		SuccessURL: v.home + "/o/" + o.ID, CancelURL: v.home + "/cart?said=back", AutomaticTax: o.TaxHow == "stripe", ExpiresAt: o.ExpiresAt,
		Embed: !v.elsewhere()}
	for _, l := range o.Lines {
		each, err := cents(l.Price)
		if err != nil {
			return s, err
		}
		line := payments.Line{Name: l.Title, Description: l.described(v.zoned()), UnitAmount: each, Currency: o.Currency, Quantity: int64(l.Quantity), TaxCode: l.TaxCode}
		if l.Image != "" && strings.HasPrefix(v.home, "https://") {
			line.Images = []string{v.image(product{ID: l.Product}, l.Image, sideSmall)}
		}
		in.Lines = append(in.Lines, line)
	}
	if tax, err := cents(o.Tax); err != nil {
		return s, err
	} else if tax > 0 {
		in.Lines = append(in.Lines, payments.Line{Name: o.TaxName, UnitAmount: tax, Currency: o.Currency, Quantity: 1})
	}
	if o.Post {
		// one country and one way: those the total was worked out for
		country, _ := postage.Split(o.Place)
		cost, err := cents(o.Shipping)
		if err != nil {
			return s, err
		}
		if o.Way == nil || country == "" {
			return s, errors.New("an order that is posted has no place or no way")
		}
		in.ShippingAddress = &payments.ShippingAddress{Countries: []string{country}}
		in.ShippingOptions = []payments.ShippingOption{{Name: o.Way.Name, Amount: cost, Reference: o.Way.ID}}
		if o.TaxHow == "stripe" {
			in.ShippingOptions[0].TaxCode = postTaxCode
		}
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return s, err
	}
	args := v.args
	args.Meta = args.Meta.WithFeature("store-checkout")
	out, e := v.d.Call(args, connectors.Call{Contract: payments.ContractRef, Operation: "checkout.create", Connection: o.Connection, Args: raw})
	if e != nil {
		return s, e
	}
	if err := json.Unmarshal(out, &s); err != nil {
		return s, err
	}
	if v.sandboxed() && strings.HasPrefix(s.ID, "cs_live") {
		return s, errors.New("the sandbox's Stripe connection takes real money, so nothing is paid on it")
	}
	if s.ClientSecret != "" { // Stripe's form in the shop's own page
		s.URL = v.home + "/o/" + o.ID + "/pay"
		return s, nil
	}
	if !strings.HasPrefix(s.URL, "https://") {
		return s, errors.New("the payment page has no address")
	}
	return s, nil
}

func cents(amount string) (int64, error) {
	if amount == "" {
		return 0, nil
	}
	r, err := decimal.Parse(amount)
	if err != nil {
		return 0, err
	}
	if r = r.Mul(r, big.NewRat(100, 1)); !r.IsInt() || !r.Num().IsInt64() {
		return 0, fmt.Errorf("%s is no amount of money", amount)
	}
	return r.Num().Int64(), nil
}

// sentence is a refusal as a person reads it.
func sentence(s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return "That did not work. Try again."
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

func orderPage(v *visit) {
	o := v.order(v.c.Param("order"))
	if o == nil {
		v.missing("Order")
		return
	}
	page := storehtml.Order{Number: int(o.Number), State: o.Payment, Pay: o.PayURL, Currency: o.Currency, Subtotal: o.Subtotal, Shipping: o.Shipping, Discount: o.Discount, Tax: o.Tax, TaxName: o.TaxName, Total: o.Total, Back: o.Refunded, Email: masked(o.Email)}
	notes := map[string]product{}
	waits := false
	paid := o.Payment != "pending" && o.Payment != "processing" && o.Payment != "dropped"
	keys := v.keys(o)
	for i, l := range o.Lines {
		p, known := notes[l.Product]
		if !known && paid {
			if _, err := one(v.shop, entityProduct, l.Product, &p); err != nil {
				v.fail(err)
			}
			notes[l.Product] = p
		}
		line := storehtml.OrderLine{Title: l.Title, Options: l.Options, Quantity: int(l.Quantity), Total: l.Total, Note: p.Note, After: v.after(o, i, int(p.MadeIn))}
		if l.Kind == "service" && (o.Payment == "paid" || o.Payment == "partRefunded") {
			if v.service(o, i, &line) {
				waits = true
			}
		}
		if l.Kind == "digital" && (o.Payment == "paid" || o.Payment == "partRefunded") {
			var ready bool
			if line.Got, line.After, ready = v.got(o, i, p, keys); !ready {
				waits = true
			}
		}
		page.Lines = append(page.Lines, line)
	}
	if n, _ := strconv.Atoi(v.c.Query("look")); (o.Payment == "pending" || waits) && n >= 0 && n < maxLooks {
		page.Next = v.home + "/o/" + o.ID + "?look=" + strconv.Itoa(n+1)
	}
	if paid && o.way() == postage.PickupID && v.Postage.Pickup != nil {
		page.Collect = v.Postage.Pickup.Words
	}
	if paid {
		page.Parcels = o.parcels()
	}
	if a := o.ShipTo; paid && o.Post && a != nil {
		page.SentTo = strings.Join(slices.DeleteFunc([]string{a.Address.City, a.Address.State, countryName(a.Address.Country)}, func(s string) bool { return s == "" }), ", ")
	}
	if v.failed != nil {
		trouble(v.c, v.failed)
		return
	}
	// what is bought leaves the cart, in the browser that bought it
	if id, _ := v.c.Cookie(orderCookie); id == o.ID && (paid || o.Payment == "processing") {
		v.keepCart(cart{})
		v.keep(orderCookie, "", -time.Second)
	}
	if paid && o.Receipt != nil && v.d.Files != nil {
		page.Receipt = v.home + "/o/" + o.ID + "/receipt"
	}
	res := storehtml.OrderPage(v.dressed(), page)
	v.own("same-origin", "'self'") // its address is a secret, and it has a form
	v.c.String(http.StatusOK, res.HTML)
}

// orderReceipt gives an order's receipt to whoever has the order's address.
func orderReceipt(v *visit) {
	o := v.order(v.c.Param("order"))
	if v.failed != nil {
		trouble(v.c, v.failed)
		return
	}
	if o == nil || o.Receipt == nil || v.d.Files == nil {
		v.missing("Receipt")
		return
	}
	rc, _, ok, err := v.d.Files(v.c.Request.Context(), v.tenant, o.Receipt.ID)
	if err != nil {
		trouble(v.c, err)
		return
	}
	if !ok {
		v.missing("Receipt")
		return
	}
	defer rc.Close()
	v.own("no-referrer", "'none'")
	v.c.Header("X-Content-Type-Options", "nosniff")
	v.c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	v.c.Header("Content-Type", "application/pdf") // the page headers above said HTML
	v.c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="receipt-%d.pdf"`, int(o.Number)))
	v.c.DataFromReader(http.StatusOK, -1, "application/pdf", rc, nil)
}

// after is what happens next with a line that is not downloaded.
func (v *visit) after(o *order, i, days int) string {
	l := o.Lines[i]
	if l.Kind == "service" {
		switch {
		case int(l.Back) >= int(l.Quantity):
			return "Its money was given back."
		case l.Time != nil || len(l.Asks) > 0: // its own part of the page says it
			return ""
		}
		return "The shop writes to you to arrange it."
	}
	collect := o.way() == postage.PickupID
	sent := 0
	for _, p := range o.Sent {
		if len(p.Lines) == 0 {
			sent = int(l.Quantity)
		}
		for _, x := range p.Lines {
			if int(x.Line) == i+1 {
				sent += int(x.Quantity)
			}
		}
	}
	done := "It is on its way."
	if collect {
		done = "It is ready for you to collect."
	}
	switch {
	case int(l.Back) >= int(l.Quantity):
		return "Its money was given back."
	case sent > 0 && sent+int(l.Back) < int(l.Quantity) && collect:
		return fmt.Sprintf("%d of them are ready to collect, the rest later.", sent)
	case sent > 0 && sent+int(l.Back) < int(l.Quantity):
		return fmt.Sprintf("%d of them are on their way, the rest follow.", sent)
	case sent > 0:
		return done
	case days > 0 && collect:
		return fmt.Sprintf("It is made for you now, which takes up to %d days. The shop writes to you when you can collect it.", days)
	case days > 0:
		return fmt.Sprintf("It is made for you now, which takes up to %d days, then posted.", days)
	case collect:
		return "The shop writes to you when you can collect it."
	}
	return "It is posted to you."
}

// parcels are what was sent, as the buyer follows it.
func (o *order) parcels() []storehtml.Parcel {
	var out []storehtml.Parcel
	for _, p := range o.Sent {
		if p.Tracking == "" && p.Carrier == "" {
			continue
		}
		x := storehtml.Parcel{Carrier: p.Carrier, Tracking: p.Tracking}
		if strings.HasPrefix(p.URL, "https://") {
			x.Href = p.URL
		}
		if at, err := time.Parse(time.RFC3339, p.At); err == nil {
			x.Day = at.Format("January 2")
		}
		out = append(out, x)
	}
	return out
}

// masked is an email address its owner recognizes and nobody else learns.
func masked(email string) string {
	name, at, ok := strings.Cut(email, "@")
	if !ok || name == "" {
		return ""
	}
	first := []rune(name)[:1]
	return string(first) + "…@" + at
}
