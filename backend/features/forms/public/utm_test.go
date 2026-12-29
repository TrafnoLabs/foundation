package public

import (
	"strings"
	"testing"
)

func TestUtmOf(t *testing.T) {
	got := utmOf(map[string]string{"utm_source": " blue\nsky ", "utm_campaign": strings.Repeat("é", 300), "utm_medium": "", "utm_other": "x", "from": "pricing"})
	if len(got) != 2 || got["source"] != "blue sky" || got["campaign"] != strings.Repeat("é", 100) {
		t.Fatalf("%v", got)
	}
	if n := len(utmOf(map[string]string{"from": "pricing"})); n != 0 {
		t.Fatalf("a link without a campaign gives %d", n)
	}
}
