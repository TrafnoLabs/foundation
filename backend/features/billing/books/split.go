// Package books works out which part of the money paid on an invoice is
// income, in which account, and which is sales tax at which rate (forge
// 55l-2): reports by the day money came in need it, and so does a credit
// note, which gives back a part of each.
package books

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"

	"github.com/SgtFlame/foundation/backend/features/decimal"
)

// Line is an invoice's line as billing keeps it.
type Line struct {
	Account    string `json:"account"`
	Amount     any    `json:"amount"`
	Tax        any    `json:"tax"`
	TaxRate    string `json:"taxRate"`
	TaxAccount string `json:"taxAccount"`
	TaxPercent any    `json:"taxPercent"`
}

// Invoice is what an invoice was sent for.
type Invoice struct {
	ID    string `json:"_id"`
	Lines []Line `json:"lines"`
}

// Money is a payment, or a credit note, on an invoice.
type Money struct {
	ID      string `json:"_id"`
	Invoice string `json:"invoice"`
	Date    string `json:"date"`
	Amount  any    `json:"amount"`
	Created string `json:"_createdAt"`
}

// The kinds of a Part.
const (
	Sent    = "invoice" // the invoice itself: what it was sent for
	Payment = "payment"
	Credit  = "credit"
)

// Part is the share of one account, at one tax rate, in an invoice or in
// the money on it.
type Part struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Invoice string `json:"invoice"`
	Date    string `json:"date"`
	Type    string `json:"type"` // income or tax
	Account string `json:"account"`
	Rate    string `json:"rate"` // the tax rate's id, empty for none
	Percent string `json:"percent"`
	Amount  string `json:"amount"`
}

type piece struct {
	Part
	amount *big.Rat
}

// defaults an invoice's line leaves out, as issuing it does
const (
	sales    = "4000"
	salesTax = "2100"
)

// pieces are what an invoice was sent for by type, account and rate, always
// in the same order, and their total.
func pieces(inv Invoice) ([]piece, *big.Rat, error) {
	by := map[string]*piece{}
	total := new(big.Rat)
	add := func(typ, account, rate, percent string, v any) error {
		a, err := decimal.Parse(v)
		if err != nil {
			return fmt.Errorf("invoice %s: %w", inv.ID, err)
		}
		if a.Sign() == 0 {
			return nil
		}
		k := typ + " " + account + " " + rate
		if by[k] == nil {
			by[k] = &piece{Part: Part{ID: inv.ID, Kind: Sent, Invoice: inv.ID, Type: typ, Account: account, Rate: rate, Percent: percent}, amount: new(big.Rat)}
		}
		by[k].amount.Add(by[k].amount, a)
		total.Add(total, a)
		return nil
	}
	for _, l := range inv.Lines {
		percent, err := decimal.Parse(l.TaxPercent)
		if err != nil {
			return nil, nil, fmt.Errorf("invoice %s: %w", inv.ID, err)
		}
		tax, err := decimal.Parse(l.Tax)
		if err != nil {
			return nil, nil, fmt.Errorf("invoice %s: %w", inv.ID, err)
		}
		rate, pct := l.TaxRate, decimal.Text(percent, 0)
		if tax.Sign() == 0 || l.TaxAccount == "" { // nothing was charged
			rate, pct = "", ""
		}
		if err := add("income", cmp.Or(l.Account, sales), rate, pct, l.Amount); err != nil {
			return nil, nil, err
		}
		if rate != "" || pct != "" {
			if err := add("tax", cmp.Or(l.TaxAccount, salesTax), rate, pct, l.Tax); err != nil {
				return nil, nil, err
			}
		}
	}
	list := make([]piece, 0, len(by))
	for _, p := range by {
		list = append(list, *p)
	}
	slices.SortFunc(list, func(a, b piece) int {
		return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.Account, b.Account), cmp.Compare(a.Rate, b.Rate))
	})
	return list, total, nil
}

// Split gives each invoice's own parts and those of every payment and credit
// note on it. The money on an invoice fills what is left of its parts evenly, in the
// order it was entered, so that a payment's parts add up to it
// to the cent, and those of an invoice settled in full to exactly what it was
// sent for, however many payments it took. More than an invoice was sent for
// settles nothing.
func Split(invoices []Invoice, payments, credits []Money) ([]Part, error) {
	type entry struct {
		Money
		kind string
	}
	on := map[string][]entry{}
	for _, m := range payments {
		on[m.Invoice] = append(on[m.Invoice], entry{m, Payment})
	}
	for _, m := range credits {
		on[m.Invoice] = append(on[m.Invoice], entry{m, Credit})
	}
	out := []Part{}
	for _, inv := range invoices {
		list, total, err := pieces(inv)
		if err != nil {
			return nil, err
		}
		for _, p := range list {
			p.Amount = decimal.String(p.amount, 2)
			out = append(out, p.Part)
		}
		if total.Sign() <= 0 {
			continue
		}
		entries := on[inv.ID]
		slices.SortStableFunc(entries, func(a, b entry) int { // one not entered yet comes last
			if (a.Created == "") != (b.Created == "") {
				return cmp.Compare(b.Created, a.Created)
			}
			return cmp.Or(cmp.Compare(a.Created, b.Created), cmp.Compare(a.ID, b.ID))
		})
		open := new(big.Rat).Set(total)
		left := make([]*big.Rat, len(list)) // of each part, not settled yet
		for i, p := range list {
			left[i] = new(big.Rat).Set(p.amount)
		}
		for _, e := range entries {
			amount, err := decimal.Parse(e.Amount)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", e.kind, e.ID, err)
			}
			if amount.Cmp(open) > 0 { // no command lets it be
				amount = new(big.Rat).Set(open)
			}
			if amount.Sign() <= 0 {
				continue
			}
			// Rounding the running sum, not each share, keeps their sum exact
			sum, given := new(big.Rat), new(big.Rat)
			for i, p := range list {
				sum.Add(sum, left[i])
				upTo := new(big.Rat).Mul(sum, amount)
				upTo = decimal.Round(upTo.Quo(upTo, open), 2, decimal.HalfUp)
				share := new(big.Rat).Sub(upTo, given)
				given = upTo
				if share.Sign() == 0 {
					continue
				}
				left[i].Sub(left[i], share)
				part := p.Part
				part.ID, part.Kind, part.Date, part.Amount = e.ID, e.kind, e.Date, decimal.String(share, 2)
				out = append(out, part)
			}
			open.Sub(open, amount)
		}
	}
	return out, nil
}

// read takes a value a graph passes, such as a list of records, as T.
func read[T any](v any) (T, error) {
	var t T
	b, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(b, &t)
	}
	return t, err
}
