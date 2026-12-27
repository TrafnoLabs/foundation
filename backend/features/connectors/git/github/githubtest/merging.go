package githubtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/connectors/hooks/verify"
)

// History, reviews, checks, merging and webhooks (forge 393f), as GitHub's
// REST and GraphQL references describe them.

// me is who the token's own pull requests, reviews and comments are by.
const me = "ann"

// Hook is one of the repository's webhooks.
type Hook struct {
	ID          int64
	URL, Secret string
	Events      []string
}

// Delivery is one request GitHub would send to a webhook.
type Delivery struct {
	URL    string
	Header http.Header
	Body   []byte
}

// merging is what a repository knows for 393f.
type merging struct {
	checks     map[string][]map[string]any // commit → check runs
	statuses   map[string][]map[string]any
	hooks      []*Hook
	deliveries []Delivery
	ids        int64
	merges     int

	// SlowMerges is how many looks a merge stays pending for; Older has no
	// merge-async, as an Enterprise Server before it; Queue has a merge
	// queue; NoChecks and NoHooks refuse what needs those permissions; and
	// BeforeMerge and BeforeDelete run just before a merge or a branch's
	// deletion takes effect, for what happens in between.
	SlowMerges                int
	Older, Queue              bool
	NoChecks, NoHooks         bool
	BeforeMerge, BeforeDelete func()
}

func newMerging() merging {
	return merging{checks: map[string][]map[string]any{}, statuses: map[string][]map[string]any{}, ids: 80}
}

// merge is one asynchronous merge.
type merge struct {
	uuid, sha, method, title, message string
	looks                             int
	failed                            string
}

// Merges counts the merges made through the API.
func (s *Server) Merges() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.repo.merges
}

// Repo is one of the fake's repositories, for Set.
type Repo = repo

// PushLocked commits path = content to a branch as someone outside, for
// what happens inside BeforeMerge and BeforeDelete, under the lock.
func (s *repo) PushLocked(branch, path, content string) string {
	parent := s.refs[branch]
	if parent == "" {
		parent = s.refs["main"]
	}
	files := copyMap(s.trees[s.commits[parent].tree])
	files[path] = s.putBlob([]byte(content))
	sha := s.putCommit(s.putTree(files), []string{parent}, "Outside push", "Someone")
	s.moved(branch, sha, parent, []string{path})
	return sha
}

// Set changes the first repository's behaviour under the server's lock.
func (s *Server) Set(change func(r *repo)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(s.repo)
}

// Hooks are the first repository's webhooks.
func (s *Server) Hooks() []Hook {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Hook{}
	for _, h := range s.repo.hooks {
		out = append(out, *h)
	}
	return out
}

// Deliveries takes the webhook requests waiting to be sent.
func (s *Server) Deliveries() []Delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.repo.deliveries
	s.repo.deliveries = nil
	return out
}

// Check reports a check run of the commit a branch is at.
func (s *Server) Check(branch, name, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, sha := s.repo, s.refs[branch]
	run := map[string]any{"id": r.id2(), "name": name, "head_sha": sha, "status": "in_progress", "conclusion": nil, "html_url": "https://github.com/" + r.Owner + "/" + r.Repo + "/runs/1", "started_at": r.at(), "completed_at": nil}
	if state != "pending" {
		run["status"], run["conclusion"], run["completed_at"] = "completed", map[string]string{"passed": "success", "failed": "failure"}[state], r.at()
	}
	r.checks[sha] = slices.DeleteFunc(r.checks[sha], func(o map[string]any) bool { return o["name"] == name })
	r.checks[sha] = append(r.checks[sha], run)
	ps := []map[string]any{}
	for _, p := range r.pulls {
		if p.State == "open" && r.refs[p.Head] == sha {
			ps = append(ps, map[string]any{"number": p.Number})
		}
	}
	sent := map[string]any{"pull_requests": ps}
	for k, v := range run {
		sent[k] = v
	}
	r.deliver("check_run", map[string]any{"action": "completed", "check_run": sent})
}

// Status reports a commit status, as services older than check runs do.
func (s *Server) Status(branch, name, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, sha := s.repo, s.refs[branch]
	r.statuses[sha] = append(r.statuses[sha], map[string]any{"context": name, "state": state, "target_url": "https://ci.example.com/1"})
	r.deliver("status", map[string]any{"sha": sha, "context": name, "state": state, "target_url": "https://ci.example.com/1", "updated_at": r.at()})
}

// Review reviews a pull request as somebody else.
func (s *Server) Review(number int, author, state, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.repo.review(s.repo.pulls[number-1], author, state, body)
}

func (s *repo) at() string { return s.now().Format(time.RFC3339) }

func (s *repo) id2() int64 { s.ids++; return s.ids }

// deliver queues an event for the webhooks that take it.
func (s *repo) deliver(event string, body map[string]any) {
	for _, h := range s.hooks {
		if !slices.Contains(h.Events, event) {
			continue
		}
		body["repository"] = s.json()
		raw, _ := json.Marshal(body)
		head := verify.Sign(verify.GitHub, h.Secret, raw, time.Now())
		head.Set("X-GitHub-Event", event)
		head.Set("Content-Type", "application/json")
		s.deliveries = append(s.deliveries, Delivery{URL: h.URL, Header: head, Body: raw})
	}
}

// moved puts a branch at a commit.
func (s *repo) moved(branch, sha, before string, modified []string) {
	s.refs[branch] = sha
	if before == "" {
		before = strings.Repeat("0", 40)
	}
	s.deliver("push", map[string]any{"ref": "refs/heads/" + branch, "before": before, "after": sha, "deleted": false,
		"commits": []map[string]any{{"id": sha, "added": []string{}, "removed": []string{}, "modified": append([]string{}, modified...)}}})
	for _, p := range s.pulls {
		if p.State == "open" && p.Head == branch {
			p.asked = false
			s.pulled(p, "synchronize")
		}
	}
}

// pulled notes a change of a pull request.
func (s *repo) pulled(p *pull, action string) {
	p.Updated = s.now()
	s.deliver("pull_request", map[string]any{"action": action, "number": p.Number, "pull_request": s.pullJSON(p)})
}

func (s *repo) ancestors(c *commit) map[string]bool {
	seen, todo := map[string]bool{}, []string{c.sha}
	for len(todo) > 0 {
		sha := todo[0]
		todo = todo[1:]
		if !seen[sha] {
			seen[sha] = true
			todo = append(todo, s.commits[sha].parents...)
		}
	}
	return seen
}

func (s *repo) holds(c *commit, sha string) bool { return s.ancestors(c)[sha] }

// history is what c holds and not does not, newest first.
func (s *repo) history(c *commit, not map[string]bool) []*commit {
	out := []*commit{}
	for sha := range s.ancestors(c) {
		if !not[sha] {
			out = append(out, s.commits[sha])
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].time.After(out[j].time) })
	return out
}

func (s *repo) parted(a, b *commit) *commit {
	held := s.ancestors(a)
	for _, c := range s.history(b, nil) {
		if held[c.sha] {
			return c
		}
	}
	return nil
}

func (s *repo) merged(p *pull) (map[string]string, []string) {
	base, head := s.commits[s.refs[p.Base]], s.commits[s.refs[p.Head]]
	from := map[string]string{}
	if c := s.parted(base, head); c != nil {
		from = s.trees[c.tree]
	}
	return git.MergeTrees(from, s.trees[base.tree], s.trees[head.tree])
}

// mergeInto merges an open pull request; it gives why not when it cannot.
func (s *repo) mergeInto(p *pull, method, title, message, by string) string {
	files, conflicts := s.merged(p)
	if len(conflicts) > 0 {
		return "Merge conflict: the pull request could not be merged."
	}
	if s.protected[p.Base] {
		return "Required status check \"build\" is expected."
	}
	base, head := s.refs[p.Base], s.refs[p.Head]
	parents := []string{base}
	switch {
	case method == "squash" && title == "":
		title = fmt.Sprintf("%s (#%d)", p.Title, p.Number)
	case method == "merge":
		parents = append(parents, head)
		if title == "" {
			title = fmt.Sprintf("Merge pull request #%d from %s/%s", p.Number, s.Owner, p.Head)
		}
	case method == "rebase":
		title = s.commits[head].message
	}
	p.HeadSHA = head
	p.MergeSHA = s.putCommit(s.putTree(files), parents, strings.TrimSpace(title+"\n\n"+message), by)
	p.State, p.MergedAt = "closed", s.at()
	s.moved(p.Base, p.MergeSHA, base, nil)
	s.pulled(p, "closed")
	return ""
}

func (s *repo) review(p *pull, author, state, body string) map[string]any {
	r := map[string]any{"id": s.id2(), "user": map[string]string{"login": author}, "state": state, "body": body, "commit_id": s.refs[p.Head], "submitted_at": s.at(),
		"html_url": fmt.Sprintf("https://github.com/%s/%s/pull/%d#pullrequestreview-1", s.Owner, s.Repo, p.Number)}
	p.reviews = append(p.reviews, r)
	p.Updated = s.now()
	sent := map[string]any{}
	for k, v := range r {
		sent[k] = v
	}
	sent["state"] = strings.ToLower(state)
	s.deliver("pull_request_review", map[string]any{"action": "submitted", "review": sent, "pull_request": s.pullJSON(p)})
	return r
}

// pages answers one page of a list, with GitHub's Link header.
func pages[T any](w http.ResponseWriter, r *http.Request, all []T) {
	q := r.URL.Query()
	size, _ := strconv.Atoi(q.Get("per_page"))
	n, _ := strconv.Atoi(q.Get("page"))
	if size < 1 {
		size = 30
	}
	from := min(max(n-1, 0)*size, len(all))
	to := min(from+size, len(all))
	if to < len(all) {
		q.Set("page", strconv.Itoa(max(n, 1)+1))
		w.Header().Set("Link", fmt.Sprintf(`<https://api.github.com%s?%s>; rel="next"`, r.URL.Path, q.Encode()))
	}
	write(w, 200, append([]T{}, all[from:to]...))
}

// serveMerging answers 393f's endpoints; false for any other.
func (s *repo) serveMerging(w http.ResponseWriter, r *http.Request, path string, body map[string]json.RawMessage) bool {
	str := func(k string) string {
		var v string
		_ = json.Unmarshal(body[k], &v)
		return v
	}
	num := func(k string) int {
		var v int
		_ = json.Unmarshal(body[k], &v)
		return v
	}
	q := r.URL.Query()
	get, post := r.Method == http.MethodGet, r.Method == http.MethodPost
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	switch {
	case get && path == "/commits":
		c := s.resolve(q.Get("sha"))
		if c == nil {
			fail(w, 404, "Not Found")
			return true
		}
		out := []map[string]any{}
		for _, h := range s.history(c, nil) {
			if dir := q.Get("path"); dir != "" {
				was := map[string]string{}
				if len(h.parents) > 0 {
					was = s.trees[s.commits[h.parents[0]].tree]
				}
				if !slices.ContainsFunc(git.Diff(was, s.trees[h.tree]), func(ch git.Change) bool { return ch.Path == dir || strings.HasPrefix(ch.Path, dir+"/") }) {
					continue
				}
			}
			out = append(out, s.commitJSON(h))
		}
		pages(w, r, out)
	case get && strings.HasPrefix(path, "/compare/"):
		a, b, _ := strings.Cut(strings.TrimPrefix(path, "/compare/"), "...")
		base, head := s.resolve(a), s.resolve(b)
		if base == nil || head == nil || s.parted(base, head) == nil {
			fail(w, 404, "Not Found")
			return true
		}
		ahead, behind := s.history(head, s.ancestors(base)), s.history(base, s.ancestors(head))
		status := "identical"
		switch {
		case len(ahead) > 0 && len(behind) > 0:
			status = "diverged"
		case len(ahead) > 0:
			status = "ahead"
		case len(behind) > 0:
			status = "behind"
		}
		commits := []map[string]any{}
		for _, c := range slices.Backward(ahead) {
			commits = append(commits, s.commitJSON(c))
		}
		write(w, 200, map[string]any{"status": status, "ahead_by": len(ahead), "behind_by": len(behind), "merge_base_commit": s.commitJSON(s.parted(base, head)), "commits": commits})
	case get && len(parts) == 3 && parts[0] == "commits" && (parts[2] == "check-runs" || parts[2] == "status"):
		if s.NoChecks {
			fail(w, 403, "Resource not accessible by personal access token")
			return true
		}
		if parts[2] == "status" {
			write(w, 200, map[string]any{"state": "pending", "statuses": append([]map[string]any{}, s.statuses[parts[1]]...)})
			return true
		}
		write(w, 200, map[string]any{"total_count": len(s.checks[parts[1]]), "check_runs": append([]map[string]any{}, s.checks[parts[1]]...)})
	case parts[0] == "hooks":
		s.serveHooks(w, r, parts, body)
	case get && len(parts) == 3 && parts[0] == "pulls" && parts[1] == "comments":
		for _, p := range s.pulls {
			for _, c := range p.inline {
				if fmt.Sprint(c["id"]) == parts[2] {
					write(w, 200, c)
					return true
				}
			}
		}
		fail(w, 404, "Not Found")
	case len(parts) > 1 && (parts[0] == "pulls" || parts[0] == "issues"):
		n, _ := strconv.Atoi(parts[1])
		if n < 1 || n > len(s.pulls) {
			fail(w, 404, "Not Found")
			return true
		}
		p := s.pulls[n-1]
		what := parts[0] + "/" + strings.Join(parts[2:], "/")
		comment := func(more map[string]any) map[string]any {
			now := s.at()
			c := map[string]any{"id": s.id2(), "user": map[string]string{"login": me}, "body": str("body"), "created_at": now, "updated_at": now, "html_url": fmt.Sprintf("https://github.com/%s/%s/pull/%d#discussion_r1", s.Owner, s.Repo, n)}
			for k, v := range more {
				c[k] = v
			}
			p.Updated = s.now()
			write(w, 201, c)
			return c
		}
		switch {
		case get && what == "pulls/":
			out := s.pullJSON(p)
			if p.State == "open" {
				state := "clean"
				_, conflicts := s.merged(p)
				if len(conflicts) > 0 {
					state = "dirty"
				} else if s.protected[p.Base] {
					state = "blocked"
				}
				out["mergeable"], out["mergeable_state"] = len(conflicts) == 0, state
				if !p.asked { // worked out once somebody asks
					p.asked = true
					out["mergeable"], out["mergeable_state"] = nil, "unknown"
				}
			}
			write(w, 200, out)
		case r.Method == http.MethodPatch && what == "pulls/":
			for k, v := range map[string]*string{"title": &p.Title, "body": &p.Body, "base": &p.Base} {
				if _, ok := body[k]; ok {
					*v = str(k)
				}
			}
			if str("state") == "closed" {
				s.pullJSON(p) // keeps where its head was
				p.State = "closed"
			}
			s.pulled(p, "edited")
			write(w, 200, s.pullJSON(p))
		case get && what == "pulls/reviews":
			pages(w, r, p.reviews)
		case post && what == "pulls/reviews":
			event := str("event")
			if event != "COMMENT" && p.Author == me {
				fail(w, 422, "Can not approve your own pull request")
				return true
			}
			write(w, 200, s.review(p, me, map[string]string{"APPROVE": "APPROVED", "REQUEST_CHANGES": "CHANGES_REQUESTED", "COMMENT": "COMMENTED"}[event], str("body")))
		case get && what == "issues/comments":
			pages(w, r, p.comments)
		case post && what == "issues/comments":
			c := comment(nil)
			p.comments = append(p.comments, c)
			s.deliver("issue_comment", map[string]any{"action": "created", "issue": map[string]any{"number": n, "pull_request": map[string]any{}}, "comment": c})
		case get && what == "pulls/comments":
			pages(w, r, p.inline)
		case post && what == "pulls/comments":
			var line any
			if l := num("line"); l > 0 {
				line = l
			} else if str("subject_type") != "file" {
				fail(w, 422, "Validation Failed: line must be given")
				return true
			}
			if str("commit_id") != s.refs[p.Head] {
				fail(w, 422, "Validation Failed: commit_id is not part of the pull request")
				return true
			}
			c := comment(map[string]any{"path": str("path"), "line": line, "in_reply_to_id": nil})
			p.inline = append(p.inline, c)
			s.deliver("pull_request_review_comment", map[string]any{"action": "created", "pull_request": s.pullJSON(p), "comment": c})
		case post && len(parts) == 5 && parts[2] == "comments" && parts[4] == "replies":
			for _, o := range p.inline {
				if fmt.Sprint(o["id"]) == parts[3] {
					if o["in_reply_to_id"] != nil {
						fail(w, 422, "Validation Failed: replies to replies are not supported")
						return true
					}
					p.inline = append(p.inline, comment(map[string]any{"path": o["path"], "line": o["line"], "in_reply_to_id": o["id"]}))
					return true
				}
			}
			fail(w, 404, "Not Found")
		case r.Method == http.MethodPut && what == "pulls/merge":
			if s.BeforeMerge != nil {
				s.BeforeMerge()
			}
			switch {
			case str("sha") != s.refs[p.Head]:
				fail(w, 409, "Head branch was modified. Review and try the merge again.")
			case p.State != "open":
				fail(w, 405, "Pull Request is not mergeable")
			default:
				if why := s.mergeInto(p, str("merge_method"), str("commit_title"), str("commit_message"), me); why != "" {
					fail(w, 405, why)
					return true
				}
				s.merges++
				write(w, 200, map[string]any{"sha": p.MergeSHA, "merged": true, "message": "Pull Request successfully merged"})
			}
		case what == "pulls/merge-async" || strings.HasPrefix(what, "pulls/merge-async/"):
			s.mergeAsync(w, r, p, parts, str)
		default:
			return false
		}
	default:
		return false
	}
	return true
}

// mergeAsync is PUT /pulls/{n}/merge-async and GET …/{uuid}.
func (s *repo) mergeAsync(w http.ResponseWriter, r *http.Request, p *pull, parts []string, str func(string) string) {
	answer := func(code int, status string, details map[string]any) {
		write(w, code, map[string]any{"status": status, "details": details})
	}
	pending := func(code int, m *merge) {
		answer(code, "pending", map[string]any{"message": "Merge request is in progress.", "uuid": m.uuid, "merge_method": m.method, "merge_action": "default", "expected_head_sha": m.sha})
	}
	if s.Older {
		fail(w, 404, "Not Found")
		return
	}
	if r.Method == http.MethodPut {
		switch {
		case p.MergedAt != "":
			answer(200, "merged", map[string]any{"message": "Pull request is already merged.", "sha": p.MergeSHA})
		case p.State != "open":
			answer(400, "failed", map[string]any{"message": "Pull request is closed."})
		case p.merge != nil && p.merge.failed == "":
			pending(409, p.merge)
		default:
			p.merge = &merge{uuid: fmt.Sprintf("630b9d5e-%d", s.id2()), sha: str("sha"), method: str("merge_method"), title: str("commit_title"), message: str("commit_message")}
			pending(202, p.merge)
		}
		return
	}
	m := p.merge
	if m == nil || len(parts) != 4 || parts[3] != m.uuid {
		fail(w, 404, "Not Found")
		return
	}
	if m.looks++; m.looks <= s.SlowMerges {
		pending(200, m)
		return
	}
	if p.State == "open" && m.failed == "" {
		if s.BeforeMerge != nil {
			s.BeforeMerge()
		}
		switch {
		case s.Queue:
			answer(200, "enqueued", map[string]any{"message": "Pull request is in the merge queue."})
			return
		case s.refs[p.Head] != m.sha:
			m.failed = "Head branch was modified. Review and try the merge again."
		default:
			if m.failed = s.mergeInto(p, m.method, m.title, m.message, me); m.failed == "" {
				s.merges++
			}
		}
	}
	if m.failed != "" {
		answer(200, "failed", map[string]any{"message": m.failed})
		return
	}
	answer(200, "merged", map[string]any{"message": "Pull request was merged.", "sha": p.MergeSHA})
}

func (s *repo) serveHooks(w http.ResponseWriter, r *http.Request, parts []string, body map[string]json.RawMessage) {
	if s.NoHooks {
		fail(w, 403, "Resource not accessible by personal access token")
		return
	}
	shown := func(h *Hook) map[string]any {
		return map[string]any{"id": h.ID, "name": "web", "active": true, "events": h.Events, "config": map[string]string{"url": h.URL, "content_type": "json", "secret": "********"}}
	}
	fill := func(h *Hook) bool {
		var c struct {
			URL    string `json:"url"`
			Type   string `json:"content_type"`
			Secret string `json:"secret"`
		}
		_ = json.Unmarshal(body["config"], &c)
		h.Events = nil
		_ = json.Unmarshal(body["events"], &h.Events)
		h.URL, h.Secret = c.URL, c.Secret
		return c.URL != "" && c.Type == "json" && len(h.Events) > 0
	}
	at := -1
	if len(parts) == 2 {
		at = slices.IndexFunc(s.hooks, func(h *Hook) bool { return strconv.FormatInt(h.ID, 10) == parts[1] })
		if at < 0 {
			fail(w, 404, "Not Found")
			return
		}
	}
	switch {
	case r.Method == http.MethodGet && at < 0:
		out := []map[string]any{}
		for _, h := range s.hooks {
			out = append(out, shown(h))
		}
		pages(w, r, out)
	case r.Method == http.MethodPost && at < 0:
		h := &Hook{ID: s.id2()}
		if !fill(h) {
			fail(w, 422, "Validation Failed")
			return
		}
		s.hooks = append(s.hooks, h)
		s.deliver("ping", nil)
		write(w, 201, shown(h))
	case r.Method == http.MethodPatch && at >= 0:
		fill(s.hooks[at])
		write(w, 200, shown(s.hooks[at]))
	case r.Method == http.MethodDelete && at >= 0:
		s.hooks = slices.Delete(s.hooks, at, at+1)
		w.WriteHeader(204)
	default:
		fail(w, 404, "Not Found")
	}
}

// serveGraph answers the two GraphQL mutations used; 200 whatever happens,
// with the errors in the body.
func (s *Server) serveGraph(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Query     string `json:"query"`
		Variables struct {
			ID      string `json:"id"`
			Repo    string `json:"repo"`
			Updates []struct {
				Name, BeforeOid, AfterOid string
			} `json:"updates"`
		} `json:"variables"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	refuse := func(kind, msg string) {
		write(w, 200, map[string]any{"data": nil, "errors": []map[string]string{{"type": kind, "message": msg}}})
	}
	for _, in := range s.repos {
		switch {
		case strings.Contains(body.Query, "markPullRequestReadyForReview("):
			for _, p := range in.pulls {
				if fmt.Sprintf("PR_%d_%d", in.id, p.Number) == body.Variables.ID {
					p.Draft = false
					in.pulled(p, "ready_for_review")
					write(w, 200, map[string]any{"data": map[string]any{}})
					return
				}
			}
		case strings.Contains(body.Query, "updateRefs(") && body.Variables.Repo == fmt.Sprintf("R_%d", in.id):
			if in.BeforeDelete != nil {
				in.BeforeDelete()
			}
			for _, u := range body.Variables.Updates {
				b := strings.TrimPrefix(u.Name, "refs/heads/")
				if u.AfterOid != strings.Repeat("0", 40) || in.refs[b] != u.BeforeOid {
					refuse("UNPROCESSABLE", "Reference update failed: "+u.Name+" is not at the expected commit")
					return
				}
				for _, p := range in.pulls {
					if p.State == "open" && p.Head == b {
						in.pullJSON(p)
						p.State = "closed"
					}
				}
				delete(in.refs, b)
			}
			write(w, 200, map[string]any{"data": map[string]any{}})
			return
		}
	}
	refuse("NOT_FOUND", "Could not resolve to a node with the global id")
}
