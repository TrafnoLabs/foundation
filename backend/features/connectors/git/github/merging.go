package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
)

// History, reviews, checks and merging on GitHub (forge 393f).

// merging runs the operations 393f added.
func (s *Session) merging(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	switch op {
	case "log":
		return s.log(ctx, args)
	case "mergeBase":
		var a struct{ A, B string }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		c, err := s.between(ctx, a.A, a.B)
		if ce := connectors.AsError(err); ce != nil && ce.Code == connectors.CodeNotFound {
			return nil, connectors.Errorf(connectors.CodeNotFound, "%s and %s have no commit in common, or one of them does not exist", a.A, a.B)
		}
		if err != nil {
			return nil, err
		}
		return git.Result(map[string]any{"sha": c.MergeBase.SHA})
	case "deleteBranch":
		return s.deleteBranch(ctx, args)
	}

	n, err := git.Number(args)
	if err != nil {
		return nil, err
	}
	switch op {
	case "updatePullRequest":
		var a git.UpdateArgs
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if err := a.Check(); err != nil {
			return nil, err
		}
		body := map[string]string{}
		for k, v := range map[string]*string{"title": a.Title, "body": a.Body, "base": a.Base} {
			if v != nil {
				body[k] = *v
			}
		}
		var p pull
		if _, err := s.do(ctx, http.MethodPatch, pullPath(n), nil, body, &p); err != nil {
			return nil, err
		}
		return git.Result(p.toPR())
	case "closePullRequest":
		p, err := s.pull(ctx, n)
		if err != nil {
			return nil, err
		}
		switch p.toPR().State {
		case "merged":
			return nil, connectors.Errorf(connectors.CodeConflict, "pull request %d is merged", n)
		case "open":
			if _, err := s.do(ctx, http.MethodPatch, pullPath(n), nil, map[string]string{"state": "closed"}, &p); err != nil {
				return nil, err
			}
		}
		return git.Result(p.toPR())
	case "markReady":
		p, err := s.pull(ctx, n)
		if err != nil {
			return nil, err
		}
		if p.Draft {
			// GitHub's REST API has no way to do this
			if err := s.graph(ctx, `mutation($id:ID!){markPullRequestReadyForReview(input:{pullRequestId:$id}){clientMutationId}}`, map[string]any{"id": p.NodeID}); err != nil {
				return nil, err
			}
			if p, err = s.pull(ctx, n); err != nil {
				return nil, err
			}
		}
		return git.Result(p.toPR())
	case "listReviews":
		rs, err := s.reviews(ctx, n)
		if err != nil {
			return nil, err
		}
		cs, err := s.comments(ctx, n)
		if err != nil {
			return nil, err
		}
		return git.Result(git.Reviews{Reviews: rs, Comments: cs})
	case "comment":
		return s.comment(ctx, args)
	case "review":
		return s.review(ctx, args)
	case "mergePullRequest":
		return s.mergePullRequest(ctx, args)
	}
	return nil, connectors.Errorf(connectors.CodeNotSupported, "git.github has no operation %q", op)
}

func pullPath(n int) string { return "/pulls/" + strconv.Itoa(n) }

// name is the repository, owner/name.
func (s *Session) name() string { return s.st.Owner + "/" + s.st.Repo }

func (s *Session) pull(ctx context.Context, n int) (pull, error) {
	var p pull
	_, err := s.do(ctx, http.MethodGet, pullPath(n), nil, nil, &p)
	if ce := connectors.AsError(err); ce != nil && ce.Code == connectors.CodeNotFound {
		return p, connectors.Errorf(connectors.CodeNotFound, "there is no pull request %d", n)
	}
	return p, err
}

// log lists commits. The first page resolves the ref, and its cursor
// names that commit, so later pages hold still while the branch moves:
// <commit>:<page>:<commits in a page>.
func (s *Session) log(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var a struct {
		Ref, Path, Cursor string
		Limit             int
	}
	if err := git.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	dir, err := git.CleanDir(a.Path)
	if err != nil {
		return nil, err
	}
	if a.Limit <= 0 || a.Limit > git.LogPage {
		a.Limit = git.LogPage
	}
	sha, page := "", 1
	if a.Cursor != "" {
		parts := strings.Split(a.Cursor, ":")
		if len(parts) == 3 {
			sha = parts[0]
			page, _ = strconv.Atoi(parts[1])
			a.Limit, _ = strconv.Atoi(parts[2])
		}
		if sha == "" || page < 2 || a.Limit < 1 || a.Limit > git.LogPage {
			return nil, connectors.Errorf(connectors.CodeInvalid, "%q is not a cursor log gave", a.Cursor)
		}
	} else {
		c, err := s.resolve(ctx, a.Ref)
		if err != nil {
			return nil, err
		}
		sha = c.SHA
	}
	q := url.Values{"sha": {sha}, "per_page": {strconv.Itoa(a.Limit)}, "page": {strconv.Itoa(page)}}
	if dir != "" {
		q.Set("path", dir)
	}
	var got []commitInfo
	h, err := s.do(ctx, http.MethodGet, "/commits", q, nil, &got)
	if err != nil {
		return nil, err
	}
	out := git.Log{Commits: make([]git.Commit, 0, len(got))}
	for _, c := range got {
		k := git.Commit{SHA: c.SHA, Message: c.Commit.Message, Author: c.Commit.Author.Name, At: c.Commit.Author.Date, Parents: []string{}, URL: c.HTMLURL}
		for _, p := range c.Parents {
			k.Parents = append(k.Parents, p.SHA)
		}
		out.Commits = append(out.Commits, k)
	}
	if more(h) {
		out.Next = fmt.Sprintf("%s:%d:%d", sha, page+1, a.Limit)
	}
	return git.Result(out)
}

// more reports whether a paged answer has another page.
func more(h http.Header) bool { return strings.Contains(h.Get("Link"), `rel="next"`) }

// between is GitHub's compare: head's commits that base does not hold,
// and where the two parted.
type between struct {
	Status    string       `json:"status"` // ahead, behind, diverged or identical
	MergeBase commitInfo   `json:"merge_base_commit"`
	Commits   []commitInfo `json:"commits"` // oldest first
}

func (s *Session) between(ctx context.Context, base, head string) (between, error) {
	var b between
	_, err := s.do(ctx, http.MethodGet, "/compare/"+esc(base)+"..."+esc(head), url.Values{"per_page": {"100"}}, nil, &b)
	return b, err
}

// moved is the refusal of a change to a branch that is at now and was
// looked at when it was at seen.
func (s *Session) moved(ctx context.Context, branch, seen, now string) error {
	b, err := s.between(ctx, seen, now)
	if ce := connectors.AsError(err); ce != nil && ce.Code == connectors.CodeNotFound {
		return git.Moved(branch, nil)
	}
	if err != nil {
		return err
	}
	if b.Status != "ahead" {
		return git.Moved(branch, nil)
	}
	titles := []string{}
	for _, c := range slices.Backward(b.Commits) {
		titles = append(titles, c.Commit.Message)
	}
	return git.Moved(branch, titles)
}

// graph runs one GraphQL mutation, for the few things GitHub's REST API
// cannot do. GraphQL answers 200 with its errors in the body.
func (s *Session) graph(ctx context.Context, query string, vars map[string]any) error {
	u := s.base + "/graphql"
	if root, ok := strings.CutSuffix(s.base, "/api/v3"); ok { // GitHub Enterprise Server
		u = root + "/api/graphql"
	}
	resp, raw, err := s.send(ctx, http.MethodPost, u, map[string]any{"query": query, "variables": vars})
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return s.failure(resp, raw)
	}
	var out struct {
		Errors []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := decode(raw, &out); err != nil {
		return err
	}
	if len(out.Errors) == 0 {
		return nil
	}
	e := out.Errors[0]
	switch e.Type {
	case "NOT_FOUND":
		return connectors.Errorf(connectors.CodeNotFound, "GitHub: %s", e.Message)
	case "RATE_LIMITED", "RATE_LIMIT":
		return &connectors.Error{Code: connectors.CodeRateLimited, Message: "GitHub's rate limit: " + e.Message, Retry: true, RetryAfterMs: 60_000}
	}
	return connectors.Errorf(connectors.CodeInvalid, "GitHub refused: %s", e.Message)
}

const zeros = "0000000000000000000000000000000000000000"

// deleteBranch deletes a branch that is where it was looked at. REST's
// delete takes no such condition, so a push between looking and deleting
// would be lost: GraphQL's updateRefs takes the commit the branch must be
// at.
func (s *Session) deleteBranch(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var a struct{ Branch, ExpectHead string }
	if err := git.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	b, err := git.BranchName(a.Branch)
	if err != nil {
		return nil, err
	}
	r, err := s.repo(ctx)
	if err != nil {
		return nil, err
	}
	if b == r.DefaultBranch {
		return nil, connectors.Errorf(connectors.CodeInvalid, "%s is the default branch, which is never deleted", b)
	}
	look := func() (gone bool, err error) {
		head, err := s.head(ctx, b)
		if err == nil && head != "" && head != a.ExpectHead {
			err = s.moved(ctx, b, a.ExpectHead, head)
		}
		return head == "", err
	}
	gone, err := look()
	if err != nil {
		return nil, err
	}
	if gone {
		return git.Result(map[string]any{"deleted": false})
	}
	err = s.graph(ctx, `mutation($repo:ID!,$updates:[RefUpdate!]!){updateRefs(input:{repositoryId:$repo,refUpdates:$updates}){clientMutationId}}`,
		map[string]any{"repo": r.NodeID, "updates": []map[string]any{{"name": "refs/heads/" + b, "beforeOid": a.ExpectHead, "afterOid": zeros, "force": true}}})
	if err != nil {
		// It may have moved, or somebody else deleted it, just now
		gone, lerr := look()
		if lerr != nil {
			return nil, lerr
		}
		if !gone {
			return nil, err
		}
	}
	return git.Result(map[string]any{"deleted": err == nil})
}

// getPullRequest reads one with what lists leave out: whether it can
// merge, how its checks stand and what its reviews come to.
func (s *Session) getPullRequest(ctx context.Context, n int) (json.RawMessage, error) {
	p, err := s.pull(ctx, n)
	if err != nil {
		return nil, err
	}
	pr := p.toPR()
	if pr.State == "open" {
		switch {
		case p.Mergeable == nil:
			pr.Mergeable = git.MergeUnknown
		case !*p.Mergeable:
			pr.Mergeable = git.MergeConflict
		case p.MergeableState == "blocked" || p.MergeableState == "behind":
			pr.Mergeable = git.MergeBlocked
		default:
			pr.Mergeable = git.MergeYes
		}
	}
	if pr.Checks, err = s.checks(ctx, pr.HeadSHA); err != nil {
		return nil, err
	}
	rs, err := s.reviews(ctx, n)
	if err != nil {
		return nil, err
	}
	pr.Review = git.ReviewState(rs)
	return git.Result(pr)
}

// checkState maps a check run's status and conclusion.
func checkState(status, conclusion string) string {
	switch {
	case status != "completed":
		return git.CheckPending
	case conclusion == "success" || conclusion == "neutral" || conclusion == "skipped":
		return git.CheckPassed
	}
	return git.CheckFailed
}

// statusState maps a commit status's state.
func statusState(state string) string {
	switch state {
	case "pending":
		return git.CheckPending
	case "success":
		return git.CheckPassed
	}
	return git.CheckFailed
}

// checks reads a commit's check runs (GitHub Actions and other Apps) and
// its statuses (older services). A connection made before 393f may lack
// the permission: its checks are unknown, and the pull request is still
// read.
func (s *Session) checks(ctx context.Context, sha string) (*git.Checks, error) {
	var cr struct {
		Runs []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			URL        string `json:"html_url"`
		} `json:"check_runs"`
	}
	var st struct {
		Statuses []struct {
			Context string `json:"context"`
			State   string `json:"state"`
			URL     string `json:"target_url"`
		} `json:"statuses"`
	}
	hidden := false
	for path, out := range map[string]any{"/check-runs": &cr, "/status": &st} {
		h, err := s.do(ctx, http.MethodGet, "/commits/"+url.PathEscape(sha)+path, url.Values{"per_page": {"100"}}, nil, out)
		if ce := connectors.AsError(err); ce != nil {
			if ce.Retryable() {
				return nil, ce
			}
			hidden = true
		}
		hidden = hidden || more(h) // over a hundred: one unread may have failed
	}
	var runs []git.Check
	for _, r := range cr.Runs {
		runs = append(runs, git.Check{Name: r.Name, State: checkState(r.Status, r.Conclusion), URL: r.URL})
	}
	for _, r := range st.Statuses {
		runs = append(runs, git.Check{Name: r.Context, State: statusState(r.State), URL: r.URL})
	}
	c := git.ChecksOf(runs)
	if hidden && c.State != git.CheckFailed {
		c.State = git.CheckUnknown
	}
	return c, nil
}

// allPages reads every page of a list, at most 1 000 items.
func allPages[T any](ctx context.Context, s *Session, path string) ([]T, error) {
	var out []T
	for page := 1; page <= 10; page++ {
		var got []T
		h, err := s.do(ctx, http.MethodGet, path, url.Values{"per_page": {"100"}, "page": {strconv.Itoa(page)}}, nil, &got)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
		if !more(h) {
			break
		}
	}
	return out, nil
}

// reviewInfo is GitHub's review.
type reviewInfo struct {
	ID    int64  `json:"id"`
	State string `json:"state"`
	Body  string `json:"body"`
	SHA   string `json:"commit_id"`
	At    string `json:"submitted_at"`
	URL   string `json:"html_url"`
	User  struct {
		Login string `json:"login"`
	} `json:"user"`
}

// toReview gives a review; ok is false for one that is not one to a
// reader: not submitted yet, or the empty wrapper GitHub puts around
// comments on lines.
func (r reviewInfo) toReview() (git.Review, bool) {
	v := git.Review{ID: strconv.FormatInt(r.ID, 10), Author: r.User.Login, Body: r.Body, SHA: r.SHA, At: r.At, URL: r.URL}
	switch strings.ToUpper(r.State) { // a webhook sends it in lower case
	case "APPROVED":
		v.Verdict = git.Approved
	case "CHANGES_REQUESTED":
		v.Verdict = git.ChangesRequested
	case "DISMISSED":
		v.Verdict = git.Dismissed
	case "COMMENTED":
		v.Verdict = git.Commented
		return v, r.Body != ""
	default:
		return v, false
	}
	return v, true
}

func (s *Session) reviews(ctx context.Context, n int) ([]git.Review, error) {
	got, err := allPages[reviewInfo](ctx, s, pullPath(n)+"/reviews")
	if err != nil {
		return nil, err
	}
	out := []git.Review{}
	for _, r := range got {
		if v, ok := r.toReview(); ok {
			out = append(out, v)
		}
	}
	return out, nil
}

// commentInfo is GitHub's comment, about a pull request or a file of it.
type commentInfo struct {
	ID        int64  `json:"id"`
	Body      string `json:"body"`
	Path      string `json:"path"`
	Line      int    `json:"line"`
	InReplyTo int64  `json:"in_reply_to_id"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	URL       string `json:"html_url"`
	User      struct {
		Login string `json:"login"`
	} `json:"user"`
}

func (c commentInfo) toComment() git.Comment {
	out := git.Comment{ID: strconv.FormatInt(c.ID, 10), Author: c.User.Login, Body: c.Body, Path: c.Path, Line: c.Line, At: c.CreatedAt, URL: c.URL}
	if c.InReplyTo != 0 {
		out.ReplyTo = strconv.FormatInt(c.InReplyTo, 10)
	}
	return out
}

func issueComments(n int) string { return "/issues/" + strconv.Itoa(n) + "/comments" }

func (s *Session) comments(ctx context.Context, n int) ([]git.Comment, error) {
	out := []git.Comment{}
	for _, path := range []string{issueComments(n), pullPath(n) + "/comments"} {
		got, err := allPages[commentInfo](ctx, s, path)
		if err != nil {
			return nil, err
		}
		for _, c := range got {
			out = append(out, c.toComment())
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out, nil
}

// retried reports whether a call began a while ago, so what it was to
// make may be there already; since is how far back to look for it, a
// little before that for clocks that differ.
func retried(ctx adapter.Context) (since string, again bool, err error) {
	began, err := ctx.Began()
	if err != nil {
		return "", false, &connectors.Error{Code: connectors.CodeUnavailable, Message: "the call could not be noted, so nothing was sent; try again", Retry: true}
	}
	return began.Add(-5 * time.Second).UTC().Format(time.RFC3339), time.Since(began) > time.Second, nil
}

func (s *Session) comment(ctx adapter.Context, args json.RawMessage) (json.RawMessage, error) {
	var a git.CommentArgs
	if err := git.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	if err := a.Check(); err != nil {
		return nil, err
	}
	since, again, err := retried(ctx)
	if err != nil {
		return nil, err
	}
	if again {
		cs, err := s.comments(ctx, a.Number)
		if err != nil {
			return nil, err
		}
		for _, c := range cs {
			if c.At >= since && c.Body == a.Body && (a.ReplyTo != "" && c.ReplyTo != "" || c.Path == a.Path && c.Line == a.Line) {
				return git.Result(c)
			}
		}
	}
	path, body := issueComments(a.Number), map[string]any{"body": a.Body}
	switch {
	case a.ReplyTo != "":
		id, err := strconv.ParseInt(a.ReplyTo, 10, 64)
		if err != nil {
			return nil, connectors.Errorf(connectors.CodeNotFound, "there is no comment %q", a.ReplyTo)
		}
		// GitHub answers only the first comment of a thread
		var to commentInfo
		if _, err := s.do(ctx, http.MethodGet, fmt.Sprintf("/pulls/comments/%d", id), nil, nil, &to); err != nil {
			return nil, err
		}
		if to.InReplyTo != 0 {
			id = to.InReplyTo
		}
		path = fmt.Sprintf("%s/comments/%d/replies", pullPath(a.Number), id)
	case a.Path != "":
		p, err := s.pull(ctx, a.Number)
		if err != nil {
			return nil, err
		}
		path = pullPath(a.Number) + "/comments"
		body["commit_id"], body["path"] = p.Head.SHA, a.Path
		if a.Line > 0 {
			body["line"], body["side"] = a.Line, "RIGHT"
		} else {
			body["subject_type"] = "file"
		}
	}
	var c commentInfo
	if _, err := s.do(ctx, http.MethodPost, path, nil, body, &c); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(c.toComment())
	_ = ctx.Accepted(raw)
	return raw, nil
}

func (s *Session) review(ctx adapter.Context, args json.RawMessage) (json.RawMessage, error) {
	var a git.ReviewArgs
	if err := git.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	if err := a.Check(); err != nil {
		return nil, err
	}
	since, again, err := retried(ctx)
	if err != nil {
		return nil, err
	}
	if again {
		rs, err := s.reviews(ctx, a.Number)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			if r.At >= since && r.Verdict == a.Verdict && r.Body == a.Body {
				return git.Result(r)
			}
		}
	}
	p, err := s.pull(ctx, a.Number)
	if err != nil {
		return nil, err
	}
	if a.ExpectHead != "" && a.ExpectHead != p.Head.SHA {
		return nil, s.moved(ctx, p.Head.Ref, a.ExpectHead, p.Head.SHA)
	}
	event := map[string]string{git.Approved: "APPROVE", git.ChangesRequested: "REQUEST_CHANGES", git.Commented: "COMMENT"}[a.Verdict]
	var r reviewInfo
	if _, err := s.do(ctx, http.MethodPost, pullPath(a.Number)+"/reviews", nil, map[string]any{"commit_id": p.Head.SHA, "event": event, "body": a.Body}, &r); err != nil {
		return nil, err
	}
	v, _ := r.toReview()
	raw, _ := json.Marshal(v)
	_ = ctx.Accepted(raw)
	return raw, nil
}

// mergeAnswer is what merge-async says.
type mergeAnswer struct {
	Status  string `json:"status"` // pending, merged, enqueued or failed
	Details struct {
		Message  string `json:"message"`
		UUID     string `json:"uuid"`
		SHA      string `json:"sha"`
		Expected string `json:"expected_head_sha"`
	} `json:"details"`
}

// mergeWaits is how long mergePullRequest waits between looks at a merge
// GitHub is still working on, before it answers that it is to be tried
// again.
var mergeWaits = []time.Duration{500 * time.Millisecond, time.Second, 1500 * time.Millisecond}

// mergePullRequest merges a pull request that is still at the commit
// looked at. GitHub merges in the background: a call that finds it still
// working fails as unavailable, and one made again (by a retry, or by
// somebody else pressing Merge) finds the same merge, pending or done, so
// there is ever one.
func (s *Session) mergePullRequest(ctx adapter.Context, args json.RawMessage) (json.RawMessage, error) {
	var a git.MergeArgs
	if err := git.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	if err := a.Check(); err != nil {
		return nil, err
	}
	done := func(m git.Merged) (json.RawMessage, error) {
		raw, _ := json.Marshal(m)
		_ = ctx.Accepted(raw)
		return raw, nil
	}
	p, err := s.pull(ctx, a.Number)
	if err != nil {
		return nil, err
	}
	switch pr := p.toPR(); {
	case pr.HeadSHA != a.ExpectHead:
		return nil, s.moved(ctx, pr.Head, a.ExpectHead, pr.HeadSHA)
	case pr.State == "merged":
		return done(git.Merged{Number: a.Number, State: "merged", SHA: pr.MergeSHA})
	case pr.State != "open":
		return nil, connectors.Errorf(connectors.CodeInvalid, "pull request %d is closed", a.Number)
	case pr.Draft:
		return nil, connectors.Errorf(connectors.CodeInvalid, "pull request %d is still a draft: mark it ready first", a.Number)
	}
	body := map[string]any{"sha": a.ExpectHead, "merge_method": a.Method}
	if a.Title != "" {
		body["commit_title"] = a.Title
	}
	if a.Message != "" {
		body["commit_message"] = a.Message
	}
	root := s.base + "/repos/" + url.PathEscape(s.st.Owner) + "/" + url.PathEscape(s.st.Repo) + pullPath(a.Number)
	resp, raw, err := s.send(ctx, http.MethodPut, root+"/merge-async", body)
	if err != nil {
		return nil, err
	}
	var m mergeAnswer
	_ = json.Unmarshal(raw, &m)
	if resp.StatusCode == http.StatusNotFound { // a GitHub Enterprise Server without it
		return s.mergeNow(ctx, a, body, done)
	}
	if m.Status == "" {
		if resp.StatusCode >= 400 {
			return nil, s.failure(resp, raw)
		}
		return nil, connectors.Errorf(connectors.CodeUnavailable, "GitHub did not say what became of the merge")
	}
	if m.Status == "pending" && m.Details.Expected != "" && m.Details.Expected != a.ExpectHead {
		return nil, connectors.Errorf(connectors.CodeConflict, "GitHub is already merging pull request %d as it was at another commit: look again in a moment", a.Number).NotRetryable()
	}
	id := m.Details.UUID
	for _, wait := range mergeWaits {
		if m.Status != "pending" || id == "" {
			break
		}
		select {
		case <-ctx.Done():
			return nil, connectors.Errorf(connectors.CodeUnavailable, "cancelled")
		case <-time.After(wait):
		}
		m = mergeAnswer{}
		if resp, raw, err = s.send(ctx, http.MethodGet, root+"/merge-async/"+url.PathEscape(id), nil); err != nil {
			return nil, err
		}
		if resp.StatusCode >= 400 {
			return nil, s.failure(resp, raw)
		}
		if err := decode(raw, &m); err != nil {
			return nil, err
		}
	}
	switch m.Status {
	case "merged":
		return done(git.Merged{Number: a.Number, State: "merged", SHA: m.Details.SHA})
	case "enqueued":
		return done(git.Merged{Number: a.Number, State: "queued"})
	case "failed":
		// It may have moved after it was read
		if p, err := s.pull(ctx, a.Number); err == nil && p.Head.SHA != a.ExpectHead {
			return nil, s.moved(ctx, p.Head.Ref, a.ExpectHead, p.Head.SHA)
		}
		return nil, connectors.Errorf(connectors.CodeInvalid, "GitHub did not merge pull request %d: %s", a.Number, m.Details.Message)
	}
	return nil, &connectors.Error{Code: connectors.CodeUnavailable, Message: fmt.Sprintf("GitHub is still merging pull request %d: ask again in a moment", a.Number), Retry: true, RetryAfterMs: 2000}
}

// mergeNow merges with the older endpoint, which answers when it is done.
func (s *Session) mergeNow(ctx context.Context, a git.MergeArgs, body map[string]any, done func(git.Merged) (json.RawMessage, error)) (json.RawMessage, error) {
	var out struct {
		SHA string `json:"sha"`
	}
	_, err := s.do(ctx, http.MethodPut, pullPath(a.Number)+"/merge", nil, body, &out)
	if err == nil {
		return done(git.Merged{Number: a.Number, State: "merged", SHA: out.SHA})
	}
	// Somebody may have pushed, or merged it, since it was read
	p, perr := s.pull(ctx, a.Number)
	switch {
	case perr != nil:
		return nil, err
	case p.Head.SHA != a.ExpectHead:
		return nil, s.moved(ctx, p.Head.Ref, a.ExpectHead, p.Head.SHA)
	case p.MergedAt != "":
		return done(git.Merged{Number: a.Number, State: "merged", SHA: p.MergeSHA})
	}
	return nil, err
}
