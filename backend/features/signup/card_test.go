package signup_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"github.com/SgtFlame/foundation/backend/features/payments"
	"github.com/SgtFlame/foundation/backend/features/payments/stripe"
	"github.com/SgtFlame/foundation/backend/features/payments/stripe/stripesim"
	"github.com/SgtFlame/foundation/backend/features/signup"
)

const (
	stripeKey = "sk_test_axiom"
	seller    = uint64(5)
)

// shop is Stripe's simulator behind the real adapter, and the other
// services as they answer, each doing a thing once for a key.
type shop struct {
	*server
	mu       sync.Mutex
	sim      *stripesim.Sim
	sess     *stripe.Session
	prices   map[string]string
	closed   error
	fails    map[string]error // operations and services that fail
	calls    []string
	invs     map[uint64]*identity.Invitation
	made     map[uint64]invitationservice.SignUpArgs
	reserved map[string]appcatalogservice.ReserveArgs
	joined   map[string]appcatalogservice.JoinPurchaseArgs
	credits  map[string]float64
	alarms   []string
}

func newShop(s *server) *shop {
	h := &shop{server: s, sim: stripesim.New(), prices: map[string]string{}, fails: map[string]error{}, invs: map[uint64]*identity.Invitation{}, made: map[uint64]invitationservice.SignUpArgs{},
		reserved: map[string]appcatalogservice.ReserveArgs{}, joined: map[string]appcatalogservice.JoinPurchaseArgs{}, credits: map[string]float64{}}
	h.sim.Now = func() time.Time { s.mu.Lock(); defer s.mu.Unlock(); return s.at }
	srv := httptest.NewServer(h.sim)
	s.Cleanup(srv.Close)
	var err error
	h.sess, err = stripe.Open(adapter.Connection{ID: "c1", Type: stripe.TypeID, Tenant: seller, Settings: json.RawMessage(`{"secretKey":"` + stripeKey + `","publishableKey":"pk_test_axiom"}`)},
		stripe.Options{BaseURL: srv.URL, HTTP: srv.Client(), Now: h.sim.Now})
	if err != nil {
		s.Fatal(err)
	}
	for _, it := range [][3]string{{"i1", "1200", "month"}, {"i2", "12000", "year"}, {"s1", "3900", "month"}, {"p1", "500", "month"}} {
		p := do[payments.Product](h, "product.create", map[string]any{"key": it[0], "name": it[0]})
		n := json.Number(it[1])
		h.prices[it[0]] = do[payments.Price](h, "price.create", map[string]any{"key": it[0], "product": p.ID, "currency": "usd", "unitAmount": n, "recurring": map[string]any{"interval": it[2]}}).ID
	}
	return h
}

func (h *shop) call(op string, args any) (json.RawMessage, error) {
	raw, _ := json.Marshal(args)
	return h.sess.Call(adapter.Context{Context: context.Background(), Operation: op, Contract: payments.ContractRef, Args: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: seller}}}, op, raw)
}

func do[T any](h *shop, op string, args any) (out T) {
	h.Helper()
	raw, err := h.call(op, args)
	if err != nil {
		h.Fatalf("%s: %v", op, err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		h.Fatal(err)
	}
	return out
}

// does notes a call, and gives the failure it was told to have.
func (h *shop) does(what string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, what)
	return h.fails[what]
}

func (h *shop) fail(what string, err error) { h.mu.Lock(); h.fails[what] = err; h.mu.Unlock() }

func answer(err error) features.ServiceResponse {
	if err == nil {
		return features.OK()
	}
	return features.ServiceResponse{Code: http.StatusConflict, ErrorCode: err.Error(), Message: err.Error()}
}

func (h *shop) deps() signup.Shop {
	return signup.Shop{
		Ready: func(context.Context, []string) error { return h.closed },
		Customer: func(_ context.Context, c signup.Customer) (signup.Account, error) {
			var a signup.Account
			if err := h.does("customer"); err != nil {
				return a, err
			}
			list := []map[string]string{}
			for _, o := range append(slices.Clone(h.sale.Plans), append(slices.Clone(h.sale.Offers[0].Items), h.sale.Offers[1].Items...)...) {
				if slices.Contains(c.Items, o.Item) {
					list = append(list, map[string]string{"item": o.Item, "price": h.prices[o.Item], "rate": o.Rate})
				}
			}
			raw, _ := json.Marshal(map[string]any{"customer": "co-" + c.Email, "shop": map[string]any{"connection": "c1", "prices": list}})
			return a, json.Unmarshal(raw, &a)
		},
		Stripe: func(_ context.Context, tenant uint64, connection, op string, args any) (json.RawMessage, *connectors.Error) {
			if tenant != seller || connection != "c1" {
				h.Errorf("%s of tenant %d through %q", op, tenant, connection)
			}
			err := h.does(op)
			var raw json.RawMessage
			if err == nil {
				raw, err = h.call(op, args)
			}
			var e *connectors.Error
			if err != nil && !errors.As(err, &e) {
				e = connectors.Errorf(connectors.CodeUnavailable, "%v", err)
			}
			return raw, e
		},
		Reserve: func(a appcatalogservice.ReserveArgs) appcatalogservice.ReserveResponse {
			err := h.does("reserve")
			h.mu.Lock()
			defer h.mu.Unlock()
			if had, ok := h.reserved[a.Key]; ok && (had.Item != a.Item || had.Customer != a.Customer || had.Personal != a.Personal) {
				h.Errorf("reserved %+v, then %+v", had, a)
			}
			h.reserved[a.Key] = a
			return appcatalogservice.ReserveResponse{Common: answer(err)}
		},
		Join: func(a appcatalogservice.JoinPurchaseArgs) appcatalogservice.JoinPurchaseResponse {
			err := h.does("join")
			h.mu.Lock()
			defer h.mu.Unlock()
			if r, ok := h.reserved[a.Key]; !ok || r.Item != a.Item {
				h.Errorf("joined %+v, reserved %+v", a, r)
			}
			if had, ok := h.joined[a.Key]; ok && (had.Subscription != a.Subscription || had.TenantID != a.TenantID) {
				h.Errorf("joined %+v, then %+v", had, a)
			}
			if err == nil {
				h.joined[a.Key] = a
			}
			return appcatalogservice.JoinPurchaseResponse{Common: answer(err)}
		},
		Make: func(a invitationservice.SignUpArgs) invitationservice.SignUpResponse {
			err := h.does("make")
			h.mu.Lock()
			defer h.mu.Unlock()
			inv := h.invs[a.SignUp]
			h.made[a.SignUp] = a
			if err == nil && inv == nil {
				inv = &identity.Invitation{TenantID: 100 + uint64(len(h.invs)), UserID: 200 + uint64(len(h.invs)), Email: a.Email, TenantName: a.TenantName, Note: a.Note, Setup: identity.InviteSetupWaiting}
				inv.ID = 300 + uint64(len(h.invs))
				h.invs[a.SignUp] = inv
			}
			if err != nil {
				return invitationservice.SignUpResponse{Common: answer(err)}
			}
			if inv.RevokedAt != nil {
				return invitationservice.SignUpResponse{Common: answer(errors.New("invitation_cancelled"))}
			}
			if a.Ready {
				inv.Setup = identity.InviteSetupPending
			}
			return invitationservice.SignUpResponse{Common: features.OK(), Invitation: *inv, URL: "https://axiom.test/invite#" + fmt.Sprint(inv.ID)}
		},
		Unmake: func(a invitationservice.CancelArgs) invitationservice.CancelResponse {
			err := h.does("unmake")
			h.mu.Lock()
			defer h.mu.Unlock()
			at := time.Now()
			for _, inv := range h.invs {
				if inv.ID == a.ID && err == nil {
					inv.RevokedAt = &at
				}
			}
			return invitationservice.CancelResponse{Common: answer(err)}
		},
		Credits: func(_ context.Context, tenant uint64, usd float64, key string) error {
			err := h.does("credits")
			h.mu.Lock()
			defer h.mu.Unlock()
			if err == nil {
				h.credits[key] = usd
			}
			return err
		},
		Alarm: func(_ context.Context, key, title, body string) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.alarms = append(h.alarms, title+": "+body)
		},
	}
}

// row is the sign-up of an address.
func (s *server) row(email string) (r identity.SignUp) {
	s.Helper()
	if err := s.gdb.Where("email = ?", email).Order("id DESC").First(&r).Error; err != nil {
		s.Fatal(err)
	}
	return r
}

func (s *server) sweep() {
	s.Helper()
	if err := signup.Sweep(context.Background(), s.deps); err != nil {
		s.Fatal(err)
	}
}

var ticked = func(body string) url.Values {
	_, rest, _ := strings.Cut(body, `name="terms" value="`)
	terms, _, _ := strings.Cut(rest, `"`)
	return url.Values{"agree": {"yes"}, "terms": {strings.NewReplacer("&#39;", "'", "&amp;", "&", "&#43;", "+").Replace(terms)}}
}

// toCard takes somebody as far as Stripe's form.
func (b *browser) toCard(path, email string) identity.SignUp {
	b.Helper()
	_, body := b.signUp(path, email)
	if _, body = b.send(http.MethodPost, "/start/pay", ticked(body)); !strings.Contains(body, `data-secret="`) {
		b.Fatalf("%s sees no form:\n%s", email, body)
	}
	return b.row(email)
}

func (s *server) paid(r identity.SignUp, card string) {
	s.Helper()
	if err := s.shop.sim.PayAs(stripeKey, r.Session, stripesim.Buyer{Card: card}); err != nil {
		s.Fatal(err)
	}
}

func (s *server) sub(id string) payments.Subscription {
	return do[payments.Subscription](s.shop, "subscription.get", map[string]any{"id": id})
}

// A trial from the front page into its workspace, whoever is first to see
// that the card was given.
func TestTrialToWorkspace(t *testing.T) {
	s := newServer(t)
	b := s.browser()
	r := b.toCard("/start/ideas?plan=trial", "ana@example.test")
	if r.Agreed == "" || !strings.Contains(r.Agreed, "$12.00 a month for Ideas, monthly and $5.00 a month for Personal, for the first time on March 3, 2027") || r.AgreedAt == nil || r.AgreedFrom == "" {
		t.Errorf("agreed %q at %v from %q", r.Agreed, r.AgreedAt, r.AgreedFrom)
	}
	if status, body := b.get("/start/done"); status != 200 || !strings.Contains(body, `data-secret="`) {
		t.Errorf("came back without paying: %d", status)
	}
	s.paid(r, "ana's card")
	var wg sync.WaitGroup
	for range 4 { // two processes sweep while the browser asks
		wg.Go(s.sweep)
		wg.Go(func() { s.deps.Work(context.Background(), r.ID) })
	}
	wg.Wait()
	s.deps.Work(context.Background(), r.ID)
	r = s.row("ana@example.test")
	if r.State != identity.SignUpDone || r.TenantID != 100 || r.Problem != "" {
		t.Fatalf("%+v", r)
	}
	req := httptest.NewRequest(http.MethodGet, "/start/done", nil)
	req.AddCookie(&http.Cookie{Name: "axiom_signup", Value: b.cookies["axiom_signup"]})
	w := httptest.NewRecorder()
	s.procs[0].ServeHTTP(w, req)
	if to := w.Header().Get("Location"); to != "https://axiom.test/invite#300" {
		t.Errorf("sent to %q", to)
	}
	bundle, plan := s.sub(r.Subscription), s.sub(r.PlanSubscription)
	if bundle.Status != "trialing" || plan.Status != "trialing" || bundle.TrialEnd != plan.TrialEnd || bundle.TrialEnd != "2027-03-03T12:00:00Z" || bundle.Customer != plan.Customer {
		t.Errorf("subscriptions %+v and %+v", bundle, plan)
	}
	if m := plan.Metadata; m["company"] != "co-ana@example.test" || m["item"] != "p1" || m["signUp"] == "" || bundle.Metadata["item"] != "i1" {
		t.Errorf("metadata %v and %v", bundle.Metadata, m)
	}
	h := s.shop
	if len(h.invs) != 1 || len(h.joined) != 2 || len(h.credits) != 1 || h.credits["trial:100"] != 10 || h.invs[r.ID].Setup != identity.InviteSetupPending || len(h.alarms) != 0 {
		t.Errorf("made %v, joined %v, gave %v, alarms %v", h.invs, h.joined, h.credits, h.alarms)
	}
	key := fmt.Sprintf("signup-%d", r.ID)
	if j := h.joined[key]; j.Subscription != bundle.ID || j.TenantID != 100 || h.reserved[key].Personal {
		t.Errorf("the bundle: %+v", j)
	}
	if j := h.joined[key+"-plan"]; j.Subscription != plan.ID || j.UserID != 200 || !h.reserved[key+"-plan"].Personal {
		t.Errorf("the plan: %+v", j)
	}
	if n := h.invs[r.ID].Note; !strings.Contains(n, "March 3, 2027: $12.00 a month for Ideas, monthly and $5.00 a month for Personal") {
		t.Errorf("the note: %q", n)
	}
	held, _ := s.deps.Places.All(context.Background())
	if len(held) != 1 || held[0].Kind != signup.PlaceRunning || held[0].Tenant != "100" || held[0].Until.Format(time.RFC3339) != bundle.TrialEnd {
		t.Errorf("held %+v", held)
	}
	if !trial.In(100) {
		t.Error("the workspace has no trial's limits")
	}
	if fmt.Sprint(s.listed) != "[ana@example.test started]" {
		t.Errorf("listed %v", s.listed)
	}
}

// Paying at once, with the browser closed on Stripe's page.
func TestSubscribeToWorkspace(t *testing.T) {
	s := newServer(t)
	r := s.browser().toCard("/start/ideas?plan=subscribe", "ana@example.test")
	s.paid(r, "")
	s.sweep()
	if s.row(r.Email).State != identity.SignUpCard {
		t.Error("Stripe is asked again before it is due")
	}
	s.pass(2 * time.Minute)
	s.sweep()
	r = s.row(r.Email)
	if a, b := s.sub(r.Subscription), s.sub(r.PlanSubscription); r.State != identity.SignUpDone || a.Status != "active" || b.Status != "active" || a.TrialEnd != "" {
		t.Errorf("%+v %+v %+v", r, a, b)
	}
	if len(s.shop.credits) != 0 {
		t.Error("credits without a trial")
	}
	if held, _ := s.deps.Places.All(context.Background()); len(held) != 0 {
		t.Errorf("held %+v", held)
	}
}

func TestPlanAlone(t *testing.T) {
	s := newServer(t)
	r := s.browser().toCard("/start/plan", "ana@example.test")
	s.paid(r, "")
	s.deps.Work(context.Background(), r.ID)
	r = s.row(r.Email)
	key := fmt.Sprintf("signup-%d", r.ID)
	if inv := s.shop.made[r.ID]; !inv.Personal || inv.TenantName != "" || r.Workspace != "" {
		t.Errorf("a plan alone made %+v", inv)
	}
	if r.State != identity.SignUpDone || r.PlanSubscription != "" || len(s.shop.joined) != 1 || s.shop.joined[key].UserID == 0 || !s.shop.reserved[key].Personal || s.shop.joined[key].Item != "p1" {
		t.Errorf("%+v %+v", r, s.shop.joined)
	}
	// Who has an account is sent to it, before a card and after
	if _, body := s.browser().get("/start/plan"); strings.Contains(body, `name="workspace"`) || !strings.Contains(body, "yours alone") {
		t.Error("the form of a plan alone")
	}
	late := s.browser().toCard("/start/plan", "bo@example.test")
	if err := s.gdb.Create(&identity.User{Username: "bo", Email: "Bo@example.test", PasswordHash: "x"}).Error; err != nil {
		t.Fatal(err)
	}
	if status, body := s.browser().signUp("/start/plan", "bo@example.test"); status != http.StatusConflict || !strings.Contains(body, "Account › Tenants") {
		t.Errorf("somebody with an account: %d", status)
	}
	s.paid(late, "")
	s.shop.fail("make", errors.New("account_exists"))
	s.deps.Work(context.Background(), late.ID)
	if err := s.gdb.First(&late, late.ID).Error; err != nil || late.State != identity.SignUpRefused || late.Why != "account" || s.sub(late.Subscription).Status != "canceled" {
		t.Errorf("%+v", late)
	}
	if m := s.mails[len(s.mails)-1]; m.To != "bo@example.test" || !strings.Contains(m.Body, "Account › Tenants") {
		t.Errorf("told %+v", m)
	}
	s.deps.PlanAlone = false
	if _, body := s.browser().get("/start"); strings.Contains(body, `href="/start/plan`) {
		t.Error("the plan alone is offered where it cannot be had")
	}
	if _, body := s.browser().get("/start/plan"); !strings.Contains(body, "not open") {
		t.Error("the plan alone has a form")
	}
}

func TestMustAgree(t *testing.T) {
	s := newServer(t)
	b := s.browser()
	_, body := b.signUp("/start/ideas?plan=trial", "ana@example.test")
	f := ticked(body)
	f.Del("agree")
	if status, body := b.send(http.MethodPost, "/start/pay", f); status != 422 || !strings.Contains(body, "Tick the box") {
		t.Errorf("%d without the box", status)
	}
	s.sale.Offers[0].Items[0].Rate = "13.00"
	if status, body := b.send(http.MethodPost, "/start/pay", ticked(body)); status != 409 || !strings.Contains(body, "$13.00 a month for Ideas") {
		t.Errorf("%d after the price changed", status)
	}
	if r := s.row("ana@example.test"); r.State != identity.SignUpProved || r.Try != 0 {
		t.Errorf("%+v", r)
	}
}

// A form that ran out frees the place, and another may be opened.
func TestCardRunsOut(t *testing.T) {
	s := newServer(t)
	b := s.browser()
	r := b.toCard("/start/ideas?plan=trial", "ana@example.test")
	if err := s.shop.sim.FailPayment(stripeKey, r.Session); err != nil { // declined: they may try another card
		t.Fatal(err)
	}
	s.pass(5 * time.Minute)
	s.sweep()
	if s.row(r.Email).State != identity.SignUpCard {
		t.Error("a declined card ended the form")
	}
	if err := s.shop.sim.Expire(stripeKey, r.Session); err != nil {
		t.Fatal(err)
	}
	s.pass(5 * time.Minute)
	s.sweep()
	if held, _ := s.deps.Places.All(context.Background()); len(held) != 0 || s.row(r.Email).State != identity.SignUpProved || len(s.shop.invs) != 0 {
		t.Errorf("held %+v", held)
	}
	_, body := b.get("/start/card")
	want(t, body, "One more step")
	if _, body = b.send(http.MethodPost, "/start/pay", ticked(body)); !strings.Contains(body, `data-secret="`) {
		t.Error("no second form")
	}
	if again := s.row(r.Email); again.Session == r.Session || again.Try != 2 {
		t.Errorf("%+v", again)
	}
}

func TestElsewhereAndBack(t *testing.T) {
	s := newServer(t)
	b := s.browser()
	r := b.toCard("/start/ideas?plan=trial", "ana@example.test")
	_, body := b.send(http.MethodPost, "/start/elsewhere", nil)
	want(t, body, "Go to Stripe", `http-equiv="refresh"`)
	if strings.Contains(body, "data-secret") {
		t.Error("the form is still there")
	}
	now := s.row(r.Email)
	if old := do[payments.Session](s.shop, "checkout.get", map[string]any{"id": r.Session}); old.Status != "expired" || now.Session == r.Session {
		t.Errorf("the first form is %s", old.Status)
	}
	_, body = b.send(http.MethodPost, "/start/back", nil)
	want(t, body, "One more step")
	if old := do[payments.Session](s.shop, "checkout.get", map[string]any{"id": now.Session}); old.Status != "expired" {
		t.Errorf("the second form is %s", old.Status)
	}
	// paid in another window before going back: they go on
	b.send(http.MethodPost, "/start/pay", ticked(body))
	r = s.row(r.Email)
	s.paid(r, "")
	req := httptest.NewRequest(http.MethodPost, "/start/back", nil)
	req.AddCookie(&http.Cookie{Name: "axiom_signup", Value: b.cookies["axiom_signup"]})
	w := httptest.NewRecorder()
	s.procs[0].ServeHTTP(w, req)
	if to := w.Header().Get("Location"); to != "/start/done" {
		t.Errorf("sent to %q", to)
	}
}

// A card that had its trial is not charged, whatever the address.
func TestCardSeenBefore(t *testing.T) {
	s := newServer(t)
	s.st.Places = 5
	for i, email := range []string{"ana@example.test", "bo@example.test"} {
		b := s.browser()
		r := b.toCard("/start/ideas?plan=trial", email)
		s.paid(r, "one card")
		s.deps.Work(context.Background(), r.ID)
		r = s.row(email)
		if i == 0 {
			if r.State != identity.SignUpDone {
				t.Fatalf("%+v", r)
			}
			continue
		}
		if r.State != identity.SignUpRefused || r.TenantID != 0 || r.PlanSubscription != "" || s.sub(r.Subscription).Status != "canceled" {
			t.Errorf("%+v", r)
		}
		status, body := b.get("/start/done")
		if status != 409 {
			t.Error(status)
		}
		want(t, body, "You have had your free trial", "/start/ideas?plan=subscribe")
	}
	if n := len(s.shop.invs); n != 1 {
		t.Errorf("%d workspaces", n)
	}
	if m := s.mails[len(s.mails)-1]; m.To != "bo@example.test" || !strings.Contains(m.Body, "Nothing was charged") {
		t.Errorf("told %+v", m)
	}
	if held, _ := s.deps.Places.All(context.Background()); len(held) != 1 {
		t.Errorf("held %+v", held)
	}
	// The same card may pay
	r := s.browser().toCard("/start/ideas?plan=subscribe", "bo@example.test")
	s.paid(r, "one card")
	s.deps.Work(context.Background(), r.ID)
	if r = s.row(r.Email); r.State != identity.SignUpDone {
		t.Errorf("%+v", r)
	}
}

// One card given for two trials at once has one.
func TestOneCardTwice(t *testing.T) {
	s := newServer(t)
	s.st.Places = 5
	rows := []identity.SignUp{}
	for _, email := range []string{"ana@example.test", "bo@example.test"} {
		r := s.browser().toCard("/start/ideas?plan=trial", email)
		s.paid(r, "one card")
		rows = append(rows, r)
	}
	var wg sync.WaitGroup
	for _, r := range rows {
		wg.Go(func() { s.deps.Work(context.Background(), r.ID) })
	}
	wg.Wait()
	states := []string{s.row(rows[0].Email).State, s.row(rows[1].Email).State}
	slices.Sort(states)
	if fmt.Sprint(states) != "[done refused]" {
		t.Errorf("%v", states)
	}
}

// Whatever fails is tried again, and nothing is done twice.
func TestTriedAgain(t *testing.T) {
	for _, what := range []string{"checkout.get", "subscription.get", "subscription.create", "make", "reserve", "join", "credits"} {
		t.Run(what, func(t *testing.T) {
			s := newServer(t)
			b := s.browser()
			r := b.toCard("/start/ideas?plan=trial", "ana@example.test")
			s.paid(r, "")
			var no error = errors.New("off")
			if strings.Contains(what, ".") {
				no = connectors.Errorf(connectors.CodeUnavailable, "off")
			}
			s.shop.fail(what, no)
			s.deps.Work(context.Background(), r.ID)
			if r = s.row(r.Email); r.State == identity.SignUpDone || r.Problem == "" || r.Attempts != 1 {
				t.Fatalf("%+v", r)
			}
			if what != "checkout.get" {
				_, body := b.get("/start/done")
				want(t, body, "takes longer than it should", "we email ana@example.test")
				if v := s.look(); len(v.Stuck) != 1 || v.Stuck[0].Problem == "" {
					t.Errorf("stuck %+v", v.Stuck)
				}
			}
			s.shop.fail(what, nil)
			s.pass(time.Minute)
			s.sweep()
			if r = s.row(r.Email); r.State != identity.SignUpDone || r.Problem != "" || len(s.shop.invs) != 1 || len(s.shop.joined) != 2 || len(s.shop.credits) != 1 {
				t.Errorf("%+v", r)
			}
			if v := s.look(); len(v.Stuck) != 0 {
				t.Errorf("stuck %+v", v.Stuck)
			}
		})
	}
}

func (s *server) look() signup.View {
	s.Helper()
	v, err := s.deps.Look(context.Background())
	if err != nil {
		s.Fatal(err)
	}
	return v
}

// What cannot be finished in an hour is taken back, with the money.
func TestTakenBack(t *testing.T) {
	for _, what := range []string{"join", "make"} {
		s := newServer(t)
		b := s.browser()
		r := b.toCard("/start/ideas?plan=subscribe", "ana@example.test")
		s.paid(r, "")
		s.shop.fail(what, errors.New("off"))
		for range 20 {
			s.deps.Work(context.Background(), r.ID)
			s.pass(4 * time.Minute)
		}
		r = s.row(r.Email)
		if r.State != identity.SignUpUndone || r.TenantID != 0 || r.Why != "late" {
			t.Fatalf("%+v", r)
		}
		for _, id := range []string{r.Subscription, r.PlanSubscription} {
			sub := s.sub(id)
			pay := do[struct{ Payment string }](s.shop, "invoice.payment", map[string]any{"id": sub.Invoice}).Payment
			if sub.Status != "canceled" || pay == "" {
				t.Errorf("%+v paid by %q", sub, pay)
			}
			if _, err := s.shop.call("refund.create", map[string]any{"key": "more" + id, "paymentIntent": pay, "amount": 1}); err == nil {
				t.Error("not all of it was refunded")
			}
		}
		if what == "join" && s.shop.invs[r.ID].RevokedAt == nil {
			t.Error("the workspace is still there")
		}
		if len(s.shop.alarms) != 1 || !strings.Contains(s.shop.alarms[0], "off") {
			t.Errorf("alarms %q", s.shop.alarms)
		}
		if m := s.mails[len(s.mails)-1]; !strings.Contains(m.Body, "on its way back to your card") {
			t.Errorf("told %+v", m)
		}
		status, body := b.get("/start/done")
		if status != 503 {
			t.Error(status)
		}
		want(t, body, "could not be made")
	}
}

// A server that was off for hours still makes what was paid for.
func TestServerWasOff(t *testing.T) {
	s := newServer(t)
	r := s.browser().toCard("/start/ideas?plan=trial", "ana@example.test")
	s.paid(r, "")
	s.shop.fail("make", errors.New("off"))
	s.deps.Work(context.Background(), r.ID)
	s.shop.fail("make", nil)
	s.pass(9 * time.Hour)
	s.sweep()
	if r = s.row(r.Email); r.State != identity.SignUpDone {
		t.Errorf("%+v", r)
	}
}

// A second charge the bank refuses leaves the workspace, and is told.
func TestPlanRefused(t *testing.T) {
	s := newServer(t)
	r := s.browser().toCard("/start/ideas?plan=subscribe", "ana@example.test")
	s.paid(r, "")
	s.shop.fail("subscription.create", connectors.Errorf(connectors.CodeInvalid, "card declined").NotRetryable())
	s.deps.Work(context.Background(), r.ID)
	if r = s.row(r.Email); r.State != identity.SignUpDone || len(s.shop.joined) != 1 || len(s.shop.alarms) != 1 {
		t.Errorf("%+v %q", r, s.shop.alarms)
	}
}

func TestDisabledAccount(t *testing.T) {
	s := newServer(t)
	s.gdb.Create(&identity.User{Username: "ana", Email: "ana@example.test", PasswordHash: "$x", Disabled: true})
	_, body := s.browser().signUp("/start/ideas?plan=trial", "ana@example.test")
	want(t, body, "This account is closed")
	// disabled while the card was given
	r := s.browser().toCard("/start/ideas?plan=trial", "bo@example.test")
	s.paid(r, "")
	s.shop.fail("make", errors.New("account_disabled"))
	s.deps.Work(context.Background(), r.ID)
	if r = s.row(r.Email); r.State != identity.SignUpRefused || r.Why != "disabled" || s.sub(r.Subscription).Status != "canceled" || s.sub(r.PlanSubscription).Status != "canceled" {
		t.Errorf("%+v", r)
	}
	var left int64
	if s.gdb.Model(&identity.SignUpClaim{}).Count(&left); left != 0 {
		t.Errorf("%d claims of a trial nobody had", left)
	}
}

// Nothing on the page says why it is closed; the administrator sees it.
func TestNotSetUp(t *testing.T) {
	s := newServer(t)
	s.shop.closed = errors.New("set the Stripe connection in Billing's settings")
	for _, p := range []string{"/start", "/start/ideas"} {
		if _, body := s.browser().get(p); !strings.Contains(body, "not open to everybody yet") || strings.Contains(body, "Stripe") {
			t.Errorf("%s: %s", p, body)
		}
	}
	if v := s.look(); v.Problem != "Set the Stripe connection in Billing's settings." {
		t.Errorf("%q", v.Problem)
	}
}

func TestTooManyToday(t *testing.T) {
	s := newServer(t)
	s.st.TenantsPerDay = 1
	r := s.browser().toCard("/start/ideas?plan=subscribe", "ana@example.test")
	s.paid(r, "")
	s.deps.Work(context.Background(), r.ID)
	_, body := s.browser().signUp("/start/ideas?plan=subscribe", "bo@example.test")
	want(t, body, "Please come back tomorrow")
	s.pass(25 * time.Hour)
	_, body = s.browser().signUp("/start/ideas?plan=subscribe", "cy@example.test")
	want(t, body, "One more step")
}

// Where somebody came from is read from the link and kept.
func TestCameFrom(t *testing.T) {
	s := newServer(t)
	b := s.browser()
	_, body := b.get("/start?utm_campaign=launch&utm_source=tryaxiomai&utm_medium=email")
	want(t, body, "/start/ideas?plan=trial&amp;from=launch&amp;utm_source=tryaxiomai&amp;utm_medium=email")
	_, body = b.get("/start/ideas?plan=trial&from=launch&utm_source=tryaxiomai&utm_medium=email")
	want(t, body, `name="utm_source" value="tryaxiomai"`)
	f := who("ana@example.test")
	f.Set("from", "launch")
	f.Set("utm_source", "tryaxiomai")
	f.Set("utm_medium", "email")
	b.send(http.MethodPost, "/start/ideas?plan=trial", f)
	if r := s.row("ana@example.test"); r.Campaign != "launch" || r.Source != "tryaxiomai" || r.Medium != "email" {
		t.Errorf("%+v", r)
	}
}
