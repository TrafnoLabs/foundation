package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
)

// Who may search the web, and how much (forge 67c). A search leaves the
// tenant and costs money, so each one is checked where it is made (Search
// and Similar), whoever asks: the web.search action, the chat mode it is
// made in, the data classes of what the work has read, and the day's
// budgets.

// Action is what a principal needs to search the web: Editors and above
// hold it; an agent only by a grant (RoleSearcher), an app by a role of its
// manifest that names it.
const Action = "web.search"

// Group is the access group of the tenant's web search connections, which
// RoleSearcher reaches and no others.
const Group = "search"

// RoleSearcher is the contributed role for one who may search the web and
// nothing else, such as an agent.
const RoleSearcher uint64 = 150

// ContributeAccess declares the web resource type and the Web searcher
// role.
func ContributeAccess(reg *extensions.Registry) {
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "web", Source: source, Order: 72}, Title: "The web", Parent: "tenant",
		Actions: []authz.Action{{Name: "search", Title: "Search the web on the tenant's search provider", Class: authz.ClassExecute}},
	})
	authz.ContributedRoles.Register(reg, authz.ContributedRole{Descriptor: extensions.Descriptor{ID: "web.searcher", Source: source, Order: int(RoleSearcher)}, Role: authz.Role{
		ID: RoleSearcher, Name: "Web searcher", Scope: authz.OnTenant,
		Description: "Searches the web on the tenant's search provider, and nothing else: for an agent that looks things up. Editors and above may already",
		Permissions: []string{Action, "connectors:" + Group + "/connection.use"},
	}})
}

// SettingsID is the web.search section.
const SettingsID = "web.search"

// Settings are the tenant's web.search section.
type Settings struct {
	// Connection is the web.search connection searches go to; empty is the
	// first usable one the caller may use.
	Connection string `json:"connection"`
	// Modes are the chat modes that may search, by id.
	Modes          []string `json:"modes"`
	PerPersonDaily int      `json:"perPersonDaily"`
	TenantDaily    int      `json:"tenantDaily"`
	CacheMinutes   int      `json:"cacheMinutes"`
	// Google lets people turn Google answers on in the chat modes that may
	// search (forge 67d); it needs no connection.
	Google bool `json:"google"`
}

// DefaultSettings are the settings nobody changed: the modes made to
// search, and Tony's budgets (2026-12-09).
var DefaultSettings = Settings{Modes: []string{"research", "ideaCompanion"}, PerPersonDaily: 100, TenantDaily: 1000, CacheMinutes: 60}

// MaxCacheMinutes is the longest a result is kept.
const MaxCacheMinutes = 24 * 60

// ContributeSettings registers the section.
func ContributeSettings(reg *extensions.Registry) {
	defaults, _ := json.Marshal(DefaultSettings)
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: SettingsID, Order: 128, Source: source},
		Title:       "Web search",
		Description: "Which provider searches the web, which chat modes may, and how many searches a day. Web search is off until the tenant has a connection to a provider, such as Exa, or answers from Google are turned on.",
		Category:    []string{"AI", "Web search"},
		Scopes:      []string{"tenant"},
		Schema: json.RawMessage(`{"type":"object","properties":{
  "connection":{"type":"string","title":"Provider","widget":"connection:` + ContractRef + `","description":"The connection searches go to; empty uses the first one that works"},
  "modes":{"type":"array","title":"Chat modes that may search","description":"In these modes a person may turn Web on under RAG Search, and the mode may offer the web search tool","items":{"type":"string","widget":"chatMode"}},
  "perPersonDaily":{"type":"integer","title":"Searches a day for one person","min":0,"max":100000,"description":"An agent has a budget of its own of the same size. A search answered from the cache does not count. The day starts at midnight UTC"},
  "tenantDaily":{"type":"integer","title":"Searches a day for the tenant","min":0,"max":1000000,"description":"Everybody's together, agents and applications included. The tenant's Owners are told at 80%"},
  "cacheMinutes":{"type":"integer","title":"Keep results for","unit":"minutes","min":0,"max":1440,"description":"The same search again within this time is answered from the tenant's own copy, and is neither sent nor paid; 0 keeps none"},
  "google":{"type":"boolean","title":"Answers from Google","description":"In the same chat modes, a person may have a Gemini 3 model search Google as it answers, billed with the model. Google's terms allow such an answer to be shown to them alone and kept only as their chat: it is not remembered, saved to a page or given to tools"}}}`),
		Defaults: defaults,
		Version:  1,
	})
}

// settings are the section as args' tenant has it.
func (d Deps) settings(args features.ServiceArgs) (Settings, error) {
	if d.Config == nil {
		return DefaultSettings, nil
	}
	return config.Read[Settings](d.Config, args, SettingsID)
}

func refused(format string, a ...any) *connectors.Error {
	return connectors.Errorf(connectors.CodeRefused, format, a...).NotRetryable()
}

// errMode is a search in a chat mode that may not search: nothing a person
// needs to be told, since the mode offers no web search.
var errMode = refused("this chat mode may not search the web: an administrator can allow it in Settings › AI › Web search")

// modeMay tells whether the chat mode args' work runs in, if it is a
// person's and runs in one, may search. Agents and applications are held by
// their grants alone.
func modeMay(args features.ServiceArgs, s Settings) bool {
	mode := retrieval.ScopeFrom(args.Context()).Mode
	return mode == "" || args.Principal.Kind != features.PrincipalUser || slices.Contains(s.Modes, mode)
}

// Offered tells whether a tool that searches the web is worth offering to
// args' work: always outside a chat mode (an agent's tools are chosen for
// it), and in one when it may search, the person holds the action and the
// tenant has a connection.
func Offered(args features.ServiceArgs, d Deps) bool {
	if retrieval.ScopeFrom(args.Context()).Mode == "" {
		return true
	}
	s, err := d.settings(args)
	return err == nil && modeMay(args, s) && d.allowed(args) == nil && d.connection(args, "", s) != ""
}

func (d Deps) allowed(args features.ServiceArgs) error {
	res := authz.Tenant(args.Principal)
	return authz.Check(args.Context(), args.Principal, Action, res).Err(Action, res)
}

func (d Deps) connection(args features.ServiceArgs, named string, s Settings) string {
	switch {
	case named != "":
		return named
	case s.Connection != "":
		return s.Connection
	case d.Default != nil:
		return d.Default(args)
	}
	return ""
}

// may refuses a search args' work may not make: without the action, in a
// chat mode that may not, or holding data that must not leave the tenant.
func (d Deps) may(args features.ServiceArgs, s Settings) *connectors.Error {
	if err := d.allowed(args); err != nil {
		return refused("searching the web needs the permission to: an Editor has it, and an agent is given the role Web searcher")
	}
	if !modeMay(args, s) {
		return errMode
	}
	// The words of a query come from what the work has read, so what is
	// kept from a model in somebody's cloud is kept from a search too
	held := args.Meta.Classes | dataclass.HeldAll(args.Context())
	if held.Has(dataclass.Closed) {
		return refused("this work has read something closed to AI, so nothing of it may leave in a web search")
	}
	for _, c := range []dataclass.Class{dataclass.MNPI, dataclass.Confidential} {
		if !held.Has(c) {
			continue
		}
		var p aisettings.Policy
		if d.Config != nil {
			var err error
			if p, err = aisettings.ReadPolicy(d.Config, args); err != nil {
				return connectors.Errorf(connectors.CodeUnavailable, "the model policy cannot be read, so the web is not searched")
			}
		}
		if !p.SearchesWith(c) {
			return refused("this work has read %s data, which the model policy keeps out of web searches", c)
		}
	}
	return nil
}

// person names whose daily budget a search counts against: the person's or
// the agent's; an application's searches count only for the tenant.
func person(p features.Principal) string {
	switch p.Kind {
	case features.PrincipalUser:
		return "u" + strconv.FormatUint(p.UserID, 10)
	case features.PrincipalAgent:
		return "a" + strconv.FormatUint(p.AgentID, 10)
	}
	return ""
}

// Budget counts a tenant's searches of a day, shared by every process.
type Budget interface {
	// Take adds n to key's count of the day unless it would pass limit;
	// used is the count after it, or as it stands when refused.
	Take(ctx context.Context, tenant uint64, key string, n, limit int) (used int, ok bool, err error)
}

// take counts one search against the person's and the tenant's day, or
// refuses it; back takes it back, for one the provider did not answer.
func (d Deps) take(args features.ServiceArgs, s Settings, now time.Time) (back func(), refusal *connectors.Error) {
	return d.count(args, s, now, 1, false)
}

// count is take for n searches; made ones have happened, so they are counted
// whatever the limits.
func (d Deps) count(args features.ServiceArgs, s Settings, now time.Time, n int, made bool) (back func(), refusal *connectors.Error) {
	if d.Budget == nil {
		return func() {}, nil
	}
	ctx, tenant := args.Context(), args.Principal.TenantID
	day := now.UTC().Format("20060102")
	who := person(args.Principal)
	type count struct {
		key, over string
		limit     int
	}
	counts := []count{{day + ".all", "the tenant's %d web searches for today are used up; there are more from midnight UTC", s.TenantDaily}}
	if who != "" {
		over := "your %d web searches for today are used up; there are more from midnight UTC"
		if args.Principal.Kind == features.PrincipalAgent {
			over = "this agent's %d web searches for today are used up; there are more from midnight UTC"
		}
		counts = append(counts, count{day + "." + who, over, s.PerPersonDaily})
	}
	var taken []string
	back = func() {
		for _, key := range taken {
			_, _, _ = d.Budget.Take(context.WithoutCancel(ctx), tenant, key, -n, 0)
		}
	}
	all := 0
	for i, c := range counts {
		limit := c.limit
		if made {
			limit = math.MaxInt32
		}
		used, ok, err := d.Budget.Take(ctx, tenant, c.key, n, limit)
		switch {
		case err != nil:
			back()
			return nil, connectors.Errorf(connectors.CodeUnavailable, "today's web searches cannot be counted, so none is made")
		case !ok:
			back()
			return nil, refused(c.over, c.limit)
		}
		taken = append(taken, c.key)
		if i == 0 {
			all = used
		}
	}
	// 80% of the tenant's day is passed by exactly one search
	if d.Warn != nil && all*5 >= s.TenantDaily*4 && (all-n)*5 < s.TenantDaily*4 {
		d.Warn(context.WithoutCancel(ctx), tenant, day, all, s.TenantDaily)
	}
	return back, nil
}

// budgetTTL keeps a day's counts until everybody's day is over.
const budgetTTL = 48 * time.Hour

// KVBudget is the Budget over each tenant's JetStream: the bucket
// web_search_use_<tenant>, a key per day for the tenant and per person,
// counted by compare-and-set.
func KVBudget(js func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)) Budget {
	return &kvBudget{buckets: buckets{js: js, config: func(tenant uint64) jetstream.KeyValueConfig {
		return jetstream.KeyValueConfig{Bucket: fmt.Sprintf("web_search_use_%d", tenant), History: 1, TTL: budgetTTL,
			Description: "How many web searches the tenant and each person made today (forge 67c)"}
	}}}
}

type kvBudget struct{ buckets buckets }

func (b *kvBudget) Take(ctx context.Context, tenant uint64, key string, n, limit int) (int, bool, error) {
	kv, err := b.buckets.of(ctx, tenant)
	if err != nil {
		return 0, false, err
	}
	for range 200 {
		used, rev := 0, uint64(0)
		e, err := kv.Get(ctx, key)
		switch {
		case err == nil:
			used, _ = strconv.Atoi(string(e.Value()))
			rev = e.Revision()
		case !errors.Is(err, jetstream.ErrKeyNotFound):
			return 0, false, err
		}
		if n > 0 && used+n > limit {
			return used, false, nil
		}
		used = max(0, used+n)
		value := []byte(strconv.Itoa(used))
		if rev == 0 {
			_, err = kv.Create(ctx, key, value)
		} else {
			_, err = kv.Update(ctx, key, value, rev)
		}
		if err == nil {
			return used, true, nil
		}
		var ae *jetstream.APIError
		if !errors.Is(err, jetstream.ErrKeyExists) && !(errors.As(err, &ae) && ae.ErrorCode == jetstream.JSErrCodeStreamWrongLastSequence) {
			return 0, false, err
		}
	}
	return 0, false, errors.New("too many searches are counted at once")
}

// MemoryBudget is a Budget in this process, for tests.
func MemoryBudget() Budget { return &memBudget{used: map[string]int{}} }

type memBudget struct {
	mu   sync.Mutex
	used map[string]int
}

func (b *memBudget) Take(_ context.Context, tenant uint64, key string, n, limit int) (int, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	k := fmt.Sprint(tenant, "/", key)
	if n > 0 && b.used[k]+n > limit {
		return b.used[k], false, nil
	}
	b.used[k] = max(0, b.used[k]+n)
	return b.used[k], true, nil
}

// buckets are one KV bucket per tenant, made on first use.
type buckets struct {
	js     func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	config func(tenant uint64) jetstream.KeyValueConfig

	mu   sync.Mutex
	open map[uint64]jetstream.KeyValue
}

func (b *buckets) of(ctx context.Context, tenant uint64) (jetstream.KeyValue, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if kv, ok := b.open[tenant]; ok {
		return kv, nil
	}
	if b.js == nil {
		return nil, errors.New("no JetStream")
	}
	js, err := b.js(ctx, tenant)
	if err != nil {
		return nil, err
	}
	kv, err := js.CreateOrUpdateKeyValue(ctx, natsd.KV(b.config(tenant)))
	if err != nil {
		return nil, err
	}
	if b.open == nil {
		b.open = map[uint64]jetstream.KeyValue{}
	}
	b.open[tenant] = kv
	return kv, nil
}
