package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

const (
	homeMail = "dana@home.example"
	nextMail = "dana@next.example"
)

// letterbox is what the server mailed, safe to read while it mails.
type letterbox struct {
	s    *server
	sent chan factors.Letter
	down bool
}

func (s *server) letterbox() *letterbox {
	p := &letterbox{s: s, sent: make(chan factors.Letter, 50)}
	factors.InstallMail(func(_ context.Context, l factors.Letter) error {
		if p.down {
			return fmt.Errorf("%s was refused", l.To)
		}
		p.sent <- l
		return nil
	})
	s.t.Cleanup(func() {
		factors.InstallMail(func(context.Context, factors.Letter) error { return factors.ErrNoWayBack })
	})
	return p
}

// to is the next letter, which must go to an address.
func (p *letterbox) to(address, about string) factors.Letter {
	p.s.t.Helper()
	select {
	case l := <-p.sent:
		if l.To != address || !strings.Contains(l.Subject, about) {
			p.s.t.Fatalf("a letter to %s about %q, not to %s about %q", l.To, l.Subject, address, about)
		}
		return l
	case <-time.After(5 * time.Second):
		p.s.t.Fatalf("no letter to %s about %q", address, about)
	}
	return factors.Letter{}
}

func (p *letterbox) none() {
	p.s.t.Helper()
	select {
	case l := <-p.sent:
		p.s.t.Fatalf("a letter to %s about %q", l.To, l.Subject)
	case <-time.After(150 * time.Millisecond):
	}
}

var sixDigits = regexp.MustCompile(`\d{6}`)

func (p *letterbox) code(address string) string {
	p.s.t.Helper()
	return sixDigits.FindString(p.to(address, "is your code").Subject)
}

// give confirms address as the private one of who is signed in.
func (p *letterbox) give(b *browser, address string) {
	p.s.t.Helper()
	b.ok("confirm", m{"password": right}, nil)
	b.ok("private-address/give", m{"address": address}, nil)
	b.ok("private-address/confirm", m{"code": p.code(address)}, nil)
}

// side makes dana a personal side, and lee somebody in it.
func (s *server) side() {
	s.t.Helper()
	tx := identity.Agreed(s.db)
	for _, row := range []any{&identity.Tenant{Model: db.Model{ID: 7}, Name: "Dana's own", Kind: identity.TenantPersonal, PersonalOf: 10}, &identity.Membership{TenantID: 7, UserID: 10}} {
		if err := tx.Create(row).Error; err != nil {
			s.t.Fatal(err)
		}
	}
}

func TestPrivateAddress(t *testing.T) {
	s := newServer(t)
	s.set(10, "email", "dana@example.com")
	mail := s.letterbox()
	dana := s.browser()
	dana.refused("private-address", m{}, 403, "access_denied")
	dana.ok("login", login("dana", right), nil)
	at := func() (out identitydto.PrivateAddressResponse) { dana.ok("private-address", m{}, &out); return out }
	if a := at(); a.Address != "" {
		t.Fatalf("an address from nowhere: %+v", a)
	}
	s.now = s.now.Add(11 * time.Minute)
	dana.ok("refresh", m{}, nil)
	dana.refused("private-address/give", m{"address": homeMail}, 403, "confirm_needed")
	dana.ok("confirm", m{"password": right}, nil)
	dana.refused("private-address/give", m{"address": "home"}, 400, "invalid_address")
	dana.refused("private-address/give", m{"address": ""}, 400, "invalid_address")
	dana.refused("private-address/give", m{"address": "Dana@example.com"}, 409, "same_address")
	mail.down = true
	dana.refused("private-address/give", m{"address": homeMail}, 409, "no_mail")
	mail.down = false

	dana.ok("private-address/give", m{"address": homeMail}, nil)
	code := mail.code(homeMail)
	if a := at(); a.Address != "" || a.Pending != homeMail {
		t.Fatalf("before the code: %+v", a)
	}
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	dana.refused("private-address/confirm", m{"code": wrong}, 403, "wrong_code")
	lee := s.browser()
	lee.ok("login", login("lee", right), nil)
	lee.refused("private-address/confirm", m{"code": code}, 403, "code_ended") // it is not his
	dana.ok("private-address/confirm", m{"code": code}, nil)
	if a := at(); a.Address != homeMail || a.Pending != "" || a.Since == nil {
		t.Fatalf("after the code: %+v", a)
	}
	dana.refused("private-address/confirm", m{"code": code}, 403, "code_ended")
	mail.none()

	// Another: the old one is told, and one code too late or after five wrong
	dana.ok("private-address/give", m{"address": nextMail}, nil)
	code = mail.code(nextMail)
	for range 5 {
		dana.refused("private-address/confirm", m{"code": wrong}, 403, "wrong_code")
	}
	dana.refused("private-address/confirm", m{"code": code}, 403, "code_ended")
	dana.ok("private-address/give", m{"address": nextMail}, nil)
	code = mail.code(nextMail)
	s.now = s.now.Add(16 * time.Minute)
	dana.ok("refresh", m{}, nil)
	dana.refused("private-address/confirm", m{"code": code}, 403, "code_ended")
	mail.give(dana, nextMail)
	if l := mail.to(homeMail, "changed"); strings.Contains(l.Body, nextMail) {
		t.Fatalf("the old address is told the new one: %s", l.Body)
	}
	dana.refused("private-address/give", m{"address": homeMail}, 429, "too_many_codes")
	s.now = s.now.Add(time.Hour)
	dana.ok("refresh", m{}, nil)
	dana.ok("confirm", m{"password": right}, nil)
	dana.ok("private-address/give", map[string]any{"address": "dana@example.com", "mine": true}, nil)
}

// Nobody but its person is given it, whatever they ask, and no log has it.
func TestPrivateAddressIsPrivate(t *testing.T) {
	var out strings.Builder
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
	if err := logging.Setup(&out, "json", slog.LevelDebug); err != nil {
		t.Fatal(err)
	}
	s := newServer(t)
	mail := s.letterbox()
	dana, lee := s.browser(), s.browser()
	dana.ok("login", login("dana", right), nil)
	mail.give(dana, homeMail)
	mail.down = true
	dana.refused("private-address/give", m{"address": nextMail}, 409, "no_mail")
	mail.down = false
	lee.ok("login", login("lee", right), nil)
	for _, at := range []string{"private-address", "refresh", "account", "factors/list"} {
		var got json.RawMessage
		lee.ok(at, m{}, &got)
		if strings.Contains(string(got), "home.example") {
			t.Errorf("%s gives lee %s", at, got)
		}
	}
	// A user, as every list of users and each export has it, holds none
	var u identity.User
	if err := s.db.First(&u, 10).Error; err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(u); strings.Contains(string(raw), "home.example") {
		t.Errorf("a user holds it: %s", raw)
	}
	if out.Len() == 0 || strings.Contains(out.String(), "home.example") || strings.Contains(out.String(), "next.example") {
		t.Errorf("the log: %s", out.String())
	}
}

func TestForgotPassword(t *testing.T) {
	s := newServer(t)
	s.set(10, "email", "dana@example.com")
	mail := s.letterbox()
	dana := s.browser()
	dana.ok("login", login("dana", right), nil)
	x := s.browser()
	x.ok("password/forgot", m{"username": "dana"}, nil) // has only the account's address
	x.ok("password/forgot", m{"username": "nobody"}, nil)
	mail.none()
	mail.give(dana, homeMail)
	x.ok("password/forgot", m{"username": " Dana "}, nil)
	link := strings.TrimPrefix(mail.to(homeMail, "new password").Path, "/lost#")
	x.ok("password/forgot", m{"username": "dana"}, nil) // one is on its way
	mail.none()
	var does identitydto.LostResponse
	x.ok("lost", m{"token": link, "do": "look"}, &does)
	if does.Does != factors.LinkSetsPassword || does.Username != "dana" {
		t.Fatalf("the link %+v", does)
	}
	x.refused("password/new", m{"token": link, "password": "short"}, 400, "invalid_account")
	x.refused("password/new", m{"token": "password.made up", "password": "another right one"}, 410, "lost_ended")
	x.refused("password/new", m{"token": "password.", "password": "another right one"}, 410, "lost_ended")
	x.ok("password/new", m{"token": link, "password": "another right one"}, nil)
	x.refused("password/new", m{"token": link, "password": "a third right one"}, 410, "lost_ended")
	dana.refused("refresh", m{}, 401, "session_ended")
	x.refused("login", login("dana", right), 401, "bad_credentials")
	x.ok("login", login("dana", "another right one"), nil)

	// Too late, and with a second step the link is no way round it
	s.now = s.now.Add(time.Hour)
	x.ok("password/forgot", m{"username": "dana"}, nil)
	link = strings.TrimPrefix(mail.to(homeMail, "new password").Path, "/lost#")
	s.now = s.now.Add(61 * time.Minute)
	x.refused("password/new", m{"token": link, "password": right}, 410, "lost_ended")
	x.ok("password/forgot", m{"username": "dana"}, nil)
	link = strings.TrimPrefix(mail.to(homeMail, "new password").Path, "/lost#")
	x.ok("login", login("dana", "another right one"), nil)
	x.turnOn()
	s.browser().ok("password/new", m{"token": link, "password": right}, nil)
	if step := s.browser().password("dana"); step.SetUp || !slices.Contains(step.Methods, "app") {
		t.Fatalf("after a new password: %+v", step)
	}
}

// What an administrator changes does not open a personal side: the next
// sign-in asks for a code from the private address.
func TestAskedForTheAddress(t *testing.T) {
	s := newServer(t)
	mail := s.letterbox()
	dana := s.browser()
	dana.ok("login", login("dana", right), nil)
	if err := identity.ProveAddress(s.db, 10); err != nil { // no address yet
		t.Fatal(err)
	}
	mail.give(dana, homeMail)
	if err := identity.ProveAddress(s.db, 10); err != nil { // no side yet
		t.Fatal(err)
	}
	s.browser().ok("login", login("dana", right), nil)
	s.side()
	prove := func() {
		t.Helper()
		if err := identity.ProveAddress(s.db, 10); err != nil {
			t.Fatal(err)
		}
	}
	prove()
	x := s.browser()
	step := x.password("dana")
	if step.SetUp || fmt.Sprint(step.Methods) != "[address]" {
		t.Fatalf("the step %+v", step)
	}
	id := m{"id": step.ID}
	var to identitydto.MailStepResponse
	x.ok("step/mail", id, &to)
	if to.Address != "d…@home.example" {
		t.Fatalf("mailed to %q", to.Address)
	}
	code := mail.code(homeMail)
	x.refused("step", m{"id": step.ID, "method": "address", "code": "not it"}, 403, "wrong_code")
	x.refused("step", m{"id": step.ID, "method": "app", "code": code}, 403, "wrong_code")
	x.refused("step/set-up", id, 401, "step_ended")
	x.refused("step/lost", id, 401, "step_ended")
	var in identitydto.SessionResponse
	x.ok("step", m{"id": step.ID, "method": "address", "code": code}, &in)
	if in.Account == nil {
		t.Fatalf("not signed in: %+v", in)
	}
	x.refused("step/mail", id, 401, "step_ended")
	s.browser().ok("login", login("dana", right), nil)

	// A second step to set up comes after it, and one there is says enough
	prove()
	s.set(10, "must_set_up", true)
	step = x.password("dana")
	x.ok("step/mail", m{"id": step.ID}, nil)
	in = identitydto.SessionResponse{}
	x.ok("step", m{"id": step.ID, "method": "address", "code": mail.code(homeMail)}, &in)
	if in.Step == nil || !in.Step.SetUp || in.Account != nil {
		t.Fatalf("after the code: %+v", in)
	}
	var made identitydto.BeginFactorResponse
	x.ok("step/set-up", m{"id": in.Step.ID}, &made)
	x.ok("step", m{"id": in.Step.ID, "factorId": fmt.Sprint(made.FactorID), "code": s.code(made.Key)}, nil)
	prove()
	s.wait()
	step = x.password("dana")
	x.ok("step", m{"id": step.ID, "method": "app", "code": s.code(made.Key)}, nil)
	var u identity.User
	if s.db.First(&u, 10); u.ProveAddress {
		t.Fatal("still asked after a second step")
	}
}

// The letters that let somebody back in go to the private address once it is
// old enough, and by the account's own they lead to it.
func TestWayBackPrivately(t *testing.T) {
	for _, old := range []bool{true, false} {
		t.Run(fmt.Sprint(old), func(t *testing.T) {
			s := newServer(t)
			dana := s.browser()
			dana.ok("login", login("dana", right), nil)
			mail := s.letterbox()
			mail.give(dana, homeMail)
			s.side()
			dana.turnOn()
			s.set(10, "email", "dana@example.com")
			s.set(10, "created_at", s.now.Add(-60*day))
			to := "dana@example.com"
			if old {
				s.now, to = s.now.Add(31*day), homeMail
			}
			keeper := factors.Keeper{DB: s.db, Cipher: identity.NewSigner([]byte("0123456789abcdef0123456789abcdef")).Cipher(), Now: func() time.Time { return s.now }, Tell: func(context.Context, identity.User, factors.Notice) {}}
			x := s.browser()
			x.ok("step/lost", m{"id": x.password("dana").ID}, nil)
			token := func(about string) string { return strings.TrimPrefix(mail.to(to, about).Path, "/lost#") }
			x.ok("lost", m{"token": token("Get"), "do": "start"}, nil)
			token("")
			var back string
			for range 3 {
				s.now = s.now.Add(day)
				if _, err := keeper.SweepLost(context.Background()); err != nil {
					t.Fatal(err)
				}
				back = token("")
			}
			var in identitydto.SessionResponse
			x.ok("lost/return", m{"token": back, "password": right}, &in)
			if in.Step == nil || in.Step.SetUp != old {
				t.Fatalf("back in: %+v", in.Step)
			}
		})
	}
}

func TestNewBrowserIsTold(t *testing.T) {
	s := newServer(t)
	mail := s.letterbox()
	dana := s.browser()
	dana.ok("login", login("dana", right), nil)
	mail.give(dana, homeMail)
	s.side()
	if dana.cookies["foundation_device"] != nil {
		t.Fatal("a cookie outside a personal side")
	}
	dana.ok("switch-tenant", m{"tenantId": "7"}, nil) // the first is no news
	if dana.cookies["foundation_device"] == nil {
		t.Fatal("no cookie")
	}
	dana.ok("login", login("dana", right), nil) // where she last was
	mail.none()
	x := s.browser()
	x.ok("login", login("dana", right), nil)
	mail.to(homeMail, "new browser")
	x.ok("switch-tenant", m{"tenantId": "1"}, nil)
	x.ok("switch-tenant", m{"tenantId": "7"}, nil)
	mail.none()
	for agent, want := range map[string]string{
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15": "with Safari on a Mac",
		"Mozilla/5.0 (Windows NT 10.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140.0":             "with Edge on Windows",
		"visit http://bad.example": "with a browser",
	} {
		if got := browserName(agent); got != want {
			t.Errorf("%s is %q", agent, got)
		}
	}
}
