package storehtml

import (
	"bytes"
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/text/landinghtml"
	"golang.org/x/net/html"
)

var update = flag.Bool("update", false, "write the golden files again")

const base = "https://axiom.test/s/1/owls"

func site() Site {
	return Site{Name: "Owl & Thread", Home: base, Email: "hello@owls.test", Sitemap: base + "/sitemap.xml",
		Nav:      []Link{{"Everything", base + "/all"}, {"Prints", base + "/c/prints"}},
		Policies: []Link{{"Returns", base + "/policies/returns"}, {"Shipping", base + "/policies/shipping"}},
		Goods: func(s landinghtml.Section) (landinghtml.Shelf, bool) {
			if s.Collection == "gone" {
				return landinghtml.Shelf{}, false
			}
			return landinghtml.Shelf{Title: "Prints", Href: base + "/c/prints", Cards: cards()}, true
		}}
}

func cards() []landinghtml.Card {
	return []landinghtml.Card{{Title: "Owl print", Href: base + "/p/owl-print", Image: base + "/i/owl/f1?w=480", Alt: "A barn owl in ink", Price: "From $12.50"},
		{Title: "Mug", Href: base + "/p/mug", Price: "$18.00", Mark: "Sold out"}}
}

func print() Product {
	return Product{Title: "Owl print", Text: "A barn owl, *drawn by hand*.\n\n- 300 gsm paper\n- Signed", URL: base + "/p/owl-print", Kind: "physical", Currency: "usd",
		Pictures: []Picture{{base + "/i/owl/f1?w=480", base + "/i/owl/f1", "A barn owl in ink"}, {base + "/i/owl/f2?w=480", base + "/i/owl/f2", "The print in a frame"}},
		Options:  []string{"Size"}, Choices: []Choice{{Name: "A5", Price: "12.50", SKU: "OWL-A5"}, {Name: "A3", Price: "1240.00", Was: "1500", Sold: true}}, MadeIn: 3, Countries: []string{"US", "CA", "??"}}
}

// TestGolden draws each page and compares it with testdata/<name>.html
// (go test ./features/text/storehtml -update after a deliberate change).
func TestGolden(t *testing.T) {
	bad := print()
	bad.Title, bad.Text = `</script><script>alert(1)</script>`, "<img src=x onerror=alert(1)> [here](javascript:alert(1)) **ok**"
	bad.Pictures = []Picture{{Small: base + `/i/a/b?w=480`, Large: base + `/i/a/b`, Alt: `" onload="alert(1)`}}
	bad.Options, bad.Choices, bad.Kind = nil, []Choice{{Price: "5", Name: ""}}, "digital"
	hostile := site()
	hostile.Name = `<b onclick="x">Shop</b>`
	preview := site()
	preview.Preview = true
	sells := site()
	sells.Sells = true
	choose := print()
	choose.Choices = []Choice{{ID: "v1", Name: "A5", Price: "12.50"}, {ID: "v2", Name: "A4", Price: "18.00"}, {ID: "v3", Name: "A3", Price: "40.00", Sold: true}}
	full := Cart{Currency: "usd", Subtotal: "43.00", Tax: "3.55", TaxName: "Sales tax (Texas)", Total: "46.55", Place: "TX", Places: []Link{{"Texas", "TX"}, {"Utah", "UT"}},
		Later: []string{"You give the address it is sent to on the payment page."}, News: "Write to me about new prints", Ticks: true, Pays: true,
		Lines: []CartLine{{Variant: "v1", Title: "Owl print", Options: "A5", Href: base + "/p/owl-print", Image: base + "/i/owl/f1?w=480", Alt: "A barn owl in ink", Quantity: 2, Most: 3, Price: "12.50", Total: "25.00"},
			{Variant: "v9", Title: "Mug", Href: base + "/p/mug", Quantity: 1, Most: 1, Price: "18.00", Total: "18.00"}}}
	wrong := Cart{Currency: "usd", Subtotal: "5", Total: "5", Note: `<script>alert(1)</script>`, Lines: []CartLine{{Variant: `"><b>`, Title: `<i onclick="x">`, Quantity: 1, Most: 2, Price: "5", Total: "5", Wrong: "Sold out. Take it out to go on."}}}
	posted := full
	posted.Posts, posted.Places, posted.Place, posted.Later = true, []Link{{"Texas", "TX"}, {"United Kingdom", "in-GB"}}, "in-GB", nil
	posted.Tax, posted.TaxName, posted.Shipping, posted.ShippingName, posted.Total = "", "", "9.50", "Postage, Standard", "52.50"
	posted.Ways = []Way{{ID: "standard", Name: "Standard", Price: "9.50", Chosen: true}, {ID: "slow", Name: "Slow <boat>", Price: "0.00"}, {ID: "pickup", Name: "I collect it", Price: "0.00", Words: "The market in Austin, <b>Saturdays</b>."}}
	unsaid := full
	unsaid.Posts, unsaid.Place, unsaid.Tax, unsaid.TaxName, unsaid.Total, unsaid.Way, unsaid.Only = true, "", "", "", "43.00", "Say where it goes, to see what posting costs.", "standard"
	order := func(state string) Order {
		return Order{Number: 1042, State: state, Currency: "usd", Subtotal: "43.00", Shipping: "5.00", Discount: "0.00", Tax: "3.55", TaxName: "Sales tax (Texas)", Total: "51.55", Email: "p…@example.test", SentTo: "Austin, TX, US",
			Lines: []OrderLine{{Title: "Owl print", Options: "A5", Total: "25.00", Quantity: 2, Note: "Keep it *out of the sun*. <script>alert(1)</script>", After: "It is posted to you."}, {Title: "Mug", Total: "18.00", Quantity: 1, After: "It is posted to you."}}}
	}
	waiting := order("pending")
	waiting.Pay, waiting.Email, waiting.SentTo, waiting.Next = "https://checkout.stripe.test/c/1", "", "", base+"/o/abc?look=1"
	given := order("refunded")
	given.Back, given.Receipt = given.Total, base+"/o/abc/receipt"
	some := given
	some.State, some.Back = "partRefunded", "5.00"
	downloads := order("paid")
	downloads.SentTo, downloads.Shipping, downloads.Next = "", "0.00", base+"/o/abc?look=2"
	downloads.Lines = []OrderLine{
		{Title: "Owl pattern", Total: "9.00", Quantity: 1, Got: &Got{Until: "December 27, 2027", Files: []GotFile{{Name: "Pattern", Href: base + "/d/t/f1", Size: 5 << 20, Says: "You can download it 9 more times."}, {Name: `<i onclick="x">`, Size: 900, Says: "You have downloaded it as often as you can."}}, Ask: base + "/d/t/ask"}},
		{Title: "Owl counter", Total: "24.00", Quantity: 2, Got: &Got{Asked: true, Keys: []string{"OWL-1", "<b>OWL-2</b>"}, Owed: "One more is to come."}},
		{Title: "Owl widget", Total: "10.00", Quantity: 1, Got: &Got{Copy: `<script src="https://owls.test/w.js"></script></textarea>`}},
	}
	parcels := order("paid")
	parcels.Parcels = []Parcel{{Day: "December 28, 2026", Carrier: "USPS", Tracking: "9400<b>", Href: "https://tools.usps.com/go/TrackConfirmAction?tLabels=9400"}, {Carrier: "By hand"}}
	collect := order("paid")
	collect.SentTo, collect.Shipping, collect.Collect = "", "0.00", "The market in Austin.\nSaturdays, <b>9 to 1</b>."
	session := choose
	session.Title, session.Kind, session.Book, session.Minutes, session.Notice, session.Part = "Drawing lesson", "service", true, 45, 48, 25
	arranged := choose
	arranged.Title, arranged.Kind, arranged.Part = "A portrait of your owl", "service", 30
	timed := full
	timed.Lines = []CartLine{{Variant: "v1", Title: "Drawing lesson", Quantity: 1, Most: 1, Price: "20.00", Total: "20.00", Time: "Monday, January 4 at 9:00 AM, <b>Chicago</b>", Times: base + "/p/lesson/times?variant=v1", Rest: "This is a deposit of 25%. The rest, $60.00, comes as an invoice."},
		{Variant: "v2", Title: "Another", Quantity: 1, Most: 1, Price: "20.00", Total: "20.00", Times: base + "/p/another/times?variant=v2", Wrong: "Choose a time for it to go on."}}
	pickOne := Times{Title: "Drawing lesson, <i>One hour</i>", Lead: "It takes 45 minutes.", Back: base + "/p/lesson", Post: base + "/cart/add", Hidden: []Link{{"variant", "v1"}}, Zone: "UTC", Zones: []Link{{"Chicago", "America/Chicago"}, {"UTC", "UTC"}},
		Days: []Day{{"Monday, January 4", []Link{{"9:00 AM", "1:m"}, {"9:30 AM", "2:m"}}}, {"Tuesday, January 5", []Link{{"9:00 AM", "3:m"}}}}, Later: base + "/p/lesson/times?after=2027-01-05", Note: "That time was just taken. Choose another."}
	services := order("paid")
	services.SentTo, services.Shipping = "", "0.00"
	services.Lines = []OrderLine{
		{Title: "Drawing lesson", Total: "20.00", Quantity: 1, Service: &Service{Time: "Monday, January 4 at 9:00 AM", Says: NoticeWords(24), Move: base + "/o/a/time/1", Off: base + "/o/a/off/1", Rest: "The rest is $60.00 with its tax.", Pay: "https://checkout.stripe.test/r"}},
		{Title: "Late lesson", Total: "20.00", Quantity: 1, Service: &Service{Time: "Sunday, December 27 at 9:00 AM", Says: "It is too late to move it.", Off: base + "/o/a/off/2", Late: true}},
		{Title: "Lost lesson", Total: "20.00", Quantity: 1, Service: &Service{Says: "The time you chose was gone.", Move: base + "/o/a/time/3"}},
		{Title: "A portrait", Total: "20.00", Quantity: 1, Service: &Service{Asks: base + "/o/a/brief/4", Questions: []Question{{Q: "Which <owl>?"}, {Q: "By when?"}}}},
		{Title: "A sign", Total: "20.00", Quantity: 1, Service: &Service{Asks: base + "/o/a/brief/5", Told: true, Questions: []Question{{Q: "What does it say?", A: "</textarea><script>alert(1)</script>"}}}},
	}
	for name, res := range map[string]landinghtml.Result{
		"buy-time":        Page(sells, session),
		"buy-arranged":    Page(sells, arranged),
		"cart-time":       CartPage(sells, timed),
		"times":           TimesPage(sells, pickOne),
		"times-none":      TimesPage(sells, Times{Title: "Drawing lesson", Zone: "UTC", Zones: []Link{{"UTC", "UTC"}}, None: "There is no free time just now."}),
		"order-services":  OrderPage(sells, services),
		"buy":             Page(sells, choose),
		"cart":            CartPage(sells, full),
		"cart-empty":      CartPage(sells, Cart{}),
		"cart-post":       CartPage(sells, posted),
		"cart-where":      CartPage(sells, unsaid),
		"order-parcels":   OrderPage(sells, parcels),
		"order-collect":   OrderPage(sells, collect),
		"cart-wrong":      CartPage(sells, wrong),
		"pay":             PayPage(sells, Pay{Home: base, Order: "abc", Total: "43.55", Currency: "usd", Key: "pk_test_1", Secret: `cs_1"><script>alert(1)</script>`}),
		"order-waiting":   OrderPage(sells, waiting),
		"order-still":     OrderPage(sells, order("pending")),
		"order-paid":      OrderPage(sells, order("paid")),
		"order-dropped":   OrderPage(sells, order("dropped")),
		"order-refunded":  OrderPage(sells, given),
		"order-partly":    OrderPage(sells, some),
		"order-downloads": OrderPage(sells, downloads),
		"used-up":         UsedUp(sells, "This was downloaded as often as it may be.", &Got{Ask: base + "/d/t/ask"}),
		"home":            Home(site(), "Prints and mugs.", []landinghtml.Section{{Type: "hero", Title: "Owl & Thread", Text: "Things with owls on."}, {Type: "products", Title: "New"}, {Type: "collection", Collection: "prints"}, {Type: "collection", Collection: "gone"}}),
		"list":            Listing(site(), List{Title: "Prints", Text: "On paper.", URL: base + "/c/prints?page=2", Cards: cards(), Prev: base + "/c/prints", Next: base + "/c/prints?page=3", Page: 2}),
		"empty":           Listing(preview, List{Title: "Prints", URL: base + "/c/prints", Page: 1}),
		"product":         Page(site(), print()),
		"hostile":         Page(hostile, bad),
		"policy":          Policy(site(), "Returns", "Within 30 days.\n\n# How\nWrite to us.", base+"/policies/returns"),
		"message":         Message(site(), "Nothing here", "This page does not exist."),
	} {
		t.Run(name, func(t *testing.T) {
			wellFormed(t, res.HTML)
			if n := len(res.Problems); n != map[string]int{"home": 1}[name] {
				t.Errorf("problems: %v", res.Problems)
			}
			path := "testdata/" + name + ".html"
			if *update {
				if err := os.WriteFile(path, []byte(res.HTML), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run with -update)", err)
			}
			if !bytes.Equal(want, []byte(res.HTML)) {
				t.Errorf("%s differs from what is drawn now (run with -update after a deliberate change)", path)
			}
		})
	}
}

// A page that is one person's is never counted, listed or kept waiting for
// longer than it must be.
func TestPrivatePages(t *testing.T) {
	s := site()
	s.Sells, s.Script = true, "https://axiom.test/gtm/t.js"
	for name, page := range map[string]string{"cart": CartPage(s, Cart{}).HTML, "paid": OrderPage(s, Order{State: "paid"}).HTML, "pending": OrderPage(s, Order{State: "pending", Next: base + "/o/abc?look=1"}).HTML} {
		if strings.Contains(page, "gtm/t.js") || !strings.Contains(page, "noindex") {
			t.Errorf("%s is counted or listed", name)
		}
		if looks := strings.Contains(page, `http-equiv="refresh"`); looks != (name == "pending") {
			t.Errorf("%s looks again: %v", name, looks)
		}
	}
}

func TestMoney(t *testing.T) {
	for in, want := range map[[2]string]string{{"12.5", "usd"}: "$12.50", {"1240", "USD"}: "$1,240.00", {"999999.99", "gbp"}: "£999,999.99", {"40.00", "sek"}: "40.00 SEK", {"", "usd"}: ""} {
		if got := Money(in[0], in[1]); got != want {
			t.Errorf("%v: %q, want %q", in, got, want)
		}
	}
}

// wellFormed parses a page and holds it to what every shop page is: no
// script that runs, no event handler, one h1, a picture always with words,
// headings that skip no level.
func wellFormed(t *testing.T, page string) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	h1, level := 0, 1
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			attr := map[string]string{}
			for _, a := range n.Attr {
				attr[a.Key] = a.Val
				if strings.HasPrefix(a.Key, "on") || strings.HasPrefix(strings.ToLower(a.Val), "javascript:") {
					t.Errorf("<%s %s=%q>", n.Data, a.Key, a.Val)
				}
			}
			switch n.Data {
			case "script":
				if attr["type"] != "application/ld+json" && !strings.Contains(page, `id="pay"`) { // the payment page runs Stripe's, and one of its own that its policy names
					t.Errorf("a script: %v", attr)
				}
			case "img":
				if attr["alt"] == "" {
					t.Errorf("a picture without words: %v", attr["src"])
				}
			case "h1", "h2", "h3", "h4":
				l := int(n.Data[1] - '0')
				if l == 1 {
					h1++
				}
				if l > level+1 {
					t.Errorf("%s after h%d", n.Data, level)
				}
				level = l
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if h1 != 1 {
		t.Errorf("%d h1", h1)
	}
}
