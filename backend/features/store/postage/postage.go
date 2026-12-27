// Package postage works out what posting costs the buyer of a shop's order
// (forge 74c-2): the shop's zones of countries and states, each with its
// ways of posting, and whether buyers may collect it themselves. The cart,
// the order and the command that saves the zones all ask here, so what a
// buyer is shown is what they pay.
package postage

import (
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/decimal"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// Postage is a shop's zones, as storeShop.postage holds them.
type Postage struct {
	Zones  []Zone  `json:"zones"`
	Pickup *Pickup `json:"pickup,omitempty"`
}

// Zone is where some ways of posting go to: countries (GB), states (US-TX)
// and * for everywhere else the shop sells to. A state's own zone comes
// before its country's, and that before *.
type Zone struct {
	Name string   `json:"name"`
	To   []string `json:"to"`
	Ways []Way    `json:"ways"`
}

// Way is one way of posting: one price, or one for each weight. Free is the
// price of the goods it posts from which it costs nothing.
type Way struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Price string `json:"price,omitempty"`
	Steps []Step `json:"steps,omitempty"`
	Free  string `json:"free,omitempty"`
}

// Step is the price up to a weight in grams, that weight included.
type Step struct {
	UpTo  float64 `json:"upTo"`
	Price string  `json:"price"`
}

// Pickup is collecting an order from the shop, which costs nothing. Its
// sales tax is that of the state it is collected in.
type Pickup struct {
	On    bool   `json:"on"`
	Words string `json:"words,omitempty"` // where and when
	State string `json:"state,omitempty"` // two letters
}

// Offer is a way an order can go, with its price.
type Offer struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Price string `json:"price"`
}

const (
	PickupID  = "pickup"
	Elsewhere = "OTHER" // a buyer in none of the places offered

	abroad   = "in-" // before a country's letters in a buyer's place, since GA is Georgia and Gabon
	maxZones = 20
	maxWays  = 6
	maxSteps = 20
)

var (
	money  = regexp.MustCompile(`^[0-9]{1,6}([.][0-9]{1,2})?$`)
	letter = regexp.MustCompile(`^[A-Z]{2}$`)
	// Stripe takes no address there, but for Puerto Rico, which is a state here
	refused = []string{"AS", "CX", "CC", "CU", "HM", "IR", "KP", "MH", "FM", "NF", "MP", "PW", "SD", "SY", "UM", "VI", "CP", "DG", "EA", "IC", "EZ", "UN", "PR"}
	names   = display.Regions(language.English)
)

// Country is a country's name, or empty for what is not one a buyer can
// give an address in.
func Country(code string) string {
	if !letter.MatchString(code) || slices.Contains(refused, code) {
		return ""
	}
	r, err := language.ParseRegion(code)
	if err != nil || !r.IsCountry() || r.Canonicalize().String() != code { // UK is GB, and DD is no more
		return ""
	}
	return names.Name(r)
}

// Any is whether the shop said how what it posts reaches a buyer.
func (p Postage) Any() bool { return len(p.Zones) > 0 || p.Collects() }

// Collects is whether buyers may collect.
func (p Postage) Collects() bool { return p.Pickup != nil && p.Pickup.On }

// Check puts a shop's zones in order, and tells what is wrong with them.
func Check(p Postage) (Postage, string) {
	out := Postage{Zones: []Zone{}}
	if len(p.Zones) > maxZones {
		return p, fmt.Sprintf("there are at most %d zones", maxZones)
	}
	had := map[string]string{}
	for i, z := range p.Zones {
		n := Zone{Name: strings.TrimSpace(z.Name), To: []string{}, Ways: []Way{}}
		if n.Name == "" {
			n.Name = fmt.Sprintf("Zone %d", i+1)
		}
		for _, t := range z.To {
			t = strings.ToUpper(strings.TrimSpace(t))
			state, us := strings.CutPrefix(t, "US-")
			switch {
			case t == "" || slices.Contains(n.To, t):
				continue
			case us && States[state] == "":
				return p, n.Name + " names " + t + ", which is no state: Texas is US-TX"
			case !us && t != "*" && Country(t) == "":
				return p, n.Name + " names " + t + ", which is no country a buyer can give an address in: the United Kingdom is GB"
			case had[t] != "":
				return p, called(t) + " is in " + had[t] + " and in " + n.Name + ": keep it in one"
			}
			had[t] = n.Name
			n.To = append(n.To, t)
		}
		if len(n.To) == 0 {
			return p, "say where " + n.Name + " is: the countries or states in it"
		}
		if len(z.Ways) == 0 {
			return p, n.Name + " needs a way of posting with a price"
		}
		if len(z.Ways) > maxWays {
			return p, fmt.Sprintf("%s has more than %d ways of posting", n.Name, maxWays)
		}
		for _, w := range z.Ways {
			made, wrong := w.check(n.Name)
			if wrong != "" {
				return p, wrong
			}
			if slices.ContainsFunc(n.Ways, func(o Way) bool { return o.ID == made.ID }) {
				return p, n.Name + " has two ways called " + made.Name
			}
			n.Ways = append(n.Ways, made)
		}
		out.Zones = append(out.Zones, n)
	}
	if c := p.Pickup; c != nil {
		out.Pickup = &Pickup{On: c.On, Words: strings.TrimSpace(c.Words), State: strings.ToUpper(strings.TrimSpace(c.State))}
		switch {
		case out.Pickup.State != "" && States[out.Pickup.State] == "":
			return p, "the state an order is collected in is two letters, such as TX"
		case c.On && out.Pickup.Words == "":
			return p, "say where and when an order can be collected"
		case len(out.Pickup.Words) > 500:
			return p, "say where to collect in at most 500 characters"
		}
	}
	return out, ""
}

func (w Way) check(zone string) (Way, string) {
	out := Way{Name: strings.TrimSpace(w.Name), Free: strings.TrimSpace(w.Free)}
	if out.Name == "" {
		out.Name = "Standard"
	}
	if len([]rune(out.Name)) > 60 {
		return w, "call a way of posting something shorter: at most 60 characters"
	}
	if out.ID = slug(out.Name); out.ID == "" || out.ID == PickupID {
		return w, "call the way " + out.Name + " in " + zone + " something else"
	}
	of := out.Name + " in " + zone
	if out.Free != "" && !money.MatchString(out.Free) {
		return w, "what " + of + " is free from is an amount, such as 50.00"
	}
	if len(w.Steps) == 0 {
		if out.Price = strings.TrimSpace(w.Price); !money.MatchString(out.Price) {
			return w, of + " needs a price, such as 5.00; 0 when it is free"
		}
		return out, ""
	}
	if len(w.Steps) > maxSteps {
		return w, fmt.Sprintf("%s has more than %d weights", of, maxSteps)
	}
	out.Steps = slices.Clone(w.Steps)
	slices.SortStableFunc(out.Steps, func(a, b Step) int {
		switch {
		case a.UpTo < b.UpTo:
			return -1
		case a.UpTo > b.UpTo:
			return 1
		}
		return 0
	})
	for i, s := range out.Steps {
		if out.Steps[i].Price = strings.TrimSpace(s.Price); !money.MatchString(out.Steps[i].Price) || s.UpTo <= 0 {
			return w, "each weight of " + of + " needs a weight and a price"
		}
		if i > 0 && s.UpTo == out.Steps[i-1].UpTo {
			return w, of + " has two prices for one weight"
		}
	}
	return out, ""
}

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	out := b.String()
	return strings.Trim(out[:min(len(out), 40)], "-")
}

func called(to string) string {
	if to == "*" {
		return "Everywhere else"
	}
	if s, ok := strings.CutPrefix(to, "US-"); ok {
		return States[s]
	}
	return Country(to)
}

// Split is a buyer's place, TX or in-GB, as a country and a state; both
// empty for what names none.
func Split(place string) (country, state string) {
	if c, ok := strings.CutPrefix(place, abroad); ok && Country(c) != "" {
		return c, ""
	}
	if States[place] != "" {
		return "US", place
	}
	return "", ""
}

// Named is a place as people say it, or empty for what names none.
func Named(place string) string {
	if c, s := Split(place); s != "" {
		return States[s]
	} else if c != "" {
		return Country(c)
	}
	return ""
}

// the is a place inside a sentence.
func the(place string) string {
	n := Named(place)
	if strings.HasPrefix(n, "United ") || strings.HasPrefix(n, "District ") || slices.Contains([]string{"Bahamas", "Netherlands", "Philippines"}, n) {
		return "the " + n
	}
	return n
}

// zone is the zone a place is in, or nil.
func (p Postage) zone(place string, sells []string) *Zone {
	country, state := Split(place)
	if country == "" {
		return nil
	}
	for _, want := range []string{"US-" + state, country, "*"} {
		if want == "*" && !slices.Contains(sells, country) {
			return nil
		}
		for i := range p.Zones {
			if slices.Contains(p.Zones[i].To, want) {
				return &p.Zones[i]
			}
		}
	}
	return nil
}

// Places are where the shop posts to, for a buyer to choose from: states
// one by one and countries whole, sells being the countries it sells to.
func (p Postage) Places(sells []string) []string {
	var out []string
	add := func(place string) {
		if !slices.Contains(out, place) {
			out = append(out, place)
		}
	}
	country := func(c string) {
		if c != "US" {
			if Country(c) != "" {
				add(abroad + c)
			}
			return
		}
		for s := range States {
			add(s)
		}
	}
	for _, z := range p.Zones {
		for _, t := range z.To {
			if s, ok := strings.CutPrefix(t, "US-"); ok {
				add(s)
			} else if t != "*" {
				country(t)
			} else {
				for _, c := range sells {
					country(c)
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		if x, y := strings.HasPrefix(a, abroad), strings.HasPrefix(b, abroad); x != y {
			if y {
				return -1
			}
			return 1
		}
		return strings.Compare(Named(a), Named(b))
	})
	return out
}

// Offers are the ways an order of so many grams, with goods for so much,
// can go to a place, collecting it last. Without any, or without one that
// is posted, wrong says why.
func (p Postage) Offers(place string, sells []string, grams float64, goods *big.Rat) (out []Offer, wrong string) {
	out = []Offer{}
	z := p.zone(place, sells)
	switch {
	case place == "" && len(p.Zones) > 0:
		wrong = "Say where it goes, to see what posting costs."
	case z == nil && len(p.Zones) > 0:
		if wrong = "The shop does not post to " + the(place) + "."; Named(place) == "" {
			wrong = "The shop does not post there."
		}
	case z == nil && !p.Collects():
		wrong = "The shop has not said yet what posting costs."
	}
	if z != nil {
		for _, w := range z.Ways {
			if price, ok := w.price(grams, goods); ok {
				out = append(out, Offer{ID: w.ID, Name: w.Name, Price: price})
			}
		}
		if len(out) == 0 {
			wrong = "This is more than the shop posts to " + the(place) + " in one parcel. Take something out, or write to the shop."
		}
	}
	if p.Collects() {
		out = append(out, Offer{ID: PickupID, Name: "I collect it", Price: "0.00"})
	}
	return out, wrong
}

// Choose is the offer with an id, or for none the first; but nobody is sent
// to collect who did not ask to, unless that is all the shop does.
func (p Postage) Choose(offers []Offer, id string) *Offer {
	for i, o := range offers {
		if o.ID == id || id == "" && (o.ID != PickupID || len(p.Zones) == 0) {
			return &offers[i]
		}
	}
	return nil
}

func (w Way) price(grams float64, goods *big.Rat) (string, bool) {
	price := w.Price
	if len(w.Steps) > 0 {
		i := slices.IndexFunc(w.Steps, func(s Step) bool { return grams <= s.UpTo })
		if i < 0 {
			return "", false
		}
		price = w.Steps[i].Price
	}
	if w.Free != "" {
		if from, err := decimal.Parse(w.Free); err == nil && goods != nil && goods.Cmp(from) >= 0 {
			price = "0"
		}
	}
	d, err := decimal.Parse(price)
	if err != nil {
		return "", false
	}
	return decimal.String(d, 2), true
}
