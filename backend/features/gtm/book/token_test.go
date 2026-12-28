package gtmbook

import (
	"testing"

	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
)

func TestToken(t *testing.T) {
	k := []byte("0123456789abcdef0123456789abcdef")
	tok, err := Make(k, 7, "page_1")
	if err != nil {
		t.Fatal(err)
	}
	if tenant, ok := TenantOf(tok); !ok || tenant != 7 {
		t.Fatalf("tenant of %s: %d %v", tok, tenant, ok)
	}
	tenant, page, err := Parse(k, tok)
	if err != nil || tenant != 7 || page != "page_1" {
		t.Fatalf("parse %s: %d %q %v", tok, tenant, page, err)
	}
	for _, bad := range []string{"", "b7.page_1", "b7.page_2." + tok[len("b7.page_1."):], "b8" + tok[2:], "x" + tok[1:], tok + "x"} {
		if _, _, err := Parse(k, bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	if _, _, err := Parse([]byte("another key another key another k"), tok); err == nil {
		t.Error("parsed with another key")
	}
	if _, err := Make(k, 7, "bad.id"); err == nil {
		t.Error("made a token for a bad id")
	}
	if a, b := calendarbook.Secret(), calendarbook.Secret(); a == b || len(a) != 32 {
		t.Errorf("secrets %q %q", a, b)
	}
}
