package impl

import (
	"context"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
)

// Somebody signs in, is asked once for each version of the agreement, and
// is not held back otherwise.
func TestAgreement(t *testing.T) {
	s := newServer(t)
	t.Cleanup(func() { identity.InstallAgreement(identity.Agreement{}) })
	due := func(b *browser) *identitydto.Agreement {
		t.Helper()
		b.cookies = nil
		*b = *s.browser()
		var in identitydto.SessionResponse
		b.ok("login", login("dana", right), &in)
		if in.Account == nil {
			t.Fatalf("no account: %+v", in)
		}
		return in.Account.Agreement
	}
	b := s.browser()
	if due(b) != nil {
		t.Fatal("asked though the server has no agreement")
	}
	b.refused("agreement/accept", a{"version": 1, "hash": ""}, 409, "agreement_changed")

	one := identity.Agreement{Version: 1, Title: "License agreement", Text: "Be kind."}
	identity.InstallAgreement(one)
	got := due(b)
	if got == nil || got.Version != 1 || got.Text != one.Text || got.Hash != one.Hash() {
		t.Fatalf("asked for %+v", got)
	}
	b.refused("agreement/accept", a{"version": 1, "hash": "other words"}, 409, "agreement_changed")
	if due(b) == nil {
		t.Fatal("a yes to other words counted")
	}
	var yes identitydto.AgreementResponse
	for range 2 { // two tabs, over two processes
		b.ok("agreement/accept", a{"version": 1, "hash": got.Hash}, &yes)
	}
	if yes.AcceptedAt == nil || yes.Agreement == nil || due(b) != nil {
		t.Fatalf("after the yes: %+v", yes)
	}

	two := one
	two.Version, two.Text = 2, "Be kinder."
	identity.InstallAgreement(two)
	if got := due(b); got == nil || got.Version != 2 {
		t.Fatalf("a new version asks for %+v", got)
	}
	b.ok("agreement/accept", a{"version": 2, "hash": two.Hash()}, nil)
	// The server went back a release
	identity.InstallAgreement(one)
	if due(b) != nil {
		t.Error("an older version asks somebody who agreed to a later one")
	}
	s.browser().refused("agreement/accept", a{"version": 1, "hash": one.Hash()}, 403, "access_denied")
}

func TestAgreementNobody(t *testing.T) {
	s := newServer(t)
	identity.InstallAgreement(identity.Agreement{Version: 1, Title: "A", Text: "B"})
	t.Cleanup(func() { identity.InstallAgreement(identity.Agreement{}) })
	if due, err := identity.AgreementDue(context.Background(), s.db, 987654); due != nil || err != nil {
		t.Errorf("an account that is not there: %v, %v", due, err)
	}
}

func TestParseAgreement(t *testing.T) {
	a, err := identity.ParseAgreement([]byte("---\r\nversion: 3\r\ntitle: Terms\r\n---\r\n\r\n# One\r\n\r\n---\r\n\r\nTwo\r\n"))
	if err != nil || a.Version != 3 || a.Title != "Terms" || !strings.HasPrefix(a.Text, "# One") || !strings.HasSuffix(a.Text, "Two") {
		t.Errorf("%+v, %v", a, err)
	}
	if a, err := identity.ParseAgreement([]byte("---\nversion: 0\n---\n")); err != nil || a.Version != 0 {
		t.Errorf("none yet: %+v, %v", a, err)
	}
	for _, bad := range []string{"", "words", "---\nversion: 1\ntitle: T\n---\n", "---\nversion: 1\n---\nwords", "---\nversion: [\n---\nwords"} {
		if _, err := identity.ParseAgreement([]byte(bad)); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}
