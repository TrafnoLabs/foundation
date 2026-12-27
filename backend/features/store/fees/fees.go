// Package fees works out what is left of a sale on Etsy and in a seller's own
// shop (forge 74e-2), from fees with where each was read and when. A model
// never works these out: it reads them here.
package fees

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/decimal"
)

// Checked is the day the fees below were read at their sources, and ReviewBy
// the day from which they may be out of date: read the sources again, change
// what changed, and move both.
const (
	Checked  = "2026-12-27"
	ReviewBy = "2027-06-27"
)

// Fee is one fee as its source gives it: a percentage of what it is taken
// from, a fixed amount, or both.
type Fee struct {
	Name    string
	Percent string
	Fixed   string
	Tax     bool   // whether the sales tax the buyer paid counts too
	Most    string // the most it takes from one order; empty for no limit
	Source  string
	URL     string
}

const (
	policy    = "Etsy's Fees & Payments Policy, last updated October 5, 2026"
	policyURL = "https://www.etsy.com/legal/fees/"
	stripeURL = "https://stripe.com/payments/pricing"
)

var (
	listing     = Fee{Name: "Listing", Fixed: "0.20", Source: policy, URL: policyURL}
	transaction = Fee{Name: "Transaction", Percent: "6.5", Source: policy, URL: policyURL}
	processing  = Fee{Name: "Card payment", Percent: "3", Fixed: "0.25", Tax: true, Source: "Etsy's help page on payment processing fees, for a bank account in the United States",
		URL: "https://help.etsy.com/hc/en-us/articles/115015628847-What-are-Payment-Processing-Fees-for-Selling-on-Etsy"}
	ad      = Fee{Name: "Offsite ad", Percent: "15", Most: "100.00", Source: policy, URL: policyURL}
	adLarge = Fee{Name: "Offsite ad", Percent: "12", Most: "100.00", Source: policy, URL: policyURL}
	card    = Fee{Name: "Card payment", Percent: "2.9", Fixed: "0.30", Tax: true, Source: "Stripe's prices, for cards from the United States", URL: stripeURL}
)

// Sale is one order of one thing.
type Sale struct {
	Price   string
	Postage string // what the buyer pays for posting; empty for none
	Tax     string // the sales tax the buyer pays; empty for none
	// Large says the shop sold for $10,000 or more on Etsy in a year, which
	// lowers what its offsite ads take and keeps them on
	Large bool
}

// Line is a fee of a sale.
type Line struct {
	Name   string `json:"name"`
	How    string `json:"how"`
	Amount string `json:"amount"`
	Source string `json:"source"`
	URL    string `json:"url"`
}

// Side is what is left of the sale in one place.
type Side struct {
	Fees  []Line `json:"fees"`
	Total string `json:"total"`
	Left  string `json:"left"`
}

// Comparison is a sale in both places.
type Comparison struct {
	Paid     string   `json:"paid"` // for the thing and its posting, without tax
	Etsy     Side     `json:"etsy"`
	EtsyAd   Side     `json:"etsyAd"` // when one of Etsy's ads elsewhere brought the buyer
	Own      Side     `json:"own"`
	More     string   `json:"more"` // how much more is left in the own shop than on Etsy
	Checked  string   `json:"checked"`
	ReviewBy string   `json:"reviewBy"`
	Stale    string   `json:"stale"` // why the fees may be out of date; empty while they are not
	Notes    []string `json:"notes"`
}

// Compare works a sale out as of today.
func Compare(s Sale, today time.Time) (Comparison, error) {
	price, err := amount("the price", s.Price)
	if err == nil && price.Sign() == 0 {
		err = errors.New("say the price, such as 24.00")
	}
	if err != nil {
		return Comparison{}, err
	}
	postage, err := amount("the postage", s.Postage)
	if err != nil {
		return Comparison{}, err
	}
	tax, err := amount("the sales tax", s.Tax)
	if err != nil {
		return Comparison{}, err
	}
	paid := new(big.Rat).Add(price, postage)
	left := map[string]*big.Rat{}
	side := func(name string, fees ...Fee) Side {
		total, out := new(big.Rat), Side{}
		for _, f := range fees {
			a, how := f.of(paid, tax)
			total.Add(total, a)
			out.Fees = append(out.Fees, Line{Name: f.Name, How: how, Amount: money(a), Source: f.Source, URL: f.URL})
		}
		left[name] = new(big.Rat).Sub(paid, total)
		out.Total, out.Left = money(total), money(left[name])
		return out
	}
	offsite, choice := ad, "You may turn these ads off."
	if s.Large {
		offsite, choice = adLarge, "A shop that sold for $10,000 in a year cannot turn these ads off."
	}
	c := Comparison{Paid: money(paid), Checked: Checked, ReviewBy: ReviewBy,
		Etsy: side("etsy", listing, transaction, processing), EtsyAd: side("ad", listing, transaction, processing, offsite), Own: side("own", card)}
	c.More = money(new(big.Rat).Sub(left["own"], left["etsy"]))
	if today.Format(time.DateOnly) >= ReviewBy {
		read, _ := time.Parse(time.DateOnly, Checked)
		c.Stale = "These fees were read on " + read.Format("January 2, 2006") + " and may have changed since. Look at their sources before you rely on them."
	}
	c.Notes = []string{
		"Etsy brings its own buyers. A new shop of your own has only the people you send to it, so more left of each sale does not mean more sales.",
		"Etsy takes the ad fee only when somebody buys after pressing one of its ads elsewhere. " + choice,
		"What Axiom costs you, what posting costs you and what the thing cost you to make are in neither.",
		"These are the fees of a seller in the United States paid in US dollars, by a buyer with a card from there.",
	}
	return c, nil
}

func amount(what, v string) (*big.Rat, error) {
	if v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "$")); v == "" {
		return new(big.Rat), nil
	}
	r, err := decimal.Parse(v)
	if err != nil || r.Sign() < 0 || r.Cmp(big.NewRat(1_000_000, 1)) > 0 {
		return nil, fmt.Errorf("%s is an amount such as 24.00", what)
	}
	return r, nil
}

// of is what the fee takes from a sale, to the cent, and how.
func (f Fee) of(paid, tax *big.Rat) (*big.Rat, string) {
	sum, how := new(big.Rat), []string{}
	if f.Percent != "" {
		base := new(big.Rat).Set(paid)
		if f.Tax {
			base.Add(base, tax)
		}
		sum.Mul(base, exact(f.Percent)).Quo(sum, big.NewRat(100, 1))
		how = append(how, f.Percent+"% of "+money(base))
	}
	if f.Fixed != "" {
		sum.Add(sum, exact(f.Fixed))
		how = append(how, f.Fixed)
	}
	sum = decimal.Round(sum, 2, decimal.HalfUp)
	says := strings.Join(how, " and ")
	if f.Most != "" && sum.Cmp(exact(f.Most)) > 0 {
		return exact(f.Most), says + ", at most " + f.Most
	}
	return sum, says
}

func exact(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		panic("fees: " + s + " is not a number") // a constant above, so a test catches it
	}
	return r
}

func money(r *big.Rat) string { return decimal.String(r, 2) }
