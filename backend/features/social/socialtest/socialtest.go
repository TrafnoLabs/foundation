// Package socialtest is the Social test server (forge 62h-2a): a builtin
// connector type, socialtest.network, implementing social.publishing@1
// over pretend networks it keeps in memory, scripted through its own
// contract socialtest.control@1: people liking, reposting and replying, a
// post taken down at the network, and failures, so scheduled publishing
// and metrics are built and tested without a real network. Connections
// naming the same network share its posts.
//
// It takes the Messaging test server's form: a Go builtin with a control
// contract. Its state lives in the process that serves the type: give it
// one adapter instance.
package socialtest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/social"
)

// The test server's type and control contract.
const (
	TypeID     = "socialtest.network"
	ControlID  = "socialtest.control"
	ControlRef = "socialtest.control@1"
)

const settings = `{"type":"object","properties":{
  "network":{"type":"string","title":"Network","description":"The pretend network; connections naming the same one share its posts. The connection's own when left empty"},
  "handle":{"type":"string","title":"Handle","description":"The account's handle, e.g. axiom; the connection's id when left empty"},
  "name":{"type":"string","title":"Name","description":"The account's display name"},
  "maxLength":{"type":"integer","title":"Longest post","description":"The longest post text, in characters; 300 when left empty"},
  "maxImages":{"type":"integer","title":"Most images","description":"How many images a post may carry; 4 when left empty"}}}`

// Type is the test server's connector type.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{social.ContractRef, ControlRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(settings),
		Meta: connectors.Meta{Title: "Social test server", Description: "A pretend social network in memory: implements social.publishing@1 (publishing keyed posts with images, deleting them, reading likes, reposts, replies, impressions and clicks) and lets tests have people engage with a post, take one down or fail calls through socialtest.control@1. Connections naming the same network share it. For tests and trying scheduled posts by hand; it reaches no real network.", Tags: []string{"social", "publishing", "test"}},
	}
}

// ControlContract is socialtest.control@1.
func ControlContract() connectors.Contract {
	ok := json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean","description":"Always true"}},"required":["ok"]}`)
	return connectors.Contract{
		ID: ControlID, Version: 1,
		Meta: connectors.Meta{Title: "Social test server control", Description: "Makes the Social test server act like the outside world: people seeing, liking, reposting, replying to and clicking a post, an account's daily insights, the network taking a post down, and calls failing; and shows its posts with their counts and the faults still to happen. For tests only.", Tags: []string{"social", "publishing", "test"}},
		Operations: []connectors.Operation{
			{
				ID: "engage", Title: "People engage", Description: "Adds to a post's counts as if people saw, liked, reposted, replied to, quoted or clicked it.",
				Effect: connectors.EffectWrite,
				Args: json.RawMessage(`{"type":"object","properties":{
  "id":{"type":"string","description":"The post's id"},
  "likes":{"type":"integer","description":"Likes to add"},
  "reposts":{"type":"integer","description":"Reposts to add"},
  "replies":{"type":"integer","description":"Replies to add"},
  "quotes":{"type":"integer","description":"Quote posts to add"},
  "impressions":{"type":"integer","description":"Impressions to add"},
  "clicks":{"type":"integer","description":"Link clicks to add"}},"required":["id"]}`),
				Result:   json.RawMessage(social.MetricsSchema),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"id":"p-1","likes":5,"impressions":120}`), Result: json.RawMessage(`{"id":"p-1","likes":5,"reposts":0,"replies":0,"quotes":0,"impressions":120,"clicks":0,"at":"2026-12-11T09:00:00Z"}`)}},
				Errors:   []string{connectors.CodeNotFound},
			},
			{
				ID: "takeDown", Title: "Take a post down", Description: "Removes a post as the network's moderators would: it is gone for post.metrics and its address.",
				Effect: connectors.EffectWrite, Destructive: true,
				Args:     json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The post's id"}},"required":["id"]}`),
				Result:   ok,
				Examples: []connectors.Example{{Args: json.RawMessage(`{"id":"p-1"}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors:   []string{connectors.CodeNotFound},
			},
			{
				ID: "fail", Title: "Fail the next calls", Description: "Makes the next times calls of a social.publishing operation fail with the error kind given (rateLimited and unavailable are retried by jobs).",
				Effect: connectors.EffectWrite,
				Args: json.RawMessage(`{"type":"object","properties":{
  "operation":{"type":"string","description":"The social.publishing operation, e.g. post.create"},
  "times":{"type":"integer","minimum":1,"description":"How many calls fail; once when left out"},
  "kind":{"type":"string","enum":["auth","notFound","conflict","invalid","rateLimited","unavailable","notSupported"],"description":"The error code; unavailable when left out"}},"required":["operation"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"operation":"post.create","times":2,"kind":"rateLimited"}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors: []string{connectors.CodeInvalid},
			},
			{
				ID: "insights", Title: "Set a day's insights", Description: "Sets the connection's account's followers, reach, impressions, engagements and profile views for a day, which account.insights then gives. A count left out stays as it was.",
				Effect: connectors.EffectWrite,
				Args: json.RawMessage(`{"type":"object","properties":{
  "day":{"type":"string","description":"The day, 2006-01-02"},
  "followers":{"type":"integer","description":"Followers at the end of the day"},
  "reach":{"type":"integer","description":"Accounts reached"},
  "impressions":{"type":"integer","description":"Impressions"},
  "engagements":{"type":"integer","description":"Engagements"},
  "profileViews":{"type":"integer","description":"Profile views"}},"required":["day"]}`),
				Result:   json.RawMessage(`{"type":"object","properties":{"day":{"type":"string","description":"The day"},"followers":{"type":"integer","description":"Followers"},"reach":{"type":"integer","description":"Reach"},"impressions":{"type":"integer","description":"Impressions"},"engagements":{"type":"integer","description":"Engagements"},"profileViews":{"type":"integer","description":"Profile views"}},"required":["day"]}`),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"day":"2026-12-01","followers":1200,"reach":3400}`), Result: json.RawMessage(`{"day":"2026-12-01","followers":1200,"reach":3400}`)}},
				Errors:   []string{connectors.CodeInvalid},
			},
			{
				ID: "state", Title: "Show the state", Description: "The network's posts, newest first, with who published them, their counts and whether they are gone, and the faults still to happen.",
				Effect: connectors.EffectRead, Args: json.RawMessage(`{"type":"object","properties":{}}`),
				Result: json.RawMessage(`{"type":"object","properties":{
  "posts":{"type":"array","description":"The posts, newest first","items":{"type":"object","properties":{
    "post":` + social.PostSchema + `,
    "by":{"type":"string","description":"The handle that published it"},
    "metrics":` + social.MetricsSchema + `,
    "gone":{"type":"string","description":"deleted or takenDown when it is gone"}},"required":["post","by","metrics"]}},
  "faults":{"type":"array","description":"Faults still to happen","items":{"type":"object","properties":{"operation":{"type":"string","description":"The operation"},"times":{"type":"integer","description":"Calls left to fail"},"kind":{"type":"string","description":"The error code"}},"required":["operation"]}}},"required":["posts","faults"]}`),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"posts":[],"faults":[]}`)}},
			},
		},
	}
}

// Contribute registers the test server's type and control contract.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, TypeID, []connectors.Contract{ControlContract()}, []connectors.Type{Type()})
}

// Server holds every network in this process.
type Server struct {
	mu       sync.Mutex
	networks map[string]*network
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// New makes an empty test server.
func New() *Server { return &Server{networks: map[string]*network{}} }

// Default is the test server the builtin adapter serves.
var Default = New()

type counts struct{ likes, reposts, replies, quotes, impressions, clicks int }

type stored struct {
	post   social.Post
	by     string
	counts counts
	gone   string
}

type fault struct {
	kind  string
	times int
}

type network struct {
	name   string
	posts  []*stored // oldest first
	keys   map[string]*stored
	faults map[string]*fault
	next   int
	// insights[handle][day] are the days account.insights gives.
	insights map[string]map[string]*social.InsightDay
}

func (s *Server) network(tenant uint64, name string) *network {
	k := fmt.Sprintf("%d/%s", tenant, name)
	n := s.networks[k]
	if n == nil {
		n = &network{name: name, keys: map[string]*stored{}, faults: map[string]*fault{}, insights: map[string]map[string]*social.InsightDay{}}
		s.networks[k] = n
	}
	return n
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (n *network) find(id string) *stored {
	for _, p := range n.posts {
		if p.post.ID == id {
			return p
		}
	}
	return nil
}

// Impl is the adapter implementation of the test server's type.
func (s *Server) Impl() adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		var st struct {
			Network, Handle, Name string
			MaxLength, MaxImages  int
		}
		_ = json.Unmarshal(conn.Settings, &st)
		if st.Network == "" {
			st.Network = conn.ID
		}
		if st.Handle == "" {
			st.Handle = conn.ID
		}
		if st.MaxLength <= 0 {
			st.MaxLength = 300
		}
		if st.MaxImages <= 0 {
			st.MaxImages = 4
		}
		return &session{s: s, tenant: ctx.Tenant(), network: st.Network, handle: strings.TrimPrefix(st.Handle, "@"), name: st.Name, maxLength: st.MaxLength, maxImages: st.MaxImages}, nil
	}}
}

// Options are adapter options serving only the test server, for tests.
func (s *Server) Options(name string) adapter.Options {
	return adapter.Options{Name: name, Types: []connectors.Type{Type()}, Contracts: []connectors.Contract{social.Contract(), ControlContract()}, Impls: []adapter.Impl{s.Impl()}}
}

type session struct {
	s                    *Server
	tenant               uint64
	network, handle      string
	name                 string
	maxLength, maxImages int
}

func (x *session) Close() error { return nil }

func errf(code, format string, args ...any) error { return connectors.Errorf(code, format, args...) }

func (x *session) profile() string {
	return "https://" + x.network + ".socialtest.invalid/@" + x.handle
}

func (x *session) metrics(p *stored) social.Metrics {
	c := p.counts
	return social.Metrics{ID: p.post.ID, Likes: &c.likes, Reposts: &c.reposts, Replies: &c.replies, Quotes: &c.quotes, Impressions: &c.impressions, Clicks: &c.clicks, At: x.s.now().Format(time.RFC3339)}
}

var imageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// MaxImageBytes is the largest image the test server takes, as Bluesky's.
const MaxImageBytes = 1_000_000

func (x *session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()
	n := x.s.network(x.tenant, x.network)
	if ctx.Contract == ControlRef {
		return x.control(n, op, args)
	}
	if f := n.faults[op]; f != nil && f.times > 0 {
		f.times--
		if f.times == 0 {
			delete(n.faults, op)
		}
		return nil, errf(f.kind, "the test server failed %s as asked", op)
	}
	if op == "account.insights" {
		days, err := social.InsightRange(args)
		if err != nil {
			return nil, err
		}
		out := social.Insights{Days: []social.InsightDay{}}
		for _, d := range days {
			if v := n.insights[x.handle][d]; v != nil {
				out.Days = append(out.Days, *v)
			}
		}
		return json.Marshal(out)
	}
	var in struct {
		Key    string         `json:"key"`
		Text   string         `json:"text"`
		Images []social.Image `json:"images"`
		ID     string         `json:"id"`
		IDs    []string       `json:"ids"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, errf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
	}
	switch op {
	case "check":
		return json.RawMessage(`{"ok":true}`), nil
	case "account.check":
		return json.Marshal(social.Account{Network: "socialtest", Handle: x.handle, Name: x.name, URL: x.profile(), MaxLength: x.maxLength, MaxImages: x.maxImages})
	case "post.create":
		if in.Key == "" {
			return nil, errf(connectors.CodeInvalid, "a post needs a key")
		}
		if p := n.keys[in.Key]; p != nil {
			return json.Marshal(p.post)
		}
		if strings.TrimSpace(in.Text) == "" && len(in.Images) == 0 {
			return nil, errf(connectors.CodeInvalid, "a post needs text or an image")
		}
		if l := utf8.RuneCountInString(in.Text); l > x.maxLength {
			return nil, errf(connectors.CodeInvalid, "the text is %d characters; the network takes at most %d", l, x.maxLength)
		}
		if len(in.Images) > x.maxImages {
			return nil, errf(connectors.CodeInvalid, "a post may carry at most %d images, not %d", x.maxImages, len(in.Images))
		}
		for i, im := range in.Images {
			if !imageTypes[im.ContentType] {
				return nil, errf(connectors.CodeInvalid, "image %d is %q; the network takes PNG, JPEG, GIF or WebP", i+1, im.ContentType)
			}
			b, err := base64.StdEncoding.DecodeString(im.Data)
			if err != nil || len(b) == 0 {
				return nil, errf(connectors.CodeInvalid, "image %d is not base64 content", i+1)
			}
			if len(b) > MaxImageBytes {
				return nil, errf(connectors.CodeInvalid, "image %d is %d bytes; the network takes at most %d", i+1, len(b), MaxImageBytes)
			}
		}
		n.next++
		id := fmt.Sprintf("p-%d", n.next)
		post := social.Post{ID: id, URL: x.profile() + "/" + id, Key: in.Key, Text: in.Text, Posted: x.s.now().Format(time.RFC3339)}
		for i, im := range in.Images {
			post.Images = append(post.Images, social.PostedImage{URL: fmt.Sprintf("%s/%s/image/%d", x.profile(), id, i+1), Alt: im.Alt})
		}
		p := &stored{post: post, by: x.handle}
		n.posts = append(n.posts, p)
		n.keys[in.Key] = p
		return json.Marshal(post)
	case "post.delete":
		if in.ID == "" {
			return nil, errf(connectors.CodeInvalid, "post.delete needs an id")
		}
		p := n.find(in.ID)
		if p == nil || p.gone != "" {
			return json.RawMessage(`{"deleted":false}`), nil
		}
		if p.by != x.handle {
			return nil, errf(connectors.CodeInvalid, "post %s is not this account's", in.ID)
		}
		p.gone = "deleted"
		return json.RawMessage(`{"deleted":true}`), nil
	case "post.metrics":
		if len(in.IDs) == 0 || len(in.IDs) > social.MaxMetricsIDs {
			return nil, errf(connectors.CodeInvalid, "post.metrics takes 1 to %d ids, not %d", social.MaxMetricsIDs, len(in.IDs))
		}
		out := struct {
			Metrics []social.Metrics `json:"metrics"`
			Missing []string         `json:"missing,omitempty"`
		}{Metrics: []social.Metrics{}}
		for _, id := range in.IDs {
			if p := n.find(id); p != nil && p.gone == "" {
				out.Metrics = append(out.Metrics, x.metrics(p))
			} else {
				out.Missing = append(out.Missing, id)
			}
		}
		return json.Marshal(out)
	}
	return nil, errf(connectors.CodeNotSupported, "the test server has no operation %s", op)
}

func (x *session) control(n *network, op string, args json.RawMessage) (json.RawMessage, error) {
	var in struct {
		ID                                                   string `json:"id"`
		Likes, Reposts, Replies, Quotes, Impressions, Clicks int
		Operation                                            string `json:"operation"`
		Times                                                int    `json:"times"`
		Kind                                                 string `json:"kind"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, errf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
	}
	switch op {
	case "insights":
		var v social.InsightDay
		_ = json.Unmarshal(args, &v)
		if _, err := time.Parse(time.DateOnly, v.Day); err != nil {
			return nil, errf(connectors.CodeInvalid, "day is a day like 2026-12-01")
		}
		days := n.insights[x.handle]
		if days == nil {
			days = map[string]*social.InsightDay{}
			n.insights[x.handle] = days
		}
		d := days[v.Day]
		if d == nil {
			d = &social.InsightDay{Day: v.Day}
			days[v.Day] = d
		}
		for _, f := range []struct {
			to   **int
			from *int
		}{{&d.Followers, v.Followers}, {&d.Reach, v.Reach}, {&d.Impressions, v.Impressions}, {&d.Engagements, v.Engagements}, {&d.ProfileViews, v.ProfileViews}} {
			if f.from != nil {
				n := *f.from
				*f.to = &n
			}
		}
		return json.Marshal(d)
	case "engage":
		p := n.find(in.ID)
		if p == nil || p.gone != "" {
			return nil, errf(connectors.CodeNotFound, "there is no post %q", in.ID)
		}
		c := &p.counts
		c.likes += in.Likes
		c.reposts += in.Reposts
		c.replies += in.Replies
		c.quotes += in.Quotes
		c.impressions += in.Impressions
		c.clicks += in.Clicks
		return json.Marshal(x.metrics(p))
	case "takeDown":
		p := n.find(in.ID)
		if p == nil {
			return nil, errf(connectors.CodeNotFound, "there is no post %q", in.ID)
		}
		p.gone = "takenDown"
		return json.RawMessage(`{"ok":true}`), nil
	case "fail":
		if in.Operation == "" {
			return nil, errf(connectors.CodeInvalid, "fail needs an operation")
		}
		if in.Kind == "" {
			in.Kind = connectors.CodeUnavailable
		}
		n.faults[in.Operation] = &fault{kind: in.Kind, times: max(in.Times, 1)}
		return json.RawMessage(`{"ok":true}`), nil
	case "state":
		type item struct {
			Post    social.Post    `json:"post"`
			By      string         `json:"by"`
			Metrics social.Metrics `json:"metrics"`
			Gone    string         `json:"gone,omitempty"`
		}
		type f struct {
			Operation string `json:"operation"`
			Times     int    `json:"times"`
			Kind      string `json:"kind"`
		}
		out := struct {
			Posts  []item `json:"posts"`
			Faults []f    `json:"faults"`
		}{Posts: []item{}, Faults: []f{}}
		for i := len(n.posts) - 1; i >= 0; i-- {
			p := n.posts[i]
			out.Posts = append(out.Posts, item{Post: p.post, By: p.by, Metrics: x.metrics(p), Gone: p.gone})
		}
		for op, ft := range n.faults {
			out.Faults = append(out.Faults, f{Operation: op, Times: ft.times, Kind: ft.kind})
		}
		sort.Slice(out.Faults, func(i, j int) bool { return out.Faults[i].Operation < out.Faults[j].Operation })
		return json.Marshal(out)
	}
	return nil, errf(connectors.CodeNotSupported, "the test server's control has no operation %s", op)
}
