package gamemove_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/connectors/git/gittest"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamefiles "github.com/SgtFlame/foundation/backend/features/game/files"
	gamemove "github.com/SgtFlame/foundation/backend/features/game/move"
	gamerepo "github.com/SgtFlame/foundation/backend/features/game/repo"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
)

type obj = map[string]any

// The two tenants, and who is in them: Ann in both, Ben only here.
const (
	here, there = uint64(1), uint64(2)
	ann, ben    = uint64(1), uint64(2)
	repository  = "tester/the-mill"
)

var withSubjects = jetstream.WithSubjectFilter(">")

type noSecrets struct{}

func (noSecrets) Put(context.Context, config.SecretRef, string) (map[string]any, error) {
	return map[string]any{}, nil
}
func (noSecrets) Get(context.Context, config.SecretRef, map[string]any) (string, error) {
	return "", nil
}
func (noSecrets) Delete(context.Context, config.SecretRef) error { return nil }
func (noSecrets) Hints() bool                                    { return false }

type stack struct {
	t     *testing.T
	p     *project.Projections
	bus   *bus.Bus
	reg   *extensions.Registry
	repo  gamerepo.Deps
	conns connections.Deps
	move  gamemove.Deps
	conn  string // the connection to the Git test server
	mu    sync.Mutex
	hook  func() // runs once while the games are being copied
}

func newStack(t *testing.T) *stack {
	st := &stack{t: t}
	reg := extensions.NewRegistry()
	st.reg = reg
	reg.Declare(connectors.Contracts, connectors.Types, livenodes.TriggerEvents)
	var liveDeps livenodes.Deps
	var draftDeps drafts.Deps
	var gameDeps game.Deps
	var branchDeps branches.Deps
	var dataDeps data.Deps
	var entityDeps entities.Deps
	var jobDeps jobs.Deps
	cognitionnodes.Contribute(reg)
	drafts.Contribute(reg, func() drafts.Deps { return draftDeps })
	livenodes.Contribute(reg, func() livenodes.Deps { return liveDeps })
	entities.Contribute(reg, func() entities.Deps { return entityDeps })
	data.Contribute(reg, func() data.Deps { return dataDeps })
	jobs.Contribute(reg, func() jobs.Deps { return jobDeps })
	connections.Contribute(reg, func() connections.Deps { return st.conns })
	game.ContributeAccess(reg)
	game.Contribute(reg, func() game.Deps { return gameDeps })
	branches.Contribute(reg, func() branches.Deps { return branchDeps })
	gamerepo.Contribute(reg, func() gamerepo.Deps { return st.repo })
	ops.Contribute(reg)
	ops.ContributeUndo(reg, func() ops.Deps { return ops.Deps{Bus: st.bus, Store: st.p} })
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, cognition.Models()...); err != nil {
		t.Fatal(err)
	}
	srv := natsd.StartTest(t)
	st.p = project.New(srv.JS(), reg)
	t.Cleanup(st.p.Close)
	st.bus = bus.New(st.p)
	eng := engine.New(traces.In(gdb), reg, nil)
	eng.SetSource(drafts.Source{Store: st.p})
	draftDeps = drafts.Deps{Engine: eng, Projections: st.p}
	liveDeps = livenodes.Deps{Engine: eng, Bus: st.bus, Store: st.p}
	st.bus.Resolve = livenodes.CommandFor(func() livenodes.Deps { return liveDeps })
	gameDeps = game.Deps{Store: st.p, Outbox: func(features.ServiceArgs, live.Area) error { return nil }}
	branchDeps = branches.Deps{Projections: st.p}
	dataDeps = data.Deps{Projections: st.p, Bus: st.bus}
	entityDeps = entities.Deps{Projections: st.p}
	jobDeps = jobs.Deps{Projections: st.p, Bus: st.bus, Engine: eng}

	// The connectors, with the Git test server behind them
	registry := connectors.NewRegistry(reg, srv.JS())
	registry.SetCheckEvery(50 * time.Millisecond)
	t.Cleanup(registry.Close)
	conns := connections.Connections{Deps: func() connections.Deps { return st.conns }}
	dispatcher := &connectors.Dispatcher{NC: srv.Conn(), Registry: registry, Connections: conns, Failed: conns.Failed, Timeout: 5 * time.Second}
	st.conns = connections.Deps{Projections: st.p, Bus: st.bus, Registry: registry, Secrets: noSecrets{}, Dispatcher: dispatcher}
	ctx, cancel := context.WithCancel(context.Background())
	if err := connections.Serve(ctx, srv.Conn(), func() connections.Deps { return st.conns }); err != nil {
		t.Fatal(err)
	}
	nc, err := srv.Connect("gittest")
	if err != nil {
		t.Fatal(err)
	}
	files := recordsfiles.New(srv.JS())
	o := gittest.New(files).Options("gittest")
	o.AnnounceEvery = 100 * time.Millisecond
	done := make(chan error, 1)
	go func() { done <- adapter.Serve(ctx, nc, o) }()
	t.Cleanup(func() { cancel(); <-done; nc.Close() })

	st.repo = gamerepo.Deps{
		Store: st.p, Send: st.bus.Execute, Call: dispatcher.Call,
		Kept: gamefiles.Store{JetStreamFor: st.p.JetStreamFor, Look: gamefiles.InProcess}, Files: files,
		MayUse:  func(args features.ServiceArgs, _ string) bool { return args.Principal.UserID == ann },
		States:  branches.StatesOf(reg, func() branches.Deps { return branchDeps }),
		Changes: branches.ChangesOf(reg, func() branches.Deps { return branchDeps }),
		Name:    func(features.ServiceArgs, uint64) string { return "Ann" },
	}
	st.move = gamemove.Deps{
		Projections: st.p, Bus: st.bus, Connections: st.conns, Files: st.repo.Kept, Records: dataDeps, JetStream: srv.JS(),
		Tenants: func(_ context.Context, user uint64) ([]gamemove.Tenant, error) {
			out := []gamemove.Tenant{{ID: here, Name: "The mill's"}}
			if user == ann {
				out = append(out, gamemove.Tenant{ID: there, Name: "Ann's own"})
			}
			return out, nil
		},
		Member: func(_ context.Context, tenant, user uint64) bool {
			st.mu.Lock()
			hook := st.hook
			st.hook = nil
			st.mu.Unlock()
			if hook != nil {
				hook()
			}
			return tenant == here || user == ann
		},
		Watch: &keywatch.Watch{}, Drain: 2 * time.Second,
	}

	until(t, "the Git test server is there", func() bool {
		ti, ok, _ := registry.Type(context.Background(), here, gittest.TypeID)
		return ok && ti.Online
	})
	st.conn = st.ok(here, ann, "", "connection.create", "", obj{"type": gittest.TypeID, "name": "Mill's repositories"}).Target
	return st
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not within half a minute: %s", what)
		}
	}
}

func as(tenant, user uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: tenant}}
}

func (st *stack) send(tenant, user uint64, branch, typ, target string, args any) bus.Result {
	raw, _ := json.Marshal(args)
	app := ""
	if branch != "" {
		app = game.BranchOwner("the-mill")
	}
	return st.bus.Execute(bus.Request{ServiceArgs: as(tenant, user), ID: fmt.Sprintf("t%d", features.NewTSID()), Type: typ, Target: target, App: app, Branch: branch, Args: raw})
}

func (st *stack) ok(tenant, user uint64, branch, typ, target string, args any) bus.Result {
	st.t.Helper()
	res := st.send(tenant, user, branch, typ, target, args)
	if res.Common.Code >= 300 {
		st.t.Fatalf("%s: %s %+v", typ, res.Common.Message, res.Problems)
	}
	return res
}

func (st *stack) call(tenant uint64, contract, op string, args obj) json.RawMessage {
	st.t.Helper()
	raw, _ := json.Marshal(args)
	out, no := st.conns.Dispatcher.Call(as(tenant, ann), connectors.Call{Connection: st.conn, Contract: contract, Operation: op, Args: raw})
	if no != nil {
		st.t.Fatalf("%s: %v", op, no)
	}
	return out
}

func (st *stack) head(tenant uint64, branch string) string {
	st.t.Helper()
	_ = st.p.Settle(context.Background(), tenant, branches.Projector)
	r, ok := branches.GetRecord(context.Background(), st.p, tenant, game.BranchOwner("the-mill"), branch)
	if !ok {
		st.t.Fatalf("no branch %s", branch)
	}
	return r.Head
}

// files are a branch's files as its last commit has them.
func (st *stack) files(tenant uint64, branch string) map[string]json.RawMessage {
	st.t.Helper()
	states, err := st.repo.States(as(tenant, ann), st.head(tenant, branch))
	if err != nil {
		st.t.Fatal(err)
	}
	files, err := game.FilesOf(states)
	if err != nil {
		st.t.Fatal(err)
	}
	return files
}

func (st *stack) value(tenant uint64, projector, key string) string {
	st.t.Helper()
	if err := st.p.Settle(context.Background(), tenant, projector); err != nil {
		st.t.Fatal(err)
	}
	v, _, err := st.p.Get(context.Background(), tenant, projector, key)
	if err != nil {
		st.t.Fatal(err)
	}
	return string(v.Value)
}

func (st *stack) has(tenant uint64, projector, key string) bool {
	st.t.Helper()
	if err := st.p.Settle(context.Background(), tenant, projector); err != nil {
		st.t.Fatal(err)
	}
	_, ok, err := st.p.Get(context.Background(), tenant, projector, key)
	if err != nil {
		st.t.Fatal(err)
	}
	return ok
}

func (st *stack) sync(tenant uint64, branch, want string) {
	st.t.Helper()
	got, err := gamerepo.Sync(as(tenant, ann), st.repo, "the-mill", branch, "")
	if err != nil || got != want {
		st.t.Fatalf("sync %s: %s %v, want %s", branch, got, err, want)
	}
}

type made struct{ area, world, hash string }

// mill makes the sample game with an area, a world, a picture, a branch,
// two players' places and its repository.
func (st *stack) mill() made {
	st.t.Helper()
	var m made
	st.ok(here, ann, "", "game.create", "the-mill", obj{"title": "The mill", "from": "sample"})
	st.ok(here, ann, "", "game.layOutAreas", "the-mill", obj{})
	m.world = st.ok(here, ann, "", "game.createWorld", "", obj{"name": "Mill moon", "game": "the-mill", "generator": obj{"seed": 7}}).Target
	_ = st.p.Settle(context.Background(), here, game.AreasProjector)
	for _, sub := range st.subjects(here, game.AreaType) {
		if _, target, _, ok := live.TargetOf(sub); ok && target.Type == game.AreaType && (m.area == "" || target.ID < m.area) {
			m.area = target.ID
		}
	}
	if m.area == "" {
		st.t.Fatal("no areas")
	}
	for _, u := range []uint64{ann, ben} {
		st.ok(here, u, "", "game.reachStory", m.area, obj{"step": "arrive", "area": m.area, "x": 5, "z": 5})
	}
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, 9, 9)))
	kept, err := st.repo.Kept.Put(context.Background(), here, bytes.NewReader(b.Bytes()))
	if err != nil {
		st.t.Fatal(err)
	}
	m.hash = kept.SHA256
	st.ok(here, ann, "", "game.branch.create", "", obj{"game": "the-mill", "name": "bell"})
	st.ok(here, ann, "bell", "game.putPart", "", obj{"game": "the-mill", "kind": "asset", "id": "bell", "value": obj{"id": "bell", "type": "png", "title": "The bell", "sha256": kept.SHA256, "size": kept.Size}})
	st.ok(here, ann, "", "game.commit", "", obj{"game": "the-mill", "branch": "bell", "message": "A bell"})
	st.call(here, git.HostingRef, "createRepository", obj{"account": "tester", "name": "the-mill", "key": "k1"})
	if _, err := gamerepo.Link(as(here, ann), st.repo, gamerepo.LinkArgs{Game: "the-mill", Connection: st.conn, Repository: repository}); err != nil {
		st.t.Fatal(err)
	}
	st.sync(here, "main", gamerepo.SyncWritten)
	st.sync(here, "bell", gamerepo.SyncWritten)
	return m
}

// run works on the moves, as a server process does, until stop.
func (st *stack) run(name string) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		gamemove.Run(ctx, func() gamemove.Deps { return st.move }, name, 50*time.Millisecond)
	}()
	stop = sync.OnceFunc(func() { cancel(); <-done })
	st.t.Cleanup(stop)
	return stop
}

func (st *stack) shown(id string) gamemove.Shown {
	st.t.Helper()
	l, err := gamemove.Mine(as(here, ann), st.move)
	if err != nil {
		st.t.Fatal(err)
	}
	for _, m := range l {
		if m.ID == id {
			return m
		}
	}
	return gamemove.Shown{}
}

func (st *stack) start(games ...string) string {
	st.t.Helper()
	id, err := gamemove.Start(as(here, ann), st.move, games, there)
	if err != nil {
		st.t.Fatal(err)
	}
	return id
}

// subjects are the subjects of a tenant's events that name one of the
// games' things.
func (st *stack) subjects(tenant uint64, names ...string) []string {
	st.t.Helper()
	var out []string
	for _, area := range []live.Area{live.AreaDefinitions, game.Area} {
		s, err := st.p.Stream(context.Background(), tenant, area)
		if err != nil {
			st.t.Fatal(err)
		}
		info, err := s.Info(context.Background(), withSubjects)
		if err != nil {
			st.t.Fatal(err)
		}
		for sub := range info.State.Subjects {
			if slices.ContainsFunc(names, func(n string) bool { return strings.Contains(sub, n) }) {
				out = append(out, sub)
			}
		}
	}
	return out
}

func (st *stack) gone(tenant uint64, m made) bool {
	ok, err := st.move.Files.Has(context.Background(), tenant, m.hash)
	return err == nil && !ok && len(st.subjects(tenant, "the-mill", m.area, m.world)) == 0
}

// A game goes with its history, branches, files, areas, worlds and places,
// and the connection to its repository, goes on being written there, and
// leaves nothing behind
func TestMove(t *testing.T) {
	st := newStack(t)
	m := st.mill()
	files, bell := st.files(here, "main"), st.files(here, "bell")
	head := st.head(here, "bell")
	area, world := st.value(here, game.AreasProjector, game.AreaType+"."+m.area), st.value(here, game.WorldsProjector, game.WorldType+"."+m.world)
	place := st.value(here, game.StoriesProjector, game.PackKey(m.area, ann))

	look, err := gamemove.Inspect(as(here, ann), st.move, []string{"the-mill"})
	if err != nil || look.Problem != "" || len(look.Tenants) != 1 || look.Tenants[0].Problem != "" || len(look.Connections) != 1 || look.Games[0].Repository != repository {
		t.Fatalf("look %+v %v", look, err)
	}
	// Somebody goes on working on it while it is copied
	st.hook = func() {
		st.ok(here, ben, "", "game.reachStory", m.area, obj{"step": "miller", "area": m.area, "x": 6, "z": 6})
		st.ok(here, ann, "bell", "game.changePart", "", obj{"game": "the-mill", "kind": "asset", "id": "bell", "set": obj{"title": "A louder bell"}})
	}
	st.run("one")
	id := st.start("the-mill")
	until(t, "it is moved", func() bool { s := st.shown(id); return s.State != "moving" })
	if s := st.shown(id); s.State != gamemove.OutcomeMoved || s.ToName != "Ann's own" || s.Done != s.Total || s.Total == 0 {
		t.Fatalf("%+v", s)
	}

	same := func(name string, got, want map[string]json.RawMessage) {
		t.Helper()
		if len(got) != len(want) || len(want) == 0 {
			t.Fatalf("%s: %d files, want %d", name, len(got), len(want))
		}
		for p, b := range want {
			if !bytes.Equal(got[p], b) {
				t.Fatalf("%s: %s is %s, want %s", name, p, got[p], b)
			}
		}
	}
	same("main", st.files(there, "main"), files)
	same("bell", st.files(there, "bell"), bell)
	if got := st.head(there, "bell"); got != head {
		t.Fatalf("head %s, want %s", got, head)
	}
	if got := st.value(there, game.AreasProjector, game.AreaType+"."+m.area); got != area {
		t.Fatalf("area %s\nwant %s", got, area)
	}
	if got := st.value(there, game.WorldsProjector, game.WorldType+"."+m.world); got != world {
		t.Fatalf("world %s\nwant %s", got, world)
	}
	if got := st.value(there, game.StoriesProjector, game.PackKey(m.area, ann)); got != place {
		t.Fatalf("place %s\nwant %s", got, place)
	}
	if st.has(there, game.StoriesProjector, game.PackKey(m.area, ben)) {
		t.Fatal("the place of somebody who is not there came along")
	}
	if ok, err := st.move.Files.Has(context.Background(), there, m.hash); err != nil || !ok {
		t.Fatalf("the picture is not there: %v", err)
	}

	// What was changed and not committed came along, and is committed and
	// written into the same repository
	st.sync(there, "main", gamerepo.SyncCurrent)
	st.ok(there, ann, "", "game.commit", "", obj{"game": "the-mill", "branch": "bell", "message": "Louder"})
	st.sync(there, "bell", gamerepo.SyncWritten)
	var f git.File
	_ = json.Unmarshal(st.call(there, git.RepoRef, "readFile", obj{"repository": repository, "ref": "bell", "path": "assets/bell.json"}), &f)
	if !strings.Contains(f.Content, "A louder bell") {
		t.Fatalf("the repository has %s", f.Content)
	}
	if c, ok, err := connections.Get(context.Background(), st.p, there, st.conn); err != nil || !ok || c.Owner != "user:1" || c.Options.Paused {
		t.Fatalf("connection %+v %v %v", c, ok, err)
	}

	until(t, "nothing is left here", func() bool { return st.gone(here, m) })
	if _, ok, _ := connections.Get(context.Background(), st.p, here, st.conn); ok {
		t.Fatal("the connection is still here")
	}
	if st.has(here, game.GamesProjector, game.GameType+".the-mill") || st.has(here, game.RepoProjector, game.RepoType+".the-mill") {
		t.Fatal("the game is still listed here")
	}
	// And it may come back
	back, err := gamemove.Inspect(as(there, ann), st.move, []string{"the-mill"})
	if err != nil || back.Problem != "" || back.Tenants[0].Problem != "" {
		t.Fatalf("back %+v %v", back, err)
	}
}

// A move that is stopped, or cannot go on, leaves the game as it was and
// nothing in the other tenant
func TestPutBack(t *testing.T) {
	st := newStack(t)
	m := st.mill()
	files := st.files(here, "bell")
	st.run("one")
	back := func(state string) gamemove.Shown {
		t.Helper()
		id := st.start("the-mill")
		until(t, "it is put back", func() bool { s := st.shown(id).State; return s != "moving" && s != "back" })
		s := st.shown(id)
		if s.State != state {
			t.Fatalf("%+v, want %s", s, state)
		}
		if !st.gone(there, m) {
			t.Fatalf("left there: %v", st.subjects(there, "the-mill", m.area, m.world))
		}
		if _, ok, _ := connections.Get(context.Background(), st.p, there, st.conn); ok {
			t.Fatal("the connection is still there")
		}
		if got := st.files(here, "bell"); len(got) != len(files) {
			t.Fatalf("%d files here, want %d", len(got), len(files))
		}
		if ok, err := st.move.Files.Has(context.Background(), here, m.hash); err != nil || !ok {
			t.Fatalf("the picture is gone here: %v", err)
		}
		return s
	}
	st.hook = func() {
		l, _ := gamemove.Mine(as(here, ann), st.move)
		if err := gamemove.Stop(as(here, ann), st.move, l[0].ID); err != nil {
			t.Errorf("stop: %v", err)
		}
	}
	back(gamemove.OutcomeStopped)
	st.hook = func() { st.ok(here, ann, "", "game.setArea", m.area, obj{"game": ""}) }
	if s := back(gamemove.OutcomeFailed); !strings.Contains(s.Problem, "taken out of its game") {
		t.Fatalf("problem %q", s.Problem)
	}
	st.sync(here, "bell", gamerepo.SyncCurrent)
}

// A server that stops while it moves a game goes on where it was
func TestGoesOn(t *testing.T) {
	st := newStack(t)
	m := st.mill()
	files := st.files(here, "bell")
	halted := make(chan struct{})
	var stop func()
	ready := make(chan struct{})
	st.hook = func() { <-ready; go func() { stop(); close(halted) }(); time.Sleep(200 * time.Millisecond) }
	id := st.start("the-mill")
	stop = st.run("one")
	close(ready)
	<-halted
	if s := st.shown(id); s.State != "moving" || len(st.subjects(there, "the-mill")) == 0 {
		t.Fatalf("stopped too early or too late: %+v", s)
	}
	st.run("two")
	until(t, "it is moved", func() bool { return st.shown(id).State == gamemove.OutcomeMoved })
	if got := st.files(there, "bell"); len(got) != len(files) {
		t.Fatalf("%d files, want %d", len(got), len(files))
	}
	until(t, "nothing is left here", func() bool { return st.gone(here, m) })
}

// Who may not, and what stands in the way, is said before anything moves
func TestRefused(t *testing.T) {
	st := newStack(t)
	st.mill()
	says := func(what string) {
		t.Helper()
		if _, err := gamemove.Start(as(here, ann), st.move, []string{"the-mill"}, there); err == nil || !strings.Contains(err.Error(), what) {
			t.Fatalf("%v, want %q", err, what)
		}
	}
	if _, err := gamemove.Start(as(here, ben), st.move, []string{"the-mill"}, there); err == nil || !strings.Contains(err.Error(), "not a member") {
		t.Fatalf("somebody who is not there: %v", err)
	}
	if _, err := gamemove.Start(as(here, ann), st.move, []string{"no-such"}, there); err == nil {
		t.Fatal("moved no game")
	}
	with := func(fn func(*gamemove.Deps), what string) {
		t.Helper()
		was := st.move
		fn(&st.move)
		says(what)
		st.move = was
	}
	with(func(d *gamemove.Deps) { d.Installed = func(_ context.Context, t uint64) bool { return t == here } }, "not installed there")
	with(func(d *gamemove.Deps) { d.Held = func() bool { return true } }, "restored from a backup")
	with(func(d *gamemove.Deps) {
		d.Tenants = func(context.Context, uint64) ([]gamemove.Tenant, error) {
			return []gamemove.Tenant{{ID: here, Name: "The mill's", KeepsIn: true}, {ID: there, Name: "Ann's own"}}, nil
		}
	}, "turned off")
	with(func(d *gamemove.Deps) {
		d.Tenants = func(context.Context, uint64) ([]gamemove.Tenant, error) {
			return []gamemove.Tenant{{ID: here, Name: "The mill's"}, {ID: there, Name: "Ann's own", Asks: true}}, nil
		}
	}, "two-factor")

	// Two games in repositories through one connection: each may go along,
	// and the connection stays with the one that does not
	st.ok(here, ann, "", "game.create", "the-other", obj{"title": "The other", "from": "sample"})
	st.call(here, git.HostingRef, "createRepository", obj{"account": "tester", "name": "the-other", "key": "k2"})
	if _, err := gamerepo.Link(as(here, ann), st.repo, gamerepo.LinkArgs{Game: "the-other", Connection: st.conn, Repository: "tester/the-other"}); err != nil {
		t.Fatal(err)
	}
	look, err := gamemove.Inspect(as(here, ann), st.move, []string{"the-mill"})
	if err != nil || len(look.With) != 1 || look.With[0].ID != "the-other" || !strings.Contains(look.Connections[0].Stays, "The other") {
		t.Fatalf("look %+v %v", look, err)
	}
	st.run("one")
	id := st.start("the-mill")
	says("moved")
	until(t, "the first is moved", func() bool { return st.shown(id).State == gamemove.OutcomeMoved })
	if _, ok, _ := connections.Get(context.Background(), st.p, here, st.conn); !ok {
		t.Fatal("the connection the other game uses is gone")
	}
	// The second goes through the connection that is there already
	st.start("the-other")
	until(t, "it is moved", func() bool {
		_, ok, _ := connections.Get(context.Background(), st.p, here, st.conn)
		return !ok
	})
	st.ok(there, ann, "", "game.create", "third", obj{"title": "Third", "from": "sample"})
	st.ok(here, ann, "", "game.create", "third", obj{"title": "Third", "from": "sample"})
	if _, err := gamemove.Start(as(here, ann), st.move, []string{"third"}, there); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("a second game of one id: %v", err)
	}
}
