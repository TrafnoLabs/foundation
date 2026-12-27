// Package storepublic serves a tenant's shop to anybody (forge 74a-2):
// /s/<tenant>/<shop> and what is under it, read as the store app and drawn by
// storehtml, and the Render shop page node its own people look at a draft
// with. The app itself reads drafts, so everything a visitor is given here
// goes through visible.
package storepublic

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	gtmlanding "github.com/SgtFlame/foundation/backend/features/gtm/landing"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/store/postage"
	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
	"github.com/SgtFlame/foundation/backend/features/text/storehtml"
)

// App is the app whose principal reads the shop for visitors.
const App = "store"

// Path is where shops are served: /s/<tenant>/<shop>.
const Path = "/s/"

// Main is the id of the one shop a tenant has, and what its live side is
// called; Sandbox is the other side of it (forge 74g-2), where products are
// made and orders tried on Stripe's sandbox. A product, an order and an
// address belong to one of them.
const (
	Main    = "main"
	Sandbox = "sandbox"
)

// carriedPrefix begins the id of what Go Live made of a sandbox's product.
const carriedPrefix = "live-"

// Entities.
const (
	entityShop       = "storeShop"
	entityProduct    = "storeProduct"
	entityVariant    = "storeVariant"
	entityCollection = "storeCollection"
	entityAddress    = "storeAddress"
)

// perPage is how many products a list shows at once, and maxPages how many
// pages of them there are.
const (
	perPage  = 24
	maxPages = 40
	maxNav   = 8 // collections named in the header
)

// Design is the front page's sections and the shop's theme.
type Design struct {
	Sections []landinghtml.Section `json:"sections"`
	Theme    landinghtml.Theme     `json:"theme"`
}

type shopRecord struct {
	Name      string                `json:"name"`
	Slug      string                `json:"slug"`
	Intro     string                `json:"intro"`
	Email     string                `json:"email"`
	Returns   string                `json:"returns"`
	Shipping  string                `json:"shipping"`
	Privacy   string                `json:"privacy"`
	Countries []string              `json:"countries"`
	Open      bool                  `json:"open"`
	Home      []landinghtml.Section `json:"home"`
	Theme     landinghtml.Theme     `json:"theme"`
	Published *Design               `json:"published"`
	Tax       string                `json:"tax"` // none, rates or stripe
	TaxRates  []taxRate             `json:"taxRates"`
	Postage   postage.Postage       `json:"postage"`
	News      string                `json:"news"` // the words beside a box a buyer may tick

	// the sandbox's own: what it is paid on, and the end of its address
	SandboxStripe string `json:"sandboxConnection"`
	SandboxKey    string `json:"sandboxKey"`
}

// taxRate is a state the shop charges sales tax in, and the Billing tax
// rate it charges there.
type taxRate struct {
	Place, Rate string
	Postage     bool // whether postage is taxed there too
}

type product struct {
	ID          string            `json:"_id"`
	Shop        string            `json:"shop"`   // main or sandbox
	Source      string            `json:"source"` // for one carried to the live shop: whose it was
	Title       string            `json:"title"`
	Slug        string            `json:"slug"`
	Description string            `json:"description"`
	Kind        string            `json:"kind"`
	Status      string            `json:"status"`
	Images      []fileRef         `json:"images"`
	Alts        map[string]string `json:"alts"`
	Options     []string          `json:"options"`
	From        string            `json:"from"`
	To          string            `json:"to"`
	MadeIn      float64           `json:"madeIn"`
	ServiceHow  string            `json:"serviceHow"`
	Length      float64           `json:"length"`
	BookingPage string            `json:"bookingPage"`
	Deposit     float64           `json:"deposit"` // percent paid at once; 0 for all of it
	Notice      *float64          `json:"notice"`  // hours; 24 when never said
	Note        string            `json:"note"`    // for after buying
	Snippet     string            `json:"snippet"`
	NoTax       bool              `json:"noTax"`
}

// visible is whether a visitor may see it.
func (p product) visible() bool { return p.Status == "active" || p.Status == "soldOut" }

// timed is whether a buyer picks a time for it before they pay.
func (p product) timed() bool { return p.Kind == "service" && p.ServiceHow == "book" }

// part is the percent of its price paid at once, or 0 when all of it is.
func (p product) part() int {
	if d := int(p.Deposit); p.Kind == "service" && d > 0 && d < 100 {
		return d
	}
	return 0
}

func (p product) notice() int {
	if p.Notice == nil {
		return 24
	}
	return int(*p.Notice)
}

type fileRef = records.FileRef

type variant struct {
	ID      string   `json:"_id"`
	Product string   `json:"product"`
	Option1 string   `json:"option1"`
	Option2 string   `json:"option2"`
	Price   string   `json:"price"`
	Was     string   `json:"was"`
	SKU     string   `json:"sku"`
	Weight  float64  `json:"weight"` // packed, in grams
	Stock   *float64 `json:"stock"`  // nil when it is not counted
	Active  bool     `json:"active"`
	Keyed   bool     `json:"keyed"`
}

func (x variant) options() string {
	if x.Option2 != "" {
		return x.Option1 + ", " + x.Option2
	}
	return x.Option1
}

type collection struct {
	ID          string `json:"_id"`
	Title       string `json:"title"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
}

type address struct {
	Of string `json:"of"`
}

// shop is one tenant's shop, read for one page.
type shop struct {
	shopRecord
	d        data.Deps
	args     features.ServiceArgs
	side     string // Main or Sandbox
	home     string // its address
	currency string
	zone     string // the business's, an IANA name
	stripe   bool   // whether Billing can take cards
	preview  bool   // drawn for its own people: drafts, their file route
	failed   error
}

// asVisitor is how a shop is read for anybody.
func asVisitor(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, App)}
}

// open reads a side of the tenant's shop, or nil when it has none.
func open(args features.ServiceArgs, d data.Deps, base, side string, preview bool) (*shop, error) {
	if _, there, err := d.Projections.Get(args.Context(), args.Principal.TenantID, entities.PublishedProjector, entities.TargetType+"."+entityShop); err != nil || !there {
		return nil, err // without the app a tenant has no shop
	}
	s := &shop{d: d, args: args, side: side, preview: preview, currency: "usd"}
	found, err := one(s, entityShop, Main, &s.shopRecord)
	if err != nil || !found {
		return nil, err
	}
	s.home = URL(base, args.Principal.TenantID, s.address())
	var b struct {
		Currency string `json:"currency"`
		Zone     string `json:"zone"`
		Stripe   string `json:"stripeConnection"`
	}
	if ok, err := one(s, "billingSettings", "business", &b); err != nil {
		return nil, err
	} else if ok {
		s.stripe, s.zone = b.Stripe != "", b.Zone
		if b.Currency != "" {
			s.currency = b.Currency
		}
	}
	if s.sandboxed() {
		s.stripe = s.SandboxStripe != ""
	}
	return s, nil
}

func (s *shop) sandboxed() bool { return s.side == Sandbox }

// address is the last part of the shop's address. The sandbox's ends in a
// key nobody can guess: whoever is given it may look and try an order.
func (s *shop) address() string {
	if s.sandboxed() {
		return s.Slug + "~" + s.SandboxKey
	}
	return s.Slug
}

// sells is whether the shop has a cart: its money goes through Billing's
// Stripe connection, or the sandbox's own, and without one nothing is
// bought here.
func (s *shop) sells() bool { return s.stripe }

// sendsTo are the countries things are posted to.
func (s *shop) sendsTo() []string {
	if len(s.Postage.Zones) == 0 {
		return s.sellsTo()
	}
	var out []string
	for _, p := range s.Postage.Places(s.sellsTo()) {
		if c, _ := postage.Split(p); !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

// sellsTo are the countries the shop says it sells to.
func (s *shop) sellsTo() []string {
	if len(s.Countries) == 0 {
		return []string{"US"}
	}
	return s.Countries
}

// URL is a shop's address under base.
func URL(base string, tenant uint64, slug string) string {
	return fmt.Sprintf("%s%s%d/%s", strings.TrimRight(strings.TrimSpace(base), "/"), Path, tenant, slug)
}

func (s *shop) at(what, slug string) string { return s.home + "/" + what + "/" + url.PathEscape(slug) }

// fail keeps the first thing that went wrong, so that a page is never drawn
// with half of what it should hold.
func (s *shop) fail(err error) {
	if s.failed == nil {
		s.failed = err
	}
}

func quote(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}

func into(r data.Record, v any) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func one(s *shop, entity, id string, v any) (bool, error) {
	res, err := data.Find(s.args, s.d, data.Query{Entity: entity, Where: map[string]json.RawMessage{"_id": quote(id)}, Limit: 1})
	if err != nil || len(res.Records) == 0 {
		return false, err
	}
	return true, into(res.Records[0], v)
}

func many[T any](s *shop, q data.Query) []T {
	res, err := data.Find(s.args, s.d, q)
	if err != nil {
		s.fail(err)
		return nil
	}
	out := make([]T, 0, len(res.Records))
	for _, r := range res.Records {
		var v T
		if err := into(r, &v); err != nil {
			s.fail(err)
			return nil
		}
		out = append(out, v)
	}
	return out
}

// products are those a visitor may see, in the shop's order.
func (s *shop) products(limit int, more ...data.Filter) []product {
	place := "place" // the sandbox's own places, written so that they sort the same
	if s.side == Sandbox {
		place = "rank"
	}
	and := append([]data.Filter{{Field: "shop", Value: quote(s.side)}, {Field: "status", Op: "in", Value: quote([]string{"active", "soldOut"})}}, more...)
	return many[product](s, data.Query{Entity: entityProduct, Filter: &data.Filter{And: and}, Sort: []data.Sort{{Field: place}}, Limit: limit})
}

func inCollection(id string) data.Filter {
	return data.Filter{Field: "collections", Op: "contains", Value: quote(id)}
}

func (s *shop) collections(limit int) []collection {
	return many[collection](s, data.Query{Entity: entityCollection, Where: map[string]json.RawMessage{"shop": quote(Main)}, Sort: []data.Sort{{Field: "rank"}}, Limit: limit})
}

// bySlug is what is at an address now, by its own slug.
func bySlug[T any](s *shop, entity, slug string) *T {
	if !gtmlanding.ValidSlug(slug) {
		return nil
	}
	side := Main // collections are of both
	if entity == entityProduct {
		side = s.side
	}
	l := many[T](s, data.Query{Entity: entity, Where: map[string]json.RawMessage{"shop": quote(side), "slug": quote(slug)}, Limit: 1})
	if len(l) == 0 {
		return nil
	}
	return &l[0]
}

func (s *shop) addressID(what, slug string) string {
	if what == "p" {
		return s.side + "-p-" + slug
	}
	return Main + "-" + what + "-" + slug
}

// moved is what an address that is no longer used led to.
func moved[T any](s *shop, entity, what, slug string) *T {
	var a address
	if !gtmlanding.ValidSlug(slug) {
		return nil
	}
	ok, err := one(s, entityAddress, s.addressID(what, slug), &a)
	if err != nil {
		s.fail(err)
	}
	if !ok || a.Of == "" {
		return nil
	}
	var v T
	if ok, err = one(s, entity, a.Of, &v); err != nil {
		s.fail(err)
	}
	if !ok {
		return nil
	}
	return &v
}

// image is a picture's address: the shop's own route, or in a preview the
// records', which asks who is there.
func (s *shop) image(p product, file string, side int) string {
	if s.preview {
		return recordsfiles.URL(entityProduct, p.ID, "images", file)
	}
	u := s.home + "/i/" + url.PathEscape(p.ID) + "/" + url.PathEscape(file)
	if side == sideSmall {
		u += "?w=" + strconv.Itoa(sideSmall)
	}
	return u
}

func (s *shop) card(p product) landinghtml.Card {
	c := landinghtml.Card{Title: p.Title, Href: s.at("p", p.Slug), Price: storehtml.Money(p.From, s.currency)}
	if p.To != p.From && p.From != "" {
		c.Price = "From " + c.Price
	}
	if p.Status == "soldOut" {
		c.Mark = "Sold out"
	}
	if len(p.Images) > 0 {
		c.Image, c.Alt = s.image(p, p.Images[0].ID, sideSmall), p.Alts[p.Images[0].ID]
	}
	return c
}

func (s *shop) cards(ps []product) []landinghtml.Card {
	out := make([]landinghtml.Card, len(ps))
	gone := s.gone(ps)
	for i, p := range ps {
		if gone[p.ID] {
			p.Status = "soldOut"
		}
		out[i] = s.card(p)
	}
	return out
}

// gone are the products with none left of anything they come in.
func (s *shop) gone(ps []product) map[string]bool {
	if len(ps) == 0 {
		return nil
	}
	ids := make([]string, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
	}
	const most = 1000
	left, seen := map[string]bool{}, map[string]bool{}
	vs := many[variant](s, data.Query{Entity: entityVariant, Filter: &data.Filter{And: []data.Filter{{Field: "product", Op: "in", Value: quote(ids)}, {Field: "active", Value: quote(true)}}}, Limit: most})
	if len(vs) == most {
		return nil // too many to say of each
	}
	for _, v := range vs {
		seen[v.Product] = true
		if v.Stock == nil || *v.Stock > 0 {
			left[v.Product] = true
		}
	}
	maps.DeleteFunc(seen, func(id string, _ bool) bool { return left[id] })
	return seen
}

// goods is what a products or collection section shows.
func (s *shop) goods(sec landinghtml.Section) (landinghtml.Shelf, bool) {
	n := sec.Shown()
	shelf := landinghtml.Shelf{Href: s.home + "/all"}
	var ps []product
	switch {
	case sec.Type == landinghtml.Collection:
		var c collection
		ok, err := one(s, entityCollection, strings.TrimSpace(sec.Collection), &c)
		if err != nil {
			s.fail(err)
		}
		if !ok {
			return shelf, false
		}
		shelf.Title, shelf.Href = c.Title, s.at("c", c.Slug)
		ps = s.products(n+1, inCollection(c.ID))
	case len(sec.Products) > 0:
		ids := sec.Products[:min(len(sec.Products), landinghtml.MaxItems)]
		all := s.named(ids)
		shelf.Cards, shelf.Href = s.cards(all), ""
		return shelf, len(all) > 0
	default:
		ps = s.products(n + 1)
	}
	if len(ps) <= n {
		shelf.Href = ""
	} else {
		ps = ps[:n]
	}
	shelf.Cards = s.cards(ps)
	return shelf, true
}

// named are the products a section names, in its order. One front page
// serves both sides of the shop, so a product of one stands for the same
// product on the other.
func (s *shop) named(ids []string) []product {
	want := slices.Clone(ids)
	var place func(product) int
	var filter data.Filter
	if s.sandboxed() {
		for _, id := range ids {
			if from, ok := strings.CutPrefix(id, carriedPrefix); ok {
				want = append(want, from)
			}
		}
		place = func(p product) int {
			if i := slices.Index(ids, p.ID); i >= 0 {
				return i
			}
			return slices.Index(ids, carriedPrefix+p.ID)
		}
		filter = data.Filter{Field: "_id", Op: "in", Value: quote(want)}
	} else {
		place = func(p product) int {
			if i := slices.Index(ids, p.ID); i >= 0 || p.Source == "" {
				return i
			}
			return slices.Index(ids, p.Source)
		}
		filter = data.Filter{Or: []data.Filter{{Field: "_id", Op: "in", Value: quote(want)}, {Field: "source", Op: "in", Value: quote(want)}}}
	}
	all := s.products(2*len(ids), filter)
	slices.SortStableFunc(all, func(a, b product) int { return place(a) - place(b) })
	return slices.CompactFunc(all, func(a, b product) bool { return place(a) == place(b) })
}

// policies are those the shop has written.
func (s *shop) policies() []policy {
	return slices.DeleteFunc([]policy{{"returns", "Returns", s.Returns}, {"shipping", "Shipping", s.Shipping}, {"privacy", "Privacy", s.Privacy}},
		func(p policy) bool { return strings.TrimSpace(p.text) == "" })
}

type policy struct{ id, title, text string }

// site is what every page of the shop has.
func (s *shop) site(theme landinghtml.Theme) storehtml.Site {
	site := storehtml.Site{Name: s.Name, Home: s.home, Email: s.Email, Theme: theme, Sitemap: s.home + "/sitemap.xml", Sells: s.sells(), Preview: s.preview || s.sandboxed(), Sandbox: s.sandboxed(), Goods: s.goods,
		Nav: []storehtml.Link{{Title: "Everything", Href: s.home + "/all"}}}
	for _, c := range s.collections(maxNav) {
		site.Nav = append(site.Nav, storehtml.Link{Title: c.Title, Href: s.at("c", c.Slug)})
	}
	for _, p := range s.policies() {
		site.Policies = append(site.Policies, storehtml.Link{Title: p.title, Href: s.at("policies", p.id)})
	}
	return site
}

// design is the front page as published, or before that a plain one, so
// that a shop can open before anybody has designed it.
func (s *shop) design() Design {
	if s.Published != nil && len(s.Published.Sections) > 0 {
		return *s.Published
	}
	theme := landinghtml.Theme{}
	if s.Published != nil {
		theme = s.Published.Theme
	}
	return Design{Sections: s.plain(), Theme: theme}
}

func (s *shop) plain() []landinghtml.Section {
	return []landinghtml.Section{{Type: landinghtml.Hero, Title: s.Name, Text: s.Intro}, {Type: landinghtml.Products, Count: 12}}
}

// page is a product as its page shows it.
func (s *shop) page(p product) storehtml.Product {
	v := storehtml.Product{Title: p.Title, Text: p.Description, URL: s.at("p", p.Slug), Kind: p.Kind, Options: p.Options, Currency: s.currency, SoldOut: p.Status == "soldOut",
		MadeIn: int(p.MadeIn), Book: p.timed(), Minutes: int(p.Length), Part: p.part(), Notice: p.notice(), Countries: s.sendsTo()}
	for _, f := range p.Images {
		v.Pictures = append(v.Pictures, storehtml.Picture{Small: s.image(p, f.ID, sideSmall), Large: s.image(p, f.ID, sideLarge), Alt: p.Alts[f.ID]})
	}
	for _, x := range many[variant](s, data.Query{Entity: entityVariant, Where: map[string]json.RawMessage{"product": quote(p.ID), "active": quote(true)}, Sort: []data.Sort{{Field: "at"}}, Limit: 100}) {
		v.Choices = append(v.Choices, storehtml.Choice{ID: x.ID, Name: x.options(), Price: x.Price, Was: x.Was, SKU: x.SKU, Sold: x.Stock != nil && *x.Stock <= 0})
	}
	return v
}

// list is a page of everything, or of one collection.
func (s *shop) list(c *collection, page int) storehtml.List {
	l := storehtml.List{Title: "Everything", URL: s.home + "/all", Page: page}
	var more []data.Filter
	if c != nil {
		l.Title, l.Text, l.URL = c.Title, c.Description, s.at("c", c.Slug)
		more = []data.Filter{inCollection(c.ID)}
	}
	from := (page - 1) * perPage
	ps := s.products(from+perPage+1, more...)
	to := func(n int) string {
		if n == 1 {
			return l.URL
		}
		return l.URL + "?page=" + strconv.Itoa(n)
	}
	if len(ps) > from+perPage && page < maxPages {
		l.Next = to(page + 1)
	}
	if page > 1 {
		l.Prev = to(page - 1)
	}
	l.Cards, l.URL = s.cards(ps[min(from, len(ps)):min(from+perPage, len(ps))]), to(page)
	return l
}

// Goods gives a landing page's products and collection sections what the
// tenant's shop sells, or nil while it is not open.
func Goods(ctx context.Context, d data.Deps, tenant uint64, base string) func(landinghtml.Section) (landinghtml.Shelf, bool) {
	if d.Projections == nil {
		return nil
	}
	s, err := open(asVisitor(ctx, tenant), d, base, Main, false)
	if err != nil || s == nil || !s.Open {
		return nil
	}
	return s.goods
}
