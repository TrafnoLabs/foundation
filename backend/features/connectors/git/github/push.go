package github

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/connectors/hooks/verify"
)

// Webhooks (forge 393f): where GitHub can reach Axiom, a connection to one
// repository makes a webhook there for the events somebody listens to, and
// what it sends becomes the same events polling gives, with the same ids.
// Polling goes on beside it: GitHub does not send again what it could not
// deliver.

// hookedPoll is the longest a connection with a webhook waits between
// looks: under the time the bus knows an event it has had
// (connectors.EventDuplicates), so what both tell of arrives once.
const hookedPoll = 100 * time.Second

// githubEvents are the webhook events behind each of ours.
var githubEvents = map[string][]string{
	git.EventPush:     {"push"},
	git.EventPR:       {"pull_request"},
	git.EventReviewed: {"pull_request_review", "issue_comment", "pull_request_review_comment"},
	git.EventChecked:  {"check_run", "status"},
}

type receiver struct{}

// Receive verifies what GitHub sent with the webhook's secret and turns
// it into events; one nobody can use here (a ping) gives none, which is
// answered 200.
func (receiver) Receive(ctx adapter.Context, conn adapter.Connection, cb adapter.Callback) ([]adapter.Event, error) {
	var st Settings
	if len(conn.Settings) > 0 {
		if err := json.Unmarshal(conn.Settings, &st); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the connection's settings: %v", err)
		}
	}
	now := cb.ReceivedAt
	if now.IsZero() {
		now = time.Now()
	}
	if err := verify.Verify(verify.GitHub, st.HookSecret, cb.Header, cb.Body, now); err != nil {
		return nil, connectors.Errorf(connectors.CodeAuth, "the webhook's signature does not match: %v", err)
	}
	name, payload, err := eventOf(cb.Header.Get("X-GitHub-Event"), cb.Body)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the body is not a GitHub event: %v", err)
	}
	if payload == nil {
		return nil, nil
	}
	contract, def := git.ReviewContract(), connectors.EventDef{}
	ref := git.ReviewRef
	if name == git.EventPush {
		contract, ref = git.RepoContract(), git.RepoRef
	}
	def, _ = contract.Event(name)
	raw, _ := json.Marshal(payload)
	return []adapter.Event{{Contract: ref, Name: name, ID: connectors.EventID(def, ref, raw), Payload: raw, At: now}}, nil
}

// hookBody is what GitHub sends, the parts of every event used.
type hookBody struct {
	Action     string   `json:"action"`
	Repository repoInfo `json:"repository"`
	// push
	Ref     string `json:"ref"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Deleted bool   `json:"deleted"`
	Commits []struct {
		Added, Removed, Modified []string
	} `json:"commits"`
	// pull_request and the reviews and comments on one
	PullRequest *pull       `json:"pull_request"`
	Review      *reviewInfo `json:"review"`
	Issue       *struct {
		Number      int             `json:"number"`
		PullRequest json.RawMessage `json:"pull_request"`
	} `json:"issue"`
	Comment *commentInfo `json:"comment"`
	// check_run
	CheckRun *struct {
		Name         string `json:"name"`
		SHA          string `json:"head_sha"`
		Status       string `json:"status"`
		Conclusion   string `json:"conclusion"`
		URL          string `json:"html_url"`
		StartedAt    string `json:"started_at"`
		CompletedAt  string `json:"completed_at"`
		PullRequests []struct {
			Number int `json:"number"`
		} `json:"pull_requests"`
	} `json:"check_run"`
	// status
	SHA       string `json:"sha"`
	Context   string `json:"context"`
	State     string `json:"state"`
	TargetURL string `json:"target_url"`
	UpdatedAt string `json:"updated_at"`
}

// eventOf turns one webhook delivery into our event's name and payload;
// a nil payload is one there is no event for.
func eventOf(kind string, body []byte) (string, any, error) {
	switch kind {
	case "push", "pull_request", "pull_request_review", "issue_comment", "pull_request_review_comment", "check_run", "status":
	default: // ping, and whatever a webhook somebody changed by hand sends
		return "", nil, nil
	}
	var b hookBody
	if err := json.Unmarshal(body, &b); err != nil {
		return "", nil, err
	}
	in := b.Repository.FullName
	switch {
	case kind == "push" && !b.Deleted && b.After != "" && b.After != zeros:
		p := git.Pushed{Repository: in, Ref: b.Ref, Before: strings.TrimPrefix(b.Before, zeros), After: b.After, Paths: []string{}}
		for _, c := range b.Commits {
			p.Paths = slices.Concat(p.Paths, c.Added, c.Removed, c.Modified)
		}
		slices.Sort(p.Paths)
		p.Paths = slices.Compact(p.Paths)
		return git.EventPush, p, nil
	case kind == "pull_request" && b.PullRequest != nil:
		pr := b.PullRequest.toPR()
		pr.Repository = in
		return git.EventPR, pr, nil
	case kind == "pull_request_review" && b.PullRequest != nil && b.Review != nil:
		v, ok := b.Review.toReview()
		if !ok {
			return "", nil, nil
		}
		if b.Action != "submitted" { // changed or dismissed later
			v.At = b.PullRequest.Updated
		}
		return git.EventReviewed, git.Reviewed{Repository: in, Number: b.PullRequest.Number, Kind: git.KindReview, ID: v.ID, Author: v.Author, Verdict: v.Verdict, Body: v.Body, URL: v.URL, At: v.At}, nil
	case b.Comment != nil && b.Action != "deleted" && (kind == "issue_comment" || kind == "pull_request_review_comment"):
		n := 0
		if b.PullRequest != nil {
			n = b.PullRequest.Number
		} else if b.Issue != nil && len(b.Issue.PullRequest) > 0 { // else a comment on an issue
			n = b.Issue.Number
		}
		if n == 0 {
			return "", nil, nil
		}
		c := b.Comment.toComment()
		if b.Action == "edited" {
			c.At = b.Comment.UpdatedAt
		}
		return git.EventReviewed, git.Reviewed{Repository: in, Number: n, Kind: git.KindComment, ID: c.ID, Author: c.Author, Body: c.Body, Path: c.Path, Line: c.Line, URL: c.URL, At: c.At}, nil
	case kind == "check_run" && b.CheckRun != nil:
		r := b.CheckRun
		e := git.Checked{Repository: in, SHA: r.SHA, Name: r.Name, State: checkState(r.Status, r.Conclusion), URL: r.URL, PullRequests: []int{}, At: r.CompletedAt}
		if e.At == "" {
			e.At = r.StartedAt
		}
		for _, p := range r.PullRequests {
			e.PullRequests = append(e.PullRequests, p.Number)
		}
		return git.EventChecked, e, nil
	case kind == "status" && b.SHA != "":
		return git.EventChecked, git.Checked{Repository: in, SHA: b.SHA, Name: b.Context, State: statusState(b.State), URL: b.TargetURL, PullRequests: []int{}, At: b.UpdatedAt}, nil
	}
	return "", nil, nil
}

type registrar struct{ o Options }

func (r registrar) session(conn adapter.Connection) (*Session, error) {
	var st Settings
	if len(conn.Settings) > 0 {
		if err := json.Unmarshal(conn.Settings, &st); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the connection's settings: %v", err)
		}
	}
	s, err := New(st, r.o)
	if err != nil {
		return nil, err
	}
	if s.many {
		return nil, connectors.Errorf(connectors.CodeInvalid, "this connection reaches several repositories, so it has no webhook of its own: connect one repository to hear of its changes").NotRetryable()
	}
	return s, nil
}

// refusedHook says what a connection without the permission needs. GitHub
// answers 403 or 404 for that.
func refusedHook(err error) error {
	ce := connectors.AsError(err)
	if ce == nil || ce.Retryable() || ce.Code != connectors.CodeAuth && ce.Code != connectors.CodeNotFound {
		return err
	}
	return connectors.Errorf(connectors.CodeInvalid, "GitHub does not let this connection make a webhook, which needs Webhooks read and write: changes are noticed by looking every so often instead").NotRetryable()
}

// hookConfig is a webhook's body, with a new secret: GitHub never gives
// one back, and drops it when a change leaves it out.
func hookConfig(hook string, events []string) (map[string]any, string) {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	secret := hex.EncodeToString(key)
	names := []string{}
	for _, e := range events {
		names = append(names, githubEvents[e]...)
	}
	return map[string]any{"active": true, "events": names, "config": map[string]string{"url": hook, "content_type": "json", "insecure_ssl": "0", "secret": secret}}, secret
}

// Register makes the repository's webhook, or takes over one already
// there for the same address (a registration lost on our side).
func (r registrar) Register(ctx adapter.Context, conn adapter.Connection, hook string, events []string) (adapter.Registration, string, error) {
	s, err := r.session(conn)
	if err != nil {
		return adapter.Registration{}, "", err
	}
	var there []struct {
		ID     int64 `json:"id"`
		Config struct {
			URL string `json:"url"`
		} `json:"config"`
	}
	if _, err := s.do(ctx, http.MethodGet, "/hooks", url.Values{"per_page": {"100"}}, nil, &there); err != nil {
		return adapter.Registration{}, "", refusedHook(err)
	}
	for _, h := range there {
		if h.Config.URL == hook {
			reg := adapter.Registration{ID: strconv.FormatInt(h.ID, 10)}
			secret, err := s.changeHook(ctx, reg.ID, hook, events)
			if err != nil {
				return adapter.Registration{}, "", refusedHook(err)
			}
			return reg, secret, nil
		}
	}
	body, secret := hookConfig(hook, events)
	body["name"] = "web"
	var made struct {
		ID int64 `json:"id"`
	}
	if _, err := s.do(ctx, http.MethodPost, "/hooks", nil, body, &made); err != nil {
		return adapter.Registration{}, "", refusedHook(err)
	}
	return adapter.Registration{ID: strconv.FormatInt(made.ID, 10)}, secret, nil
}

// changeHook changes a webhook, giving its new secret.
func (s *Session) changeHook(ctx adapter.Context, id, hook string, events []string) (string, error) {
	body, secret := hookConfig(hook, events)
	_, err := s.do(ctx, http.MethodPatch, "/hooks/"+url.PathEscape(id), nil, body, nil)
	return secret, err
}

// Update changes the webhook's address and events; one deleted on GitHub
// is made again.
func (r registrar) Update(ctx adapter.Context, conn adapter.Connection, reg adapter.Registration, hook string, events []string) (adapter.Registration, string, error) {
	s, err := r.session(conn)
	if err != nil {
		return adapter.Registration{}, "", err
	}
	secret, err := s.changeHook(ctx, reg.ID, hook, events)
	if ce := connectors.AsError(err); ce != nil && ce.Code == connectors.CodeNotFound {
		return r.Register(ctx, conn, hook, events)
	}
	if err != nil {
		return adapter.Registration{}, "", refusedHook(err)
	}
	return reg, secret, nil
}

// Unregister deletes the webhook; one already gone is fine.
func (r registrar) Unregister(ctx adapter.Context, conn adapter.Connection, reg adapter.Registration) error {
	s, err := r.session(conn)
	if err != nil {
		return err
	}
	_, err = s.do(ctx, http.MethodDelete, "/hooks/"+url.PathEscape(reg.ID), nil, nil, nil)
	if ce := connectors.AsError(err); ce != nil && ce.Code == connectors.CodeNotFound {
		return nil
	}
	return err
}
