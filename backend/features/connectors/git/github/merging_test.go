package github_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/connectors/git/github"
	"github.com/SgtFlame/foundation/backend/features/connectors/git/github/githubtest"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// offered is a fake with one open pull request from work into main, and
// its head.
func offered(t *testing.T) (*githubtest.Server, func(op string, args any) (json.RawMessage, error), string) {
	t.Helper()
	fake, sess, ctx := open(t, "tok")
	head := fake.Push("work", "story.md", "Once\n")
	do := func(op string, args any) (json.RawMessage, error) {
		return call(sess, ctx, git.ReviewRef, op, args)
	}
	if _, err := do("openPullRequest", map[string]any{"head": "work", "base": "main", "title": "A story"}); err != nil {
		t.Fatal(err)
	}
	return fake, do, head
}

// Two people press Merge at the same moment while GitHub is slow: both
// are told to ask again, asking again finds the one merge, and there is
// one.
func TestMergedOnce(t *testing.T) {
	fake, do, head := offered(t)
	fake.Set(func(r *githubtest.Repo) { r.SlowMerges = 6 })
	press := map[string]any{"number": 1, "expectHead": head}
	var wg sync.WaitGroup
	got := make([]git.Merged, 2)
	busy := make([]int, 2)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				raw, err := do("mergePullRequest", press)
				if err == nil {
					_ = json.Unmarshal(raw, &got[i])
					return
				}
				if ce := code(err); ce.Code != connectors.CodeUnavailable || !ce.Retry || ce.RetryAfterMs == 0 {
					t.Errorf("while GitHub is merging: %v", err)
					return
				}
				busy[i]++
			}
		}()
	}
	wg.Wait()
	if got[0].State != "merged" || got[0].SHA == "" || got[0] != got[1] || fake.Merges() != 1 {
		t.Fatalf("two presses gave %+v and %d merges", got, fake.Merges())
	}
	if busy[0]+busy[1] == 0 {
		t.Fatal("nobody was told to ask again")
	}
}

// A push that lands after the pull request was read, but before GitHub
// merges, is refused naming what is new; so is one on an older server.
func TestPushWhileMerging(t *testing.T) {
	for name, older := range map[string]bool{"in the background": false, "at once": true} {
		t.Run(name, func(t *testing.T) {
			fake, do, head := offered(t)
			fake.Set(func(r *githubtest.Repo) {
				r.Older = older
				r.BeforeMerge = func() { r.PushLocked("work", "more.md", "More\n") }
			})
			_, err := do("mergePullRequest", map[string]any{"number": 1, "expectHead": head})
			if code(err).Code != connectors.CodeConflict || !strings.Contains(err.Error(), "Outside push") || fake.Merges() != 0 {
				t.Fatalf("%v after %d merges", err, fake.Merges())
			}
		})
	}
}

func TestMergeAnswers(t *testing.T) {
	// An Enterprise Server without the background merge
	fake, do, head := offered(t)
	fake.Set(func(r *githubtest.Repo) { r.Older = true })
	raw, err := do("mergePullRequest", map[string]any{"number": 1, "expectHead": head, "method": "squash"})
	if err != nil || !strings.Contains(string(raw), `"merged"`) || fake.Merges() != 1 {
		t.Fatalf("%s, %v", raw, err)
	}
	// A merge queue
	fake, do, head = offered(t)
	fake.Set(func(r *githubtest.Repo) { r.Queue = true })
	raw, err = do("mergePullRequest", map[string]any{"number": 1, "expectHead": head})
	if err != nil || !strings.Contains(string(raw), `"queued"`) {
		t.Fatalf("%s, %v", raw, err)
	}
	// A rule of the repository
	fake, do, head = offered(t)
	fake.Protect("main")
	if _, err = do("mergePullRequest", map[string]any{"number": 1, "expectHead": head}); code(err).Code != connectors.CodeInvalid || !strings.Contains(err.Error(), "status check") {
		t.Fatalf("a protected base: %v", err)
	}
	_, _ = do("getPullRequest", map[string]any{"number": 1})
	raw, err = do("getPullRequest", map[string]any{"number": 1})
	if err != nil || !strings.Contains(string(raw), `"mergeable":"blocked"`) {
		t.Fatalf("%s, %v", raw, err)
	}
	// Nobody approves their own work
	if _, err = do("review", map[string]any{"number": 1, "verdict": "approved"}); code(err).Code != connectors.CodeInvalid || !strings.Contains(err.Error(), "your own") {
		t.Fatalf("approving one's own: %v", err)
	}
}

// A branch that somebody pushed to between the look and the deletion
// stays.
func TestPushWhileDeleting(t *testing.T) {
	fake, sess, ctx := open(t, "tok")
	head := fake.Push("old", "a.md", "a")
	fake.Set(func(r *githubtest.Repo) {
		r.BeforeDelete = func() { r.PushLocked("old", "b.md", "b"); r.BeforeDelete = nil }
	})
	_, err := call(sess, ctx, git.RepoRef, "deleteBranch", map[string]any{"branch": "old", "expectHead": head})
	if code(err).Code != connectors.CodeConflict || !strings.Contains(err.Error(), "Outside push") {
		t.Fatalf("%v", err)
	}
	if _, err := call(sess, ctx, git.RepoRef, "readFile", map[string]any{"ref": "old", "path": "b.md"}); err != nil {
		t.Fatal(err)
	}
}

// Checks come from check runs and statuses together, reviews from each
// person's last; without the permission the checks are unknown and the
// rest is read.
func TestChecksAndReviews(t *testing.T) {
	fake, do, _ := offered(t)
	fake.Check("work", "build", "passed")
	fake.Status("work", "deploy", "pending")
	fake.Review(1, "bo", "CHANGES_REQUESTED", "Longer, please")
	fake.Review(1, "bo", "APPROVED", "")
	fake.Review(1, "cy", "COMMENTED", "") // GitHub's wrapper of a line comment
	read := func() (p git.PullRequest) {
		raw, err := do("getPullRequest", map[string]any{"number": 1})
		if err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(raw, &p)
		return p
	}
	if p := read(); p.Checks.State != git.CheckPending || len(p.Checks.Runs) != 2 || p.Review != git.Approved {
		t.Fatalf("%+v, %+v", p, p.Checks)
	}
	fake.Set(func(r *githubtest.Repo) { r.NoChecks = true })
	if p := read(); p.Checks.State != git.CheckUnknown || p.Mergeable != git.MergeYes {
		t.Fatalf("without the permission: %+v, %+v", p, p.Checks)
	}
	fake.Fail(http.MethodGet, "/commits/", http.StatusBadGateway, 1)
	if _, err := do("getPullRequest", map[string]any{"number": 1}); code(err).Code != connectors.CodeUnavailable {
		t.Fatalf("GitHub down: %v", err)
	}
	raw, _ := do("listReviews", map[string]any{"number": 1})
	var rs git.Reviews
	_ = json.Unmarshal(raw, &rs)
	if len(rs.Reviews) != 2 {
		t.Fatalf("%s", raw)
	}
}

const hookURL = "https://axiom.example.com/hooks/cx/abc"

func hooked(t *testing.T, fake *githubtest.Server, secret string) adapter.Connection {
	t.Helper()
	settings, _ := json.Marshal(github.Settings{Owner: "acme", Repo: "site", Token: "tok", BaseURL: fake.URL, HookSecret: secret})
	return adapter.Connection{ID: "c1", Type: github.TypeID, Tenant: 1, Settings: settings}
}

// The webhook is made once, taken over when it is there already, changed,
// made again when somebody deleted it, and removed; its secret is new
// each time.
func TestWebhookRegistration(t *testing.T) {
	fake, _, ctx := open(t, "tok")
	reg := github.Impl(github.Options{}).Register
	x, conn := ctx("", ""), hooked(t, fake, "")
	all := []string{git.EventChecked, git.EventPR, git.EventPush, git.EventReviewed}
	one, secret, err := reg.Register(x, conn, hookURL, all)
	if err != nil {
		t.Fatal(err)
	}
	h := fake.Hooks()
	want := []string{"check_run", "status", "pull_request", "push", "pull_request_review", "issue_comment", "pull_request_review_comment"}
	if len(h) != 1 || h[0].URL != hookURL || h[0].Secret != secret || len(secret) != 64 || !slices.Equal(h[0].Events, want) {
		t.Fatalf("%+v, %q", h, secret)
	}
	two, again, err := reg.Register(x, conn, hookURL, all)
	if err != nil || two.ID != one.ID || again == secret || len(fake.Hooks()) != 1 || fake.Hooks()[0].Secret != again {
		t.Fatalf("registered twice: %+v, %v", fake.Hooks(), err)
	}
	if _, _, err := reg.Update(x, conn, one, hookURL+"d", []string{git.EventPush}); err != nil {
		t.Fatal(err)
	}
	if h := fake.Hooks(); len(h) != 1 || h[0].URL != hookURL+"d" || !slices.Equal(h[0].Events, []string{"push"}) {
		t.Fatalf("%+v", h)
	}
	if err := reg.Unregister(x, conn, one); err != nil || len(fake.Hooks()) != 0 {
		t.Fatalf("%v, %+v", err, fake.Hooks())
	}
	if err := reg.Unregister(x, conn, one); err != nil {
		t.Fatalf("removed twice: %v", err)
	}
	if made, _, err := reg.Update(x, conn, one, hookURL, all); err != nil || made.ID == one.ID || len(fake.Hooks()) != 1 {
		t.Fatalf("changing a deleted one: %+v, %v", made, err)
	}
	fake.Set(func(r *githubtest.Repo) { r.NoHooks = true })
	if _, _, err := reg.Register(x, conn, hookURL, all); code(err).Code != connectors.CodeInvalid || !strings.Contains(err.Error(), "Webhooks read and write") {
		t.Fatalf("without the permission: %v", err)
	}
	many, _ := json.Marshal(github.Settings{Token: "tok", BaseURL: fake.URL})
	if _, _, err := reg.Register(x, adapter.Connection{Settings: many}, hookURL, all); code(err).Code != connectors.CodeInvalid {
		t.Fatalf("several repositories: %v", err)
	}
}

// What the webhook sends becomes events, a push and a pull request with
// the ids polling gives them; a forged one, or one with an old secret, is
// refused, and one sent again has the same id, which the bus keeps once.
func TestWebhookEvents(t *testing.T) {
	fake, sess, ctx := open(t, "tok")
	im := github.Impl(github.Options{})
	_, secret, err := im.Register.Register(ctx("", ""), hooked(t, fake, ""), hookURL, []string{git.EventPush, git.EventPR, git.EventReviewed, git.EventChecked})
	if err != nil {
		t.Fatal(err)
	}
	conn := hooked(t, fake, secret)
	receive := func(d githubtest.Delivery, body []byte, conn adapter.Connection) ([]adapter.Event, error) {
		return im.Receive.Receive(ctx("", ""), conn, adapter.Callback{Method: http.MethodPost, Header: d.Header, Body: body, ReceivedAt: time.Now()})
	}

	// Polling, beside it
	x := ctx(git.RepoRef, "")
	polled := make(chan adapter.Event, 50)
	var stop context.CancelFunc
	x.Context, stop = context.WithCancel(x.Context)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = sess.(adapter.Watcher).Watch(x, nil, func(e adapter.Event) error { polled <- e; return nil })
	}()
	time.Sleep(100 * time.Millisecond)

	head := fake.Push("work", "story.md", "Once\n")
	if _, err := call(sess, ctx, git.ReviewRef, "openPullRequest", map[string]any{"head": "work", "base": "main", "title": "A story"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	stop()
	<-done
	close(polled)
	fake.Check("work", "build", "failed")
	fake.Status("work", "deploy", "success")
	if _, err := call(sess, ctx, git.ReviewRef, "comment", map[string]any{"number": 1, "body": "Who?", "path": "story.md", "line": 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := call(sess, ctx, git.ReviewRef, "comment", map[string]any{"number": 1, "body": "Good."}); err != nil {
		t.Fatal(err)
	}
	fake.Review(1, "bo", "CHANGES_REQUESTED", "Longer, please")
	fake.Review(1, "bo", "COMMENTED", "")

	ids := map[string]adapter.Event{}
	var names []string
	for _, d := range fake.Deliveries() {
		es, err := receive(d, d.Body, conn)
		if err != nil {
			t.Fatal(err)
		}
		twice, _ := receive(d, d.Body, conn)
		if len(es) != len(twice) || len(es) > 0 && es[0].ID != twice[0].ID {
			t.Fatalf("sent again: %+v then %+v", es, twice)
		}
		for _, e := range es {
			ids[e.ID] = e
			names = append(names, e.Name)
			contract := git.ReviewContract()
			if e.Name == git.EventPush {
				contract = git.RepoContract()
			}
			def, _ := contract.Event(e.Name)
			if err := tools.CheckArgs(def.Payload, e.Payload); err != nil {
				t.Errorf("%s does not fit its payload: %v in %s", e.Name, err, e.Payload)
			}
			if !strings.Contains(string(e.Payload), `"repository":"acme/site"`) {
				t.Errorf("%s does not say where: %s", e.Name, e.Payload)
			}
		}
		// Forged: another body, another secret, none
		if _, err := receive(d, append([]byte(" "), d.Body...), conn); code(err).Code != connectors.CodeAuth {
			t.Fatalf("a changed body: %v", err)
		}
		for _, wrong := range []string{"other", ""} {
			if _, err := receive(d, d.Body, hooked(t, fake, wrong)); code(err).Code != connectors.CodeAuth {
				t.Fatalf("the secret %q: %v", wrong, err)
			}
		}
	}
	if want := []string{git.EventPush, git.EventPR, git.EventChecked, git.EventChecked, git.EventReviewed, git.EventReviewed, git.EventReviewed}; !slices.Equal(names, want) {
		t.Fatalf("the webhook gave %v, want %v", names, want)
	}
	n := 0
	for e := range polled {
		n++
		same, ok := ids[e.ID]
		if !ok {
			t.Errorf("polling's %s has an id the webhook did not give: %s", e.Name, e.Payload)
			continue
		}
		var p, q map[string]any
		_ = json.Unmarshal(e.Payload, &p)
		_ = json.Unmarshal(same.Payload, &q)
		if p["repository"] != q["repository"] || p["after"] != q["after"] {
			t.Errorf("%s and %s", e.Payload, same.Payload)
		}
	}
	if n != 2 {
		t.Errorf("polling saw %d events, want the push of %s and the pull request", n, head)
	}
}
