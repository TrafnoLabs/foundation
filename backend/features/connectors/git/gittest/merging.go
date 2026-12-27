package gittest

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
)

// History, reviews, checks and merging on the test server (forge 393f).

// ancestors is every commit c holds, itself included.
func (r *repo) ancestors(c *commit) map[string]bool {
	seen := map[string]bool{}
	todo := []string{c.SHA}
	for len(todo) > 0 {
		sha := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[sha] {
			continue
		}
		seen[sha] = true
		todo = append(todo, r.commits[sha].Parents...)
	}
	return seen
}

// history is the commits c holds, newest first: a commit always before
// those it follows.
func (r *repo) history(c *commit) []*commit {
	var out []*commit
	for sha := range r.ancestors(c) {
		out = append(out, r.commits[sha])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].made > out[j].made })
	return out
}

// mergeBase is the newest commit both hold, nil when they share none.
func (r *repo) mergeBase(a, b *commit) *commit {
	held := r.ancestors(a)
	for _, c := range r.history(b) {
		if held[c.SHA] {
			return c
		}
	}
	return nil
}

// threeWay merges head into base from where they parted.
func (r *repo) threeWay(base, head *commit) (tree map[string]string, conflicts []string) {
	from := map[string]string{}
	if c := r.mergeBase(base, head); c != nil {
		from = c.Tree
	}
	return git.MergeTrees(from, base.Tree, head.Tree)
}

// titles are the first lines of the commits to holds and from does not,
// newest first; nil when from is not in to.
func (r *repo) titles(from string, to *commit) []string {
	old := r.commits[from]
	if old == nil || !r.ancestors(to)[from] {
		return nil
	}
	held := r.ancestors(old)
	out := []string{}
	for _, c := range r.history(to) {
		if !held[c.SHA] {
			out = append(out, c.Message)
		}
	}
	return out
}

// pull finds a pull request.
func (r *repo) pull(n int) (*pr, error) {
	if n < 1 || n > len(r.prs) {
		return nil, connectors.Errorf(connectors.CodeNotFound, "there is no pull request %d", n)
	}
	return r.prs[n-1], nil
}

// changed notes that a pull request changed; under s.mu.
func (s *Server) changed(r *repo, p *pr) {
	p.UpdatedAt = s.now().UTC().Format(time.RFC3339Nano)
	r.emit(git.EventPR, p.PullRequest)
}

// aboutPull is a pull request with what getPullRequest adds. A protected base
// asks for checks that passed and no request for changes.
func (r *repo) aboutPull(p *pr) git.PullRequest {
	out := p.PullRequest
	out.Checks = git.ChecksOf(r.checks[p.HeadSHA])
	out.Review = git.ReviewState(p.reviews)
	if p.State != "open" {
		return out
	}
	base, head := r.commits[r.refs[p.Base]], r.commits[p.HeadSHA]
	_, conflicts := r.threeWay(base, head)
	switch {
	case len(conflicts) > 0:
		out.Mergeable = git.MergeConflict
	case r.protected[p.Base] && (out.Checks.State == git.CheckFailed || out.Checks.State == git.CheckPending || out.Review == git.ChangesRequested):
		out.Mergeable = git.MergeBlocked
	default:
		out.Mergeable = git.MergeYes
	}
	return out
}

// merge merges an open pull request as by; under s.mu.
func (s *Server) merge(r *repo, p *pr, a git.MergeArgs, by git.Author) (git.Merged, error) {
	switch {
	case p.HeadSHA != a.ExpectHead:
		return git.Merged{}, git.Moved(p.Head, r.titles(a.ExpectHead, r.commits[p.HeadSHA]))
	case p.State == "merged":
		return git.Merged{Number: p.Number, State: "merged", SHA: p.MergeSHA}, nil
	case p.State != "open":
		return git.Merged{}, connectors.Errorf(connectors.CodeInvalid, "pull request %d is closed", p.Number)
	case p.Draft:
		return git.Merged{}, connectors.Errorf(connectors.CodeInvalid, "pull request %d is still a draft: mark it ready first", p.Number)
	}
	base, head := r.commits[r.refs[p.Base]], r.commits[p.HeadSHA]
	tree, conflicts := r.threeWay(base, head)
	if len(conflicts) > 0 {
		return git.Merged{}, connectors.Errorf(connectors.CodeInvalid, "%s and %s both changed %s: settle that on %s first", p.Head, p.Base, strings.Join(conflicts, ", "), p.Head)
	}
	if r.aboutPull(p).Mergeable == git.MergeBlocked {
		return git.Merged{}, connectors.Errorf(connectors.CodeInvalid, "%s is protected: the checks must pass and nobody may be asking for changes", p.Base)
	}
	title, now := a.Title, s.now().UTC()
	c := &commit{Parents: []string{base.SHA}, Tree: tree, Author: by, Time: now}
	switch a.Method {
	case git.MethodRebase: // one commit after another; the last has the whole tree
		news := r.history(head)
		held := r.ancestors(base)
		last := base
		for i := len(news) - 1; i >= 0; i-- {
			if o := news[i]; !held[o.SHA] && len(o.Parents) < 2 {
				step := &commit{Parents: []string{last.SHA}, Tree: r.replay(last, o), Message: o.Message, Author: o.Author, Time: now}
				r.make(step)
				last = step
			}
		}
		p.MergeSHA = last.SHA
	default:
		if a.Method == git.MethodSquash {
			if title == "" {
				title = fmt.Sprintf("%s (#%d)", p.Title, p.Number)
			}
		} else {
			c.Parents = append(c.Parents, head.SHA)
			if title == "" {
				title = fmt.Sprintf("Merge pull request #%d from %s", p.Number, p.Head)
				if a.Message == "" {
					a.Message = p.Title
				}
			}
		}
		c.Message = strings.TrimSpace(title + "\n\n" + a.Message)
		p.MergeSHA = r.make(c)
	}
	p.State = "merged"
	s.changed(r, p)
	r.move(p.Base, p.MergeSHA)
	return git.Merged{Number: p.Number, State: "merged", SHA: p.MergeSHA}, nil
}

// replay is the tree of o's own changes made on top of onto.
func (r *repo) replay(onto, o *commit) map[string]string {
	var was map[string]string
	if len(o.Parents) > 0 {
		was = r.commits[o.Parents[0]].Tree
	}
	tree := map[string]string{}
	for p, sha := range onto.Tree {
		tree[p] = sha
	}
	for _, ch := range git.Diff(was, o.Tree) {
		if ch.Status == git.Deleted {
			delete(tree, ch.Path)
		} else {
			tree[ch.Path] = o.Tree[ch.Path]
		}
	}
	return tree
}

// check sets a check of a commit; under s.mu.
func (s *Server) check(r *repo, sha string, c git.Check) {
	runs := r.checks[sha]
	found := false
	for i := range runs {
		if runs[i].Name == c.Name {
			runs[i], found = c, true
		}
	}
	if !found {
		runs = append(runs, c)
	}
	r.checks[sha] = runs
	e := git.Checked{SHA: sha, Name: c.Name, State: c.State, PullRequests: []int{}, At: s.now().UTC().Format(time.RFC3339Nano)}
	for _, p := range r.prs {
		if p.State == "open" && p.HeadSHA == sha {
			e.PullRequests = append(e.PullRequests, p.Number)
		}
	}
	r.emit(git.EventChecked, e)
}

// addReview and addComment put what somebody says on a pull request;
// under s.mu.
func (s *Server) addReview(r *repo, p *pr, by, verdict, body string) git.Review {
	r.said++
	v := git.Review{ID: strconv.Itoa(r.said), Author: by, Verdict: verdict, Body: body, SHA: p.HeadSHA, At: s.now().UTC().Format(time.RFC3339Nano)}
	p.reviews = append(p.reviews, v)
	r.emit(git.EventReviewed, git.Reviewed{Number: p.Number, Kind: git.KindReview, ID: v.ID, Author: by, Verdict: verdict, Body: body, At: v.At})
	s.changed(r, p)
	return v
}

func (s *Server) addComment(r *repo, p *pr, by string, a git.CommentArgs) (git.Comment, error) {
	c := git.Comment{Author: by, Body: a.Body, Path: a.Path, Line: a.Line, ReplyTo: a.ReplyTo}
	if a.ReplyTo != "" {
		for _, o := range p.comments {
			if o.ID == a.ReplyTo && o.Path != "" {
				c.Path, c.Line = o.Path, o.Line
			}
		}
		if c.Path == "" {
			return c, connectors.Errorf(connectors.CodeNotFound, "pull request %d has no comment %s about a file", p.Number, a.ReplyTo)
		}
	}
	if a.Path != "" && !r.touches(p, a.Path) {
		return c, connectors.Errorf(connectors.CodeInvalid, "pull request %d does not change %s", p.Number, a.Path)
	}
	r.said++
	c.ID, c.At = strconv.Itoa(r.said), s.now().UTC().Format(time.RFC3339Nano)
	p.comments = append(p.comments, c)
	r.emit(git.EventReviewed, git.Reviewed{Number: p.Number, Kind: git.KindComment, ID: c.ID, Author: by, Body: c.Body, Path: c.Path, Line: c.Line, At: c.At})
	s.changed(r, p)
	return c, nil
}

// touches reports whether a pull request changes a file.
func (r *repo) touches(p *pr, path string) bool {
	head := r.commits[p.HeadSHA]
	var from map[string]string
	if c := r.mergeBase(r.commits[r.refs[p.Base]], head); c != nil {
		from = c.Tree
	}
	return from[path] != head.Tree[path]
}

// merging runs the operations of forge 393f; under s.mu.
func (x *session) merging(ctx adapter.Context, r *repo, op string, args json.RawMessage) (json.RawMessage, error) {
	accept := func(v any) (json.RawMessage, error) {
		raw := mustJSON(v)
		_ = ctx.Accepted(raw)
		return raw, nil
	}
	switch op {
	case "log":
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
		c, err := r.resolve(a.Ref)
		if err != nil {
			return nil, err
		}
		if a.Limit <= 0 || a.Limit > git.LogPage {
			a.Limit = git.LogPage
		}
		from := 0
		if a.Cursor != "" { // the commit the first page began at, and how many were given
			sha, n, _ := strings.Cut(a.Cursor, ":")
			at, err := strconv.Atoi(n)
			if c = r.commits[sha]; c == nil || err != nil || at < 0 {
				return nil, connectors.Errorf(connectors.CodeInvalid, "%q is not a cursor log gave", a.Cursor)
			}
			from = at
		}
		all := []git.Commit{}
		for _, h := range r.history(c) {
			if dir != "" && !r.touched(h, dir) {
				continue
			}
			all = append(all, git.Commit{SHA: h.SHA, Message: h.Message, Author: h.Author.Name, At: h.Time.Format(time.RFC3339), Parents: append([]string{}, h.Parents...)})
		}
		from = min(from, len(all))
		to := min(from+a.Limit, len(all))
		out := git.Log{Commits: all[from:to]}
		if to < len(all) {
			out.Next = fmt.Sprintf("%s:%d", c.SHA, to)
		}
		return git.Result(out)
	case "mergeBase":
		var a struct{ A, B string }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		one, err := r.resolve(a.A)
		if err != nil {
			return nil, err
		}
		two, err := r.resolve(a.B)
		if err != nil {
			return nil, err
		}
		c := r.mergeBase(one, two)
		if c == nil {
			return nil, connectors.Errorf(connectors.CodeNotFound, "%s and %s have no commit in common", a.A, a.B)
		}
		return git.Result(map[string]any{"sha": c.SHA})
	case "deleteBranch":
		var a struct{ Branch, ExpectHead string }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		b, err := git.BranchName(a.Branch)
		if err != nil {
			return nil, err
		}
		head, ok := r.refs[b]
		switch {
		case b == r.def:
			return nil, connectors.Errorf(connectors.CodeInvalid, "%s is the default branch, which is never deleted", b)
		case !ok:
			return git.Result(map[string]any{"deleted": false})
		case r.protected[b]:
			return nil, connectors.Errorf(connectors.CodeInvalid, "branch %s is protected", b)
		case head != a.ExpectHead:
			return nil, git.Moved(b, r.titles(a.ExpectHead, r.commits[head]))
		}
		delete(r.refs, b)
		for _, p := range r.prs {
			if p.State == "open" && (p.Head == b || p.Base == b) {
				p.State = "closed"
				x.s.changed(r, p)
			}
		}
		return git.Result(map[string]any{"deleted": true})
	}

	n, err := git.Number(args)
	if err != nil {
		return nil, err
	}
	p, err := r.pull(n)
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
		if a.Base != nil {
			if _, ok := r.refs[*a.Base]; !ok || *a.Base == p.Head || p.State != "open" {
				return nil, connectors.Errorf(connectors.CodeInvalid, "pull request %d cannot merge into %s", n, *a.Base)
			}
			p.Base = *a.Base
		}
		if a.Title != nil {
			p.Title = *a.Title
		}
		if a.Body != nil {
			p.Body = *a.Body
		}
		x.s.changed(r, p)
		return git.Result(p.PullRequest)
	case "closePullRequest":
		switch p.State {
		case "merged":
			return nil, connectors.Errorf(connectors.CodeConflict, "pull request %d is merged", n)
		case "open":
			p.State = "closed"
			x.s.changed(r, p)
		}
		return git.Result(p.PullRequest)
	case "markReady":
		if p.Draft {
			p.Draft = false
			x.s.changed(r, p)
		}
		return git.Result(p.PullRequest)
	case "listReviews":
		return git.Result(git.Reviews{Reviews: append([]git.Review{}, p.reviews...), Comments: append([]git.Comment{}, p.comments...)})
	case "comment":
		var a git.CommentArgs
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if err := a.Check(); err != nil {
			return nil, err
		}
		c, err := x.s.addComment(r, p, Tester, a)
		if err != nil {
			return nil, err
		}
		return accept(c)
	case "review":
		var a git.ReviewArgs
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if err := a.Check(); err != nil {
			return nil, err
		}
		if a.ExpectHead != "" && a.ExpectHead != p.HeadSHA {
			return nil, git.Moved(p.Head, r.titles(a.ExpectHead, r.commits[p.HeadSHA]))
		}
		return accept(x.s.addReview(r, p, Tester, a.Verdict, a.Body))
	case "mergePullRequest":
		var a git.MergeArgs
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if err := a.Check(); err != nil {
			return nil, err
		}
		m, err := x.s.merge(r, p, a, git.Author{Name: Tester, Email: "tester@example.invalid"})
		if err != nil {
			return nil, err
		}
		return accept(m)
	}
	return nil, connectors.Errorf(connectors.CodeNotSupported, "no operation %q", op)
}

// touched reports whether a commit changed path, or something in it,
// against its first parent.
func (r *repo) touched(c *commit, path string) bool {
	var was map[string]string
	if len(c.Parents) > 0 {
		was = r.commits[c.Parents[0]].Tree
	}
	for _, ch := range git.Diff(was, c.Tree) {
		if ch.Path == path || strings.HasPrefix(ch.Path, path+"/") {
			return true
		}
	}
	return false
}

// Outsider is who the control contract's reviews and merges are by.
const Outsider = "reviewer"

// conflict opens a pull request whose branch and base both changed
// README.md; under s.mu.
func (x *session) conflict(r *repo) (json.RawMessage, error) {
	r.pushes++
	branch := fmt.Sprintf("outside/readme-%d", r.pushes)
	from := r.commits[r.refs[r.def]]
	for _, b := range []string{branch, r.def} {
		tree := map[string]string{}
		for p, sha := range from.Tree {
			tree[p] = sha
		}
		tree["README.md"] = r.put([]byte(fmt.Sprintf("# Test repository\n\nAs %s has it, change %d.\n", b, r.pushes)))
		r.move(b, r.make(&commit{Parents: []string{from.SHA}, Tree: tree, Message: "Change the README on " + b, Author: git.Author{Name: Outsider, Email: "reviewer@example.invalid"}, Time: x.s.now().UTC()}))
	}
	n := len(r.prs) + 1
	p := &pr{PullRequest: git.PullRequest{Number: n, URL: fmt.Sprintf("gittest://%s/pull/%d", x.conn, n), State: "open", Title: "Change the README", Head: branch, Base: r.def, HeadSHA: r.refs[branch], Author: Outsider}}
	r.prs = append(r.prs, p)
	x.s.changed(r, p)
	return git.Result(map[string]any{"number": n, "branch": branch})
}
