package guest_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/gin-gonic/gin"
)

const guestHost = "chat.example.test"

// mailbox is a stand-in for the deployment's sender.
type mailbox struct {
	mu   sync.Mutex
	sent []guest.Message
}

func (m *mailbox) send(_ context.Context, msg guest.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, msg)
	return nil
}

func (m *mailbox) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

// lastCode waits for the n-th mail and gives its code.
func (m *mailbox) lastCode(t *testing.T, n int) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for m.count() < n {
		if time.Now().After(deadline) {
			t.Fatalf("mail %d was not sent", n)
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Fields(m.sent[n-1].Subject)[0]
}

type fixture struct {
	t      *testing.T
	procs  []*gin.Engine
	mail   *mailbox
	signer *identity.Signer
	deps   guest.Deps
}

// newFixture is the application database with Gil, a guest of tenant 1,
// and Mo, a member only, and two processes serving the guest routes over
// one JetStream.
func newFixture(t *testing.T) *fixture {
	gin.SetMode(gin.TestMode)
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, identity.Models()...); err != nil {
		t.Fatal(err)
	}
	for _, u := range []identity.User{
		{Model: db.Model{ID: 1}, Username: "ana", Email: "ana@example.test", PasswordHash: "x"},
		{Model: db.Model{ID: 5}, Username: "gil", Email: "Gil@Example.test", PasswordHash: "x"},
		{Model: db.Model{ID: 6}, Username: "mo", Email: "mo@example.test", PasswordHash: "x"},
	} {
		if err := gdb.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []identity.Membership{{TenantID: 1, UserID: 1}, {TenantID: 1, UserID: 5, Kind: identity.KindGuest}, {TenantID: 1, UserID: 6}} {
		if err := gdb.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
	}
	identity.SetGuestHosts(func(context.Context) []string { return []string{guestHost} })
	t.Cleanup(func() { identity.SetGuestHosts(nil) })
	srv := natsd.StartTest(t)
	f := &fixture{t: t, mail: &mailbox{}, signer: identity.NewSigner([]byte("0123456789abcdef0123456789abcdef"))}
	f.deps = guest.Deps{DB: gdb, Signer: f.signer, JetStream: srv.JS(), Send: f.mail.send,
		Configured: func(context.Context) bool { return true }, Brand: func(context.Context) guest.Brand { return guest.Brand{Name: "Axiom"} }}
	for i := 0; i < 2; i++ {
		r := gin.New()
		guest.Register(r, func() guest.Deps { return f.deps })
		f.procs = append(f.procs, r)
	}
	return f
}

type answer struct {
	status  int
	body    map[string]any
	cookies []*http.Cookie
}

func (a answer) code() string { s, _ := a.body["errorCode"].(string); return s }

func (f *fixture) post(proc int, host, path string, body any, cookies ...*http.Cookie) answer {
	f.t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, guest.Path+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-Host", host)
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	f.procs[proc].ServeHTTP(w, req)
	out := answer{status: w.Code, body: map[string]any{}, cookies: w.Result().Cookies()}
	_ = json.Unmarshal(w.Body.Bytes(), &out.body)
	return out
}

func cookie(a answer, name string) *http.Cookie {
	for _, c := range a.cookies {
		if c.Name == name && c.Value != "" {
			return c
		}
	}
	return nil
}

// Forge 68b-1: a code one process sends, another verifies; any address
// gets the same answer; codes are used once, locked after five wrong ones
// and rate limited.
func TestGuestCodes(t *testing.T) {
	f := newFixture(t)
	// Gil, a guest: a code by mail, verified by the other process
	a := f.post(0, guestHost, "code", map[string]any{"email": "gil@example.test"})
	if a.status != 200 {
		t.Fatalf("code: %d %v", a.status, a.body)
	}
	n := f.mail.lastCode(t, 1)
	if f.mail.sent[0].To != "Gil@Example.test" {
		t.Fatalf("sent to %q", f.mail.sent[0].To)
	}
	v := f.post(1, guestHost, "verify", map[string]any{"email": "GIL@example.test", "code": n})
	if v.status != 200 || cookie(v, guest.AccessCookie) == nil || cookie(v, guest.RefreshCookie) == nil {
		t.Fatalf("verify: %d %v", v.status, v.body)
	}
	for _, c := range v.cookies {
		if c.Domain != "" || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
			t.Fatalf("cookie %s is not host-only, HTTP-only and strict", c.Name)
		}
	}
	if again := f.post(0, guestHost, "verify", map[string]any{"email": "gil@example.test", "code": n}); again.status != 400 || again.code() != "no_code" {
		t.Fatalf("a code used twice: %d %v", again.status, again.body)
	}

	// Mo is a member, not a guest, and nobody has the last address: the
	// same answers, and no mail
	for _, email := range []string{"mo@example.test", "nobody@example.test"} {
		a := f.post(0, guestHost, "code", map[string]any{"email": email})
		if a.status != 200 || a.body["sent"] != true {
			t.Fatalf("code for %s: %d %v", email, a.status, a.body)
		}
		v := f.post(1, guestHost, "verify", map[string]any{"email": email, "code": "000000"})
		if v.status != 400 || v.code() != "bad_code" {
			t.Fatalf("verify for %s: %d %v", email, v.status, v.body)
		}
	}
	time.Sleep(100 * time.Millisecond)
	if f.mail.count() != 1 {
		t.Fatalf("mail went to someone who is no guest: %d", f.mail.count())
	}

	// Five wrong codes lock the address, whichever process checks them
	f.post(0, guestHost, "code", map[string]any{"email": "gil@example.test"})
	right := f.mail.lastCode(t, 2)
	for i := 0; i < 5; i++ {
		wrong := "999999"
		if right == wrong {
			wrong = "888888"
		}
		f.post(i%2, guestHost, "verify", map[string]any{"email": "gil@example.test", "code": wrong})
	}
	if v := f.post(0, guestHost, "verify", map[string]any{"email": "gil@example.test", "code": right}); v.status != 429 || v.code() != "locked" {
		t.Fatalf("after five wrong codes: %d %v", v.status, v.body)
	}

	// Three codes an email in ten minutes
	for i := 0; i < 3; i++ {
		f.post(i%2, guestHost, "code", map[string]any{"email": "nobody2@example.test"})
	}
	if a := f.post(0, guestHost, "code", map[string]any{"email": "nobody2@example.test"}); a.status != 429 || a.code() != "too_many_codes" {
		t.Fatalf("a fourth code: %d %v", a.status, a.body)
	}

	// Without a sender, guest sign-in is not set up
	f.deps.Configured = func(context.Context) bool { return false }
	if a := f.post(0, guestHost, "code", map[string]any{"email": "gil@example.test"}); a.status != 503 || a.code() != "mail_not_configured" {
		t.Fatalf("without a sender: %d %v", a.status, a.body)
	}
}

// Forge 68b-1: guests sign in only on a guest host, members never there.
func TestGuestHosts(t *testing.T) {
	f := newFixture(t)
	if a := f.post(0, "axiom.example.test", "code", map[string]any{"email": "gil@example.test"}); a.status != 403 || a.code() != "wrong_host" {
		t.Fatalf("a code on the workbench's host: %d %v", a.status, a.body)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/identity/login", nil)
	req.Host = guestHost + ":443"
	if !identity.OnGuestHost(req) {
		t.Fatal("the guest host with a port is not a guest host")
	}
	req.Host = "axiom.example.test"
	req.Header.Set("X-Forwarded-Host", strings.ToUpper(guestHost))
	if !identity.OnGuestHost(req) {
		t.Fatal("the forwarded host is not read")
	}
	req.Header.Del("X-Forwarded-Host")
	if identity.OnGuestHost(req) {
		t.Fatal("the workbench's host is a guest host")
	}
}

// Forge 68b-1: a guest session has no tenant; the member authenticator
// and refresh refuse it, and the guest routes refuse a member's.
func TestGuestSessionKind(t *testing.T) {
	f := newFixture(t)
	f.post(0, guestHost, "code", map[string]any{"email": "gil@example.test"})
	v := f.post(1, guestHost, "verify", map[string]any{"email": "gil@example.test", "code": f.mail.lastCode(t, 1)})
	access, refresh := cookie(v, guest.AccessCookie), cookie(v, guest.RefreshCookie)
	if access == nil || refresh == nil {
		t.Fatalf("verify: %d %v", v.status, v.body)
	}

	// The guest's principal: Gil, no tenant, a guest
	req := httptest.NewRequest(http.MethodGet, "/api/v1/guest/status", nil)
	req.AddCookie(access)
	p, err := guest.Authenticate(req, f.signer)
	if err != nil || p.UserID != 5 || p.TenantID != 0 || !p.Guest || p.Kind != features.PrincipalUser {
		t.Fatalf("guest principal: %+v %v", p, err)
	}

	// The member authenticator refuses a guest token in its own cookie
	auth, err := identity.NewAuthenticator(f.deps.DB, f.signer)
	if err != nil {
		t.Fatal(err)
	}
	auth.UsersExist()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/kb/volumes", nil)
	req.AddCookie(&http.Cookie{Name: identity.AccessCookie, Value: access.Value})
	if p, err := auth.Authenticate(req); err == nil || p.Kind != features.PrincipalAnonymous {
		t.Fatalf("a guest token passed as a member's: %+v", p)
	}

	// The guest routes refuse a member's token, and member refresh a guest's
	sessions := identity.Sessions{DB: f.deps.DB, Signer: f.signer}
	member, err := sessions.Continue(context.Background(), identity.User{Model: db.Model{ID: 6}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/guest/status", nil)
	req.AddCookie(&http.Cookie{Name: guest.AccessCookie, Value: member.Access})
	if p, err := guest.Authenticate(req, f.signer); err == nil || p.Guest {
		t.Fatalf("a member's token passed as a guest's: %+v", p)
	}
	if _, err := sessions.Rotate(context.Background(), refresh.Value); !errors.Is(err, identity.ErrBadRefresh) {
		t.Fatalf("member refresh with a guest token: %v", err)
	}
	if r := f.post(0, guestHost, "refresh", nil, &http.Cookie{Name: guest.RefreshCookie, Value: member.Refresh}); r.status != 401 {
		t.Fatalf("guest refresh with a member's token: %d %v", r.status, r.body)
	}

	// Refreshing re-reads the guest memberships: with the last one gone the
	// session ends
	r := f.post(1, guestHost, "refresh", nil, refresh)
	if r.status != 200 || cookie(r, guest.RefreshCookie) == nil {
		t.Fatalf("refresh: %d %v", r.status, r.body)
	}
	if err := f.deps.DB.Where("user_id = ? AND kind = ?", 5, identity.KindGuest).Delete(&identity.Membership{}).Error; err != nil {
		t.Fatal(err)
	}
	if r := f.post(0, guestHost, "refresh", nil, cookie(r, guest.RefreshCookie)); r.status != 401 || r.code() != "session_ended" {
		t.Fatalf("refresh with no guest membership: %d %v", r.status, r.body)
	}
}

// signIn signs Gil in by code through the given process, the n-th mail.
func (f *fixture) signIn(n int) answer {
	f.t.Helper()
	if a := f.post(0, guestHost, "code", map[string]any{"email": "gil@example.test"}); a.status != 200 {
		f.t.Fatalf("code: %d %v", a.status, a.body)
	}
	v := f.post(1, guestHost, "verify", map[string]any{"email": "gil@example.test", "code": f.mail.lastCode(f.t, n)})
	if v.status != 200 {
		f.t.Fatalf("verify: %d %v", v.status, v.body)
	}
	return v
}

// Forge 68b-2: after the second sign-in by code the client asks once how
// to sign in; a password then signs in, a code still does, and Ask me
// later asks again in 30 days.
func TestGuestPassword(t *testing.T) {
	f := newFixture(t)
	now := time.Now()
	f.deps.Now = func() time.Time { return now }
	if v := f.signIn(1); v.body["askMethod"] != false {
		t.Fatalf("asked after the first sign-in: %v", v.body)
	}
	v := f.signIn(2)
	if v.body["askMethod"] != true {
		t.Fatalf("not asked after the second sign-in: %v", v.body)
	}
	access := cookie(v, guest.AccessCookie)

	// Ask me later: asked again 30 days on
	if m := f.post(0, guestHost, "method", map[string]any{"method": "later"}, access); m.status != 200 || m.body["askMethod"] != false {
		t.Fatalf("later: %d %v", m.status, m.body)
	}
	if m := f.post(0, guestHost, "method", map[string]any{"method": "later"}); m.status != 401 {
		t.Fatalf("method without a session: %d", m.status)
	}
	now = now.Add(31 * 24 * time.Hour)
	v = f.signIn(3)
	if v.body["askMethod"] != true {
		t.Fatalf("not asked again after 30 days: %v", v.body)
	}
	access, refresh := cookie(v, guest.AccessCookie), cookie(v, guest.RefreshCookie)

	// A password: too short refused; set, it ends the other sessions
	if m := f.post(0, guestHost, "method", map[string]any{"method": "password", "password": "short"}, access); m.status != 400 || m.code() != "weak_password" {
		t.Fatalf("a short password: %d %v", m.status, m.body)
	}
	m := f.post(0, guestHost, "method", map[string]any{"method": "password", "password": "correct horse battery"}, access)
	if m.status != 200 || m.body["askMethod"] != false || cookie(m, guest.RefreshCookie) == nil {
		t.Fatalf("password: %d %v", m.status, m.body)
	}
	if r := f.post(1, guestHost, "refresh", nil, refresh); r.status != 401 {
		t.Fatalf("an old session survived the new password: %d", r.status)
	}

	// Signing in with it, the wrong one, someone else's address
	if l := f.post(1, guestHost, "login", map[string]any{"email": "GIL@example.test", "password": "correct horse battery"}); l.status != 200 || cookie(l, guest.AccessCookie) == nil {
		t.Fatalf("login: %d %v", l.status, l.body)
	}
	for _, try := range []map[string]any{{"email": "gil@example.test", "password": "wrong horse battery"}, {"email": "mo@example.test", "password": "correct horse battery"}} {
		if l := f.post(0, guestHost, "login", try); l.status != 401 || l.code() != "bad_login" {
			t.Fatalf("login %v: %d %v", try, l.status, l.body)
		}
	}
	if l := f.post(0, "axiom.example.test", "login", map[string]any{"email": "gil@example.test", "password": "correct horse battery"}); l.code() != "wrong_host" {
		t.Fatalf("login on the workbench host: %v", l.body)
	}

	// Email me a code instead still works
	v = f.signIn(4)

	// With two-factor sign-in the password is changed in Axiom, not here
	var gil identity.User
	if err := f.deps.DB.Where("LOWER(email) LIKE ?", "gil@%").First(&gil).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.deps.DB.Create(&identity.Factor{UserID: gil.ID, Kind: identity.FactorApp, Name: "Phone", ConfirmedAt: &now}).Error; err != nil {
		t.Fatal(err)
	}
	if m := f.post(0, guestHost, "method", map[string]any{"method": "password", "password": "another horse battery"}, cookie(v, guest.AccessCookie)); m.status != 409 || m.code() != "second_step_on" {
		t.Fatalf("a password with a second step on: %d %v", m.status, m.body)
	}
}
