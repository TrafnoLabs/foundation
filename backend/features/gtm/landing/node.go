// Package gtmlanding serves the Go to market app's landing pages (forge
// 62f-1): a published page's design drawn by landinghtml at
// /p/<tenant>/<slug> on the public surface, read as the gtm app, and the
// Render landing page node the publish command, the designer's preview and
// tools use.
package gtmlanding

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
)

// RenderID is the Render landing page node's type.
const RenderID = "gtm.landingRender"

// Path is where landing pages are served: /p/<tenant>/<slug>.
const Path = "/p/"

// FormPath is where the forms' public links live (forms' LinkPath).
const FormPath = "/f/"

// Base gives a tenant's public address.
type Base func(ctx context.Context, tenant uint64) string

var slugRE = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,58}[a-z0-9])?$`)

// ValidSlug says whether s may be a landing page's address.
func ValidSlug(s string) bool { return slugRE.MatchString(s) }

// URL is a slug's public address under base.
func URL(base string, tenant uint64, slug string) string {
	return fmt.Sprintf("%s%s%d/%s", strings.TrimRight(base, "/"), Path, tenant, slug)
}

// FormBase is the address forms' links start with under base.
func FormBase(base string) string {
	if strings.TrimSpace(base) == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + FormPath
}

// Joins gives the join links of the open invites a page's join sections
// name, by invite id (forge 68u-1).
type Joins func(ctx context.Context, tenant uint64, ids []string) map[string]string

// GoodsFunc gives what the tenant's shop sells to products and collection
// sections, or nil while it has no open shop (forge 74a-2).
type GoodsFunc func(ctx context.Context, tenant uint64) func(landinghtml.Section) (landinghtml.Shelf, bool)

// of asks for the shop only when a section shows it.
func (g GoodsFunc) of(ctx context.Context, tenant uint64, secs []landinghtml.Section) func(landinghtml.Section) (landinghtml.Shelf, bool) {
	if g == nil || !slices.ContainsFunc(secs, landinghtml.Section.OfShop) {
		return nil
	}
	return g(ctx, tenant)
}

// InvitesOf are the invites a page's join sections name.
func InvitesOf(secs []landinghtml.Section) []string {
	var ids []string
	for _, s := range secs {
		if s.Type == landinghtml.Join && strings.TrimSpace(s.Invite) != "" {
			ids = append(ids, strings.TrimSpace(s.Invite))
		}
	}
	return ids
}

// Contribute registers the Render landing page node, without join links
// or uploaded images.
func Contribute(reg *extensions.Registry, base Base) { ContributeLinks(reg, base, Links{}) }

// ContributeJoins registers the Render landing page node, whose join
// sections link through joins (forge 68u-1).
func ContributeJoins(reg *extensions.Registry, base Base, joins Joins) {
	ContributeLinks(reg, base, Links{Joins: joins})
}

// Links are what the Render landing page node resolves a design's
// references through: join sections' invites (forge 68u-1) and uploaded
// images (forge 62f-5), drawn from the records' file route as in a
// designer's preview; nil resolves none, so each is a problem.
type Links struct {
	Joins  Joins
	Assets AssetsFunc
	Goods  GoodsFunc // forge 74a-2
}

// ContributeLinks registers the Render landing page node with links.
func ContributeLinks(reg *extensions.Registry, base Base, links Links) {
	joins := links.Joins
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: RenderID, Source: "gtm", Order: 971}, Title: "Render landing page", Category: "Go to market",
		Description: "Draws a landing page design (forge 62f-1) as the whole HTML page visitors see at /p/<tenant>/<slug>: sections in order with the theme, responsive, no scripts of its own. Section types: hero {title, text, image, alt, label, href, label2, href2, align}, benefits {title, text, items: [{title, text, image}]}, pricing {title, text, items: [{title, price, period, text (a feature a line), label, href, highlight}]}, testimonials {title, items: [{text, title (the person), role, image}]}, faq {title, items: [{title (question), text (answer)}]}, form {title, text, href: an Axiom form's public link}, cta {title, text, label, href, align}, join {title, text, label, invite: an open invite of one of the tenant's Nexus spaces, align} (a button to the invite's join link on the guest host; joiners become CRM contacts with a touch, forge 68u-1), products {title, text, products: [product ids of the tenant's shop, in order; its first ones when left out], count (4)}, collection {title, text, collection: a shop collection's id, count} (what the tenant's open shop sells, each a link to its page, forge 74a-2), text {title, text}, image {image, alt, text}, footer {text}; text is a small Markdown (# and ## headings, - lists, **bold**, *italic*, [label](address)); links are https://, mailto: or #<section id>, images https:// or an uploaded image as asset:<gtmAsset id> (forge 62f-5). Anything else is left out and named in problems. Also gives url, the page's public address when slug is given.",
		Example:     "Render landing page of the page's sections before publishing it, refusing while problems is not empty",
		Tags:        []string{"gtm", "landing", "page", "html", "render", "website"},
		Sample:      cognition.Values{"html": "<!DOCTYPE html>…", "text": "Close your books in an hour", "links": 3, "forms": []any{}, "problems": []any{}, "ok": true, "url": "https://axiom.example/p/1/launch"},
		Config:      json.RawMessage(`{"type":"object","properties":{"preview":{"type":"boolean","title":"Preview","description":"Ask search engines to leave it out (a designer's preview)"}}}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "sections", Name: "Sections", Type: "json", Optional: true, Description: "The sections in order: [{type, …}]"},
				{ID: "theme", Name: "Theme", Type: "json", Optional: true, Description: "{background, surface, text, muted, accent, buttonText (#rrggbb), font, width (720-1280), radius}; the default fills what is left out"},
				{ID: "title", Name: "Title", Type: "string", Optional: true, Description: "The page's title, in the browser tab and search results"},
				{ID: "description", Name: "Description", Type: "string", Optional: true, Description: "The text search results show"},
				{ID: "slug", Name: "Slug", Type: "string", Optional: true, Description: "The page's address after /p/<tenant>/, for url"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("html", "HTML", "string", "The whole page's HTML"),
				cognition.DataPin("text", "Text", "string", "The page's words"),
				cognition.DataPin("links", "Links", "number", "How many links it holds"),
				cognition.DataPin("forms", "Forms", "json", "The form links it shows"),
				cognition.DataPin("problems", "Problems", "json", "What was left out: [{path, message}], path like sections[2].href"),
				cognition.DataPin("ok", "OK", "bool", "Whether nothing was left out"),
				cognition.DataPin("url", "Address", "string", "The page's public address, or empty without a valid slug or public address"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct {
				Preview bool `json:"preview"`
			}
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			p := landinghtml.Page{}
			if err := decode(in["sections"], &p.Sections); err != nil {
				return nil, "", err
			}
			if err := decode(in["theme"], &p.Theme); err != nil {
				return nil, "", err
			}
			p.Title, _ = in["title"].(string)
			p.Description, _ = in["description"].(string)
			slug, _ := in["slug"].(string)
			b := ""
			if base != nil {
				b = strings.TrimSpace(base(x.Context(), x.Principal.TenantID))
			}
			o := landinghtml.Options{FormBase: FormBase(b), NoIndex: c.Preview}
			if ids := InvitesOf(p.Sections); joins != nil && len(ids) > 0 {
				o.Joins = joins(x.Context(), x.Principal.TenantID, ids)
			}
			if ids := landinghtml.Assets(p.Sections); links.Assets != nil && len(ids) > 0 {
				o.Assets = PreviewURLs(links.Assets(x.Context(), x.Principal.TenantID, ids))
			}
			o.Goods = links.Goods.of(x.Context(), x.Principal.TenantID, p.Sections)
			res := landinghtml.Render(p, o)
			url := ""
			if b != "" && ValidSlug(slug) {
				url = URL(b, x.Principal.TenantID, slug)
			}
			probs, err := plain(res.Problems)
			if err != nil {
				return nil, "", err
			}
			forms, _ := plain(res.Forms)
			return cognition.Values{"html": res.HTML, "text": res.Text, "links": res.Links, "forms": forms, "problems": probs, "ok": len(res.Problems) == 0, "url": url}, "", nil
		},
	})
}

func decode(val any, v any) error {
	if val == nil {
		return nil
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func plain(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	err = json.Unmarshal(raw, &out)
	return out, err
}
