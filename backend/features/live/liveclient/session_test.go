package liveclient

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/coder/websocket"
)

// signIns is a server's sessions, stricter than serve's: a refresh token
// used twice ends its session at once, with no grace period.
type signIns struct {
	mu      sync.Mutex
	life    time.Duration // the access tokens'
	n       int
	access  map[string]bool
	refresh map[string]string // the live refresh tokens, with their tenant
	used    map[string]bool
	logins  int
	renewed int
	ended   bool
	step    bool // a password is answered with a second step

	conns  int
	drop   int  // how many command frames are answered by dropping the connection
	lose   bool // a dropped command was not carried out
	refuse bool // a command sent again is refused
	done   map[string]int
	ids    []string
	actors []string
}

func newSignIns(life time.Duration) *signIns {
	return &signIns{life: life, access: map[string]bool{}, refresh: map[string]string{}, used: map[string]bool{}, done: map[string]int{}}
}

func (s *signIns) issue(tenant string) Session {
	s.n++
	claims, _ := json.Marshal(map[string]any{"tid": tenant, "exp": time.Now().Add(s.life).Unix(), "n": s.n})
	out := Session{Access: "h." + base64.RawURLEncoding.EncodeToString(claims) + ".s", Refresh: fmt.Sprintf("r%d", s.n)}
	s.access[out.Access], s.refresh[out.Refresh] = true, tenant
	return out
}

func (s *signIns) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	cookie := func(name string) string {
		if c, err := r.Cookie(name); err == nil {
			return c.Value
		}
		return ""
	}
	give := func(x Session) {
		http.SetCookie(w, &http.Cookie{Name: identity.AccessCookie, Value: x.Access, Path: identity.AccessPath, HttpOnly: true})
		http.SetCookie(w, &http.Cookie{Name: identity.RefreshCookie, Value: x.Refresh, Path: identity.RefreshPath, HttpOnly: true})
		_, _ = w.Write([]byte(`{}`))
	}
	refuse := func() {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"sign in","errorCode":"session_expired"}`))
	}
	s.mu.Lock()
	switch path := strings.TrimPrefix(r.URL.Path, "/api/v1"); path {
	case "/identity/login":
		s.logins++
		if s.step {
			_, _ = w.Write([]byte(`{"step":{"id":"s1","methods":["app","recovery"]}}`))
			break
		}
		give(s.issue("1"))
	case "/identity/step":
		var req struct{ ID, Method, Code string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.ID != "s1" || req.Method != "app" || req.Code != "123456" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"that code is not right","errorCode":"wrong_code"}`))
			break
		}
		give(s.issue("1"))
	case "/identity/refresh":
		token := cookie(identity.RefreshCookie)
		if s.used[token] {
			s.ended = true
		}
		tenant, ok := s.refresh[token]
		if !ok || s.ended {
			refuse()
			break
		}
		delete(s.refresh, token)
		s.used[token] = true
		s.renewed++
		give(s.issue(tenant))
	case "/identity/switch-tenant":
		var req struct{ TenantID string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		give(s.issue(req.TenantID))
	default:
		if !s.access[cookie(identity.AccessCookie)] {
			refuse()
			break
		}
		if path == "/live" {
			s.conns++
			s.mu.Unlock()
			s.live(w, r)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}
	s.mu.Unlock()
}

func (s *signIns) live(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	for {
		_, msg, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		var f struct{ Type, ID, Actor string }
		_ = json.Unmarshal(msg, &f)
		if f.Type != "command" {
			continue
		}
		s.mu.Lock()
		again := s.done[f.ID] > 0
		drop := s.drop > 0
		if drop {
			s.drop--
		}
		if !drop || !s.lose {
			s.done[f.ID]++
		}
		s.ids, s.actors = append(s.ids, f.ID), append(s.actors, f.Actor)
		answer := fmt.Sprintf(`{"type":"ack","id":%q,"seq":1,"duplicate":%v}`, f.ID, again)
		if again && s.refuse {
			answer = fmt.Sprintf(`{"type":"rejected","id":%q,"code":422,"message":"it is there already"}`, f.ID)
		}
		s.mu.Unlock()
		if drop {
			_ = conn.CloseNow()
			return
		}
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(answer))
	}
}

// oneSession keeps a session for several clients, as a file does for
// several processes.
type oneSession struct {
	mu sync.Mutex
	s  Session
}

func (k *oneSession) Renew(_ context.Context, renew func(Session) (Session, error)) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	next, err := renew(k.s)
	if err == nil {
		k.s = next
	}
	return err
}

func start(t *testing.T, life time.Duration) (*signIns, string, context.Context) {
	t.Helper()
	s := newSignIns(life)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return s, srv.URL, ctx
}

// A client with a password signs in once, renews an access token that is
// about to end, signs in again when its session is gone, and stays in the
// tenant it went to.
func TestRenewsItsOwn(t *testing.T) {
	s, url, ctx := start(t, 30*time.Second) // never good for a minute: every request renews
	c := New(url, "ana", "pw")
	defer c.Close()
	kept, err := c.Login(ctx, "7")
	if err != nil || kept.Tenant() != "7" || kept.Refresh == "" || time.Until(kept.RefreshExpires) < 29*24*time.Hour {
		t.Fatalf("login: %+v, %v", kept, err)
	}
	for range 4 {
		if _, err := c.Get(ctx, "/x"); err != nil {
			t.Fatal(err)
		}
	}
	if s.logins != 1 || s.renewed < 4 {
		t.Errorf("signed in %d times, renewed %d", s.logins, s.renewed)
	}
	s.mu.Lock()
	clear(s.refresh)
	clear(s.access)
	s.mu.Unlock()
	if _, err := c.Get(ctx, "/x"); err != nil {
		t.Fatal(err)
	}
	if s.logins != 2 || c.session().Tenant() != "7" {
		t.Errorf("signed in %d times, now in tenant %s", s.logins, c.session().Tenant())
	}
}

// An account with two-factor sign-in needs somebody to give the code, who
// is asked again after a wrong one; a program with a password alone says so.
func TestAsksForTheSecondStep(t *testing.T) {
	s, url, ctx := start(t, time.Hour)
	s.step = true
	c := New(url, "ana", "pw")
	defer c.Close()
	if _, err := c.Get(ctx, "/x"); !errors.Is(err, ErrSecondStep) {
		t.Fatalf("without anybody to ask: %v", err)
	}
	var refusals []error
	c.SecondStep = func(_ context.Context, step Step, refused error) (string, string, error) {
		refusals = append(refusals, refused)
		return step.Methods[0], map[bool]string{true: "000000", false: "123456"}[refused == nil], nil
	}
	if _, err := c.Get(ctx, "/x"); err != nil {
		t.Fatal(err)
	}
	if len(refusals) != 2 || refusals[0] != nil || refusals[1] == nil {
		t.Errorf("asked with %v", refusals)
	}
}

// A session the server stops taking before its time is renewed once and
// the request made again.
func TestRenewsWhenRefused(t *testing.T) {
	s, url, ctx := start(t, time.Hour)
	c := New(url, "ana", "pw")
	defer c.Close()
	if _, err := c.Get(ctx, "/x"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	clear(s.access)
	s.mu.Unlock()
	if _, err := c.Post(ctx, "/x", nil); err != nil || s.renewed != 1 {
		t.Fatalf("renewed %d times: %v", s.renewed, err)
	}
	s.mu.Lock()
	clear(s.access)
	s.mu.Unlock()
	if r, err := c.Send(ctx, Command{Command: "a.b"}); err != nil || !r.OK || s.renewed != 2 {
		t.Fatalf("opening the connection: %+v, %v, renewed %d times", r, err, s.renewed)
	}
}

// Clients sharing a kept session renew it in turn, so none uses a token
// another replaced; once the session has ended, each says so.
func TestSharesAKeptSession(t *testing.T) {
	s, url, ctx := start(t, 30*time.Second)
	keep := &oneSession{s: s.issue("7")}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := New(url, "", "")
			c.Kept = keep
			defer c.Close()
			for range 20 {
				if _, err := c.Get(ctx, "/x"); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if s.ended || s.logins != 0 || s.renewed != 160 {
		t.Errorf("ended %v, %d logins, %d renewals", s.ended, s.logins, s.renewed)
	}
	c := New(url, "", "")
	c.Kept = keep
	for tenant, stays := range map[string]bool{"7": true, "3": false} { // the one it is in, and another
		if _, err := c.Post(ctx, "/identity/switch-tenant", map[string]string{"tenantId": tenant}); (err == nil) != stays {
			t.Errorf("a kept session asked to go to tenant %s: %v", tenant, err)
		}
	}
	s.mu.Lock()
	s.ended = true
	s.mu.Unlock()
	if _, err := c.Get(ctx, "/x"); !errors.Is(err, ErrSignedOut) {
		t.Errorf("after its end: %v", err)
	}
}

// A command whose connection drops is sent again under its id and
// committed once; where that cannot be told, the client says so.
func TestSendsAgain(t *testing.T) {
	s, url, ctx := start(t, time.Hour)
	c := New(url, "ana", "pw")
	defer c.Close()
	s.drop = 1
	r, err := c.Send(ctx, Command{Command: "a.b"})
	if err != nil || !r.OK || !r.Duplicate || len(s.ids) != 2 || s.ids[0] != s.ids[1] || s.conns != 2 {
		t.Fatalf("carried out, then dropped: %+v, %v, sent %v on %d connections", r, err, s.ids, s.conns)
	}
	s.drop, s.lose = 1, true
	if r, err = c.Send(ctx, Command{Command: "a.b"}); err != nil || !r.OK || r.Duplicate {
		t.Fatalf("dropped, then carried out: %+v, %v", r, err)
	}
	s.drop, s.lose, s.refuse = 1, false, true
	if _, err = c.Send(ctx, Command{Command: "a.b", ID: "one"}); !errors.Is(err, ErrUnknown) || !strings.Contains(err.Error(), "one") {
		t.Fatalf("refused when sent again: %v", err)
	}
	s.drop = 9
	if _, err = c.Send(ctx, Command{Command: "a.b"}); !errors.Is(err, ErrUnknown) {
		t.Fatalf("never answered: %v", err)
	}
	if _, err = New("http://127.0.0.1:1", "", "").Send(ctx, Command{Command: "a.b"}); err == nil || errors.Is(err, ErrUnknown) {
		t.Fatalf("never sent: %v", err)
	}
}

// A client that works for someone says so with every command, unless the
// command names another.
func TestNamesItsActor(t *testing.T) {
	s, url, ctx := start(t, time.Hour)
	c := New(url, "ana", "pw")
	defer c.Close()
	c.Actor = "claude-code"
	for _, cmd := range []Command{{Command: "a.b"}, {Command: "a.b", Actor: "chat"}} {
		if _, err := c.Send(ctx, cmd); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.actors) != 2 || s.actors[0] != "claude-code" || s.actors[1] != "chat" {
		t.Errorf("sent as %v", s.actors)
	}
}
