package signup_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/signup"
)

// A visitor reports a page (forge 88k-5c): it is kept and those who run the
// server are told once a day of each workspace; what is no page of anybody's,
// and one visitor's flood, are not.
func TestReport(t *testing.T) {
	s := newServer(t)
	h := newShop(s)
	var told []string
	shop := h.deps()
	shop.Alarm = func(_ context.Context, key, title, body string) { told = append(told, key+" "+body) }
	s.deps.Shop = shop
	if err := s.gdb.Create(&identity.Tenant{Model: db.Model{ID: 777001}, Name: "Brooks Studio"}).Error; err != nil {
		t.Fatal(err)
	}
	const page = "/f/f777001_abc"
	b := s.browser()
	if code, body := b.get(signup.ReportLink(page)); code != http.StatusOK || !strings.Contains(body, page) || !strings.Contains(body, "card numbers") {
		t.Fatalf("the form: %d %s", code, body)
	}
	for _, bad := range []string{"/f/f999_x", "//evil.test/777001", "https://evil.test/777001", ""} {
		if code, _ := b.get(signup.ReportLink(bad)); code != http.StatusNotFound {
			t.Errorf("%q: %d", bad, code)
		}
	}
	send := func(kind, why string) int {
		code, _ := b.send(http.MethodPost, signup.ReportPath, url.Values{"page": {page}, "kind": {kind}, "why": {why}})
		return code
	}
	if send("nonsense", "") != http.StatusBadRequest {
		t.Error("a reason nobody offered")
	}
	for i := range 5 {
		if code := send("pretends", "It asks for my bank's password <b>"); code != http.StatusOK {
			t.Fatalf("report %d: %d", i, code)
		}
	}
	if code := send("spam", ""); code != http.StatusTooManyRequests {
		t.Errorf("a sixth: %d", code)
	}
	v := s.look()
	if len(v.Reports) != 5 || v.Reports[0].Tenant != "Brooks Studio" || v.Reports[0].Page != page || !strings.HasPrefix(v.Reports[0].Kind, "It pretends") || v.Reports[0].Why != "It asks for my bank's password <b>" {
		t.Fatalf("on the list: %+v", v.Reports)
	}
	if len(told) != 1 || !strings.Contains(told[0], "Brooks Studio") {
		t.Errorf("told %v", told)
	}
	nobody := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: 99, TenantID: 777001}}
	if signup.Seen(nobody, s.deps, v.Reports[0].ID) == nil {
		t.Error("anybody takes a report away")
	}
	if err := signup.Seen(super(), s.deps, v.Reports[0].ID); err != nil {
		t.Fatal(err)
	}
	if signup.Seen(super(), s.deps, v.Reports[0].ID) == nil {
		t.Error("seen twice")
	}
	if len(s.look().Reports) != 4 {
		t.Error("it stayed on the list")
	}
	s.pass(366 * 24 * time.Hour)
	if err := signup.Purge(context.Background(), s.deps); err != nil {
		t.Fatal(err)
	}
	var left int64
	if s.gdb.Model(&identity.PageReport{}).Count(&left); left != 4 {
		t.Errorf("%d are kept a year later, not the 4 nobody looked at", left)
	}
}

// What whoever gives places sees of how it goes.
func TestFigures(t *testing.T) {
	s := newServer(t)
	at := func(ago time.Duration) *time.Time { x := s.deps.Now().Add(-ago); return &x }
	day := 24 * time.Hour
	for _, r := range []identity.SignUp{
		{Email: "a", Trial: true, TenantID: 11, State: identity.SignUpDone, DoneAt: at(3 * day), PaidAt: at(3 * day)},
		{Email: "b", TenantID: 12, State: identity.SignUpDone, DoneAt: at(3 * day), PaidAt: at(3 * day)},
		{Email: "c", Trial: true, TenantID: 13, State: identity.SignUpDone, DoneAt: at(0), PaidAt: at(0)},
		{Email: "old", Trial: true, TenantID: 14, State: identity.SignUpDone, DoneAt: at(40 * day), PaidAt: at(40 * day)},
		{Email: "stopped", App: "ideasbundle", State: identity.SignUpCard, ProvedAt: at(5 * time.Hour)},
		{Email: "thinking", State: identity.SignUpCard, ProvedAt: at(time.Minute)},
		{Email: "no code", State: identity.SignUpAsked},
	} {
		r.EmailKey = r.Email
		if err := s.gdb.Create(&r).Error; err != nil {
			t.Fatal(err)
		}
	}
	f := s.look().Figures
	if len(f.Days) != 2 || f.Days[0].Trials != 1 || f.Days[0].Subscribed != 0 || f.Days[1].Trials != 1 || f.Days[1].Subscribed != 1 {
		t.Errorf("by day: %+v", f.Days)
	}
	if f.Today != 1 || f.DayCap != s.st.TenantsPerDay || len(f.AtCard) != 1 || f.AtCard[0].Email != "stopped" || f.AtCard[0].Bundle != "ideasbundle" {
		t.Errorf("%+v", f)
	}
}
