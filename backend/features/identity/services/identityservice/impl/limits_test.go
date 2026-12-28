package impl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/limits"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identityhandlers"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"
)

// server is two processes answering the identity routes over one database
// and one JetStream, behind a proxy, with Dana and Lee in tenant 1.
type server struct {
	t     *testing.T
	procs []*gin.Engine
	now   time.Time
	db    *gorm.DB
	mu    sync.Mutex
	told  []string // the notices' kinds
}

func newServer(t *testing.T) *server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, identity.Models()...); err != nil {
		t.Fatal(err)
	}
	hash, err := identity.HashPassword("the right one")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&identity.Tenant{Model: db.Model{ID: 1}, Name: "Trafno"},
		&identity.User{Model: db.Model{ID: 10}, Username: "dana", PasswordHash: hash},
		&identity.User{Model: db.Model{ID: 11}, Username: "lee", PasswordHash: hash},
		&identity.Membership{TenantID: 1, UserID: 10}, &identity.Membership{TenantID: 1, UserID: 11},
	} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	srv := natsd.StartTest(t)
	s := &server{t: t, now: time.Now(), db: gdb}
	for range 2 {
		auth, err := identity.NewAuthenticator(gdb, identity.NewSigner([]byte("0123456789abcdef0123456789abcdef")))
		if err != nil {
			t.Fatal(err)
		}
		r := rest.NewRouter()
		r.Use(rest.Middleware(rest.WithAuthenticate(auth.Authenticate)))
		l := &limits.Limiter{JetStream: func() jetstream.JetStream { return srv.JS() }, Now: func() time.Time { return s.now }}
		(&identityhandlers.IdentityHandler{}).Register(r.Group("/api/v1"), newService(WithDB(gdb), WithAuthenticator(auth), WithLimits(l),
			WithNow(func() time.Time { return s.now }), WithNotices(func(_ context.Context, _ identity.User, n factors.Notice) {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.told = append(s.told, n.Kind)
			})))
		s.procs = append(s.procs, r)
	}
	return s
}

// post sends body to process proc for a visitor at from, whose own proxy
// header the server's proxy wrote after what they sent themselves.
func (s *server) post(proc int, path, from, claimed string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	s.t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/identity/"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "10.1.2.3:4567" // the proxy
	if claimed != "" {
		from = claimed + ", " + from
	}
	req.Header.Set("X-Forwarded-For", from)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	s.procs[proc%2].ServeHTTP(w, req)
	return w
}

func login(user, password string) map[string]string {
	return map[string]string{"username": user, "password": password}
}

const home, right = "203.0.113.7", "the right one"

func TestLoginIsLimited(t *testing.T) {
	s := newServer(t)
	var known, unknown []string
	for i := range 12 {
		// What a visitor claims about their address changes nothing
		claimed := fmt.Sprint("198.51.100.", i)
		k := s.post(i, "login", home, claimed, login("dana", "wrong"))
		u := s.post(i, "login", home, claimed, login("nobody", "wrong"))
		known, unknown = append(known, fmt.Sprint(k.Code, k.Body)), append(unknown, fmt.Sprint(u.Code, u.Body))
		if want := map[bool]int{true: 401, false: 429}[i < 10]; k.Code != want {
			t.Fatalf("wrong password %d gave %d %s, not %d", i+1, k.Code, k.Body, want)
		}
	}
	if !slices.Equal(known, unknown) {
		t.Fatalf("an account that exists answers differently:\n%v\n%v", known, unknown)
	}
	w := s.post(0, "login", home, "", login("dana", right))
	if w.Code != 429 || w.Header().Get("Retry-After") == "" || !bytes.Contains(w.Body.Bytes(), []byte("Try again in 2 minutes")) {
		t.Fatalf("over the limit: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := s.post(1, "login", home, "", login("lee", right)); w.Code != 200 {
		t.Fatalf("lee at the same address: %d %s", w.Code, w.Body)
	}
	s.now = s.now.Add(2 * time.Minute)
	if w := s.post(1, "login", home, "", login("dana", right)); w.Code != 200 {
		t.Fatalf("dana after the wait: %d %s", w.Code, w.Body)
	}
	if w := s.post(0, "login", home, "", login("dana", "wrong")); w.Code != 401 {
		t.Fatalf("the right password did not clear the count: %d %s", w.Code, w.Body)
	}
}

func TestCurrentPasswordIsLimited(t *testing.T) {
	s := newServer(t)
	in := s.post(0, "login", home, "", login("dana", right))
	change := map[string]string{"currentPassword": "wrong", "newPassword": "a new password"}
	for i := range 11 {
		w := s.post(i, "account", home, "", change, in.Result().Cookies()...)
		if want := map[bool]int{true: 403, false: 429}[i < 10]; w.Code != want {
			t.Fatalf("wrong password %d gave %d %s, not %d", i+1, w.Code, w.Body, want)
		}
	}
	// What needs no password goes on
	if w := s.post(0, "account", home, "", map[string]string{"displayName": "Dana"}, in.Result().Cookies()...); w.Code != 200 {
		t.Fatalf("a new name: %d %s", w.Code, w.Body)
	}
	s.now = s.now.Add(2 * time.Minute)
	change["currentPassword"] = right
	if w := s.post(0, "account", home, "", change, in.Result().Cookies()...); w.Code != 200 {
		t.Fatalf("the right password after the wait: %d %s", w.Code, w.Body)
	}
}

// Whoever stays signed in keeps their address, so strangers guessing at
// their account do not keep them out when they sign in again.
func TestRefreshKeepsTheAddress(t *testing.T) {
	s := newServer(t)
	in := s.post(0, "login", "192.0.2.1", "", login("dana", right))
	if w := s.post(1, "refresh", home, "", nil, in.Result().Cookies()...); w.Code != 200 {
		t.Fatalf("refresh: %d %s", w.Code, w.Body)
	}
	refused := 0
	for i := range 110 {
		if s.post(i, "login", fmt.Sprint("198.51.100.", i), "", login("dana", "wrong")).Code == 429 {
			refused++
		}
	}
	if refused != 10 {
		t.Fatalf("%d strangers' guesses were refused, not 10", refused)
	}
	if w := s.post(0, "login", home, "", login("dana", right)); w.Code != 200 {
		t.Fatalf("dana at their own address: %d %s", w.Code, w.Body)
	}
}
