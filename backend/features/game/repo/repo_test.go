package gamerepo_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/connectors/git/gittest"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamerepo "github.com/SgtFlame/foundation/backend/features/game/repo"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
)

type obj = map[string]any

// repository is the one the tests keep a game in, on the Git test server.
const repository = "tester/the-mill"

type stack struct {
	t    *testing.T
	p    *project.Projections
	bus  *bus.Bus
	deps gamerepo.Deps
	git  adapter.Session
	mu   sync.Mutex
	jobs []live.Job // enqueued, still to run
	asks int        // calls made to the connector
}

func newStack(t *testing.T) *stack {
	st := &stack{t: t}
	reg := extensions.NewRegistry()
	var liveDeps livenodes.Deps
	var draftDeps drafts.Deps
	var gameDeps game.Deps
	var branchDeps branches.Deps
	cognitionnodes.Contribute(reg)
	drafts.Contribute(reg, func() drafts.Deps { return draftDeps })
	livenodes.Contribute(reg, func() livenodes.Deps { return liveDeps })
	game.ContributeAccess(reg)
	game.Contribute(reg, func() game.Deps { return gameDeps })
	branches.Contribute(reg, func() branches.Deps { return branchDeps })
	gamerepo.Contribute(reg, func() gamerepo.Deps { return st.deps })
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
	liveDeps = livenodes.Deps{Engine: eng, Bus: st.bus, Subscriptions: subscribe.New(st.p, reg), Store: st.p}
	st.bus.Resolve = livenodes.CommandFor(func() livenodes.Deps { return liveDeps })
	gameDeps = game.Deps{Store: st.p, Outbox: func(features.ServiceArgs, live.Area) error { return nil }}
	branchDeps = branches.Deps{Projections: st.p}

	server := gittest.New(nil)
	st.git, err = server.Impl().Open(adapter.Context{Context: context.Background(), Args: user(1), Connection: "host"}, adapter.Connection{ID: "host", Type: gittest.TypeID, Tenant: 1, Settings: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	st.deps = gamerepo.Deps{
		Store: st.p, Send: st.bus.Execute,
		States: branches.StatesOf(reg, func() branches.Deps { return branchDeps }),
		Name:   func(_ features.ServiceArgs, u uint64) string { return map[uint64]string{1: "Ann", 2: "Ben"}[u] },
		Call: func(args features.ServiceArgs, c connectors.Call) (json.RawMessage, *connectors.Error) {
			if c.Connection != "host" {
				return nil, connectors.Errorf(connectors.CodeNotFound, "no connection %s", c.Connection)
			}
			st.mu.Lock()
			st.asks++
			st.mu.Unlock()
			raw, err := st.git.Call(adapter.Context{Context: args.Context(), Args: args, Contract: c.Contract, Operation: c.Operation, Connection: c.Connection}, c.Operation, c.Args)
			if err == nil {
				return raw, nil
			}
			if e, ok := err.(*connectors.Error); ok {
				return nil, e
			}
			return nil, connectors.Errorf(connectors.CodeUnavailable, "%v", err)
		},
	}
	return st
}

func user(id uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: 1}}
}

// send sends a command as a person, on a branch of the game when named,
// and gives the code it was refused with, "" when it was not.
func (st *stack) send(as uint64, branch, typ, target string, args any) (bus.Result, string) {
	st.t.Helper()
	raw, _ := json.Marshal(args)
	app := ""
	if branch != "" {
		app = game.BranchOwner("the-mill")
	}
	res := st.bus.Execute(bus.Request{ServiceArgs: user(as), ID: fmt.Sprintf("t%d", features.NewTSID()), Type: typ, Target: target, App: app, Branch: branch, Args: raw})
	if res.Common.Code >= 300 {
		return res, res.Common.ErrorCode
	}
	return res, ""
}

func (st *stack) ok(as uint64, branch, typ, target string, args any) bus.Result {
	st.t.Helper()
	res, code := st.send(as, branch, typ, target, args)
	if code != "" {
		st.t.Fatalf("%s: %s %s %+v", typ, code, res.Common.Message, res.Problems)
	}
	return res
}

// host calls the Git test server; ctl drives it from outside.
func (st *stack) host(contract, op string, args obj) json.RawMessage {
	st.t.Helper()
	raw, _ := json.Marshal(args)
	out, err := st.git.Call(adapter.Context{Context: context.Background(), Args: user(1), Contract: contract, Operation: op, Connection: "host"}, op, raw)
	if err != nil {
		st.t.Fatalf("%s: %v", op, err)
	}
	return out
}

func (st *stack) ctl(op string, args obj) {
	st.t.Helper()
	args["repository"] = repository
	st.host(gittest.ControlRef, op, args)
}

func (st *stack) makeRepository() {
	st.host(git.HostingRef, "createRepository", obj{"account": "tester", "name": "the-mill", "key": "k1"})
}

// makeMill makes the game the tests keep: the sample.
func (st *stack) makeMill() {
	st.t.Helper()
	st.ok(1, "", "game.create", "the-mill", obj{"title": "The mill", "from": "sample"})
	st.ok(1, "", "game.layOutAreas", "the-mill", obj{})
}

func (st *stack) link(a gamerepo.LinkArgs) gamerepo.Linked {
	st.t.Helper()
	a.Connection, a.Repository = "host", repository
	out, err := gamerepo.Link(user(1), st.deps, a)
	if err != nil {
		st.t.Fatalf("link: %v", err)
	}
	return out
}

func (st *stack) refusedLink(what string, a gamerepo.LinkArgs, args features.ServiceArgs) {
	st.t.Helper()
	a.Connection, a.Repository = "host", repository
	if _, err := gamerepo.Link(args, st.deps, a); err == nil || !strings.Contains(err.Error(), what) {
		st.t.Fatalf("link: %v, want a refusal with %q", err, what)
	}
}

func (st *stack) sync(branch, want string) {
	st.t.Helper()
	got, err := gamerepo.Sync(user(1), st.deps, "the-mill", branch)
	if err != nil || got != want {
		st.t.Fatalf("sync %s: %s %v, want %s", branch, got, err, want)
	}
}

func (st *stack) state() game.Repo {
	st.t.Helper()
	_ = st.p.Settle(context.Background(), 1, game.RepoProjector)
	v, ok, err := st.p.Get(context.Background(), 1, game.RepoProjector, game.RepoType+".the-mill")
	var r game.Repo
	if err != nil || !ok || json.Unmarshal(v.Value, &r) != nil {
		st.t.Fatalf("no link: %v", err)
	}
	return r
}

func (st *stack) problem(branch, want string) {
	st.t.Helper()
	p := st.state().Branches[branch].Problem
	if want == "" && p != nil || want != "" && (p == nil || p.Code != want) {
		st.t.Fatalf("the problem of %s is %+v, want %q", branch, p, want)
	}
}

func (st *stack) commits(ref string) []git.Commit {
	st.t.Helper()
	var l git.Log
	_ = json.Unmarshal(st.host(git.RepoRef, "log", obj{"repository": repository, "ref": ref}), &l)
	return l.Commits
}

func (st *stack) file(ref, path string) string {
	st.t.Helper()
	var f git.File
	_ = json.Unmarshal(st.host(git.RepoRef, "readFile", obj{"repository": repository, "ref": ref, "path": path}), &f)
	return f.Content
}

func (st *stack) changed(base, head string) []string {
	st.t.Helper()
	var c git.Comparison
	_ = json.Unmarshal(st.host(git.RepoRef, "compare", obj{"repository": repository, "base": base, "head": head}), &c)
	return git.Paths(c.Changes)
}

func (st *stack) say(branch, words string) {
	st.t.Helper()
	st.ok(2, branch, "game.changePart", "", obj{"game": "the-mill", "kind": "dialogue", "id": "miller", "set": obj{"nodes": obj{"greet": obj{"text": words}}}})
}

func (st *stack) head(branch string) string {
	st.t.Helper()
	_ = st.p.Settle(context.Background(), 1, branches.Projector)
	r, ok := branches.GetRecord(context.Background(), st.p, 1, game.BranchOwner("the-mill"), branch)
	if !ok {
		st.t.Fatalf("no branch %s", branch)
	}
	return r.Head
}

// A game is written into an empty repository, and each commit of a branch
// after it, only what changed, however often the job runs
func TestWrittenOut(t *testing.T) {
	st := newStack(t)
	st.makeRepository()
	st.makeMill()
	if got := st.link(gamerepo.LinkArgs{Game: "the-mill"}); got.Found != gamerepo.FoundNothing {
		t.Fatalf("linked: %+v", got)
	}
	st.sync("main", gamerepo.SyncWritten)
	st.sync("main", gamerepo.SyncCurrent)
	if n := len(st.commits("main")); n != 2 { // the host's first, and the game
		t.Fatalf("%d commits on main, want 2", n)
	}
	if got := st.state().Branches["main"]; got.Commit != st.head("main") || got.Git != st.commits("main")[0].SHA {
		t.Fatalf("main stands at %+v", got)
	}
	if !strings.Contains(st.file("main", "game.json"), "The mill") {
		t.Fatal("the repository holds no game.json of the game")
	}

	// main changes there only by a pull request
	st.say("", "Not here.")
	if _, code := st.send(1, "", "game.commit", "", obj{"game": "the-mill", "message": "x"}); code != "game_main_kept" {
		t.Fatalf("a commit on main: %q", code)
	}
	// so its changes go to a branch, and main is as it was
	st.ok(2, "", "game.branch.create", "", obj{"game": "the-mill", "name": "words", "changes": true})
	changes := branches.ChangesOf(st.p.Registry(), func() branches.Deps { return branches.Deps{Projections: st.p} })
	if left, err := changes(user(1), live.Branch{App: game.BranchOwner("the-mill")}, st.head("main")); err != nil || len(left) != 0 {
		t.Fatalf("main still has changes: %v %v", left, err)
	}
	st.ok(2, "", "game.commit", "", obj{"game": "the-mill", "branch": "words", "message": "The miller is short"})
	st.say("words", "Good day.")
	st.ok(1, "", "game.commit", "", obj{"game": "the-mill", "branch": "words", "message": "The miller is kind"})
	st.sync("words", gamerepo.SyncWritten)
	log := st.commits("words")
	if len(log) != 4 || !strings.HasPrefix(log[1].Message, "The miller is short\n\nMade by Ben.") || !strings.HasPrefix(log[0].Message, "The miller is kind") || strings.Contains(log[0].Message, "Made by") {
		t.Fatalf("the branch's commits: %+v", log)
	}
	if got := st.changed("main", "words"); !slices.Equal(got, []string{"dialogues/miller.json"}) {
		t.Fatalf("written: %v", got)
	}
	if !strings.Contains(st.file("words", "dialogues/miller.json"), "Good day.") {
		t.Fatal("the branch does not hold its last words")
	}
	if _, code := st.send(1, "", "game.merge.request", "", obj{"game": "the-mill", "source": "words"}); code != "game_main_kept" {
		t.Fatalf("a merge into main: %q", code)
	}
}

// What stops a branch is said, nothing is written over, and what was
// committed is written once it is mended
func TestStopped(t *testing.T) {
	st := newStack(t)
	st.makeRepository()
	st.makeMill()
	st.link(gamerepo.LinkArgs{Game: "the-mill"})

	// The host does not answer: the run fails, to be tried again
	st.ctl("fail", obj{"operation": "commit", "times": 1, "kind": "unavailable"})
	if _, err := gamerepo.Sync(user(1), st.deps, "the-mill", "main"); err == nil {
		t.Fatal("a sync with the host away succeeded")
	}
	st.problem("main", gamerepo.ProblemUnreachable)
	st.sync("main", gamerepo.SyncWritten)
	st.problem("main", "")

	st.ok(1, "", "game.branch.create", "", obj{"game": "the-mill", "name": "words"})
	commit := func(words string) {
		t.Helper()
		st.say("words", words)
		st.ok(1, "", "game.commit", "", obj{"game": "the-mill", "branch": "words", "message": words})
	}
	commit("One.")
	st.ctl("setRepository", obj{"private": false})
	st.sync("words", gamerepo.SyncStopped)
	st.problem("words", gamerepo.ProblemPublic)
	st.ctl("setRepository", obj{"private": true, "gone": true})
	st.sync("words", gamerepo.SyncStopped)
	st.problem("words", gamerepo.ProblemGone)
	st.ctl("setRepository", obj{"gone": false})
	st.sync("words", gamerepo.SyncWritten)
	st.problem("words", "")

	st.ctl("push", obj{"branch": "words", "message": "Notes", "changes": []obj{{"path": "notes.md", "content": "Mine."}}})
	commit("Two.")
	st.sync("words", gamerepo.SyncStopped)
	st.problem("words", gamerepo.ProblemAhead)
	if n := len(st.commits("words")); n != 4 {
		t.Fatalf("%d commits: something was written over an outside one", n)
	}
	st.ctl("reset", obj{"branch": "words"})
	st.sync("words", gamerepo.SyncStopped)
	st.problem("words", gamerepo.ProblemBranchGone)
}

// A run that ended before it could say what it wrote writes nothing twice
func TestSaidLate(t *testing.T) {
	st := newStack(t)
	st.makeRepository()
	st.makeMill()
	st.link(gamerepo.LinkArgs{Game: "the-mill"})
	deaf := st.deps
	deaf.Send = func(r bus.Request) bus.Result {
		return bus.Result{Common: *r.Fail(503, fmt.Errorf("stopped here"))}
	}
	if _, err := gamerepo.Sync(user(1), deaf, "the-mill", "main"); err == nil {
		t.Fatal("the run said nothing and succeeded")
	}
	st.sync("main", gamerepo.SyncWritten)
	if n := len(st.commits("main")); n != 2 {
		t.Fatalf("%d commits on main, want 2", n)
	}
}

// A repository that holds the game is taken as it is; one with another
// version, a public one, and a person who may not are refused; and a game
// is made of what a repository holds
func TestTaken(t *testing.T) {
	st := newStack(t)
	st.makeRepository()
	st.refusedLink("holds no game", gamerepo.LinkArgs{}, user(1))
	st.makeMill()
	st.link(gamerepo.LinkArgs{Game: "the-mill"})
	st.refusedLink("kept in", gamerepo.LinkArgs{Game: "the-mill"}, user(1))
	st.sync("main", gamerepo.SyncWritten)
	st.ok(1, "", "game.repo.unlink", "the-mill", obj{})
	st.sync("main", gamerepo.SyncUnlinked)
	st.refusedLink("which is here already", gamerepo.LinkArgs{}, user(1))

	st.ctl("setRepository", obj{"private": false})
	st.refusedLink("is public", gamerepo.LinkArgs{Game: "the-mill"}, user(1))
	st.ctl("setRepository", obj{"private": true})
	guest := user(3)
	guest.Principal.Kind = features.PrincipalAnonymous
	st.refusedLink("administrator", gamerepo.LinkArgs{Game: "the-mill"}, guest)

	if got := st.link(gamerepo.LinkArgs{Game: "the-mill"}); got.Found != gamerepo.FoundSame {
		t.Fatalf("linked again: %+v", got)
	}
	st.sync("main", gamerepo.SyncCurrent)
	if got := st.state().Branches["main"]; got.Git != st.commits("main")[0].SHA {
		t.Fatalf("main stands at %+v", got)
	}
	st.ok(1, "", "game.repo.unlink", "the-mill", obj{})
	st.say("", "Another word.")
	st.refusedLink("1 of its files differ", gamerepo.LinkArgs{Game: "the-mill"}, user(1))

	// Elsewhere, the repository's game becomes one
	there := newStack(t)
	there.git = st.git
	if got := there.link(gamerepo.LinkArgs{}); got.Found != gamerepo.FoundGame || got.Game != "the-mill" {
		t.Fatalf("made of the repository: %+v", got)
	}
	there.sync("main", gamerepo.SyncCurrent)
	there.ok(1, "", "game.branch.create", "", obj{"game": "the-mill", "name": "back"})
	there.say("back", "From afar.")
	there.ok(1, "", "game.commit", "", obj{"game": "the-mill", "branch": "back", "message": "From afar"})
	there.sync("back", gamerepo.SyncWritten)
	if got := there.changed("main", "back"); !slices.Equal(got, []string{"dialogues/miller.json"}) {
		t.Fatalf("written from there: %v", got)
	}
}
