// Package storehtml draws the public pages of a tenant's shop (forge 74a-2):
// its home, a list of products, one product, a policy. They are landing
// pages (landinghtml) with a header, a footer and a body of their own, so a
// shop and its campaign pages share one theme and one way of checking what a
// person typed. It is pure: the public route, a designer's preview and a
// test draw the same values the same way, with no scripts.
package storehtml

import (
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// Link is an address the server made, with its words.
type Link struct{ Title, Href string }

// Site is what every page of a shop has.
type Site struct {
	Name     string
	Home     string // its address
	Email    string
	Nav      []Link // everything it sells, then its collections
	Policies []Link
	Theme    landinghtml.Theme
	Sitemap  string
	Script   string // the tracking snippet's address, or empty
	Sells    bool   // whether it has a cart: cards can be taken
	Preview  bool   // drawn for the shop's own people: search engines are kept out
	Sandbox  bool   // where the shop is tried: every page says so
	FormBase string // for a form section
	Joins    map[string]string
	Assets   map[string]string
	Goods    func(landinghtml.Section) (landinghtml.Shelf, bool)
}

// Home draws the shop's front page from its sections.
func Home(s Site, description string, sections []landinghtml.Section) landinghtml.Result {
	head := og("website", s.Home, "")
	if s.Sitemap != "" {
		head += `<link rel="sitemap" type="application/xml" href="` + esc(s.Sitemap) + "\" />\n"
	}
	return s.draw(s.Name, description, s.Home, landinghtml.Frame{Head: head}, sections)
}

// List is a page of products: everything, or one collection.
type List struct {
	Title, Text, URL string
	Cards            []landinghtml.Card
	Prev, Next       string // the pages beside it, or empty
	Page             int    // from 1
}

// Listing draws a list of products.
func Listing(s Site, l List) landinghtml.Result {
	var b strings.Builder
	b.WriteString(`<section><div class="wrap"><h1>` + esc(l.Title) + `</h1>` + landinghtml.Prose(l.Text))
	if len(l.Cards) == 0 {
		b.WriteString(`<p class="intro">There is nothing here yet.</p>`)
	} else {
		b.WriteString(landinghtml.Cards(l.Cards, 2))
	}
	if l.Prev != "" || l.Next != "" {
		b.WriteString(`<nav class="pages" aria-label="More products">`)
		if l.Prev != "" {
			b.WriteString(`<a class="btn ghost" rel="prev" href="` + esc(l.Prev) + `">Back</a>`)
		}
		if l.Next != "" {
			b.WriteString(`<a class="btn ghost" rel="next" href="` + esc(l.Next) + `">More</a>`)
		}
		b.WriteString(`</nav>`)
	}
	b.WriteString("</div></section>\n")
	title := l.Title
	if l.Page > 1 {
		title += ", page " + strconv.Itoa(l.Page)
	}
	return s.draw(title+" · "+s.Name, landinghtml.Plain(l.Text, 300), l.URL, landinghtml.Frame{Head: og("website", l.URL, ""), Body: b.String()}, nil)
}

// Picture is one of a product's pictures, small and large.
type Picture struct{ Small, Large, Alt string }

// Choice is one variant of a product.
type Choice struct {
	ID    string // the variant's
	Name  string // Small, Blue; empty when there is nothing to choose
	Price string // an exact amount, such as 24.00
	Was   string
	SKU   string
	Sold  bool // none left
}

// Product is a product's page.
type Product struct {
	Title, Text, URL string
	Kind             string // digital, physical or service
	Pictures         []Picture
	Options          []string
	Choices          []Choice
	Currency         string // lower case, such as usd
	SoldOut          bool   // the whole product
	MadeIn           int    // days it takes to make, 0 when it is ready
	Book             bool   // a service whose buyer picks a time
	Minutes          int
	Part             int      // of a service: the percent paid at once, 0 for all of it
	Notice           int      // of a booked one: until how many hours before it can be moved or called off
	Countries        []string // where it is posted to
}

// sold is whether nothing of it can be had now.
func (p Product) sold() bool {
	for _, c := range p.Choices {
		if !c.Sold && !p.SoldOut {
			return false
		}
	}
	return true
}

// after says what a buyer gets and when.
func (p Product) after() []string {
	switch p.Kind {
	case "digital":
		return []string{"A file to download, ready as soon as you have paid."}
	case "service":
		out := []string{"Once you have paid you say what you need, and we go from there."}
		if p.Book {
			out[0] = "You choose a time, then you pay."
			out = append(out, NoticeWords(p.Notice))
		}
		if p.Part > 0 {
			out = append(out, fmt.Sprintf("You pay a deposit of %d%% now. The rest comes as an invoice.", p.Part))
		}
		if p.Minutes > 0 {
			out = append(out, fmt.Sprintf("It takes %s.", count(p.Minutes, "minute")))
		}
		return out
	}
	out := []string{"Posted to you."}
	if p.MadeIn > 0 {
		out[0] = fmt.Sprintf("Made for you after you order, which takes up to %s, then posted.", count(p.MadeIn, "day"))
	}
	if names := regions(p.Countries); names != "" {
		out = append(out, "Sent to: "+names+".")
	}
	return out
}

// Page draws a product.
func Page(s Site, p Product) landinghtml.Result {
	var b strings.Builder
	b.WriteString(`<section class="product"><div class="wrap"><div class="shots">`)
	for i, pic := range p.Pictures {
		load := ""
		if i > 0 {
			load = ` loading="lazy"`
		}
		fmt.Fprintf(&b, `<a href="%s"><img src="%s" srcset="%s 480w, %s 1200w" sizes="(min-width:900px) 560px, 100vw" alt="%s"%s /></a>`, esc(pic.Large), esc(pic.Large), esc(pic.Small), esc(pic.Large), esc(pic.Alt), load)
	}
	b.WriteString(`</div><div class="facts"><h1>` + esc(p.Title) + `</h1>`)
	one := len(p.Options) == 0 && len(p.Choices) == 1
	if p.sold() {
		b.WriteString(`<p class="gone">Sold out</p>`)
	}
	if one {
		b.WriteString(`<p class="price">` + price(p.Choices[0], p.Currency) + `</p>`)
	} else if len(p.Choices) > 0 {
		b.WriteString(`<table class="choices"><caption>` + esc(strings.Join(p.Options, " and ")) + `</caption><tbody>`)
		for _, c := range p.Choices {
			b.WriteString(`<tr><th scope="row">` + esc(c.Name) + `</th><td>` + price(c, p.Currency))
			if c.Sold && !p.sold() {
				b.WriteString(` <span class="gone">Sold out</span>`)
			}
			b.WriteString(`</td></tr>`)
		}
		b.WriteString(`</tbody></table>`)
	}
	b.WriteString(p.buy(s))
	b.WriteString(`<ul class="after">`)
	for _, a := range p.after() {
		b.WriteString(`<li>` + esc(a) + `</li>`)
	}
	b.WriteString(`</ul>`)
	if len(s.Policies) > 0 {
		b.WriteString(`<p class="small">Before you buy: ` + links(s.Policies, ", ") + `</p>`)
	}
	b.WriteString(`</div>`)
	if t := landinghtml.Prose(p.Text); t != "" {
		b.WriteString(`<div class="about"><h2>About it</h2>` + t + `</div>`)
	}
	b.WriteString("</div></section>\n")
	pic := ""
	if len(p.Pictures) > 0 {
		pic = p.Pictures[0].Large
	}
	said := landinghtml.Plain(p.Text, 300)
	return s.draw(p.Title+" · "+s.Name, said, p.URL, landinghtml.Frame{Head: og("product", p.URL, pic) + p.data(s, said), Body: b.String()}, nil)
}

// data is the product for search engines (schema.org's Product). It is JSON
// with <, > and & escaped, so no title can end the element it is in.
func (p Product) data(s Site, said string) string {
	offers := []map[string]any{}
	for _, c := range p.Choices {
		if c.Price == "" {
			continue
		}
		o := map[string]any{"@type": "Offer", "price": c.Price, "priceCurrency": strings.ToUpper(p.Currency), "url": p.URL,
			"availability": "https://schema.org/InStock", "seller": map[string]any{"@type": "Organization", "name": s.Name}}
		if c.Sold || p.SoldOut {
			o["availability"] = "https://schema.org/SoldOut"
		}
		if c.Name != "" {
			o["name"] = c.Name
		}
		if c.SKU != "" {
			o["sku"] = c.SKU
		}
		offers = append(offers, o)
	}
	d := map[string]any{"@context": "https://schema.org", "@type": "Product", "name": p.Title, "url": p.URL, "offers": offers}
	if p.Kind == "service" {
		d["@type"] = "Service"
	}
	if said != "" {
		d["description"] = said
	}
	var pics []string
	for _, x := range p.Pictures {
		pics = append(pics, x.Large)
	}
	if len(pics) > 0 {
		d["image"] = pics
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return ""
	}
	return `<script type="application/ld+json">` + string(raw) + "</script>\n"
}

// Policy draws one of the shop's policies.
func Policy(s Site, title, text, url string) landinghtml.Result {
	body := `<section class="policy"><div class="wrap"><h1>` + esc(title) + `</h1>` + landinghtml.Prose(text) + "</div></section>\n"
	return s.draw(title+" · "+s.Name, landinghtml.Plain(text, 300), url, landinghtml.Frame{Head: og("website", url, ""), Body: body}, nil)
}

// Message draws a page that only says something, such as that an address
// leads nowhere; search engines leave it out.
func Message(s Site, title, text string) landinghtml.Result {
	s.Preview = true
	back := ""
	if s.Home != "" {
		back = `<p class="actions"><a class="btn" href="` + esc(s.Home) + `">Go to the shop</a></p>`
	}
	return s.draw(title, "", "", landinghtml.Frame{Body: `<section class="policy"><div class="wrap"><h1>` + esc(title) + `</h1><p>` + esc(text) + `</p>` + back + "</div></section>\n"}, nil)
}

func (s Site) draw(title, description, url string, f landinghtml.Frame, sections []landinghtml.Section) landinghtml.Result {
	f.CSS, f.Header, f.Footer = css+cartCSS, s.header(), s.footer()
	return landinghtml.Render(landinghtml.Page{Title: title, Description: description, Sections: sections, Theme: s.Theme},
		landinghtml.Options{Canonical: url, NoIndex: s.Preview, Script: s.Script, FormBase: s.FormBase, Joins: s.Joins, Assets: s.Assets, Goods: s.Goods, Frame: f})
}

func (s Site) header() string {
	if s.Name == "" {
		return ""
	}
	out := `<header class="shop-head"><div class="wrap"><a class="brand" href="` + esc(s.Home) + `">` + esc(s.Name) + `</a>`
	nav := s.Nav
	if s.Sells {
		nav = append(append([]Link{}, nav...), Link{Title: "Cart", Href: s.Home + "/cart"})
	}
	if len(nav) > 0 {
		out += `<nav aria-label="Shop">` + links(nav, "") + `</nav>`
	}
	return out + "</div></header>\n"
}

func (s Site) footer() string {
	if s.Name == "" {
		return ""
	}
	out := ""
	if s.Sandbox {
		out = `<p class="sandbox-mark">Sandbox</p>`
	}
	out += `<footer class="footer shop-foot"><div class="wrap"><p class="small">`
	ls := s.Policies
	if s.Email != "" {
		ls = append(append([]Link{}, ls...), Link{Title: s.Email, Href: "mailto:" + s.Email})
	}
	out += links(ls, "")
	return out + `</p><p class="small">© ` + esc(s.Name) + ` · Made with <a href="https://www.trafnoai.com/axiom/">Axiom</a></p></div></footer>` + "\n"
}

func links(ls []Link, between string) string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = `<a href="` + esc(l.Href) + `">` + esc(l.Title) + `</a>`
	}
	return strings.Join(out, between)
}

func og(kind, url, image string) string {
	out := `<meta property="og:type" content="` + kind + "\" />\n"
	if url != "" {
		out += `<meta property="og:url" content="` + esc(url) + "\" />\n"
	}
	if image != "" {
		out += `<meta property="og:image" content="` + esc(image) + "\" />\n"
	}
	return out
}

func price(c Choice, currency string) string {
	if c.Price == "" {
		return ""
	}
	out := esc(Money(c.Price, currency))
	if c.Was != "" {
		out += ` <s><span class="unseen">was </span>` + esc(Money(c.Was, currency)) + `</s>`
	}
	return out
}

var signs = map[string]string{"usd": "$", "eur": "€", "gbp": "£", "cad": "CA$", "aud": "A$", "nzd": "NZ$"}

// Money is an exact amount as a buyer reads it: $1,250.00, or 1,250.00 SEK
// where the currency has no sign of its own here.
func Money(amount, currency string) string {
	whole, cents, _ := strings.Cut(strings.TrimSpace(amount), ".")
	if whole == "" {
		return ""
	}
	if len(cents) < 2 {
		cents += strings.Repeat("0", 2-len(cents))
	}
	var b strings.Builder
	for i, d := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(d)
	}
	n := b.String() + "." + cents
	if s := signs[strings.ToLower(currency)]; s != "" {
		return s + n
	}
	return n + " " + strings.ToUpper(currency)
}

// regions are countries' names; a code that is none is left out.
func regions(codes []string) string {
	var out []string
	for _, c := range codes {
		if r, err := language.ParseRegion(c); err == nil {
			if n := display.English.Regions().Name(r); n != "" {
				out = append(out, n)
			}
		}
	}
	if len(out) > 8 {
		return strings.Join(out[:8], ", ") + " and " + strconv.Itoa(len(out)-8) + " more"
	}
	return strings.Join(out, ", ")
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

func esc(s string) string { return html.EscapeString(s) }

const css = `.shop-head{border-bottom:1px solid rgba(127,127,127,.2)}.shop-head .wrap{display:flex;flex-wrap:wrap;align-items:center;gap:8px 28px;padding-top:12px;padding-bottom:12px}
.brand{font-size:1.25rem;font-weight:700;color:var(--text);text-decoration:none;overflow-wrap:anywhere}
.shop-head nav{display:flex;flex-wrap:wrap;gap:0 20px}.shop-head nav a,.shop-foot p:first-child a{display:inline-flex;align-items:center;min-height:44px;color:var(--text)}
.shop-foot p:first-child{display:flex;flex-wrap:wrap;gap:0 24px;overflow-wrap:anywhere}
.product .wrap{display:grid;gap:32px 48px}.product h1,.policy h1{overflow-wrap:anywhere}.product h1{font-size:clamp(1.7rem,3.5vw,2.4rem)}
.shots{display:flex;gap:12px;overflow-x:auto;scroll-snap-type:x mandatory}.shots a{flex:0 0 100%;scroll-snap-align:start}
.shots img{display:block;width:100%;aspect-ratio:1;object-fit:contain;background:var(--surface);border-radius:var(--radius)}
.shots a:not(:only-child){flex-basis:88%}.price s,.choices s{color:var(--muted);font-weight:400;font-size:.85em}.gone{font-weight:600;color:var(--muted)}
.choices{border-collapse:collapse;width:100%;margin:0 0 20px}.choices caption{text-align:left;color:var(--muted);padding-bottom:6px}
.choices th,.choices td{text-align:left;font-weight:400;padding:10px 12px 10px 0;border-top:1px solid rgba(127,127,127,.25)}.choices td{text-align:right}
.after{padding-left:20px}.about{overflow-wrap:anywhere}.about h2{font-size:1.4rem}.policy .wrap{max-width:760px}
.pages{display:flex;gap:12px;margin-top:40px}.sandbox-mark{position:fixed;right:16px;bottom:16px;z-index:10;margin:0;padding:6px 16px;border:2px solid #7a5200;border-radius:8px;background:#ffd666;color:#3b2700;font:700 1.25rem/1.3 system-ui,sans-serif;letter-spacing:.08em;text-transform:uppercase;pointer-events:none}.unseen{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
@media (max-width:640px){section{padding:40px 0}.hero{padding:56px 0}}
@media (min-width:900px){.product .wrap{grid-template-columns:1.1fr 1fr}.about{grid-column:1/-1;max-width:760px}.shots{flex-wrap:wrap;overflow:visible}.shots a:not(:only-child){flex-basis:calc(50% - 6px)}.shots a:first-child{flex-basis:100%}}
`
