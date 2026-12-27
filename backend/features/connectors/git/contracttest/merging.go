package contracttest

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
)

// merging checks what forge 393f added: history and its pages, where
// branches parted, a commit with two parents, a branch deleted only where
// it was looked at, and a pull request commented on, reviewed, changed,
// refused when it conflicts or moved, and merged once. Everything merges
// into a branch of the suite's own, never the default one.
func merging(t *testing.T, call Caller, o Options, main, start string) {
	t.Helper()
	do := func(contract, op string, args, into any) {
		t.Helper()
		var raw json.RawMessage
		var err error
		for range 20 { // the host may still be working something out
			raw, err = call(contract, op, args)
			if ce := connectors.AsError(err); ce == nil || !ce.Retryable() {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if into != nil {
			if err := json.Unmarshal(raw, into); err != nil {
				t.Fatalf("%s: %v in %s", op, err, raw)
			}
		}
	}
	refused := func(contract, op string, args any, want, says string) {
		t.Helper()
		_, err := call(contract, op, args)
		if code(err) != want || !strings.Contains(err.Error(), says) {
			t.Fatalf("%s %v: %v, want %s saying %q", op, args, err, want, says)
		}
	}
	branch := func(name string) string { return o.Prefix + name + o.Run }
	write := func(b, from, path, content, message string) git.CommitResult {
		t.Helper()
		var c git.CommitResult
		do(git.RepoRef, "commit", map[string]any{"branch": b, "base": from, "message": message, "changes": []map[string]any{{"path": path, "content": content}}}, &c)
		return c
	}
	pull := func(n int) git.PullRequest {
		t.Helper()
		var p git.PullRequest
		for range 20 {
			do(git.ReviewRef, "getPullRequest", map[string]any{"number": n}, &p)
			if p.Mergeable != git.MergeUnknown {
				break
			}
			time.Sleep(50 * time.Millisecond)
			p = git.PullRequest{}
		}
		return p
	}

	// History: newest first, in pages, and of one path
	base, work := branch("base"), branch("work")
	b1 := write(base, main, "story/one.md", "one\n", "Begin the story")
	w1 := write(work, base, "story/two.md", "two\n", "Go on with it")
	w2 := write(work, "", "story/one.md", "one, better\n", "Better the start")
	var page git.Log
	do(git.RepoRef, "log", map[string]any{"ref": work, "limit": 2}, &page)
	if len(page.Commits) != 2 || page.Commits[0].SHA != w2.SHA || page.Commits[1].SHA != w1.SHA || page.Next == "" {
		t.Fatalf("log gave %+v", page)
	}
	if c := page.Commits[0]; git.FirstLine(c.Message) != "Better the start" || len(c.Parents) != 1 || c.Parents[0] != w1.SHA || c.At == "" {
		t.Fatalf("log's newest commit is %+v", c)
	}
	var more git.Log
	do(git.RepoRef, "log", map[string]any{"ref": work, "limit": 2, "cursor": page.Next}, &more)
	if len(more.Commits) == 0 || more.Commits[0].SHA != b1.SHA {
		t.Fatalf("log's second page gave %+v", more)
	}
	var of git.Log
	do(git.RepoRef, "log", map[string]any{"ref": work, "path": "story/two.md"}, &of)
	if len(of.Commits) != 1 || of.Commits[0].SHA != w1.SHA {
		t.Fatalf("log of one file gave %+v", of)
	}
	refused(git.RepoRef, "log", map[string]any{"ref": branch("nowhere")}, connectors.CodeNotFound, "")

	// Where two branches parted
	var at struct{ SHA string }
	do(git.RepoRef, "mergeBase", map[string]any{"a": base, "b": work}, &at)
	if at.SHA != b1.SHA {
		t.Fatalf("mergeBase of a branch and what it grew from gave %s, want %s", at.SHA, b1.SHA)
	}
	do(git.RepoRef, "mergeBase", map[string]any{"a": main, "b": work}, &at)
	if at.SHA != start {
		t.Fatalf("mergeBase with %s gave %s, want %s", main, at.SHA, start)
	}

	// Two branches that conflict cannot merge until a commit with both as
	// parents settles it
	left, right := branch("left"), branch("right")
	l := write(left, base, "story/one.md", "left\n", "Left")
	r := write(right, base, "story/one.md", "right\n", "Right")
	var c git.PullRequest
	do(git.ReviewRef, "openPullRequest", map[string]any{"head": left, "base": right, "title": "Suite: a conflict"}, &c)
	if p := pull(c.Number); p.Mergeable != git.MergeConflict {
		t.Fatalf("a pull request with a conflict says mergeable %q", p.Mergeable)
	}
	refused(git.ReviewRef, "mergePullRequest", map[string]any{"number": c.Number, "expectHead": l.SHA}, connectors.CodeInvalid, "")
	settled := map[string]any{"branch": left, "message": "Settle both", "parents": []string{l.SHA, r.SHA}, "key": "suite-settle-" + o.Run + left,
		"changes": []map[string]any{{"path": "story/one.md", "content": "left and right\n"}}}
	var m, again git.CommitResult
	do(git.RepoRef, "commit", settled, &m)
	do(git.RepoRef, "commit", settled, &again)
	if m.SHA == l.SHA || m.SHA != again.SHA {
		t.Fatalf("a merge commit made twice gave %+v then %+v", m, again)
	}
	do(git.RepoRef, "log", map[string]any{"ref": left, "limit": 1}, &page)
	if got := page.Commits[0].Parents; len(got) != 2 || got[0] != l.SHA || got[1] != r.SHA {
		t.Fatalf("a merge commit's parents are %v", got)
	}
	do(git.RepoRef, "mergeBase", map[string]any{"a": left, "b": right}, &at)
	if at.SHA != r.SHA {
		t.Fatalf("mergeBase after merging gave %s, want %s", at.SHA, r.SHA)
	}
	if p := pull(c.Number); p.Mergeable != git.MergeYes {
		t.Fatalf("a settled pull request says mergeable %q", p.Mergeable)
	}
	stale := map[string]any{"branch": left, "message": "Stale", "parents": []string{l.SHA, r.SHA}, "changes": []map[string]any{{"path": "x.md", "content": "x"}}}
	refused(git.RepoRef, "commit", stale, connectors.CodeConflict, "")
	stale["parents"] = []string{m.SHA, l.SHA, r.SHA}
	refused(git.RepoRef, "commit", stale, connectors.CodeInvalid, "")
	// A merge that keeps the branch as it is changes no file
	do(git.RepoRef, "commit", map[string]any{"branch": right, "message": "Keep right", "parents": []string{r.SHA, m.SHA}, "changes": []map[string]any{}}, &again)
	if again.SHA == r.SHA || again.Unchanged {
		t.Fatalf("a merge commit without changes gave %+v", again)
	}
	var closed git.PullRequest
	do(git.ReviewRef, "closePullRequest", map[string]any{"number": c.Number}, &closed)
	do(git.ReviewRef, "closePullRequest", map[string]any{"number": c.Number}, &closed)
	if closed.State != "closed" {
		t.Fatalf("closePullRequest gave %+v", closed)
	}

	// A pull request, from draft to merged
	var p git.PullRequest
	do(git.ReviewRef, "openPullRequest", map[string]any{"head": work, "base": base, "title": "Suite: more story", "draft": true}, &p)
	refused(git.ReviewRef, "mergePullRequest", map[string]any{"number": p.Number, "expectHead": w2.SHA}, connectors.CodeInvalid, "")
	var ready git.PullRequest
	do(git.ReviewRef, "markReady", map[string]any{"number": p.Number}, nil)
	do(git.ReviewRef, "markReady", map[string]any{"number": p.Number}, &ready)
	if ready.Draft {
		t.Fatal("markReady left it a draft")
	}
	do(git.ReviewRef, "updatePullRequest", map[string]any{"number": p.Number, "title": "Suite: the story goes on"}, &p)
	if p.Title != "Suite: the story goes on" || p.Base != base {
		t.Fatalf("updatePullRequest gave %+v", p)
	}
	comment := map[string]any{"number": p.Number, "body": "Who says this?", "path": "story/two.md", "line": 1, "key": "suite-comment-" + o.Run}
	var on, reply, general git.Comment
	do(git.ReviewRef, "comment", comment, &on)
	do(git.ReviewRef, "comment", map[string]any{"number": p.Number, "body": "The smith.", "replyTo": on.ID}, &reply)
	do(git.ReviewRef, "comment", map[string]any{"number": p.Number, "body": "Good so far."}, &general)
	refused(git.ReviewRef, "comment", map[string]any{"number": p.Number, "body": " "}, connectors.CodeInvalid, "words")
	refused(git.ReviewRef, "review", map[string]any{"number": p.Number, "verdict": "changesRequested"}, connectors.CodeInvalid, "body")
	var v git.Review
	do(git.ReviewRef, "review", map[string]any{"number": p.Number, "verdict": "commented", "body": "Nearly there.", "expectHead": w2.SHA}, &v)
	var said git.Reviews
	do(git.ReviewRef, "listReviews", map[string]any{"number": p.Number}, &said)
	if len(said.Reviews) != 1 || said.Reviews[0].ID != v.ID || said.Reviews[0].Verdict != git.Commented || said.Reviews[0].Body != "Nearly there." {
		t.Fatalf("listReviews gave the reviews %+v", said.Reviews)
	}
	if len(said.Comments) != 3 {
		t.Fatalf("listReviews gave the comments %+v", said.Comments)
	}
	for _, c := range said.Comments {
		switch c.ID {
		case on.ID:
			if c.Path != "story/two.md" || c.Line != 1 || c.Author == "" {
				t.Fatalf("a comment on a line came back as %+v", c)
			}
		case reply.ID:
			if c.ReplyTo != on.ID || c.Path != "story/two.md" {
				t.Fatalf("an answer came back as %+v", c)
			}
		case general.ID:
			if c.Path != "" || c.Body != "Good so far." {
				t.Fatalf("a general comment came back as %+v", c)
			}
		default:
			t.Fatalf("nobody wrote %+v", c)
		}
	}
	if got := pull(p.Number); got.Mergeable != git.MergeYes || got.Checks == nil || got.Checks.State != git.CheckNone || got.Review != git.ReviewNone {
		t.Fatalf("getPullRequest gave %+v", got)
	}
	if o.Check != nil {
		for _, state := range []string{git.CheckFailed, git.CheckPassed} {
			if err := o.Check(work, "build", state); err != nil {
				t.Fatal(err)
			}
			if got := pull(p.Number); got.Checks == nil || got.Checks.State != state || len(got.Checks.Runs) != 1 || got.Checks.Runs[0].Name != "build" {
				t.Fatalf("a check that %s gave %+v", state, got.Checks)
			}
		}
	}

	// A push between looking and pressing: refused, with what is new
	w3 := write(work, "", "story/three.md", "three\n", "One more thing\n\nWhich nobody has read.")
	refused(git.ReviewRef, "review", map[string]any{"number": p.Number, "verdict": "approved", "expectHead": w2.SHA}, connectors.CodeConflict, "One more thing")
	refused(git.ReviewRef, "mergePullRequest", map[string]any{"number": p.Number, "expectHead": w2.SHA}, connectors.CodeConflict, "One more thing")
	refused(git.ReviewRef, "mergePullRequest", map[string]any{"number": p.Number}, connectors.CodeInvalid, "")
	refused(git.ReviewRef, "mergePullRequest", map[string]any{"number": p.Number, "expectHead": w3.SHA, "method": "octopus"}, connectors.CodeInvalid, "")

	// Pressed twice, by two people: one merge
	var m1, m2 git.Merged
	do(git.ReviewRef, "mergePullRequest", map[string]any{"number": p.Number, "expectHead": w3.SHA, "method": "squash", "title": "The story goes on", "key": "suite-press-1-" + o.Run}, &m1)
	do(git.ReviewRef, "mergePullRequest", map[string]any{"number": p.Number, "expectHead": w3.SHA, "key": "suite-press-2-" + o.Run}, &m2)
	if m1.State != "merged" || m1.SHA == "" || m2 != m1 {
		t.Fatalf("merging twice gave %+v then %+v", m1, m2)
	}
	do(git.RepoRef, "log", map[string]any{"ref": base, "limit": 2}, &page)
	if page.Commits[0].SHA != m1.SHA || git.FirstLine(page.Commits[0].Message) != "The story goes on" || page.Commits[1].SHA != b1.SHA {
		t.Fatalf("the base after a squash is %+v", page.Commits)
	}
	var f git.File
	do(git.RepoRef, "readFile", map[string]any{"ref": base, "path": "story/three.md"}, &f)
	if f.Content != "three\n" {
		t.Fatalf("the base has %+v", f)
	}
	if got := pull(p.Number); got.State != "merged" || got.MergeSHA != m1.SHA {
		t.Fatalf("a merged pull request is %+v", got)
	}
	refused(git.ReviewRef, "closePullRequest", map[string]any{"number": p.Number}, connectors.CodeConflict, "")

	// A branch goes only from where it was looked at, and never the default
	refused(git.RepoRef, "deleteBranch", map[string]any{"branch": work, "expectHead": w2.SHA}, connectors.CodeConflict, "One more thing")
	refused(git.RepoRef, "deleteBranch", map[string]any{"branch": main, "expectHead": start}, connectors.CodeInvalid, "default")
	for _, want := range []bool{true, false} {
		var d struct{ Deleted bool }
		do(git.RepoRef, "deleteBranch", map[string]any{"branch": work, "expectHead": w3.SHA}, &d)
		if d.Deleted != want {
			t.Fatalf("deleteBranch gave %v, want %v", d.Deleted, want)
		}
	}
	refused(git.RepoRef, "readTree", map[string]any{"ref": work}, connectors.CodeNotFound, "")
}
