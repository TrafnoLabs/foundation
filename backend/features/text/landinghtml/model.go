// Package landinghtml turns a landing page design, a list of sections with
// a theme, into a whole HTML page (forge 62f-1): responsive, without
// scripts of its own, every address checked and everything else escaped.
// It is pure, so the public page, the designer's preview and a model all
// draw the same JSON the same way.
package landinghtml

import (
	"slices"
	"strings"
)

// Section types.
const (
	Hero         = "hero"
	Benefits     = "benefits"
	Pricing      = "pricing"
	Testimonials = "testimonials"
	FAQ          = "faq"
	Form         = "form"
	CTA          = "cta"
	Text         = "text"
	Image        = "image"
	Footer       = "footer"
	// Join is a call to join a Nexus space by an open invite (forge 68u-1).
	Join = "join"
	// Products and Collection show what the tenant's shop sells (forge
	// 74a-2).
	Products   = "products"
	Collection = "collection"
)

// Types are the section types in the order a designer offers them.
var Types = []string{Hero, Benefits, Pricing, Testimonials, FAQ, Products, Collection, Form, CTA, Join, Text, Image, Footer}

// WithItems are the section types whose content is a list of items.
var WithItems = map[string]bool{Benefits: true, Pricing: true, Testimonials: true, FAQ: true}

// Limits.
const (
	MaxSections = 40
	MaxItems    = 24
	MaxText     = 20000
)

// Page is what a landing page holds.
type Page struct {
	Title       string    `json:"title"`       // the browser's title and the search result's
	Description string    `json:"description"` // the search result's text
	Sections    []Section `json:"sections"`
	Theme       Theme     `json:"theme"`
}

// Section is one section of a page. Which fields count depends on Type:
//
//   - hero: Title, Text, Image, Label and Href (the button), Label2 and
//     Href2 (a second, quieter button)
//   - benefits: Title, Text, Items (Title, Text, Image as an icon picture)
//   - pricing: Title, Text, Items (Title, Price, Period, Text as one
//     feature a line, Label, Href, Highlight)
//   - testimonials: Title, Items (Text the quote, Title the person, Role,
//     Image a photo)
//   - faq: Title, Items (Title the question, Text the answer)
//   - form: Title, Text, Href (an Axiom form's public link, shown in place)
//   - cta: Title, Text, Label, Href
//   - join: Title, Text, Label (the button, "Join" when empty), Invite (an
//     open invite of the tenant's Nexus spaces, whose join link the server
//     gives in Options.Joins; forge 68u-1)
//   - products: Title, Text, Products (the ids of the shop's products, in
//     order; the shop's own order when empty), Count (how many, 4 when
//     empty, at most 24)
//   - collection: Title (the collection's own when empty), Text, Collection
//     (the id of one of the shop's collections), Count
//   - text: Title, Text (a small Markdown: paragraphs, # and ## headings, -
//     lists, **bold**, *italic*, [label](address))
//   - image: Image, Alt, Text (a caption)
//   - footer: Text
//
// Text of every type but text is drawn as a small Markdown too. Align
// (left, center) applies to hero, text and cta; ID is the designer's and
// becomes the section's anchor.
type Section struct {
	ID     string `json:"id,omitempty"`
	Type   string `json:"type"`
	Title  string `json:"title,omitempty"`
	Text   string `json:"text,omitempty"`
	Image  string `json:"image,omitempty"`
	Alt    string `json:"alt,omitempty"`
	Label  string `json:"label,omitempty"`
	Href   string `json:"href,omitempty"`
	Label2 string `json:"label2,omitempty"`
	Href2  string `json:"href2,omitempty"`
	Align  string `json:"align,omitempty"`
	Invite string `json:"invite,omitempty"`
	Items  []Item `json:"items,omitempty"`

	Products   []string `json:"products,omitempty"`
	Collection string   `json:"collection,omitempty"`
	Count      int      `json:"count,omitempty"`
}

// Shown is how many products a products or collection section shows.
func (s Section) Shown() int {
	if s.Count < 1 {
		return 4
	}
	return min(s.Count, MaxItems)
}

// OfShop says whether a section shows what the tenant's shop sells.
func (s Section) OfShop() bool { return s.Type == Products || s.Type == Collection }

// Card is one product as a shelf shows it. Its addresses are made by the
// server, never typed by a person.
type Card struct {
	Title, Href, Image, Alt string
	Price                   string // as shown, such as $24.00 or From $12.00
	Mark                    string // a word on it, such as Sold out
}

// Shelf is what a products or collection section shows.
type Shelf struct {
	Title string // the collection's
	Href  string // where the rest is, or empty
	Cards []Card
}

// Frame is what a shop's page has around or in place of its sections (forge
// 74a-2). It is HTML the server made, put in as it is: never a person's text.
type Frame struct {
	Head, CSS, Header, Body, Footer string
}

// Item is one benefit, plan, testimonial or question.
type Item struct {
	Title     string `json:"title,omitempty"`
	Text      string `json:"text,omitempty"`
	Image     string `json:"image,omitempty"`
	Price     string `json:"price,omitempty"`
	Period    string `json:"period,omitempty"`
	Role      string `json:"role,omitempty"`
	Label     string `json:"label,omitempty"`
	Href      string `json:"href,omitempty"`
	Highlight bool   `json:"highlight,omitempty"`
}

// Theme holds a page's colours, font and width. Colours are #rgb or
// #rrggbb; anything else falls back to the default.
type Theme struct {
	Background string `json:"background,omitempty"`
	Surface    string `json:"surface,omitempty"` // cards and alternate sections
	Text       string `json:"text,omitempty"`
	Muted      string `json:"muted,omitempty"`
	Accent     string `json:"accent,omitempty"` // links and buttons
	ButtonText string `json:"buttonText,omitempty"`
	Font       string `json:"font,omitempty"` // a CSS font stack
	// HeadingFont is the headings' own, a CSS font stack; Font when empty
	HeadingFont string `json:"headingFont,omitempty"`
	Width       int    `json:"width,omitempty"` // the content's pixels, 720 to 1280
	Radius      int    `json:"radius,omitempty"`
}

// DefaultTheme is what a theme's unset or invalid fields become.
var DefaultTheme = Theme{
	Background: "#ffffff", Surface: "#f6f7f9", Text: "#111827", Muted: "#6b7280",
	Accent: "#2563eb", ButtonText: "#ffffff", Font: "system-ui, -apple-system, Segoe UI, Roboto, Helvetica, Arial, sans-serif",
	Width: 1080, Radius: 10,
}

// Options are what the server adds around a design.
type Options struct {
	// FormBase is the address an Axiom form's link must start with (the
	// public address and /f/); a form section with another is dropped.
	FormBase string
	// Script is the address of a script the page loads (62f-2's tracking
	// snippet), with Nonce its CSP nonce; none when empty.
	Script, Nonce string
	// Canonical is the page's own public address, for search engines.
	Canonical string
	// NoIndex asks search engines to leave the page out (a preview).
	NoIndex bool
	// Joins are the join links of the open invites join sections name,
	// by invite id (forge 68u-1); an invite missing here no longer lets
	// anyone join, and its section shows no button.
	Joins map[string]string
	// Assets are the addresses of the uploaded images (gtmAsset, forge
	// 62f-5) that images name as asset:<id>, by id; an asset missing here
	// is a problem, as a bad address is.
	Assets map[string]string
	// Goods gives a products or collection section's shelf (forge 74a-2),
	// or false when it names nothing the shop has; nil without a shop.
	Goods func(Section) (Shelf, bool)
	// Frame is what surrounds a shop's page; the zero value adds nothing.
	Frame Frame
}

// AssetPrefix starts an image that names an uploaded image rather than
// an address: asset:<gtmAsset id> (forge 62f-5).
const AssetPrefix = "asset:"

// AssetID is the uploaded image an image names, or "" when it names an
// address (or a malformed asset).
func AssetID(image string) string {
	image = strings.TrimSpace(image)
	if !strings.HasPrefix(image, AssetPrefix) {
		return ""
	}
	id := image[len(AssetPrefix):]
	if id == "" || len(id) > 64 {
		return ""
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return ""
		}
	}
	return id
}

// Assets are the uploaded images a page's sections name, each once.
func Assets(secs []Section) []string {
	var ids []string
	add := func(img string) {
		if id := AssetID(img); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, s := range secs {
		add(s.Image)
		for _, it := range s.Items {
			add(it.Image)
		}
	}
	return ids
}

// Problem is something Render left out or changed, at a path like
// sections[2].href.
type Problem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// Result is a rendered page.
type Result struct {
	HTML     string    `json:"html"`
	Text     string    `json:"text"` // the page's words, for search and a model
	Links    int       `json:"links"`
	Forms    []string  `json:"forms"` // the forms' links it shows
	Problems []Problem `json:"problems"`
}
