package signup_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/signup"
)

// Each step somebody takes is told once, with where they came from and what
// they pay for.
func TestToldAtEachStep(t *testing.T) {
	s := newServer(t)
	var mu sync.Mutex
	got, down := []signup.Told{}, false
	s.deps.Tell = func(_ context.Context, x signup.Told) error {
		mu.Lock()
		defer mu.Unlock()
		if down {
			return errors.New("not now")
		}
		got = append(got, x)
		return nil
	}
	tell := func() {
		t.Helper()
		if err := signup.Tell(context.Background(), s.deps); err != nil && !down {
			t.Fatal(err)
		}
	}
	b := s.browser()
	f := who("ana@example.test")
	for k, v := range map[string]string{"from": "pricing", "utm_campaign": "launch", "utm_source": "bluesky", "utm_medium": "post", "heard": " A friend\nof mine ", "news": "yes"} {
		f.Set(k, v)
	}
	b.send(http.MethodPost, "/start/ideas?plan=trial", f)
	if tell(); len(got) != 0 {
		t.Fatalf("an address nobody proved was told: %+v", got)
	}
	_, agree := b.send(http.MethodPost, "/start/code", map[string][]string{"code": {b.code("ana@example.test", 1)}})
	down = true
	tell()
	down = false
	before := s.row("ana@example.test").UpdatedAt
	tell()
	tell()
	if len(got) != 1 || !s.row("ana@example.test").UpdatedAt.Equal(before) {
		t.Fatalf("told %+v", got)
	}
	g := got[0]
	if g.Seller != 5 || g.Step != identity.SignUpProved || g.Email != "ana@example.test" || g.Name != "Ana" || g.Code != "launch" || g.Source != "bluesky" || g.Medium != "post" ||
		g.Page != "/start/ideas" || g.Heard != "A friend of mine" || !g.News || g.ConfirmedAt == "" || g.CardAt != "" || g.Item != "i1" || g.ItemName != "Ideas, monthly" || g.Plan != "month" {
		t.Errorf("%+v", g)
	}
	b.send(http.MethodPost, "/start/pay", ticked(agree))
	r := s.row("ana@example.test")
	s.paid(r, "")
	tell()
	s.deps.Work(context.Background(), r.ID)
	tell()
	tell()
	r = s.row(r.Email)
	last := got[len(got)-1]
	if len(got) != 3 || last.Step != identity.SignUpDone || last.CardAt == "" || last.Company != r.Customer || last.Subscription != r.Subscription || last.PlanSubscription != r.PlanSubscription || r.PlanSubscription == "" {
		t.Errorf("%+v", got)
	}
}

func TestToldOfThePlanAlone(t *testing.T) {
	s := newServer(t)
	var got []signup.Told
	s.deps.Tell = func(_ context.Context, x signup.Told) error { got = append(got, x); return nil }
	r := s.browser().toCard("/start/plan", "ana@example.test")
	s.paid(r, "")
	s.deps.Work(context.Background(), r.ID)
	if err := signup.Tell(context.Background(), s.deps); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Item != "p1" || got[0].ItemName != "Personal" || got[0].Subscription == "" || got[0].PlanSubscription != "" || got[0].News {
		t.Errorf("%+v", got)
	}
}

// The box for news is never ticked for anybody, and what was typed stays
// when the page is shown again.
func TestNewsAndHeard(t *testing.T) {
	s := newServer(t)
	news := `name="news" value="yes"`
	if _, body := s.browser().get("/start/ideas"); !strings.Contains(body, news) || strings.Contains(body, news+" checked") {
		t.Error("the box for news")
	}
	f := who("ana")
	f.Set("news", "yes")
	f.Set("heard", "A friend")
	_, body := s.browser().send(http.MethodPost, "/start/ideas", f)
	want(t, body, news+" checked", `value="A friend"`)
}
