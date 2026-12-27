package etsy

import (
	"math/big"
	"sort"
	"strings"
	"time"
)

// Month is what came in from Etsy in one month, before Etsy's fees.
type Month struct {
	Month  string `json:"month"` // YYYY-MM
	Orders int    `json:"orders"`
	// Amount is what buyers paid for things and their postage, less discounts
	// and what was given back; not the sales tax, which Etsy collects and pays
	Amount string `json:"amount"`
	// Last is the day of its last order, YYYY-MM-DD
	Last string `json:"last"`
}

// Sold is what an orders file says.
type Sold struct {
	Months   []Month  `json:"months"`
	Currency string   `json:"currency"`
	Total    string   `json:"total"`
	Orders   int      `json:"orders"`
	Missing  []string `json:"missing"`
	// Problem is why nothing can be made of it, or empty
	Problem string `json:"problem"`
	// Skipped is how many rows could not be read or were called off
	Skipped int `json:"skipped"`
}

var dayFormats = []string{"1/2/06", "1/2/2006", "2006-01-02", "Jan 2, 2006", "2 Jan, 2006", "2 Jan 2006", "January 2, 2006"}

// Orders adds an orders file up by month. It gives amounts alone: the
// buyers' names and addresses the file holds go nowhere.
func Orders(names []string, rows Rows) Sold {
	out := Sold{Months: []Month{}, Missing: []string{}, Total: "0.00"}
	c := columnsOf(names)
	date := []string{"saledate", "orderdate", "date"}
	value, total := []string{"ordervalue"}, []string{"ordertotal"}
	if !c.has(date...) {
		out.Missing = append(out.Missing, "sale date")
	}
	if !c.has(append(value, total...)...) {
		out.Missing = append(out.Missing, "order total")
	}
	if len(out.Missing) > 0 {
		return out
	}
	// a first part over 12 says that days come first in this file
	dayFirst := false
	for _, r := range rows {
		if a, _, ok := strings.Cut(c.get(r, date...), "/"); ok && len(a) == 2 && a > "12" {
			dayFirst = true
		}
	}
	sums, counts, all := map[string]*big.Rat{}, map[string]int{}, new(big.Rat)
	last := map[string]time.Time{}
	money := map[string]bool{}
	seen := map[string]bool{}
	for _, r := range rows {
		on, ok := day(c.get(r, date...), dayFirst)
		status := strings.ToLower(c.get(r, "status"))
		id := c.get(r, "orderid")
		if !ok || strings.Contains(status, "cancel") || id != "" && seen[id] {
			out.Skipped++
			continue
		}
		at := func(names ...string) *big.Rat { v, _ := amount(c.get(r, names...)); return v }
		sum := new(big.Rat)
		full, hasTotal := amount(c.get(r, total...))
		if v, has := amount(c.get(r, value...)); has {
			sum.Add(v, at("shipping"))
			sum.Sub(sum, abs(at("discountamount")))
			sum.Sub(sum, abs(at("shippingdiscount")))
		} else if hasTotal {
			sum.Sub(full, at("salestax"))
		} else {
			out.Skipped++
			continue
		}
		// what was given back since: the adjusted total is what was kept
		if kept, has := amount(c.get(r, "adjustedordertotal")); has && hasTotal && kept.Cmp(full) < 0 {
			sum.Sub(sum, new(big.Rat).Sub(full, kept))
		}
		if sum.Sign() < 0 {
			sum.SetInt64(0)
		}
		seen[id] = true
		if cur := strings.ToLower(c.get(r, "currency", "currencycode")); cur != "" {
			money[cur], out.Currency = true, cur
		}
		m := on.Format("2006-01")
		if sums[m] == nil {
			sums[m] = new(big.Rat)
		}
		sums[m].Add(sums[m], sum)
		counts[m]++
		if on.After(last[m]) {
			last[m] = on
		}
		all.Add(all, sum)
		out.Orders++
	}
	if len(money) > 1 {
		out.Problem = "its orders are in more than one currency: bring one currency at a time"
	} else if out.Orders == 0 {
		out.Problem = "it has no orders that can be read"
	}
	for m, s := range sums {
		out.Months = append(out.Months, Month{Month: m, Orders: counts[m], Amount: moneyOf(s), Last: last[m].Format("2006-01-02")})
	}
	sort.Slice(out.Months, func(i, j int) bool { return out.Months[i].Month < out.Months[j].Month })
	out.Total = moneyOf(all)
	return out
}

func abs(r *big.Rat) *big.Rat { return new(big.Rat).Abs(r) }

func day(s string, dayFirst bool) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if at, _, ok := strings.Cut(s, "T"); ok && len(at) == 10 {
		s = at
	}
	if dayFirst {
		if p := strings.Split(s, "/"); len(p) == 3 {
			s = p[1] + "/" + p[0] + "/" + p[2]
		}
	}
	for _, f := range dayFormats {
		if t, err := time.Parse(f, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
