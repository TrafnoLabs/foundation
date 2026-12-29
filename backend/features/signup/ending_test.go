package signup_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/signup"
)

// ends is a trial that began, with what the other services know of it.
type ends struct {
	*server
	row    identity.SignUp
	trial  *appcatalogservice.Trial
	owners []uint64
	asked  []appcatalogservice.CancelTrialArgs
	refuse bool
	back   []string
}

func (e *ends) stands(status string, canceled, over bool) {
	e.Helper()
	var x catalog.Entitlement
	e.gdb.Where("subscription = ?", e.row.Subscription).First(&x)
	x.Status, x.Ends, x.TrialOver = status, canceled, over
	if x.StoppedAt = nil; status != "trialing" && status != "active" {
		e.mu.Lock()
		at := e.at
		e.mu.Unlock()
		x.StoppedAt = &at
	}
	if err := e.gdb.Save(&x).Error; err != nil {
		e.Fatal(err)
	}
}

func (e *ends) look() {
	e.Helper()
	if err := signup.Trials(context.Background(), e.deps); err != nil {
		e.Fatal(err)
	}
	e.row = e.server.row(e.row.Email)
}

// reminders are the mails about the trial's end.
func (e *ends) reminders() (out []guest.Message) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, m := range e.mails {
		if strings.Contains(m.Subject, "ends on") {
			out = append(out, m)
		}
	}
	return out
}

func newTrial(t *testing.T) *ends {
	s := newServer(t)
	r := s.browser().toCard("/start/ideas?plan=trial", "ana@example.test")
	s.paid(r, "")
	s.deps.Work(context.Background(), r.ID)
	e := &ends{server: s, row: s.row(r.Email), owners: []uint64{71, 72, 73}}
	if e.row.State != identity.SignUpDone {
		t.Fatalf("%+v", e.row)
	}
	until := time.Date(2027, 3, 3, 12, 0, 0, 0, time.UTC)
	e.trial = &appcatalogservice.Trial{Subscription: e.row.Subscription, Until: until, Total: "17.00", Currency: "usd",
		Charges: []appcatalogservice.Charge{{Name: "Ideas", Amount: "12.00", Interval: "month"}, {Name: "Personal", Amount: "5.00", Interval: "month"}}}
	opened := s.at
	tenant := identity.Tenant{Name: "Ana's"}
	tenant.ID = e.row.TenantID
	for _, x := range []any{&tenant, &catalog.Entitlement{SellerID: seller, Subscription: e.row.Subscription, TenantID: e.row.TenantID, Status: "trialing", PaidUntil: &until, OpenedAt: &opened}} {
		if err := s.gdb.Create(x).Error; err != nil {
			t.Fatal(err)
		}
	}
	for id, u := range map[uint64]identity.User{71: {Username: "ana", Email: "ana@example.test", PasswordHash: "x"}, 72: {Username: "bo", Email: "bo@example.test", PasswordHash: "x"}, 73: {Username: "cy", Email: "cy@example.test", PasswordHash: "x", Disabled: true}} {
		u.ID = id
		if err := s.gdb.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
	}
	d := &e.deps.Shop
	d.Trial = func(_ context.Context, tenant uint64) (*appcatalogservice.Trial, error) {
		if tenant != e.row.TenantID || e.trial == nil {
			return nil, nil
		}
		x := *e.trial
		return &x, nil
	}
	d.Owners = func(context.Context, uint64) ([]uint64, error) { return e.owners, nil }
	d.Cancel = func(a appcatalogservice.CancelTrialArgs) appcatalogservice.CancelTrialResponse {
		if e.refuse {
			return appcatalogservice.CancelTrialResponse{Common: features.ServiceResponse{Code: 502, Message: "sk_live_x"}}
		}
		e.asked = append(e.asked, a)
		e.trial.Ends = !a.Keep
		if !a.Keep {
			if err := signup.Left(context.Background(), e.deps, a.TenantID, a.Reason, a.Text); err != nil {
				t.Error(err)
			}
		}
		return appcatalogservice.CancelTrialResponse{Common: features.OK()}
	}
	d.TakeBack = func(_ context.Context, _ uint64, key string) error { e.back = append(e.back, "took "+key); return nil }
	d.GiveBack = func(_ context.Context, _ uint64, key string) error { e.back = append(e.back, "gave "+key); return nil }
	return e
}

var linked = regexp.MustCompile(`https://axiom\.test(/start/trial/\S+)`)

const theDay = 24 * time.Hour

// A week before the card is charged, whoever may pay is written to, once,
// whichever process does it and though the server was off that day.
func TestReminder(t *testing.T) {
	e := newTrial(t)
	e.pass(22 * theDay)
	if e.look(); len(e.reminders()) != 0 {
		t.Fatalf("too early: %+v", e.reminders())
	}
	e.pass(theDay + time.Hour)
	e.shop.fail("subscription.get", errors.New("Stripe is away"))
	if e.look(); len(e.reminders()) != 0 {
		t.Fatal("told without the card, with days to spare")
	}
	e.shop.fail("subscription.get", nil)
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() { _ = signup.Trials(context.Background(), e.deps) })
	}
	wg.Wait()
	e.look()
	e.pass(3 * theDay)
	e.look()
	ids := map[string]guest.Message{} // sent twice at once, a mail server takes the same mail once
	for _, m := range e.reminders() {
		ids[m.ID] = m
	}
	if len(ids) != 2 {
		t.Fatalf("mails %+v", ids)
	}
	links := map[string]bool{}
	for _, m := range ids {
		if m.To == "cy@example.test" {
			t.Error("a disabled account is written to")
		}
		if m.Subject != "Your free trial of Axiom ends on March 3, 2027" {
			t.Errorf("subject %q", m.Subject)
		}
		for _, p := range []string{"your Visa card ending in 4242 is charged $17.00, and the same every month", "Ideas: $12.00 a month", "Personal: $5.00 a month", "You need not sign in", "https://axiom.test/workbench"} {
			if !strings.Contains(m.Body, p) {
				t.Errorf("%q is not in\n%s", p, m.Body)
			}
		}
		links[linked.FindString(m.Body)] = true
	}
	if len(links) != 2 {
		t.Errorf("one link for all: %v", links)
	}
}

// Without the card's number it goes out all the same before it is too late,
// and a canceled trial is not reminded of.
func TestReminderWithout(t *testing.T) {
	e := newTrial(t)
	e.shop.fail("subscription.get", errors.New("Stripe is away"))
	e.pass(26 * theDay)
	if e.look(); len(e.reminders()) != 2 || !strings.Contains(e.reminders()[0].Body, "That day your card is charged $17.00") {
		t.Errorf("%+v", e.reminders())
	}
	e = newTrial(t)
	e.pass(26 * theDay)
	e.trial.Ends = true
	e.stands("trialing", true, false)
	if e.look(); len(e.reminders()) != 0 {
		t.Errorf("a canceled one: %+v", e.reminders())
	}
	// The bundle alone canceled, on Stripe's page: the plan is still charged
	e = newTrial(t)
	e.pass(26 * theDay)
	e.trial.Stops, e.trial.Charges, e.trial.Total = []string{"Ideas"}, e.trial.Charges[1:], "5.00"
	e.stands("trialing", true, false)
	if e.look(); len(e.reminders()) != 2 || !strings.Contains(e.reminders()[0].Body, "is charged $5.00, and") || !strings.Contains(e.reminders()[0].Body, "You canceled Ideas, which ends that day.") {
		t.Errorf("half canceled: %+v", e.reminders())
	}
	e = newTrial(t)
	e.pass(26 * theDay)
	// A personal tenant's is told to whoever signed up, at that address
	e.stands("trialing", false, false)
	if err := e.gdb.Model(&identity.Tenant{}).Where("id = ?", e.row.TenantID).Update("kind", identity.TenantPersonal).Error; err != nil {
		t.Fatal(err)
	}
	if e.look(); len(e.reminders()) != 1 || e.reminders()[0].To != "ana@example.test" {
		t.Errorf("a personal one: %+v", e.reminders())
	}
}

// The link in the mail cancels without signing in, and takes it back, only
// for who may still pay.
func TestCancelPage(t *testing.T) {
	e := newTrial(t)
	e.pass(24 * theDay)
	e.look()
	var path string
	for _, m := range e.reminders() {
		if m.To == "bo@example.test" {
			path = linked.FindStringSubmatch(m.Body)[1]
		}
	}
	b := e.browser()
	status, body := b.get(path)
	if want(t, body, "Cancel your free trial?", "March 3, 2027", "$17.00, and the same every month", "Together", "Too expensive", "Cancel the trial"); status != 200 || len(e.asked) != 0 {
		t.Fatalf("only opened: %d, asked %v", status, e.asked)
	}
	e.refuse = true
	if status, body = b.send(http.MethodPost, path, url.Values{}); status != 503 || strings.Contains(body, "sk_live") || !strings.Contains(body, "nothing was changed") {
		t.Errorf("refused: %d\n%s", status, body)
	}
	e.refuse = false
	_, body = b.send(http.MethodPost, path, url.Values{"reason": {"missing"}, "why": {" No\ncalendar "}})
	want(t, body, "Your free trial is canceled", "Nothing is charged", "until March 3, 2027", "Keep it after all")
	r := e.server.row("ana@example.test")
	if len(e.asked) != 1 || e.asked[0].Keep || r.Reason != "missing" || r.ReasonText != "No calendar" || r.Told != "" {
		t.Errorf("asked %+v, kept %q %q %q", e.asked, r.Reason, r.ReasonText, r.Told)
	}
	var told []signup.Told
	e.deps.Tell = func(_ context.Context, x signup.Told) error { told = append(told, x); return nil }
	for range 2 {
		if err := signup.Tell(context.Background(), e.deps); err != nil {
			t.Fatal(err)
		}
	}
	if len(told) != 1 || told[0].Reason != "missing" || told[0].ReasonText != "No calendar" || told[0].Step == identity.SignUpDone {
		t.Errorf("told %+v", told)
	}
	_, body = b.get(path)
	want(t, body, "Your free trial is canceled")
	_, body = b.send(http.MethodPost, path, url.Values{"keep": {"yes"}})
	if want(t, body, "Your free trial goes on", "March 3, 2027"); len(e.asked) != 2 || !e.asked[1].Keep {
		t.Errorf("asked %+v", e.asked)
	}
	for _, bad := range []string{path + "x", strings.Replace(path, ".72.", ".71.", 1), "/start/trial/1.2.x", "/start/trial/x"} {
		if status, _ := b.get(bad); status != 404 {
			t.Errorf("%s: %d", bad, status)
		}
	}
	e.st.Stopped = true // sign-ups, not cancellations
	if status, _ := b.get(path); status != 200 {
		t.Errorf("while sign-ups are stopped: %d", status)
	}
	e.owners = []uint64{71}
	if status, _ := b.send(http.MethodPost, path, url.Values{}); status != 404 || len(e.asked) != 2 {
		t.Errorf("by who may no longer pay: %d", status)
	}
	e.owners, e.trial = []uint64{72}, nil
	_, body = b.get(path)
	want(t, body, "This free trial is over")
}

// What is left of a trial's AI goes when it ends unpaid, at once when it was
// canceled and after the days of grace when its card failed, and comes back
// when it is paid for after all.
func TestAITakenBack(t *testing.T) {
	e := newTrial(t)
	e.look()
	e.pass(30 * theDay)
	e.stands("canceled", true, true)
	e.look()
	e.look()
	if len(e.back) != 1 || e.back[0] != "took trial:100" || e.row.EndedAt == nil {
		t.Fatalf("%v %+v", e.back, e.row.EndedAt)
	}
	e.stands("active", false, false)
	if err := signup.Limit(context.Background(), e.deps); err != nil {
		t.Fatal(err)
	}
	e.look()
	e.look()
	if len(e.back) != 2 || e.back[1] != "gave trial:100" || e.row.EndedAt != nil {
		t.Errorf("%v", e.back)
	}

	e = newTrial(t)
	e.pass(30 * theDay)
	e.stands("pastDue", false, false)
	if e.look(); len(e.back) != 0 {
		t.Errorf("in its days of grace: %v", e.back)
	}
	e.pass(catalog.Grace + time.Hour)
	if e.look(); len(e.back) != 1 {
		t.Errorf("after them: %v", e.back)
	}
}
