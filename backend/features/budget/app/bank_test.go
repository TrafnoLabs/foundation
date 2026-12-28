package budgetapp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/bank/banktest"
	budgetapp "github.com/SgtFlame/foundation/backend/features/budget/app"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/connectors/oauth"
	"github.com/SgtFlame/foundation/backend/features/identity/keeptest"
	"github.com/SgtFlame/foundation/backend/features/notifications"
)

type memSecrets struct {
	mu     sync.Mutex
	values map[string]string
	n      int
}

func (s *memSecrets) Put(_ context.Context, ref config.SecretRef, value string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	s.values[ref.Name()] = value
	return map[string]any{"$mem": s.n}, nil
}

func (s *memSecrets) Get(_ context.Context, ref config.SecretRef, _ map[string]any) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.values[ref.Name()]
	if !ok {
		return "", fmt.Errorf("no secret %s", ref.Name())
	}
	return v, nil
}

func (s *memSecrets) Delete(_ context.Context, ref config.SecretRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, ref.Name())
	return nil
}

func (s *memSecrets) Hints() bool { return false }

type account struct {
	ID, Name, Kind, Digits, Balance string
	Skipped                         bool
}
type bankView struct {
	ID, Name, State, Problem, Says, ReadAt string
	Fetching, ByFile                       bool
	Accounts                               []account
	Files                                  []struct{ ID, Name, Account, From, To string }
}
type banks struct {
	Mine, SecondStep bool
	Banks            []bankView
}
type line struct {
	ID, Account, AccountName, Day, Amount, Description, Merchant, Category string
	Pending                                                                bool
}

// theBank is the pretend bank of a test, with the sign-in of its person.
type theBank struct {
	*stack
	server *banktest.Server
	od     oauth.Deps
	plan   string
	id     string
}

// bankOf serves a pretend bank from a process of its own and signs owner,
// who has a second step, in to it.
func bankOf(t *testing.T) *theBank {
	keeptest.Install(t, owner, nil)()
	s := newStack(t)
	b := &theBank{stack: s, server: banktest.New()}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := connections.Serve(ctx, s.nats.Conn(), s.conns); err != nil {
		t.Fatal(err)
	}
	nc, err := s.nats.Connect("bank")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	opts := b.server.Options("bank")
	opts.AnnounceEvery, opts.TTL = 100*time.Millisecond, 2*time.Second
	go func() { _ = adapter.Serve(ctx, nc, opts) }()
	until(t, "the bank is served", func() bool {
		ti, ok, _ := s.conns().Registry.Type(ctx, features.LocalTenantID, banktest.TypeID)
		return ok && ti.Online
	})
	b.od = oauth.Deps{Connections: s.conns, PublicBase: "http://axiom.test/"}
	b.plan = s.as(owner, "plan.set", id(), o{"name": "Home", "zone": "America/Chicago", "opening": "1000", "openingDay": time.Now().Format(time.DateOnly)})
	b.id = s.do("connection.create", "", o{"type": banktest.TypeID, "name": "Everyday bank", "secrets": o{"key": "k"}})
	b.signIn()
	return b
}

func (b *theBank) signIn() {
	b.t.Helper()
	until(b.t, "the connection is kept", func() bool {
		_, ok, _ := connections.Get(context.Background(), b.p, features.LocalTenantID, b.id)
		return ok
	})
	page, err := oauth.Start(person(owner), b.od, b.id, "")
	if err != nil {
		b.t.Fatal(err)
	}
	u, _ := url.Parse(page)
	if _, err := oauth.Finish(person(owner), b.od, u.Query().Get("state"), "", ""); err != nil {
		b.t.Fatal(err)
	}
}

func (b *theBank) control(op string, args o) string {
	b.t.Helper()
	raw, _ := json.Marshal(args)
	out, e := b.conns().Dispatcher.Call(person(owner), connectors.Call{Contract: banktest.ControlRef, Operation: op, Connection: b.id, Args: raw})
	if e != nil {
		b.t.Fatalf("%s: %v", op, e)
	}
	var got struct{ ID string }
	_ = json.Unmarshal(out, &got)
	return got.ID
}

func (b *theBank) banks(as uint64) banks {
	b.t.Helper()
	var out banks
	b.ask(as, "bank", o{"plan": b.plan}, &out)
	return out
}

// lines are the lines of this month and the two before.
func (b *theBank) lines(as uint64) []line {
	b.t.Helper()
	var all []line
	for i := range 3 {
		now := time.Now()
		var out struct{ Lines []line }
		b.ask(as, "bankLines", o{"plan": b.plan, "month": time.Date(now.Year(), now.Month()-time.Month(i), 1, 12, 0, 0, 0, time.UTC).Format("2006-01")}, &out)
		all = append(all, out.Lines...)
	}
	return all
}

func (b *theBank) find(what string) (line, bool) {
	ls := b.lines(owner)
	if i := slices.IndexFunc(ls, func(l line) bool { return l.Description == what }); i >= 0 {
		return ls[i], true
	}
	return line{}, false
}

// read asks for a reading and waits until it ended.
func (b *theBank) read() {
	b.t.Helper()
	was := b.banks(owner).Banks[0].ReadAt
	b.as(owner, "bank.read", b.id, nil)
	b.settled(was)
}

// said shows how the readings went, when the test failed.
func (b *theBank) said() {
	if !b.t.Failed() {
		return
	}
	var runs []struct {
		ID                                   uint64
		GraphID, Status, FailedNode, Trigger string
	}
	b.runs.Raw("select id, graph_id, status, failed_node, trigger from cognition_runs order by id").Find(&runs)
	for _, r := range runs {
		var steps []string
		b.runs.Raw("select node_id from cognition_run_steps where run_id = ? order by id", r.ID).Find(&steps)
		b.t.Logf("%s %s %s %s %v", r.Trigger, r.GraphID, r.Status, r.FailedNode, steps)
	}
	b.t.Logf("%+v", b.banks(owner))
}

func (b *theBank) settled(was string) {
	b.t.Helper()
	defer b.said()
	until(b.t, "the bank is read", func() bool {
		bs := b.banks(owner).Banks
		return len(bs) == 1 && bs[0].State == "ok" && bs[0].ReadAt != was
	})
}

// A connected bank is read into its budget: every line once, however often
// and by however many processes, changed as the bank changes them.
func TestBankIsRead(t *testing.T) {
	b := bankOf(t)
	b.runTriggersAs("a")
	b.runTriggersAs("b")
	b.refused(owner, "bank.connect", b.id, o{"plan": id()}, "no such budget")
	b.refused(ana, "bank.connect", b.id, o{"plan": b.plan}, "")
	b.as(owner, "bank.connect", b.id, o{"plan": b.plan})
	b.settled("")
	got := b.banks(owner)
	if !got.Mine || !got.SecondStep || got.Banks[0].Name != "First Test Bank" || len(got.Banks[0].Accounts) != 2 {
		t.Fatalf("%+v", got)
	}
	if a := got.Banks[0].Accounts[0]; a.Name != "Everyday" || a.Balance != "2310.42" || a.Digits != "4821" || a.Kind != "checking" {
		t.Errorf("%+v", a)
	}
	if n := len(b.lines(owner)); n != 11 {
		t.Fatalf("%d lines", n)
	}

	// A pending line settles for another amount and keeps its record; one
	// is dropped; one is new
	fuel := b.lines(owner)[0]
	if !fuel.Pending || fuel.Amount != "-30.00" || fuel.AccountName != "Everyday" {
		t.Fatalf("%+v", fuel)
	}
	cafe := b.control("post", o{"amount": "-12.50", "description": "KITE CAFE", "pending": true})
	b.read()
	b.control("settle", o{"id": "t11", "amount": "-41.77"})
	b.control("drop", o{"id": cafe})
	b.control("post", o{"amount": "25.00", "description": "REFUND"})
	b.read()
	ls := b.lines(owner)
	at := slices.IndexFunc(ls, func(l line) bool { return l.ID == fuel.ID })
	if at < 0 || ls[at].Amount != "-41.77" || ls[at].Pending {
		t.Errorf("the settled line: %d of %+v", at, ls)
	}
	if _, ok := b.find("KITE CAFE"); ok || len(ls) != 12 {
		t.Errorf("%d lines, dropped still there: %v", len(ls), ok)
	}

	// Read twice at once, and again from the beginning when the bank no
	// longer knows how far it was read
	for range 3 {
		b.as(owner, "bank.read", b.id, nil)
	}
	was := b.banks(owner).Banks[0].ReadAt
	b.control("forget", o{})
	b.as(owner, "bank.read", b.id, nil)
	until(t, "it is read again", func() bool {
		g := b.banks(owner).Banks[0]
		return g.State == "ok" && g.ReadAt != was && len(b.lines(owner)) == 12
	})
	time.Sleep(time.Second)
	if n := len(b.lines(owner)); n != 12 {
		t.Errorf("%d lines after reading again", n)
	}

	// An account left out: its lines go, and come back when it is taken in
	everyday := b.banks(owner).Banks[0].Accounts[0]
	b.as(owner, "account.leaveOut", everyday.ID, o{"leaveOut": true})
	until(t, "its lines are gone", func() bool { return len(b.lines(owner)) == 0 })
	b.read()
	if n := len(b.lines(owner)); n != 0 || !b.banks(owner).Banks[0].Accounts[0].Skipped {
		t.Errorf("%d lines of an account left out", n)
	}
	b.as(owner, "account.leaveOut", everyday.ID, o{"leaveOut": false})
	until(t, "its lines are back", func() bool { return len(b.lines(owner)) == 12 })
}

// A bank that asks its person to sign in again keeps what was read, tells
// them once and goes on after it.
func TestBankAsksToSignIn(t *testing.T) {
	b := bankOf(t)
	b.runTriggers()
	b.as(owner, "bank.connect", b.id, o{"plan": b.plan})
	b.settled("")
	b.control("signOut", o{})
	defer b.said()
	for range 2 {
		b.as(owner, "bank.read", b.id, nil)
		until(t, "it asks to sign in", func() bool { return b.banks(owner).Banks[0].State == "signIn" })
	}
	if n := len(b.lines(owner)); n != 11 {
		t.Errorf("%d lines", n)
	}
	told := func() int {
		v, _, failed := b.subs.Once(person(owner), notifications.MineQuery, json.RawMessage(`{}`))
		if failed != nil {
			t.Fatal(failed.Message)
		}
		raw, _ := json.Marshal(v)
		return strings.Count(string(raw), "asks you to sign in again")
	}
	if p := b.banks(owner).Banks[0].Problem; !strings.HasSuffix(p, "What was read stays as it is.") || !strings.Contains(strings.ToLower(p), "sign in again") {
		t.Errorf("why, in words: %q", p)
	}
	until(t, "the person is told", func() bool { return told() == 1 })
	time.Sleep(500 * time.Millisecond)
	if n := told(); n != 1 {
		t.Errorf("told %d times", n)
	}
	b.signIn()
	b.control("post", o{"amount": "-8.00", "description": "NEW MEANWHILE"})
	b.read()
	if _, ok := b.find("NEW MEANWHILE"); !ok {
		t.Error("nothing new after signing in again")
	}

	// A bank that does not answer is late, and tried again by itself
	b.control("fail", o{"operation": "transactions.sync", "times": 1})
	b.read()
}

// What the service says of one of its banks is shown beside the bank and
// told once, while everything else is read; and it goes when it is over.
func TestBankSaysSomething(t *testing.T) {
	const what = "Second Bank: sign in to this bank again at the service."
	b := bankOf(t)
	b.runTriggers()
	b.as(owner, "bank.connect", b.id, o{"plan": b.plan})
	b.settled("")
	b.control("say", o{"text": what})
	defer b.said()
	b.control("post", o{"amount": "-8.00", "description": "READ ALL THE SAME"})
	for range 2 {
		b.read()
		if k := b.banks(owner).Banks[0]; k.Says != what || k.State != "ok" {
			t.Fatalf("%+v", k)
		}
	}
	if _, ok := b.find("READ ALL THE SAME"); !ok {
		t.Error("nothing was read")
	}
	told := func() int {
		v, _, failed := b.subs.Once(person(owner), notifications.MineQuery, json.RawMessage(`{}`))
		if failed != nil {
			t.Fatal(failed.Message)
		}
		raw, _ := json.Marshal(v)
		return strings.Count(string(raw), what)
	}
	until(t, "the person is told", func() bool { return told() == 1 })
	time.Sleep(300 * time.Millisecond)
	if n := told(); n != 1 {
		t.Errorf("told %d times", n)
	}
	b.control("say", o{"text": ""})
	b.read()
	if k := b.banks(owner).Banks[0]; k.Says != "" {
		t.Errorf("%q", k.Says)
	}
}

// Only its person, and those they share the budget with who sign in with a
// second step, see a bank's lines; nothing keeps a copy of them, and
// taking the bank away erases them for good.
func TestBankIsPrivateAndErased(t *testing.T) {
	const marked = "ZEBRAFINCH SURGERY"
	b := bankOf(t)
	b.runTriggers()
	b.control("post", o{"amount": "-77.31", "description": marked})
	b.as(owner, "bank.connect", b.id, o{"plan": b.plan})
	b.settled("")
	if _, ok := b.find(marked); !ok {
		t.Fatal("the marked line is not read")
	}
	b.as(owner, "plan.share", b.plan, o{"people": o{fmt.Sprint(ana): "read"}})
	until(t, "ana reads the budget", func() bool { return len(b.banks(ana).Banks) == 1 })
	if g := b.banks(ana); g.Mine || g.SecondStep || len(g.Banks[0].Accounts) != 0 || len(b.lines(ana)) != 0 {
		t.Errorf("without a second step: %+v", g)
	}
	b.refused(ana, "bank.read", b.id, nil, "")
	b.refused(ana, "bank.remove", b.id, nil, "")
	b.refused(owner, "bank.keep", b.id, o{}, "only the app")
	b.refused(owner, "plan.delete", b.plan, nil, "bank")

	// Neither traces nor jobs hold a line, an account or the sign-in
	if k := b.kept(); strings.Contains(k, marked) || strings.Contains(k, "77.31") || strings.Contains(k, "2233.11") || strings.Contains(k, "bank-token") || strings.Contains(k, "Rainy day") {
		t.Error("a trace holds what the bank gave")
	}
	if where := b.inStreams(marked); !slices.Equal(where, []string{"EVT_1_rec", "KV_PRJ_1_records_record"}) {
		t.Errorf("the line is in %v", where)
	}

	b.as(owner, "bank.remove", b.id, nil)
	until(t, "the bank is gone", func() bool { return len(b.banks(owner).Banks) == 0 && len(b.lines(owner)) == 0 })
	until(t, "it is erased", func() bool { return len(b.inStreams(marked)) == 0 })
	if where := b.inStreams("Rainy day"); len(where) != 0 {
		t.Errorf("an account is still in %v", where)
	}
	// The budget is there, and the bank can be connected anew
	var w whole
	b.ask(owner, "plan", o{"id": b.plan}, &w)
	want(t, "the budget", w.Plan.Name, "Home")
	b.as(owner, "bank.connect", b.id, o{"plan": b.plan})
	b.settled("")
	if n := len(b.lines(owner)); n != 12 {
		t.Errorf("%d lines when connected anew", n)
	}
}

// inStreams names the streams, key-value buckets among them, that hold a
// word anywhere.
func (s *stack) inStreams(word string) []string {
	s.t.Helper()
	ctx := context.Background()
	js := s.nats.JS()
	found := []string{}
	names := js.StreamNames(ctx)
	for name := range names.Name() {
		st, err := js.Stream(ctx, name)
		if err != nil {
			continue
		}
		info := st.CachedInfo().State
		for seq := info.FirstSeq; seq <= info.LastSeq && seq > 0; seq++ {
			m, err := st.GetMsg(ctx, seq)
			if err == nil && strings.Contains(string(m.Data), word) {
				found = append(found, name)
				break
			}
		}
	}
	if err := names.Err(); err != nil {
		s.t.Fatal(err)
	}
	slices.Sort(found)
	return found
}

// Every morning each connected bank is read once, whichever process asks.
func TestBankEveryMorning(t *testing.T) {
	b := bankOf(t)
	b.runTriggers()
	b.as(owner, "bank.connect", b.id, o{"plan": b.plan})
	b.settled("")
	was := b.banks(owner).Banks[0].ReadAt
	g := b.graphs["budget-onMorning"]
	app := features.ServiceArgs{Ctx: context.Background(), Principal: features.AppPrincipal(features.LocalTenantID, budgetapp.AppID)}
	for range 2 {
		if _, err := b.eng.Run(engine.RunArgs{ServiceArgs: app, Graph: &g, Event: "live.onSchedule", Inputs: cognition.Values{"time": time.Now().UTC().Format(time.RFC3339)}}); err != nil {
			t.Fatal(err)
		}
	}
	b.settled(was)
	if bank.ContractRef != "bank.accounts@1" {
		t.Fatal("the contract the graphs name")
	}
}
