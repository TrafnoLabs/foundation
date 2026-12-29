package credits_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/credits"
	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/domains/domainstest"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
	"github.com/SgtFlame/foundation/backend/features/usage"
	"github.com/nats-io/nats.go/jetstream"
)

// store keeps the usage records.
type store struct {
	mu   sync.Mutex
	recs []usage.Record
}

func (s *store) Append(_ context.Context, r []usage.Record, _ []usage.Capture) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recs = append(s.recs, r...)
	return nil
}
func (s *store) PurgeCaptures(context.Context, time.Time) (int64, error) { return 0, nil }

// model is a provider that uses all it is allowed.
type model struct {
	mu    sync.Mutex
	calls int
	last  chatservice.ChatInput
	// input is how many tokens a call's input is; cut has it stop after a
	// few words, its counts lost
	input int
	cut   bool
	wait  time.Duration
}

func (m *model) ChatModel() string { return "" }

func (m *model) Complete(ctx context.Context, in chatservice.ChatInput) (chatservice.ChatOutput, error) {
	return m.Stream(ctx, in, func(chatservice.Delta) error { return nil })
}

func (m *model) Stream(_ context.Context, in chatservice.ChatInput, on func(chatservice.Delta) error) (chatservice.ChatOutput, error) {
	time.Sleep(m.wait)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls, m.last = m.calls+1, in
	if m.cut {
		_ = on(chatservice.Delta{Text: strings.Repeat("word ", 60)})
		return chatservice.ChatOutput{}, errors.New("the connection was lost")
	}
	out := 32000
	if in.MaxTokens != nil {
		out = *in.MaxTokens
	}
	return chatservice.ChatOutput{Usage: chatservice.Usage{InputTokens: m.input, OutputTokens: out}}, nil
}

type vectors struct{ embedservice.Provider }

func (vectors) Embed(_ context.Context, in embedservice.EmbedInput) (embedservice.EmbedOutput, error) {
	return embedservice.EmbedOutput{Vectors: make([][]float32, len(in.Texts)), Usage: embedservice.Usage{InputTokens: 100}}, nil
}

type fixture struct {
	*domainstest.Fixture
	d     credits.Deps
	own   map[uint64]string // tenant → its own OpenAI key
	model *model
	store *store
	rec   *usage.Recorder
	chat  chatservice.Provider
	given []uint64
}

func newFixture(t *testing.T) *fixture {
	base := domainstest.New(t, func(reg *extensions.Registry) { credits.ContributeAccess(reg) })
	f := &fixture{Fixture: base, own: map[uint64]string{}, model: &model{input: 50}, store: &store{}}
	// 1 dollar a million tokens in, 10 out: 10 000 output tokens cost 10 cents
	catalog := aisettings.Models{Models: []aisettings.Model{
		{ID: "m", Provider: "openai", Model: "m", Kind: "chat", Pricing: aisettings.Pricing{InputPerMTok: 1, OutputPerMTok: 10}},
		{ID: "e", Provider: "openai", Model: "e", Kind: "embed", Pricing: aisettings.Pricing{EmbedPerMTok: 1}},
		{ID: "unpriced", Provider: "openai", Model: "unpriced", Kind: "chat"},
		{ID: "ours", Provider: "local", Model: "ours", Kind: "chat"},
	}}
	f.d = credits.Deps{Records: base.Domains.Records, Counts: &keywatch.Watch{}, Now: func() time.Time { return f.At },
		JetStream: func(context.Context) (jetstream.JetStream, error) { return base.Server.JS(), nil },
		Models:    func(context.Context) (aisettings.Models, error) { return catalog, nil },
		Providers: func(_ context.Context, p features.Principal) (aisettings.Providers, error) {
			var s aisettings.Providers
			s.OpenAI.APIKey, s.Local.BaseURL = "server", "http://10.0.0.1/v1"
			if k := f.own[p.TenantID]; k != "" {
				s.OpenAI.APIKey = k
			}
			return s, nil
		},
		Tenants: func(context.Context) ([]credits.Named, error) {
			return []credits.Named{{ID: "1", Name: "Default"}, {ID: "3", Name: "Infrastructure"}, {ID: "5", Name: "Northwind"}, {ID: "6", Name: "Contoso"}}, nil
		},
		Person: func(context.Context, uint64) string { return "Tony" },
		Given:  func(t uint64) { f.given = append(f.given, t) },
	}
	f.rec = usage.NewRecorder(f.store, f.d.Models, nil, nil)
	f.rec.SetMeter(credits.Meter{Deps: func() credits.Deps { return f.d }})
	f.chat = usage.ChatProvider(f.model, "openai", f.rec)
	return f
}

func member(tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 50, TenantID: tenant}}
}

func (f *fixture) ask(tenant uint64, model string, max int) error {
	in := chatservice.ChatInput{Model: model, Messages: []chatservice.Message{{Role: chatservice.RoleUser, Content: "Hello"}}}
	if max > 0 {
		in.MaxTokens = &max
	}
	_, err := f.chat.Complete(member(tenant).CallContext(), in)
	return err
}

func (f *fixture) give(tenant uint64, n int64) credits.Account {
	f.Helper()
	a, err := credits.Give(domainstest.Super(), f.d, tenant, n, nil, "", "")
	if err != nil {
		f.Fatal(err)
	}
	return a
}

func (f *fixture) look(tenant uint64) credits.View {
	f.Helper()
	v, err := credits.Look(member(tenant), f.d)
	if err != nil {
		f.Fatal(err)
	}
	return v
}

// refused checks that a call was refused for a reason, as a user is told.
func refused(t *testing.T, err error, reason, words string) {
	t.Helper()
	e, ok := errors.AsType[*providers.Error](err)
	if !ok || e.Reason != reason || !strings.Contains(e.Message, words) {
		t.Fatalf("got %v, not %s with %q", err, reason, words)
	}
	if strings.Contains(e.Message, "$") || strings.Contains(e.Message, "margin") {
		t.Errorf("a tenant is told %q", e.Message)
	}
}

func (f *fixture) records() []usage.Record {
	f.rec.Close()
	return f.store.recs
}

func TestCreditsPayForTheServersKey(t *testing.T) {
	f := newFixture(t)
	refused(t, f.ask(5, "m", 1000), "ai_credits_needed", "no AI credits")
	if f.model.calls != 0 {
		t.Fatal("a refused call reached the provider")
	}
	// The deployment's owner's tenant pays the provider itself
	if err := f.ask(1, "m", 1000); err != nil {
		t.Fatal(err)
	}
	// 100 credits, a dollar, are 50 cents of AI use at half margin
	if a := f.give(5, 100); a.Credits != 100 || a.TenantName != "Northwind" || a.Grants[0].By != "Tony" || len(f.given) != 1 {
		t.Fatalf("%+v, told %v", a, f.given)
	}
	if err := f.ask(5, "m", 10_000); err != nil {
		t.Fatal(err)
	}
	// 10 000 out and 50 in cost 100 050 millionths, twice that in credits
	if v := f.look(5); v.Given != 100 || v.Left != 79.9 || v.Month != 20.1 || v.Free || !v.Metered || len(v.Own) != 0 {
		t.Fatalf("%+v", v)
	}
	// Its own key costs no credits, and gets no limit it did not ask for
	f.own[5] = "theirs"
	if err := f.ask(5, "unpriced", 0); err != nil || f.model.last.MaxTokens != nil {
		t.Fatal(err, f.model.last.MaxTokens)
	}
	// Amounts are told in credits while there are any, and never to who pays the provider
	d := f.d
	if !d.InCredits(context.Background(), features.ServicePrincipal(5)) || d.InCredits(context.Background(), features.ServicePrincipal(1)) {
		t.Error("the wrong tenant is told amounts in credits")
	}
	if v := f.look(5); v.Left != 79.9 || len(v.Own) != 1 || v.Own[0] != "openai" {
		t.Fatalf("%+v", v)
	}
	recs := f.records()
	if len(recs) != 3 {
		t.Fatalf("%d records", len(recs))
	}
	for i, want := range []struct {
		key         string
		cost, price int64
	}{{usage.KeyFree, 10_050, 0}, {usage.KeyCredits, 100_050, 200_100}, {usage.KeyOwn, 0, 0}} {
		if r := recs[i]; r.KeySource != want.key || r.CostMicros != want.cost || r.PriceMicros != want.price {
			t.Errorf("record %d: %q cost %d, charged %d; want %+v", i, r.KeySource, r.CostMicros, r.PriceMicros, want)
		}
	}
}

// Many calls at once, each using all it may, never cost more than what was
// given allows, however the calls and the processes interleave.
func TestTheLimitIsHard(t *testing.T) {
	f := newFixture(t)
	f.give(5, 100)
	f.model.wait = 5 * time.Millisecond
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			for range 12 {
				err := f.ask(5, "m", 9000)
				if e, ok := errors.AsType[*providers.Error](err); err != nil && (!ok || !e.Busy && e.Reason != "ai_credits_used_up") {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	refused(t, f.ask(5, "m", 9000), "ai_credits_used_up", "used up")
	var cost, price int64
	for _, r := range f.records() {
		cost, price = cost+r.CostMicros, price+r.PriceMicros
	}
	if cost > 500_000 || cost < 450_000 || price > 1_000_000 {
		t.Errorf("it cost %d and charged %d", cost, price)
	}
	b, err := f.d.Balance(context.Background(), credits.Account{Credits: 100}, 5)
	if err != nil || b.Held != 0 || b.Spent != price || b.Left < 0 {
		t.Errorf("%+v %v, charged %d", b, err, price)
	}
	if again := f.give(5, 100); again.Credits != 200 || f.look(5).Left < 100 {
		t.Error("credits given again are not used")
	}
}

// An answer is cut to what is left, and its thinking goes first.
func TestAnswerFitsWhatIsLeft(t *testing.T) {
	f := newFixture(t)
	f.give(5, 10) // 5 cents: 5000 tokens out, less the input's bound
	think := 6000
	max := 20_000
	_, err := f.chat.Stream(member(5).CallContext(), chatservice.ChatInput{Model: "m", MaxTokens: &max, ThinkingBudget: &think,
		Messages: []chatservice.Message{{Role: chatservice.RoleUser, Content: "Hello"}}}, func(chatservice.Delta) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if got := *f.model.last.MaxTokens; got > 5000 || got < 4500 || *f.model.last.ThinkingBudget != 0 || max != 20_000 {
		t.Errorf("asked for %d with thinking %d", got, *f.model.last.ThinkingBudget)
	}
	refused(t, f.ask(5, "m", 2000), "ai_credits_used_up", "Ask whoever runs this Axiom")
}

func TestWhatCannotBePriced(t *testing.T) {
	f := newFixture(t)
	f.give(5, 100)
	refused(t, f.ask(5, "unpriced", 10), "model_not_priced", "unpriced has no price")
	refused(t, f.ask(5, "unheard-of", 10), "model_not_priced", "no price")
	// A server the deployment runs bills nobody
	if _, err := usage.ChatProvider(f.model, "local", f.rec).Complete(member(5).CallContext(), chatservice.ChatInput{Model: "ours"}); err != nil {
		t.Error(err)
	}
	embed := usage.EmbedProvider(vectors{}, "openai", f.rec)
	if _, err := embed.Embed(member(5).CallContext(), embedservice.EmbedInput{Model: "e", Texts: []string{"some text"}}); err != nil {
		t.Error(err)
	}
	_, err := embed.Embed(member(6).CallContext(), embedservice.EmbedInput{Model: "e", Texts: []string{"some text"}})
	refused(t, err, "ai_credits_needed", "no AI credits")
	if b, _ := f.d.Balance(context.Background(), credits.Account{Credits: 100}, 5); b.Spent != 200 {
		t.Errorf("100 tokens embedded were charged %d", b.Spent)
	}
}

// A call cut off is paid for by an estimate, and one whose process died by
// what it held.
func TestCutOffCalls(t *testing.T) {
	f := newFixture(t)
	f.give(5, 100)
	f.model.cut = true
	in := chatservice.ChatInput{Model: "m", Messages: []chatservice.Message{{Role: chatservice.RoleUser, Content: "Hello"}}}
	if _, err := f.chat.Stream(member(5).CallContext(), in, func(chatservice.Delta) error { return nil }); err == nil {
		t.Fatal("it was not cut")
	}
	a := credits.Account{Credits: 100}
	b, _ := f.d.Balance(context.Background(), a, 5)
	if b.Spent < 2000 || b.Spent > 4000 || b.Held != 0 {
		t.Errorf("%+v", b)
	}
	h, err := credits.Meter{Deps: func() credits.Deps { return f.d }}.Reserve(member(5).CallContext(), usage.Call{Provider: "openai", Model: "m", Output: 1000, Least: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if held, _ := f.d.Balance(context.Background(), a, 5); held.Held != 20_000 || held.Left != b.Left-20_000 {
		t.Errorf("%+v", held)
	}
	f.At = f.At.Add(2 * time.Hour)
	dead, _ := f.d.Balance(context.Background(), a, 5)
	if dead.Held != 0 || dead.Spent != b.Spent+20_000 {
		t.Errorf("%+v", dead)
	}
	// A call says what its tenant paid, in credits, and nothing of its cost
	ten := 10
	f.model.cut, in.MaxTokens = false, &ten
	if out, err := f.chat.Complete(member(5).CallContext(), in); err != nil || out.Usage.Currency != usage.Credits || out.Usage.ChargedMicros != 300 {
		t.Fatalf("%+v %v", out.Usage, err)
	}
	before, _ := f.d.Balance(context.Background(), a, 5)
	h.Settle(aisettings.Tokens{Output: 1000}) // it was alive after all
	if after, _ := f.d.Balance(context.Background(), a, 5); after.Spent != before.Spent {
		t.Errorf("counted twice: %+v then %+v", before, after)
	}
}

func TestGiving(t *testing.T) {
	f := newFixture(t)
	nobody := features.ServiceArgs{Ctx: context.Background(), Principal: features.AnonymousPrincipal()}
	if _, err := credits.Give(nobody, f.d, 5, 100, nil, "", ""); err == nil {
		t.Error("anybody gives credits")
	}
	if l, err := credits.Accounts(nobody, f.d); err != nil || len(l) != 0 {
		t.Error(l, err)
	}
	for range 2 {
		if _, err := credits.Give(domainstest.Super(), f.d, 5, 2000, nil, "December", "once"); err != nil {
			t.Fatal(err)
		}
	}
	m := 75.0
	if a, err := credits.Change(domainstest.Super(), f.d, 5, nil, &m); err != nil || a.Credits != 2000 || *a.Margin != 75 {
		t.Fatal(a, err)
	}
	for _, bad := range []func() error{
		func() error { _, err := credits.Give(domainstest.Super(), f.d, 5, -2001, nil, "", ""); return err },
		func() error { _, err := credits.Give(domainstest.Super(), f.d, 5, 0, nil, "", ""); return err },
		func() error { _, err := credits.Give(domainstest.Super(), f.d, 9, 10, nil, "", ""); return err },
		func() error { _, err := credits.Give(domainstest.Super(), f.d, 3, 10, nil, "", ""); return err },
		func() error {
			full := 100.0
			_, err := credits.Change(domainstest.Super(), f.d, 5, nil, &full)
			return err
		},
	} {
		if bad() == nil {
			t.Error("a bad change was made")
		}
	}
	if a, err := credits.Give(domainstest.Super(), f.d, 5, -500, nil, "", ""); err != nil || a.Credits != 1500 {
		t.Fatal(a, err)
	}
	l, err := credits.Accounts(domainstest.Super(), f.d)
	if err != nil || len(l) != 3 {
		t.Fatal(l, err)
	}
	// 1500 credits at 75 percent are at most 3.75 dollars
	if n := l[1]; n.Name != "Northwind" || n.CostLeft != 3_750_000 || n.Left != 1500 || len(n.Grants) != 2 || n.Grants[0].Note != "December" {
		t.Errorf("%+v", n)
	}
	if !l[0].Free || !l[0].Default || l[2].Free {
		t.Errorf("%+v", l)
	}
	if raw, _ := json.Marshal(l[2]); !strings.Contains(string(raw), `"grants":[]`) {
		t.Errorf("a tenant given nothing is %s", raw)
	}
	// What the tenant sees says nothing of cost, margin or the note
	raw, _ := json.Marshal(f.look(5))
	for _, word := range []string{"margin", "cost", "December", "Tony", "375"} {
		if strings.Contains(string(raw), word) {
			t.Errorf("the tenant sees %q in %s", word, raw)
		}
	}
	free := true
	if a, err := credits.Change(domainstest.Super(), f.d, 6, &free, nil); err != nil || !a.Free || f.ask(6, "m", 10) != nil {
		t.Error(a, err)
	}
}

type feed struct {
	live.Feed
	args features.ServiceArgs
	got  chan credits.View
}

func (f feed) Args() features.ServiceArgs { return f.args }
func (f feed) Context() context.Context   { return f.args.Context() }
func (f feed) Snapshot(v any, _ live.Position) {
	f.got <- v.(credits.View)
}

// The query follows what is given and what is used.
func TestQueryFollows(t *testing.T) {
	f := newFixture(t)
	reg := extensions.NewRegistry()
	credits.Contribute(reg, func() credits.Deps { return f.d })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	args := member(5)
	args.Ctx = ctx
	w := feed{args: args, got: make(chan credits.View, 9)}
	for _, q := range live.Queries.All(reg) {
		if q.ID == credits.Query {
			go func() { _ = q.Run(w) }()
		}
	}
	next := func(ok func(credits.View) bool) {
		t.Helper()
		for {
			select {
			case v := <-w.got:
				if ok(v) {
					return
				}
			case <-time.After(10 * time.Second):
				t.Fatal("nothing came")
			}
		}
	}
	next(func(v credits.View) bool { return v.Metered && v.Given == 0 })
	f.give(5, 100)
	next(func(v credits.View) bool { return v.Left == 100 })
	if err := f.ask(5, "m", 1000); err != nil {
		t.Fatal(err)
	}
	next(func(v credits.View) bool { return v.Left < 100 && v.Month > 0 })
}

// What a trial was given and did not use is taken back once, what was bought
// beside it stays, and it is given again once (forge 88k-4a).
func TestTakeBack(t *testing.T) {
	f := newFixture(t)
	ctx := domainstest.Super()
	for key, n := range map[string]int64{"trial:5": 1000, "bought": 700} {
		if _, err := credits.Give(ctx, f.d, 5, n, nil, "", key); err != nil {
			t.Fatal(err)
		}
	}
	has := func(tenant uint64) int64 {
		t.Helper()
		a, err := f.d.Read(ctx.Context(), tenant)
		if err != nil {
			t.Fatal(err)
		}
		return a.Credits
	}
	for range 2 {
		if err := credits.TakeBack(ctx, f.d, 5, "trial:5", "over"); err != nil {
			t.Fatal(err)
		}
	}
	if n := has(5); n != 700 {
		t.Errorf("%d are left", n)
	}
	for range 2 {
		if err := credits.GiveBack(ctx, f.d, 5, "trial:5", "paid"); err != nil {
			t.Fatal(err)
		}
	}
	if n := has(5); n != 1700 {
		t.Errorf("%d are given again", n)
	}
	if err := credits.TakeBack(ctx, f.d, 6, "trial:6", "over"); err != nil || has(6) != 0 {
		t.Errorf("of who had none: %v %d", err, has(6))
	}
}
