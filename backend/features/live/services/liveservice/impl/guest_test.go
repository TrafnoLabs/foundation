package impl

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/live/presence"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/services/liveservice"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
)

// chanSocket is a socket a test writes frames into and reads frames from.
type chanSocket struct {
	in  chan []byte
	out chan []byte
}

func (s *chanSocket) Read(ctx context.Context) (bool, []byte, error) {
	select {
	case m, ok := <-s.in:
		if !ok {
			return false, nil, errors.New("closed")
		}
		return false, m, nil
	case <-ctx.Done():
		return false, nil, ctx.Err()
	}
}

func (s *chanSocket) Write(ctx context.Context, binary bool, msg []byte) error {
	select {
	case s.out <- msg:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// guestBook is which tenants each user is a guest of.
type guestBook struct {
	mu sync.Mutex
	of map[uint64]map[uint64]bool
}

func (g *guestBook) Guest(_ context.Context, user, tenant uint64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.of[user][tenant]
}

func (g *guestBook) set(user, tenant uint64, on bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.of[user] == nil {
		g.of[user] = map[uint64]bool{}
	}
	g.of[user][tenant] = on
}

// guestCore is the live core with a command and query marked for guests
// beside ones that are not.
func guestCore(t *testing.T) liveservice.Service {
	t.Helper()
	reg := extensions.NewRegistry()
	area := live.AppArea("test")
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: "test.counter"}, Title: "Counters", Area: area,
		Fold: func(f live.Fold) (json.RawMessage, error) {
			var c count
			if f.State != nil {
				_ = json.Unmarshal(f.State, &c)
			}
			c.Value++
			return json.Marshal(c)
		},
	})
	decide := func(d live.Decision) ([]live.NewEvent, []live.Problem) {
		return []live.NewEvent{{Type: "incremented", Data: map[string]int{"by": 1}}}, nil
	}
	live.Commands.Register(reg, live.Command{
		Descriptor: extensions.Descriptor{ID: "test.increment"}, Title: "Increment", Area: area, TargetType: "counter",
		Projection: "test.counter", Action: "test.write", Events: []string{"incremented"}, Decide: decide, Guests: true,
	})
	live.Commands.Register(reg, live.Command{
		Descriptor: extensions.Descriptor{ID: "test.reset"}, Title: "Reset", Area: area, TargetType: "counter",
		Projection: "test.counter", Action: "test.write", Events: []string{"incremented"}, Decide: decide,
	})
	run := live.ValueOf("test.counter", func(live.Feed) (string, error) { return "counter.main", nil }, json.RawMessage(`{"value":0}`))
	live.Queries.Register(reg, live.Query{Descriptor: extensions.Descriptor{ID: "test.count"}, Title: "Count", Run: run, Guests: true, Model: live.ModelMay})
	live.Queries.Register(reg, live.Query{Descriptor: extensions.Descriptor{ID: "test.secret"}, Title: "Secret", Run: run})
	ns := natsd.StartTest(t)
	here := presence.New(ns.JS(), nil)
	presence.Contribute(reg, func() *presence.Presence { return here })
	p := project.New(ns.JS(), reg)
	t.Cleanup(p.Close)
	return New(WithBus(bus.New(p)), WithSubscriptions(subscribe.New(p, reg)), WithStore(p), WithRegistry(reg))
}

type guestConn struct {
	t    *testing.T
	sock *chanSocket
}

// send writes a frame with its type, as the browser does.
func (g guestConn) send(frame any) {
	b, _ := json.Marshal(frame)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	switch frame.(type) {
	case liveservice.CommandFrame:
		m["type"] = "command"
	case liveservice.SubscribeFrame:
		m["type"] = "subscribe"
	}
	b, _ = json.Marshal(m)
	g.sock.in <- b
}

// expect reads frames until one of type kind about id (its id or sub).
func (g guestConn) expect(kind, id string) map[string]any {
	g.t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case b := <-g.sock.out:
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			if m["type"] == kind && (id == "" || m["id"] == id || m["sub"] == id) {
				return m
			}
		case <-deadline:
			g.t.Fatalf("no %s for %s", kind, id)
		}
	}
}

// A guest's connection runs each frame in the tenant it names, only while
// the user is a guest there, and only what is marked for guests (forge
// 68d-1).
func TestGuestFrames(t *testing.T) {
	svc := guestCore(t)
	book := &guestBook{of: map[uint64]map[uint64]bool{}}
	const guest = uint64(4242)
	book.set(guest, 7, true)
	book.set(guest, 8, true)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sock := &chanSocket{in: make(chan []byte, 16), out: make(chan []byte, 256)}
	session := features.Principal{Kind: features.PrincipalUser, UserID: guest, Guest: true}
	go svc.Serve(liveservice.ServeArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: session}, Socket: sock, Guests: book})
	g := guestConn{t, sock}
	if hello := g.expect("hello", ""); hello["guest"] != true {
		t.Fatalf("hello %v", hello)
	}

	// A command marked for guests commits in each tenant they are a guest of.
	for i, tenant := range []string{"7", "8"} {
		id := "inc-" + tenant
		g.send(liveservice.CommandFrame{ID: id, Command: "test.increment", Target: "main", Tenant: tenant})
		if ack := g.expect2(id); ack["type"] != "ack" {
			t.Fatalf("command %d: %v", i, ack)
		}
	}
	g.send(liveservice.CommandFrame{ID: "inc-8b", Command: "test.increment", Target: "main", Tenant: "8"})
	if ack := g.expect2("inc-8b"); ack["type"] != "ack" {
		t.Fatalf("second command in 8: %v", ack)
	}
	// Each tenant's subscription sees only that tenant's counter.
	g.reaches("t7", "7", 1)
	g.reaches("t8", "8", 2)
	// Not in a tenant they are no guest of, nor with no tenant at all.
	for _, tenant := range []string{"9", ""} {
		id := "inc-x" + tenant
		g.send(liveservice.CommandFrame{ID: id, Command: "test.increment", Target: "main", Tenant: tenant})
		if r := g.expect2(id); r["type"] != "rejected" || r["errorCode"] != "not_a_guest" {
			t.Fatalf("tenant %q: %v", tenant, r)
		}
	}
	// A command not marked for guests is refused.
	g.send(liveservice.CommandFrame{ID: "reset", Command: "test.reset", Target: "main", Tenant: "7"})
	if r := g.expect2("reset"); r["type"] != "rejected" || r["errorCode"] != "not_for_guests" {
		t.Fatalf("unmarked command: %v", r)
	}

	// A query marked for guests opens; one not marked is refused.
	g.send(liveservice.SubscribeFrame{Sub: "s1", Query: "test.count", Tenant: "7"})
	g.expect("snapshot", "s1")
	g.send(liveservice.SubscribeFrame{Sub: "s2", Query: "test.secret", Tenant: "7"})
	if e := g.expect("subError", "s2"); e["errorCode"] != "not_for_guests" {
		t.Fatalf("unmarked query: %v", e)
	}

	// Presence outside the Nexus app's records is refused, as a refusal and
	// not as a failure of the server, which would raise an alert (forge
	// 099-043).
	g.send(liveservice.SubscribeFrame{Sub: "p1", Query: "live.presence", Params: json.RawMessage(`{"object":"people.online"}`), Tenant: "7"})
	if e := g.expect("subError", "p1"); e["errorCode"] != "not_for_guests" || e["code"] != float64(403) || e["message"] != "guests cannot see who is here" {
		t.Fatalf("presence outside: %v", e)
	}
	g.send(liveservice.SubscribeFrame{Sub: "p2", Query: "live.presence", Params: json.RawMessage(`{"object":"record_nexusChannel.c1"}`), Tenant: "7"})
	g.expect("snapshot", "p2")

	// Once the membership ends, the next frame there is refused.
	book.set(guest, 7, false)
	g.send(liveservice.CommandFrame{ID: "after", Command: "test.increment", Target: "main", Tenant: "7"})
	if r := g.expect2("after"); r["type"] != "rejected" || r["errorCode"] != "not_a_guest" {
		t.Fatalf("after leaving: %v", r)
	}
	g.send(liveservice.SubscribeFrame{Sub: "s3", Query: "test.count", Tenant: "7"})
	if e := g.expect("subError", "s3"); e["errorCode"] != "not_a_guest" {
		t.Fatalf("query after leaving: %v", e)
	}
}

// expect2 reads frames until an ack or a rejection of command id.
func (g guestConn) expect2(id string) map[string]any {
	g.t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case b := <-g.sock.out:
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			if (m["type"] == "ack" || m["type"] == "rejected") && m["id"] == id {
				return m
			}
		case <-deadline:
			g.t.Fatalf("no answer to %s", id)
		}
	}
}

// A member's connection never reads the guest book and ignores tenant.
func TestMemberFramesIgnoreTenant(t *testing.T) {
	svc := guestCore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sock := &chanSocket{in: make(chan []byte, 16), out: make(chan []byte, 256)}
	go svc.Serve(liveservice.ServeArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.LocalPrincipal()}, Socket: sock})
	g := guestConn{t, sock}
	g.send(liveservice.CommandFrame{ID: "r", Command: "test.reset", Target: "main", Tenant: "99"})
	if r := g.expect2("r"); r["type"] != "ack" {
		t.Fatalf("member command: %v", r)
	}
}

// reaches subscribes to the count in tenant until it reads want, failing
// on any other value once the projection has caught up past it.
func (g guestConn) reaches(sub, tenant string, want int) {
	g.t.Helper()
	g.send(liveservice.SubscribeFrame{Sub: sub, Query: "test.count", Tenant: tenant})
	deadline := time.After(10 * time.Second)
	for {
		select {
		case b := <-g.sock.out:
			var m struct {
				Type  string `json:"type"`
				Sub   string `json:"sub"`
				Data  *count `json:"data"`
				Delta *struct {
					Value *count `json:"value"`
				} `json:"delta"`
			}
			_ = json.Unmarshal(b, &m)
			if m.Sub != sub {
				continue
			}
			v := m.Data
			if m.Delta != nil {
				v = m.Delta.Value
			}
			if m.Type == "subError" {
				g.t.Fatalf("tenant %s: %s", tenant, b)
			}
			if v != nil && v.Value > want {
				g.t.Fatalf("tenant %s counts %d, want %d", tenant, v.Value, want)
			}
			if v != nil && v.Value == want {
				return
			}
		case <-deadline:
			g.t.Fatalf("tenant %s never counted %d", tenant, want)
		}
	}
}
