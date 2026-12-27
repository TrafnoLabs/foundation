package statement

import (
	"math/big"

	"github.com/SgtFlame/foundation/backend/features/decimal"
)

// Sums are what a month's check is worked out from: sums of the account's
// lines and of its ledger, above zero for money in. An entry's day is the
// one it has in the books, a line's the bank's.
type Sums struct {
	Ledger  any `json:"ledger"`  // the ledger to the end of the month
	Lines   any `json:"lines"`   // every line to the end of the month
	Month   any `json:"month"`   // every line of the month itself
	Open    any `json:"open"`    // of those to the end, the ones not matched
	Ignored any `json:"ignored"` // and the ones left out
	Later   any `json:"later"`   // matched lines to the end whose entry is after it
	Earlier any `json:"earlier"` // matched lines after the end whose entry is before it
	// Before is the ledger before the first line ever, BeforeMatched the
	// lines matched to an entry of that time
	Before        any `json:"before"`
	BeforeMatched any `json:"beforeMatched"`
	// Closing is what the bank says the account held at the end of the
	// month, nil when nobody has said. Known is what it held before the
	// first line, when a file says so, with KnownLines zero; else at the end
	// of the earliest month somebody has, with KnownLines the lines to its
	// end.
	Closing    any `json:"closing"`
	Known      any `json:"known"`
	KnownLines any `json:"knownLines"`
}

// Result is a month's check. Difference is Closing less Ledger, and is
// always the sum of Start, Missing, Open, Ignored and Later, less Earlier
// and Extra.
type Result struct {
	Known      bool   `json:"known"` // a balance of the bank's is known, so there is something to check against
	Opening    string `json:"opening"`
	Lines      string `json:"lines"`
	Closing    string `json:"closing"`
	Worked     bool   `json:"worked"` // Closing is worked out from the lines, not said by the bank
	Ledger     string `json:"ledger"`
	Difference string `json:"difference"`
	Agrees     bool   `json:"agrees"`

	Start   string `json:"start"`   // held before the first line and not in the books
	Missing string `json:"missing"` // the bank's closing has it, no line does
	Open    string `json:"open"`
	Ignored string `json:"ignored"`
	Later   string `json:"later"`
	Earlier string `json:"earlier"`
	Extra   string `json:"extra"` // in the books since the first line, on no line
}

// Check compares the bank with the books at the end of a month and says
// what every cent of the difference is.
func Check(s Sums) (Result, error) {
	var err error
	get := func(v any) *big.Rat {
		r, e := decimal.Parse(v)
		if e != nil && err == nil {
			err = e
		}
		if r == nil {
			r = new(big.Rat)
		}
		return r
	}
	add := func(v ...*big.Rat) *big.Rat {
		t := new(big.Rat)
		for _, x := range v {
			t.Add(t, x)
		}
		return t
	}
	neg := func(r *big.Rat) *big.Rat { return new(big.Rat).Neg(r) }
	ledger, lines, open, ignored, later, earlier := get(s.Ledger), get(s.Lines), get(s.Open), get(s.Ignored), get(s.Later), get(s.Earlier)
	before := add(get(s.Before), neg(get(s.BeforeMatched)))
	// What is in the books to the end: the lines matched within it, the
	// ones matched from after it, what was there before the first line, and
	// the rest
	both := add(lines, neg(open), neg(ignored), neg(later))
	extra := add(ledger, neg(both), neg(earlier), neg(before))
	known := s.Known != nil
	var began, closing, missing = new(big.Rat), new(big.Rat), new(big.Rat)
	if known {
		began = add(get(s.Known), neg(get(s.KnownLines)))
		closing = add(began, lines)
		if s.Closing != nil {
			missing = add(get(s.Closing), neg(closing))
			closing = get(s.Closing)
		}
	}
	if err != nil {
		return Result{}, err
	}
	t := func(r *big.Rat) string { return decimal.String(r, 2) }
	out := Result{Known: known, Lines: t(get(s.Month)), Ledger: t(ledger), Open: t(open), Ignored: t(ignored), Later: t(later), Earlier: t(earlier), Extra: t(extra),
		Opening: "0.00", Closing: "0.00", Difference: "0.00", Start: "0.00", Missing: "0.00"}
	if known {
		diff := add(closing, neg(ledger))
		out.Opening, out.Closing, out.Worked = t(add(closing, neg(missing), neg(get(s.Month)))), t(closing), s.Closing == nil
		out.Difference, out.Agrees = t(diff), diff.Sign() == 0
		out.Start, out.Missing = t(add(began, neg(before))), t(missing)
	}
	return out, nil
}
