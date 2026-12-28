package search_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/SgtFlame/foundation/backend/features/web/search"
	"github.com/SgtFlame/foundation/backend/features/web/search/searchtest"
)

func TestMetadata(t *testing.T) {
	for _, c := range []connectors.Contract{search.Contract(), searchtest.ControlContract()} {
		if p := connectors.CheckContract(c); len(p) > 0 {
			t.Fatal(c.ID, p)
		}
	}
}

func TestNormalize(t *testing.T) {
	a, err := search.Normalize(search.Args{Query: "  pallet   robots ", Sites: []string{"https://www.B.example/x", "a.example:8080", "b.example"}, Since: "2026-11-01"})
	if err != nil || a.Query != "pallet robots" || a.Limit != search.DefaultLimit || a.Contents != search.ContentsHighlights ||
		strings.Join(a.Sites, ",") != "a.example,b.example" {
		t.Fatalf("%+v %v", a, err)
	}
	for _, bad := range []search.Args{{}, {Query: "x", Recency: "hour"}, {Query: "x", Sites: []string{"localhost"}}, {Query: "x", Since: "2026-12-02", Until: "2026-12-01"}, {Query: strings.Repeat("x", search.MaxQuery+1)}} {
		if _, err := search.Normalize(bad); err == nil {
			t.Fatalf("%+v was accepted", bad)
		}
	}
	if a, _ := search.Normalize(search.Args{Query: "x", Limit: 99}); a.Limit != search.MaxLimit {
		t.Fatal(a.Limit)
	}
	if !search.OnSite("https://news.b.example/a", "b.example") || search.OnSite("https://notb.example/", "b.example") {
		t.Fatal("OnSite")
	}
}

// settings answer config.Read with a value per section.
type settings map[string]any

func (s settings) Resolved(_ features.ServiceArgs, section string) (json.RawMessage, error) {
	return json.Marshal(s[section])
}

type charge struct {
	provider, op, feature string
	cost                  int64
}

// A search goes over the bus to the test server on the default
// connection, is metered with its price under the web-search feature,
// and the same search again comes from the cache unmetered; the tool
// cites every page as outside content; with no connection web search is refused.
func TestSearchOverTheBus(t *testing.T) {
	reg := extensions.NewRegistry()
	reg.Declare(connectors.Contracts, connectors.Types, cognition.Nodes, tools.Tools)
	search.Contribute(reg)
	searchtest.Contribute(reg)
	var mu sync.Mutex
	var charges []charge
	conn := "c1"
	var warned []int
	set := settings{search.SettingsID: search.DefaultSettings, "ai.policy": aisettings.Policy{}}
	var d search.Deps
	search.ContributeNodes(reg, func() search.Deps { return d })

	srv := natsd.StartTest(t)
	r := connectors.NewRegistry(reg, srv.JS())
	t.Cleanup(r.Close)
	types := connectors.ConnectionsFunc(func(_ features.ServiceArgs, c string) (string, error) {
		if c != "c1" {
			return "", errors.New("no such connection")
		}
		return searchtest.TypeID, nil
	})
	d = search.Deps{
		Connectors: connectors.Deps{Registry: r, Dispatcher: &connectors.Dispatcher{NC: srv.Conn(), Registry: r, Connections: types, Timeout: 10 * time.Second}},
		Cache:      search.Memory(time.Hour),
		Meter: func(ctx context.Context, provider, op string, status int, start time.Time, cost int64, currency string) {
			mu.Lock()
			defer mu.Unlock()
			_, m, _ := features.CallFrom(ctx)
			charges = append(charges, charge{provider, op, m.Feature, cost})
		},
		Default: func(features.ServiceArgs) string { return conn },
		Config:  set,
		Budget:  search.KVBudget(func(context.Context, uint64) (jetstream.JetStream, error) { return srv.JS(), nil }),
		Warn:    func(_ context.Context, _ uint64, _ string, used, limit int) { warned = append(warned, used) },
	}
	s := searchtest.New()
	s.Now = func() time.Time { return time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC) }
	o := s.Options("websearch")
	o.Resolve = func(_ context.Context, tenant uint64, typ, connection string) (adapter.Connection, error) {
		return adapter.Connection{ID: connection, Type: typ, Tenant: tenant, Settings: json.RawMessage(`{}`)}, nil
	}
	nc, err := srv.Connect("adapter")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = adapter.Serve(ctx, nc, o); close(done) }()
	t.Cleanup(func() { cancel(); <-done; nc.Close() })

	sa := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 7, TenantID: 1}}
	a := search.Args{Query: "Northwind Series C", Sites: []string{"northwind.example"}}
	var res search.Results
	var e *connectors.Error
	deadline := time.Now().Add(5 * time.Second)
	for {
		res, e = search.Search(sa, d, "", a)
		if e == nil || time.Now().After(deadline) || e.Code != connectors.CodeUnavailable {
			break
		}
		time.Sleep(100 * time.Millisecond) // until the adapter is online
	}
	if e != nil || len(res.Results) != 1 || res.Cached || res.Provider != searchtest.TypeID {
		t.Fatalf("%+v %v", res, e)
	}
	again, e := search.Search(sa, d, "", search.Args{Query: " Northwind  Series C", Sites: []string{"www.northwind.example"}})
	if e != nil || !again.Cached || again.SearchID != res.SearchID {
		t.Fatalf("not from the cache: %+v %v", again, e)
	}
	if len(charges) != 1 || charges[0] != (charge{searchtest.TypeID, "search", search.Feature, searchtest.CostMicros}) {
		t.Fatalf("%+v", charges)
	}
	if n := len(s.Calls(1, "c1")); n != 1 {
		t.Fatalf("%d calls reached the server", n)
	}

	var tool tools.Tool
	for _, x := range tools.Tools.All(reg) {
		if x.ID == search.ToolID {
			tool = x
		}
	}
	if tool.Effect != tools.EffectExternal {
		t.Fatalf("the tool's effect is %q", tool.Effect)
	}
	out, err := tool.Run(tools.Call{ServiceArgs: sa, Name: search.ToolID, Args: json.RawMessage(`{"query":"Northwind Pallet Mover X2","recency":"month"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Segments) == 0 || out.Segments[0].Location.Link == "" || out.Segments[0].Class != "public" || !strings.Contains(out.Segments[0].Title, "2026-11") ||
		!strings.Contains(out.Content["note"].(string), "never") || !strings.HasPrefix(out.Summary, "Found ") {
		t.Fatalf("%+v", out)
	}

	// An unknown connection is refused by the bus.
	_, e = search.Similar(sa, d, "c9", search.SimilarArgs{URL: "https://northwind.example/"})
	if e == nil {
		t.Fatal("an unknown connection was searched")
	}
	// What the settings, the round and the day allow (forge 67c): each
	// refusal says why, and none reaches the provider or is counted
	reached := len(s.Calls(1, "c1"))
	refusedWith := func(sa features.ServiceArgs, query, why string) {
		t.Helper()
		if _, e := search.Search(sa, d, "", search.Args{Query: query}); e == nil || e.Code != connectors.CodeRefused || !strings.Contains(e.Message, why) {
			t.Fatalf("%s: %v", why, e)
		}
	}
	in := func(mode string) features.ServiceArgs {
		x := sa
		x.Ctx = retrieval.WithScope(sa.Context(), retrieval.Scope{Mode: mode})
		return x
	}
	refusedWith(in("default"), "robots", "chat mode")
	if tool.Offered(in("default")) || !tool.Offered(in("research")) || !tool.Offered(sa) {
		t.Fatal("the tool is offered in the wrong modes")
	}
	holding := func(c dataclass.Class) features.ServiceArgs {
		x := sa
		ctx, _ := dataclass.With(dataclass.Around(sa.Context(), dataclass.Of(c)))
		x.Ctx = ctx
		return x
	}
	refusedWith(holding(dataclass.MNPI), "robots", "mnpi")
	refusedWith(holding(dataclass.Confidential), "robots", "confidential")
	set["ai.policy"] = aisettings.Policy{Rules: []aisettings.Rule{{Class: dataclass.Confidential, WebSearch: true}, {Class: dataclass.Closed, WebSearch: true}}}
	refusedWith(holding(dataclass.MNPI), "robots", "mnpi")
	refusedWith(holding(dataclass.Closed), "robots", "closed to AI")
	if n := len(s.Calls(1, "c1")); n != reached {
		t.Fatalf("%d refused searches reached the provider", n-reached)
	}
	if _, e := search.Search(holding(dataclass.Confidential), d, "", search.Args{Query: "robots"}); e != nil {
		t.Fatal("a class the policy allows:", e)
	}

	// Person 8 has three searches of a tenant's ten; what the cache answers
	// and what the provider refuses costs none of them
	limits := search.DefaultSettings
	limits.PerPersonDaily = 3
	set[search.SettingsID] = limits
	sam := sa
	sam.Principal.UserID = 8
	if _, e := search.Similar(sam, d, "c9", search.SimilarArgs{URL: "https://northwind.example/"}); e == nil {
		t.Fatal("an unknown connection was searched")
	}
	for _, q := range []string{"pallet", "pallet", "conveyor", "warehouse"} {
		if _, e := search.Search(sam, d, "", search.Args{Query: q}); e != nil {
			t.Fatal(q, e)
		}
	}
	refusedWith(sam, "forklift", "your 3 web searches for today")
	if _, e := search.Search(sam, d, "", search.Args{Query: "pallet"}); e != nil {
		t.Fatal("the cache answers past the budget:", e)
	}
	// Six so far in the tenant: two of person 7's, one in confidential work
	// and Sam's three. The eighth of ten is told once
	limits.TenantDaily, limits.PerPersonDaily = 10, 100
	set[search.SettingsID] = limits
	for _, q := range []string{"a1", "a2", "a3", "a4"} {
		if _, e := search.Search(sa, d, "", search.Args{Query: q}); e != nil {
			t.Fatal(q, e)
		}
	}
	refusedWith(sa, "a5", "the tenant's 10 web searches")
	if len(warned) != 1 || warned[0] != 8 {
		t.Fatalf("the Owners were told at %v", warned)
	}
	limits.CacheMinutes = 0
	set[search.SettingsID] = limits
	refusedWith(sa, "a1", "the tenant's 10")

	// Answers from Google (forge 67d) are held to the same rules and days
	google := extensions.NewRegistry()
	search.ContributeGoogle(google, func() search.Deps { return d })
	provider := conversation.ContextProviders.All(google)[0]
	if settle, err := provider.Answers(in("research")); settle != nil || err != nil {
		t.Fatal("Google answers while the tenant has them off", err)
	}
	limits.Google, limits.TenantDaily, limits.PerPersonDaily = true, 100, 100
	set[search.SettingsID] = limits
	if settle, err := provider.Answers(in("default")); settle != nil || err != nil {
		t.Fatal("Google answers in a mode that may not search", err)
	}
	if _, err := provider.Answers(holding(dataclass.MNPI)); err == nil || !strings.Contains(err.Error(), "mnpi") {
		t.Fatal(err)
	}
	pat := in("research")
	pat.Principal.UserID = 9
	answer := func() func(int) {
		t.Helper()
		settle, err := provider.Answers(pat)
		if err != nil || settle == nil {
			t.Fatal(settle == nil, err)
		}
		return settle
	}
	answer()(0) // it searched nothing, so nothing is counted
	answer()(4) // each search it made is, past the limit too
	limits.PerPersonDaily = 5
	set[search.SettingsID] = limits
	answer()(3)
	if _, err := provider.Answers(pat); err == nil || !strings.Contains(err.Error(), "your 5 web searches") {
		t.Fatal(err)
	}
	limits.PerPersonDaily = 8
	set[search.SettingsID] = limits
	answer()(1)
	if _, err := provider.Answers(pat); err == nil {
		t.Fatal("the four, three and one were not all counted")
	}

	conn = ""
	if _, e := search.Search(sa, d, "", a); e == nil || e.Code != connectors.CodeRefused {
		t.Fatalf("with no connection: %v", e)
	}
}
