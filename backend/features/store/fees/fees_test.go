package fees

import (
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

// Worked by hand from the sources, each fee rounded to the cent.
func TestCompare(t *testing.T) {
	for _, c := range []struct {
		name                           string
		s                              Sale
		paid, etsy, etsyLeft, ad, left string
	}{
		// 0.20; 6.5% of 29 is 1.885, so 1.89; 3% of 29 is 0.87, and 0.25: 1.12. An ad: 15% of 29 is 4.35.
		// Own: 2.9% of 29 is 0.841, and 0.30: 1.14
		{"a print and its posting", Sale{Price: "24.00", Postage: "5.00"}, "29.00", "3.21", "25.79", "21.44", "27.86"},
		// 0.20; 0.325, so 0.33; 0.15 and 0.25: 0.40. An ad: 0.75. Own: 0.145 and 0.30: 0.445, so 0.45
		{"a small download", Sale{Price: "5"}, "5.00", "0.93", "4.07", "3.32", "4.55"},
		// The card takes its share of the tax too. 0.20; 6.50; 3% of 108.25 is 3.2475, and 0.25: 3.50. An ad at
		// 12%: 12.00. Own: 2.9% of 108.25 is 3.13925, and 0.30: 3.44
		{"with tax, a large shop", Sale{Price: "$100.00", Tax: "8.25", Large: true}, "100.00", "10.20", "89.80", "77.80", "96.56"},
		// An ad takes at most 100. 0.20; 65.00; 30.25. Own: 29.30
		{"something dear", Sale{Price: "1000"}, "1000.00", "95.45", "904.55", "804.55", "970.70"},
	} {
		got, err := Compare(c.s, now)
		if err != nil {
			t.Fatal(c.name, err)
		}
		if got.Paid != c.paid || got.Etsy.Total != c.etsy || got.Etsy.Left != c.etsyLeft || got.EtsyAd.Left != c.ad || got.Own.Left != c.left {
			t.Errorf("%s: %+v", c.name, got)
		}
		for _, l := range append(got.EtsyAd.Fees, got.Own.Fees...) {
			if l.Source == "" || !strings.HasPrefix(l.URL, "https://") || l.How == "" {
				t.Errorf("%s: %+v has no source", c.name, l)
			}
		}
		if got.Stale != "" || !strings.Contains(got.Notes[0], "brings its own buyers") {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestStaleAndWrong(t *testing.T) {
	got, err := Compare(Sale{Price: "24"}, time.Date(2027, 6, 27, 0, 0, 0, 0, time.UTC))
	if err != nil || !strings.Contains(got.Stale, "December 27, 2026") {
		t.Fatal(got.Stale, err)
	}
	for _, s := range []Sale{{}, {Price: "0"}, {Price: "-1"}, {Price: "lots"}, {Price: "24", Postage: "x"}} {
		if _, err := Compare(s, now); err == nil {
			t.Error(s, "was worked out")
		}
	}
}
