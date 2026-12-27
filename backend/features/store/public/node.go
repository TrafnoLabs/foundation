package storepublic

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/decimal"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gtmlanding "github.com/SgtFlame/foundation/backend/features/gtm/landing"
	"github.com/SgtFlame/foundation/backend/features/store/etsy"
	"github.com/SgtFlame/foundation/backend/features/store/listing"
	"github.com/SgtFlame/foundation/backend/features/store/postage"
	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
	"github.com/SgtFlame/foundation/backend/features/text/storehtml"
)

// Node types.
const (
	RenderID  = "store.render"
	AddressID = "store.address"

	PostageID      = "store.postage"
	CheckPostageID = "store.checkPostage"
	CountryID      = "store.countryName"
)

// keyPattern is what a sandbox's address ends in.
var keyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{20,64}$`)

// Contribute registers the shop's nodes. deps is read when one runs.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	etsy.Contribute(reg, func() etsy.Deps { return deps().Bring })
	listing.Contribute(reg, func() listing.Deps { return deps().Listing })
	in := func(id, name, typ, about string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: typ, Optional: true, Description: about}
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: RenderID, Source: "store", Order: 980}, Title: "Render shop page", Category: "Store",
		Description: "Draws a page of the tenant's shop as visitors see it at /s/<tenant>/<shop> (forge 74a-2), for the shop's own people: page home (its sections and theme, as saved and not yet published, or those given), product (id, a draft too), collection (id) or a policy (id returns, shipping or privacy). Sections are a landing page's, with products and collection for what is sold. What a page cannot hold is left out and named in problems. The preview asks search engines to leave it out, and its pictures are read as the person looking.",
		Example:     "Render shop page home before publishing the shop's front page, refusing while problems is not empty",
		Tags:        []string{"store", "shop", "page", "html", "render", "preview", "website"},
		Sample:      cognition.Values{"html": "<!DOCTYPE html>…", "problems": []any{}, "ok": true, "url": "https://axiom.example/s/1/owls"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				in("page", "Page", "string", "home (when left out), product, collection or policy"),
				in("id", "Of", "string", "The product's or collection's id, or returns, shipping or privacy"),
				in("sections", "Sections", "json", "For home: the sections to draw in place of the shop's saved ones"),
				in("shop", "Shop", "string", "main, the live shop, or sandbox; for a product its own when left out, else main"),
				in("theme", "Theme", "json", "The theme to draw in place of the shop's saved one: {background, surface, text, muted, accent, buttonText (#rrggbb), font, width, radius}"),
			},
			Out: []cognition.Pin{
				cognition.DataPin("html", "HTML", "string", "The whole page's HTML, or empty when there is no such page"),
				cognition.DataPin("problems", "Problems", "json", "What was left out: [{path, message}], path like sections[2].href"),
				cognition.DataPin("ok", "OK", "bool", "Whether there is such a page and nothing was left out"),
				cognition.DataPin("url", "Address", "string", "The page's public address"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			page, _ := in["page"].(string)
			id, _ := in["id"].(string)
			side, _ := in["shop"].(string)
			res, url, err := render(x, deps(), strings.TrimSpace(page), strings.TrimSpace(id), strings.TrimSpace(side), in["sections"], in["theme"])
			if err != nil {
				return nil, "", err
			}
			var probs any
			if err := again(res.Problems, &probs); err != nil {
				return nil, "", err
			}
			return cognition.Values{"html": res.HTML, "problems": probs, "ok": res.HTML != "" && len(res.Problems) == 0, "url": url}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: AddressID, Source: "store", Order: 981}, Title: "Shop address", Category: "Store",
		Description: "The public address of the tenant's shop, or of a page in it, from its address's last part (forge 74a-2): https://…/s/<tenant>/<shop>. Empty where the deployment has no public address.",
		Example:     "Shop address of the shop's slug, to show beside the button that opens it",
		Tags:        []string{"store", "shop", "address", "link", "url"},
		Sample:      cognition.Values{"url": "https://axiom.example/s/1/owls"},
		Pins: cognition.Pins{
			In: []cognition.Pin{in("shop", "Shop", "string", "The shop's address's last part, or for its sandbox that, ~ and the sandbox's key"), in("product", "Product", "string", "A product's address's last part, for its page"), in("collection", "Collection", "string", "A collection's address's last part, for its page")},
			Out: []cognition.Pin{
				cognition.DataPin("url", "Address", "string", "The public address"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			slug, _ := in["shop"].(string)
			base := deps().base(x.Context(), x.Principal.TenantID)
			name, key, sandbox := strings.Cut(slug, "~")
			if base == "" || !gtmlanding.ValidSlug(name) || sandbox && !keyPattern.MatchString(key) {
				return cognition.Values{"url": ""}, "", nil
			}
			s := &shop{home: URL(base, x.Principal.TenantID, slug)}
			for _, k := range []string{"product", "collection"} {
				if v, _ := in[k].(string); gtmlanding.ValidSlug(v) {
					return cognition.Values{"url": s.at(k[:1], v)}, "", nil
				}
			}
			return cognition.Values{"url": s.home}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PostageID, Source: "store", Order: 982}, Title: "Work out postage", Category: "Store",
		Description: "Works out how an order can reach its buyer and what each way costs (forge 74c-2), from the shop's zones: the ways of the zone the place is in, by the order's weight, free from an amount of what is posted, and collecting it when the shop allows that. The shop's own pages ask the same, so what a buyer is shown is what they pay.",
		Example:     "Work out postage of an order's place, weight and goods before it is made, refusing while chosen is empty",
		Tags:        []string{"store", "shop", "postage", "shipping", "delivery", "weight", "zone"},
		Sample:      cognition.Values{"ways": []any{map[string]any{"id": "standard", "name": "Standard", "price": "5.00"}}, "wrong": "", "chosen": map[string]any{"id": "standard", "name": "Standard", "price": "5.00"}, "places": []any{map[string]any{"value": "TX", "label": "Texas"}}},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				in("postage", "Postage", "json", "The shop's zones and pickup, as storeShop's postage holds them"),
				in("countries", "Sells to", "json", "The countries the shop sells to, for a zone of everywhere else; the United States when empty"),
				in("place", "Place", "string", "Where it goes: a state's two letters such as TX, or in- and a country's such as in-GB"),
				in("grams", "Weight", "number", "What the order weighs, in grams"),
				in("goods", "Goods", "string", "What the goods to post cost, without services and downloads, such as 48.00"),
				in("way", "Way", "string", "The id of the way the buyer chose; the first way of posting when empty"),
			},
			Out: []cognition.Pin{
				cognition.DataPin("ways", "Ways", "json", "How it can go: [{id, name, price}], pickup last"),
				cognition.DataPin("chosen", "Chosen", "json", "The way chosen, {id, name, price}, or null when there is no such way"),
				cognition.DataPin("wrong", "Wrong", "string", "Why it cannot be posted there, or empty"),
				cognition.DataPin("places", "Places", "json", "Where the shop posts to: [{value, label}]"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var p postage.Postage
			var sells []string
			if err := errors.Join(again(in["postage"], &p), again(in["countries"], &sells)); err != nil {
				return nil, "", err
			}
			if len(sells) == 0 {
				sells = []string{"US"}
			}
			place, _ := in["place"].(string)
			way, _ := in["way"].(string)
			amount, _ := in["goods"].(string)
			goods, err := decimal.Parse(amount)
			if err != nil {
				goods = nil
			}
			var grams float64
			if err := again(in["grams"], &grams); err != nil {
				return nil, "", err
			}
			offers, wrong := p.Offers(strings.TrimSpace(place), sells, grams, goods)
			chosen := p.Choose(offers, way)
			places := []map[string]string{}
			for _, x := range p.Places(sells) {
				places = append(places, map[string]string{"value": x, "label": postage.Named(x)})
			}
			out := cognition.Values{"wrong": wrong}
			for k, v := range map[string]any{"ways": offers, "chosen": chosen, "places": places} {
				var plain any
				if err := again(v, &plain); err != nil {
					return nil, "", err
				}
				out[k] = plain
			}
			return out, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CountryID, Source: "store", Order: 984}, Title: "Country name", Category: "Store",
		Description: "The name of a country from its two letters (forge 74c-2), for an address people read: CA alone could be California as well as Canada. The letters themselves when no country a shop posts to has them.",
		Example:     "Country name of the country in a buyer's address, to print on the label",
		Tags:        []string{"store", "shop", "country", "address", "name"},
		Sample:      cognition.Values{"name": "Canada"},
		Pins: cognition.Pins{
			In:  []cognition.Pin{in("code", "Code", "string", "Two letters, such as CA")},
			Out: []cognition.Pin{cognition.DataPin("name", "Name", "string", "The country's name, such as Canada")},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			code, _ := in["code"].(string)
			return cognition.Values{"name": countryName(code)}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CheckPostageID, Source: "store", Order: 983}, Title: "Check postage", Category: "Store",
		Description: "Puts a shop's posting zones in order and says what is wrong with them (forge 74c-2): zones {name, to: countries such as GB, states such as US-TX, or * for everywhere else it sells to, ways: [{name, price or steps: [{upTo: grams, price}], free: goods from which it costs nothing}]} and pickup {on, words, state}. No place may be in two zones.",
		Example:     "Check postage of what somebody typed before it is kept, refusing while problem is not empty",
		Tags:        []string{"store", "shop", "postage", "shipping", "zone", "check"},
		Sample:      cognition.Values{"postage": map[string]any{"zones": []any{}}, "problem": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{in("postage", "Postage", "json", "{zones, pickup}")},
			Out: []cognition.Pin{
				cognition.DataPin("postage", "Postage", "json", "The same, put in order: letters large, weights rising, an id for each way"),
				cognition.DataPin("problem", "Problem", "string", "What is wrong with it, or empty"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var p postage.Postage
			if err := again(in["postage"], &p); err != nil {
				return cognition.Values{"postage": nil, "problem": "postage is {zones: [{name, to, ways}], pickup: {on, words, state}}"}, "", nil
			}
			made, wrong := postage.Check(p)
			var plain any
			if err := again(made, &plain); err != nil {
				return nil, "", err
			}
			return cognition.Values{"postage": plain, "problem": wrong}, "", nil
		},
	})
}

// countryName is a country as people write it, or the letters given when no
// country a shop posts to has them.
func countryName(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if name := postage.Country(code); name != "" {
		return name
	}
	return code
}

// again is v as JSON gives it back.
func again(v, to any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, to)
}

func render(x *cognition.Exec, d Deps, page, id, side string, sections, theme any) (landinghtml.Result, string, error) {
	none := func(msg string) (landinghtml.Result, string, error) {
		return landinghtml.Result{Problems: []landinghtml.Problem{{Path: "page", Message: msg}}}, "", nil
	}
	if d.Records.Projections == nil {
		return none("the shop cannot be read here")
	}
	ctx, tenant := x.Context(), x.Principal.TenantID
	base := d.base(ctx, tenant)
	args := features.ServiceArgs{Ctx: ctx, Principal: x.Principal}
	if side == "" && page == "product" {
		var p product
		if _, err := one(&shop{d: d.Records, args: args}, entityProduct, id, &p); err != nil {
			return landinghtml.Result{}, "", err
		}
		side = p.Shop
	}
	if side != Sandbox {
		side = Main
	}
	s, err := open(args, d.Records, base, side, true)
	if err != nil {
		return landinghtml.Result{}, "", err
	}
	if s == nil {
		return none("there is no shop yet")
	}
	design := Design{Sections: s.Home, Theme: s.Theme}
	if sections != nil {
		design.Sections = nil
		if err := again(sections, &design.Sections); err != nil {
			return none("sections is a list of sections, each with a type")
		}
	}
	if theme != nil {
		design.Theme = landinghtml.Theme{}
		if err := again(theme, &design.Theme); err != nil {
			return none("theme is an object of colours, a font, a width and a radius")
		}
	}
	site := s.site(design.Theme)
	var res landinghtml.Result
	url := s.home
	switch page {
	case "", "home":
		if len(design.Sections) == 0 {
			design.Sections = s.plain()
		}
		site.FormBase = gtmlanding.FormBase(base)
		if ids := gtmlanding.InvitesOf(design.Sections); d.Joins != nil && len(ids) > 0 {
			site.Joins = d.Joins(ctx, tenant, ids)
		}
		if ids := landinghtml.Assets(design.Sections); d.Assets != nil && len(ids) > 0 {
			site.Assets = gtmlanding.PreviewURLs(d.Assets(ctx, tenant, ids))
		}
		res = storehtml.Home(site, landinghtml.Plain(s.Intro, 300), design.Sections)
	case "product":
		var p product
		ok, err := one(s, entityProduct, id, &p)
		if err != nil {
			return landinghtml.Result{}, "", err
		}
		if !ok {
			return none("there is no such product")
		}
		v := s.page(p)
		url, res = v.URL, storehtml.Page(site, v)
	case "collection":
		var c collection
		ok, err := one(s, entityCollection, id, &c)
		if err != nil {
			return landinghtml.Result{}, "", err
		}
		if !ok {
			return none("there is no such collection")
		}
		l := s.list(&c, 1)
		url, res = l.URL, storehtml.Listing(site, l)
	case "policy":
		for _, p := range s.policies() {
			if p.id == id {
				url = s.at("policies", id)
				res = storehtml.Policy(site, p.title, p.text, url)
			}
		}
		if res.HTML == "" {
			return none("the shop has no such policy")
		}
	default:
		return none(fmt.Sprintf("%q is not a page: use home, product, collection or policy", page))
	}
	return res, url, s.failed
}
