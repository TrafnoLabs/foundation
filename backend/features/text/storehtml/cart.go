package storehtml

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
)

// The cart and an order's page (forge 74b-1). Everything a buyer does is a
// plain form, so it all works with no scripts.

// CartLine is one thing in the cart.
type CartLine struct {
	Variant  string
	Title    string
	Options  string
	Href     string
	Image    string
	Alt      string
	Quantity int
	Most     int // how many may be chosen; 1 shows no choice
	Price    string
	Total    string
	Time     string // when it is, for a service with a time
	Times    string // where a time is chosen, or empty
	Rest     string // with a deposit: what is said of the rest
	Wrong    string // why it cannot be bought as it is
}

// Cart is the cart's page.
type Cart struct {
	Lines    []CartLine
	Currency string
	Subtotal string
	Tax      string // the shop's own sales tax, or empty when none is known yet
	TaxName  string
	Total    string
	// Places are the states the shop charges sales tax in; with any, a
	// buyer says which they are in. Place is what they said: a state,
	// OTHER or empty.
	// For something posted they are where the shop posts to instead, and
	// Posts is set (forge 74c-2).
	Places []Link
	Place  string
	Posts  bool
	// Ways are how it can reach the buyer, when there is a choice, and Way
	// says why it cannot be posted, or what must be said first.
	Ways         []Way
	Way          string
	Only         string // the one way there is, when there is no choice
	Shipping     string // what posting it costs, or empty when that is not known or nothing is posted
	ShippingName string
	// Later says what is added on the payment page, such as postage.
	Later []string
	News  string // the words beside the box, or empty for none
	Ticks bool
	Note  string // what just changed, or why it could not go on
	Pays  bool   // whether it can be paid as it is
}

// Way is one way the cart can reach its buyer.
type Way struct {
	ID, Name, Price string
	Words           string // for collecting: where and when
	Chosen          bool
}

// CartPage draws the cart.
func CartPage(s Site, c Cart) landinghtml.Result {
	var b strings.Builder
	b.WriteString(`<section class="cart"><div class="wrap"><h1>Your cart</h1>`)
	if c.Note != "" {
		b.WriteString(`<p class="note" role="status">` + esc(c.Note) + `</p>`)
	}
	if len(c.Lines) == 0 {
		b.WriteString(`<p class="intro">There is nothing in it yet.</p><p class="actions"><a class="btn" href="` + esc(s.Home) + `/all">See what there is</a></p></div></section>` + "\n")
		return s.private("Your cart", "", b.String())
	}
	at := esc(s.Home)
	b.WriteString(`<form method="post" action="` + at + `/cart"><input type="hidden" name="total" value="` + esc(c.Total) + `" />`)
	// Enter in the form presses its first button, which must not be a Remove
	b.WriteString(`<button class="unseen" name="do" value="update" tabindex="-1" aria-hidden="true">Update</button><ul class="lines">`)
	for i, l := range c.Lines {
		b.WriteString(`<li>`)
		if l.Image != "" {
			b.WriteString(`<img src="` + esc(l.Image) + `" alt="` + esc(l.Alt) + `" width="96" height="96" />`)
		} else {
			b.WriteString(`<span class="blank"></span>`)
		}
		b.WriteString(`<div class="what"><h2><a href="` + esc(l.Href) + `">` + esc(l.Title) + `</a></h2>`)
		if l.Options != "" {
			b.WriteString(`<p class="small">` + esc(l.Options) + `</p>`)
		}
		if l.Time != "" {
			b.WriteString(`<p>` + esc(l.Time) + `</p>`)
		}
		if l.Rest != "" {
			b.WriteString(`<p class="small">` + esc(l.Rest) + `</p>`)
		}
		if l.Wrong != "" {
			b.WriteString(`<p class="gone">` + esc(l.Wrong) + `</p>`)
		}
		b.WriteString(`<p class="small">` + esc(Money(l.Price, c.Currency)) + ` each</p>`)
		if l.Times != "" {
			b.WriteString(`<p><a href="` + esc(l.Times) + `">` + map[bool]string{true: "Choose a time", false: "Choose another time"}[l.Time == ""] + `</a></p>`)
		}
		b.WriteString(`</div><div class="many">`)
		id := "q" + strconv.Itoa(i)
		if l.Most > 1 {
			b.WriteString(`<label for="` + id + `">How many<span class="unseen"> of ` + esc(l.Title) + `</span></label><select id="` + id + `" name="q-` + esc(l.Variant) + `">`)
			for n := 1; n <= max(l.Most, l.Quantity); n++ {
				sel := ""
				if n == l.Quantity {
					sel = " selected"
				}
				fmt.Fprintf(&b, `<option value="%d"%s>%d</option>`, n, sel, n)
			}
			b.WriteString(`</select>`)
		} else {
			fmt.Fprintf(&b, `<input type="hidden" name="q-%s" value="%d" /><span>%d</span>`, esc(l.Variant), l.Quantity, l.Quantity)
		}
		b.WriteString(`<button class="plain" name="remove" value="` + esc(l.Variant) + `">Remove<span class="unseen"> ` + esc(l.Title) + `</span></button></div><p class="sum">` + esc(Money(l.Total, c.Currency)) + `</p></li>`)
	}
	b.WriteString(`</ul>`)
	if len(c.Places) > 0 {
		b.WriteString(`<p class="field"><label for="place">` + map[bool]string{true: "Where does it go? It decides what posting costs.", false: "Where are you? It decides the sales tax."}[c.Posts] + `</label><select id="place" name="place"><option value="">` + map[bool]string{true: "Choose where", false: "Choose your state"}[c.Posts] + `</option>`)
		for _, p := range append(append([]Link{}, c.Places...), Link{Title: "Somewhere else", Href: "OTHER"}) {
			sel := ""
			if p.Href == c.Place {
				sel = " selected"
			}
			b.WriteString(`<option value="` + esc(p.Href) + `"` + sel + `>` + esc(p.Title) + `</option>`)
		}
		b.WriteString(`</select></p>`)
	}
	if len(c.Ways) == 0 && c.Only != "" {
		b.WriteString(`<input type="hidden" name="way" value="` + esc(c.Only) + `" />`)
	}
	if c.Way != "" {
		b.WriteString(`<p class="note">` + esc(c.Way) + `</p>`)
	}
	if len(c.Ways) > 0 {
		b.WriteString(`<fieldset class="ways"><legend>How does it reach you?</legend>`)
		for i, w := range c.Ways {
			on := ""
			if w.Chosen {
				on = " checked"
			}
			price := "Free"
			if strings.Trim(w.Price, "0.") != "" {
				price = Money(w.Price, c.Currency)
			}
			id := "way" + strconv.Itoa(i)
			b.WriteString(`<p class="tick"><input type="radio" id="` + id + `" name="way" value="` + esc(w.ID) + `"` + on + ` /><label for="` + id + `">` + esc(w.Name) + `, ` + esc(price))
			if w.Words != "" {
				b.WriteString(`<br /><span class="small">` + esc(w.Words) + `</span>`)
			}
			b.WriteString(`</label></p>`)
		}
		b.WriteString(`</fieldset>`)
	}
	b.WriteString(`<p class="actions"><button class="btn ghost" name="do" value="update">Update the cart</button></p><table class="totals"><tbody>` + row("Goods", c.Subtotal, c.Currency, ""))
	if c.Shipping != "" {
		b.WriteString(row(c.ShippingName, c.Shipping, c.Currency, ""))
	}
	if c.Tax != "" {
		b.WriteString(row(c.TaxName, c.Tax, c.Currency, ""))
	}
	b.WriteString(row("Total", c.Total, c.Currency, "all") + `</tbody></table>`)
	for _, l := range c.Later {
		b.WriteString(`<p class="small">` + esc(l) + `</p>`)
	}
	if c.News != "" {
		tick := ""
		if c.Ticks {
			tick = " checked"
		}
		b.WriteString(`<p class="tick"><input type="checkbox" id="news" name="news" value="yes"` + tick + ` /><label for="news">` + esc(c.News) + `</label></p>`)
	}
	if c.Pays {
		b.WriteString(`<p class="actions"><button class="btn" formaction="` + at + `/checkout">Go to payment</button></p><p class="small">You pay on Stripe's page. This shop never sees your card.</p>`)
	}
	if len(s.Policies) > 0 {
		b.WriteString(`<p class="small">Before you buy: ` + links(s.Policies, ", ") + `</p>`)
	}
	b.WriteString("</form></div></section>\n")
	return s.private("Your cart", "", b.String())
}

func row(name, amount, currency, class string) string {
	if class != "" {
		class = ` class="` + class + `"`
	}
	return `<tr` + class + `><th scope="row">` + esc(name) + `</th><td>` + esc(Money(amount, currency)) + `</td></tr>`
}

// OrderLine is one thing that was bought.
type OrderLine struct {
	Title, Options, Total string
	Quantity              int
	Note                  string // what the buyer reads after paying, as Markdown
	After                 string // what happens next
	Got                   *Got   // what is not posted: files, keys and text to copy
	Service               *Service
}

// Got is what a buyer has of something that is not posted (forge 74c-1).
type Got struct {
	Files []GotFile
	Until string // the last day its files can be downloaded, or empty
	Ask   string // where the buyer asks to download again; empty when they need not
	Asked bool   // they did, and the shop has not answered
	Keys  []string
	Owed  string // what is said when keys are still to come, or empty
	Copy  string // text to copy, such as an embed code; shown as it is
}

// GotFile is a file to download.
type GotFile struct {
	Name, Href string // no Href when it cannot be downloaded any more
	Size       int64
	Says       string // how often it can still be downloaded
}

func (g *Got) draw(b *strings.Builder, title string) {
	if g == nil {
		return
	}
	if len(g.Files) > 0 {
		b.WriteString(`<ul class="got">`)
		for _, f := range g.Files {
			b.WriteString(`<li><div><strong>` + esc(f.Name) + `</strong><br /><span class="small">` + esc(FileSize(f.Size)+". "+f.Says) + `</span></div>`)
			if f.Href != "" {
				b.WriteString(`<a class="btn" href="` + esc(f.Href) + `" download>Download<span class="hush"> ` + esc(f.Name) + `</span></a>`)
			}
			b.WriteString(`</li>`)
		}
		b.WriteString(`</ul>`)
		if g.Until != "" {
			b.WriteString(`<p class="small">You can download until ` + esc(g.Until) + `.</p>`)
		}
	}
	if g.Asked {
		b.WriteString(`<p class="note" role="status">You asked the shop to let you download again. Come back to this page: it says when you can.</p>`)
	} else if g.Ask != "" {
		b.WriteString(`<form method="post" action="` + esc(g.Ask) + `"><button class="btn ghost">Ask the shop to let me download again</button></form>`)
	}
	if len(g.Keys) > 0 {
		what := "Your key"
		if len(g.Keys) > 1 {
			what = "Your keys"
		}
		b.WriteString(`<p class="small">` + what + `, yours alone:</p><ul class="keys">`)
		for _, k := range g.Keys {
			b.WriteString(`<li><code>` + esc(k) + `</code></li>`)
		}
		b.WriteString(`</ul>`)
	}
	if g.Owed != "" {
		b.WriteString(`<p class="note">` + esc(g.Owed) + `</p>`)
	}
	if g.Copy != "" {
		rows := min(12, max(2, strings.Count(g.Copy, "\n")+1+len(g.Copy)/70))
		b.WriteString(`<label class="copy"><span class="small">Copy this:</span><textarea readonly rows="` + strconv.Itoa(rows) + `" spellcheck="false" aria-label="What to copy for ` + esc(title) + `">` + "\n" + esc(g.Copy) + `</textarea></label>`)
	}
}

// UsedUp is what somebody sees whose download is not given any more.
func UsedUp(s Site, says string, g *Got) landinghtml.Result {
	var b strings.Builder
	b.WriteString(`<section class="cart"><div class="wrap"><h1>Nothing to download</h1><p class="lead">` + esc(says) + `</p>`)
	g.draw(&b, "")
	b.WriteString("</div></section>\n")
	return s.private("Nothing to download", "", b.String())
}

// FileSize is a file's size as people read it.
func FileSize(n int64) string {
	switch {
	case n >= 1<<30:
		return strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64) + " GB"
	case n >= 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
	case n >= 1<<10:
		return strconv.FormatInt(n>>10, 10) + " KB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

// Order is a buyer's own page of an order.
type Order struct {
	Number int
	State  string // pending, processing, paid, partRefunded, refunded or dropped
	Pay    string // where it is still paid, or empty
	// Next is where the page of an unpaid order looks again by itself in a
	// few seconds; empty once it has looked long enough, and a person asks.
	Next     string
	Lines    []OrderLine
	Currency string
	Subtotal string
	Shipping string
	Discount string
	Tax      string
	TaxName  string
	Total    string
	Back     string // what was given back of it, or empty
	Receipt  string // where its receipt is, or empty
	Email    string // as a buyer recognizes it, not in full
	SentTo   string // the town it goes to, not the whole address
	Collect  string // where and when it is collected, or empty
	Parcels  []Parcel
}

// Parcel is a part of an order that was sent, or all of it.
type Parcel struct {
	Day, Carrier, Tracking string
	Href                   string // where it is followed, or empty
}

// OrderPage draws an order for its buyer.
func OrderPage(s Site, o Order) landinghtml.Result {
	var b strings.Builder
	title, head := "Your order", ""
	b.WriteString(`<section class="cart"><div class="wrap">`)
	switch o.State {
	case "paid", "partRefunded", "refunded":
		title = "Order " + strconv.Itoa(o.Number)
		if o.Next != "" {
			head = `<meta http-equiv="refresh" content="4; url=` + esc(o.Next) + `" />` + "\n"
		}
		b.WriteString(`<h1>Thank you</h1><p class="lead">This is order ` + strconv.Itoa(o.Number))
		if o.Email != "" {
			b.WriteString(`, for ` + esc(o.Email))
		}
		b.WriteString(`.</p>`)
		if o.State == "refunded" {
			b.WriteString(`<p class="note">Your money was given back. Your bank usually shows it within 5 to 10 days.</p>`)
		} else if o.State == "partRefunded" {
			b.WriteString(`<p class="note">Part of your money was given back. Your bank usually shows it within 5 to 10 days.</p>`)
		}
		b.WriteString(`<p class="small">Keep this page's address: it is how you find your order again. Anybody who has it can see this page.</p>`)
	case "processing":
		b.WriteString(`<h1>Your payment is on its way</h1><p class="lead">Your bank has not sent it yet, which can take a few days. What you ordered is kept for you, and this page says so when it is paid.</p>`)
	case "dropped":
		b.WriteString(`<h1>This was not paid</h1><p class="lead">Nothing was taken from your card. What is in your cart is still there.</p><p class="actions"><a class="btn" href="` + esc(s.Home) + `/cart">Back to your cart</a></p>`)
	default:
		b.WriteString(`<h1>Waiting for your payment</h1><p class="lead" role="status">As soon as Stripe says it is paid, your order is here.`)
		if o.Next != "" {
			head = `<meta http-equiv="refresh" content="4; url=` + esc(o.Next) + `" />` + "\n"
			b.WriteString(` The page looks again by itself.</p>`)
		} else {
			b.WriteString(` You can close this page.</p><p class="actions"><a class="btn" href="?">Look again</a></p>`)
		}
		if o.Pay != "" {
			b.WriteString(`<p class="actions"><a class="btn ghost" href="` + esc(o.Pay) + `">I have not paid yet: take me there</a><a class="btn ghost" href="` + esc(s.Home) + `/cart">Back to your cart</a></p>`)
		}
	}
	b.WriteString(`<ul class="lines">`)
	paid := o.State == "paid" || o.State == "partRefunded"
	for _, l := range o.Lines {
		b.WriteString(`<li class="bought"><div class="what"><h2>` + esc(l.Title) + `</h2>`)
		said := l.Options
		if l.Quantity > 1 {
			if said != "" {
				said += ", "
			}
			said += strconv.Itoa(l.Quantity) + " of them"
		}
		if said != "" {
			b.WriteString(`<p class="small">` + esc(said) + `</p>`)
		}
		if paid {
			if l.After != "" {
				b.WriteString(`<p>` + esc(l.After) + `</p>`)
			}
			l.Got.draw(&b, l.Title)
			l.Service.draw(&b, l.Title)
			b.WriteString(landinghtml.Prose(l.Note))
		}
		b.WriteString(`</div><p class="sum">` + esc(Money(l.Total, o.Currency)) + `</p></li>`)
	}
	b.WriteString(`</ul><table class="totals"><tbody>` + row("Goods", o.Subtotal, o.Currency, ""))
	for _, r := range []Link{{"Postage", o.Shipping}, {"Sales tax", o.Tax}} {
		if o.TaxName != "" && r.Title == "Sales tax" {
			r.Title = o.TaxName
		}
		if strings.Trim(r.Href, "0.") != "" {
			b.WriteString(row(r.Title, r.Href, o.Currency, ""))
		}
	}
	if strings.Trim(o.Discount, "0.") != "" {
		b.WriteString(row("Taken off", o.Discount, o.Currency, ""))
	}
	b.WriteString(row("Total", o.Total, o.Currency, "all"))
	if strings.Trim(o.Back, "0.") != "" {
		b.WriteString(row("Given back", o.Back, o.Currency, ""))
	}
	b.WriteString(`</tbody></table>`)
	if o.SentTo != "" {
		b.WriteString(`<p>It goes to ` + esc(o.SentTo) + `.</p>`)
	}
	if o.Collect != "" {
		b.WriteString(`<h2>Collect it</h2><p>` + strings.ReplaceAll(esc(o.Collect), "\n", "<br />") + `</p>`)
	}
	if len(o.Parcels) > 0 {
		b.WriteString(`<h2>On its way</h2><ul class="got">`)
		for _, p := range o.Parcels {
			said := strings.TrimSpace(p.Carrier + " " + p.Tracking)
			if p.Day != "" {
				said = "Sent on " + p.Day + ": " + said
			}
			b.WriteString(`<li><span>` + esc(said) + `</span>`)
			if p.Href != "" {
				b.WriteString(`<a class="btn ghost" href="` + esc(p.Href) + `" rel="noreferrer">See where it is</a>`)
			}
			b.WriteString(`</li>`)
		}
		b.WriteString(`</ul>`)
	}
	if o.Receipt != "" {
		b.WriteString(`<p class="actions"><a class="btn ghost" href="` + esc(o.Receipt) + `">Get the receipt as a PDF</a></p>`)
	}
	if s.Email != "" {
		b.WriteString(`<p class="small">Something wrong? Write to <a href="mailto:` + esc(s.Email) + `">` + esc(s.Email) + `</a>.</p>`)
	}
	b.WriteString("</div></section>\n")
	return s.private(title, head, b.String())
}

// private draws a page that is one person's: search engines leave it out
// and nothing on it is counted.
func (s Site) private(title, head, body string) landinghtml.Result {
	s.Preview, s.Script = true, ""
	return s.draw(title+" · "+s.Name, "", "", landinghtml.Frame{Head: head, Body: body}, nil)
}

// buy is a product's form, or how to buy it where cards are not taken.
func (p Product) buy(s Site) string {
	if p.sold() {
		return ""
	}
	if !s.Sells {
		if s.Email == "" {
			return ""
		}
		return `<p>To buy it, write to <a href="mailto:` + esc(s.Email) + `">` + esc(s.Email) + `</a>.</p>`
	}
	var b strings.Builder
	form, press := `<form class="buy" method="post" action="`+esc(s.Home)+`/cart/add">`, "Add to cart"
	if p.Book {
		form, press = `<form class="buy" method="get" action="`+esc(p.URL)+`/times">`, "Choose a time"
	}
	b.WriteString(form)
	open := []Choice{}
	for _, c := range p.Choices {
		if !c.Sold && c.ID != "" {
			open = append(open, c)
		}
	}
	if len(p.Options) == 0 && len(open) == 1 {
		b.WriteString(`<input type="hidden" name="variant" value="` + esc(open[0].ID) + `" />`)
	} else {
		b.WriteString(`<p class="field"><label for="variant">` + esc(strings.Join(p.Options, " and ")) + `</label><select id="variant" name="variant" required><option value="">Choose one</option>`)
		for _, c := range open {
			b.WriteString(`<option value="` + esc(c.ID) + `">` + esc(c.Name+", "+Money(c.Price, p.Currency)) + `</option>`)
		}
		b.WriteString(`</select></p>`)
	}
	b.WriteString(`<p class="actions"><button class="btn">` + press + `</button></p></form>`)
	return b.String()
}

const cartCSS = timesCSS + `button{font:inherit;cursor:pointer}button.btn{min-height:48px}button.plain{background:none;border:0;padding:0;min-height:44px;color:var(--accent);text-decoration:underline}
select{font:inherit;min-height:44px;padding:8px 12px;max-width:100%;color:var(--text);background:var(--bg);border:1px solid var(--muted);border-radius:var(--radius)}
.field label{display:block;margin-bottom:6px}.tick{display:flex;gap:12px;align-items:center}.tick input{width:24px;height:24px;flex:none}.ways{border:0;margin:24px 0;padding:0}.ways legend{padding:0;margin-bottom:6px}.ways .tick{margin:0;min-height:44px;align-items:flex-start}.ways .tick input{margin:2px 0}.got>li{display:flex;flex-wrap:wrap;justify-content:space-between;align-items:center;gap:8px 16px;padding:8px 0}
:focus-visible{outline:3px solid var(--accent);outline-offset:2px}.note{padding:12px 16px;background:var(--surface);border-left:4px solid var(--accent)}
.cart .wrap{max-width:820px}.lines{list-style:none;margin:24px 0;padding:0}.lines li{display:grid;grid-template-columns:96px 1fr auto;gap:8px 20px;padding:20px 0;border-top:1px solid rgba(127,127,127,.25)}
.lines .bought{grid-template-columns:1fr auto}.lines img,.blank{width:96px;height:96px;object-fit:contain;background:var(--surface);border-radius:var(--radius)}
.lines h2{font-size:1.1rem;margin:0 0 4px}.lines h2 a{color:var(--text)}.lines p{margin:0 0 4px}.what{min-width:0;overflow-wrap:anywhere}.many{grid-column:2;display:flex;flex-wrap:wrap;align-items:center;gap:8px 16px}.sum{grid-column:3;grid-row:1;font-weight:600;text-align:right}.bought .sum{grid-column:2}
.totals{width:100%;border-collapse:collapse;margin:24px 0}.totals th{text-align:left;font-weight:400}.totals td{text-align:right}.totals th,.totals td{padding:8px 0}.totals .all th,.totals .all td{font-weight:700;font-size:1.2rem;border-top:1px solid rgba(127,127,127,.4)}
.got,.keys{list-style:none;margin:12px 0;padding:0}.lines .got li{display:flex;flex-wrap:wrap;justify-content:space-between;align-items:center;gap:8px 16px;padding:12px 0}.lines .keys li{display:block;border:0;padding:4px 0}.keys code{font-size:1rem;user-select:all;overflow-wrap:anywhere}.copy{display:block;margin:12px 0}.copy textarea{width:100%;box-sizing:border-box;font-family:monospace;font-size:.9rem;padding:12px;color:var(--text);background:var(--surface);border:1px solid rgba(127,127,127,.4);border-radius:var(--radius)}.hush{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
@media (max-width:640px){.lines li{grid-template-columns:64px 1fr auto}.lines img,.blank{width:64px;height:64px}.many{grid-column:1/-1}}
`
