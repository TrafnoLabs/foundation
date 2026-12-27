package books

import (
	"fmt"
	"math/big"
	"math/rand"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/decimal"
)

func cents(t *testing.T, s any) int64 {
	t.Helper()
	r, err := decimal.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	r.Mul(r, big.NewRat(100, 1))
	if !r.IsInt() {
		t.Fatalf("%v is not to the cent", s)
	}
	return r.Num().Int64()
}

func money(c int64) string { return decimal.String(big.NewRat(c, 100), 2) }

func TestSplitAPartPayment(t *testing.T) {
	inv := Invoice{ID: "i1", Lines: []Line{
		{Account: "4000", Amount: "1000.00", Tax: "82.50", TaxRate: "tx", TaxAccount: "2100", TaxPercent: "8.250"},
		{Account: "4900", Amount: "200.00", Tax: "0.00"},
		{Amount: "0.00"}}}
	parts, err := Split([]Invoice{inv}, []Money{
		{ID: "p2", Invoice: "i1", Date: "2027-01-03", Amount: "641.25", Created: "2027-01-03T10:00:00Z"},
		{ID: "p1", Invoice: "i1", Date: "2026-12-20", Amount: "641.25", Created: "2026-12-20T10:00:00Z"},
		{ID: "elsewhere", Invoice: "i9", Amount: "5.00"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, p := range parts {
		got += fmt.Sprintf("%s %s %s %s%% %s %s\n", p.ID, p.Kind, p.Type, p.Percent, p.Account, p.Amount)
	}
	want := `i1 invoice income 8.25% 4000 1000.00
i1 invoice income % 4900 200.00
i1 invoice tax 8.25% 2100 82.50
p1 payment income 8.25% 4000 500.00
p1 payment income % 4900 100.00
p1 payment tax 8.25% 2100 41.25
p2 payment income 8.25% 4000 500.00
p2 payment income % 4900 100.00
p2 payment tax 8.25% 2100 41.25
`
	if got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// Whatever is paid and credited, each payment's parts add up to it, none
// goes the other way, and an invoice settled in full gives back exactly what
// it was sent for.
func TestSplitAddsUp(t *testing.T) {
	r := rand.New(rand.NewSource(55))
	for n := range 500 {
		inv := Invoice{ID: "i"}
		var total int64
		for l := range 1 + r.Intn(6) {
			amount, tax := 1+r.Int63n(100000), int64(0)
			line := Line{Account: []string{"4000", "4100", "4900"}[r.Intn(3)], Amount: money(amount)}
			if r.Intn(2) == 0 {
				tax = amount * 7 / 100
				line.Tax, line.TaxRate, line.TaxAccount, line.TaxPercent = money(tax), []string{"a", "b"}[l%2], "2100", 7.0
			}
			total += amount + tax
			inv.Lines = append(inv.Lines, line)
		}
		var payments, credits []Money
		want := map[string]int64{}
		for left, i := total, 0; left > 0; i++ {
			a := 1 + r.Int63n(left)
			if i > 5 {
				a = left
			}
			left -= a
			m := Money{ID: fmt.Sprint("m", i), Invoice: "i", Amount: money(a), Created: fmt.Sprintf("2026-12-01T00:00:%02dZ", i)}
			want[m.ID] = a
			if r.Intn(4) == 0 {
				credits = append(credits, m)
			} else {
				payments = append(payments, m)
			}
		}
		parts, err := Split([]Invoice{inv}, payments, credits)
		if err != nil {
			t.Fatal(err)
		}
		sent, settled, by := map[string]int64{}, map[string]int64{}, map[string]int64{}
		for _, p := range parts {
			k, c := p.Type+p.Account+p.Rate, cents(t, p.Amount)
			if c < 0 {
				t.Fatalf("round %d: %+v goes the other way", n, p)
			}
			if p.Kind == Sent {
				sent[k] += c
			} else {
				settled[k] += c
				by[p.ID] += c
			}
		}
		if fmt.Sprint(sent) != fmt.Sprint(settled) || fmt.Sprint(by) != fmt.Sprint(want) {
			t.Fatalf("round %d: sent %v, settled %v; %v for %v", n, sent, settled, by, want)
		}
	}
}
