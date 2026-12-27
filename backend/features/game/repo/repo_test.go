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
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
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
	gamebuild "github.com/SgtFlame/foundation/backend/features/game/build"
	gamefiles "github.com/SgtFlame/foundation/backend/features/game/files"
	gamerepo "github.com/SgtFlame/foundation/backend/features/game/repo"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
)

type obj = map[string]any

// repository is the one the tests keep a game in, on the Git test server.
const repository = "tester/the-mill"

type stack struct {
	t     *testing.T
	p     *project.Projections
	bus   *bus.Bus
	reg   *extensions.Registry
	deps  gamerepo.Deps
	subs  *subscribe.Subscriptions
	files *recordsfiles.Store
	git   adapter.Session
	mu    sync.Mutex
	jobs  int // times a command enqueued one
	asks  int // calls made to the connector
}

func newStack(t *testing.T) *stack {
	st := &stack{t: t}
	reg := extensions.NewRegistry()
	st.reg = reg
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
	ops.Contribute(reg)
	ops.ContributeUndo(reg, func() ops.Deps { return ops.Deps{Bus: st.bus, Store: st.p} })
	gamebuild.Contribute(reg, func() gamebuild.Deps {
		return gamebuild.Deps{Repo: st.deps, Store: st.p, Bus: st.bus, Subscriptions: st.subs}
	})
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
	st.subs = subscribe.New(st.p, reg)
	liveDeps = livenodes.Deps{Engine: eng, Bus: st.bus, Subscriptions: st.subs, Store: st.p}
	st.bus.Resolve = livenodes.CommandFor(func() livenodes.Deps { return liveDeps })
	gameDeps = game.Deps{Store: st.p, Outbox: func(features.ServiceArgs, live.Area) error { st.jobs++; return nil }}
	branchDeps = branches.Deps{Projections: st.p}

	st.files = recordsfiles.New(srv.JS())
	server := gittest.New(st.files)
	st.git, err = server.Impl().Open(adapter.Context{Context: context.Background(), Args: user(1), Connection: "host"}, adapter.Connection{ID: "host", Type: gittest.TypeID, Tenant: 1, Settings: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	st.deps = gamerepo.Deps{
		Store: st.p, Send: st.bus.Execute,
		Kept: gamefiles.Store{JetStreamFor: st.p.JetStreamFor, Look: gamefiles.InProcess}, Files: st.files,
		MayUse:  func(args features.ServiceArgs, _ string) bool { return args.Principal.UserID == 1 },
		States:  branches.StatesOf(reg, func() branches.Deps { return branchDeps }),
		Changes: branches.ChangesOf(reg, func() branches.Deps { return branchDeps }),
		Name:    func(_ features.ServiceArgs, u uint64) string { return map[uint64]string{1: "Ann", 2: "Ben"}[u] },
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
	got, err := gamerepo.Sync(user(1), st.deps, "the-mill", branch, "")
	if err != nil || got != want {
		st.t.Fatalf("sync %s: %s %v, want %s", branch, got, err, want)
	}
}

func (st *stack) keep(branch, side, want string) {
	st.t.Helper()
	got, err := gamerepo.Sync(user(1), st.deps, "the-mill", branch, side)
	if err != nil || got != want {
		st.t.Fatalf("sync %s keeping %s: %s %v, want %s", branch, side, got, err, want)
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
	if _, err := gamerepo.Sync(user(1), st.deps, "the-mill", "main", ""); err == nil {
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

	// Deleted there: nothing is made again or let go until a person says so
	st.ctl("reset", obj{"branch": "words"})
	commit("Two.")
	st.sync("words", gamerepo.SyncStopped)
	st.problem("words", gamerepo.ProblemBranchGone)
	st.keep("words", "here", gamerepo.SyncWritten)
	st.problem("words", "")
	if !strings.Contains(st.file("words", "dialogues/miller.json"), "Two.") {
		t.Fatal("the branch was not made there again")
	}
	st.ctl("reset", obj{"branch": "words"})
	st.sync("words", gamerepo.SyncStopped)
	st.keep("words", "there", gamerepo.SyncTaken)
	if _, code := st.send(1, "", "game.commit", "", obj{"game": "the-mill", "branch": "words", "message": "x"}); code != "branch_closed" {
		t.Fatalf("the branch let go of takes a commit: %q", code)
	}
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
	if _, err := gamerepo.Sync(user(1), deaf, "the-mill", "main", ""); err == nil {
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

// spoken is the miller's dialogue as a repository's file with other words.
func (st *stack) spoken(ref, node, words string) string {
	st.t.Helper()
	var f obj
	if err := json.Unmarshal([]byte(st.file(ref, "dialogues/miller.json")), &f); err != nil {
		st.t.Fatal(err)
	}
	f["nodes"].(obj)[node].(obj)["text"] = words
	raw, _ := json.Marshal(f)
	return string(raw)
}

// words are what the miller says at a node on a branch here.
func (st *stack) words(branch, node string) string {
	st.t.Helper()
	states, err := st.deps.States(user(1), st.head(branch))
	if err != nil {
		st.t.Fatal(err)
	}
	files, err := game.FilesOf(states)
	if err != nil {
		st.t.Fatal(err)
	}
	var f struct {
		Nodes map[string]struct{ Text string }
	}
	_ = json.Unmarshal(files["dialogues/miller.json"], &f)
	return f.Nodes[node].Text
}

func (st *stack) push(branch, message string, files obj) {
	st.t.Helper()
	var changes []obj
	for path, content := range files {
		if content == nil {
			changes = append(changes, obj{"path": path, "delete": true})
			continue
		}
		changes = append(changes, obj{"path": path, "content": content})
	}
	st.ctl("push", obj{"branch": branch, "message": message, "changes": changes})
}

const miller = "dialogues/miller.json"

func (st *stack) linked() {
	st.t.Helper()
	st.makeRepository()
	st.makeMill()
	st.link(gamerepo.LinkArgs{Game: "the-mill"})
	st.sync("main", gamerepo.SyncWritten)
}

func (st *stack) inStep(branch string) {
	st.t.Helper()
	st.problem(branch, "")
	st.sync(branch, gamerepo.SyncCurrent)
	if b, there := st.state().Branches[branch], st.commits(branch)[0].SHA; b.Commit != st.head(branch) || b.Git != there {
		st.t.Fatalf("%s stands at %+v, want %s and %s", branch, b, st.head(branch), there)
	}
}

// What is committed there comes here, into main too, and what waits here is
// written after it, as a merge
func TestTakenIn(t *testing.T) {
	st := newStack(t)
	st.linked()
	was := st.head("main")

	// Files that are no game's change nothing here
	st.push("main", "Notes", obj{"notes.md": "Mine."})
	st.sync("main", gamerepo.SyncTaken)
	if st.head("main") != was {
		t.Fatal("a file that is no game's made a commit")
	}
	st.inStep("main")

	st.push("main", "The miller is glad", obj{miller: st.spoken("main", "greet", "Glad to see you.")})
	st.push("main", "And says so", obj{miller: st.spoken("main", "greet", "So glad to see you.")})
	st.sync("main", gamerepo.SyncTaken)
	if got := st.words("main", "greet"); got != "So glad to see you." {
		t.Fatalf("main says %q", got)
	}
	c, _ := branches.GetCommit(context.Background(), st.p, 1, st.head("main"))
	if !strings.Contains(c.Message, "2 commits taken in") || !strings.Contains(c.Message, "- The miller is glad (Someone outside)") {
		t.Fatalf("the commit says %q", c.Message)
	}
	st.inStep("main")
	if n := len(st.commits("main")); n != 5 {
		t.Fatalf("%d commits there: taking in wrote something", n)
	}

	// Both sides, at different places of one dialogue
	st.ok(1, "", "game.branch.create", "", obj{"game": "the-mill", "name": "words"})
	st.say("words", "Good day.")
	st.ok(1, "", "game.commit", "", obj{"game": "the-mill", "branch": "words", "message": "Good day"})
	st.sync("words", gamerepo.SyncWritten)
	st.push("words", "Another node", obj{miller: st.spoken("words", "shed", "From outside.")})
	st.say("words", "Good day to you.")
	// not committed yet: what is new waits, and nobody's words are touched
	st.sync("words", gamerepo.SyncStopped)
	st.problem("words", gamerepo.ProblemUncommitted)
	st.ok(1, "", "game.commit", "", obj{"game": "the-mill", "branch": "words", "message": "To you"})
	st.sync("words", gamerepo.SyncWritten)
	st.inStep("words")
	if st.words("words", "greet") != "Good day to you." || st.words("words", "shed") != "From outside." {
		t.Fatal("the two changes are not both here")
	}
	if there := st.file("words", miller); !strings.Contains(there, "Good day to you.") || !strings.Contains(there, "From outside.") {
		t.Fatal("the two changes are not both there")
	}

	// The same on both sides is no conflict, and what else waits is written
	st.push("words", "Hello", obj{miller: st.spoken("words", "greet", "Hello.")})
	st.say("words", "Hello.")
	st.ok(1, "words", "game.changePart", "", obj{"game": "the-mill", "kind": "dialogue", "id": "miller", "set": obj{"nodes": obj{"shed": obj{"text": "Mine."}}}})
	st.ok(1, "", "game.commit", "", obj{"game": "the-mill", "branch": "words", "message": "Hello, and mine"})
	st.sync("words", gamerepo.SyncWritten)
	st.inStep("words")
	if there := st.file("words", miller); !strings.Contains(there, "Hello.") || !strings.Contains(there, "Mine.") {
		t.Fatal("what else waited was not written")
	}

	// A branch merged here is a merge there
	st.push("main", "A bow", obj{miller: st.spoken("main", "greet", "A bow.")})
	st.sync("main", gamerepo.SyncTaken)
	st.ok(1, "", "game.branch.create", "", obj{"game": "the-mill", "name": "late", "at": was})
	st.ok(1, "late", "game.changePart", "", obj{"game": "the-mill", "kind": "dialogue", "id": "miller", "set": obj{"nodes": obj{"shed": obj{"text": "Late."}}}})
	st.ok(1, "", "game.commit", "", obj{"game": "the-mill", "branch": "late", "message": "Late"})
	st.sync("late", gamerepo.SyncWritten)
	m := st.ok(1, "", "game.merge.request", "", obj{"game": "the-mill", "source": "main", "target": "late"}).Target
	st.ok(1, "", "game.merge.complete", "", obj{"merge": m})
	st.ok(1, "", "game.commit", "", obj{"game": "the-mill", "branch": "late", "merge": m, "message": "With main"})
	st.sync("late", gamerepo.SyncWritten)
	if top := st.commits("late")[0]; len(top.Parents) != 2 || top.Parents[1] != st.commits("main")[0].SHA {
		t.Fatalf("the merge there follows %v", top.Parents)
	}
}

// One thing changed on both sides waits for a person, and goes on with what
// they chose
func TestConflict(t *testing.T) {
	st := newStack(t)
	st.linked()
	st.ok(1, "", "game.branch.create", "", obj{"game": "the-mill", "name": "words"})
	st.say("words", "One.")
	st.ok(1, "", "game.commit", "", obj{"game": "the-mill", "branch": "words", "message": "One"})
	st.sync("words", gamerepo.SyncWritten)
	st.push("words", "Theirs", obj{miller: st.spoken("words", "greet", "Theirs.")})
	st.say("words", "Ours.")
	st.ok(1, "", "game.commit", "", obj{"game": "the-mill", "branch": "words", "message": "Ours"})
	st.sync("words", gamerepo.SyncStopped)
	st.problem("words", gamerepo.ProblemConflict)
	n := len(st.commits("words"))
	m := st.state().Branches["words"].Problem.Merge
	st.sync("words", gamerepo.SyncStopped)
	if again := st.state().Branches["words"].Problem.Merge; again != m {
		t.Fatalf("looked at twice, it is another merge: %s, %s", m, again)
	}
	merge, _ := branches.GetMerge(context.Background(), st.p, 1, m)
	if merge.Open != 1 {
		t.Fatalf("the merge: %+v", merge)
	}
	part := merge.Parts[0]
	st.ok(1, "", "game.merge.resolve", "", obj{"merge": m, "type": part.Type, "id": part.ID, "path": part.Conflicts[0].Path, "take": "ours"})
	st.ok(1, "", "game.merge.complete", "", obj{"merge": m})
	st.ok(1, "", "game.commit", "", obj{"game": "the-mill", "branch": "words", "merge": m, "message": "Ours stays"})
	st.sync("words", gamerepo.SyncWritten)
	st.inStep("words")
	if !strings.Contains(st.file("words", miller), "Ours.") || len(st.commits("words")) != n+1 {
		t.Fatal("what was chosen is not there, as one commit")
	}
}

// What is no whole game stops the branch with the file's name, and the game
// goes on as it was
func TestWrongThere(t *testing.T) {
	st := newStack(t)
	st.linked()
	was := st.head("main")
	st.push("main", "Oops", obj{miller: `{"id": "miller", `})
	st.sync("main", gamerepo.SyncStopped)
	st.problem("main", gamerepo.ProblemWrong)
	if p := st.state().Branches["main"].Problem; !strings.Contains(p.Message, miller) {
		t.Fatalf("it says %q", p.Message)
	}
	if st.head("main") != was {
		t.Fatal("something of it was taken in")
	}
	st.push("main", "Mended", obj{miller: st.spoken(st.commits("main")[1].SHA, "greet", "Mended.")})
	st.sync("main", gamerepo.SyncTaken)
	st.inStep("main")
	if st.words("main", "greet") != "Mended." {
		t.Fatal("the mended file is not here")
	}
}

// A branch rewritten there: nothing is written over until a person says
// which side stays, and either way it goes on
func TestRewritten(t *testing.T) {
	for _, side := range []string{"here", "there"} {
		st := newStack(t)
		st.linked()
		first := st.commits("main")[0].SHA
		st.ok(1, "", "game.branch.create", "", obj{"game": "the-mill", "name": "words"})
		st.say("words", "Here.")
		st.ok(1, "", "game.commit", "", obj{"game": "the-mill", "branch": "words", "message": "Here"})
		st.sync("words", gamerepo.SyncWritten)
		st.ctl("reset", obj{"branch": "words", "to": first})
		st.push("words", "Anew", obj{miller: st.spoken("words", "greet", "There.")})
		st.sync("words", gamerepo.SyncStopped)
		st.problem("words", gamerepo.ProblemRewritten)
		want, status := "Here.", gamerepo.SyncWritten
		if side == "there" {
			want, status = "There.", gamerepo.SyncTaken
		}
		st.keep("words", side, status)
		st.inStep("words")
		if st.words("words", "greet") != want || !strings.Contains(st.file("words", miller), want) {
			t.Fatalf("keeping %s, it is %q here", side, st.words("words", "greet"))
		}
	}
}

// Looking enqueues the job of a branch that moved, once
func TestLook(t *testing.T) {
	st := newStack(t)
	st.linked()
	var jobs []string
	d := st.deps
	d.Send = func(r bus.Request) bus.Result {
		if r.Type == "job.enqueue" {
			jobs = append(jobs, r.Target)
			return bus.Result{Common: features.OK()}
		}
		return st.bus.Execute(r)
	}
	look := func(want int, when string) {
		t.Helper()
		_ = st.p.Settle(context.Background(), 1, game.RepoProjector)
		jobs = nil
		gamerepo.Look(features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(1)}, d, st.state())
		if len(jobs) != want {
			t.Fatalf("%s: %d jobs, want %d", when, len(jobs), want)
		}
	}
	look(0, "in step")
	st.push("main", "Glad", obj{miller: st.spoken("main", "greet", "Glad.")})
	st.say("", "Not committed.")
	look(1, "moved")
	first := jobs[0]
	look(1, "moved still")
	if jobs[0] != first {
		t.Fatalf("looked at twice, it is another job: %s, %s", first, jobs[0])
	}
	st.sync("main", gamerepo.SyncStopped)
	look(0, "waits for a commit")
	before := st.jobs
	st.ok(1, "", "game.branch.create", "", obj{"game": "the-mill", "name": "mine", "changes": true})
	if st.jobs == before {
		t.Fatal("main is not brought together as soon as its changes went to a branch")
	}
	look(1, "nothing is in the way any more")
	st.sync("main", gamerepo.SyncTaken)
	look(0, "taken in")
	st.ctl("setRepository", obj{"private": false})
	look(1, "public")
	st.sync("main", gamerepo.SyncStopped)
	look(0, "said")
	st.ctl("setRepository", obj{"private": true})
	look(1, "private again")
}

// The page chooses among what the connection reaches, or has a private
// repository made, once however often it is asked
func TestPlaces(t *testing.T) {
	st := newStack(t)
	st.makeMill()
	make := gamerepo.LinkArgs{Game: "the-mill", Connection: "host", Make: &git.CreateArgs{Account: "tester", Name: "the-mill", Key: "press-1"}}
	refused := func(a gamerepo.LinkArgs, what string) {
		t.Helper()
		if _, err := gamerepo.Link(user(1), st.deps, a); err == nil || !strings.Contains(err.Error(), what) {
			t.Fatalf("link: %v, want a refusal with %q", err, what)
		}
	}
	nameless := make
	nameless.Game = ""
	refused(nameless, "say which")
	out, err := gamerepo.Link(user(1), st.deps, make)
	if err != nil || out.Repository != repository || out.Found != gamerepo.FoundNothing {
		t.Fatalf("made %+v: %v", out, err)
	}
	refused(make, "is kept in "+repository+" already")
	again := make
	again.Make = &git.CreateArgs{Account: "tester", Name: "the-mill", Key: "press-2"}
	refused(again, "already has a repository named")

	got, err := gamerepo.PlacesOf(user(1), st.deps, gamerepo.PlacesArgs{Connection: "host", Search: "MILL"})
	if err != nil || len(got.Accounts) < 1 || len(got.Repositories) != 1 {
		t.Fatalf("places %+v: %v", got, err)
	}
	if r := got.Repositories[0]; r.Repository.Repository != repository || !r.Private || r.Game != "the-mill" {
		t.Fatalf("the place is %+v", r)
	}
	if _, err := gamerepo.PlacesOf(user(1), st.deps, gamerepo.PlacesArgs{Connection: "none"}); err == nil {
		t.Fatal("places of no connection")
	}
}
