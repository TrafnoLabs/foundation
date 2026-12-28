package impl

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/passkey"
	"github.com/SgtFlame/foundation/backend/features/identity/passkey/passkeytest"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
)

type a = map[string]any

const site = "axiom.example.com"

func (b *browser) ask(about, step string) identitydto.AskPasskeyResponse {
	b.s.t.Helper()
	var q identitydto.AskPasskeyResponse
	b.ok("passkeys/ask", a{"for": about, "stepId": step}, &q)
	return q
}

func passkeys(t *testing.T) (*server, func(checks bool) *passkeytest.Device) {
	t.Helper()
	passkey.SetPublicURL(func() string { return "https://" + site })
	t.Cleanup(func() { passkey.SetPublicURL(func() string { return "" }) })
	return newServer(t), func(checks bool) *passkeytest.Device {
		return &passkeytest.Device{T: t, Host: site, Origin: "https://" + site, Checks: checks}
	}
}

func TestPasskeys(t *testing.T) {
	s, device := passkeys(t)
	b := s.browser()
	b.ok("login", login("dana", right), nil)
	other := s.browser()
	other.ok("login", login("dana", right), nil)
	s.now = s.now.Add(time.Second)

	// The first ends the other sessions and gives recovery codes, as an app
	laptop := device(true)
	q := b.ask("add", "")
	answer := laptop.Make(q.Options)
	var out identitydto.FactorsResponse
	b.ok("passkeys/add", a{"asked": q.Asked, "answer": answer, "name": "Laptop"}, &out)
	if len(out.Factors) != 1 || out.Factors[0].Kind != identity.FactorPasskey || out.Factors[0].Name != "Laptop" || len(out.Codes) != 10 {
		t.Fatalf("after adding one: %+v", out)
	}
	other.refused("refresh", m{}, 401, "session_ended")
	b.refused("passkeys/add", a{"asked": q.Asked, "answer": answer}, 403, "passkey_ended")

	// As the second step
	step := b.password("dana")
	if fmt.Sprint(step.Methods) != "[passkey recovery]" {
		t.Fatalf("methods: %v", step.Methods)
	}
	q = b.ask("step", step.ID)
	laptop.Count++
	given := a{"id": step.ID, "method": "passkey", "asked": q.Asked, "answer": laptop.Give(q.Options)}
	b.ok("step", given, nil)
	b.ok("account", m{"email": "dana@example.com"}, nil)

	// Alone, once for each question
	b.cookies = map[string]*http.Cookie{}
	q = b.ask("sign-in", "")
	laptop.Count++
	alone := a{"asked": q.Asked, "answer": laptop.Give(q.Options)}
	var in identitydto.SessionResponse
	b.ok("passkeys/sign-in", alone, &in)
	if in.Account == nil || in.Account.User.Username != "dana" {
		t.Fatalf("signed in as %+v", in.Account)
	}
	b.refused("passkeys/sign-in", alone, 403, "passkey_ended")

	// Confirming who one is
	s.now = s.now.Add(identity.ConfirmedFor + time.Second)
	b.refused("passkeys/ask", a{"for": "add"}, 403, "confirm_needed")
	q = b.ask("confirm", "")
	laptop.Count++
	b.ok("confirm", a{"method": "passkey", "asked": q.Asked, "answer": laptop.Give(q.Options)}, nil)
	b.ask("add", "")

	// Taken away, it no longer signs in
	b.ok("factors/remove", m{"factorId": fmt.Sprint(out.Factors[0].ID)}, nil)
	q = b.ask("sign-in", "")
	b.refused("passkeys/sign-in", a{"asked": q.Asked, "answer": laptop.Give(q.Options)}, 403, "wrong_passkey")
}

func TestPasskeysRefused(t *testing.T) {
	s, device := passkeys(t)
	add := func(user string, d *passkeytest.Device) *browser {
		b := s.browser()
		b.ok("login", login(user, right), nil)
		q := b.ask("add", "")
		b.ok("passkeys/add", a{"asked": q.Asked, "answer": d.Make(q.Options)}, nil)
		return b
	}
	danas, lees := device(false), device(true)
	add("dana", danas)
	add("lee", lees)
	b := s.browser()

	// One that did not check the person is no password
	q := b.ask("sign-in", "")
	b.refused("passkeys/sign-in", a{"asked": q.Asked, "answer": danas.Give(q.Options)}, 403, "wrong_passkey")
	// but is a second step
	step := b.password("dana")
	q = b.ask("step", step.ID)
	// not with another person's
	b.refused("step", a{"id": step.ID, "method": "passkey", "asked": q.Asked, "answer": lees.Give(q.Options)}, 403, "wrong_passkey")
	// nor from a page of another site
	danas.Origin = "https://axiom-example.com"
	b.refused("step", a{"id": step.ID, "method": "passkey", "asked": q.Asked, "answer": danas.Give(q.Options)}, 403, "wrong_passkey")
	danas.Origin = "https://" + site
	// nor with the answer to another question, or to one asked for something else
	was := b.ask("step", step.ID)
	b.refused("step", a{"id": step.ID, "method": "passkey", "asked": q.Asked, "answer": danas.Give(was.Options)}, 403, "wrong_passkey")
	signing := b.ask("sign-in", "")
	b.refused("step", a{"id": step.ID, "method": "passkey", "asked": signing.Asked, "answer": danas.Give(signing.Options)}, 403, "passkey_ended")

	step = b.password("dana")
	q = b.ask("step", step.ID)
	answer := danas.Give(q.Options)
	s.now = s.now.Add(6 * time.Minute) // too late for both
	b.refused("step", a{"id": step.ID, "method": "passkey", "asked": q.Asked, "answer": answer}, 401, "step_ended")
	step = b.password("dana")
	b.refused("step", a{"id": step.ID, "method": "passkey", "asked": q.Asked, "answer": answer}, 403, "passkey_ended")
	b.refused("step", a{"id": step.ID, "method": "passkey", "asked": "x", "answer": json.RawMessage(`{}`)}, 403, "passkey_ended")
	// A disabled account
	s.db.Model(&identity.User{}).Where("username = ?", "lee").Update("disabled", true)
	q = b.ask("sign-in", "")
	b.refused("passkeys/sign-in", a{"asked": q.Asked, "answer": lees.Give(q.Options)}, 403, "account_disabled")
	// A server whose address is a number has none
	passkey.SetPublicURL(func() string { return "http://10.0.0.4:8080" })
	b.refused("passkeys/ask", a{"for": "sign-in"}, 409, "no_passkeys")
}
