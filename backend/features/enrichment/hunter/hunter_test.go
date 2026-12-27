package hunter_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/enrichment"
	"github.com/SgtFlame/foundation/backend/features/enrichment/contracttest"
	"github.com/SgtFlame/foundation/backend/features/enrichment/hunter"
	"github.com/SgtFlame/foundation/backend/features/enrichment/hunter/huntersim"
)

func ctx() adapter.Context {
	return adapter.Context{Context: context.Background(), Contract: enrichment.ContractRef, Args: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: 1}}}
}

func open(t *testing.T, o hunter.Options, settings string) contracttest.Caller {
	t.Helper()
	sess, err := hunter.Impl(o).Open(ctx(), adapter.Connection{ID: "c1", Type: hunter.TypeID, Tenant: 1, Settings: json.RawMessage(settings)})
	if err != nil {
		t.Fatal(err)
	}
	return func(op string, args any) (json.RawMessage, error) {
		raw, _ := json.Marshal(args)
		c := ctx()
		c.Operation = op
		return sess.Call(c, op, raw)
	}
}

func TestContractSuite(t *testing.T) {
	sim := huntersim.New()
	defer sim.Close()
	contracttest.Run(t, open(t, sim.Options(), sim.Settings()), contracttest.Options{
		Email: "dana@ledgerly.test", Name: "Dana Reyes", Domain: "ledgerly.test",
		UnknownEmail: "nobody@elsewhere.test", UnknownDomain: "elsewhere.test",
		Valid: "dana@ledgerly.test", Invalid: "ghost@ledgerly.test",
	})
}

func TestMetadata(t *testing.T) {
	if probs := connectors.CheckType(hunter.Type(), func(ref string) (connectors.Contract, bool) {
		return enrichment.Contract(), ref == enrichment.ContractRef
	}); len(probs) > 0 {
		t.Fatal(probs)
	}
}

func TestMapping(t *testing.T) {
	sim := huntersim.New()
	defer sim.Close()
	type lookup struct {
		op     string
		status int
	}
	var mu sync.Mutex
	var seen []lookup
	o := sim.Options()
	o.Meter = func() enrichment.Meter {
		return func(_ context.Context, provider, op string, status int, _ time.Time) {
			mu.Lock()
			seen = append(seen, lookup{op, status})
			mu.Unlock()
		}
	}
	call := open(t, o, sim.Settings())

	var p enrichment.PersonResult
	raw, err := call("person.enrich", map[string]any{"key": "p1", "email": "Dana@Ledgerly.test"})
	if err != nil || json.Unmarshal(raw, &p) != nil {
		t.Fatal(err)
	}
	if pp := p.Person; pp.Title != "Head of Growth" || pp.Seniority != "director" || pp.Department != "marketing" ||
		pp.LinkedinURL != "https://www.linkedin.com/in/dana-reyes-ledgerly" || pp.Location != "Denver, Colorado, United States" || pp.Company.Name != "Ledgerly" || p.Cost != 1 ||
		pp.Profiles != (enrichment.Profiles{XURL: "https://x.com/danareyes", GithubURL: "https://github.com/dreyes", FacebookURL: "https://www.facebook.com/100004212345678"}) {
		t.Fatalf("person: %s", raw)
	}
	raw, _ = call("person.enrich", map[string]any{"key": "p2", "linkedinUrl": "https://www.linkedin.com/in/dana-reyes-ledgerly/"})
	if !strings.Contains(string(raw), `"found":true`) {
		t.Fatalf("by LinkedIn: %s", raw)
	}
	raw, _ = call("person.enrich", map[string]any{"key": "p3", "name": "Sam Ito", "domain": "https://www.ledgerly.test/about"})
	if !strings.Contains(string(raw), `"email":"sam@ledgerly.test"`) || !strings.Contains(string(raw), `"title":"CTO"`) {
		t.Fatalf("by name: %s", raw)
	}
	raw, _ = call("person.enrich", map[string]any{"key": "p4", "email": "claimed@ledgerly.test"})
	if string(raw) != `{"found":false,"confidence":0,"cost":0}` {
		t.Fatalf("claimed: %s", raw)
	}

	var c enrichment.CompanyResult
	raw, _ = call("company.enrich", map[string]any{"key": "c1", "domain": "ledgerly.test"})
	_ = json.Unmarshal(raw, &c)
	if cc := c.Company; cc.Size != "11-50" || cc.Employees != 34 || cc.Industry != "Accounting software" || cc.Founded != 2019 || cc.LinkedinURL != "https://www.linkedin.com/company/ledgerly" ||
		cc.Profiles != (enrichment.Profiles{XURL: "https://x.com/ledgerlyhq", FacebookURL: "https://www.facebook.com/ledgerly", InstagramURL: "https://www.instagram.com/ledgerly"}) {
		t.Fatalf("company: %s", raw)
	}

	for email, want := range map[string]string{"x@catchall.test": "catchAll", "someone@gmail.com": "webmail", "a@mailinator.com": "disposable", "a@nowhere.test": "unknown", "not an email": "invalid"} {
		var v enrichment.Verification
		raw, err := call("email.verify", map[string]any{"key": "v-" + email, "email": email})
		if err != nil || json.Unmarshal(raw, &v) != nil || v.Status != want {
			t.Fatalf("verify %s: %s %v", email, raw, err)
		}
	}

	sim.Pending("dana@ledgerly.test", 1)
	if _, err := call("email.verify", map[string]any{"key": "v-p", "email": "dana@ledgerly.test"}); contracttest.Code(err) != connectors.CodeUnavailable {
		t.Fatalf("202: %v", err)
	}
	raw, err = call("email.verify", map[string]any{"key": "v-p", "email": "dana@ledgerly.test"})
	if err != nil || !strings.Contains(string(raw), `"valid"`) {
		t.Fatalf("after 202: %s %v", raw, err)
	}

	sim.Throttle(true)
	if _, err := call("company.enrich", map[string]any{"key": "c9", "domain": "ledgerly.test"}); contracttest.Code(err) != connectors.CodeRateLimited {
		t.Fatalf("throttled: %v", err)
	}
	sim.Throttle(false)

	bad := open(t, sim.Options(), `{"apiKey":"wrong"}`)
	if _, err := bad("check", map[string]any{}); contracttest.Code(err) != connectors.CodeAuth {
		t.Fatalf("bad key: %v", err)
	}

	// Every request was counted, a repeat under the same key asked nothing.
	n := len(sim.Requests())
	call("person.enrich", map[string]any{"key": "p1", "email": "dana@ledgerly.test"})
	if len(sim.Requests()) != n {
		t.Fatal("a repeated key asked Hunter again")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) == 0 || seen[0] != (lookup{"person.enrich", 200}) {
		t.Fatalf("metered: %v", seen)
	}
	for _, r := range sim.Requests() {
		if strings.Contains(r, "api_key") {
			t.Fatalf("the key went in a URL: %s", r)
		}
	}
}
