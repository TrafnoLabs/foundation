package storepublic

import (
	"math/big"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
	"github.com/SgtFlame/foundation/backend/features/text/storehtml"
	"github.com/gin-gonic/gin"
)

// A cart is what its cookie says, and nothing a person typed into it can
// make it more: too many things, too many of one, or what is no id at all.
func TestCartCookie(t *testing.T) {
	c := cart{place: "TX", news: true}
	c.set("owl-1", 2)
	c.set("scarf-3", 99)
	c.set("owl-1", 3)
	if got := readCart(c.String()); got.String() != "TX~!owl-1:3.scarf-3:20" || got.of("owl-1") != 3 {
		t.Errorf("read back as %q", got.String())
	}
	c.set("owl-1", 0)
	if c.String() != "TX~!scarf-3:20" {
		t.Errorf("one taken out: %q", c.String())
	}
	sent := cart{place: "in-GB", way: "first-class", news: true}
	sent.set("owl-1", 1)
	if got := readCart(sent.String()); got.String() != "in-GB_first-class~!owl-1:1" || got.place != "in-GB" || got.way != "first-class" {
		t.Errorf("with a way it is read back as %q", got.String())
	}
	for raw, want := range map[string]string{
		"in-IR!a:1":                          "!a:1",
		"TX_<b>!a:1":                         "TX!a:1",
		"":                                   "!",
		"rubbish":                            "!",
		"!a:1.a:2":                           "!a:2",
		"!a:1:1800000000:u1":                 "!a:1:1800000000:u1",
		"!a:1:1800000000:<b>":                "!a:1",
		"!a:1:-5:u1.b:2:x":                   "!a:1.b:2",
		"!a:-4.b:0.c:x.d":                    "!",
		"!a b:1.<i>:2.ok:1":                  "!ok:1",
		"TEXAS!a:1":                          "!a:1",
		"OTHER!a:1":                          "OTHER!a:1",
		"!" + strings.Repeat("a", 65) + ":1": "!",
	} {
		if got := readCart(raw).String(); got != want {
			t.Errorf("%q is read as %q, want %q", raw, got, want)
		}
	}
	var many []string
	for i := range 100 {
		many = append(many, strings.Repeat("v", i/26+1)+string(rune('a'+i%26))+":1")
	}
	if n := len(readCart("!" + strings.Join(many, ".")).items); n != maxLines {
		t.Errorf("%d things in a cart, want %d", n, maxLines)
	}
}

// An open payment page is used again only while it is for just this cart
// and there is time left to pay on it.
func TestSameOrder(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	o := order{PayURL: "https://pay.test/1", ExpiresAt: "2026-12-27T12:20:00Z", Total: "12.50", Place: "TX", Way: &way{ID: "standard"}, Lines: []orderLine{{Variant: "a", Quantity: 1}}}
	p := priced{posted: true, cart: cart{place: "TX", way: "standard", items: []item{{variant: "a", quantity: 1}}}, page: storehtml.Cart{Total: "12.50"}}
	if !o.same(p, now) {
		t.Fatal("the same cart")
	}
	for what, change := range map[string]func(o *order, p *priced){
		"another quantity": func(_ *order, p *priced) { p.items = []item{{variant: "a", quantity: 2}} },
		"another thing":    func(_ *order, p *priced) { p.items = []item{{variant: "b", quantity: 1}} },
		"another price":    func(_ *order, p *priced) { p.page.Total = "13.00" },
		"another state":    func(_ *order, p *priced) { p.place = "OTHER" },
		"another way":      func(_ *order, p *priced) { p.way = "fast" },
		"collected now":    func(_ *order, p *priced) { p.way, p.posted = "pickup", false },
		"a time now": func(_ *order, p *priced) {
			p.items = []item{{variant: "a", quantity: 1, at: readPick("1800000000:u1")}}
		},
		"another time": func(o *order, p *priced) {
			o.Lines = []orderLine{{Variant: "a", Quantity: 1, Time: &booked{Rep: "u1", Start: "2027-01-15T08:00:00Z"}}}
			p.items = []item{{variant: "a", quantity: 1, at: readPick("1800003600:u1")}}
		},
		"the box ticked": func(_ *order, p *priced) { p.news = true },
		"no time left":   func(o *order, _ *priced) { o.ExpiresAt = "2026-12-27T12:01:00Z" },
		"no page":        func(o *order, _ *priced) { o.PayURL = "" },
	} {
		o, p := o, p
		if change(&o, &p); o.same(p, now) {
			t.Errorf("%s: the page is used again", what)
		}
	}
}

// Only the shop's own pages may send its forms.
func TestOurs(t *testing.T) {
	for _, x := range []struct {
		origin, site string
		want         bool
	}{{"", "", true}, {"https://axiom.test", "same-origin", true}, {"https://evil.test", "", false}, {"null", "", false}, {"", "cross-site", false}, {"", "same-site", false}} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "https://axiom.test/s/1/owls/cart", nil)
		if x.origin != "" {
			c.Request.Header.Set("Origin", x.origin)
		}
		if x.site != "" {
			c.Request.Header.Set("Sec-Fetch-Site", x.site)
		}
		if ours(c) != x.want {
			t.Errorf("from %q (%s) is ours: %v", x.origin, x.site, !x.want)
		}
	}
}

func TestCentsAndMasked(t *testing.T) {
	for in, want := range map[string]int64{"": 0, "12.50": 1250, "0.5": 50, "19999999.99": 1999999999} {
		if got, err := cents(in); err != nil || got != want {
			t.Errorf("%q is %d (%v), want %d", in, got, err, want)
		}
	}
	if _, err := cents("1.005"); err == nil {
		t.Error("half a cent was taken")
	}
	if got := masked("pat@example.test"); got != "p…@example.test" {
		t.Errorf("masked: %s", got)
	}
	seen := map[string]bool{}
	for range 100 {
		id := newOrderID()
		if !orderPattern.MatchString(id) || seen[id] {
			t.Fatalf("an order's id: %q", id)
		}
		seen[id] = true
	}
}

// Until its notice a time can be moved, and one that was lost at once.
func TestMoves(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	for _, x := range []struct {
		state, start string
		notice       float64
		want         bool
	}{{"booked", "2026-12-28T12:00:00Z", 24, true}, {"booked", "2026-12-28T11:59:00Z", 24, false}, {"booked", "2026-12-27T12:01:00Z", 0, true}, {"booked", "2026-12-27T11:59:00Z", 0, false}, {"held", "2027-12-28T12:00:00Z", 24, false}, {"off", "2027-12-28T12:00:00Z", 24, false}, {"lost", "2026-12-01T12:00:00Z", 24, true}} {
		if b := (&booked{State: x.state, Start: x.start, Notice: x.notice}); b.moves(now) != x.want {
			t.Errorf("%+v moves: %v", x, !x.want)
		}
	}
	if (*booked)(nil).moves(now) {
		t.Error("a line without a time moves")
	}
	if got := deposit(big.NewRat(333, 100), 50); got.Cmp(big.NewRat(167, 100)) != 0 {
		t.Errorf("half of 3.33 is %s", got.FloatString(4))
	}
	for _, z := range zones {
		if calendarbook.Zone(z.Href) == nil {
			t.Errorf("there is no zone %s", z.Href)
		}
	}
}
