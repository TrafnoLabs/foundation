package signup_test

import (
	"context"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/enrichment"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/signup"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// server is a deployment of two processes that sells two bundles and a
// person's plan. Its clock is the test's.
type server struct {
	*testing.T
	mu      sync.Mutex
	st      signup.Settings
	sale    appcatalogservice.SignUpOffersResponse
	waiting int
	at      time.Time
	mails   []guest.Message
	listed  []string
	gdb     *gorm.DB
	deps    signup.Deps
	procs   []*gin.Engine
	shop    *shop
}

func item(id, name, rate, every string, trial bool) appcatalogservice.SaleItem {
	return appcatalogservice.SaleItem{Item: id, Name: name, Rate: rate, Interval: every, Trial: trial, SignUp: true}
}

func planItem() appcatalogservice.SaleItem {
	it := item("p1", "Personal", "5.00", "month", false)
	it.Plan = true
	return it
}

func newServer(t *testing.T) *server {
	gin.SetMode(gin.TestMode)
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, append(append(identity.Models(), authz.Models()...), catalog.Models()...)...); err != nil {
		t.Fatal(err)
	}
	s := &server{T: t, gdb: gdb, at: time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC),
		st: signup.Settings{Trials: "open", Places: 1, OfferDays: 7, TrialDays: 30, AIDollars: 10, TenantsPerDay: 20, Subscribe: true, List: "/f/f1_list"},
		sale: appcatalogservice.SignUpOffersResponse{Seller: 5, Currency: "usd",
			Offers: []appcatalogservice.SignUpOffer{
				{App: "ideas", Name: "Ideas", Description: "Catch them.", Holds: []string{"Ideas", "Docs"}, Items: []appcatalogservice.SaleItem{item("i1", "Ideas, monthly", "12.00", "month", true), item("i2", "Ideas, yearly", "120.00", "year", true)}},
				{App: "shop", Name: "Shop", Items: []appcatalogservice.SaleItem{item("s1", "Shop, monthly", "39.00", "month", true)}},
			},
			Plans: []appcatalogservice.SaleItem{planItem()}}}
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	signup.Contribute(reg, func() signup.Deps { return s.deps })
	pol := authz.NewPolicy(gdb, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil); trial.Set(nil) })
	if _, err := pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: 1, RoleID: authz.RoleSuperAdmin, Resource: "app"}); err != nil {
		t.Fatal(err)
	}
	js := natsd.StartTest(t).JS()
	now := func() time.Time { s.mu.Lock(); defer s.mu.Unlock(); return s.at }
	s.deps = signup.Deps{DB: gdb, Now: now, Places: signup.Places{JetStream: js, Now: now, Watch: &keywatch.Watch{}},
		Guest: guest.Deps{DB: gdb, JetStream: js, Now: now, Limits: guest.Limits{CodesPerHourPerIP: 1000}, Configured: func(context.Context) bool { return true },
			Send: func(_ context.Context, m guest.Message) error {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.mails = append(s.mails, m)
				return nil
			}},
		Settings: func(context.Context) signup.Settings { return s.st },
		Offers:   func(context.Context) (appcatalogservice.SignUpOffersResponse, error) { return s.sale, nil },
		Waiting:  func(context.Context) (int, error) { return s.waiting, nil },
		Listed:   func(_ context.Context, email, status string) { s.listed = append(s.listed, email+" "+status) },
		MX:       enrichment.StaticMX{"example.test": {"mx.example.test"}, "gmail.com": {"mx.google.test"}},
		Base:     func() string { return "https://axiom.test" }, PlanAlone: true}
	s.shop = newShop(s)
	s.deps.Shop = s.shop.deps()
	for range 2 {
		r := gin.New()
		signup.Register(r, func() signup.Deps { return s.deps })
		s.procs = append(s.procs, r)
	}
	return s
}

func (s *server) pass(d time.Duration) { s.mu.Lock(); s.at = s.at.Add(d); s.mu.Unlock() }

// browser is one person's, going to each process in turn.
type browser struct {
	*server
	n       int
	cookies map[string]string
}

func (s *server) browser() *browser { return &browser{server: s, cookies: map[string]string{}} }

// send asks for a page and follows where it sends the browser.
func (b *browser) send(method, path string, form url.Values) (int, string) {
	for range 6 {
		var r *http.Request
		if method == http.MethodPost {
			r = httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		} else {
			r = httptest.NewRequest(method, path, nil)
		}
		for k, v := range b.cookies {
			r.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		w := httptest.NewRecorder()
		b.n++
		b.procs[b.n%2].ServeHTTP(w, r)
		for _, c := range w.Result().Cookies() {
			if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
				b.Errorf("cookie %+v is not kept safe", c)
			}
			b.cookies[c.Name] = c.Value
		}
		if w.Code != http.StatusSeeOther {
			return w.Code, w.Body.String()
		}
		method, path = http.MethodGet, w.Header().Get("Location")
	}
	b.Fatal("sent around in circles")
	return 0, ""
}

func (b *browser) get(path string) (int, string) { return b.send(http.MethodGet, path, nil) }

func who(email string) url.Values {
	return url.Values{"name": {"Ana"}, "email": {email}, "workspace": {"Ana's"}, "every": {"month"}}
}

var sixDigits = regexp.MustCompile(`\d{6}`)

// code is the last one mailed to an address; codes go out apart from the
// answer.
func (s *server) code(to string, n int) string {
	s.Helper()
	for range 200 {
		s.mu.Lock()
		found := []string{}
		for _, m := range s.mails {
			if m.To == to && strings.Contains(m.Subject, "code") {
				found = append(found, sixDigits.FindString(m.Subject))
			}
		}
		s.mu.Unlock()
		if len(found) >= n {
			return found[n-1]
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.Fatalf("no code number %d was mailed to %s", n, to)
	return ""
}

// signUp takes somebody to the last page.
func (b *browser) signUp(path, email string) (int, string) {
	b.Helper()
	nth := 1
	b.mu.Lock()
	for _, m := range b.mails {
		if m.To == email && strings.Contains(m.Subject, "code") {
			nth++
		}
	}
	b.mu.Unlock()
	if status, body := b.send(http.MethodPost, path, who(email)); status != 200 || !strings.Contains(body, "Check your email") {
		b.Fatalf("%s: %d %s", email, status, body)
	}
	return b.send(http.MethodPost, "/start/code", url.Values{"code": {b.code(email, nth)}})
}

func want(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(body, p) {
			t.Errorf("%q is not on the page:\n%s", p, body[strings.Index(body, "<main"):])
		}
	}
}

func super() features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 1, TenantID: 1}}
}

func TestTrial(t *testing.T) {
	s := newServer(t)
	b := s.browser()
	_, body := b.get("/start?from=nl%22")
	want(t, body, "Ideas", "$12.00 a month", "/start/ideas?plan=trial&amp;from=nl%22", "Personal", "$5.00 a month")
	_, body = b.get("/start/ideas?plan=trial")
	want(t, body, "Ideas, free for 30 days", "$120.00 a year")
	status, body := b.signUp("/start/ideas?plan=trial", "ana@example.test")
	if status != 200 {
		t.Fatal(status, body)
	}
	want(t, body, "You pay nothing today", "March 3, 2027", "$12.00 a month", "$5.00 a month", "$17.00 a month", "You sign in to it with ana@example.test")
	// The only place is hers now
	other := s.browser()
	_, body = other.get("/start/ideas?plan=trial")
	want(t, body, "Every trial place is taken", "/f/f1_list?bundle=ideas")
	_, body = other.signUp("/start/ideas?plan=trial", "bo@example.test")
	want(t, body, "Every trial place is taken", "email=bo%40example.test")
	// Her own place stays hers when she looks again, and is free a little after half an hour
	s.pass(20 * time.Minute)
	_, body = b.get("/start/pay")
	want(t, body, "You pay nothing today")
	if strings.Contains(body, "terms of service") || strings.Contains(body, "privacy policy") {
		t.Error("links to terms that are not published")
	}
	s.st.Terms, s.st.Privacy = "https://example.test/terms/", "javascript:alert(1)"
	_, body = b.get("/start/pay")
	want(t, body, `By going on you agree to the <a href="https://example.test/terms/"`, "privacy policy")
	if strings.Contains(body, "javascript:") {
		t.Error("an address that is a script was let through")
	}
	s.pass(46 * time.Minute)
	_, body = other.get("/start/pay")
	want(t, body, "You pay nothing today")
}

func TestSubscribeNeverWaits(t *testing.T) {
	s := newServer(t)
	s.st.Places, s.st.Trials = 0, "closed"
	_, body := s.browser().signUp("/start/ideas?plan=subscribe", "ana@example.test")
	want(t, body, "You pay for the first time today")
	_, body = s.browser().signUp("/start/plan", "bo@example.test")
	want(t, body, "You pay for the first time today", "$5.00 a month")
	if held, _ := s.deps.Places.All(context.Background()); len(held) != 0 {
		t.Errorf("a subscription holds a place: %+v", held)
	}
}

func TestClosed(t *testing.T) {
	s := newServer(t)
	s.st.Trials, s.st.Subscribe = "closed", false
	for _, p := range []string{"/start", "/start/ideas", "/start/plan", "/start/ideas?plan=subscribe"} {
		_, body := s.browser().get(p)
		want(t, body, "not open to everybody yet", "/f/f1_list")
	}
	if _, body := s.browser().send(http.MethodPost, "/start/ideas?plan=trial", who("ana@example.test")); !strings.Contains(body, "not open") {
		t.Error("a form was taken while everything is closed")
	}
	s.st.List = "javascript:alert(1)"
	if _, body := s.browser().get("/start"); strings.Contains(body, "waiting list</a>") {
		t.Error("the list's address is not one")
	}
	if len(s.mails) != 0 {
		t.Errorf("mailed %v", s.mails)
	}
}

// Stopping sign-ups (forge 88k-5) closes the page whatever is open, and the
// links of places given; only who is at the card goes on.
func TestStopped(t *testing.T) {
	s := newServer(t)
	s.st.Trials, s.st.Subscribe = "open", true
	if _, err := signup.Give(super(), s.deps, "zoe@example.test", "Zoe", "ideas"); err != nil {
		t.Fatal(err)
	}
	link := s.link("zoe@example.test")
	card := s.browser()
	r := card.toCard("/start/ideas?plan=subscribe", "ana@example.test")
	proved := s.browser()
	_, agree := proved.signUp("/start/ideas?plan=subscribe", "bo@example.test")
	want(t, agree, "One more step")

	s.st.Stopped = true
	for _, p := range []string{"/start", "/start/ideas", "/start/plan", "/start/ideas?plan=subscribe", link} {
		_, body := s.browser().get(p)
		want(t, body, "not open to everybody yet")
	}
	if _, body := s.browser().send(http.MethodPost, "/start/ideas?plan=trial", who("cy@example.test")); !strings.Contains(body, "not open") {
		t.Error("a form was taken")
	}
	if _, body := proved.send(http.MethodPost, "/start/pay", ticked(agree)); !strings.Contains(body, "not open") || s.row("bo@example.test").State != identity.SignUpProved {
		t.Error("a card was asked for")
	}
	if _, err := signup.Give(super(), s.deps, "dee@example.test", "", ""); err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Errorf("a place was given: %v", err)
	}
	s.paid(r, "")
	s.deps.Work(context.Background(), r.ID)
	if s.row("ana@example.test").TenantID == 0 {
		t.Error("who was at the card has no workspace")
	}
	s.st.Stopped = false
	_, body := s.browser().get(link)
	want(t, body, "Ideas, free for 30 days")
}

// Those who wait come before whoever arrives now.
func TestOthersWait(t *testing.T) {
	s := newServer(t)
	s.waiting = 1
	_, body := s.browser().signUp("/start/ideas?plan=trial&offered=1", "ana@example.test")
	want(t, body, "Every trial place is taken")
}

func TestOnePlaceTwentyPeople(t *testing.T) {
	s := newServer(t)
	var wg sync.WaitGroup
	got := make(chan error, 20)
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// each process has its own Places over the one store
			p := signup.Places{JetStream: s.deps.Places.JetStream, Now: s.deps.Places.Now}
			_, err := p.Hold(context.Background(), fmt.Sprint(i), fmt.Sprintf("p%d@example.test", i), "", "ideas", 1)
			got <- err
		}()
	}
	wg.Wait()
	close(got)
	n := 0
	for err := range got {
		if err == nil {
			n++
		} else if err != signup.ErrNoPlace {
			t.Error(err)
		}
	}
	if n != 1 {
		t.Errorf("%d people got the one place", n)
	}
}

// TestForget takes a person whose account is removed out of the places, whose
// number stays what it was (forge 88k-9).
func TestForget(t *testing.T) {
	s, ctx := newServer(t), context.Background()
	p := s.deps.Places
	run, err := p.Hold(ctx, "1", "ann@example.test", "Ann", "ideas", 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Run(ctx, "1", "ann@example.test", "Ann", "ideas", "9", p.Now().Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Hold(ctx, "2", "ben@example.test", "Ben", "ideas", 5); err != nil {
		t.Fatal(err)
	}
	if err := p.Forget(ctx, "Ann@example.test"); err != nil {
		t.Fatal(err)
	}
	all, err := p.All(ctx)
	if err != nil || len(all) != 2 {
		t.Fatalf("%+v %v", all, err)
	}
	for _, x := range all {
		if x.ID == run.ID && (x.Email != "" || x.Name != identity.DeletedName) || x.ID != run.ID && x.Email != "ben@example.test" {
			t.Errorf("%+v", x)
		}
	}
	if there, err := p.Knows(ctx, "ann@example.test"); there || err != nil {
		t.Errorf("still there: %v %v", there, err)
	}
	// Nobody has the place of whoever is forgotten by having no address
	if err := p.Forget(ctx, ""); err != nil {
		t.Error(err)
	}
}

func (s *server) link(to string) string {
	s.Helper()
	for i := len(s.mails) - 1; i >= 0; i-- {
		if s.mails[i].To == to {
			if at := regexp.MustCompile(`https://axiom\.test(/start/offer/\S+)`).FindStringSubmatch(s.mails[i].Body); at != nil {
				return at[1]
			}
		}
	}
	s.Fatal("no link was mailed to " + to)
	return ""
}

func TestOffer(t *testing.T) {
	s := newServer(t)
	s.st.Places, s.st.Trials = 0, "closed" // given by hand all the same
	p, err := signup.Give(super(), s.deps, " Ana@Example.test", "Ana", "ideas")
	if err != nil || p.Kind != signup.PlaceOffered || !p.Mailed {
		t.Fatalf("%+v %v", p, err)
	}
	if fmt.Sprint(s.listed) != "[ana@example.test offered]" {
		t.Errorf("listed %v", s.listed)
	}
	link := s.link("ana@example.test")
	b := s.browser()
	_, body := b.get(link)
	want(t, body, "Ideas, free for 30 days", `value="ana@example.test"`, "readonly", `value="Ana"`)
	// The address is the place's, whatever is typed, and no code is asked
	_, body = b.send(http.MethodPost, link, who("mallory@example.test"))
	want(t, body, "You pay nothing today", "ana@example.test")
	// Not paid within half an hour, it is only offered again
	s.pass(time.Hour)
	held, _ := s.deps.Places.All(context.Background())
	if len(held) != 1 || held[0].Kind != signup.PlaceOffered || !held[0].Until.Equal(p.Until) {
		t.Errorf("held %+v", held)
	}
	for name, l := range map[string]string{"changed": link[:len(link)-2] + "xx", "of another": strings.Replace(link, p.ID, "1", 1), "without its proof": "/start/offer/" + p.ID} {
		if status, body := s.browser().get(l); status != 404 || !strings.Contains(body, "does not work any more") {
			t.Errorf("a link %s: %d", name, status)
		}
	}
	s.pass(8 * 24 * time.Hour)
	if held, _ := s.deps.Places.All(context.Background()); len(held) != 0 {
		t.Errorf("an offer that ran out still holds %+v", held)
	}
	if status, _ := s.browser().get(link); status != 404 {
		t.Error("the link of an offer that ran out works")
	}
}

func TestOfferChoosing(t *testing.T) {
	s := newServer(t)
	if _, err := signup.Give(super(), s.deps, "ana@example.test", "", ""); err != nil {
		t.Fatal(err)
	}
	b, link := s.browser(), s.link("ana@example.test")
	_, body := b.get(link)
	want(t, body, `value="ideas" checked`, `value="shop"`)
	f := who("")
	f.Set("bundle", "nothing")
	if status, body := b.send(http.MethodPost, link, f); status != 422 {
		t.Errorf("%d %s", status, body)
	}
	f.Set("bundle", "shop")
	_, body = b.send(http.MethodPost, link, f)
	want(t, body, "$39.00 a month", "$44.00 a month")
}

func TestTakeBack(t *testing.T) {
	s := newServer(t)
	p, err := signup.Give(super(), s.deps, "ana@example.test", "Ana", "ideas")
	if err != nil {
		t.Fatal(err)
	}
	link := s.link("ana@example.test")
	if again, err := signup.Give(super(), s.deps, "ana@example.test", "", ""); err != nil || again.ID != p.ID || again.Name != "Ana" || s.link("ana@example.test") != link {
		t.Errorf("given again: %+v %v", again, err)
	}
	if _, err := s.deps.Places.TakeBack(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	if status, _ := s.browser().get(link); status != 404 {
		t.Error("the link works after its place was taken back")
	}
	stranger := super()
	stranger.Principal.UserID = 2
	if _, err := signup.Give(stranger, s.deps, "bo@example.test", "", ""); err == nil {
		t.Error("somebody without the right gave a place")
	}
}

func TestCodes(t *testing.T) {
	s := newServer(t)
	s.st.Places = 5
	// A code of the guests' sign-in is no use here
	if f := guest.IssueCode(context.Background(), s.deps.Guest, "9.9.9.9", "ana@example.test", func(n string) *guest.Message {
		return &guest.Message{To: "guest", Subject: n + " is your sign-in code"}
	}); f != nil {
		t.Fatal(f.Message)
	}
	b := s.browser()
	b.send(http.MethodPost, "/start/ideas", who("ana@example.test"))
	mine, guests := s.code("ana@example.test", 1), s.code("guest", 1)
	if mine != guests {
		if status, body := b.send(http.MethodPost, "/start/code", url.Values{"code": {guests}}); status != 400 || !strings.Contains(body, "not right") {
			t.Errorf("a guest's code: %d", status)
		}
	}
	if status, _ := b.get("/start/pay"); status != 200 {
		t.Error("no way back to the code")
	}
	if _, body := b.get("/start/pay"); strings.Contains(body, "One more step") {
		t.Error("past the code without it")
	}
	bad := "000000"
	if mine == bad {
		bad = "000001"
	}
	status, body := 0, ""
	for range 5 {
		status, body = b.send(http.MethodPost, "/start/code", url.Values{"code": {bad}})
	}
	if status != http.StatusTooManyRequests || !strings.Contains(body, "try again in an hour") {
		t.Errorf("%d after five wrong codes", status)
	}
	if status, _ := b.send(http.MethodPost, "/start/code", url.Values{"code": {mine}}); status != http.StatusTooManyRequests {
		t.Errorf("the right code after the lock: %d", status)
	}
	// Asked for too often
	c := s.browser()
	c.send(http.MethodPost, "/start/ideas", who("bo@example.test"))
	for range 10 {
		status, body = c.send(http.MethodPost, "/start/again", nil)
	}
	if status != http.StatusTooManyRequests {
		t.Errorf("%d after ten codes: %s", status, body)
	}
}

// Only the owner of an address learns whether it has an account.
func TestAccounts(t *testing.T) {
	s := newServer(t)
	s.st.Places = 5
	if err := s.gdb.Create(&identity.User{Username: "ana", Email: "Ana@Example.test", PasswordHash: "x"}).Error; err != nil {
		t.Fatal(err)
	}
	a, b := s.browser(), s.browser()
	sa, one := a.send(http.MethodPost, "/start/ideas", who("ana@example.test"))
	sb, two := b.send(http.MethodPost, "/start/ideas", who("eve@example.test"))
	if sa != sb || strings.ReplaceAll(one, "ana@", "eve@") != two {
		t.Error("the page differs for an address with an account")
	}
	_, one = a.send(http.MethodPost, "/start/code", url.Values{"code": {s.code("ana@example.test", 1)}})
	want(t, one, "You have an Axiom account with ana@example.test")
}

func TestOneTrialEach(t *testing.T) {
	s := newServer(t)
	s.st.Places = 5
	if err := s.gdb.Create(&identity.SignUp{Email: "ana.b@gmail.com", EmailKey: signup.Mailbox("ana.b@gmail.com"), Trial: true, State: "done", TenantID: 9}).Error; err != nil {
		t.Fatal(err)
	}
	status, body := s.browser().signUp("/start/ideas", "an.ab+two@gmail.com")
	if status != http.StatusConflict {
		t.Error(status)
	}
	want(t, body, "You have had your free trial", "/start/ideas?plan=subscribe")
}

func TestForm(t *testing.T) {
	s := newServer(t)
	for name, c := range map[string]struct{ field, value, says string }{
		"no name":      {"name", "  ", "what we should call you"},
		"no workspace": {"workspace", "", "Give your workspace a name"},
		"no address":   {"email", "ana", "an email address we can write to"},
		"no mail":      {"email", "ana@nowhere.test", "Mail cannot reach this address"},
		"throwaway":    {"email", "ana@mailinator.com", "an address you keep"},
	} {
		f := who("ana@example.test")
		f.Set(c.field, c.value)
		status, body := s.browser().send(http.MethodPost, "/start/ideas", f)
		if status != 422 || !strings.Contains(body, c.says) {
			t.Errorf("%s: %d", name, status)
		}
	}
	f := who("ana@example.test")
	f.Set("website", "x")
	s.browser().send(http.MethodPost, "/start/ideas", f)
	f = who("ana@example.test")
	f.Set("name", "<script>alert(1)</script>")
	f.Set("workspace", "")
	if _, body := s.browser().send(http.MethodPost, "/start/ideas", f); strings.Contains(body, "<script>") {
		t.Error("what is typed is not escaped")
	}
	if len(s.mails) != 0 {
		t.Errorf("mailed %v", s.mails)
	}
	if status, body := s.browser().get("/start/code"); status != 404 || !strings.Contains(body, "Start again") {
		t.Error("a browser without a sign-up")
	}
	b := s.browser()
	b.cookies["axiom_signup"] = "1.forged"
	if status, _ := b.get("/start/pay"); status != 404 {
		t.Error("a forged cookie was taken")
	}
}

func TestPurge(t *testing.T) {
	s := newServer(t)
	s.browser().send(http.MethodPost, "/start/ideas", who("ana@example.test"))
	kept := identity.SignUp{Email: "bo@example.test", State: "done", TenantID: 9}
	s.gdb.Create(&kept)
	s.gdb.Model(&identity.SignUp{}).Where("1 = 1").UpdateColumn("updated_at", s.at.Add(-8*24*time.Hour))
	if err := signup.Purge(context.Background(), s.deps); err != nil {
		t.Fatal(err)
	}
	var left []identity.SignUp
	if s.gdb.Find(&left); len(left) != 1 || left[0].ID != kept.ID {
		t.Errorf("left %+v", left)
	}
}

// A card that had its trial is remembered for 24 months, and no longer.
func TestPurgeClaims(t *testing.T) {
	s := newServer(t)
	for key, at := range map[string]time.Time{"old": s.at.AddDate(0, -24, -1), "late": s.at.AddDate(0, -24, 1)} {
		if err := s.gdb.Create(&identity.SignUpClaim{Model: db.Model{CreatedAt: at}, Key: key, SignUpID: 1}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := signup.Purge(context.Background(), s.deps); err != nil {
		t.Fatal(err)
	}
	var left []identity.SignUpClaim
	if s.gdb.Find(&left); len(left) != 1 || left[0].Key != "late" {
		t.Errorf("left %+v", left)
	}
}

// The yes to being charged outlives the workspace, for three years.
func TestPurgeAfterTheWorkspace(t *testing.T) {
	s := newServer(t)
	old := identity.SignUp{Email: "bo@example.test", State: "done", TenantID: 9, Workspace: "Bo's shop", Agreed: "Charge me"}
	late := identity.SignUp{Email: "cy@example.test", State: "done", TenantID: 10, Workspace: "Cy's shop", Agreed: "Charge me"}
	here := identity.SignUp{Email: "di@example.test", State: "done", TenantID: 11, Workspace: "Di's shop"}
	for _, x := range []*identity.SignUp{&old, &late, &here} {
		if err := s.gdb.Create(x).Error; err != nil {
			t.Fatal(err)
		}
	}
	for tenant, at := range map[uint64]time.Time{9: s.at.Add(-signup.KeepYes - time.Hour), 10: s.at.Add(-time.Hour)} {
		if err := s.gdb.Create(&identity.Removal{Kind: identity.RemovalTenant, Subject: tenant, State: identity.RemovalDone, StateAt: at}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := signup.Purge(context.Background(), s.deps); err != nil {
		t.Fatal(err)
	}
	var left []identity.SignUp
	if s.gdb.Order("tenant_id").Find(&left); len(left) != 2 || left[0].ID != late.ID || left[0].Workspace != "" || left[0].Agreed == "" || left[1].Workspace != "Di's shop" {
		t.Errorf("left %+v", left)
	}
}
