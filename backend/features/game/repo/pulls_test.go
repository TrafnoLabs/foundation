package gamerepo_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamerepo "github.com/SgtFlame/foundation/backend/features/game/repo"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
)

func (st *stack) do(as uint64, op string, a gamerepo.PullArgs, want string) gamerepo.PullDone {
	st.t.Helper()
	a.Game = "the-mill"
	out, err := gamerepo.Do(user(as), st.deps, op, a)
	if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
		st.t.Fatalf("%s: %v, want %q", op, err, want)
	}
	return out
}

func (st *stack) read(as uint64, number int) gamerepo.PullView {
	st.t.Helper()
	r := st.state()
	d := st.deps
	v := gamerepo.PullView{}
	if v = gamerepo.ReadPull(user(as), d, &r, number); v.Trouble != "" {
		st.t.Fatal(v.Trouble)
	}
	return v
}

func (st *stack) status(branch string) string {
	st.t.Helper()
	_ = st.p.Settle(context.Background(), 1, branches.Projector)
	r, _ := branches.GetRecord(context.Background(), st.p, 1, game.BranchOwner("the-mill"), branch)
	return r.Status
}

// onBranch makes a branch that says something else, written there.
func (st *stack) onBranch(name, words string) {
	st.t.Helper()
	st.ok(2, "", "game.branch.create", "", obj{"game": "the-mill", "name": name})
	st.say(name, words)
	st.ok(2, "", "game.commit", "", obj{"game": "the-mill", "branch": name, "message": "Says " + words})
	st.sync(name, gamerepo.SyncWritten)
}

func s(v string) *string { return &v }

// A branch is asked for, answered and merged by the person who may, and is
// done here once main has it
func TestPullRequest(t *testing.T) {
	st := newStack(t)
	st.linked()
	st.ok(2, "", "game.branch.create", "", obj{"game": "the-mill", "name": "snow"})
	st.do(2, "open", gamerepo.PullArgs{Branch: "snow", Title: s("Snow")}, "nothing is committed")
	st.say("snow", "Snow.")
	st.ok(2, "", "game.commit", "", obj{"game": "the-mill", "branch": "snow", "message": "Snow"})
	st.do(2, "open", gamerepo.PullArgs{Branch: "snow", Title: s("Snow")}, "still being written")
	st.sync("snow", gamerepo.SyncWritten)
	st.do(2, "open", gamerepo.PullArgs{Branch: "main", Title: s("Snow")}, "what it goes into")
	pr := st.do(2, "open", gamerepo.PullArgs{Branch: "snow", Title: s("Snow"), Body: s("It snows."), Draft: true, Key: "p1"}, "")
	if again := st.do(2, "open", gamerepo.PullArgs{Branch: "snow", Title: s("Snow"), Key: "p2"}, ""); again.Number != pr.Number {
		t.Fatalf("opened twice: %d and %d", pr.Number, again.Number)
	}
	v := st.read(2, pr.Number)
	if !v.Pull.Draft || v.Pull.Branch != "snow" || !strings.Contains(v.Pull.Body, "It snows.") || !strings.Contains(v.Pull.Body, "Opened by Ben in Axiom") {
		t.Fatalf("opened as %+v", v.Pull)
	}
	st.do(2, "ready", gamerepo.PullArgs{Number: pr.Number}, "")
	st.do(1, "comment", gamerepo.PullArgs{Number: pr.Number, Body: s("Colder still."), Kind: "dialogue", ID: "miller", Key: "c1"}, "")
	st.do(2, "comment", gamerepo.PullArgs{Number: pr.Number, Body: s(" "), Key: "c2"}, "needs words")
	line := 0
	for i, l := range strings.Split(st.file("snow", miller), "\n") {
		if strings.Contains(l, "Snow.") {
			line = i + 1
		}
	}
	st.ctl("review", obj{"number": pr.Number, "body": "How much?", "path": miller, "line": line})
	v = st.read(2, pr.Number)
	if len(v.Comments) != 2 || v.Pull.Draft {
		t.Fatalf("answered: %+v %+v", v.Pull, v.Comments)
	}
	if c := v.Comments[0]; c.Part == nil || c.Part.Kind != "dialogue" || c.Part.ID != "miller" || c.Body != "Colder still." {
		t.Fatalf("Ann's own words: %+v", c)
	}
	if c := v.Comments[1]; c.Line != line || !strings.Contains(c.Words, "Snow.") {
		t.Fatalf("a line is not quoted: %+v", c)
	}
	st.do(2, "comment", gamerepo.PullArgs{Number: pr.Number, Body: s("A foot."), ReplyTo: v.Comments[1].ID, Key: "c3"}, "")
	st.do(2, "change", gamerepo.PullArgs{Number: pr.Number, Title: s("Snow on the mill")}, "")
	if v = st.read(2, pr.Number); len(v.Comments) != 3 || v.Comments[2].ReplyTo != v.Comments[1].ID || !strings.Contains(v.Comments[2].Body, "Written by Ben") || v.Pull.Title != "Snow on the mill" {
		t.Fatalf("%+v %+v", v.Pull, v.Comments)
	}

	// Ben may change the game, and the connection is Ann's alone
	at := v.Pull.HeadSHA
	st.do(2, "review", gamerepo.PullArgs{Number: pr.Number, Verdict: "approved", ExpectHead: at}, "its owner's to share")
	st.do(2, "merge", gamerepo.PullArgs{Number: pr.Number, ExpectHead: at}, "its owner's to share")
	st.do(1, "review", gamerepo.PullArgs{Number: pr.Number, Verdict: "changesRequested", ExpectHead: at}, "what should change")
	st.do(1, "review", gamerepo.PullArgs{Number: pr.Number, Verdict: "approved", ExpectHead: at, Key: "r1"}, "")

	// Something was committed since she looked
	st.say("snow", "Much snow.")
	st.ok(2, "", "game.commit", "", obj{"game": "the-mill", "branch": "snow", "message": "More of it"})
	st.sync("snow", gamerepo.SyncWritten)
	st.do(1, "merge", gamerepo.PullArgs{Number: pr.Number, ExpectHead: at}, "More of it")
	st.do(1, "merge", gamerepo.PullArgs{Number: pr.Number}, "expectHead")
	at = st.read(1, pr.Number).Pull.HeadSHA
	jobs := st.jobs
	if done := st.do(1, "merge", gamerepo.PullArgs{Number: pr.Number, ExpectHead: at, Tidy: true, Key: "m1"}, ""); done.State != "merged" || done.Left != "" {
		t.Fatalf("merged: %+v", done)
	}
	if st.jobs == jobs {
		t.Fatal("what was merged is not taken in at once")
	}
	if st.status("snow") != branches.StatusOpen {
		t.Fatal("the branch is done before main has it")
	}
	// The branch is gone there, which is no trouble: it was merged
	st.sync("snow", gamerepo.SyncTaken)
	if st.status("snow") != branches.StatusMerged || st.words("", "greet") != "Much snow." {
		t.Fatalf("snow is %s and main says %q", st.status("snow"), st.words("", "greet"))
	}
	st.problem("snow", "")
	st.inStep("main")
}

// One merged at the host, squashed too, is done here; one still worked on
// is not
func TestMergedThere(t *testing.T) {
	st := newStack(t)
	st.linked()
	st.onBranch("one", "One.")
	st.onBranch("two", "Two.")
	one := st.do(1, "open", gamerepo.PullArgs{Branch: "one", Title: s("One"), Key: "a"}, "")
	st.do(1, "merge", gamerepo.PullArgs{Number: one.Number, ExpectHead: st.read(1, one.Number).Pull.HeadSHA, Method: git.MethodSquash, Key: "b"}, "")
	st.say("one", "One more.") // not committed
	st.sync("main", gamerepo.SyncTaken)
	if st.status("one") != branches.StatusOpen || st.words("", "greet") != "One." {
		t.Fatalf("one is %s with something not committed on it", st.status("one"))
	}
	st.ok(2, "", "game.discard", "", obj{"game": "the-mill", "branch": "one", "type": "gamePart", "id": "the-mill_dialogue_miller"})
	st.sync("main", gamerepo.SyncCurrent)
	if st.status("one") != branches.StatusMerged || st.status("two") != branches.StatusOpen {
		t.Fatalf("one is %s, two %s", st.status("one"), st.status("two"))
	}
	two := st.do(1, "open", gamerepo.PullArgs{Branch: "two", Title: s("Two"), Key: "c"}, "")
	if v := st.read(1, two.Number); v.Pull.Mergeable != git.MergeConflict {
		t.Fatalf("both say something else, and it is %s", v.Pull.Mergeable)
	}
	st.do(1, "close", gamerepo.PullArgs{Number: two.Number}, "")
	r := st.state()
	if l := gamerepo.ReadPulls(user(2), st.deps, &r); len(l.Pulls) != 2 || l.Pulls[0].State != "closed" || l.Pulls[1].State != "merged" || l.Pulls[0].Branch != "two" {
		t.Fatalf("%+v", l)
	}
	if st.status("two") != branches.StatusOpen {
		t.Fatal("a pull request that was closed ended its branch")
	}
}

// Whoever looks sees what others do, here at once and there soon after
func TestPullsLive(t *testing.T) {
	st := newStack(t)
	gamerepo.PullsEvery = 200 * time.Millisecond
	t.Cleanup(func() { gamerepo.PullsEvery = 30 * time.Second })
	st.linked()
	st.onBranch("one", "One.")
	ctx, end := context.WithCancel(context.Background())
	t.Cleanup(end)
	args := user(2)
	args.Ctx = ctx
	seen := make(watched, 100)
	if fail := subscribe.New(st.p, st.reg).Open(subscribe.OpenArgs{ServiceArgs: args, Query: "game.pulls", Params: json.RawMessage(`{"game":"the-mill"}`), Sink: seen}); fail != nil {
		t.Fatal(fail.Message)
	}
	wait := func(what string, ok func(p gamerepo.Pulls) bool) {
		t.Helper()
		var last json.RawMessage
		for end := time.After(20 * time.Second); ; {
			select {
			case last = <-seen:
				var p gamerepo.Pulls
				if json.Unmarshal(last, &p) == nil && ok(p) {
					return
				}
			case <-end:
				t.Fatalf("not seen: %s, last %s", what, last)
			}
		}
	}
	wait("nothing yet", func(p gamerepo.Pulls) bool { return p.Repository == repository && len(p.Pulls) == 0 })
	pr := st.do(1, "open", gamerepo.PullArgs{Branch: "one", Title: s("One"), Key: "a"}, "")
	wait("opened here", func(p gamerepo.Pulls) bool { return len(p.Pulls) == 1 && p.Pulls[0].Branch == "one" })
	st.ctl("fail", obj{"operation": "listPullRequests", "kind": "unavailable", "times": 1})
	wait("it does not answer", func(p gamerepo.Pulls) bool { return p.Trouble != "" })
	st.ctl("merge", obj{"number": pr.Number})
	wait("merged there", func(p gamerepo.Pulls) bool { return len(p.Pulls) == 1 && p.Pulls[0].State == "merged" })
}

// watched is what a subscription was last told, whole each time.
type watched chan json.RawMessage

func (w watched) Snapshot(v any, _ live.Position) { raw, _ := json.Marshal(v); w <- raw }
func (w watched) Change(d live.Delta, _ live.Position) {
	if d.Op == "replace" {
		w <- d.Value
	}
}
func (w watched) Failed(r features.ServiceResponse) { w <- json.RawMessage(`"` + r.Message + `"`) }
