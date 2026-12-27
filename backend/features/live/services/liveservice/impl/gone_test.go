package impl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/live/presence"
	"github.com/SgtFlame/foundation/backend/features/live/services/liveservice"
)

// gone is a live service with presence, for connections that end.
func gone(t *testing.T, reg *extensions.Registry) (*service, *presence.Presence) {
	t.Helper()
	here := presence.New(natsd.StartTest(t).JS(), nil)
	return New(WithPresence(here), WithRegistry(reg)).(*service), here
}

// connected is a connection present in objects.
func connected(t *testing.T, svc liveservice.Service, here *presence.Presence, sock liveservice.Socket, c guestConn, objects ...string) chan struct{} {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Serve(liveservice.ServeArgs{ServiceArgs: user(), Socket: sock})
	}()
	c.expect("hello", "")
	for _, o := range objects {
		c.sock.in <- mustJSON(map[string]any{"type": "presence", "object": o, "state": map[string]any{}})
	}
	for _, o := range objects {
		until(t, "present in "+o, func() bool { return isHere(here, o) })
	}
	return done
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func isHere(here *presence.Presence, object string) bool {
	return here.Here(context.Background(), features.LocalPrincipal().TenantID, object)
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not in time: %s", what)
		}
	}
}

func objects(prefix string, n int) []string {
	list := make([]string, n)
	for i := range list {
		list[i] = fmt.Sprintf("thing.%s%d", prefix, i)
	}
	return list
}

func newSock() *chanSocket {
	return &chanSocket{in: make(chan []byte, 64), out: make(chan []byte, 256)}
}

// A connection that ends, or leaves an object, while its presence is being
// refreshed is gone at once: the refresh does not put it back for another
// 30 seconds (forge 099-061).
func TestARefreshDoesNotBringPresenceBack(t *testing.T) {
	svc, here := gone(t, extensions.NewRegistry())
	svc.presenceEvery = time.Millisecond
	for i := range 40 {
		sock := newSock()
		c := guestConn{t, sock}
		in := objects(fmt.Sprintf("a%d-", i), 4)
		done := connected(t, svc, here, sock, c, in...)
		if i%2 == 0 {
			for _, o := range in {
				sock.in <- mustJSON(map[string]any{"type": "presence", "object": o, "leave": true})
			}
			sock.in <- mustJSON(map[string]any{"type": "ping"})
			c.expect("pong", "")
		} else {
			close(sock.in)
			<-done
		}
		time.Sleep(5 * time.Millisecond) // a refresh that was under way
		for _, o := range in {
			if isHere(here, o) {
				t.Fatalf("round %d: still present in %s", i, o)
			}
		}
		if i%2 == 0 {
			close(sock.in)
			<-done
		}
	}
}

// slowExtension takes its time to close, as a UI session saving does.
type slowExtension struct{ closing, finish chan struct{} }

func (s slowExtension) Handle(string, json.RawMessage) {}
func (s slowExtension) Close()                         { close(s.closing); <-s.finish }

// A connection's presence goes before the rest of it is put away, so a
// page loaded again does not meet the one it replaces (forge 099-061).
func TestPresenceGoesFirst(t *testing.T) {
	reg := extensions.NewRegistry()
	slow := slowExtension{make(chan struct{}), make(chan struct{})}
	live.Extensions.Register(reg, live.Extension{
		Descriptor: extensions.Descriptor{ID: "test.slow"}, Frames: []string{"slow"},
		Attach: func(live.Conn) live.ConnHandler { return slow },
	})
	svc, here := gone(t, reg)
	sock := newSock()
	done := connected(t, svc, here, sock, guestConn{t, sock}, "thing.a")
	close(sock.in)
	<-slow.closing
	if isHere(here, "thing.a") {
		t.Error("still present while the connection is put away")
	}
	close(slow.finish)
	<-done
}

// quietSocket is a socket whose other end may stop answering.
type quietSocket struct {
	*chanSocket
	answers func() bool
}

func (s quietSocket) Ping(ctx context.Context) error {
	if s.answers() {
		return nil
	}
	<-ctx.Done()
	return errors.New("no answer")
}

// A connection whose other end has vanished without closing it (a computer
// asleep, a network gone) ends, and its presence with it; one that answers
// stays (forge 099-061).
func TestAConnectionThatNoLongerAnswersEnds(t *testing.T) {
	svc, here := gone(t, extensions.NewRegistry())
	svc.aliveEvery, svc.aliveWithin = 10*time.Millisecond, 50*time.Millisecond

	silent := make(chan struct{})
	open := func(object string, answers func() bool) chan struct{} {
		sock := newSock()
		return connected(t, svc, here, quietSocket{sock, answers}, guestConn{t, sock}, object)
	}
	stays := open("thing.stays", func() bool { return true })
	ends := open("thing.ends", func() bool {
		select {
		case <-silent:
			return false
		default:
			return true
		}
	})
	time.Sleep(10 * svc.aliveEvery)
	select {
	case <-ends:
		t.Fatal("ended while it answered")
	default:
	}
	close(silent)
	select {
	case <-ends:
	case <-time.After(5 * time.Second):
		t.Fatal("the silent connection stayed open")
	}
	if isHere(here, "thing.ends") {
		t.Error("the silent connection is still present")
	}
	select {
	case <-stays:
		t.Error("the connection that answers ended")
	default:
	}
}
