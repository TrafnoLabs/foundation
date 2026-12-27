package postage

import (
	"math/big"
	"slices"
	"testing"
)

func shop(t *testing.T) Postage {
	t.Helper()
	p, wrong := Check(Postage{Zones: []Zone{
		{Name: "Near", To: []string{"us-tx", "US-OK"}, Ways: []Way{{Name: "Standard", Price: "4.00", Free: "50"}}},
		{Name: "America", To: []string{"US"}, Ways: []Way{{Name: "Standard", Steps: []Step{{UpTo: 1000, Price: "9.00"}, {UpTo: 500, Price: "5.50"}}}, {Name: "Next day!", Price: "25"}}},
		{Name: "The rest", To: []string{"*"}, Ways: []Way{{Name: "Air mail", Steps: []Step{{UpTo: 2000, Price: "18"}}}}},
	}, Pickup: &Pickup{On: true, Words: "The studio, Saturdays", State: "tx"}})
	if wrong != "" {
		t.Fatal(wrong)
	}
	return p
}

func TestOffers(t *testing.T) {
	p := shop(t)
	sells := []string{"US", "GB"}
	for _, c := range []struct {
		place string
		grams float64
		goods int64
		want  []string
		wrong string
	}{
		{"TX", 9000, 49, []string{"standard 4.00", "pickup 0.00"}, ""},
		{"TX", 1, 50, []string{"standard 0.00", "pickup 0.00"}, ""},
		{"UT", 500, 1, []string{"standard 5.50", "next-day 25.00", "pickup 0.00"}, ""}, // exactly on a step
		{"UT", 501, 1, []string{"standard 9.00", "next-day 25.00", "pickup 0.00"}, ""},
		{"UT", 1001, 1, []string{"next-day 25.00", "pickup 0.00"}, ""},
		{"in-GB", 2000, 1, []string{"air-mail 18.00", "pickup 0.00"}, ""},
		{"in-GB", 2001, 1, []string{"pickup 0.00"}, "This is more than the shop posts to the United Kingdom in one parcel. Take something out, or write to the shop."},
		{"in-FR", 1, 1, []string{"pickup 0.00"}, "The shop does not post to France."},
		{"OTHER", 1, 1, []string{"pickup 0.00"}, "The shop does not post there."},
		{"", 1, 1, []string{"pickup 0.00"}, "Say where it goes, to see what posting costs."},
	} {
		got, wrong := p.Offers(c.place, sells, c.grams, big.NewRat(c.goods, 1))
		var said []string
		for _, o := range got {
			said = append(said, o.ID+" "+o.Price)
		}
		if !slices.Equal(said, c.want) || wrong != c.wrong {
			t.Errorf("%s, %v g, %d: %v %q", c.place, c.grams, c.goods, said, wrong)
		}
	}
	if got, wrong := (Postage{}).Offers("TX", sells, 1, nil); len(got) != 0 || wrong == "" {
		t.Error("a shop that said nothing offers", got, wrong)
	}
}

func TestPlaces(t *testing.T) {
	got := shop(t).Places([]string{"US", "GB", "FR"})
	if len(got) != len(States)+2 || got[0] != "AL" || got[len(got)-2] != "in-FR" || got[len(got)-1] != "in-GB" {
		t.Error(got)
	}
	near := Postage{Zones: []Zone{{To: []string{"US-TX", "CA"}}}}
	if got := near.Places(nil); !slices.Equal(got, []string{"TX", "in-CA"}) {
		t.Error("Texas and Canada are", got)
	}
}

func TestCheck(t *testing.T) {
	way := []Way{{Name: "Post", Price: "1"}}
	for _, c := range []struct {
		zones  []Zone
		pickup *Pickup
	}{
		{[]Zone{{Name: "A", To: []string{"US-ZZ"}, Ways: way}}, nil},
		{[]Zone{{Name: "A", To: []string{"XX"}, Ways: way}}, nil},
		{[]Zone{{Name: "A", To: []string{"CU"}, Ways: way}}, nil}, // Stripe takes no address there
		{[]Zone{{Name: "A", Ways: way}}, nil},
		{[]Zone{{Name: "A", To: []string{"US"}}}, nil},
		{[]Zone{{Name: "A", To: []string{"US"}, Ways: way}, {Name: "B", To: []string{"us"}, Ways: way}}, nil},
		{[]Zone{{Name: "A", To: []string{"US"}, Ways: []Way{{Name: "Post", Price: "1"}, {Name: "post", Price: "2"}}}}, nil},
		{[]Zone{{Name: "A", To: []string{"US"}, Ways: []Way{{Name: "Post"}}}}, nil},
		{[]Zone{{Name: "A", To: []string{"US"}, Ways: []Way{{Name: "Post", Steps: []Step{{UpTo: 0, Price: "1"}}}}}}, nil},
		{[]Zone{{Name: "A", To: []string{"US"}, Ways: []Way{{Name: "Pickup", Price: "1"}}}}, nil},
		{nil, &Pickup{On: true}},
	} {
		if _, wrong := Check(Postage{Zones: c.zones, Pickup: c.pickup}); wrong == "" {
			t.Errorf("%+v %+v is let through", c.zones, c.pickup)
		}
	}
}

// Nobody is sent to collect an order who did not ask to.
func TestChoose(t *testing.T) {
	zones, only := Postage{Zones: []Zone{{}}}, Postage{}
	offers := []Offer{{ID: "slow"}, {ID: "fast"}, {ID: PickupID}}
	for _, c := range []struct {
		p      Postage
		offers []Offer
		id     string
		want   string
	}{{zones, offers, "", "slow"}, {zones, offers, "fast", "fast"}, {zones, offers, PickupID, PickupID}, {zones, offers, "gone", ""}, {zones, offers[2:], "", ""}, {only, offers[2:], "", PickupID}, {zones, nil, "", ""}} {
		got := ""
		if o := c.p.Choose(c.offers, c.id); o != nil {
			got = o.ID
		}
		if got != c.want {
			t.Errorf("%q of %v chooses %q, want %q", c.id, c.offers, got, c.want)
		}
	}
}

func TestCountry(t *testing.T) {
	for code, want := range map[string]string{"GB": "United Kingdom", "US": "United States", "XK": "Kosovo", "UK": "", "PR": "", "DD": "", "EU": "", "UN": "", "IC": "", "CU": "", "TX": "", "gb": ""} {
		if got := Country(code); got != want {
			t.Errorf("%s is %q, not %q", code, got, want)
		}
	}
}
