package amounts_test

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features/ai/amounts"
)

func TestText(t *testing.T) {
	for _, c := range []struct {
		usd            float64
		money, credits string
	}{
		{0, "$0.00", "0 credits"},
		{0.01, "$0.01", "1 credit"},
		{1.255, "$1.25", "125.5 credits"},
		{5, "$5.00", "500 credits"},
		{0.0042, "$0.0042", "0.4 credits"},
		{0.00001, "less than $0.0001", "less than 0.1 credits"},
		{-2, "-$2.00", "-200 credits"},
	} {
		if m, cr := amounts.Text(c.usd, false), amounts.Text(c.usd, true); m != c.money || cr != c.credits {
			t.Errorf("%v is %q and %q, not %q and %q", c.usd, m, cr, c.money, c.credits)
		}
	}
	if s := amounts.Of(0.42, 5, true); s != "42 of 500 credits" {
		t.Error(s)
	}
	if s := amounts.Of(0.42, 5, false); s != "$0.42 of $5.00" {
		t.Error(s)
	}
}
