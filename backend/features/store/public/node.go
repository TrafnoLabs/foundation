package storepublic

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gtmlanding "github.com/SgtFlame/foundation/backend/features/gtm/landing"
	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
	"github.com/SgtFlame/foundation/backend/features/text/storehtml"
)

// Node types.
const (
	RenderID  = "store.render"
	AddressID = "store.address"
)

// Contribute registers the shop's nodes. deps is read when one runs.
func Contribute(reg *extensions.Registry, deps func() Deps) {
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
			res, url, err := render(x, deps(), strings.TrimSpace(page), strings.TrimSpace(id), in["sections"], in["theme"])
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
			In: []cognition.Pin{in("shop", "Shop", "string", "The shop's address's last part"), in("product", "Product", "string", "A product's address's last part, for its page"), in("collection", "Collection", "string", "A collection's address's last part, for its page")},
			Out: []cognition.Pin{
				cognition.DataPin("url", "Address", "string", "The public address"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			slug, _ := in["shop"].(string)
			base := deps().base(x.Context(), x.Principal.TenantID)
			if base == "" || !gtmlanding.ValidSlug(slug) {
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
}

// again is v as JSON gives it back.
func again(v, to any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, to)
}

func render(x *cognition.Exec, d Deps, page, id string, sections, theme any) (landinghtml.Result, string, error) {
	none := func(msg string) (landinghtml.Result, string, error) {
		return landinghtml.Result{Problems: []landinghtml.Problem{{Path: "page", Message: msg}}}, "", nil
	}
	if d.Records.Projections == nil {
		return none("the shop cannot be read here")
	}
	ctx, tenant := x.Context(), x.Principal.TenantID
	base := d.base(ctx, tenant)
	s, err := open(features.ServiceArgs{Ctx: ctx, Principal: x.Principal}, d.Records, base, true)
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
