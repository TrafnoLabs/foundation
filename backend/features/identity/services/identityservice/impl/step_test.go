package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/identity/totp"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

// browser is somebody's cookies, sending to either process in turn.
type browser struct {
	s       *server
	n       int
	cookies map[string]*http.Cookie
}

func (s *server) browser() *browser { return &browser{s: s, cookies: map[string]*http.Cookie{}} }

func (b *browser) post(path string, body, into any) (int, string) {
	b.s.t.Helper()
	b.n++
	sent := []*http.Cookie{}
	for _, c := range b.cookies {
		sent = append(sent, c)
	}
	w := b.s.post(b.n, path, home, "", body, sent...)
	for _, c := range w.Result().Cookies() {
		b.cookies[c.Name] = c
	}
	if into != nil {
		if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
			b.s.t.Fatal(err)
		}
	}
	var st struct{ ErrorCode string }
	_ = json.Unmarshal(w.Body.Bytes(), &st)
	return w.Code, st.ErrorCode
}

func (b *browser) ok(path string, body, into any) {
	b.s.t.Helper()
	if code, why := b.post(path, body, into); code != 200 {
		b.s.t.Fatalf("%s: %d %s", path, code, why)
	}
}

func (b *browser) refused(path string, body any, code int, why string) {
	b.s.t.Helper()
	if got, reason := b.post(path, body, nil); got != code || reason != why {
		b.s.t.Fatalf("%s gave %d %s, not %d %s", path, got, reason, code, why)
	}
}

func (s *server) code(key string) string {
	s.t.Helper()
	c, err := totp.Code(key, totp.StepAt(s.now))
	if err != nil {
		s.t.Fatal(err)
	}
	return c
}

// wait goes on to the authenticator app's next code.
func (s *server) wait() { s.now = s.now.Add(30 * time.Second) }

type m = map[string]string

// turnOn sets up two-factor sign-in for a signed-in browser.
func (b *browser) turnOn() (key string, codes []string) {
	b.s.t.Helper()
	var begun identitydto.BeginFactorResponse
	b.ok("factors/begin", m{}, &begun)
	if !strings.HasPrefix(begun.Picture, "data:image/svg+xml") || !strings.Contains(begun.URI, begun.Key) {
		b.s.t.Fatalf("no picture to scan: %+v", begun)
	}
	b.refused("factors/confirm", m{"factorId": fmt.Sprint(begun.FactorID), "code": "000000"}, 403, "wrong_code")
	var out identitydto.FactorsResponse
	b.ok("factors/confirm", m{"factorId": fmt.Sprint(begun.FactorID), "name": "My phone", "code": b.s.code(begun.Key)}, &out)
	if len(out.Factors) != 1 || out.Factors[0].Name != "My phone" || len(out.Codes) != 10 || out.CodesLeft != 10 || !out.Confirmed {
		b.s.t.Fatalf("after turning it on: %+v", out)
	}
	return begun.Key, out.Codes
}

func (b *browser) password(user string) (step identitydto.Step) {
	b.s.t.Helper()
	b.cookies = map[string]*http.Cookie{}
	var in identitydto.SessionResponse
	b.ok("login", login(user, right), &in)
	if in.Step == nil || in.Account != nil || len(b.cookies) != 0 {
		b.s.t.Fatalf("a password alone gave %+v and cookies %v", in, b.cookies)
	}
	return *in.Step
}

func TestSecondStep(t *testing.T) {
	s := newServer(t)
	a, other := s.browser(), s.browser()
	a.ok("login", login("dana", right), nil)
	other.ok("login", login("dana", right), nil)
	access := other.cookies[identity.AccessCookie]
	s.now = s.now.Add(time.Second)
	key, codes := a.turnOn()

	// Every other session ended, and its access token begins no other
	other.refused("switch-tenant", m{"tenantId": "1"}, 403, "access_denied")
	other.refused("refresh", m{}, 401, "session_ended")
	p, err := identity.NewSigner([]byte("0123456789abcdef0123456789abcdef")).Verify(access.Value)
	if err != nil || identity.AccessEnded(context.Background(), s.db, p) == "" {
		t.Fatalf("its live connection may stay: %v", err)
	}
	a.ok("refresh", m{}, nil)
	a.ok("switch-tenant", m{"tenantId": "1"}, nil)

	step := other.password("dana")
	if !slices.Equal(step.Methods, []string{"app", "recovery"}) {
		t.Fatalf("methods %v", step.Methods)
	}
	other.refused("step", m{"id": step.ID, "method": "app", "code": s.code(key)}, 403, "wrong_code") // used to set it up
	s.wait()
	var in identitydto.SessionResponse
	code := s.code(key)
	other.ok("step", m{"id": step.ID, "method": "app", "code": code}, &in)
	if in.Account == nil || in.Account.User.Username != "dana" || other.cookies[identity.RefreshCookie] == nil {
		t.Fatalf("no session after the step: %+v", in)
	}
	other.ok("refresh", m{}, nil)
	third := s.browser()
	third.refused("step", m{"id": step.ID, "method": "app", "code": code}, 401, "step_ended") // taken
	step = third.password("dana")
	third.refused("step", m{"id": step.ID, "method": "app", "code": code}, 403, "wrong_code") // the same code
	third.refused("step", m{"id": step.ID, "method": "carrier pigeon", "code": code}, 404, "factor_not_found")

	// A recovery code, typed carelessly, works once
	third.ok("step", m{"id": step.ID, "method": "recovery", "code": " " + strings.ToUpper(strings.ReplaceAll(codes[3], "-", " "))}, nil)
	step = third.password("dana")
	third.refused("step", m{"id": step.ID, "method": "recovery", "code": codes[3]}, 403, "wrong_code")

	// Too late, and too many wrong
	s.now = s.now.Add(6 * time.Minute)
	third.refused("step", m{"id": step.ID, "method": "app", "code": s.code(key)}, 401, "step_ended")
	step = third.password("dana")
	for range identity.StepTries {
		third.refused("step", m{"id": step.ID, "method": "app", "code": "000000"}, 403, "wrong_code")
	}
	third.refused("step", m{"id": step.ID, "method": "app", "code": s.code(key)}, 401, "step_ended")
	if want := []string{factors.Added, factors.CodeUsed, factors.WrongCodes}; !slices.Equal(s.told, want) {
		t.Errorf("Dana was told %v, not %v", s.told, want)
	}
	// Lee has none, and signs in as ever
	third.ok("login", login("lee", right), &in)
}

func TestFiftyWrongCodes(t *testing.T) {
	s := newServer(t)
	a := s.browser()
	a.ok("login", login("dana", right), nil)
	key, codes := a.turnOn()
	s.wait()
	b := s.browser()
	var step identitydto.Step
	for i := range 50 {
		if i%identity.StepTries == 0 {
			step = b.password("dana")
		}
		b.refused("step", m{"id": step.ID, "method": "app", "code": "000000"}, 403, "wrong_code")
	}
	step = b.password("dana")
	b.refused("step", m{"id": step.ID, "method": "app", "code": s.code(key)}, 403, "codes_stopped")
	b.ok("step", m{"id": step.ID, "method": "recovery", "code": codes[0]}, nil)
	step = b.password("dana")
	b.ok("step", m{"id": step.ID, "method": "app", "code": s.code(key)}, nil)
}

func TestOneCodeOnce(t *testing.T) {
	s := newServer(t)
	a := s.browser()
	a.ok("login", login("dana", right), nil)
	key, _ := a.turnOn()
	s.wait()
	var steps []string
	for range 4 {
		steps = append(steps, s.browser().password("dana").ID)
	}
	var wg sync.WaitGroup
	got := make([]*httptest.ResponseRecorder, len(steps))
	for i, id := range steps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i] = s.post(i, "step", home, "", m{"id": id, "method": "app", "code": s.code(key)})
		}()
	}
	wg.Wait()
	in := 0
	for _, w := range got {
		if w.Code == 200 {
			in++
		}
	}
	if in != 1 {
		t.Fatalf("one code signed in %d times", in)
	}
}

func TestChangingMethods(t *testing.T) {
	s := newServer(t)
	a := s.browser()
	a.ok("login", login("dana", right), nil)
	key, codes := a.turnOn()
	var list identitydto.FactorsResponse
	a.ok("factors/list", m{}, &list)
	id := fmt.Sprint(list.Factors[0].ID)

	// Ten minutes later they must say who they are again
	s.now = s.now.Add(11 * time.Minute)
	for _, path := range []string{"factors/begin", "factors/remove", "factors/rename", "factors/recovery-codes"} {
		a.refused(path, m{"factorId": id}, 403, "confirm_needed")
	}
	a.refused("account", m{"email": "elsewhere@example.com"}, 403, "confirm_needed")
	a.ok("account", m{"displayName": "Dana"}, nil)
	a.ok("factors/list", m{}, &list)
	if list.Confirmed || len(list.Factors) != 1 {
		t.Fatalf("listed: %+v", list)
	}
	a.refused("confirm", m{"password": "wrong"}, 403, "bad_credentials")
	a.refused("confirm", m{}, 404, "factor_not_found")
	a.ok("confirm", m{"method": "app", "code": s.code(key)}, nil)
	a.ok("refresh", m{}, nil) // it outlives a renewed session
	a.ok("account", m{"email": "dana@example.com"}, nil)
	a.ok("factors/recovery-codes", m{}, &list)
	if len(list.Codes) != 10 || slices.Contains(list.Codes, codes[0]) {
		t.Fatalf("new codes: %v", list.Codes)
	}
	b := s.browser()
	step := b.password("dana")
	b.refused("step", m{"id": step.ID, "method": "recovery", "code": codes[0]}, 403, "wrong_code")

	// Lee cannot touch Dana's
	l := s.browser()
	l.ok("login", login("lee", right), nil)
	l.refused("factors/remove", m{"factorId": id}, 404, "factor_not_found")

	a.ok("factors/rename", m{"factorId": id, "name": "Old phone"}, &list)
	// Not while they keep a password that needs it (forge 88l-4)
	identity.InstallSecretRule(&identity.SecretRule{DB: s.db, Kept: func(context.Context) ([]identity.Kept, error) {
		var u identity.User
		s.db.First(&u, "username = ?", "dana")
		return []identity.Kept{{UserID: u.ID, What: "the connection “Work”"}}, nil
	}})
	t.Cleanup(func() { identity.InstallSecretRule(nil) })
	a.refused("factors/remove", m{"factorId": id}, 409, "second_factor_kept_for")
	identity.InstallSecretRule(nil)
	a.ok("factors/remove", m{"factorId": id}, &list)
	if len(list.Factors) != 0 || list.CodesLeft != 0 {
		t.Fatalf("after removing the last: %+v", list)
	}
	b.cookies = map[string]*http.Cookie{}
	b.ok("login", login("dana", right), nil)
	if b.cookies[identity.RefreshCookie] == nil {
		t.Fatal("without a method the password alone does not sign in")
	}
}

func TestSetUpStep(t *testing.T) {
	s := newServer(t)
	a := s.browser()
	a.ok("login", login("dana", right), nil)
	a.turnOn()
	var u identity.User
	s.db.First(&u, "username = ?", "dana")
	k := factors.Keeper{DB: s.db, Now: func() time.Time { return s.now }, Tell: func(context.Context, identity.User, factors.Notice) {}}
	if err := k.Reset(context.Background(), identity.Sessions{DB: s.db, Now: k.Now}, u); err != nil {
		t.Fatal(err)
	}
	a.refused("refresh", m{}, 401, "session_ended")
	s.now = s.now.Add(time.Second)
	step := a.password("dana")
	if !step.SetUp || len(step.Methods) != 0 {
		t.Fatalf("the step after a reset: %+v", step)
	}
	var begun identitydto.BeginFactorResponse
	a.ok("step/set-up", m{"id": step.ID}, &begun)
	a.refused("step", m{"id": step.ID, "factorId": fmt.Sprint(begun.FactorID), "code": "000000"}, 403, "wrong_code")
	var in identitydto.SessionResponse
	a.ok("step", m{"id": step.ID, "factorId": fmt.Sprint(begun.FactorID), "code": s.code(begun.Key)}, &in)
	if in.Account == nil || len(in.Codes) != 10 {
		t.Fatalf("after setting up: %+v", in)
	}
	a.ok("refresh", m{}, nil)
	if step = s.browser().password("dana"); step.SetUp {
		t.Fatal("asked to set it up again")
	}
	s.browser().refused("step/set-up", m{"id": step.ID}, 401, "step_ended")
}

// Nothing a person signs in with is in the log.
func TestNothingSecretIsLogged(t *testing.T) {
	var out strings.Builder
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
	if err := logging.Setup(&out, "json", slog.LevelDebug); err != nil {
		t.Fatal(err)
	}
	s := newServer(t)
	a := s.browser()
	a.ok("login", login("dana", right), nil)
	key, codes := a.turnOn()
	step := s.browser().password("dana")
	a.refused("step", m{"id": step.ID, "method": "app", "code": "918273"}, 403, "wrong_code")
	a.ok("step", m{"id": step.ID, "method": "recovery", "code": codes[0]}, nil)
	if out.Len() == 0 {
		t.Fatal("nothing was logged at all")
	}
	for _, secret := range []string{key, codes[0], step.ID, "918273", right} {
		if strings.Contains(out.String(), secret) {
			t.Errorf("%q is in the log", secret)
		}
	}
}
