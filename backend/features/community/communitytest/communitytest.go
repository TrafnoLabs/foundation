// Package communitytest is the Community test server (forge 63m-1): a
// builtin connector type, communitytest.site, implementing
// community.posts@1 over a pretend community site in memory, scripted
// through its own contract communitytest.control@1 (posts and replies
// added, the site cleared, calls failing) and showing what it holds and
// every call it answered, so prospect discovery is built and tested
// without reading Hacker News. Connections naming the same site share it.
//
// Its state lives in the process that serves the type: give it one
// adapter instance, as the other test servers.
package communitytest

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/community"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The test server's type and control contract.
const (
	TypeID     = "communitytest.site"
	ControlID  = "communitytest.control"
	ControlRef = "communitytest.control@1"
	// SiteName is what its posts give as their site.
	SiteName = "communitytest"
	// Host is the made-up host of its posts' own pages.
	Host = "community.test"
	// FirstID is the id its first post gets.
	FirstID = 1001
)

const settings = `{"type":"object","properties":{
  "site":{"type":"string","title":"Site","description":"The pretend site; connections naming the same one share its posts. The connection's own when left empty"}}}`

// Type is the test server's connector type.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{community.ContractRef, ControlRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(settings),
		Meta: connectors.Meta{Title: "Community test server", Description: "A pretend community site in memory: implements community.posts@1 (search, recent posts from a cursor, threads) over posts and replies a test or a person adds through communitytest.control@1, which also clears the site, fails calls and shows every call it answered. For tests and trying prospect discovery by hand without reading Hacker News.", Tags: []string{"community", "test", "prospecting"}},
	}
}

var postArgs = `{"type":"object","properties":{
  "kind":{"type":"string","enum":["story","show","ask","launch","job"],"description":"The kind; from the title (Show HN, Ask HN, Launch HN) or story when left out"},
  "title":{"type":"string","description":"Its title"},
  "text":{"type":"string","description":"Its text"},
  "link":{"type":"string","description":"The outside address it points to"},
  "author":{"type":"string","description":"The handle posting it"},
  "postedAt":{"type":"string","description":"When it was posted, RFC 3339; now when left out"},
  "points":{"type":"integer","description":"Its points"}},"required":["title","author"]}`

const idResult = `{"type":"object","properties":{"id":{"type":"string","description":"The new post's id"}},"required":["id"]}`

// ControlContract is communitytest.control@1.
func ControlContract() connectors.Contract {
	ok := json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean","description":"Always true"}},"required":["ok"]}`)
	return connectors.Contract{
		ID: ControlID, Version: 1,
		Meta: connectors.Meta{Title: "Community test server control", Description: "Makes the Community test server's pretend site hold the posts a test needs: stories, launches, questions and job posts, replies to them (a Who is hiring thread is a story by whoishiring with one reply per company), the site cleared, calls failing; and shows its posts and every call it answered. For tests only.", Tags: []string{"community", "test"}},
		Operations: []connectors.Operation{
			{
				ID: "post", Title: "Post", Description: "Adds a top-level post to the site and gives its id.",
				Effect: connectors.EffectWrite, Args: json.RawMessage(postArgs), Result: json.RawMessage(idResult),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"title":"Launch HN: Acme (YC W26) – Invoices that chase themselves","text":"Hi HN, I'm Jane, CTO of Acme.","link":"https://acme.example","author":"janedoe","points":112}`), Result: json.RawMessage(`{"id":"1001"}`)}},
				Errors:   []string{connectors.CodeInvalid},
			},
			{
				ID: "reply", Title: "Reply", Description: "Adds a reply to a post or to another reply and gives its id.",
				Effect: connectors.EffectWrite,
				Args: json.RawMessage(`{"type":"object","properties":{
  "parent":{"type":"string","description":"The post replied to"},
  "text":{"type":"string","description":"The reply's text; HTML links like <a href=\"https://x.example\">x</a> give its link"},
  "author":{"type":"string","description":"The handle replying"},
  "postedAt":{"type":"string","description":"When, RFC 3339; now when left out"}},"required":["parent","text","author"]}`),
				Result:   json.RawMessage(idResult),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"parent":"1001","text":"Brightloop | Remote | Hiring a head of sales | https://brightloop.example","author":"brightloop_cto"}`), Result: json.RawMessage(`{"id":"1002"}`)}},
				Errors:   []string{connectors.CodeInvalid, connectors.CodeNotFound},
			},
			{
				ID: "clear", Title: "Clear the site", Description: "Removes every post, the call log and the faults.",
				Effect: connectors.EffectWrite, Destructive: true, Args: json.RawMessage(`{"type":"object","properties":{}}`), Result: ok,
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"ok":true}`)}},
			},
			{
				ID: "fail", Title: "Fail the next calls", Description: "Makes the next times calls of a community.posts operation fail with the error kind given (rateLimited and unavailable are retried by jobs).",
				Effect: connectors.EffectWrite,
				Args: json.RawMessage(`{"type":"object","properties":{
  "operation":{"type":"string","enum":["search","recent","thread"],"description":"The community.posts operation"},
  "times":{"type":"integer","minimum":1,"description":"How many calls fail; once when left out"},
  "kind":{"type":"string","enum":["notFound","invalid","rateLimited","unavailable","refused"],"description":"The error code; unavailable when left out"}},"required":["operation"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"operation":"recent","kind":"rateLimited"}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors: []string{connectors.CodeInvalid},
			},
			{
				ID: "check", Title: "Check", Description: "Whether the connection reaches the test server: always ok.",
				Effect: connectors.EffectRead, Args: json.RawMessage(`{"type":"object","properties":{}}`), Result: ok,
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"ok":true}`)}},
			},
			{
				ID: "state", Title: "Show the state", Description: "The site's posts (oldest first), every community.posts call it answered (oldest first, with how many posts it gave) and the faults still to happen.",
				Effect: connectors.EffectRead, Args: json.RawMessage(`{"type":"object","properties":{}}`),
				Result: json.RawMessage(`{"type":"object","properties":{
  "posts":{"type":"array","items":` + community.PostSchema + `,"description":"Every post, oldest first"},
  "calls":{"type":"array","description":"The calls it answered, oldest first","items":{"type":"object","properties":{
    "operation":{"type":"string","description":"The operation"},
    "args":{"type":"string","description":"Its arguments as JSON"},
    "posts":{"type":"integer","description":"How many posts it gave"},
    "error":{"type":"string","description":"The error code, when it failed"}},"required":["operation","args","posts"]}},
  "faults":{"type":"array","description":"Faults still to happen","items":{"type":"object","properties":{"operation":{"type":"string","description":"The operation"},"times":{"type":"integer","description":"Calls left to fail"},"kind":{"type":"string","description":"The error code"}},"required":["operation"]}}},"required":["posts","calls","faults"]}`),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"posts":[],"calls":[],"faults":[]}`)}},
			},
		},
	}
}

// Contribute registers the test server's type and control contract.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, TypeID, []connectors.Contract{ControlContract()}, []connectors.Type{Type()})
}

// Server holds every pretend site in this process.
type Server struct {
	mu    sync.Mutex
	sites map[string]*site
	// Now is the clock for posts given no time; time.Now when nil.
	Now func() time.Time
}

// New makes an empty test server.
func New() *Server { return &Server{sites: map[string]*site{}} }

// Default is the test server the builtin adapter serves.
var Default = New()

// Call is one community.posts call the server answered.
type Call struct {
	Operation string `json:"operation"`
	Args      string `json:"args"`
	Posts     int    `json:"posts"`
	Error     string `json:"error,omitempty"`
}

type fault struct {
	kind  string
	times int
}

type item struct {
	community.Post
	at       time.Time
	n        int64
	children []int64
}

type site struct {
	next   int64
	items  map[int64]*item
	order  []int64 // as added
	calls  []Call
	faults map[string]*fault
}

func (s *Server) site(tenant uint64, name string) *site {
	k := fmt.Sprintf("%d/%s", tenant, name)
	x := s.sites[k]
	if x == nil {
		x = &site{next: FirstID, items: map[int64]*item{}, faults: map[string]*fault{}}
		s.sites[k] = x
	}
	return x
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Impl is the adapter implementation of the test server's type.
func (s *Server) Impl() adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		var st struct{ Site string }
		_ = json.Unmarshal(conn.Settings, &st)
		if st.Site == "" {
			st.Site = conn.ID
		}
		return &session{s: s, tenant: ctx.Tenant(), site: st.Site}, nil
	}}
}

// Options are adapter options serving only the test server, for tests.
func (s *Server) Options(name string) adapter.Options {
	return adapter.Options{Name: name, Types: []connectors.Type{Type()}, Contracts: []connectors.Contract{community.Contract(), ControlContract()}, Impls: []adapter.Impl{s.Impl()}}
}

type session struct {
	s      *Server
	tenant uint64
	site   string
}

func (x *session) Close() error { return nil }

func errf(code, format string, args ...any) error { return connectors.Errorf(code, format, args...) }

func (x *session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()
	st := x.s.site(x.tenant, x.site)
	if ctx.Contract == ControlRef {
		return x.control(st, op, args)
	}
	out, n, err := st.call(op, args, x.s.now())
	c := Call{Operation: op, Args: string(args), Posts: n}
	if err != nil {
		c.Error = codeOf(err)
	}
	st.calls = append(st.calls, c)
	return out, err
}

func codeOf(err error) string {
	if ce, ok := err.(*connectors.Error); ok {
		return ce.Code
	}
	return "error"
}

func (st *site) call(op string, args json.RawMessage, now time.Time) (json.RawMessage, int, error) {
	if f := st.faults[op]; f != nil && f.times > 0 {
		f.times--
		if f.times == 0 {
			delete(st.faults, op)
		}
		return nil, 0, errf(f.kind, "the test server failed %s as asked", op)
	}
	switch op {
	case "search":
		var a community.SearchArgs
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, 0, errf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
		}
		r, err := st.search(a)
		if err != nil {
			return nil, 0, err
		}
		b, _ := json.Marshal(r)
		return b, len(r.Posts), nil
	case "recent":
		var a community.RecentArgs
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, 0, errf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
		}
		r, err := st.recent(a, now)
		if err != nil {
			return nil, 0, err
		}
		b, _ := json.Marshal(r)
		return b, len(r.Posts), nil
	case "thread":
		var a community.ThreadArgs
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, 0, errf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
		}
		r, err := st.thread(a)
		if err != nil {
			return nil, 0, err
		}
		b, _ := json.Marshal(r)
		return b, 1 + len(r.Replies), nil
	}
	return nil, 0, errf(connectors.CodeNotSupported, "the test server has no operation %s", op)
}

func (st *site) post(it *item) community.Post {
	p := it.Post
	p.Replies = len(it.children)
	return p
}

// matches reports whether every word of query is in the post's title or text.
func matches(p community.Post, query string) bool {
	hay := strings.ToLower(p.Title + " " + p.Text)
	for _, w := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

func kindSet(kinds []string, all bool) map[string]bool {
	m := map[string]bool{}
	for _, k := range kinds {
		m[k] = true
	}
	if len(m) == 0 && all {
		for _, k := range community.Kinds {
			if k != community.KindComment {
				m[k] = true
			}
		}
	}
	return m
}

func (st *site) sorted(newestFirst bool) []*item {
	out := make([]*item, 0, len(st.items))
	for _, it := range st.items {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.at.Equal(b.at) {
			return a.at.Before(b.at) != newestFirst
		}
		return (a.n < b.n) != newestFirst
	})
	return out
}

func (st *site) search(a community.SearchArgs) (community.SearchResult, error) {
	if err := community.CheckKinds(a.Kinds); err != nil {
		return community.SearchResult{}, err
	}
	since, err := community.Time("since", a.Since)
	if err != nil {
		return community.SearchResult{}, err
	}
	until, err := community.Time("until", a.Until)
	if err != nil {
		return community.SearchResult{}, err
	}
	off := 0
	if a.Cursor != "" {
		n, err := strconv.Atoi(strings.TrimPrefix(a.Cursor, "o"))
		if err != nil || !strings.HasPrefix(a.Cursor, "o") || n < 0 {
			return community.SearchResult{}, errf(connectors.CodeInvalid, "%q is not a cursor search gave", a.Cursor)
		}
		off = n
	}
	kinds, limit := kindSet(a.Kinds, true), community.Limit(a.Limit)
	var hits []community.Post
	for _, it := range st.sorted(true) {
		if !kinds[it.Kind] || (!since.IsZero() && it.at.Before(since)) || (!until.IsZero() && !it.at.Before(until)) ||
			(a.Author != "" && !strings.EqualFold(it.Author, a.Author)) || !matches(it.Post, a.Query) {
			continue
		}
		hits = append(hits, st.post(it))
	}
	r := community.SearchResult{Posts: []community.Post{}}
	if off < len(hits) {
		end := min(off+limit, len(hits))
		r.Posts = hits[off:end]
		if end < len(hits) {
			r.Cursor = fmt.Sprintf("o%d", end)
		}
	}
	return r, nil
}

func (st *site) recent(a community.RecentArgs, now time.Time) (community.RecentResult, error) {
	if len(a.Kinds) == 0 {
		return community.RecentResult{}, errf(connectors.CodeInvalid, "recent needs the kinds of post to read")
	}
	if err := community.CheckKinds(a.Kinds); err != nil {
		return community.RecentResult{}, err
	}
	if a.Cursor == "" && a.Since == "" {
		a.Since = community.Stamp(now.Add(-24 * time.Hour))
	}
	cur, err := community.ParseCursor(a.Cursor, a.Since)
	if err != nil {
		return community.RecentResult{}, err
	}
	kinds, limit := kindSet(a.Kinds, false), community.Limit(a.Limit)
	r := community.RecentResult{Posts: []community.Post{}, Cursor: cur.String()}
	for _, it := range st.sorted(false) {
		if !kinds[it.Kind] || !cur.After(it.at, it.n) {
			continue
		}
		if len(r.Posts) == limit {
			r.More = true
			break
		}
		r.Posts = append(r.Posts, st.post(it))
		r.Cursor = community.Cursor{At: it.at, ID: it.n}.String()
	}
	return r, nil
}

func (st *site) thread(a community.ThreadArgs) (community.ThreadResult, error) {
	n, err := strconv.ParseInt(a.ID, 10, 64)
	it := st.items[n]
	if err != nil || it == nil {
		return community.ThreadResult{}, errf(connectors.CodeNotFound, "there is no post %s", a.ID)
	}
	r := community.ThreadResult{Post: st.post(it), Replies: []community.Post{}}
	var walk func(it *item, depth int)
	walk = func(it *item, depth int) {
		for _, c := range it.children {
			if len(r.Replies) >= community.MaxReplies {
				return
			}
			ch := st.items[c]
			r.Replies = append(r.Replies, st.post(ch))
			if depth > 1 {
				walk(ch, depth-1)
			}
		}
	}
	walk(it, community.Depth(a.Depth))
	return r, nil
}

func (st *site) add(p community.Post, at time.Time, parent *item) string {
	n := st.next
	st.next++
	if p.Site == "" { // a test may stand in for another site, such as hackernews
		p.Site = SiteName
	}
	p.ID, p.URL = strconv.FormatInt(n, 10), fmt.Sprintf("https://%s/item?id=%d", Host, n)
	p.PostedAt = community.Stamp(at)
	if parent != nil {
		p.Parent, p.Title, p.Kind = parent.ID, parent.Title, community.KindComment
		p.Story = parent.Story
		if p.Story == "" {
			p.Story = parent.ID
		}
		parent.children = append(parent.children, n)
	}
	st.items[n] = &item{Post: p, at: at, n: n}
	st.order = append(st.order, n)
	return p.ID
}

func (x *session) when(s string) (time.Time, error) {
	if s == "" {
		return x.s.now(), nil
	}
	return community.Time("postedAt", s)
}

func (x *session) control(st *site, op string, args json.RawMessage) (json.RawMessage, error) {
	ok := json.RawMessage(`{"ok":true}`)
	idOf := func(id string) (json.RawMessage, error) { return json.Marshal(map[string]string{"id": id}) }
	switch op {
	case "check":
		return ok, nil
	case "post":
		var in struct {
			Kind, Title, Text, Link, Author, PostedAt string
			Points                                    int
		}
		if err := json.Unmarshal(args, &in); err != nil || strings.TrimSpace(in.Title) == "" || in.Author == "" {
			return nil, errf(connectors.CodeInvalid, "post needs a title and an author")
		}
		if in.Kind == "" {
			in.Kind = community.TitleKind(in.Title)
		}
		if in.Kind == "" {
			in.Kind = community.KindStory
		}
		if in.Kind == community.KindComment || community.CheckKinds([]string{in.Kind}) != nil {
			return nil, errf(connectors.CodeInvalid, "%q is not a kind of top-level post", in.Kind)
		}
		at, err := x.when(in.PostedAt)
		if err != nil {
			return nil, err
		}
		return idOf(st.add(community.Post{Kind: in.Kind, Title: in.Title, Text: plain(in.Text), Link: in.Link, Author: in.Author, Points: in.Points}, at, nil))
	case "reply":
		var in struct{ Parent, Text, Author, PostedAt string }
		if err := json.Unmarshal(args, &in); err != nil || in.Parent == "" || in.Text == "" || in.Author == "" {
			return nil, errf(connectors.CodeInvalid, "reply needs a parent, a text and an author")
		}
		n, _ := strconv.ParseInt(in.Parent, 10, 64)
		parent := st.items[n]
		if parent == nil {
			return nil, errf(connectors.CodeNotFound, "there is no post %s", in.Parent)
		}
		at, err := x.when(in.PostedAt)
		if err != nil {
			return nil, err
		}
		return idOf(st.add(community.Post{Text: plain(in.Text), Link: firstLink(in.Text), Author: in.Author}, at, parent))
	case "clear":
		*st = site{next: FirstID, items: map[int64]*item{}, faults: map[string]*fault{}}
		return ok, nil
	case "fail":
		var in struct {
			Operation, Kind string
			Times           int
		}
		_ = json.Unmarshal(args, &in)
		if in.Operation == "" {
			return nil, errf(connectors.CodeInvalid, "fail needs an operation")
		}
		if in.Kind == "" {
			in.Kind = connectors.CodeUnavailable
		}
		st.faults[in.Operation] = &fault{kind: in.Kind, times: max(in.Times, 1)}
		return ok, nil
	case "state":
		type f struct {
			Operation string `json:"operation"`
			Times     int    `json:"times"`
			Kind      string `json:"kind"`
		}
		out := struct {
			Posts  []community.Post `json:"posts"`
			Calls  []Call           `json:"calls"`
			Faults []f              `json:"faults"`
		}{Posts: []community.Post{}, Calls: append([]Call{}, st.calls...), Faults: []f{}}
		for _, n := range st.order {
			out.Posts = append(out.Posts, st.post(st.items[n]))
		}
		for o, ft := range st.faults {
			out.Faults = append(out.Faults, f{Operation: o, Times: ft.times, Kind: ft.kind})
		}
		sort.Slice(out.Faults, func(i, j int) bool { return out.Faults[i].Operation < out.Faults[j].Operation })
		return json.Marshal(out)
	}
	return nil, errf(connectors.CodeNotSupported, "the test server's control has no operation %s", op)
}

// Post adds a top-level post to a site of a tenant, as the post control
// operation does, for Go tests; it gives the post's id. A post without a
// kind takes the one its title implies (story when none).
func (s *Server) Post(tenant uint64, site string, p community.Post) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.Kind == "" {
		p.Kind = community.TitleKind(p.Title)
	}
	if p.Kind == "" {
		p.Kind = community.KindStory
	}
	p.Text = plain(p.Text)
	return s.site(tenant, site).add(p, s.now(), nil)
}

// Reply adds a reply to a post of a site, as the reply control operation
// does, for Go tests; it gives the reply's id, or "" when there is no such
// post.
func (s *Server) Reply(tenant uint64, site, parent, author, text string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.site(tenant, site)
	n, _ := strconv.ParseInt(parent, 10, 64)
	if st.items[n] == nil {
		return ""
	}
	return st.add(community.Post{Text: plain(text), Link: firstLink(text), Author: author}, s.now(), st.items[n])
}

// Calls gives the community.posts calls a site of a tenant answered, for
// Go tests.
func (s *Server) Calls(tenant uint64, site string) []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.site(tenant, site).calls...)
}
