package connections_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/connectors/connectorstest"
	"github.com/SgtFlame/foundation/backend/features/connectors/hooks"
	"github.com/SgtFlame/foundation/backend/features/connectors/hooks/verify"
	connectorsnodes "github.com/SgtFlame/foundation/backend/features/connectors/nodes"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const secret = "hunter2-very-secret"

// sink collects a subscription's latest value.
type sink struct {
	mu  sync.Mutex
	v   any
	got chan struct{}
}

func (s *sink) Snapshot(data any, _ live.Position) {
	raw, _ := json.Marshal(data)
	s.mu.Lock()
	_ = json.Unmarshal(raw, &s.v)
	s.mu.Unlock()
	select {
	case s.got <- struct{}{}:
	default:
	}
}
func (s *sink) Change(d live.Delta, _ live.Position) {
	s.mu.Lock()
	s.v = live.Apply(s.v, d)
	s.mu.Unlock()
	select {
	case s.got <- struct{}{}:
	default:
	}
}
func (s *sink) Failed(resp features.ServiceResponse) { panic(resp.Message) }

func (s *sink) json() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, _ := json.Marshal(s.v)
	return string(raw)
}

func (f *fixture) query(as features.ServiceArgs, id string, params any) *sink {
	f.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	f.t.Cleanup(cancel)
	as.Ctx = ctx
	raw, _ := json.Marshal(params)
	snk := &sink{got: make(chan struct{}, 1)}
	if fail := f.subs.Open(subscribe.OpenArgs{ServiceArgs: as, Query: id, Params: raw, Sink: snk}); fail != nil {
		f.t.Fatal(fail.Message)
	}
	select {
	case <-snk.got:
	case <-time.After(3 * time.Second):
		f.t.Fatalf("%s sent nothing", id)
	}
	return snk
}

// A connection's secret goes to the SecretStore and is in no response,
// event, op, query result, log line, tool result or call on the bus; the
// adapter's session opens with it all the same, through cx.resolve.
func TestSecretNeverShown(t *testing.T) {
	logs := &syncBuffer{}
	if err := logging.Setup(logs, "json", slog.LevelDebug); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logging.Setup(os.Stderr, "text", slog.LevelInfo) })
	f := setup(t)
	// Every message on the bus but the replies to cx.resolve, which carry
	// the settings to the adapter
	var traffic syncBuffer
	var resolveReplies sync.Map
	tap, err := f.srv.Connect("tap")
	if err != nil {
		t.Fatal(err)
	}
	defer tap.Close()
	if _, err := tap.Subscribe(">", func(m *nats.Msg) {
		if strings.HasPrefix(m.Subject, "cx.resolve.") {
			resolveReplies.Store(m.Reply, true)
		}
		if _, ok := resolveReplies.Load(m.Subject); ok {
			return
		}
		fmt.Fprintf(&traffic, "%s %v %s\n", m.Subject, m.Header, m.Data)
	}); err != nil {
		t.Fatal(err)
	}
	_ = tap.Flush()
	f.serve(connectorstest.Options("s", nil))
	f.online("test.secure")

	res := f.ok("connection.create", "", map[string]any{"type": "test.secure", "name": "Support", "settings": map[string]any{"user": "u"}, "secrets": map[string]any{"password": secret}})
	c := f.connection(res.Target, res.Seq)
	raw, _ := json.Marshal(res)
	if strings.Contains(string(raw), secret) || c.Secrets["password"] == "" || f.secrets.count() != 1 {
		t.Fatalf("the create: %s, the connection %+v, %d secrets stored", raw, c, f.secrets.count())
	}
	out, e := f.call(args(), c.ID, "echo", `{"text":"hello"}`)
	if e != nil || out["text"] != "hello" {
		t.Fatalf("echo through the connection: %v %v", out, e)
	}
	// An update with an empty secret keeps it; a new one replaces it
	res = f.ok("connection.update", c.ID, map[string]any{"settings": map[string]any{"user": "v"}, "secrets": map[string]any{"password": ""}})
	if c2 := f.connection(c.ID, res.Seq); c2.Secrets["password"] != c.Secrets["password"] || c2.Settings["user"] != "v" {
		t.Errorf("an empty secret did not keep it: %+v", c2)
	}
	res = f.ok("connection.update", c.ID, map[string]any{"secrets": map[string]any{"password": secret + "-2"}})
	if c2 := f.connection(c.ID, res.Seq); c2.Secrets["password"] == c.Secrets["password"] {
		t.Errorf("a new secret did not replace it: %+v", c2)
	}
	if out, e := f.call(args(), c.ID, "echo", `{"text":"again"}`); e != nil || out["text"] != "again" {
		t.Fatalf("echo after the update: %v %v", out, e)
	}
	list := f.query(args(), "connections.list", map[string]any{"contract": connectorstest.ContractRef})
	describe := f.query(args(), "connections.describe", map[string]any{"id": c.ID})
	if !strings.Contains(list.json(), `"password":{"set":true}`) || !strings.Contains(describe.json(), `"password":{"set":true}`) {
		t.Errorf("the queries do not say the secret is set:\n%s\n%s", list.json(), describe.json())
	}
	// The tool
	var tool tools.Tool
	for _, x := range tools.Tools.All(f.reg) {
		if x.ID == "connection.test" {
			tool = x
		}
	}
	result, err := tool.Run(tools.Call{ServiceArgs: args(), Args: json.RawMessage(`{"id":"` + c.ID + `"}`)})
	toolRaw, _ := json.Marshal(result)
	if err != nil || result.Content["ok"] != true {
		t.Errorf("connection.test: %s %v", toolRaw, err)
	}
	// Every event committed on the def stream
	stream, err := f.p.Stream(context.Background(), 1, live.AreaDefinitions)
	if err != nil {
		t.Fatal(err)
	}
	var events strings.Builder
	info, _ := stream.Info(context.Background())
	for seq := uint64(1); seq <= info.State.LastSeq; seq++ {
		if m, err := stream.GetMsg(context.Background(), seq); err == nil {
			events.Write(m.Data)
		}
	}
	time.Sleep(100 * time.Millisecond)
	for what, text := range map[string]string{"an event or op": events.String(), "a query": list.json() + describe.json(), "the bus": traffic.String(),
		"a log line": logs.String(), "a tool result": string(toolRaw)} {
		if strings.Contains(text, secret) {
			t.Errorf("the secret is in %s:\n%s", what, text)
		}
	}
	if !strings.Contains(traffic.String(), "cx.call.1.test_secure."+c.ID+".echo") {
		t.Fatalf("the tap saw no call:\n%s", traffic.String())
	}
	// Deleting forgets every version of the secret
	f.keep()
	f.ok("connection.delete", c.ID, map[string]any{})
	eventually(t, "the secrets purged", 3*time.Second, func() bool { return f.secrets.count() == 0 })
}

func installPolicy(t *testing.T, f *fixture) *authz.Policy {
	appDB, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(appDB, authz.Models()...); err != nil {
		t.Fatal(err)
	}
	authz.Contribute(f.reg)
	connections.ContributeAccess(f.reg)
	connectors.ContributeAccess(f.reg)
	pol := authz.NewPolicy(appDB, f.reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	for _, g := range []authz.GrantArgs{
		{UserID: 1, RoleID: authz.RoleEditor, Resource: "tenant:1"},
		{UserID: 2, RoleID: authz.RoleEditor, Resource: "tenant:1"},
		{UserID: 3, RoleID: authz.RoleAdmin, Resource: "tenant:1"},
	} {
		if _, err := pol.Grant(context.Background(), nil, g); err != nil {
			t.Fatal(err)
		}
	}
	return pol
}

// A user's own connection is theirs: another member may not call it, nor
// a trigger of an app; a tenant connection needs connection.manage to
// make and use to call.
func TestUseRequired(t *testing.T) {
	f := setup(t)
	installPolicy(t, f)
	f.serve(connectorstest.Options("s", nil))
	f.online("test.secure")
	mine := f.create(map[string]any{"type": "test.secure", "name": "Mine", "settings": map[string]any{"user": "u"}, "secrets": map[string]any{"password": "p"}})
	if mine.Owner != "user:1" {
		t.Fatalf("owner %q", mine.Owner)
	}
	if _, e := f.call(user(1), mine.ID, "echo", `{"text":"x"}`); e != nil {
		t.Fatalf("the owner's call: %v", e)
	}
	if _, e := f.call(user(2), mine.ID, "echo", `{"text":"x"}`); e == nil || e.Code != connectors.CodeAuth {
		t.Errorf("another member called a user's connection: %v", e)
	}
	if _, e := f.call(user(3), mine.ID, "echo", `{"text":"x"}`); e == nil {
		t.Errorf("an administrator called a user's own connection")
	}
	// An Editor may not make a tenant connection; an Administrator may
	if res := f.doAs(user(2), "connection.create", "", map[string]any{"type": "test.secure", "name": "Shared", "owner": "tenant", "settings": map[string]any{"user": "u"}, "secrets": map[string]any{"password": "p"}}); res.Common.Code < 300 {
		t.Errorf("an Editor made a tenant connection")
	}
	n := f.secrets.count()
	res := f.doAs(user(3), "connection.create", "", map[string]any{"type": "test.secure", "name": "Shared", "owner": "tenant", "settings": map[string]any{"user": "u"}, "secrets": map[string]any{"password": "p"}})
	if res.Common.Code >= 300 || f.secrets.count() != n+1 {
		t.Fatalf("an Administrator's tenant connection: %+v %+v", res.Common, res.Problems)
	}
	shared := f.connection(res.Target, res.Seq)
	if _, e := f.call(user(2), shared.ID, "echo", `{"text":"x"}`); e != nil {
		t.Errorf("an Editor (execute) could not use a tenant connection: %v", e)
	}
	// A trigger filtered to a connection its app may not use is refused
	te, _ := livenodes.TriggerEventOf(f.reg, connectorsnodes.On)
	app := features.ServiceArgs{Ctx: context.Background(), Principal: features.AppPrincipal(1, "watcher")}
	cfg, _ := json.Marshal(map[string]any{"contract": connectorstest.ContractRef, "event": "finished", "connection": mine.ID})
	if _, _, err := te.Subjects(app, "watcher", cfg); err == nil || !strings.Contains(err.Error(), "may not use") {
		t.Errorf("a trigger on another's connection: %v", err)
	}
	cfg, _ = json.Marshal(map[string]any{"contract": connectorstest.ContractRef, "event": "finished"})
	if _, subjects, err := te.Subjects(app, "watcher", cfg); err != nil || subjects[0] != "cx.event.1.*.test_echo.finished" {
		t.Errorf("an unfiltered trigger: %v %v", subjects, err)
	}
	if te.Accept(app, cfg, live.Event{Target: live.Target{ID: mine.ID}}) {
		t.Errorf("an unfiltered trigger accepted an event of a connection its app may not use")
	}
}

// The test connector's event source reaches a trigger once per event: a
// holder that stores no cursor for its last events and is stopped makes
// its successor in another process emit them again, and JetStream drops
// them by their ids; the successor resumes from the cursor.
func TestEventSource(t *testing.T) {
	f := setup(t)
	f.keep()
	f.runJobs()
	f.installWatcher("")
	a := f.serve(connectorstest.Options("a", nil))
	f.online("test.secure")
	c := f.create(map[string]any{"type": "test.secure", "name": "Feed", "owner": "tenant", "settings": map[string]any{"user": "u", "events": 3, "loseCursorFrom": 3},
		"secrets": map[string]any{"password": "p"}, "options": map[string]any{"pollInterval": "1s"}})
	eventually(t, "the source listed", 3*time.Second, func() bool { _, ok := f.source(c.ID); return ok })
	eventually(t, "three hits", 5*time.Second, func() bool { return len(f.hits.all()) >= 3 })
	sources := f.query(args(), "connectors.sources", map[string]any{})
	eventually(t, "the holder shown", 3*time.Second, func() bool { return strings.Contains(sources.json(), `"adapter":"test-a"`) })
	// Polled again and again: event 3 has no cursor, so it is emitted each
	// pass, and dropped as a duplicate
	time.Sleep(2500 * time.Millisecond)
	a()
	b := f.serve(connectorstest.Options("b", nil))
	_ = b
	eventually(t, "the second process holding it", 5*time.Second, func() bool { return strings.Contains(sources.json(), `"adapter":"test-b"`) })
	time.Sleep(1500 * time.Millisecond)
	got := f.hits.all()
	if len(got) != 3 {
		t.Fatalf("hits %v, want j-1, j-2, j-3 once each", got)
	}
	// The cursor kept: more events reach the trigger, each once
	res := f.ok("connection.update", c.ID, map[string]any{"settings": map[string]any{"events": 5, "loseCursorFrom": nil}})
	f.connection(c.ID, res.Seq)
	eventually(t, "five hits", 6*time.Second, func() bool { return len(f.hits.all()) >= 5 })
	time.Sleep(1500 * time.Millisecond)
	seen := map[any]int{}
	for _, h := range f.hits.all() {
		seen[h]++
	}
	for i := 1; i <= 5; i++ {
		if seen[fmt.Sprintf("j-%d", i)] != 1 {
			t.Errorf("j-%d reached the trigger %d times: %v", i, seen[fmt.Sprintf("j-%d", i)], f.hits.all())
		}
	}
	// Paused, it is listed no more
	f.ok("connection.update", c.ID, map[string]any{"options": map[string]any{"paused": true, "pollInterval": "1s"}})
	eventually(t, "the source gone", 3*time.Second, func() bool { _, ok := f.source(c.ID); return !ok })
}

// An exclusive type served by two adapter instances never has two
// sessions open on one connection.
func TestExclusive(t *testing.T) {
	f := setup(t)
	f.serve(connectorstest.Options("a", nil))
	f.serve(connectorstest.Options("b", nil))
	f.online("test.exclusive")
	c := f.create(map[string]any{"type": "test.exclusive", "name": "Mailbox", "settings": map[string]any{"user": "u"}, "secrets": map[string]any{"password": "p"}})
	var wg sync.WaitGroup
	var failed atomic.Int64
	by := sync.Map{}
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, e := f.call(args(), c.ID, "echo", `{"text":"x"}`)
			if e != nil {
				t.Log(e)
				failed.Add(1)
				return
			}
			by.Store(out["by"], true)
		}()
	}
	wg.Wait()
	if failed.Load() > 0 {
		t.Errorf("%d calls failed", failed.Load())
	}
	if n := connectorstest.Sessions.Max(c.ID); n != 1 {
		t.Errorf("%d sessions were open at once on an exclusive connection", n)
	}
}

// A ledger hit returns the stored result with no request on the bus, also
// when the first send ran in another process.
func TestLedger(t *testing.T) {
	f := setup(t)
	var served connectorstest.Counter
	f.serve(connectorstest.Options("a", &served))
	f.online("test.secure")
	c := f.create(map[string]any{"type": "test.secure", "name": "Jobs", "settings": map[string]any{"user": "u"}, "secrets": map[string]any{"password": "p"}})
	out, e := f.call(args(), c.ID, "start", `{"id":"k1","text":"export"}`)
	if e != nil || out["jobId"] != "j-k1" || served.N() != 1 {
		t.Fatalf("the first start: %v %v (%d served)", out, e, served.N())
	}
	// Another process: its own NATS connection and dispatcher
	nc, err := f.srv.Connect("other")
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	var calls atomic.Int64
	tap, _ := f.srv.Connect("tap")
	defer tap.Close()
	_, _ = tap.Subscribe("cx.call.>", func(*nats.Msg) { calls.Add(1) })
	_ = tap.Flush()
	other := &connectors.Dispatcher{NC: nc, Registry: f.deps.Registry, Connections: connections.Connections{Deps: func() connections.Deps { return f.deps }}, Timeout: 3 * time.Second}
	raw, e := other.Call(args(), connectors.Call{Contract: connectorstest.ContractRef, Operation: "start", Connection: c.ID, Args: json.RawMessage(`{"id":"k1","text":"export"}`)})
	time.Sleep(100 * time.Millisecond)
	if e != nil || !strings.Contains(string(raw), "j-k1") || served.N() != 1 || calls.Load() != 0 {
		t.Errorf("the retry: %s %v (%d served, %d calls on the bus)", raw, e, served.N(), calls.Load())
	}
	if _, e := other.Call(args(), connectors.Call{Contract: connectorstest.ContractRef, Operation: "start", Connection: c.ID, Args: json.RawMessage(`{"id":"k2"}`)}); e != nil || served.N() != 2 {
		t.Errorf("another key: %v (%d served)", e, served.N())
	}
}

// The time a key's work began is the first process's, for every try, and
// says nothing of the result (forge 393e).
func TestLedgerBegin(t *testing.T) {
	f := setup(t)
	nc, err := f.srv.Connect("other")
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	other, err := connectors.BooksOn(nc)
	if err != nil {
		t.Fatal(err)
	}
	ctx, here := context.Background(), connectors.InJetStream(f.p.JetStream())
	first, err := here.LedgerBegin(ctx, 1, "c1", "make", "k1")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	again, err := other.LedgerBegin(ctx, 1, "c1", "make", "k1")
	if err != nil || !again.Equal(first) {
		t.Errorf("a retry elsewhere began %v, not %v (%v)", again, first, err)
	}
	if next, err := other.LedgerBegin(ctx, 1, "c1", "make", "k2"); err != nil || !next.After(first) {
		t.Errorf("another key began %v (%v)", next, err)
	}
	if e, ok, err := connectors.LedgerGet(ctx, f.p.JetStream(), 1, "c1", "make", "k1"); ok || err != nil {
		t.Errorf("a begun key has a result: %+v %v", e, err)
	}
}

// An auth error from a call and from an event source each mark the
// connection errored and stop its source; connection.update starts it
// again.
func TestAuthStatus(t *testing.T) {
	f := setup(t)
	f.keep()
	f.serve(connectorstest.Options("a", nil))
	f.online("test.secure")
	c := f.create(map[string]any{"type": "test.secure", "name": "Inbox", "owner": "tenant", "settings": map[string]any{"user": "u"},
		"secrets": map[string]any{"password": "wrong"}, "options": map[string]any{"pollInterval": "1s"}})
	// The call: its session's sign-in is refused
	if _, e := f.call(args(), c.ID, "echo", `{"text":"x"}`); e == nil || e.Code != connectors.CodeAuth {
		t.Fatalf("a refused password: %v", e)
	}
	status := func(want string) {
		t.Helper()
		eventually(t, "status "+want, 3*time.Second, func() bool {
			got, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
			return got.Status == want
		})
	}
	status(connections.StatusError)
	f.installWatcher("")
	time.Sleep(300 * time.Millisecond)
	if _, ok := f.source(c.ID); ok {
		t.Errorf("an errored connection has a source")
	}
	if _, e := f.call(args(), c.ID, "echo", `{"text":"x"}`); e == nil || e.Retryable() {
		t.Errorf("a call on an errored connection: %v", e)
	}
	// Updated with a good password, it runs again; its source then fails
	// to sign in on its own
	res := f.ok("connection.update", c.ID, map[string]any{"secrets": map[string]any{"password": "good"}, "settings": map[string]any{"failWatch": "auth"}})
	if got := f.connection(c.ID, res.Seq); got.Status != connections.StatusOK {
		t.Errorf("an update did not clear the error: %+v", got)
	}
	eventually(t, "the source's auth error recorded", 5*time.Second, func() bool {
		got, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
		return got.Status == connections.StatusError && strings.Contains(got.LastError, "as asked")
	})
	eventually(t, "the source stopped again", 3*time.Second, func() bool { _, ok := f.source(c.ID); return !ok })
	res = f.ok("connection.update", c.ID, map[string]any{"settings": map[string]any{"failWatch": nil}})
	if got := f.connection(c.ID, res.Seq); got.Status != connections.StatusOK {
		t.Errorf("an update did not clear the error: %+v", got)
	}
	eventually(t, "the source back", 3*time.Second, func() bool { _, ok := f.source(c.ID); return ok })
	status(connections.StatusOK)
	// connection.test records ok
	if res, err := connections.Test(args(), f.deps, c.ID); err != nil || !res.OK {
		t.Errorf("connection.test: %+v %v", res, err)
	}
}

// Each connection command's inverse restores the connection, and undoing
// the undo makes it again (forge 06a's property, for 07c's commands).
func TestEveryOpUndoes(t *testing.T) {
	f := setup(t)
	f.serve(connectorstest.Options("a", nil))
	f.online("test.secure")
	c := f.create(map[string]any{"type": "test.secure", "name": "Undo", "settings": map[string]any{"user": "u"}, "secrets": map[string]any{"password": "p"}})
	state := func(seq uint64) string {
		got := f.connection(c.ID, seq)
		got.UpdatedAt, got.CheckedAt = time.Time{}, time.Time{}
		raw, _ := json.Marshal(got)
		return string(raw)
	}
	opOf := func(seq uint64) *live.LoggedOp {
		stream, _ := f.p.Stream(context.Background(), 1, live.AreaDefinitions)
		m, err := stream.GetMsg(context.Background(), seq)
		if err != nil {
			t.Fatal(err)
		}
		var e live.Event
		_ = json.Unmarshal(m.Data, &e)
		return e.Op
	}
	var seq uint64 = 1
	for _, st := range []struct {
		command string
		args    map[string]any
	}{
		{"connection.update", map[string]any{"settings": map[string]any{"user": "v", "events": 2}}},
		{"connection.update", map[string]any{"secrets": map[string]any{"password": "q"}}},
		{"connection.update", map[string]any{"options": map[string]any{"pollInterval": "5m", "since": "2026-01-01"}}},
		{"connection.rename", map[string]any{"name": "Renamed"}},
		{"connection.disable", map[string]any{}},
		{"connection.enable", map[string]any{}},
	} {
		before := state(seq)
		res := f.ok(st.command, c.ID, st.args)
		seq = res.Seq
		after := state(seq)
		op := opOf(res.Seq)
		if op == nil || len(op.Inverse) == 0 {
			t.Fatalf("%s: no inverse", st.command)
		}
		for _, inv := range op.Inverse {
			var a map[string]any
			_ = json.Unmarshal(inv.Args, &a)
			seq = f.ok(inv.Command, inv.Target, a).Seq
		}
		if got := state(seq); got != before {
			t.Errorf("%s: undoing gave\n  %s\nnot\n  %s", st.command, got, before)
		}
		var a map[string]any
		_ = json.Unmarshal(op.Inverse[0].Args, &a)
		_ = a
		seq = f.ok(st.command, c.ID, st.args).Seq
		if got := state(seq); st.command != "connection.update" || !strings.Contains(fmt.Sprint(st.args), "password") {
			if got != after {
				t.Errorf("%s: doing it again gave\n  %s\nnot\n  %s", st.command, got, after)
			}
		}
	}
	res := f.ok("connection.delete", c.ID, map[string]any{})
	if op := opOf(res.Seq); op == nil || op.Irreversible == "" {
		t.Errorf("delete is not irreversible: %+v", op)
	}
}

var (
	_ = adapter.Options{}
	_ = jetstream.KeyValueConfig{}
)

// A callback pushed to a connection's hook reaches its trigger once
// (forge 26b-1): the hook is made when a trigger listens to a callback
// event, a delivery repeated ten times or sent to two adapter processes at
// once is one event, a bad signature is refused, and deleting the
// connection drops the hook.
func TestCallbacks(t *testing.T) {
	f := setup(t)
	f.keep()
	f.runJobs()
	f.installWatcher("")
	f.serve(connectorstest.Options("a", nil))
	f.serve(connectorstest.Options("b", nil))
	f.online("test.secure")
	c := f.create(map[string]any{"type": "test.secure", "name": "Pushed", "owner": "tenant", "settings": map[string]any{"user": "u"},
		"secrets": map[string]any{"password": "p"}})
	var h hooks.Hook
	eventually(t, "the hook made", 5*time.Second, func() bool {
		var ok bool
		h, ok, _ = hooks.Of(context.Background(), f.srv.JS(), 1, c.ID)
		return ok
	})
	desc := f.query(args(), "connections.describe", map[string]any{"id": c.ID})
	eventually(t, "the hook described", 3*time.Second, func() bool { return strings.Contains(desc.json(), hooks.Path+h.ID) })
	hs := &hooks.Server{NC: f.srv.Conn(), JS: f.srv.JS()}
	post := func(secret string, body []byte) int {
		r := httptest.NewRequest(http.MethodPost, hooks.Path+h.ID, bytes.NewReader(body))
		for k, v := range verify.Sign("hmac-sha256", secret, body, time.Now()) {
			r.Header[k] = v
		}
		w := httptest.NewRecorder()
		hs.ServeHTTP(w, r)
		return w.Code
	}
	one := []byte(`{"id":"cb_1","jobId":"j-cb1"}`)
	for i := 0; i < 10; i++ {
		if code := post("p", one); code != 200 {
			t.Fatalf("delivery %d: %d", i, code)
		}
	}
	two := []byte(`{"id":"cb_2","jobId":"j-cb2"}`)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if code := post("p", two); code != 200 {
				t.Errorf("concurrent delivery: %d", code)
			}
		}()
	}
	wg.Wait()
	if code := post("wrong", []byte(`{"id":"cb_3","jobId":"j-cb3"}`)); code != 400 {
		t.Fatalf("a bad signature: %d", code)
	}
	eventually(t, "two hits", 5*time.Second, func() bool { return len(f.hits.all()) >= 2 })
	time.Sleep(time.Second)
	if got := f.hits.all(); len(got) != 2 || !slices.Contains(got, any("j-cb1")) || !slices.Contains(got, any("j-cb2")) {
		t.Fatalf("hits %v, want j-cb1 and j-cb2 once each", got)
	}
	f.ok("connection.delete", c.ID, map[string]any{})
	eventually(t, "the hook dropped", 5*time.Second, func() bool {
		_, ok, _ := hooks.Of(context.Background(), f.srv.JS(), 1, c.ID)
		return !ok
	})
	if code := post("p", []byte(`{"id":"cb_4","jobId":"j-cb4"}`)); code != 404 {
		t.Fatalf("a dropped hook: %d", code)
	}
}

// A connection's hook is registered with its service for the callback
// events triggers listen to, once however many processes reconcile at
// once; the signing secret the service gave verifies callbacks; it is
// removed when no trigger listens (forge 26b-2).
func TestHookRegistration(t *testing.T) {
	f := setup(t)
	f.live.PublicBase = "https://axiom.test/"
	f.deps = *f.live
	connectorstest.Hooks.Reset()
	f.installWatcher("")
	f.serve(connectorstest.Options("a", nil))
	f.online("test.secure")
	c := f.create(map[string]any{"type": "test.secure", "name": "Pushed", "owner": "tenant", "settings": map[string]any{"user": "u"},
		"secrets": map[string]any{"password": "p"}})
	var wg sync.WaitGroup
	for range 3 { // three processes' passes at once
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := connections.Reconcile(context.Background(), f.deps, 1); err != nil {
				t.Errorf("reconcile: %v", err)
			}
		}()
	}
	wg.Wait()
	var h *connections.HookState
	eventually(t, "the hook registered", 5*time.Second, func() bool {
		now, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
		h = now.Hook
		return h != nil && h.Registered
	})
	if !strings.HasPrefix(h.URL, "https://axiom.test"+hooks.Path) || !slices.Equal(h.Events, []string{"job.finished"}) {
		t.Fatalf("hook: %+v", h)
	}
	if err := connections.Reconcile(context.Background(), f.deps, 1); err != nil {
		t.Fatal(err)
	}
	calls := connectorstest.Hooks.Calls()
	if len(calls) != 1 || calls[0] != "register "+c.ID+" "+h.URL+" job.finished" {
		t.Fatalf("calls: %v", calls)
	}
	conn, err := adapter.ResolveOverBus(context.Background(), f.srv.Conn(), 1, "test.secure", c.ID)
	if err != nil || !strings.Contains(string(conn.Settings), `"hookSecret":"signing-`+c.ID+`"`) || !strings.Contains(string(conn.Settings), `"hookUrl":"`+h.URL+`"`) {
		t.Fatalf("resolved: %s %v", conn.Settings, err)
	}
	desc := f.query(args(), "connections.describe", map[string]any{"id": c.ID})
	eventually(t, "the registration described", 3*time.Second, func() bool { return strings.Contains(desc.json(), `"registered":true`) })
	if strings.Contains(desc.json(), "signing-") {
		t.Fatalf("the signing secret was shown: %s", desc.json())
	}
	// A callback signed with the service's secret is taken
	hk, _, _ := hooks.Of(context.Background(), f.srv.JS(), 1, c.ID)
	body := []byte(`{"id":"cb_r1","jobId":"j-r1"}`)
	r := httptest.NewRequest(http.MethodPost, hooks.Path+hk.ID, bytes.NewReader(body))
	for k, v := range verify.Sign("hmac-sha256", "signing-"+c.ID, body, time.Now()) {
		r.Header[k] = v
	}
	w := httptest.NewRecorder()
	(&hooks.Server{NC: f.srv.Conn(), JS: f.srv.JS()}).ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("a callback signed by the service: %d", w.Code)
	}
	// No trigger listens any more: the registration is removed
	f.ok("app.uninstall", "watcher", map[string]any{})
	eventually(t, "the hook removed", 5*time.Second, func() bool {
		_ = connections.Reconcile(context.Background(), f.deps, 1)
		now, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
		return now.Hook == nil && now.Secrets[connections.HookSecret] == ""
	})
	if calls := connectorstest.Hooks.Calls(); len(calls) != 2 || calls[1] != "unregister "+c.ID+" reg-"+c.ID {
		t.Fatalf("calls: %v", calls)
	}
}

// A type that receives callbacks but registers nothing (Amazon SES, Slack)
// gives the URL for a person to paste into the service, not an error
// (forge 099-081).
func TestHookPastedByHand(t *testing.T) {
	f := setup(t)
	f.live.PublicBase = "https://axiom.test/"
	f.deps = *f.live
	f.installWatcher("")
	o := connectorstest.Options("a", nil)
	for i := range o.Impls {
		o.Impls[i].Register = nil
	}
	f.serve(o)
	f.online("test.secure")
	c := f.create(map[string]any{"type": "test.secure", "name": "Pasted", "owner": "tenant", "settings": map[string]any{"user": "u"},
		"secrets": map[string]any{"password": "p"}})
	var h *connections.HookState
	eventually(t, "the hook to paste", 5*time.Second, func() bool {
		if err := connections.Reconcile(context.Background(), f.deps, 1); err != nil {
			t.Fatal(err)
		}
		now, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
		h = now.Hook
		return h != nil
	})
	if !h.Manual || h.Error != "" || !strings.HasPrefix(h.URL, "https://axiom.test"+hooks.Path) {
		t.Fatalf("hook: %+v", h)
	}
}

// A registration the service drops unless it is renewed is renewed by an
// update once it is within RenewBefore of expiring, and left alone before
// (forge 28j).
func TestHookRenewal(t *testing.T) {
	f := setup(t)
	f.live.PublicBase = "https://axiom.test/"
	f.deps = *f.live
	connectorstest.Hooks.Reset()
	connectorstest.Hooks.ExpireIn(2 * time.Hour) // inside RenewBefore
	f.installWatcher("")
	f.serve(connectorstest.Options("a", nil))
	f.online("test.secure")
	c := f.create(map[string]any{"type": "test.secure", "name": "Expiring", "owner": "tenant", "settings": map[string]any{"user": "u"},
		"secrets": map[string]any{"password": "p"}})
	var h *connections.HookState
	eventually(t, "the hook registered", 5*time.Second, func() bool {
		_ = connections.Reconcile(context.Background(), f.deps, 1)
		now, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
		h = now.Hook
		return h != nil && h.Registered
	})
	if h.Expires.IsZero() || time.Until(h.Expires) > 3*time.Hour {
		t.Fatalf("expires: %v", h.Expires)
	}
	connectorstest.Hooks.ExpireIn(7 * 24 * time.Hour) // a renewal lasts a week
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := connections.Reconcile(context.Background(), f.deps, 1); err != nil {
				t.Errorf("reconcile: %v", err)
			}
		}()
	}
	wg.Wait()
	eventually(t, "the hook renewed", 5*time.Second, func() bool {
		now, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
		h = now.Hook
		return h != nil && h.Registered && time.Until(h.Expires) > 6*24*time.Hour
	})
	if err := connections.Reconcile(context.Background(), f.deps, 1); err != nil {
		t.Fatal(err)
	}
	calls := connectorstest.Hooks.Calls()
	if len(calls) != 2 || !strings.HasPrefix(calls[0], "register "+c.ID) || calls[1] != "update "+c.ID+" "+h.URL+" job.finished" {
		t.Fatalf("calls: %v, want one register and one update", calls)
	}
	conn, err := adapter.ResolveOverBus(context.Background(), f.srv.Conn(), 1, "test.secure", c.ID)
	if err != nil || !strings.Contains(string(conn.Settings), `"hookSecret":"signing-`+c.ID+`"`) {
		t.Fatalf("the signing secret was not kept across the renewal: %s %v", conn.Settings, err)
	}
}

// Events a source's Watch backfilled while callbacks did not arrive
// reach the trigger once; their late callbacks are dropped as duplicates
// (forge 26b-2).
func TestBackfillThenLateCallbacks(t *testing.T) {
	f := setup(t)
	f.keep()
	f.runJobs()
	f.installWatcher("")
	f.serve(connectorstest.Options("a", nil))
	f.online("test.secure")
	c := f.create(map[string]any{"type": "test.secure", "name": "Feed", "owner": "tenant", "settings": map[string]any{"user": "u", "events": 3},
		"secrets": map[string]any{"password": "p"}, "options": map[string]any{"pollInterval": "1s"}})
	eventually(t, "three hits", 5*time.Second, func() bool { return len(f.hits.all()) >= 3 })
	var hk hooks.Hook
	eventually(t, "the hook made", 5*time.Second, func() bool {
		var ok bool
		hk, ok, _ = hooks.Of(context.Background(), f.srv.JS(), 1, c.ID)
		return ok
	})
	hs := &hooks.Server{NC: f.srv.Conn(), JS: f.srv.JS()}
	for i := 1; i <= 3; i++ {
		body := []byte(fmt.Sprintf(`{"id":"evt_%d","jobId":"j-%d","at":"2026-11-11T10:00:00Z"}`, i, i))
		r := httptest.NewRequest(http.MethodPost, hooks.Path+hk.ID, bytes.NewReader(body))
		for k, v := range verify.Sign("hmac-sha256", "p", body, time.Now()) {
			r.Header[k] = v
		}
		w := httptest.NewRecorder()
		hs.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("late callback %d: %d", i, w.Code)
		}
	}
	time.Sleep(1500 * time.Millisecond)
	if got := f.hits.all(); len(got) != 3 {
		t.Fatalf("hits %v, want j-1, j-2, j-3 once each", got)
	}
}

// A deleted connection's hook is removed at its service before its
// secrets are forgotten: cx.resolve still answers for it while it is
// cleaned up, and not after (forge 26b-2's leftover).
func TestDeletedConnectionUnregistersItsHook(t *testing.T) {
	f := setup(t)
	f.live.PublicBase = "https://axiom.test/"
	f.deps = *f.live
	connectorstest.Hooks.Reset()
	f.installWatcher("")
	f.serve(connectorstest.Options("a", nil))
	f.online("test.secure")
	f.keep()
	c := f.create(map[string]any{"type": "test.secure", "name": "Pushed", "owner": "tenant", "settings": map[string]any{"user": "u"},
		"secrets": map[string]any{"password": "p"}})
	eventually(t, "the hook registered", 5*time.Second, func() bool {
		_ = connections.Reconcile(context.Background(), f.deps, 1)
		now, _, _ := connections.Get(context.Background(), f.p, 1, c.ID)
		return now.Hook != nil && now.Hook.Registered
	})
	f.ok("connection.delete", c.ID, map[string]any{})
	eventually(t, "the hook unregistered", 10*time.Second, func() bool {
		calls := connectorstest.Hooks.Calls()
		return len(calls) == 2 && calls[1] == "unregister "+c.ID+" reg-"+c.ID
	})
	eventually(t, "the secrets forgotten", 5*time.Second, func() bool {
		_, err := adapter.ResolveOverBus(context.Background(), f.srv.Conn(), 1, "test.secure", c.ID)
		return err != nil
	})
}

// A correlated trigger starts only on callbacks whose correlation key a
// record holds, and is given that record (forge 26b-2).
func TestCorrelatedCallbacks(t *testing.T) {
	f := setup(t)
	f.live.Correlate = func(_ features.ServiceArgs, entity, field string, key any) (map[string]any, bool, error) {
		if entity == "invoice" && field == "job" && key == "j-paid" {
			return map[string]any{"_id": "inv1", "job": key}, true, nil
		}
		return nil, false, nil
	}
	f.deps = *f.live
	f.keep()
	f.runJobs()
	f.installWatcherOf("", map[string]any{"entity": "invoice", "field": "job"})
	f.serve(connectorstest.Options("a", nil))
	f.online("test.secure")
	c := f.create(map[string]any{"type": "test.secure", "name": "Pushed", "owner": "tenant", "settings": map[string]any{"user": "u"},
		"secrets": map[string]any{"password": "p"}})
	var h hooks.Hook
	eventually(t, "the hook made", 5*time.Second, func() bool {
		var ok bool
		h, ok, _ = hooks.Of(context.Background(), f.srv.JS(), 1, c.ID)
		return ok
	})
	hs := &hooks.Server{NC: f.srv.Conn(), JS: f.srv.JS()}
	for _, body := range []string{`{"id":"cb_x","jobId":"j-other"}`, `{"id":"cb_p","jobId":"j-paid"}`} {
		r := httptest.NewRequest(http.MethodPost, hooks.Path+h.ID, bytes.NewReader([]byte(body)))
		for k, v := range verify.Sign("hmac-sha256", "p", []byte(body), time.Now()) {
			r.Header[k] = v
		}
		w := httptest.NewRecorder()
		hs.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d", body, w.Code)
		}
	}
	eventually(t, "the paid invoice's hit", 5*time.Second, func() bool { return len(f.hits.all()) >= 1 })
	time.Sleep(time.Second)
	got := f.hits.all()
	if len(got) != 1 {
		t.Fatalf("hits %v, want the paid invoice once", got)
	}
	if rec, _ := got[0].(map[string]any); rec["_id"] != "inv1" {
		t.Fatalf("hit %v", got[0])
	}
}

// Whoever may read a record that holds a connection makes its event source
// look now (forge 099-066): one that waits an hour between looks, and one
// whose Watch never returns.
func TestFetchNow(t *testing.T) {
	for name, settings := range map[string]map[string]any{
		"polled":   {"user": "u", "events": 1},
		"followed": {"user": "u", "events": 1, "push": true},
	} {
		t.Run(name, func(t *testing.T) {
			connectorstest.More.Store(0)
			t.Cleanup(func() { connectorstest.More.Store(0) })
			f := setup(t)
			f.keep()
			f.runJobs()
			f.installHolder()
			f.serve(connectorstest.Options("a", nil))
			f.serve(connectorstest.Options("b", nil))
			f.online("test.secure")
			c := f.create(map[string]any{"type": "test.secure", "name": "Feed", "owner": "tenant", "settings": settings,
				"secrets": map[string]any{"password": "p"}, "options": map[string]any{"pollInterval": "1h"}})
			held := f.ok("record.create", "", map[string]any{"entity": "holderAccount", "values": map[string]any{"name": "Feed", "conn": c.ID}}).Target
			eventually(t, "the first event", 6*time.Second, func() bool { return len(f.hits.all()) == 1 })
			connectorstest.More.Store(1)
			time.Sleep(500 * time.Millisecond)
			if n := len(f.hits.all()); n != 1 {
				t.Fatalf("%d events before anyone asked", n)
			}
			n, err := connections.FetchHeld(args(), *f.live, "holderAccount", held)
			if err != nil || n != 1 {
				t.Fatalf("asked %d sources, %v; want one, by the one instance that runs it", n, err)
			}
			eventually(t, "the second event", 3*time.Second, func() bool { return len(f.hits.all()) == 2 })
			if _, err := connections.FetchHeld(args(), *f.live, "holderAccount", "nobody"); err == nil {
				t.Error("a record that is not there was fetched for")
			}
		})
	}
}
