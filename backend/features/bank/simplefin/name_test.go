package simplefin

import "testing"

// A number at the end leaves the name; one elsewhere is never whole.
func TestNameOf(t *testing.T) {
	for in, want := range map[string]string{
		"Everyday Checking (4821)":    "Everyday Checking",
		"Checking ...4821":            "Checking",
		"Checking xxxx4821":           "Checking",
		"Amex 1234":                   "Amex",
		"Visa - 5555444433332222":     "Visa",
		"9900114821 Joint Checking":   "…4821 Joint Checking",
		"9900114821 Joint (77775555)": "…4821 Joint",
		"9900114821":                  "…4821",
		"Rainy day 2":                 "Rainy day 2",
	} {
		if got := nameOf(in); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}
