package storehtml

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
)

// Services (forge 74c-3): the page a time is chosen on, and what a buyer
// does with a service on their order's page. Plain forms, as the cart is.

// Times is the page a time is chosen on.
type Times struct {
	Title string // of the product
	Lead  string // what choosing does
	Back  string // where the visitor came from
	Post  string // where the chosen time is sent
	// Hidden is sent with the time and with the zone, such as the variant.
	Hidden  []Link
	Zone    string // the IANA name times are shown in
	Zones   []Link // those to choose from: the title and the name
	Days    []Day
	Later   string // where later days are, or empty
	Earlier string
	Note    string
	None    string // what is said when there is no time at all
}

// Day is a day's free times.
type Day struct {
	Label string
	Times []Link // what is read, and what is sent
}

// TimesPage draws the times to choose from.
func TimesPage(s Site, t Times) landinghtml.Result {
	var b strings.Builder
	b.WriteString(`<section class="cart"><div class="wrap"><p class="small"><a href="` + esc(t.Back) + `">Back</a></p><h1>Choose a time</h1><p class="lead">` + esc(t.Title) + `</p>`)
	if t.Lead != "" {
		b.WriteString(`<p>` + esc(t.Lead) + `</p>`)
	}
	if t.Note != "" {
		b.WriteString(`<p class="note" role="status">` + esc(t.Note) + `</p>`)
	}
	b.WriteString(`<form class="zone" method="get">` + hidden(t.Hidden) + `<p class="field"><label for="zone">Times are shown in</label><select id="zone" name="zone">`)
	for _, z := range t.Zones {
		sel := ""
		if z.Href == t.Zone {
			sel = " selected"
		}
		b.WriteString(`<option value="` + esc(z.Href) + `"` + sel + `>` + esc(z.Title) + `</option>`)
	}
	b.WriteString(`</select> <button class="btn ghost">Show them</button></p></form>`)
	if len(t.Days) == 0 {
		b.WriteString(`<p class="note">` + esc(t.None) + `</p>`)
	} else {
		b.WriteString(`<form method="post" action="` + esc(t.Post) + `">` + hidden(t.Hidden) + `<input type="hidden" name="zone" value="` + esc(t.Zone) + `" />`)
		for i, d := range t.Days {
			id := "day" + strconv.Itoa(i)
			b.WriteString(`<fieldset class="day"><legend id="` + id + `">` + esc(d.Label) + `</legend><div>`)
			for _, x := range d.Times {
				b.WriteString(`<button class="btn ghost" name="at" value="` + esc(x.Href) + `">` + esc(x.Title) + `</button>`)
			}
			b.WriteString(`</div></fieldset>`)
		}
		b.WriteString(`</form>`)
	}
	if t.Later != "" || t.Earlier != "" {
		b.WriteString(`<nav class="pages" aria-label="More days">`)
		if t.Earlier != "" {
			b.WriteString(`<a class="btn ghost" rel="prev" href="` + esc(t.Earlier) + `">From the first day</a>`)
		}
		if t.Later != "" {
			b.WriteString(`<a class="btn ghost" rel="next" href="` + esc(t.Later) + `">Later days</a>`)
		}
		b.WriteString(`</nav>`)
	}
	b.WriteString("</div></section>\n")
	return s.private("Choose a time", "", b.String())
}

func hidden(l []Link) string {
	out := ""
	for _, x := range l {
		out += `<input type="hidden" name="` + esc(x.Title) + `" value="` + esc(x.Href) + `" />`
	}
	return out
}

// NoticeWords say until when a time can be moved or called off.
func NoticeWords(hours int) string {
	until := "it begins"
	if hours > 0 {
		until = Hours(hours) + " before it"
	}
	return "You can move it, or call it off and have your money back, until " + until + "."
}

// Hours are so many hours as people say them.
func Hours(n int) string {
	if n >= 48 && n%24 == 0 {
		return fmt.Sprintf("%d days", n/24)
	}
	return count(n, "hour")
}

// Service is what a buyer has of a service: its time, or what they are
// asked, and what is still to pay.
type Service struct {
	Time string // when it is, or empty
	Says string // what became of it, and until when it can change
	Move string // where another time is chosen, or empty
	Off  string // where it is called off, or empty
	Late bool   // calling it off is late: the shop decides about the money
	Asks string // where the answers are sent, or empty
	// Questions are what the shop asks, with what was answered.
	Questions []Question
	Told      bool // it was answered
	Rest      string
	Pay       string // where the rest is paid, once its invoice is there
}

// Question is one thing the shop asks, and its answer.
type Question struct{ Q, A string }

func (v *Service) draw(b *strings.Builder, title string) {
	if v == nil {
		return
	}
	if v.Time != "" {
		b.WriteString(`<p><strong>` + esc(v.Time) + `</strong></p>`)
	}
	if v.Says != "" {
		b.WriteString(`<p class="small">` + esc(v.Says) + `</p>`)
	}
	if v.Move != "" {
		word := "Move it"
		if v.Time == "" {
			word = "Choose another time"
		}
		b.WriteString(`<p class="actions"><a class="btn ghost" href="` + esc(v.Move) + `">` + word + `<span class="hush"> ` + esc(title) + `</span></a></p>`)
	}
	if v.Off != "" {
		// a second press on what opens, so that nobody calls it off by chance
		sure := "Your money comes back to your card."
		if v.Late {
			sure = "It is too late to have your money back by itself: the shop decides, and writes to you."
		}
		b.WriteString(`<details class="off"><summary>Call it off</summary><form method="post" action="` + esc(v.Off) + `"><p>` + sure + `</p><button class="btn">Yes, call it off</button></form></details>`)
	}
	if v.Asks != "" {
		draw := func() {
			b.WriteString(`<form class="brief" method="post" action="` + esc(v.Asks) + `">`)
			for i, q := range v.Questions {
				id := v.Asks[strings.LastIndex(v.Asks, "/")+1:] + "-" + strconv.Itoa(i)
				b.WriteString(`<p class="field"><label for="a` + esc(id) + `">` + esc(q.Q) + `</label><textarea id="a` + esc(id) + `" name="a" rows="4" maxlength="5000">` + "\n" + esc(q.A) + `</textarea></p>`)
			}
			b.WriteString(`<button class="btn">Send it to the shop</button></form>`)
		}
		if v.Told {
			b.WriteString(`<p>The shop has what you need, and writes to you.</p><details class="off"><summary>See or change what you sent</summary>`)
			draw()
			b.WriteString(`</details>`)
		} else {
			b.WriteString(`<p class="note">One thing to do: say what you need, so that the shop can begin.</p>`)
			draw()
		}
	}
	if v.Rest != "" {
		b.WriteString(`<p>` + esc(v.Rest) + `</p>`)
		if v.Pay != "" {
			b.WriteString(`<p class="actions"><a class="btn" href="` + esc(v.Pay) + `" rel="noreferrer">Pay the rest</a></p>`)
		}
	}
}

const timesCSS = `.day{border:0;margin:24px 0;padding:0}.day legend{padding:0;margin-bottom:8px;font-weight:600}.day div{display:flex;flex-wrap:wrap;gap:8px}.day .btn{min-width:110px;margin:0}.zone select{margin:0 8px 8px 0}
.off{margin:8px 0}.off summary{cursor:pointer;min-height:44px;display:flex;align-items:center;color:var(--accent);text-decoration:underline}.brief textarea{width:100%;box-sizing:border-box;font:inherit;padding:12px;color:var(--text);background:var(--bg);border:1px solid var(--muted);border-radius:var(--radius)}
`
