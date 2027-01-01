// Package gittest is the Git test server (forge 24a): a builtin connector
// type, gittest.repo, implementing git.repo@1, git.review@1 and (forge
// 393e) git.hosting@1 over repositories it keeps in memory, one per
// connection and those made through it (hosting.go), with its own
// contract gittest.control@1 to push from outside, inject faults, protect
// branches, check, review and merge pull requests and read the log. Every git part is tested
// against it without a host.
//
// A fresh connection's repository has one commit on its default branch
// (README.md). Blob shas are git's; commit shas are made the same way
// from the commit's tree, parents, author and message. Its state lives in
// the process that serves the type (a test server): give it one adapter
// instance.
package gittest

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The test server's type and control contract.
const (
	TypeID     = "gittest.repo"
	ControlID  = "gittest.control"
	ControlRef = "gittest.control@1"
)

const settings = `{"type":"object","properties":{
  "defaultBranch":{"type":"string","title":"Default branch","description":"The branch a fresh repository starts with; main when left out"},
  "allowDefaultBranch":{"type":"boolean","title":"Allow commits to the default branch","description":"Let the git tools and nodes commit straight to the default branch; otherwise they commit to another branch"}}}`

// Type is the test server's connector type.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{git.RepoRef, git.ReviewRef, git.HostingRef, ControlRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(settings),
		Services: []string{"files"},
		Meta:     connectors.Meta{Title: "Git test server", Description: "A pretend git host in memory: each connection is a repository with git.repo@1 and git.review@1 (branches, files, commits, pull requests) and makes more with git.hosting@1, named by repository, and gittest.control@1 pushes from outside, fails calls, protects branches and checks, reviews and merges pull requests. For tests and trying the git connector by hand; nothing leaves the server.", Tags: []string{"git", "test"}},
	}
}

func j(s string) json.RawMessage { return json.RawMessage(s) }

var ok = j(`{"type":"object","properties":{"ok":{"type":"boolean","description":"Always true"}},"required":["ok"]}`)

// ControlContract is gittest.control@1.
func ControlContract() connectors.Contract {
	c := connectors.Contract{
		ID: ControlID, Version: 1,
		Meta: connectors.Meta{Title: "Git test server control", Description: "Drives the Git test server from outside: push a commit or a tag as someone else would, fail the next calls of an operation, protect a branch, open a pull request that conflicts, report a check, review and merge a pull request, and read a repository's branches, log and pull requests. For tests only.", Tags: []string{"git", "test"}},
		Operations: []connectors.Operation{
			{
				ID: "push", Title: "Push from outside", Description: "Commits to a branch as someone outside Axiom would, raising git.repo's pushed event. Without changes it writes pushes/<n>.md.",
				Effect: connectors.EffectWrite,
				Args: j(`{"type":"object","properties":{
  "branch":{"type":"string","description":"The branch; the default branch when left out"},
  "message":{"type":"string","description":"The commit message"},
  "changes":{"type":"array","description":"The files to write or delete","items":{"type":"object","properties":{
    "path":{"type":"string","description":"The file's path"},
    "content":{"type":"string","description":"Its new content"},
    "encoding":{"type":"string","enum":["text","base64"],"description":"How content is written; text when left out"},
    "lfs":{"type":"boolean","description":"Keep it with Git LFS, as a clone that has it set up does"},
    "unsent":{"type":"boolean","description":"With lfs, commit the pointer but never send the content, as a clone without Git LFS's hook does"},
    "delete":{"type":"boolean","description":"Delete it"}},"required":["path"]}}}}`),
				Result:   j(`{"type":"object","properties":{"sha":{"type":"string","description":"The new commit"},"branch":{"type":"string","description":"The branch"}},"required":["sha","branch"]}`),
				Examples: []connectors.Example{{Args: j(`{"branch":"main","message":"Fix a typo","changes":[{"path":"README.md","content":"# Site\n"}]}`), Result: j(`{"sha":"1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c","branch":"main"}`)}},
				Errors:   []string{connectors.CodeInvalid},
			},
			{
				ID: "tag", Title: "Tag a commit", Description: "Points a tag at a commit (the default branch's head when ref is left out), as someone pushing a tag would, raising git.repo's pushed event for refs/tags/<name> (releases).",
				Effect: connectors.EffectWrite,
				Args: j(`{"type":"object","properties":{
  "name":{"type":"string","description":"The tag's name, v1.2.0"},
  "ref":{"type":"string","description":"The branch or commit to tag; the default branch when left out"}},"required":["name"]}`),
				Result:   j(`{"type":"object","properties":{"sha":{"type":"string","description":"The commit tagged"},"ref":{"type":"string","description":"The full tag ref"}},"required":["sha","ref"]}`),
				Examples: []connectors.Example{{Args: j(`{"name":"v1.2.0"}`), Result: j(`{"sha":"1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c","ref":"refs/tags/v1.2.0"}`)}},
				Errors:   []string{connectors.CodeInvalid, connectors.CodeNotFound},
			},
			{
				ID: "fail", Title: "Fail the next calls", Description: "Makes the next times calls of a git.repo, git.review or git.hosting operation fail with the error kind given (rateLimited and unavailable are retried by jobs).",
				Effect: connectors.EffectWrite,
				Args: j(`{"type":"object","properties":{
  "operation":{"type":"string","description":"The operation, such as commit or openPullRequest"},
  "times":{"type":"integer","minimum":1,"description":"How many calls fail; once when left out"},
  "kind":{"type":"string","enum":["auth","notFound","conflict","invalid","rateLimited","unavailable","notSupported"],"description":"The error code; unavailable when left out"}},"required":["operation"]}`),
				Result: ok, Examples: []connectors.Example{{Args: j(`{"operation":"commit","times":2,"kind":"unavailable"}`), Result: j(`{"ok":true}`)}},
				Errors: []string{connectors.CodeInvalid},
			},
			{
				ID: "protect", Title: "Protect a branch", Description: "Refuses commits to a branch (invalid), as a host's branch protection does; protected false lifts it.",
				Effect: connectors.EffectWrite,
				Args: j(`{"type":"object","properties":{
  "branch":{"type":"string","description":"The branch"},
  "protected":{"type":"boolean","description":"False lifts the protection; true when left out"}},"required":["branch"]}`),
				Result: ok, Examples: []connectors.Example{{Args: j(`{"branch":"main"}`), Result: j(`{"ok":true}`)}},
			},
			{
				ID: "reset", Title: "Rewrite a branch from outside", Description: "Points a branch at another commit as a forced push would, so commits after it are gone from the branch, raising pushed; without to, deletes the branch.",
				Effect: connectors.EffectWrite,
				Args: j(`{"type":"object","properties":{
  "branch":{"type":"string","description":"The branch"},
  "to":{"type":"string","description":"The commit or ref it points at afterwards; the branch is deleted when left out"}},"required":["branch"]}`),
				Result: ok, Examples: []connectors.Example{{Args: j(`{"branch":"docs/post","to":"9fceb02d0ae598e95dc970b74767f19372d61af8"}`), Result: j(`{"ok":true}`)}},
				Errors: []string{connectors.CodeNotFound},
			},
			{
				ID: "setRepository", Title: "Change a repository from outside", Description: "Makes a repository made through git.hosting public, private again, or gone, as its owner could at the host. One that is gone answers nothing until it is brought back.",
				Effect: connectors.EffectWrite,
				Args: j(`{"type":"object","properties":{
  "private":{"type":"boolean","description":"Whether only those invited can read it"},
  "gone":{"type":"boolean","description":"True deletes it; false brings it back"},
  "lfsFull":{"type":"boolean","description":"Whether the storage its Git LFS has is used up"},
  "size":{"type":"integer","minimum":0,"description":"How much its history holds, in bytes"}}}`),
				Result: ok, Examples: []connectors.Example{{Args: j(`{"private":false}`), Result: j(`{"ok":true}`)}},
				Errors: []string{connectors.CodeInvalid},
			},
			{
				ID: "merge", Title: "Merge a pull request", Description: "Merges an open pull request from outside, as a reviewer at the host would: its base takes the head's changes in a merge commit, raising pushed and pullRequestChanged.",
				Effect:   connectors.EffectWrite,
				Args:     j(`{"type":"object","properties":{"number":{"type":"integer","description":"The pull request's number"}},"required":["number"]}`),
				Result:   j(`{"type":"object","properties":{"sha":{"type":"string","description":"The merge commit"}},"required":["sha"]}`),
				Examples: []connectors.Example{{Args: j(`{"number":1}`), Result: j(`{"sha":"1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c"}`)}},
				Errors:   []string{connectors.CodeNotFound, connectors.CodeConflict, connectors.CodeInvalid},
			},
			{
				ID: "conflict", Title: "Open a conflicting pull request", Description: "Opens a pull request from outside whose branch and the default branch have both changed README.md since they parted, so it cannot merge until that is settled.",
				Effect:   connectors.EffectWrite,
				Args:     j(`{"type":"object","properties":{}}`),
				Result:   j(`{"type":"object","properties":{"number":{"type":"integer","description":"The pull request's number"},"branch":{"type":"string","description":"The branch it merges from"}},"required":["number","branch"]}`),
				Examples: []connectors.Example{{Args: j(`{}`), Result: j(`{"number":2,"branch":"outside/readme-1"}`)}},
			},
			{
				ID: "check", Title: "Report a check", Description: "Reports a check of a pull request's last commit, or of the commit a ref names, as a build at the host would, raising checked.",
				Effect: connectors.EffectWrite,
				Args: j(`{"type":"object","properties":{
  "number":{"type":"integer","description":"The pull request whose last commit was checked"},
  "ref":{"type":"string","description":"Or the branch or commit that was; the default branch when both are left out"},
  "name":{"type":"string","description":"The check's name; build when left out"},
  "state":{"type":"string","enum":["pending","passed","failed"],"description":"How it stands; failed when left out"}}}`),
				Result:   j(`{"type":"object","properties":{"sha":{"type":"string","description":"The commit checked"}},"required":["sha"]}`),
				Examples: []connectors.Example{{Args: j(`{"number":1,"state":"failed"}`), Result: j(`{"sha":"1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c"}`)}},
				Errors:   []string{connectors.CodeNotFound},
			},
			{
				ID: "review", Title: "Review from outside", Description: "Reviews a pull request as somebody at the host would, or comments on it when no verdict is given, raising reviewed.",
				Effect: connectors.EffectWrite,
				Args: j(`{"type":"object","properties":{
  "number":{"type":"integer","description":"The pull request's number"},
  "verdict":{"type":"string","enum":["approved","changesRequested","commented"],"description":"The verdict; a plain comment when left out"},
  "body":{"type":"string","description":"What they say"},
  "path":{"type":"string","description":"For a comment, the file it is about"},
  "line":{"type":"integer","description":"And the line"}},"required":["number"]}`),
				Result:   j(`{"type":"object","properties":{"id":{"type":"string","description":"The review's or comment's id"}},"required":["id"]}`),
				Examples: []connectors.Example{{Args: j(`{"number":1,"verdict":"changesRequested","body":"The gate is too narrow."}`), Result: j(`{"id":"1"}`)}},
				Errors:   []string{connectors.CodeNotFound, connectors.CodeInvalid},
			},
			{
				ID: "log", Title: "Read the log", Description: "A repository's branches, the commits of one branch newest first, its pull requests and the faults still to happen.",
				Effect: connectors.EffectRead,
				Args: j(`{"type":"object","properties":{
  "branch":{"type":"string","description":"The branch whose commits to list; the default branch when left out"},
  "limit":{"type":"integer","minimum":1,"description":"The most commits; 50 when left out"}}}`),
				Result: j(`{"type":"object","properties":{
  "defaultBranch":{"type":"string","description":"The default branch"},
  "branches":{"type":"array","description":"Every branch","items":{"type":"object","properties":{
    "name":{"type":"string","description":"Its name"},
    "sha":{"type":"string","description":"Its head"},
    "protected":{"type":"boolean","description":"True when commits are refused"}},"required":["name","sha"]}},
  "commits":{"type":"array","description":"The branch's commits, newest first","items":{"type":"object","properties":{
    "sha":{"type":"string","description":"The commit"},
    "parents":{"type":"array","items":{"type":"string"},"description":"Its parents"},
    "message":{"type":"string","description":"Its message"},
    "author":{"type":"string","description":"Who it is by"},
    "time":{"type":"string","description":"When, RFC 3339"},
    "paths":{"type":"array","items":{"type":"string"},"description":"The paths it changed"}},"required":["sha","message"]}},
  "pullRequests":{"type":"array","description":"Every pull request, newest first","items":{"type":"object","properties":{
    "number":{"type":"integer","description":"Its number"},
    "state":{"type":"string","description":"open, closed or merged"},
    "title":{"type":"string","description":"Its title"},
    "head":{"type":"string","description":"From"},
    "base":{"type":"string","description":"Into"},
    "headSha":{"type":"string","description":"Its last commit"},
    "draft":{"type":"boolean","description":"True while it is a draft"},
    "mergeable":{"type":"string","description":"yes, conflict or blocked, while open"},
    "checks":{"type":"string","description":"What its checks come to"},
    "review":{"type":"string","description":"What its reviews come to"}},"required":["number","state"]}},
  "faults":{"type":"array","description":"Faults still to happen","items":{"type":"object","properties":{
    "operation":{"type":"string","description":"The operation"},
    "times":{"type":"integer","description":"Calls left to fail"},
    "kind":{"type":"string","description":"The error code"}},"required":["operation"]}}},"required":["defaultBranch","branches","commits"]}`),
				Examples: []connectors.Example{{Args: j(`{"branch":"main","limit":1}`), Result: j(`{"defaultBranch":"main","branches":[{"name":"main","sha":"1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c"}],"commits":[{"sha":"1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c","parents":[],"message":"Initial commit","author":"Git test server","time":"2026-11-27T12:00:00Z","paths":["README.md"]}],"pullRequests":[],"faults":[]}`)}},
			},
		},
	}
	const open = `{"type":"object","properties":{`
	for i := range c.Operations {
		op := &c.Operations[i]
		rest := strings.TrimPrefix(string(op.Args), open)
		if !strings.HasPrefix(rest, "}") {
			rest = "," + rest
		}
		op.Args = j(open + repositoryArg + rest)
	}
	return c
}

const repositoryArg = `"repository":{"type":"string","description":"A repository made through git.hosting@1, owner/name; the connection's own when left out"}`

// Contribute registers the test server's type and control contract.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, TypeID, []connectors.Contract{ControlContract()}, []connectors.Type{Type()})
}

// Server holds every connection's repository in this process.
type Server struct {
	mu    sync.Mutex
	repos map[string]*repo
	now   func() time.Time
	files git.Files
}

// New makes an empty server; files, when not nil, is the tenant's file
// store (readFile's large files, commit's file changes).
func New(files git.Files) *Server {
	return &Server{repos: map[string]*repo{}, now: time.Now, files: files}
}

// Default is this process's server, without a file store until
// SetFiles.
var Default = New(nil)

// SetFiles gives the server the tenant's file store.
func (s *Server) SetFiles(files git.Files) {
	s.mu.Lock()
	s.files = files
	s.mu.Unlock()
}

// SetNow replaces the clock, for tests.
func (s *Server) SetNow(now func() time.Time) {
	s.mu.Lock()
	s.now = now
	s.mu.Unlock()
}

type commit struct {
	SHA     string
	Parents []string
	Tree    map[string]string // path → blob sha
	Message string
	Author  git.Author
	Time    time.Time
	made    int // the order commits were made in
}

type fault struct {
	times int
	kind  string
}

type event struct {
	seq     int
	name    string
	payload json.RawMessage
}

type pr struct {
	git.PullRequest
	reviews  []git.Review
	comments []git.Comment
}

type repo struct {
	gone      bool // deleted from outside (setRepository)
	def       string
	blobs     map[string][]byte
	lfs       map[string][]byte // what Git LFS keeps, by SHA-256 (forge 393j-2)
	lfsFull   bool              // its storage is used up
	commits   map[string]*commit
	refs      map[string]string // branch → sha
	tags      map[string]string // tag → sha (forge 68p-1)
	protected map[string]bool
	faults    map[string]*fault
	prs       []*pr
	events    []event
	wake      chan struct{}
	pushes    int
	checks    map[string][]git.Check // commit → its checks (forge 393f)
	said      int                    // reviews and comments so far
	// about is what git.hosting@1 says of a repository made through it,
	// and key the call that made it (forge 393e)
	about *git.Repository
	key   string
}

func blobSHA(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

func (r *repo) put(data []byte) string {
	sha := blobSHA(data)
	if _, ok := r.blobs[sha]; !ok {
		r.blobs[sha] = append([]byte(nil), data...)
	}
	return sha
}

// make stores a commit made from its fields and gives its sha.
func (r *repo) make(c *commit) string {
	paths := make([]string, 0, len(c.Tree))
	for p := range c.Tree {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	h := sha1.New()
	fmt.Fprintf(h, "commit\x00")
	for _, p := range paths {
		fmt.Fprintf(h, "%s %s\n", c.Tree[p], p)
	}
	fmt.Fprintf(h, "parents %s\nauthor %s <%s> %d\n\n%s", strings.Join(c.Parents, " "), c.Author.Name, c.Author.Email, c.Time.UnixNano(), c.Message)
	c.SHA = hex.EncodeToString(h.Sum(nil))
	c.made = len(r.commits) + 1
	r.commits[c.SHA] = c
	return c.SHA
}

func newRepo() *repo {
	return &repo{def: "main", blobs: map[string][]byte{}, lfs: map[string][]byte{}, commits: map[string]*commit{}, refs: map[string]string{}, tags: map[string]string{},
		protected: map[string]bool{}, faults: map[string]*fault{}, checks: map[string][]git.Check{}, wake: make(chan struct{})}
}

// repo is a connection's own repository. A connection is the same one in
// every tenant it is in: one carried to another tenant finds its
// repositories there, as it does at a real host.
func (s *Server) repo(k string) *repo {
	r := s.repos[k]
	if r == nil {
		r = newRepo()
		s.repos[k] = r
	}
	return r
}

// seed gives a fresh repository its first commit; under s.mu.
func (s *Server) seed(r *repo) {
	if len(r.refs) > 0 {
		return
	}
	c := &commit{Tree: map[string]string{"README.md": r.put([]byte("# Test repository\n\nMade by the Git test server.\n"))},
		Message: "Initial commit", Author: git.Author{Name: "Git test server", Email: "gittest@example.invalid"}, Time: s.now().UTC()}
	r.refs[r.def] = r.make(c)
}

// emit logs an event and wakes the watches; under s.mu.
func (r *repo) emit(name string, payload any) {
	raw, _ := json.Marshal(payload)
	r.events = append(r.events, event{seq: len(r.events) + 1, name: name, payload: raw})
	close(r.wake)
	r.wake = make(chan struct{})
}

// move points a branch at a commit, raising pushed; under s.mu.
func (r *repo) move(branch, sha string) {
	before := r.refs[branch]
	r.refs[branch] = sha
	var base map[string]string
	if before != "" {
		base = r.commits[before].Tree
	}
	r.emit(git.EventPush, git.Pushed{Ref: "refs/heads/" + branch, Before: before, After: sha, Paths: git.Paths(git.Diff(base, r.commits[sha].Tree))})
	for _, p := range r.prs {
		if p.Head == branch && p.State == "open" {
			p.HeadSHA = sha
			p.UpdatedAt = r.commits[sha].Time.Format(time.RFC3339Nano)
			r.emit(git.EventPR, p.PullRequest)
		}
	}
}

// resolve finds the commit a ref names: a branch, refs/heads/<branch>, or
// a commit sha (or a unique prefix of at least 7).
func (r *repo) resolve(ref string) (*commit, error) {
	if ref == "" || ref == "HEAD" {
		ref = r.def
	}
	b := strings.TrimPrefix(ref, "refs/heads/")
	if sha, ok := r.refs[b]; ok {
		return r.commits[sha], nil
	}
	if sha, ok := r.tags[strings.TrimPrefix(ref, "refs/tags/")]; ok {
		return r.commits[sha], nil
	}
	if c, ok := r.commits[ref]; ok {
		return c, nil
	}
	if len(ref) >= 7 && !strings.HasPrefix(ref, "refs/") {
		var found *commit
		for sha, c := range r.commits {
			if strings.HasPrefix(sha, ref) {
				if found != nil {
					return nil, connectors.Errorf(connectors.CodeInvalid, "%s names more than one commit", ref)
				}
				found = c
			}
		}
		if found != nil {
			return found, nil
		}
	}
	return nil, connectors.Errorf(connectors.CodeNotFound, "there is no ref or commit %q", ref)
}

// Impl is the adapter implementation of the test server's type.
func (s *Server) Impl() adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		var st struct {
			DefaultBranch      string `json:"defaultBranch"`
			AllowDefaultBranch bool   `json:"allowDefaultBranch"`
		}
		_ = json.Unmarshal(conn.Settings, &st)
		s.mu.Lock()
		r := s.repo(conn.ID)
		if st.DefaultBranch != "" && len(r.refs) == 0 {
			if b, err := git.BranchName(st.DefaultBranch); err == nil {
				r.def = b
			}
		}
		s.seed(r)
		s.mu.Unlock()
		return &session{s: s, tenant: ctx.Tenant(), conn: conn.ID, allowDefault: st.AllowDefaultBranch}, nil
	}}
}

// Options are adapter options serving only the test server, for tests.
func (s *Server) Options(name string) adapter.Options {
	return adapter.Options{Name: name, Types: []connectors.Type{Type()}, Contracts: append(git.Contracts(), ControlContract()), Impls: []adapter.Impl{s.Impl()}}
}

type session struct {
	s      *Server
	tenant uint64
	conn   string
	// allowDefault is the connection's allowDefaultBranch, given by check
	allowDefault bool
}

func (x *session) Close() error { return nil }

// Watch reports pushed, pullRequestChanged, reviewed and checked in order, resuming after
// the cursor (the last event's number).
func (x *session) Watch(ctx adapter.Context, cursor json.RawMessage, emit func(adapter.Event) error) error {
	from := 0
	if len(cursor) > 0 {
		_ = json.Unmarshal(cursor, &from)
	}
	repoDef, _ := git.RepoContract().Event(git.EventPush)
	for {
		x.s.mu.Lock()
		r := x.s.repo(x.conn)
		x.s.seed(r)
		pending := append([]event(nil), r.events[min(from, len(r.events)):]...)
		wake := r.wake
		now := x.s.now()
		x.s.mu.Unlock()
		for _, e := range pending {
			contract, def := git.RepoRef, repoDef
			if e.name != git.EventPush {
				contract = git.ReviewRef
				def, _ = git.ReviewContract().Event(e.name)
			}
			c, _ := json.Marshal(e.seq)
			if err := emit(adapter.Event{Contract: contract, Name: e.name, ID: connectors.EventID(def, contract, e.payload), Payload: e.payload, At: now, Cursor: c}); err != nil {
				return err
			}
			from = e.seq
		}
		select {
		case <-ctx.Done():
			return nil
		case <-wake:
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (x *session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	if ctx.Contract == ControlRef {
		return x.control(ctx, op, args)
	}
	x.s.mu.Lock()
	r, err := x.in(ctx.Contract, args)
	if err != nil {
		x.s.mu.Unlock()
		return nil, err
	}
	if f := r.faults[op]; f != nil {
		f.times--
		kind := f.kind
		if f.times <= 0 {
			delete(r.faults, op)
		}
		x.s.mu.Unlock()
		return nil, connectors.Errorf(kind, "the test server failed %s as asked", op)
	}
	files := x.s.files
	x.s.mu.Unlock()
	if ctx.Contract == git.HostingRef {
		return x.hosting(ctx, op, args)
	}

	switch op {
	case "commit":
		// Read the file changes outside the lock: the file store is NATS
		var a git.CommitArgs
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		writes, err := git.Decode(ctx, files, &a)
		if err != nil {
			return nil, err
		}
		x.s.mu.Lock()
		defer x.s.mu.Unlock()
		res, err := x.commit(r, a, writes)
		if err != nil {
			return nil, err
		}
		_ = ctx.Accepted(mustJSON(res))
		return git.Result(res)
	case "readFile":
		var a git.ReadArgs
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		p, err := git.CleanPath(a.Path)
		if err != nil {
			return nil, err
		}
		x.s.mu.Lock()
		c, err := r.resolve(a.Ref)
		var data []byte
		var sha string
		if err == nil {
			sha = c.Tree[p]
			data = r.blobs[sha]
		}
		ptr, kept := git.ParsePointer(data)
		content, there := r.lfs[ptr.SHA256]
		x.s.mu.Unlock()
		if err != nil {
			return nil, err
		}
		if sha == "" {
			return nil, connectors.Errorf(connectors.CodeNotFound, "there is no file %s at %s", p, a.Ref)
		}
		if kept && a.Pointer {
			return git.Result(git.File{Path: p, SHA: sha, Size: ptr.Size, LFS: &ptr})
		}
		if kept {
			if !there {
				return nil, ptr.Missing(p)
			}
			data = content
		}
		f, err := git.FileResult(ctx, files, p, sha, data)
		if err != nil {
			return nil, err
		}
		if kept {
			f.LFS = &ptr
		}
		return git.Result(f)
	}

	x.s.mu.Lock()
	defer x.s.mu.Unlock()
	switch op {
	case "check":
		return git.Result(map[string]any{"ok": true, "defaultBranch": r.def, "canWrite": true, "allowDefaultBranch": x.allowDefault})
	case "listRefs":
		var a struct{ Prefix string }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		refs := []git.Ref{}
		for b, sha := range r.refs {
			if name := "refs/heads/" + b; strings.HasPrefix(name, a.Prefix) {
				refs = append(refs, git.Ref{Name: name, SHA: sha})
			}
		}
		for t, sha := range r.tags {
			if name := "refs/tags/" + t; strings.HasPrefix(name, a.Prefix) {
				refs = append(refs, git.Ref{Name: name, SHA: sha})
			}
		}
		sort.Slice(refs, func(i, j int) bool { return refs[i].Name < refs[j].Name })
		return git.Result(map[string]any{"refs": refs, "defaultBranch": r.def})
	case "readTree":
		var a struct {
			Ref, Path, Cursor string
			Recursive         bool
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
		files := make(map[string]git.Entry, len(c.Tree))
		for p, sha := range c.Tree {
			files[p] = git.Entry{Path: p, Kind: "file", Size: int64(len(r.blobs[sha])), SHA: sha}
		}
		page, next, err := git.List(files, dir, a.Recursive, a.Cursor, a.Limit)
		if err != nil {
			return nil, err
		}
		return git.Result(git.Tree{SHA: c.SHA, Entries: page, Next: next})
	case "compare":
		var a struct{ Base, Head string }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		b, err := r.resolve(a.Base)
		if err != nil {
			return nil, err
		}
		h, err := r.resolve(a.Head)
		if err != nil {
			return nil, err
		}
		return git.Result(git.Comparison{Base: b.SHA, Head: h.SHA, Changes: git.Diff(b.Tree, h.Tree)})
	case "openPullRequest":
		var a struct {
			Head, Base, Title, Body, Key string
			Draft                        bool
		}
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if a.Base == "" {
			a.Base = r.def
		}
		if strings.TrimSpace(a.Title) == "" {
			return nil, connectors.Errorf(connectors.CodeInvalid, "a pull request needs a title")
		}
		for _, p := range r.prs {
			if p.Head == a.Head && p.Base == a.Base && p.State == "open" {
				return git.Result(p.PullRequest)
			}
		}
		head, okH := r.refs[a.Head]
		if !okH {
			return nil, connectors.Errorf(connectors.CodeNotFound, "there is no branch %s", a.Head)
		}
		if _, ok := r.refs[a.Base]; !ok {
			return nil, connectors.Errorf(connectors.CodeNotFound, "there is no branch %s", a.Base)
		}
		if a.Head == a.Base {
			return nil, connectors.Errorf(connectors.CodeInvalid, "a pull request needs two branches")
		}
		n := len(r.prs) + 1
		p := &pr{PullRequest: git.PullRequest{Number: n, URL: fmt.Sprintf("gittest://%s/pull/%d", x.conn, n), State: "open", Draft: a.Draft, Title: a.Title, Body: a.Body,
			Head: a.Head, Base: a.Base, HeadSHA: head, Author: Tester, UpdatedAt: x.s.now().UTC().Format(time.RFC3339Nano)}}
		r.prs = append(r.prs, p)
		r.emit(git.EventPR, p.PullRequest)
		res := mustJSON(p.PullRequest)
		_ = ctx.Accepted(res)
		return res, nil
	case "getPullRequest":
		var a struct{ Number int }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if a.Number < 1 || a.Number > len(r.prs) {
			return nil, connectors.Errorf(connectors.CodeNotFound, "there is no pull request %d", a.Number)
		}
		return git.Result(r.aboutPull(r.prs[a.Number-1]))
	case "listPullRequests":
		var a struct{ State, Head, Base string }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if a.State == "" {
			a.State = "open"
		}
		out := []git.PullRequest{}
		for i := len(r.prs) - 1; i >= 0; i-- {
			p := r.prs[i]
			if (a.State == "all" || p.State == a.State) && (a.Head == "" || p.Head == a.Head) && (a.Base == "" || p.Base == a.Base) {
				out = append(out, p.PullRequest)
			}
		}
		return git.Result(map[string]any{"pullRequests": out})
	}
	return x.merging(ctx, r, op, args)
}

func mustJSON(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}

// keep stores the writes meant for Git LFS and leaves their pointers;
// under s.mu.
func (r *repo) keep(writes []git.Write) error {
	for i, w := range writes {
		if !w.LFS {
			continue
		}
		p := git.PointerTo(w.Data)
		if r.lfs[p.SHA256] == nil {
			if r.lfsFull {
				return connectors.Errorf(connectors.CodeInvalid, "Git LFS refused %s: the storage of this repository's owner is used up", w.Path).NotRetryable()
			}
			r.lfs[p.SHA256] = w.Data
		}
		writes[i].Data = p.Bytes()
	}
	return nil
}

// commit makes one commit on a branch; under s.mu.
func (x *session) commit(r *repo, a git.CommitArgs, writes []git.Write) (git.CommitResult, error) {
	if r.protected[a.Branch] {
		return git.CommitResult{}, connectors.Errorf(connectors.CodeInvalid, "branch %s is protected", a.Branch)
	}
	head, exists := r.refs[a.Branch]
	// A key already on the branch: this is a retry
	if a.Key != "" && exists {
		sha := head
		for i := 0; i < git.KeyDepth && sha != ""; i++ {
			c := r.commits[sha]
			if git.HasKey(c.Message, a.Key) {
				return git.CommitResult{SHA: c.SHA, Branch: a.Branch, Before: first(c.Parents)}, nil
			}
			sha = first(c.Parents)
		}
	}
	if a.ExpectHead != "" && a.ExpectHead != head {
		return git.CommitResult{}, connectors.Errorf(connectors.CodeConflict, "branch %s is at %s, not %s", a.Branch, short(head), short(a.ExpectHead))
	}
	var parent *commit
	if exists {
		parent = r.commits[head]
	} else {
		base, err := r.resolve(a.Base)
		if err != nil {
			return git.CommitResult{}, err
		}
		parent = base
	}
	if err := r.keep(writes); err != nil {
		return git.CommitResult{}, err
	}
	tree := make(map[string]string, len(parent.Tree))
	for p, sha := range parent.Tree {
		tree[p] = sha
	}
	for _, w := range writes {
		if w.Deleted {
			delete(tree, w.Path)
			continue
		}
		for p := range tree { // a file cannot also be a folder
			if strings.HasPrefix(p, w.Path+"/") || strings.HasPrefix(w.Path, p+"/") {
				return git.CommitResult{}, connectors.Errorf(connectors.CodeInvalid, "%s and %s cannot both exist", w.Path, p)
			}
		}
		tree[w.Path] = r.put(w.Data)
	}
	if exists && a.Merging() == "" && len(git.Diff(parent.Tree, tree)) == 0 {
		return git.CommitResult{SHA: head, Branch: a.Branch, Before: head, Unchanged: true}, nil
	}
	au := git.Author{Name: "Axiom", Email: "axiom@example.invalid"}
	if a.Author != nil && a.Author.Name != "" {
		au = *a.Author
	}
	c := &commit{Parents: []string{parent.SHA}, Tree: tree, Message: git.WithKey(a.Message, a.Key), Author: au, Time: x.s.now().UTC()}
	if m := a.Merging(); m != "" {
		if r.commits[m] == nil {
			return git.CommitResult{}, connectors.Errorf(connectors.CodeNotFound, "there is no commit %s to merge", short(m))
		}
		c.Parents = append(c.Parents, m)
	}
	sha := r.make(c)
	r.move(a.Branch, sha)
	return git.CommitResult{SHA: sha, Branch: a.Branch, Before: head, Created: !exists}, nil
}

func first(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

func short(sha string) string {
	if sha == "" {
		return "nothing (no such branch)"
	}
	return sha[:min(len(sha), 7)]
}

// pushed is a change somebody outside pushes.
type pushed struct {
	Path, Content, Encoding string
	Delete, LFS, Unsent     bool
}

func (c pushed) data() ([]byte, error) {
	if c.Encoding != "base64" {
		return []byte(c.Content), nil
	}
	data, err := base64.StdEncoding.DecodeString(c.Content)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "%s is not base64", c.Path)
	}
	return data, nil
}

func (x *session) control(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()
	r, err := x.in(ctx.Contract, args)
	if err != nil {
		return nil, err
	}
	switch op {
	case "push":
		var a struct {
			Branch, Message string
			Changes         []pushed
		}
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if a.Branch == "" {
			a.Branch = r.def
		}
		b, err := git.BranchName(a.Branch)
		if err != nil {
			return nil, err
		}
		r.pushes++
		if len(a.Changes) == 0 {
			a.Changes = append(a.Changes, pushed{Path: fmt.Sprintf("pushes/%d.md", r.pushes), Content: fmt.Sprintf("# Push %d\n", r.pushes)})
		}
		if a.Message == "" {
			a.Message = fmt.Sprintf("Outside push %d", r.pushes)
		}
		head := r.refs[b]
		parent := r.commits[head]
		if parent == nil {
			parent = r.commits[r.refs[r.def]]
		}
		tree := map[string]string{}
		for p, sha := range parent.Tree {
			tree[p] = sha
		}
		for _, c := range a.Changes {
			p, err := git.CleanPath(c.Path)
			if err != nil {
				return nil, err
			}
			if c.Delete {
				delete(tree, p)
			} else {
				data, err := c.data()
				if err != nil {
					return nil, err
				}
				if c.LFS {
					ptr := git.PointerTo(data)
					if !c.Unsent {
						r.lfs[ptr.SHA256] = data
					}
					data = ptr.Bytes()
				}
				tree[p] = r.put(data)
			}
		}
		c := &commit{Parents: []string{parent.SHA}, Tree: tree, Message: a.Message, Author: git.Author{Name: "Someone outside", Email: "outside@example.invalid"}, Time: x.s.now().UTC()}
		sha := r.make(c)
		r.move(b, sha)
		return git.Result(map[string]any{"sha": sha, "branch": b})
	case "tag":
		var a struct{ Name, Ref string }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		name, err := git.BranchName(a.Name)
		if err != nil {
			return nil, err
		}
		c, err := r.resolve(a.Ref)
		if err != nil {
			return nil, err
		}
		before := r.tags[name]
		r.tags[name] = c.SHA
		r.emit(git.EventPush, git.Pushed{Ref: "refs/tags/" + name, Before: before, After: c.SHA})
		return git.Result(map[string]any{"sha": c.SHA, "ref": "refs/tags/" + name})
	case "fail":
		var a struct {
			Operation, Kind string
			Times           int
		}
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		_, inRepo := git.RepoContract().Operation(a.Operation)
		_, inReview := git.ReviewContract().Operation(a.Operation)
		_, inHosting := git.HostingContract().Operation(a.Operation)
		if !inRepo && !inReview && !inHosting {
			return nil, connectors.Errorf(connectors.CodeInvalid, "git.repo, git.review and git.hosting have no operation %q", a.Operation)
		}
		if a.Kind == "" {
			a.Kind = connectors.CodeUnavailable
		}
		r.faults[a.Operation] = &fault{times: max(a.Times, 1), kind: a.Kind}
	case "protect":
		var a struct {
			Branch    string
			Protected *bool
		}
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if a.Protected == nil || *a.Protected {
			r.protected[a.Branch] = true
		} else {
			delete(r.protected, a.Branch)
		}
	case "reset":
		var a struct{ Branch, To string }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if a.To == "" {
			delete(r.refs, a.Branch)
			break
		}
		c, err := r.resolve(a.To)
		if err != nil {
			return nil, err
		}
		r.move(a.Branch, c.SHA)
	case "setRepository":
		var a struct {
			Private, Gone, LFSFull *bool
			Size                   *int64
		}
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if r.about == nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "name a repository made through git.hosting, owner/name")
		}
		if a.Private != nil {
			r.about.Private = *a.Private
		}
		if a.Gone != nil {
			r.gone = *a.Gone
		}
		if a.LFSFull != nil {
			r.lfsFull = *a.LFSFull
		}
		if a.Size != nil {
			r.about.Size = *a.Size
		}
	case "merge":
		var a struct{ Number int }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		p, err := r.pull(a.Number)
		if err != nil {
			return nil, err
		}
		if p.State != "open" {
			return nil, connectors.Errorf(connectors.CodeConflict, "pull request %d is %s", a.Number, p.State)
		}
		// A reviewer outside takes a draft and a protected base in stride
		draft, guarded := p.Draft, r.protected[p.Base]
		p.Draft = false
		delete(r.protected, p.Base)
		m, err := x.s.merge(r, p, git.MergeArgs{ExpectHead: p.HeadSHA, Method: git.MethodMerge}, git.Author{Name: Outsider, Email: "reviewer@example.invalid"})
		if guarded {
			r.protected[p.Base] = true
		}
		if err != nil {
			p.Draft = draft
			return nil, err
		}
		return git.Result(map[string]any{"sha": m.SHA})
	case "conflict":
		return x.conflict(r)
	case "check":
		var a struct {
			Number           int
			Ref, Name, State string
		}
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		sha := ""
		if a.Number > 0 {
			p, err := r.pull(a.Number)
			if err != nil {
				return nil, err
			}
			sha = p.HeadSHA
		} else {
			c, err := r.resolve(a.Ref)
			if err != nil {
				return nil, err
			}
			sha = c.SHA
		}
		if a.Name == "" {
			a.Name = "build"
		}
		if a.State == "" {
			a.State = git.CheckFailed
		}
		x.s.check(r, sha, git.Check{Name: a.Name, State: a.State})
		return git.Result(map[string]any{"sha": sha})
	case "review":
		var a struct {
			Number              int
			Verdict, Body, Path string
			Line                int
		}
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		p, err := r.pull(a.Number)
		if err != nil {
			return nil, err
		}
		if a.Verdict == "" { // a comment
			c, err := x.s.addComment(r, p, Outsider, git.CommentArgs{Body: a.Body, Path: a.Path, Line: a.Line})
			if err != nil {
				return nil, err
			}
			return git.Result(map[string]any{"id": c.ID})
		}
		return git.Result(map[string]any{"id": x.s.addReview(r, p, Outsider, a.Verdict, a.Body).ID})
	case "log":
		var a struct {
			Branch string
			Limit  int
		}
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		if a.Branch == "" {
			a.Branch = r.def
		}
		if a.Limit <= 0 {
			a.Limit = 50
		}
		branches := []map[string]any{}
		names := make([]string, 0, len(r.refs))
		for b := range r.refs {
			names = append(names, b)
		}
		sort.Strings(names)
		for _, b := range names {
			branches = append(branches, map[string]any{"name": b, "sha": r.refs[b], "protected": r.protected[b]})
		}
		commits := []map[string]any{}
		for sha := r.refs[a.Branch]; sha != "" && len(commits) < a.Limit; {
			c := r.commits[sha]
			var parent map[string]string
			if len(c.Parents) > 0 {
				parent = r.commits[c.Parents[0]].Tree
			}
			commits = append(commits, map[string]any{"sha": c.SHA, "parents": append([]string{}, c.Parents...), "message": c.Message,
				"author": c.Author.Name, "time": c.Time.Format(time.RFC3339), "paths": git.Paths(git.Diff(parent, c.Tree))})
			sha = first(c.Parents)
		}
		prs := []map[string]any{}
		for i := len(r.prs) - 1; i >= 0; i-- {
			p := r.prs[i]
			prs = append(prs, map[string]any{"number": p.Number, "state": p.State, "title": p.Title, "head": p.Head, "base": p.Base, "headSha": p.HeadSHA, "draft": p.Draft,
				"mergeable": r.aboutPull(p).Mergeable, "checks": git.ChecksOf(r.checks[p.HeadSHA]).State, "review": git.ReviewState(p.reviews)})
		}
		faults := []map[string]any{}
		ops := make([]string, 0, len(r.faults))
		for o := range r.faults {
			ops = append(ops, o)
		}
		sort.Strings(ops)
		for _, o := range ops {
			faults = append(faults, map[string]any{"operation": o, "times": r.faults[o].times, "kind": r.faults[o].kind})
		}
		return git.Result(map[string]any{"defaultBranch": r.def, "branches": branches, "commits": commits, "pullRequests": prs, "faults": faults})
	default:
		return nil, connectors.Errorf(connectors.CodeNotSupported, "no operation %q", op)
	}
	return json.RawMessage(`{"ok":true}`), nil
}
