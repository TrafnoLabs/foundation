// Package jira is the tasks.jira connector type (forge 30o,
// documentation/Tasks.md › Built in forge 30o): tasks.tracker@1 on Jira
// Cloud's REST API (version 2, whose descriptions and comments are plain
// text) with an account's email and an API token, so a project syncs with
// a Jira project (30h).
//
// A Jira project is the board and its workflow statuses are the lists.
// Where Jira differs from a Trello-like board:
//   - a card's version and updatedAt are the issue's `updated`, as RFC 3339
//     in UTC (Jira writes `+0000` offsets without a colon);
//   - an issue moves only through a workflow transition: card.move and
//     card.create look for one that leads to the list and refuse with
//     invalid when none does;
//   - our key is the label `axiom-<key>` (hidden from a card's labels): a
//     create looks for it by JQL first. A comment's key is a last line of
//     its text, "[axiom-comment]: #<key>", which Jira shows;
//   - archived is a status of the Done category: card.list leaves those
//     issues out unless asked for archived ones, and card.archive makes a
//     transition to one;
//   - a position is the issue's place in the project's creation order times
//     1024 (Jira's Rank needs a software project's agile API and is not
//     used, so a position given to a move or create is ignored);
//   - Jira has no start date or checklist on an issue (both are left out),
//     only the first assignee syncs, and labels are Jira's label names.
//
// Changes are polled with JQL (`updated >=`, whose time Jira reads in the
// user's time zone: Watch asks for a day more and keeps the issues after
// its cursor). A comment bumps its issue's `updated`, so comments are read
// from the issues that changed. Jira's rate limit answers rateLimited.
package jira

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/infra/providers"
	"github.com/SgtFlame/foundation/backend/features/tasks/tracker"
	"github.com/SgtFlame/foundation/backend/features/web"
)

// TypeID is the connector type.
const TypeID = "tasks.jira"

// SettingsSchema is tasks.jira's settings.
const SettingsSchema = `{"type":"object","properties":{
  "site":{"type":"string","title":"Site","description":"The Jira Cloud site's address, e.g. https://acme.atlassian.net"},
  "email":{"type":"string","title":"Email","description":"The Atlassian account's email address"},
  "apiToken":{"type":"secret","title":"API token","description":"An API token made at id.atlassian.com/manage-profile/security/api-tokens"},
  "issueType":{"type":"string","title":"Issue type","description":"The type of the issues made here; Task when left out"},
  "pollSeconds":{"type":"integer","title":"Poll every","description":"Seconds between reads of the projects' changes; 20 when left out","minimum":5,"maximum":3600}},
  "required":["site","email","apiToken"]}`

// Type is tasks.jira.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{tracker.Ref}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(SettingsSchema),
		Meta: connectors.Meta{Title: "Jira", Description: "Syncs tasks with Jira Cloud projects through Jira's REST API with an email and API token: implements tasks.tracker@1 with projects as boards, workflow statuses as lists (moves go through transitions), issues (with their assignee, labels and due date) and comments, and polls each project with JQL.", Tags: []string{"tasks", "tracker", "jira", "atlassian", "issues"}},
	}
}

// Settings are a connection's settings, resolved.
type Settings struct {
	Site        string `json:"site"`
	Email       string `json:"email"`
	APIToken    string `json:"apiToken"`
	IssueType   string `json:"issueType"`
	PollSeconds int    `json:"pollSeconds"`
}

// Options are for tests: Base replaces the site, HTTP the client, Poll the
// time between Watch's reads.
type Options struct {
	Base string
	HTTP *http.Client
	Poll time.Duration
}

// Impl is the adapter implementation.
func Impl(o Options) adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		var st Settings
		if len(conn.Settings) > 0 {
			if err := json.Unmarshal(conn.Settings, &st); err != nil {
				return nil, connectors.Errorf(connectors.CodeInvalid, "the connection's settings are not valid: %v", err)
			}
		}
		return New(st, o)
	}}
}

// Session is one connection's Jira site.
type Session struct {
	c         providers.Client
	poll      time.Duration
	issueType string
}

// New opens a session from settings.
func New(st Settings, o Options) (*Session, error) {
	if st.Email == "" || st.APIToken == "" || (st.Site == "" && o.Base == "") {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the site, email and API token are required")
	}
	base := o.Base
	if base == "" {
		base = st.Site
	}
	hc := o.HTTP
	if hc == nil {
		hc = web.ConnectionClient(providers.DefaultTimeout)
	}
	poll := o.Poll
	if poll == 0 && st.PollSeconds > 0 {
		poll = time.Duration(st.PollSeconds) * time.Second
	}
	if poll == 0 {
		poll = 20 * time.Second
	}
	it := st.IssueType
	if it == "" {
		it = "Task"
	}
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(st.Email+":"+st.APIToken))
	return &Session{poll: poll, issueType: it, c: providers.Client{Base: base, HTTP: hc, Message: message,
		Auth: func(r *http.Request) { r.Header.Set("Authorization", auth) }}}, nil
}

// message reads Jira's error: errorMessages and errors, joined.
func message(body []byte) string {
	var e struct {
		ErrorMessages []string          `json:"errorMessages"`
		Errors        map[string]string `json:"errors"`
	}
	if json.Unmarshal(body, &e) != nil {
		s := strings.TrimSpace(string(body))
		if len(s) > 200 {
			s = s[:200]
		}
		return s
	}
	parts := slices.Clone(e.ErrorMessages)
	keys := make([]string, 0, len(e.Errors))
	for k := range e.Errors {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		parts = append(parts, k+": "+e.Errors[k])
	}
	return strings.Join(parts, "; ")
}

// Close closes nothing.
func (s *Session) Close() error { return nil }

// do calls Jira: a 429 gives its Retry-After (30 s when missing).
func (s *Session) do(ctx context.Context, method, path string, q url.Values, body, out any) error {
	h, err := s.c.Do(ctx, method, "/rest/api/2"+path, q, body, out)
	ce := connectors.AsError(err)
	if ce == nil {
		return err
	}
	if ce.Code == connectors.CodeRateLimited {
		ce.RetryAfterMs = 30_000
		if h != nil {
			if n, err := strconv.Atoi(h.Get("Retry-After")); err == nil && n > 0 {
				ce.RetryAfterMs = int64(n) * 1000
			}
		}
	}
	return ce
}

// Jira's shapes.
type jStatus struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	StatusCategory struct {
		Key string `json:"key"`
	} `json:"statusCategory"`
}

type jUser struct {
	AccountID    string `json:"accountId"`
	DisplayName  string `json:"displayName"`
	EmailAddress string `json:"emailAddress"`
}

type jComment struct {
	ID      string `json:"id"`
	Body    string `json:"body"`
	Created string `json:"created"`
	Author  *jUser `json:"author"`
}

type jIssue struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Fields struct {
		Summary     string                         `json:"summary"`
		Description *string                        `json:"description"`
		Status      jStatus                        `json:"status"`
		Assignee    *jUser                         `json:"assignee"`
		DueDate     *string                        `json:"duedate"`
		Labels      []string                       `json:"labels"`
		Created     string                         `json:"created"`
		Updated     string                         `json:"updated"`
		Project     struct{ Key string }           `json:"project"`
		Comment     *struct{ Comments []jComment } `json:"comment"`
	} `json:"fields"`
}

const issueFields = "summary,description,status,assignee,duedate,labels,created,updated,project"

// norm gives Jira's timestamp (`2026-11-27T10:00:05.000+0000`) as RFC 3339
// in UTC.
func norm(v string) string {
	t, err := time.Parse("2006-01-02T15:04:05.000-0700", v)
	if err != nil {
		return v
	}
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

const keyPrefix = "axiom-"

var commentMarker = regexp.MustCompile(`(?:\n*)\[axiom-comment\]: #(\S+)\s*$`)

func splitComment(text string) (string, string) {
	m := commentMarker.FindStringSubmatchIndex(text)
	if m == nil {
		return text, ""
	}
	return text[:m[0]], text[m[2]:m[3]]
}

func withMarker(text, key string) string {
	if strings.TrimSpace(text) == "" {
		return "[axiom-comment]: #" + key
	}
	return strings.TrimRight(text, "\n") + "\n\n[axiom-comment]: #" + key
}

// keyOf gives our key from an issue's labels, and the labels without it.
func keyOf(labels []string) (string, []string) {
	key, out := "", []string{}
	for _, l := range labels {
		if strings.HasPrefix(l, keyPrefix) {
			key = strings.TrimPrefix(l, keyPrefix)
		} else {
			out = append(out, l)
		}
	}
	return key, out
}

func card(i jIssue, position float64) tracker.Card {
	key, labels := keyOf(i.Fields.Labels)
	c := tracker.Card{ID: i.ID, Key: key, Board: i.Fields.Project.Key, List: i.Fields.Status.ID, Title: i.Fields.Summary, Assignees: []string{}, Labels: labels,
		Checklist: []tracker.CheckItem{}, Position: position, Archived: i.Fields.Status.StatusCategory.Key == "done", Version: norm(i.Fields.Updated), UpdatedAt: norm(i.Fields.Updated)}
	if i.Fields.Description != nil {
		c.Description = *i.Fields.Description
	}
	if i.Fields.Assignee != nil {
		c.Assignees = []string{i.Fields.Assignee.AccountID}
	}
	if i.Fields.DueDate != nil {
		c.Due = *i.Fields.DueDate
	}
	return c
}

func reply(v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	return raw, err
}

func decode[T any](args json.RawMessage) (T, error) {
	var v T
	if len(args) > 0 {
		if err := json.Unmarshal(args, &v); err != nil {
			return v, connectors.Errorf(connectors.CodeInvalid, "the arguments are not valid: %v", err)
		}
	}
	return v, nil
}

// Call runs one tasks.tracker operation.
func (s *Session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	switch op {
	case "check":
		var me jUser
		if err := s.do(ctx, http.MethodGet, "/myself", nil, nil, &me); err != nil {
			return nil, err
		}
		return reply(map[string]any{"ok": true})
	case "board.list":
		out := []tracker.Board{}
		for start := 0; ; {
			var page struct {
				Values []struct {
					Key, Name string
					Archived  bool
				}
				IsLast bool `json:"isLast"`
			}
			if err := s.do(ctx, http.MethodGet, "/project/search", url.Values{"startAt": {strconv.Itoa(start)}, "maxResults": {"50"}}, nil, &page); err != nil {
				return nil, err
			}
			for _, p := range page.Values {
				out = append(out, tracker.Board{ID: p.Key, Name: p.Name, Archived: p.Archived})
			}
			if page.IsLast || len(page.Values) == 0 {
				break
			}
			start += len(page.Values)
		}
		return reply(map[string]any{"boards": out})
	case "board.get":
		in, err := decode[struct{ ID string }](args)
		if err != nil {
			return nil, err
		}
		var p struct{ Key, Name string }
		if err := s.do(ctx, http.MethodGet, "/project/"+url.PathEscape(in.ID), nil, nil, &p); err != nil {
			return nil, err
		}
		var types []struct{ Statuses []jStatus }
		if err := s.do(ctx, http.MethodGet, "/project/"+url.PathEscape(in.ID)+"/statuses", nil, nil, &types); err != nil {
			return nil, err
		}
		lists, seen := []tracker.List{}, map[string]bool{}
		for _, t := range types {
			for _, st := range t.Statuses {
				if !seen[st.ID] {
					seen[st.ID] = true
					lists = append(lists, tracker.List{ID: st.ID, Name: st.Name, Position: float64(len(lists)+1) * 1024})
				}
			}
		}
		labels := []tracker.Label{}
		for start := 0; ; {
			var page struct {
				Values []string
				IsLast bool `json:"isLast"`
			}
			if err := s.do(ctx, http.MethodGet, "/label", url.Values{"startAt": {strconv.Itoa(start)}, "maxResults": {"100"}}, nil, &page); err != nil {
				return nil, err
			}
			for _, l := range page.Values {
				if !strings.HasPrefix(l, keyPrefix) {
					labels = append(labels, tracker.Label{ID: l, Name: l})
				}
			}
			if page.IsLast || len(page.Values) == 0 {
				break
			}
			start += len(page.Values)
		}
		ms, err := s.members(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		return reply(map[string]any{"board": tracker.Board{ID: p.Key, Name: p.Name}, "lists": lists, "labels": labels, "members": ms})
	case "member.list":
		in, err := decode[struct{ Board string }](args)
		if err != nil {
			return nil, err
		}
		ms, err := s.members(ctx, in.Board)
		if err != nil {
			return nil, err
		}
		return reply(map[string]any{"members": ms})
	case "card.list":
		return s.listCards(ctx, args)
	case "card.get":
		in, err := decode[struct{ ID string }](args)
		if err != nil {
			return nil, err
		}
		return s.final(ctx, in.ID)
	case "card.create":
		return s.create(ctx, args)
	case "card.update":
		return s.update(ctx, args)
	case "card.move":
		in, err := decode[struct{ ID, List, Version string }](args)
		if err != nil {
			return nil, err
		}
		cur, err := s.current(ctx, in.ID, in.Version)
		if err != nil {
			return nil, err
		}
		if cur.Fields.Status.ID != in.List {
			if err := s.transition(ctx, in.ID, func(t jTransition) bool { return t.To.ID == in.List }, "no workflow transition leads to that status"); err != nil {
				return nil, err
			}
		}
		return s.final(ctx, in.ID)
	case "card.archive":
		in, err := decode[struct{ ID string }](args)
		if err != nil {
			return nil, err
		}
		cur, err := s.get(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		if cur.Fields.Status.StatusCategory.Key != "done" {
			if err := s.transition(ctx, in.ID, func(t jTransition) bool { return t.To.StatusCategory.Key == "done" }, "no workflow transition leads to a Done status"); err != nil {
				return nil, err
			}
		}
		return s.final(ctx, in.ID)
	case "comment.list":
		in, err := decode[struct{ Card string }](args)
		if err != nil {
			return nil, err
		}
		cs, err := s.comments(ctx, in.Card)
		if err != nil {
			return nil, err
		}
		return reply(map[string]any{"comments": cs})
	case "comment.create":
		return s.comment(ctx, args)
	}
	return nil, connectors.Errorf(connectors.CodeNotSupported, "tasks.jira has no operation %s", op)
}

func (s *Session) members(ctx context.Context, project string) ([]tracker.Member, error) {
	var us []jUser
	if err := s.do(ctx, http.MethodGet, "/user/assignable/search", url.Values{"project": {project}, "maxResults": {"100"}}, nil, &us); err != nil {
		return nil, err
	}
	out := []tracker.Member{}
	for _, u := range us {
		out = append(out, tracker.Member{ID: u.AccountID, Name: u.DisplayName, Email: u.EmailAddress})
	}
	return out, nil
}

func (s *Session) get(ctx context.Context, id string) (jIssue, error) {
	var i jIssue
	err := s.do(ctx, http.MethodGet, "/issue/"+url.PathEscape(id), url.Values{"fields": {issueFields}}, nil, &i)
	return i, err
}

// current reads an issue and refuses with conflict when it moved past
// version.
func (s *Session) current(ctx context.Context, id, version string) (jIssue, error) {
	i, err := s.get(ctx, id)
	if err != nil {
		return i, err
	}
	if version != "" && norm(i.Fields.Updated) != version {
		return i, connectors.Errorf(connectors.CodeConflict, "the issue changed in Jira since %s (now %s)", version, norm(i.Fields.Updated))
	}
	return i, nil
}

type jTransition struct {
	ID string  `json:"id"`
	To jStatus `json:"to"`
}

// transition makes the first transition that fits, or refuses with
// invalid.
func (s *Session) transition(ctx context.Context, id string, fits func(jTransition) bool, why string) error {
	var res struct{ Transitions []jTransition }
	if err := s.do(ctx, http.MethodGet, "/issue/"+url.PathEscape(id)+"/transitions", nil, nil, &res); err != nil {
		return err
	}
	for _, t := range res.Transitions {
		if fits(t) {
			return s.do(ctx, http.MethodPost, "/issue/"+url.PathEscape(id)+"/transitions", nil, map[string]any{"transition": map[string]any{"id": t.ID}}, nil)
		}
	}
	return connectors.Errorf(connectors.CodeInvalid, "Jira: %s", why)
}

// search reads a JQL search by pages of limit from token.
func (s *Session) search(ctx context.Context, jql, fields string, limit int, token string) (issues []jIssue, next string, err error) {
	q := url.Values{"jql": {jql}, "fields": {fields}, "maxResults": {strconv.Itoa(limit)}}
	if token != "" {
		q.Set("nextPageToken", token)
	}
	var res struct {
		Issues        []jIssue
		NextPageToken string `json:"nextPageToken"`
	}
	if err := s.do(ctx, http.MethodGet, "/search/jql", q, nil, &res); err != nil {
		return nil, "", err
	}
	return res.Issues, res.NextPageToken, nil
}

// all reads every page of a search.
func (s *Session) all(ctx context.Context, jql, fields string) ([]jIssue, error) {
	var out []jIssue
	token := ""
	for i := 0; i < 10000; i++ {
		page, next, err := s.search(ctx, jql, fields, 100, token)
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if next == "" {
			break
		}
		token = next
	}
	return out, nil
}

func inProject(project string) string { return `project = "` + project + `"` }

// final reads an issue again and gives it as a card with its position.
func (s *Session) final(ctx context.Context, id string) (json.RawMessage, error) {
	i, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	pos := 0.0
	all, err := s.all(ctx, inProject(i.Fields.Project.Key)+" ORDER BY created ASC", "summary")
	if err != nil {
		return nil, err
	}
	if n := slices.IndexFunc(all, func(x jIssue) bool { return x.ID == i.ID }); n >= 0 {
		pos = float64(n+1) * 1024
	}
	return reply(card(i, pos))
}

// listCards pages through a project's issues: the cursor is the index of
// the page's first issue and Jira's page token, so positions run on.
func (s *Session) listCards(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	in, err := decode[struct {
		Board, Cursor string
		Limit         int
		Archived      bool
	}](args)
	if err != nil {
		return nil, err
	}
	limit := in.Limit
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	index, token := 0, ""
	if in.Cursor != "" {
		n, tok, ok := strings.Cut(in.Cursor, ":")
		i, err := strconv.Atoi(n)
		if !ok || err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the cursor %q is not one card.list gave", in.Cursor)
		}
		index, token = i, tok
	}
	jql := inProject(in.Board)
	if !in.Archived {
		jql += " AND statusCategory != Done"
	}
	issues, next, err := s.search(ctx, jql+" ORDER BY created ASC", issueFields, limit, token)
	if err != nil {
		return nil, err
	}
	out := []tracker.Card{}
	for n, i := range issues {
		out = append(out, card(i, float64(index+n+1)*1024))
	}
	cursor := ""
	if next != "" {
		cursor = strconv.Itoa(index+len(issues)) + ":" + next
	}
	return reply(map[string]any{"cards": out, "cursor": cursor})
}

type fields struct {
	Title       *string   `json:"title"`
	Description *string   `json:"description"`
	Assignees   *[]string `json:"assignees"`
	Due         *string   `json:"due"`
	Labels      *[]string `json:"labels"`
}

// body gives Jira's fields for ours; kept are the labels (our key's) the
// issue holds that a labels change must not lose.
func (f fields) body(kept []string) map[string]any {
	b := map[string]any{}
	if f.Title != nil {
		b["summary"] = *f.Title
	}
	if f.Description != nil {
		b["description"] = *f.Description
	}
	if f.Assignees != nil {
		if len(*f.Assignees) > 0 {
			b["assignee"] = map[string]any{"accountId": (*f.Assignees)[0]}
		} else {
			b["assignee"] = nil
		}
	}
	if f.Due != nil {
		switch {
		case *f.Due == "":
			b["duedate"] = nil
		case len(*f.Due) > 10:
			b["duedate"] = (*f.Due)[:10]
		default:
			b["duedate"] = *f.Due
		}
	}
	if f.Labels != nil {
		b["labels"] = append(slices.Clone(*f.Labels), kept...)
	}
	return b
}

func (s *Session) create(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	in, err := decode[struct {
		Key, Board, List string
		Position         *float64
		fields
	}](args)
	if err != nil {
		return nil, err
	}
	if in.Key == "" || in.List == "" || in.Board == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "card.create needs a key, a board and a list")
	}
	label := keyPrefix + in.Key
	found, _, err := s.search(ctx, inProject(in.Board)+` AND labels = "`+label+`"`, "summary", 1, "")
	if err != nil {
		return nil, err
	}
	if len(found) > 0 {
		return s.final(ctx, found[0].ID)
	}
	body := in.fields.body([]string{label})
	if _, ok := body["labels"]; !ok {
		body["labels"] = []string{label}
	}
	for k, v := range body {
		if v == nil {
			delete(body, k)
		}
	}
	body["project"] = map[string]any{"key": in.Board}
	body["issuetype"] = map[string]any{"name": s.issueType}
	if _, ok := body["summary"]; !ok {
		body["summary"] = ""
	}
	var made struct{ ID string }
	if err := s.do(ctx, http.MethodPost, "/issue", nil, map[string]any{"fields": body}, &made); err != nil {
		return nil, err
	}
	i, err := s.get(ctx, made.ID)
	if err != nil {
		return nil, err
	}
	if i.Fields.Status.ID != in.List {
		if err := s.transition(ctx, made.ID, func(t jTransition) bool { return t.To.ID == in.List }, "no workflow transition leads to that status"); err != nil {
			return nil, err
		}
	}
	return s.final(ctx, made.ID)
}

func (s *Session) update(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	in, err := decode[struct {
		ID, Version string
		Set         fields
	}](args)
	if err != nil {
		return nil, err
	}
	cur, err := s.current(ctx, in.ID, in.Version)
	if err != nil {
		return nil, err
	}
	var kept []string
	for _, l := range cur.Fields.Labels {
		if strings.HasPrefix(l, keyPrefix) {
			kept = append(kept, l)
		}
	}
	if body := in.Set.body(kept); len(body) > 0 {
		if err := s.do(ctx, http.MethodPut, "/issue/"+url.PathEscape(in.ID), nil, map[string]any{"fields": body}, nil); err != nil {
			return nil, err
		}
	}
	return s.final(ctx, in.ID)
}

func comment(c jComment, issue string) tracker.Comment {
	text, key := splitComment(c.Body)
	by := ""
	if c.Author != nil {
		by = c.Author.AccountID
	}
	return tracker.Comment{ID: c.ID, Key: key, Card: issue, Author: by, Text: text, CreatedAt: norm(c.Created)}
}

func (s *Session) comments(ctx context.Context, id string) ([]tracker.Comment, error) {
	out := []tracker.Comment{}
	for start := 0; ; {
		var page struct {
			Comments []jComment
			Total    int
		}
		if err := s.do(ctx, http.MethodGet, "/issue/"+url.PathEscape(id)+"/comment", url.Values{"startAt": {strconv.Itoa(start)}, "maxResults": {"100"}, "orderBy": {"created"}}, nil, &page); err != nil {
			return nil, err
		}
		for _, c := range page.Comments {
			out = append(out, comment(c, id))
		}
		start += len(page.Comments)
		if len(page.Comments) == 0 || start >= page.Total {
			return out, nil
		}
	}
}

func (s *Session) comment(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	in, err := decode[struct{ Key, Card, Text string }](args)
	if err != nil {
		return nil, err
	}
	if in.Key == "" || in.Text == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "comment.create needs a key and a text")
	}
	cs, err := s.comments(ctx, in.Card)
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		if c.Key == in.Key {
			return reply(c)
		}
	}
	var c jComment
	if err := s.do(ctx, http.MethodPost, "/issue/"+url.PathEscape(in.Card)+"/comment", nil, map[string]any{"body": withMarker(in.Text, in.Key)}, &c); err != nil {
		return nil, err
	}
	return reply(comment(c, in.Card))
}

// safe keeps an id to letters, digits, "_" and "-": event ids end up in
// subjects and job ids.
func safe(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, s)
}

// seen is a project's cursor: the newest issue update and comment creation
// Watch has reported.
type seen struct {
	Issues   string `json:"i"`
	Comments string `json:"c"`
}

// Watch polls every project's changes. A project seen first starts at its
// newest issue, so a new connection reports what happens from now; the
// import reads the rest.
func (s *Session) Watch(ctx adapter.Context, cursor json.RawMessage, emit func(adapter.Event) error) error {
	last := map[string]seen{}
	if len(cursor) > 0 {
		_ = json.Unmarshal(cursor, &last)
	}
	for {
		if err := s.watchOnce(ctx, last, emit); err != nil {
			if ce := connectors.AsError(err); ce == nil || !ce.Retry {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(s.poll):
		}
	}
}

func (s *Session) watchOnce(ctx adapter.Context, last map[string]seen, emit func(adapter.Event) error) error {
	var projects []string
	for start := 0; ; {
		var page struct {
			Values []struct{ Key string }
			IsLast bool `json:"isLast"`
		}
		if err := s.do(ctx, http.MethodGet, "/project/search", url.Values{"startAt": {strconv.Itoa(start)}, "maxResults": {"50"}}, nil, &page); err != nil {
			return err
		}
		for _, p := range page.Values {
			projects = append(projects, p.Key)
		}
		if page.IsLast || len(page.Values) == 0 {
			break
		}
		start += len(page.Values)
	}
	for _, key := range projects {
		cur, ok := last[key]
		if !ok {
			newest, _, err := s.search(ctx, inProject(key)+" ORDER BY updated DESC", "updated", 1, "")
			if err != nil {
				return err
			}
			if len(newest) > 0 {
				cur = seen{Issues: norm(newest[0].Fields.Updated), Comments: norm(newest[0].Fields.Updated)}
			}
			last[key] = cur
			continue
		}
		if err := s.watchProject(ctx, key, cur, last, emit); err != nil {
			return err
		}
	}
	return nil
}

func cursorJSON(last map[string]seen) json.RawMessage {
	raw, _ := json.Marshal(last)
	return raw
}

func (s *Session) watchProject(ctx adapter.Context, key string, cur seen, last map[string]seen, emit func(adapter.Event) error) error {
	since := cur.Issues
	if cur.Comments != "" && (since == "" || cur.Comments < since) {
		since = cur.Comments
	}
	from := ""
	if t, err := time.Parse(time.RFC3339Nano, since); err == nil {
		from = t.Add(-24 * time.Hour).UTC().Format("2006-01-02 15:04")
	}
	jql := inProject(key)
	if from != "" {
		jql += ` AND updated >= "` + from + `"`
	}
	issues, err := s.all(ctx, jql+" ORDER BY updated ASC", issueFields+",comment")
	if err != nil {
		return err
	}
	for _, i := range issues {
		upd := norm(i.Fields.Updated)
		if upd <= cur.Issues {
			continue
		}
		change := tracker.ChangeUpdated
		switch {
		case i.Fields.Status.StatusCategory.Key == "done":
			change = tracker.ChangeArchived
		case norm(i.Fields.Created) > cur.Issues:
			change = tracker.ChangeCreated
		}
		eid := "is-" + safe(i.ID) + "-" + safe(upd)
		raw, _ := json.Marshal(map[string]any{"id": eid, "card": i.ID, "board": key, "change": change, "version": upd, "updatedAt": upd, "fields": []string{}})
		at, _ := time.Parse(time.RFC3339Nano, upd)
		next := last[key]
		next.Issues = upd
		last[key] = next
		if err := emit(adapter.Event{Contract: tracker.Ref, Name: "card.changed", ID: eid, Payload: raw, At: at, Cursor: cursorJSON(last)}); err != nil {
			return err
		}
	}
	type newComment struct {
		c       jComment
		issue   string
		version string
	}
	var cs []newComment
	for _, i := range issues {
		if i.Fields.Comment == nil {
			continue
		}
		for _, c := range i.Fields.Comment.Comments {
			if norm(c.Created) > cur.Comments {
				cs = append(cs, newComment{c, i.ID, norm(i.Fields.Updated)})
			}
		}
	}
	slices.SortStableFunc(cs, func(a, b newComment) int { return strings.Compare(norm(a.c.Created), norm(b.c.Created)) })
	for _, n := range cs {
		created := norm(n.c.Created)
		eid := "cm-" + safe(n.c.ID)
		raw, _ := json.Marshal(map[string]any{"id": eid, "card": n.issue, "board": key, "comment": n.c.ID, "version": n.version, "createdAt": created})
		at, _ := time.Parse(time.RFC3339Nano, created)
		next := last[key]
		next.Comments = created
		last[key] = next
		if err := emit(adapter.Event{Contract: tracker.Ref, Name: "comment.created", ID: eid, Payload: raw, At: at, Cursor: cursorJSON(last)}); err != nil {
			return err
		}
	}
	return nil
}
