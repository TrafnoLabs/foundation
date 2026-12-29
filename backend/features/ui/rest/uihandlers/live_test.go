package uihandlers

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/ui/services/uiservice"
)

type testConn struct {
	live.Conn
	sent chan any
}

func (c testConn) ID() string                 { return "c" }
func (c testConn) Args() features.ServiceArgs { return features.ServiceArgs{} }
func (c testConn) Send(frame any)             { c.sent <- frame }
func (c testConn) ArgsFor(string) (features.ServiceArgs, *features.ServiceResponse) {
	return c.Args(), nil
}

// testService sends a session's tree and returns from Open only when let to,
// as a busy server does.
type testService struct {
	uiservice.Service
	let  chan struct{}
	seen chan string
}

func (s testService) Open(args uiservice.OpenArgs) uiservice.OpenResponse {
	args.Send("tree")
	<-s.let
	return uiservice.OpenResponse{Session: &ui.Session{}, Common: features.OK()}
}
func (s testService) Event(args uiservice.EventArgs) { s.seen <- args.Handler }
func (s testService) Close(uiservice.CloseArgs)      { s.seen <- "closed" }

func testHandler() (*uiConn, testConn, testService) {
	c := testConn{sent: make(chan any, 9)}
	s := testService{let: make(chan struct{}, 9), seen: make(chan string, 9)}
	return &uiConn{c: c, service: s, sessions: map[string]*ui.Session{}, tenants: map[string]features.ServiceArgs{}, opening: map[string]*opening{}}, c, s
}

func next[T any](t *testing.T, ch chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("nothing came")
		panic("")
	}
}

// What the browser asks as soon as it has the tree, such as the page of a
// link it followed, waits for the session, in order, and is not refused.
func TestAskedAsItOpens(t *testing.T) {
	u, c, s := testHandler()
	u.Handle("ui.open", json.RawMessage(`{"session":"a","page":"p"}`))
	next(t, c.sent) // the tree
	for _, h := range []string{"one", "two"} {
		u.Handle("ui.event", json.RawMessage(`{"session":"a","handler":"`+h+`"}`))
	}
	u.Handle("ui.close", json.RawMessage(`{"session":"a"}`))
	u.Handle("ui.event", json.RawMessage(`{"session":"b","handler":"other"}`))
	if f, ok := next(t, c.sent).(ui.ErrorFrame); !ok || f.Session != "b" || f.ErrorCode != "session_not_open" {
		t.Fatalf("a session nobody opens: %+v", f)
	}
	s.let <- struct{}{}
	if got := []string{next(t, s.seen), next(t, s.seen), next(t, s.seen)}; !slices.Equal(got, []string{"one", "two", "closed"}) {
		t.Fatalf("ran %v", got)
	}
	if len(c.sent) > 0 {
		t.Fatalf("refused: %+v", <-c.sent)
	}
}

// Closed and opened again before it was open, as a page drawn twice does: the
// one opened last stays, and what is asked of it is answered.
func TestOpenedAgainAsItOpens(t *testing.T) {
	u, c, s := testHandler()
	u.Handle("ui.open", json.RawMessage(`{"session":"a","page":"p"}`))
	next(t, c.sent)
	u.Handle("ui.close", json.RawMessage(`{"session":"a"}`))
	u.Handle("ui.open", json.RawMessage(`{"session":"a","page":"p"}`))
	next(t, c.sent)
	s.let <- struct{}{}
	s.let <- struct{}{}
	u.Handle("ui.event", json.RawMessage(`{"session":"a","handler":"press"}`))
	if got := next(t, s.seen); got != "press" {
		t.Fatalf("it %s", got)
	}
	if len(c.sent) > 0 {
		t.Fatalf("refused: %+v", <-c.sent)
	}
}

// A connection that ends while a session opens leaves none behind.
func TestEndsAsItOpens(t *testing.T) {
	u, c, s := testHandler()
	u.Handle("ui.open", json.RawMessage(`{"session":"a","page":"p"}`))
	next(t, c.sent)
	u.Close()
	s.let <- struct{}{}
	if got := next(t, s.seen); got != "closed" {
		t.Fatal(got)
	}
}
