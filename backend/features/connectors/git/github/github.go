// Package github is the git.github connector type (forge 24b): a GitHub
// repository through the REST v3 API. Reads use the refs, commits, trees
// and contents endpoints; a commit of many files is made without cloning
// through the Git Data API (blobs, a tree on the parent's, a commit, then
// the ref moved with force false, which is the expectHead check); pull
// requests are git.review@1. pushed and pullRequestChanged are polled at
// the connection's pollSeconds, and come at once, with reviews and
// checks, through a webhook of the repository where GitHub can reach
// Axiom (forge 393f, push.go). A connection signs in with GitHub, through
// the GitHub App of connectors.oauth (forge 393e), or uses a fine-grained
// personal access token (contents and pull requests, read and write, on
// chosen repositories). One with an owner and a repository reaches only
// that; one without reaches those GitHub lets it, each call naming its
// repository, and has git.hosting@1.
package github

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/connectors/hooks/verify"
	"github.com/SgtFlame/foundation/backend/features/connectors/oauth/providers"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/web"
)

// TypeID is the type's id.
const TypeID = "git.github"

// DefaultBase is GitHub's API root; GitHub Enterprise Server's is
// https://<host>/api/v3.
const DefaultBase = "https://api.github.com"

// SettingsSchema is a connection's settings, in Configuration's schema
// language; the token is a secret.
const SettingsSchema = `{"type":"object","properties":{
  "signIn":{"type":"enum","title":"Sign in with","options":[{"value":"token","label":"An access token"},{"value":"github","label":"GitHub"}],"description":"GitHub signs you in on GitHub's own page, for your account and the organizations that let Axiom in; an access token is one you made on GitHub and paste below"},
  "owner":{"type":"string","title":"Owner","description":"The repository's owner, a user or organization (SgtFlame), to keep the connection to one repository; leave it and the repository empty to reach every one GitHub allows"},
  "repo":{"type":"string","title":"Repository","description":"The repository's name (code-and-castles), with its owner"},
  "token":{"type":"secret","title":"Access token","description":"When you do not sign in: a fine-grained personal access token with Contents and Pull requests read and write; Checks and Commit statuses read shows how builds went, and Webhooks read and write lets GitHub tell Axiom of changes at once"},
  "baseUrl":{"type":"string","title":"API URL","description":"The API's root: https://api.github.com, or https://<host>/api/v3 for GitHub Enterprise Server, which takes an access token"},
  "pollSeconds":{"type":"integer","minimum":15,"title":"Poll every","description":"Seconds between looks for pushes and pull request changes; 60 when left out"},
  "allowDefaultBranch":{"type":"boolean","title":"Allow commits to the default branch","description":"Let the git tools and nodes commit straight to the default branch; otherwise they commit to another branch and open a pull request"}}}`

// SignInGitHub is the signIn setting of a connection signed in with GitHub.
const SignInGitHub = providers.GitHub

// Type is git.github.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{git.RepoRef, git.ReviewRef, git.HostingRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(SettingsSchema),
		Services: []string{"files"}, Receives: verify.GitHub,
		OAuth: &connectors.OAuth{Field: "signIn", Choices: []connectors.OAuthChoice{{Provider: providers.GitHub, Scopes: []string{providers.GitHubOffline}}}},
		Meta:  connectors.Meta{Title: "GitHub", Description: "GitHub repositories through GitHub's API, signed in with GitHub or with a fine-grained access token: one repository, or every one your accounts let Axiom reach. Reads branches, trees and files, commits many files at once without cloning, opens, reviews and merges pull requests, makes private repositories, and notices one repository's pushes, pull requests, reviews and checks, by a webhook where GitHub can reach Axiom and by polling otherwise.", Tags: []string{"git", "github", "code"}, Icon: "github"},
	}
}

// Contribute registers the type (its contracts are git's).
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, git.Source, nil, []connectors.Type{Type()})
}

// Settings are a connection's settings, resolved.
type Settings struct {
	Owner              string `json:"owner"`
	Repo               string `json:"repo"`
	Token              string `json:"token"`
	BaseURL            string `json:"baseUrl"`
	PollSeconds        int    `json:"pollSeconds"`
	AllowDefaultBranch bool   `json:"allowDefaultBranch"`
	SignIn             string `json:"signIn"`
	// AccessToken and AppPage are the sign-in's: the person's token, and
	// where an account lets the GitHub App reach more.
	AccessToken string `json:"accessToken"`
	AppPage     string `json:"appPage"`
	// HookSecret signs what the registered webhook sends (push.go).
	HookSecret string `json:"hookSecret"`
}

// signedIn reports whether the connection signs in with GitHub.
func (st Settings) signedIn() bool { return st.SignIn == SignInGitHub }

// Options configure the implementation.
type Options struct {
	HTTP  *http.Client // http.DefaultClient's transport, with a timeout, when nil
	Files git.Files
	// Poll overrides pollSeconds, for tests.
	Poll time.Duration
}

// Impl is git.github's adapter implementation.
func Impl(o Options) adapter.Impl {
	return adapter.Impl{Type: TypeID, Receive: receiver{}, Register: registrar{o}, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		var st Settings
		if len(conn.Settings) > 0 {
			if err := json.Unmarshal(conn.Settings, &st); err != nil {
				return nil, connectors.Errorf(connectors.CodeInvalid, "the connection's settings: %v", err)
			}
		}
		return New(st, o)
	}}
}

// Session is one connection's client.
type Session struct {
	st    Settings
	base  string
	hc    *http.Client
	files git.Files
	poll  time.Duration
	// many: the connection has no repository of its own, so each call
	// names one.
	many bool
}

// New makes a session from settings.
func New(st Settings, o Options) (*Session, error) {
	if (st.Owner == "") != (st.Repo == "") {
		return nil, connectors.Errorf(connectors.CodeInvalid, "a GitHub connection for one repository needs its owner and its name; leave both empty to reach several")
	}
	if st.signedIn() {
		if b := strings.TrimRight(st.BaseURL, "/"); b != "" && b != DefaultBase {
			return nil, connectors.Errorf(connectors.CodeInvalid, "signing in with GitHub works with github.com alone: use an access token for %s", b)
		}
		if st.AccessToken == "" {
			return nil, connectors.Errorf(connectors.CodeAuth, "the connection is not signed in with GitHub yet")
		}
		st.Token = st.AccessToken
	}
	base := strings.TrimRight(st.BaseURL, "/")
	if base == "" {
		base = DefaultBase
	}
	hc := o.HTTP
	switch {
	case hc != nil:
	case base != DefaultBase:
		hc = web.ConnectionClient(60 * time.Second)
	default:
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	poll := o.Poll
	if poll == 0 {
		poll = time.Duration(max(st.PollSeconds, 15)) * time.Second
		if st.PollSeconds == 0 {
			poll = time.Minute
		}
	}
	if st.HookSecret != "" {
		// A webhook tells of a change first, and the poll tells of it again:
		// soon enough that the bus still knows it for the same event
		poll = min(poll, hookedPoll)
	}
	return &Session{st: st, base: base, hc: hc, files: o.Files, poll: poll, many: st.Owner == ""}, nil
}

func (s *Session) Close() error { return nil }

// apiError is GitHub's error body.
type apiError struct {
	Message string `json:"message"`
	Errors  []struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"errors"`
}

// do sends one request to /repos/<owner>/<repo><path>.
func (s *Session) do(ctx context.Context, method, path string, query url.Values, body, out any) (http.Header, error) {
	return s.api(ctx, method, "/repos/"+url.PathEscape(s.st.Owner)+"/"+url.PathEscape(s.st.Repo)+path, query, body, out)
}

// api sends one request to path and decodes the JSON answer into out.
func (s *Session) api(ctx context.Context, method, path string, query url.Values, body, out any) (http.Header, error) {
	u := s.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	resp, raw, err := s.send(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return resp.Header, s.failure(resp, raw)
	}
	return resp.Header, decode(raw, out)
}

// decode reads a JSON answer, if there is one and somebody wants it.
func decode(raw []byte, out any) error {
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return connectors.Errorf(connectors.CodeUnavailable, "GitHub's answer is not JSON: %v", err)
		}
	}
	return nil
}

// send sends one request and gives the answer, whatever its status, with
// its body read.
func (s *Session) send(ctx context.Context, method, u string, body any) (*http.Response, []byte, error) {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, nil, connectors.Errorf(connectors.CodeInvalid, "the request: %v", err)
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, nil, connectors.Errorf(connectors.CodeInvalid, "the request: %v", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "axiom-git-connector")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.st.Token != "" {
		req.Header.Set("Authorization", "Bearer "+s.st.Token)
	}
	resp, err := s.hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, connectors.Errorf(connectors.CodeUnavailable, "cancelled")
		}
		if ce := web.RefusedError("GitHub", err); ce != nil {
			return nil, nil, ce
		}
		return nil, nil, &connectors.Error{Code: connectors.CodeUnavailable, Message: "GitHub did not answer", Retry: true}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2*git.MaxFileBytes))
	return resp, raw, nil
}

// failure maps a GitHub error to a connector error: a rate limit (429, or
// 403 with no requests left) is rateLimited with when to try again; 401
// and other 403s are auth; 404 notFound (GitHub answers 404 for a private
// repository the token cannot see); 409 conflict; 422 invalid, unless it
// says a fast-forward failed or a ref exists (conflict); 5xx unavailable.
// An auth error stops the whole connection until somebody mends it, so a
// connection that reaches several repositories gives a 403, which is about
// one of them, as invalid.
func (s *Session) failure(resp *http.Response, raw []byte) *connectors.Error {
	var e apiError
	_ = json.Unmarshal(raw, &e)
	msg := e.Message
	for _, d := range e.Errors {
		if d.Message != "" {
			msg += ": " + d.Message
		}
	}
	if msg == "" {
		msg = http.StatusText(resp.StatusCode)
	}
	low := strings.ToLower(msg)
	code := resp.StatusCode
	switch {
	case code == http.StatusTooManyRequests || code == http.StatusForbidden && (resp.Header.Get("X-RateLimit-Remaining") == "0" || strings.Contains(low, "rate limit")):
		ce := &connectors.Error{Code: connectors.CodeRateLimited, Message: "GitHub's rate limit: " + msg, Retry: true}
		if ra, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
			ce.RetryAfterMs = int64(ra) * 1000
		} else if reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			ce.RetryAfterMs = max(0, time.Until(time.Unix(reset, 0)).Milliseconds())
		}
		return ce
	case strings.Contains(low, "protected branch"):
		return connectors.Errorf(connectors.CodeInvalid, "GitHub refused: %s", msg)
	case code == http.StatusUnauthorized && s.st.signedIn():
		return connectors.Errorf(connectors.CodeAuth, "GitHub no longer accepts the sign-in: sign in again").NotRetryable()
	case code == http.StatusForbidden && s.many:
		return connectors.Errorf(connectors.CodeInvalid, "GitHub does not allow it: %s", msg).NotRetryable()
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return connectors.Errorf(connectors.CodeAuth, "GitHub refused the token: %s", msg)
	case code == http.StatusNotFound:
		return connectors.Errorf(connectors.CodeNotFound, "GitHub: %s", msg)
	case code == http.StatusConflict:
		return connectors.Errorf(connectors.CodeConflict, "GitHub: %s", msg)
	case code == http.StatusUnprocessableEntity && (strings.Contains(low, "fast forward") || strings.Contains(low, "already exists")):
		return connectors.Errorf(connectors.CodeConflict, "GitHub: %s", msg)
	case code >= 500:
		return &connectors.Error{Code: connectors.CodeUnavailable, Message: "GitHub: " + msg, Retry: true}
	}
	return connectors.Errorf(connectors.CodeInvalid, "GitHub: %s", msg)
}

func esc(ref string) string {
	parts := strings.Split(ref, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// repoInfo is GET /repos/{o}/{r}.
type repoInfo struct {
	ID            int64     `json:"id"`
	FullName      string    `json:"full_name"`
	Name          string    `json:"name"`
	Private       bool      `json:"private"`
	Description   string    `json:"description"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	DefaultBranch string    `json:"default_branch"`
	NodeID        string    `json:"node_id"`
	HTMLURL       string    `json:"html_url"`
	Size          int64     `json:"size"` // in KB
	Owner         struct {
		Login string `json:"login"`
	} `json:"owner"`
	Permissions struct {
		Push bool `json:"push"`
	} `json:"permissions"`
}

func (s *Session) repo(ctx context.Context) (repoInfo, error) {
	var r repoInfo
	_, err := s.do(ctx, http.MethodGet, "", nil, nil, &r)
	return r, err
}

// commitInfo is the part of GET /commits/{ref} used.
type commitInfo struct {
	SHA     string                 `json:"sha"`
	HTMLURL string                 `json:"html_url"`
	Parents []struct{ SHA string } `json:"parents"`
	Commit  struct {
		Message string `json:"message"`
		Author  struct {
			Name string `json:"name"`
			Date string `json:"date"`
		} `json:"author"`
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	} `json:"commit"`
}

// resolve finds the commit a ref names (a branch, full ref or sha).
func (s *Session) resolve(ctx context.Context, ref string) (commitInfo, error) {
	if ref == "" {
		r, err := s.repo(ctx)
		if err != nil {
			return commitInfo{}, err
		}
		ref = r.DefaultBranch
	}
	var c commitInfo
	_, err := s.do(ctx, http.MethodGet, "/commits/"+esc(strings.TrimPrefix(ref, "refs/heads/")), nil, nil, &c)
	if ce := connectors.AsError(err); ce != nil && (ce.Code == connectors.CodeInvalid || ce.Code == connectors.CodeNotFound) {
		return commitInfo{}, connectors.Errorf(connectors.CodeNotFound, "there is no ref or commit %q", ref)
	}
	return c, err
}

type treeEntry struct {
	Path string  `json:"path"`
	Mode string  `json:"mode"`
	Type string  `json:"type"`
	SHA  *string `json:"sha"`
	Size int64   `json:"size,omitempty"`
	// Content is set only when making a tree
	Content *string `json:"content,omitempty"`
}

// files reads a tree's every file (path → entry).
func (s *Session) treeFiles(ctx context.Context, tree string) (map[string]git.Entry, error) {
	var t struct {
		Tree      []treeEntry `json:"tree"`
		Truncated bool        `json:"truncated"`
	}
	if _, err := s.do(ctx, http.MethodGet, "/git/trees/"+url.PathEscape(tree), url.Values{"recursive": {"1"}}, nil, &t); err != nil {
		return nil, err
	}
	if t.Truncated {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the repository's tree is larger than GitHub lists at once")
	}
	out := make(map[string]git.Entry, len(t.Tree))
	for _, e := range t.Tree {
		if e.Type != "blob" || e.SHA == nil {
			continue
		}
		out[e.Path] = git.Entry{Path: e.Path, Kind: "file", Size: e.Size, SHA: *e.SHA}
	}
	return out, nil
}

func snapshot(files map[string]git.Entry) map[string]string {
	out := make(map[string]string, len(files))
	for p, e := range files {
		out[p] = e.SHA
	}
	return out
}

// in is the session for the repository a call names. A connection with a
// repository of its own reaches that one alone; one without needs each
// call to say which.
func (s *Session) in(repository string) (*Session, error) {
	if !s.many {
		if own := s.st.Owner + "/" + s.st.Repo; repository != "" && !strings.EqualFold(repository, own) {
			return nil, connectors.Errorf(connectors.CodeInvalid, "this connection is for %s alone, not %s", own, repository)
		}
		return s, nil
	}
	if repository == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "this connection reaches several repositories: say which one as repository, owner/name")
	}
	owner, name, err := git.SplitRepository(repository)
	if err != nil {
		return nil, err
	}
	one := *s
	one.st.Owner, one.st.Repo = owner, name
	return &one, nil
}

// Call runs one operation.
func (s *Session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	if ctx.Contract == git.HostingRef {
		return s.hosting(ctx, op, args)
	}
	repository := git.RepositoryOf(args)
	if s.many && repository == "" && op == "check" {
		u, err := s.user(ctx)
		if err != nil {
			return nil, err
		}
		return git.Result(map[string]any{"ok": true, "account": u.Login, "allowDefaultBranch": s.st.AllowDefaultBranch})
	}
	one, err := s.in(repository)
	if err != nil {
		return nil, err
	}
	res, err := one.call(ctx, op, args)
	if ce := connectors.AsError(err); ce != nil && ce.Code == connectors.CodeNotFound {
		// GitHub answers 404 for what it does not show too: say so when it
		// is the whole repository
		if _, rerr := one.repo(ctx); rerr != nil && connectors.AsError(rerr).Code == connectors.CodeNotFound {
			return nil, one.gone()
		}
	}
	return res, err
}

// gone is the error for a repository GitHub does not show.
func (s *Session) gone() *connectors.Error {
	msg := fmt.Sprintf("GitHub does not show %s/%s to this connection: it was deleted or renamed, or access to it was taken away", s.st.Owner, s.st.Repo)
	if s.st.AppPage != "" {
		msg += ". Its owner chooses what Axiom may reach at " + s.st.AppPage
	}
	return connectors.Errorf(connectors.CodeNotFound, "%s", msg).NotRetryable()
}

func (s *Session) call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	switch op {
	case "check":
		r, err := s.repo(ctx)
		if err != nil {
			return nil, err
		}
		return git.Result(map[string]any{"ok": true, "defaultBranch": r.DefaultBranch, "canWrite": r.Permissions.Push, "allowDefaultBranch": s.st.AllowDefaultBranch})
	case "listRefs":
		var a struct{ Prefix string }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		refs, err := s.refs(ctx, a.Prefix)
		if err != nil {
			return nil, err
		}
		r, err := s.repo(ctx)
		if err != nil {
			return nil, err
		}
		return git.Result(map[string]any{"refs": refs, "defaultBranch": r.DefaultBranch})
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
		c, err := s.resolve(ctx, a.Ref)
		if err != nil {
			return nil, err
		}
		files, err := s.treeFiles(ctx, c.Commit.Tree.SHA)
		if err != nil {
			return nil, err
		}
		page, next, err := git.List(files, dir, a.Recursive, a.Cursor, a.Limit)
		if err != nil {
			return nil, err
		}
		return git.Result(git.Tree{SHA: c.SHA, Entries: page, Next: next})
	case "readFile":
		var a git.ReadArgs
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		p, err := git.CleanPath(a.Path)
		if err != nil {
			return nil, err
		}
		a.Path = p
		sha, data, err := s.readFile(ctx, a.Ref, p)
		if err != nil {
			return nil, err
		}
		f, err := git.ReadResult(ctx, s.files, s.lfs(), a, sha, data)
		if err != nil {
			return nil, err
		}
		return git.Result(f)
	case "compare":
		var a struct{ Base, Head string }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		cmp, err := s.compare(ctx, a.Base, a.Head)
		if err != nil {
			return nil, err
		}
		return git.Result(cmp)
	case "commit":
		var a git.CommitArgs
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		writes, err := git.Decode(ctx, s.files, &a)
		if err != nil {
			return nil, err
		}
		res, err := s.commit(ctx, a, writes)
		if err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(res)
		_ = ctx.Accepted(raw)
		return raw, nil
	case "openPullRequest":
		return s.openPullRequest(ctx, args)
	case "getPullRequest":
		var a struct{ Number int }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		return s.getPullRequest(ctx, a.Number)
	case "listPullRequests":
		var a struct{ State, Head, Base string }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		prs, err := s.pulls(ctx, a.State, a.Head, a.Base, "created", 100)
		if err != nil {
			return nil, err
		}
		return git.Result(map[string]any{"pullRequests": prs})
	}
	return s.merging(ctx, op, args)
}

// refs lists refs starting with prefix (every ref when empty).
func (s *Session) refs(ctx context.Context, prefix string) ([]git.Ref, error) {
	var out []git.Ref
	// matching-refs takes a prefix without refs/; it matches refs starting
	// with it, so a prefix that is not a whole segment works too
	m := strings.TrimPrefix(prefix, "refs/")
	if prefix != "" && !strings.HasPrefix(prefix, "refs/") {
		return []git.Ref{}, nil
	}
	for page := 1; page <= 50; page++ {
		var got []struct {
			Ref    string `json:"ref"`
			Object struct {
				SHA  string `json:"sha"`
				Type string `json:"type"`
			} `json:"object"`
		}
		if _, err := s.do(ctx, http.MethodGet, "/git/matching-refs/"+esc(m), url.Values{"per_page": {"100"}, "page": {strconv.Itoa(page)}}, nil, &got); err != nil {
			return nil, err
		}
		for _, r := range got {
			if strings.HasPrefix(r.Ref, prefix) {
				out = append(out, git.Ref{Name: r.Ref, SHA: r.Object.SHA})
			}
		}
		if len(got) < 100 {
			break
		}
	}
	if out == nil {
		out = []git.Ref{}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// readFile reads a file's blob at a ref: from the contents endpoint, or
// the blob when it is over the inline size the contents endpoint gives.
func (s *Session) readFile(ctx context.Context, ref, p string) (string, []byte, error) {
	var raw json.RawMessage
	q := url.Values{}
	if ref != "" {
		q.Set("ref", ref)
	}
	if _, err := s.do(ctx, http.MethodGet, "/contents/"+esc(p), q, nil, &raw); err != nil {
		if ce := connectors.AsError(err); ce != nil && ce.Code == connectors.CodeNotFound {
			return "", nil, connectors.Errorf(connectors.CodeNotFound, "there is no file %s at %s", p, ref)
		}
		return "", nil, err
	}
	if len(raw) > 0 && raw[0] == '[' {
		return "", nil, connectors.Errorf(connectors.CodeInvalid, "%s is a folder, not a file", p)
	}
	var c struct {
		Type     string `json:"type"`
		SHA      string `json:"sha"`
		Size     int64  `json:"size"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
	}
	_ = json.Unmarshal(raw, &c)
	if c.Type != "" && c.Type != "file" {
		return "", nil, connectors.Errorf(connectors.CodeInvalid, "%s is a %s, not a file", p, c.Type)
	}
	if c.Encoding == "base64" && (c.Content != "" || c.Size == 0) {
		data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(c.Content, "\n", ""))
		if err != nil {
			return "", nil, connectors.Errorf(connectors.CodeUnavailable, "GitHub's content of %s is not base64", p)
		}
		return c.SHA, data, nil
	}
	if c.Size > git.MaxFileBytes {
		return "", nil, connectors.Errorf(connectors.CodeInvalid, "%s is over %d MB", p, git.MaxFileBytes>>20)
	}
	var b struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if _, err := s.do(ctx, http.MethodGet, "/git/blobs/"+url.PathEscape(c.SHA), nil, nil, &b); err != nil {
		return "", nil, err
	}
	data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(b.Content, "\n", ""))
	if err != nil {
		return "", nil, connectors.Errorf(connectors.CodeUnavailable, "GitHub's blob of %s is not base64", p)
	}
	return c.SHA, data, nil
}

// compare diffs two commits' trees (exactly base to head, not from their
// merge base as GitHub's compare does).
func (s *Session) compare(ctx context.Context, base, head string) (git.Comparison, error) {
	b, err := s.resolve(ctx, base)
	if err != nil {
		return git.Comparison{}, err
	}
	h, err := s.resolve(ctx, head)
	if err != nil {
		return git.Comparison{}, err
	}
	bf, err := s.treeFiles(ctx, b.Commit.Tree.SHA)
	if err != nil {
		return git.Comparison{}, err
	}
	hf := bf
	if h.Commit.Tree.SHA != b.Commit.Tree.SHA {
		if hf, err = s.treeFiles(ctx, h.Commit.Tree.SHA); err != nil {
			return git.Comparison{}, err
		}
	}
	return git.Comparison{Base: b.SHA, Head: h.SHA, Changes: git.Diff(snapshot(bf), snapshot(hf))}, nil
}

// head is a branch's commit, "" when it does not exist.
func (s *Session) head(ctx context.Context, branch string) (string, error) {
	var r struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	_, err := s.do(ctx, http.MethodGet, "/git/ref/heads/"+esc(branch), nil, nil, &r)
	if ce := connectors.AsError(err); ce != nil && ce.Code == connectors.CodeNotFound {
		return "", nil
	}
	return r.Object.SHA, err
}

// commit makes one commit with the Git Data API.
func (s *Session) commit(ctx adapter.Context, a git.CommitArgs, writes []git.Write) (git.CommitResult, error) {
	head, err := s.head(ctx, a.Branch)
	if err != nil {
		return git.CommitResult{}, err
	}
	// A key already on the branch: this is a retry
	if a.Key != "" && head != "" {
		var log []struct {
			SHA     string                 `json:"sha"`
			Parents []struct{ SHA string } `json:"parents"`
			Commit  struct {
				Message string `json:"message"`
			} `json:"commit"`
		}
		if _, err := s.do(ctx, http.MethodGet, "/commits", url.Values{"sha": {head}, "per_page": {strconv.Itoa(git.KeyDepth)}}, nil, &log); err != nil {
			return git.CommitResult{}, err
		}
		for _, c := range log {
			if git.HasKey(c.Commit.Message, a.Key) {
				before := ""
				if len(c.Parents) > 0 {
					before = c.Parents[0].SHA
				}
				return git.CommitResult{SHA: c.SHA, Branch: a.Branch, Before: before, URL: s.commitURL(c.SHA)}, nil
			}
		}
	}
	if a.ExpectHead != "" && a.ExpectHead != head {
		return git.CommitResult{}, connectors.Errorf(connectors.CodeConflict, "branch %s has moved since %s", a.Branch, a.ExpectHead[:min(7, len(a.ExpectHead))])
	}
	var parent commitInfo
	if head != "" {
		parent, err = s.resolve(ctx, head)
	} else {
		parent, err = s.resolve(ctx, a.Base)
	}
	if err != nil {
		return git.CommitResult{}, err
	}
	if err := s.lfs().Keep(ctx, writes); err != nil {
		return git.CommitResult{}, err
	}
	entries := make([]treeEntry, 0, len(writes))
	for _, w := range writes {
		e := treeEntry{Path: w.Path, Mode: "100644", Type: "blob"}
		switch {
		case w.Deleted:
			e.SHA = nil // a null sha deletes the path
		case isText(w.Data):
			content := string(w.Data)
			e.Content = &content
		default:
			var b struct {
				SHA string `json:"sha"`
			}
			if _, err := s.do(ctx, http.MethodPost, "/git/blobs", nil, map[string]string{"content": base64.StdEncoding.EncodeToString(w.Data), "encoding": "base64"}, &b); err != nil {
				return git.CommitResult{}, err
			}
			e.SHA = &b.SHA
		}
		entries = append(entries, e)
	}
	var tree struct {
		SHA string `json:"sha"`
	}
	if _, err := s.do(ctx, http.MethodPost, "/git/trees", nil, map[string]any{"base_tree": parent.Commit.Tree.SHA, "tree": entries}, &tree); err != nil {
		return git.CommitResult{}, err
	}
	parents := []string{parent.SHA}
	if m := a.Merging(); m != "" {
		c, err := s.resolve(ctx, m)
		if err != nil {
			return git.CommitResult{}, err
		}
		parents = append(parents, c.SHA)
	}
	if head != "" && len(parents) == 1 && tree.SHA == parent.Commit.Tree.SHA {
		return git.CommitResult{SHA: head, Branch: a.Branch, Before: head, Unchanged: true, URL: s.commitURL(head)}, nil
	}
	body := map[string]any{"message": git.WithKey(a.Message, a.Key), "tree": tree.SHA, "parents": parents}
	if a.Author != nil && a.Author.Name != "" && a.Author.Email != "" {
		body["author"] = map[string]string{"name": a.Author.Name, "email": a.Author.Email}
	}
	var made struct {
		SHA string `json:"sha"`
	}
	if _, err := s.do(ctx, http.MethodPost, "/git/commits", nil, body, &made); err != nil {
		return git.CommitResult{}, err
	}
	if head != "" {
		// force false: refused unless the branch is still at the parent,
		// which is the expectHead check against a racing push
		_, err = s.do(ctx, http.MethodPatch, "/git/refs/heads/"+esc(a.Branch), nil, map[string]any{"sha": made.SHA, "force": false}, nil)
	} else {
		_, err = s.do(ctx, http.MethodPost, "/git/refs", nil, map[string]any{"ref": "refs/heads/" + a.Branch, "sha": made.SHA}, nil)
	}
	if err != nil {
		if ce := connectors.AsError(err); ce != nil && ce.Code == connectors.CodeConflict {
			return git.CommitResult{}, connectors.Errorf(connectors.CodeConflict, "branch %s moved while committing: read it again", a.Branch)
		}
		return git.CommitResult{}, err
	}
	return git.CommitResult{SHA: made.SHA, Branch: a.Branch, Before: head, Created: head == "", URL: s.commitURL(made.SHA)}, nil
}

// lfs is the repository's Git LFS server.
func (s *Session) lfs() *git.LFS {
	host := "https://github.com"
	if s.base != DefaultBase {
		host = strings.TrimSuffix(s.base, "/api/v3")
	}
	return git.NewLFS(host+"/"+url.PathEscape(s.st.Owner)+"/"+url.PathEscape(s.st.Repo), "x-access-token", s.st.Token, s.hc)
}

func (s *Session) commitURL(sha string) string {
	if s.base != DefaultBase {
		return ""
	}
	return fmt.Sprintf("https://github.com/%s/%s/commit/%s", s.st.Owner, s.st.Repo, sha)
}

// isText reports whether content can go in a tree as UTF-8 text.
func isText(data []byte) bool {
	return utf8.Valid(data) && !bytes.ContainsRune(data, 0)
}

// pull is GitHub's pull request.
type pull struct {
	Number   int    `json:"number"`
	HTMLURL  string `json:"html_url"`
	State    string `json:"state"`
	Draft    bool   `json:"draft"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	MergedAt string `json:"merged_at"`
	Updated  string `json:"updated_at"`
	NodeID   string `json:"node_id"`
	MergeSHA string `json:"merge_commit_sha"`
	User     struct {
		Login string `json:"login"`
	} `json:"user"`
	// Only one pull request read alone says whether it can merge; null
	// while GitHub is working it out
	Mergeable      *bool  `json:"mergeable"`
	MergeableState string `json:"mergeable_state"`
	Head           struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

func (p pull) toPR() git.PullRequest {
	state := p.State
	if state == "closed" && p.MergedAt != "" {
		state = "merged"
	}
	pr := git.PullRequest{Number: p.Number, URL: p.HTMLURL, State: state, Draft: p.Draft, Title: p.Title, Body: p.Body,
		Head: p.Head.Ref, Base: p.Base.Ref, HeadSHA: p.Head.SHA, UpdatedAt: p.Updated, Author: p.User.Login}
	if state == "merged" {
		// before it is merged, GitHub names a test merge there
		pr.MergeSHA = p.MergeSHA
	}
	return pr
}

// pulls lists pull requests, newest by sort first.
func (s *Session) pulls(ctx context.Context, state, head, base, sortBy string, limit int) ([]git.PullRequest, error) {
	q := url.Values{"sort": {sortBy}, "direction": {"desc"}, "per_page": {strconv.Itoa(min(limit, 100))}}
	switch state {
	case "", "open":
		q.Set("state", "open")
	case "closed", "merged":
		q.Set("state", "closed")
	case "all":
		q.Set("state", "all")
	default:
		return nil, connectors.Errorf(connectors.CodeInvalid, "state is open, closed, merged or all, not %q", state)
	}
	if head != "" {
		q.Set("head", s.st.Owner+":"+head)
	}
	if base != "" {
		q.Set("base", base)
	}
	var got []pull
	if _, err := s.do(ctx, http.MethodGet, "/pulls", q, nil, &got); err != nil {
		return nil, err
	}
	out := []git.PullRequest{}
	for _, p := range got {
		pr := p.toPR()
		if state == "closed" && pr.State == "merged" || state == "merged" && pr.State != "merged" {
			continue
		}
		out = append(out, pr)
	}
	return out, nil
}

func (s *Session) openPullRequest(ctx adapter.Context, args json.RawMessage) (json.RawMessage, error) {
	var a struct {
		Head, Base, Title, Body, Key string
		Draft                        bool
	}
	if err := git.Unmarshal(args, &a); err != nil {
		return nil, err
	}
	if strings.TrimSpace(a.Title) == "" || a.Head == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "a pull request needs a head branch and a title")
	}
	if a.Base == "" {
		r, err := s.repo(ctx)
		if err != nil {
			return nil, err
		}
		a.Base = r.DefaultBranch
	}
	// One already open from head into base is the one asked for
	open, err := s.pulls(ctx, "open", a.Head, a.Base, "created", 10)
	if err != nil {
		return nil, err
	}
	if len(open) > 0 {
		return git.Result(open[0])
	}
	var p pull
	if _, err := s.do(ctx, http.MethodPost, "/pulls", nil, map[string]any{"title": a.Title, "head": a.Head, "base": a.Base, "body": a.Body, "draft": a.Draft}, &p); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(p.toPR())
	_ = ctx.Accepted(raw)
	return raw, nil
}

// cursor is where Watch resumes: each branch's head, and the newest pull
// request change seen.
type cursor struct {
	Heads  map[string]string `json:"heads"`
	PRSeen string            `json:"prSeen,omitempty"`
}

// Watch polls the branch heads and the pull requests: a moved, new or
// deleted-then-recreated branch is pushed, with the paths its move
// changed; a pull request updated since the last look is
// pullRequestChanged. The first look (no cursor) only notes where things
// are.
func (s *Session) Watch(ctx adapter.Context, raw json.RawMessage, emit func(adapter.Event) error) error {
	if s.many { // nothing says which repositories to look at
		<-ctx.Done()
		return nil
	}
	var cur cursor
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cur)
	}
	pushDef, _ := git.RepoContract().Event(git.EventPush)
	prDef, _ := git.ReviewContract().Event(git.EventPR)
	first := cur.Heads == nil
	for {
		next, events, err := s.look(ctx, cur, first)
		if err == nil {
			for i, e := range events {
				def, contract := pushDef, git.RepoRef
				if e.Name == git.EventPR {
					def, contract = prDef, git.ReviewRef
				}
				e.Contract = contract
				e.ID = connectors.EventID(def, contract, e.Payload)
				e.At = time.Now()
				if i == len(events)-1 {
					e.Cursor, _ = json.Marshal(next)
				}
				if err := emit(e); err != nil {
					return err
				}
			}
			cur, first = next, false
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(s.poll):
		}
	}
}

// look reads where the branches and pull requests are now and what
// changed since cur.
func (s *Session) look(ctx context.Context, cur cursor, first bool) (cursor, []adapter.Event, error) {
	refs, err := s.refs(ctx, "refs/heads/")
	if err != nil {
		return cur, nil, err
	}
	next := cursor{Heads: map[string]string{}, PRSeen: cur.PRSeen}
	var events []adapter.Event
	for _, r := range refs {
		next.Heads[r.Name] = r.SHA
		before := cur.Heads[r.Name]
		if first || before == r.SHA {
			continue
		}
		p := git.Pushed{Repository: s.name(), Ref: r.Name, Before: before, After: r.SHA, Paths: []string{}}
		base := before
		if base == "" {
			base = r.SHA // a new branch: its paths are those of its last commit
			if c, err := s.resolve(ctx, r.SHA); err == nil && len(c.Parents) > 0 {
				base = c.Parents[0].SHA
			}
		}
		if base != r.SHA {
			if cmp, err := s.compare(ctx, base, r.SHA); err == nil {
				p.Paths = git.Paths(cmp.Changes)
			}
		}
		payload, _ := json.Marshal(p)
		events = append(events, adapter.Event{Name: git.EventPush, Payload: payload})
	}
	prs, err := s.pulls(ctx, "all", "", "", "updated", 30)
	if err != nil {
		return cur, nil, err
	}
	newest := cur.PRSeen
	for i := len(prs) - 1; i >= 0; i-- { // oldest first
		pr := prs[i]
		if pr.UpdatedAt > newest {
			newest = pr.UpdatedAt
		}
		if first || pr.UpdatedAt <= cur.PRSeen {
			continue
		}
		pr.Repository = s.name()
		payload, _ := json.Marshal(pr)
		events = append(events, adapter.Event{Name: git.EventPR, Payload: payload})
	}
	next.PRSeen = newest
	// The first look notes where things are without an event; a cursor is
	// stored with an event, so a restart before any looks afresh
	return next, events, nil
}
