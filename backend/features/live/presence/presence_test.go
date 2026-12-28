package presence

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

type feed struct {
	args   features.ServiceArgs
	object string
	sent   chan []Entry
}

func (f feed) Args() features.ServiceArgs { return f.args }
func (f feed) Context() context.Context   { return f.args.Ctx }
func (f feed) Params() json.RawMessage    { return json.RawMessage(`{"object":"` + f.object + `"}`) }
func (f feed) Store() live.Store          { return nil }
func (f feed) Snapshot(data any, _ live.Position) {
	f.send(data.(json.RawMessage))
}
func (f feed) Change(d live.Delta, _ live.Position) { f.send(d.Value) }
func (f feed) send(raw json.RawMessage) {
	var e []Entry
	_ = json.Unmarshal(raw, &e)
	f.sent <- e
}

func (f feed) until(t *testing.T, conn string) {
	t.Helper()
	late := time.After(20 * time.Second)
	for {
		select {
		case list := <-f.sent:
			for _, e := range list {
				if e.Connection == conn {
					return
				}
			}
		case <-late:
			t.Fatalf("%s was never seen in %s", conn, f.object)
		}
	}
}

// The bucket is in NATS's memory: when NATS restarts under a running
// server, people are seen again, on pages open since before and on new
// ones (forge 099-036).
func TestNATSRestarts(t *testing.T) {
	old := lookEvery
	lookEvery = 300 * time.Millisecond
	t.Cleanup(func() { lookEvery = old })
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	o := &server.Options{Host: "127.0.0.1", Port: -1, JetStream: true, StoreDir: t.TempDir(), NoLog: true, NoSigs: true}
	start := func() *server.Server {
		ns, err := server.NewServer(o)
		if err != nil {
			t.Fatal(err)
		}
		ns.Start()
		if !ns.ReadyForConnections(10 * time.Second) {
			t.Fatal("NATS does not start")
		}
		o.Port = ns.Addr().(*net.TCPAddr).Port // the same one next time
		return ns
	}
	ns := start()
	t.Cleanup(func() { ns.Shutdown() })
	nc, err := nats.Connect(ns.ClientURL(), nats.MaxReconnects(-1), nats.ReconnectWait(50*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	p := New(js, nil)
	who := features.LocalPrincipal()
	args := features.ServiceArgs{Ctx: ctx, Principal: who}
	watch := func(object string) feed {
		f := feed{args: args, object: object, sent: make(chan []Entry, 100)}
		go func() {
			if err := p.run(f); err != nil && ctx.Err() == nil {
				t.Errorf("watching %s: %v", object, err)
			}
		}()
		return f
	}
	set := func(object, conn string) {
		t.Helper()
		if err := p.Set(ctx, who, object, conn, nil); err != nil {
			t.Fatalf("%s in %s: %v", conn, object, err)
		}
	}

	open := watch("app.tasks")
	set("app.tasks", "before")
	open.until(t, "before")

	// Not looked for again by itself: what finds it gone makes it again
	p.mu.Lock()
	b := p.buckets[who.TenantID]
	p.mu.Unlock()
	b.mu.Lock()
	b.seen = time.Now().Add(time.Hour)
	b.mu.Unlock()
	ns.Shutdown()
	ns.WaitForShutdown()
	ns = start()
	for i := 0; ; i++ {
		if _, err := js.AccountInfo(ctx); err == nil {
			break
		} else if i == 100 {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := js.KeyValue(ctx, "presence_1"); err == nil {
		t.Fatal("the bucket outlived the restart, so this tests nothing")
	}

	p.Clear(ctx, who.TenantID, "app.tasks", "before")
	fresh := watch("app.new")
	set("app.new", "new")
	fresh.until(t, "new")

	set("app.tasks", "after")
	open.until(t, "after")
}
