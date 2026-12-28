package exa_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/web/search"
	"github.com/SgtFlame/foundation/backend/features/web/search/contracttest"
	"github.com/SgtFlame/foundation/backend/features/web/search/exa"
	"github.com/SgtFlame/foundation/backend/features/web/search/exa/exasim"
)

func open(t *testing.T, sim *exasim.Simulator, settings string) contracttest.Caller {
	t.Helper()
	ctx := adapter.Context{Context: context.Background(), Contract: search.ContractRef, Args: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: 1}}}
	sess, err := exa.Impl(sim.Options()).Open(ctx, adapter.Connection{ID: "c1", Type: exa.TypeID, Tenant: 1, Settings: json.RawMessage(settings)})
	if err != nil {
		t.Fatal(err)
	}
	return func(op string, args any) (json.RawMessage, error) {
		raw, _ := json.Marshal(args)
		return sess.Call(ctx, op, raw)
	}
}

func TestContractSuite(t *testing.T) {
	sim := exasim.New()
	defer sim.Close()
	contracttest.Run(t, open(t, sim, sim.Settings()), contracttest.Options{
		Query: "Northwind Pallet Mover X2", Site: "northwind.example", Since: "2026-10-01", Similar: "https://northwind.example/",
		Supports: search.ProfileOf(exa.TypeID).Supports,
	})
}

func TestMetadata(t *testing.T) {
	if probs := connectors.CheckType(exa.Type(), func(ref string) (connectors.Contract, bool) {
		return search.Contract(), ref == search.ContractRef
	}); len(probs) > 0 {
		t.Fatal(probs)
	}
}

// What is sent, what comes back and what it cost.
func TestMapping(t *testing.T) {
	sim := exasim.New()
	defer sim.Close()
	call := open(t, sim, `{"apiKey":"`+exasim.Key+`","kind":"lite"}`)
	raw, err := call("search", map[string]any{"query": "Northwind robots site:northwind.example", "limit": 12, "recency": "month", "since": "2026-01-01", "sites": []string{"www.northwind.example"}, "category": "news"})
	if err != nil {
		t.Fatal(err)
	}
	var sent exa.SearchRequest
	_ = json.Unmarshal([]byte(sim.Requests()[0].Body), &sent)
	if sent.Type != "lite" || sent.NumResults != 12 || sent.StartPublishedDate != "2026-11-12T12:00:00Z" || strings.Join(sent.IncludeDomains, " ") != "northwind.example *.northwind.example" ||
		sent.Category != "news" || sent.Contents.Highlights == nil || sent.Contents.Text != nil {
		t.Fatalf("sent %s", sim.Requests()[0].Body)
	}
	var r search.Results
	_ = json.Unmarshal(raw, &r)
	if len(r.Results) != 1 || r.Results[0].Published != "2026-11-20T09:00:00Z" || r.Results[0].Snippet == "" || r.CostMicros != 6000 || r.Currency != "USD" ||
		len(r.Notices) != 1 || !strings.Contains(r.Notices[0], "includeDomains") {
		t.Fatalf("%s", raw)
	}

	// contents none keeps a snippet and gives no passages
	raw, _ = call("search", map[string]any{"query": "Northwind robots", "contents": "none"})
	r = search.Results{}
	_ = json.Unmarshal(raw, &r)
	if len(r.Results) == 0 || r.Results[0].Snippet == "" || r.Results[0].Highlights != nil {
		t.Fatalf("none: %s", raw)
	}

	// similar never uses the deprecated endpoint, and leaves the page's site out
	raw, err = call("similar", map[string]any{"url": "https://northwind.example/"})
	if err != nil || strings.Contains(string(raw), "https://northwind.example") || !strings.Contains(string(raw), `"costMicros":5000`) {
		t.Fatalf("similar: %s %v", raw, err)
	}
	raw, err = call("similar", map[string]any{"url": "https://nowhere.example/"})
	if err != nil || !strings.Contains(string(raw), "cannot read") {
		t.Fatalf("similar to nothing: %s %v", raw, err)
	}
	for _, q := range sim.Requests() {
		if q.Path != "/search" && q.Path != "/contents" {
			t.Fatal(q.Path)
		}
	}
	if _, err := call("check", map[string]any{}); err != nil {
		t.Fatal(err)
	}
}

// What Exa cannot do is refused before it is asked, and its failures have
// the contract's codes.
func TestRefusals(t *testing.T) {
	sim := exasim.New()
	defer sim.Close()
	call := open(t, sim, sim.Settings())
	for _, args := range []map[string]any{
		{"query": "x", "lang": "sv"},
		{"query": "x", "category": "company", "recency": "week"},
		{"query": "x", "category": "people", "until": "2026-01-01"},
		{"query": "x", "category": "people", "excludeSites": []string{"a.example"}},
	} {
		if _, err := call("search", args); contracttest.Code(err) != connectors.CodeNotSupported {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if len(sim.Requests()) != 0 {
		t.Fatal("Exa was asked for what it cannot do")
	}
	for _, f := range []struct {
		status    int
		tag, code string
	}{
		{401, "INVALID_API_KEY", connectors.CodeAuth}, {402, "NO_MORE_CREDITS", connectors.CodeRefused}, {403, "PROHIBITED_CONTENT", connectors.CodeRefused},
		{403, "FEATURE_DISABLED", connectors.CodeAuth}, {429, "RATE_LIMIT_EXCEEDED", connectors.CodeRateLimited}, {503, "SERVICE_OVERLOADED", connectors.CodeUnavailable}, {400, "INVALID_REQUEST_BODY", connectors.CodeInvalid},
	} {
		sim.Fail(f.status, f.tag, "no")
		if _, err := call("search", map[string]any{"query": "x"}); contracttest.Code(err) != f.code {
			t.Fatalf("%d %s: %v", f.status, f.tag, err)
		}
	}
	if _, err := open(t, sim, `{"apiKey":"wrong"}`)("check", map[string]any{}); contracttest.Code(err) != connectors.CodeAuth {
		t.Fatalf("a wrong key: %v", err)
	}
}
