package impl

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
)

const day = 24 * time.Hour

// mailbox is the letters that went out, and the process that sweeps.
type mailbox struct {
	s       *server
	letters []factors.Letter
	down    bool
	keeper  factors.Keeper
}

// mailbox gives dana an address of old, and the server a mail sender.
func (s *server) mailbox() *mailbox {
	s.t.Helper()
	b := &mailbox{s: s}
	factors.InstallMail(func(_ context.Context, l factors.Letter) error {
		if b.down {
			return fmt.Errorf("the mail server is away")
		}
		b.letters = append(b.letters, l)
		return nil
	})
	s.t.Cleanup(func() {
		factors.InstallMail(func(context.Context, factors.Letter) error { return factors.ErrNoWayBack })
	})
	s.set(10, "email", "dana@example.com")
	s.set(10, "created_at", s.now.Add(-60*day))
	b.keeper = factors.Keeper{DB: s.db, Cipher: identity.NewSigner([]byte("0123456789abcdef0123456789abcdef")).Cipher(), Now: func() time.Time { return s.now },
		Tell: func(_ context.Context, _ identity.User, n factors.Notice) { s.told = append(s.told, n.Kind) }}
	return b
}

func (s *server) set(user uint64, column string, value any) {
	s.t.Helper()
	if err := s.db.Model(&identity.User{}).Where("id = ?", user).UpdateColumn(column, value).Error; err != nil {
		s.t.Fatal(err)
	}
}

// link is the token of the last letter, of n so far.
func (b *mailbox) link(n int) string {
	b.s.t.Helper()
	if len(b.letters) != n {
		b.s.t.Fatalf("%d letters, not %d: %+v", len(b.letters), n, b.letters)
	}
	l := b.letters[n-1]
	_, token, ok := strings.Cut(l.Path, "/lost#")
	if !ok || l.To != "dana@example.com" || strings.Contains(l.Body, token) {
		b.s.t.Fatalf("the letter %+v", l)
	}
	return token
}

func (b *mailbox) after(d time.Duration, told int) {
	b.s.t.Helper()
	b.s.now = b.s.now.Add(d)
	n, err := b.keeper.SweepLost(context.Background())
	if err != nil || n != told {
		b.s.t.Fatalf("%d told, not %d: %v", n, told, err)
	}
}

func (b *browser) does(token, does string) {
	b.s.t.Helper()
	var out identitydto.LostResponse
	b.ok("lost", m{"token": token, "do": "look"}, &out)
	if out.Does != does {
		b.s.t.Fatalf("the link does %q, not %q", out.Does, does)
	}
}

// lose asks for the way back in and begins the wait.
func (b *mailbox) lose() {
	b.s.t.Helper()
	n := len(b.letters)
	x := b.s.browser()
	x.ok("step/lost", m{"id": x.password("dana").ID}, nil)
	x.ok("lost", m{"token": b.link(n + 1), "do": "start"}, nil)
	b.link(n + 2) // told at once
}

func TestLostDevice(t *testing.T) {
	s := newServer(t)
	dana := s.browser()
	dana.ok("login", login("dana", right), nil)
	key, codes := dana.turnOn()
	mail := s.mailbox()

	x := s.browser()
	id := m{"id": x.password("dana").ID}
	mail.down = true
	x.refused("step/lost", id, 409, "no_way_back")
	mail.down = false
	x.ok("step/lost", id, nil)
	x.ok("step/lost", id, nil) // it is on its way
	start := mail.link(1)
	x.does(start, "start")
	x.does(start, "start") // looking changes nothing
	x.refused("lost/return", m{"token": start, "password": right}, 410, "lost_ended")
	x.refused("lost", m{"token": start, "do": "stop"}, 410, "lost_ended")
	var begun identitydto.LostResponse
	x.ok("lost", m{"token": start, "do": "start"}, &begun)
	x.ok("lost", m{"token": start, "do": "start"}, nil)
	if begun.Until == nil || !begun.Until.Equal(s.now.Add(3*day)) {
		t.Fatalf("the wait ends %v", begun.Until)
	}
	x.does(start, "waiting")
	x.does(mail.link(2), "stop")
	var me identitydto.SessionResponse
	dana.ok("refresh", m{}, &me)
	if me.LostUntil == nil || !me.LostUntil.Equal(*begun.Until) {
		t.Fatalf("somebody signed in is not told: %+v", me)
	}

	// Told each day, by one process, then the link that lets in
	mail.after(0, 0)
	mail.after(day, 1)
	mail.after(0, 0)
	mail.after(day, 1)
	mail.link(4)
	mail.down = true
	mail.after(day, 0)
	mail.down = false
	mail.after(5*time.Minute, 0) // tried again, but not at once
	mail.after(5*time.Minute, 1)
	back := mail.link(5)
	mail.after(day, 0)
	x.refused("lost", m{"token": start, "do": "look"}, 410, "lost_ended")
	x.does(back, "return")
	x.refused("lost/return", m{"token": back, "password": "wrong"}, 403, "bad_credentials")
	x.refused("factors/list", m{}, 403, "access_denied")
	var in identitydto.SessionResponse
	x.ok("lost/return", m{"token": back, "password": right}, &in)
	if in.Step == nil || !in.Step.SetUp || in.Account != nil {
		t.Fatalf("back in with %+v", in)
	}
	x.refused("lost/return", m{"token": back, "password": right}, 410, "lost_ended")
	dana.refused("refresh", m{}, 401, "session_ended")

	// The old ones are gone, and the next sign-in asks to set up too
	next := x.password("dana")
	if !next.SetUp {
		t.Fatalf("the next sign-in: %+v", next)
	}
	x.refused("step", m{"id": next.ID, "method": "recovery", "code": codes[0]}, 404, "factor_not_found")
	var made identitydto.BeginFactorResponse
	x.ok("step/set-up", m{"id": in.Step.ID}, &made)
	if made.Key == key {
		t.Fatal("the lost phone's key again")
	}
	x.ok("step", m{"id": in.Step.ID, "factorId": fmt.Sprint(made.FactorID), "code": s.code(made.Key)}, &in)
	if in.Account == nil || in.Account.LostUntil != nil || len(in.Codes) != 10 {
		t.Fatalf("not signed in: %+v", in)
	}
	if got := strings.Join(s.told, " "); got != "added codesMade lostWaiting lostWaiting lostWaiting lostDone added" && got != "added lostWaiting lostWaiting lostWaiting lostDone added" {
		t.Fatalf("told of %s", got)
	}
}

// The account's person stops it, from their mailbox or where they are signed
// in, and then the password must change before anybody asks again.
func TestLostStopped(t *testing.T) {
	for _, from := range []string{"mail", "session", "password"} {
		t.Run(from, func(t *testing.T) {
			s := newServer(t)
			dana := s.browser()
			dana.ok("login", login("dana", right), nil)
			dana.turnOn()
			mail := s.mailbox()
			dana.refused("lost", m{"do": "stop"}, 410, "lost_ended") // there is none
			mail.lose()
			x := s.browser()
			x.refused("lost", m{"do": "stop"}, 403, "access_denied") // nobody signed in
			id := m{"id": x.password("dana").ID}
			switch from {
			case "mail":
				x.ok("lost", m{"token": mail.link(2), "do": "stop"}, nil)
			case "session":
				dana.ok("lost", m{"do": "stop"}, nil)
			}
			if from != "password" {
				mail.after(4*day, 0)
				id["id"] = x.password("dana").ID
				x.refused("step/lost", id, 409, "lost_stopped")
				dana.ok("refresh", m{}, nil)
			}
			dana.ok("account", m{"currentPassword": right, "newPassword": "another right one"}, nil)
			mail.after(4*day, 0)
			mail.link(2)
			x.ok("login", login("dana", "another right one"), nil)
		})
	}
}

func TestLostRefused(t *testing.T) {
	s := newServer(t)
	dana := s.browser()
	dana.ok("login", login("dana", right), nil)
	key, _ := dana.turnOn()
	mail := s.mailbox()
	x := s.browser()
	lost := func(code int, why string) {
		t.Helper()
		if got, reason := x.post("step/lost", m{"id": x.password("dana").ID}, nil); got != code || reason != why {
			t.Fatalf("%d %s, not %d %s", got, reason, code, why)
		}
	}
	s.set(10, "email_since", s.now.Add(-7*day)) // changed last week
	lost(409, "no_way_back")
	s.set(10, "email", "")
	s.set(10, "email_since", nil)
	lost(409, "no_way_back")
	s.set(10, "email", "dana@example.com")
	x.refused("step/lost", m{"id": "made up"}, 401, "step_ended")

	// The phone was in the other coat
	mail.lose()
	s.wait()
	step := x.password("dana")
	x.ok("step", m{"id": step.ID, "method": "app", "code": s.code(key)}, nil)
	mail.after(4*day, 0)
	mail.link(2)

	// A link that began nothing in time, and an address changed on the way
	lost(200, "")
	token := mail.link(3)
	s.now = s.now.Add(25 * time.Hour)
	x.refused("lost", m{"token": token, "do": "start"}, 410, "lost_ended")
	mail.lose()
	s.set(10, "email", "other@example.com")
	mail.after(3*day, 1)
	mail.after(day, 0)
	mail.link(5) // none to either address
}

// A tenant that asks for a second step holds back nobody's other tenants,
// and its administrators can be asked alone.
func TestTenantAsks(t *testing.T) {
	s := newServer(t)
	if err := db.Migrate(s.db, authz.Models()...); err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	identity.ContributeAccess(reg)
	pol := authz.NewPolicy(s.db, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	for _, row := range []any{&identity.Tenant{Model: db.Model{ID: 5}, Name: "Bakery"}, &identity.Membership{TenantID: 5, UserID: 10}, &identity.Membership{TenantID: 5, UserID: 11}} {
		if err := s.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pol.Grant(context.Background(), s.db, authz.GrantArgs{UserID: 10, RoleID: authz.RoleAdmin, Resource: "tenant:5"}); err != nil {
		t.Fatal(err)
	}
	pol.Changed()
	asks := func(whom string) {
		t.Helper()
		if err := s.db.Model(&identity.Tenant{}).Where("id = 5").Updates(map[string]any{"second_factor": whom, "second_factor_since": s.now}).Error; err != nil {
			t.Fatal(err)
		}
	}
	into := func(user, tenant string) identitydto.SessionResponse {
		t.Helper()
		var in identitydto.SessionResponse
		s.browser().ok("login", map[string]string{"username": user, "password": right, "tenantId": tenant}, &in)
		return in
	}
	asks(identity.AsksAdministrators)
	dana, lee := s.browser(), s.browser()
	dana.ok("login", m{"username": "dana", "password": right, "tenantId": "5"}, nil)
	lee.ok("login", m{"username": "lee", "password": right, "tenantId": "5"}, nil)
	var f identitydto.FactorsResponse
	dana.ok("factors/list", m{}, &f)
	if len(f.AskedBy) != 1 || f.AskedBy[0].Name != "Bakery" || !f.AskedBy[0].From.Equal(s.now.AddDate(0, 0, 14)) {
		t.Fatalf("asked by %+v", f.AskedBy)
	}
	dana.ok("refresh", m{}, nil)

	s.now = s.now.AddDate(0, 0, 15)
	dana.refused("refresh", m{}, 401, "session_ended")
	lee.ok("refresh", m{}, nil)
	in := into("dana", "5")
	if in.Step == nil || !in.Step.SetUp || in.Step.ForTenant != 5 || len(in.Step.Elsewhere) != 1 || in.Step.Elsewhere[0].ID != 1 {
		t.Fatalf("into the tenant that asks: %+v", in.Step)
	}
	if in := into("dana", "1"); in.Account == nil {
		t.Fatalf("into the other: %+v", in)
	}
	dana.ok("login", m{"username": "dana", "password": right, "tenantId": "1"}, nil)
	dana.refused("switch-tenant", m{"tenantId": "5"}, 403, identity.NeedsSecondStep)
	dana.turnOn()
	dana.ok("switch-tenant", m{"tenantId": "5"}, nil)
	dana.ok("refresh", m{}, nil)
	dana.ok("factors/list", m{}, &f)
	dana.ok("confirm", m{"password": right}, nil)
	dana.refused("factors/remove", m{"factorId": fmt.Sprint(f.Factors[0].ID), "password": right}, 409, "second_factor_kept_for")

	asks(identity.AsksMembers)
	lee.ok("refresh", m{}, nil)
	s.now = s.now.AddDate(0, 0, 15)
	lee.refused("refresh", m{}, 401, "session_ended")
}
