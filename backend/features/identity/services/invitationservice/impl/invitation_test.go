package impl

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/identity/limits"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	tenantimpl "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/impl"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"
)

const (
	tony  = 10 // Super Administrator
	tina  = 11 // Tenant Administrator: may not offer applications
	gil   = 12 // a guest, no password
	mia   = 13 // a member elsewhere, with a password
	elena = 14 // disabled
)

// fixture is an application database with a policy, and what a setup did.
type fixture struct {
	t   *testing.T
	db  *gorm.DB
	svc *service
	pol *authz.Policy

	mu     sync.Mutex
	now    time.Time
	did    []string // "offer sales 10", "install sales as 7", "pin …", "mail …"
	mails  []guest.Message
	refuse map[string]int // app → how many installs to refuse
	noMail error
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, slices.Concat(identity.Models(), authz.Models())...); err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry()
	identity.ContributeAccess(reg)
	authz.ResourceTypes.Register(reg, authz.ResourceType{Descriptor: extensions.Descriptor{ID: "appCatalog"}, Title: "Application catalog", Parent: "app",
		Actions: []authz.Action{{Name: "offer", Title: "Offer applications", Class: authz.ClassAdmin, On: authz.OnApp}}})
	pol := authz.NewPolicy(gdb, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })

	f := &fixture{t: t, db: gdb, pol: pol, now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), refuse: map[string]int{}}
	hash, err := identity.HashPassword("mias password")
	if err != nil {
		t.Fatal(err)
	}
	f.make(&identity.Tenant{Model: db.Model{ID: 1}, Name: "Trafno"},
		&identity.User{Model: db.Model{ID: tony}, Username: "tony", DisplayName: "Tony", Email: "tony@example.com", PasswordHash: hash},
		&identity.User{Model: db.Model{ID: tina}, Username: "tina", PasswordHash: hash},
		&identity.User{Model: db.Model{ID: gil}, Username: "gil@example.com", DisplayName: "Gil", Email: "gil@example.com", PasswordHash: identity.NoPasswordGuest},
		&identity.User{Model: db.Model{ID: mia}, Username: "mia", DisplayName: "Mia", Email: "Mia@Example.com", PasswordHash: hash},
		&identity.User{Model: db.Model{ID: elena}, Username: "elena", Email: "elena@example.com", PasswordHash: hash, Disabled: true},
		&identity.Membership{TenantID: 1, UserID: tony}, &identity.Membership{TenantID: 1, UserID: mia},
		&identity.Membership{TenantID: 1, UserID: gil, Kind: identity.KindGuest})
	for u, role := range map[uint64]uint64{tony: authz.RoleSuperAdmin, tina: authz.RoleTenantAdmin} {
		if _, err := pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: u, RoleID: role, Resource: authz.OnApp}); err != nil {
			t.Fatal(err)
		}
	}
	pol.Changed()
	f.svc = f.process()
	return f
}

// process is another process's service over the same database.
func (f *fixture) process() *service {
	tenants := tenantimpl.New(tenantimpl.WithDB(f.db))
	no := func(r features.ServiceResponse) *features.ServiceResponse {
		if r.Code < 300 {
			return nil
		}
		return &r
	}
	return newService(WithDB(f.db), WithSigner(identity.NewSigner([]byte("a key for tests"))), WithWaits(time.Minute), WithNow(f.clock), WithDeps(func() Deps {
		return Deps{
			Presets: func() []invitationservice.Preset {
				return []invitationservice.Preset{{Descriptor: extensions.Descriptor{ID: "sales"}, Title: "Sales team", FirstStep: "Open CRM first.",
					Plan: invitationservice.Plan{Install: []string{"sales", "gone"}, Offer: []string{"mail"}, Pins: []invitationservice.Pin{invitationservice.AppPin("sales", "CRM")}}}}
			},
			Apps: func(features.ServiceArgs) ([]invitationservice.App, *features.ServiceResponse) {
				return []invitationservice.App{{App: "sales", Name: "CRM"}, {App: "mail", Name: "Mail"}, {App: "docsapp", Name: "Docs"}}, nil
			},
			Offer: func(args features.ServiceArgs, tenant uint64, app string) *features.ServiceResponse {
				if err := authz.Check(args.Context(), args.Principal, "appCatalog.offer", "app").Err("appCatalog.offer", "app"); err != nil {
					return args.Fail(authz.Status, err)
				}
				f.note("offer " + app)
				return nil
			},
			Install: func(args features.ServiceArgs, tenant uint64, app string) *features.ServiceResponse {
				if !authz.IsOwner(args.Context(), args.Principal) || args.Principal.TenantID != tenant {
					return refuse(args, 403, "not_owner", "the installer is not the tenant's Owner")
				}
				f.mu.Lock()
				left := f.refuse[app]
				f.refuse[app] = left - 1
				f.mu.Unlock()
				if left > 0 {
					return refuse(args, 409, "install_failed", "%s is busy", app)
				}
				f.note("install " + app)
				return nil
			},
			Pin: func(args features.ServiceArgs, pins []invitationservice.Pin) *features.ServiceResponse {
				for _, p := range pins {
					f.note("pin " + p.Title)
				}
				return nil
			},
			DeleteTenant: func(args features.ServiceArgs, tenant uint64) *features.ServiceResponse {
				return no(tenants.Delete(tenantservice.DeleteArgs{ServiceArgs: args, TenantID: tenant}).Common)
			},
			RemoveMember: func(args features.ServiceArgs, tenant, user uint64) *features.ServiceResponse {
				return no(tenants.RemoveMember(tenantservice.RemoveMemberArgs{ServiceArgs: args, TenantID: tenant, UserID: user}).Common)
			},
			CanMail: func(context.Context) bool { return true },
			Mail: func(_ context.Context, m guest.Message) error {
				f.mu.Lock()
				defer f.mu.Unlock()
				if f.noMail != nil {
					return f.noMail
				}
				f.mails = append(f.mails, m)
				f.did = append(f.did, "mail "+m.To)
				return nil
			},
			PublicBase: func() string { return "" },
		}
	}))
}

func (f *fixture) make(rows ...any) {
	f.t.Helper()
	for _, r := range rows {
		if err := f.db.Create(r).Error; err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixture) note(s string) { f.mu.Lock(); f.did = append(f.did, s); f.mu.Unlock() }

func (f *fixture) clock() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.now }

func (f *fixture) pass(d time.Duration) { f.mu.Lock(); f.now = f.now.Add(d); f.mu.Unlock() }

func (f *fixture) log() []string { f.mu.Lock(); defer f.mu.Unlock(); return slices.Clone(f.did) }

func as(user uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: 1}}
}

func nobody() features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.AnonymousPrincipal()}
}

func (f *fixture) invite(email string, plan invitationservice.Plan) identity.Invitation {
	f.t.Helper()
	r := f.svc.Create(invitationservice.CreateArgs{ServiceArgs: as(tony), Email: email, Name: "Ana Lima", TenantName: "Lima Studio", Preset: "sales", Note: "Glad you are here.",
		Plan: plan, Mail: true, Base: "https://axiom.example.com"})
	if r.Common.Code != 200 {
		f.t.Fatalf("inviting %s: %+v", email, r.Common)
	}
	return r.Invitation
}

// until waits for an invitation's status.
func (f *fixture) until(id uint64, what string, ok func(identity.Invitation) bool) identity.Invitation {
	f.t.Helper()
	var inv identity.Invitation
	for range 500 {
		if err := f.db.First(&inv, id).Error; err != nil {
			f.t.Fatal(err)
		}
		if ok(inv) {
			return inv
		}
		inv = identity.Invitation{}
		time.Sleep(10 * time.Millisecond)
	}
	f.db.First(&inv, id)
	f.t.Fatalf("the invitation is never %s: %+v", what, inv)
	return inv
}

func mailed(inv identity.Invitation) bool { return inv.MailedAt != nil }

func (f *fixture) token(id uint64) string {
	f.t.Helper()
	r := f.svc.Link(invitationservice.LinkArgs{ServiceArgs: as(tony), ID: id})
	url, token, ok := strings.Cut(r.URL, "#")
	if r.Common.Code != 200 || !ok || url != "https://axiom.example.com/invite" {
		f.t.Fatalf("link: %+v %q", r.Common, r.URL)
	}
	return token
}

var plan = invitationservice.Plan{Install: []string{"sales", "docsapp", "sales"}, Offer: []string{"mail", "sales"},
	Pins: []invitationservice.Pin{invitationservice.AppPin("sales", "CRM"), {Link: "command:open-chat", Title: "Chat"}, {Link: "command:open-chat", Title: "Again"}}}

// An invitation makes a tenant whose only member and Owner is the person,
// sets it up in order, mails the link, and is accepted once.
func TestInvite(t *testing.T) {
	f := newFixture(t)
	inv := f.until(f.invite(" Ana@Example.com ", plan).ID, "mailed", mailed)
	want := []string{"offer sales", "offer docsapp", "offer mail", "install sales", "install docsapp", "pin CRM", "pin Chat", "mail ana@example.com"}
	if got := f.log(); !slices.Equal(got, want) {
		t.Errorf("the setup did %q, want %q", got, want)
	}
	var members []identity.Membership
	f.db.Where("tenant_id = ?", inv.TenantID).Find(&members)
	if len(members) != 1 || members[0].UserID != inv.UserID || members[0].Kind != identity.KindMember {
		t.Errorf("members: %+v", members)
	}
	m := f.mails[0]
	token := f.token(inv.ID)
	for _, part := range []string{"Hello Ana Lima", "Tony invited you", "Lima Studio", "Glad you are here.", "https://axiom.example.com/invite#" + token, "Open CRM first.", "January 5, 2027"} {
		if !strings.Contains(m.Body, part) {
			t.Errorf("the email lacks %q:\n%s", part, m.Body)
		}
	}

	look := f.svc.Look(invitationservice.LookArgs{ServiceArgs: nobody(), Token: token})
	if look.Common.Code != 200 || look.TenantName != "Lima Studio" || look.InvitedBy != "Tony" || !look.Ready || look.Username != "" {
		t.Errorf("look: %+v", look)
	}
	accept := func(username, password string) invitationservice.AcceptResponse {
		return f.svc.Accept(invitationservice.AcceptArgs{ServiceArgs: nobody(), Token: token, Username: username, Password: password})
	}
	if r := accept("ana", "short"); r.Common.Code != 400 {
		t.Errorf("a short password: %+v", r.Common)
	}
	if r := accept("MIA", "a good password"); r.Common.Code != 409 || r.Common.ErrorCode != "username_taken" {
		t.Errorf("a taken username: %+v", r.Common)
	}
	r := accept("ana", "a good password")
	if r.Common.Code != 200 || r.Session.Access == "" || r.Session.Refresh == "" || r.Session.TenantID != inv.TenantID || r.Account.User.Username != "ana" || len(r.Account.Tenants) != 1 {
		t.Fatalf("accepting: %+v", r)
	}
	var u identity.User
	f.db.First(&u, inv.UserID)
	if !identity.VerifyPassword(u.PasswordHash, "a good password") || u.LastTenantID != inv.TenantID || u.DisplayName != "Ana Lima" {
		t.Errorf("the account: %+v", u)
	}
	if r := accept("ana2", "another password"); r.Common.ErrorCode != "invitation_accepted" {
		t.Errorf("accepting twice: %+v", r.Common)
	}
	if r := f.svc.Cancel(invitationservice.CancelArgs{ServiceArgs: as(tony), ID: inv.ID}); r.Common.ErrorCode != "invitation_accepted" {
		t.Errorf("cancelling an accepted one: %+v", r.Common)
	}
	if l := f.svc.List(invitationservice.ListArgs{ServiceArgs: as(tony)}); len(l.Invitations) != 1 || l.Invitations[0].Status != invitationservice.StatusAccepted || l.Invitations[0].InvitedBy != "Tony" {
		t.Errorf("list: %+v", l)
	}
}

// Only someone who may invite, create tenants and offer applications does
// anything here, and only the server sweeps.
func TestWhoMayInvite(t *testing.T) {
	f := newFixture(t)
	id := f.until(f.invite("ana@example.com", plan).ID, "mailed", mailed).ID
	for _, u := range []uint64{tina, mia, 0} {
		a := as(u)
		if u == 0 {
			a = nobody()
		}
		for op, r := range map[string]features.ServiceResponse{
			"options": f.svc.Options(invitationservice.OptionsArgs{ServiceArgs: a}).Common,
			"create":  f.svc.Create(invitationservice.CreateArgs{ServiceArgs: a, Email: "x@example.com", TenantName: "X", Base: "https://a.b"}).Common,
			"list":    f.svc.List(invitationservice.ListArgs{ServiceArgs: a}).Common,
			"link":    f.svc.Link(invitationservice.LinkArgs{ServiceArgs: a, ID: id}).Common,
			"send":    f.svc.Send(invitationservice.SendArgs{ServiceArgs: a, ID: id}).Common,
			"retry":   f.svc.Retry(invitationservice.RetryArgs{ServiceArgs: a, ID: id}).Common,
			"cancel":  f.svc.Cancel(invitationservice.CancelArgs{ServiceArgs: a, ID: id}).Common,
			"sweep":   f.svc.Sweep(invitationservice.SweepArgs{ServiceArgs: a}).Common,
		} {
			if r.Code != 403 {
				t.Errorf("user %d may %s: %+v", u, op, r)
			}
		}
	}
}

// Presets lose the applications the deployment lacks, and a plan naming
// one, a bad pin or a bad address is refused before anything is made.
func TestOptionsAndRefusals(t *testing.T) {
	f := newFixture(t)
	o := f.svc.Options(invitationservice.OptionsArgs{ServiceArgs: as(tony)})
	if o.Common.Code != 200 || !o.Mail || len(o.Apps) != 3 || len(o.Presets) != 1 || !slices.Equal(o.Presets[0].Install, []string{"sales"}) {
		t.Errorf("options: %+v", o)
	}
	good := invitationservice.CreateArgs{ServiceArgs: as(tony), Email: "ana@example.com", TenantName: "Lima", Base: "https://a.b"}
	for name, change := range map[string]func(*invitationservice.CreateArgs){
		"no email":       func(a *invitationservice.CreateArgs) { a.Email = "" },
		"bad email":      func(a *invitationservice.CreateArgs) { a.Email = "ana" },
		"no tenant name": func(a *invitationservice.CreateArgs) { a.TenantName = " " },
		"unknown app":    func(a *invitationservice.CreateArgs) { a.Plan.Install = []string{"gone"} },
		"bad pin": func(a *invitationservice.CreateArgs) {
			a.Plan.Pins = []invitationservice.Pin{{Link: "https://x", Title: "X"}}
		},
		"unknown preset": func(a *invitationservice.CreateArgs) { a.Preset = "gone" },
		"no address":     func(a *invitationservice.CreateArgs) { a.Base = "" },
		"disabled":       func(a *invitationservice.CreateArgs) { a.Email = "elena@example.com" },
	} {
		a := good
		change(&a)
		if r := f.svc.Create(a); r.Common.Code != 400 && r.Common.Code != 409 {
			t.Errorf("%s: %+v", name, r.Common)
		}
	}
	var tenants, invs int64
	f.db.Model(&identity.Tenant{}).Count(&tenants)
	f.db.Model(&identity.Invitation{}).Count(&invs)
	if tenants != 1 || invs != 0 {
		t.Errorf("refusals left %d tenants and %d invitations", tenants, invs)
	}
	f.db.Where("1 = 1").Delete(&identity.User{})
	if r := f.svc.Create(good); r.Common.ErrorCode != "no_accounts" {
		t.Errorf("in single-user mode: %+v", r.Common)
	}
}

// A failed install is tried again when its wait is over, by whichever
// process sweeps first and by only one; after the last attempt it stops
// until someone presses Try again. The mail waits for it.
func TestSetupTriedAgain(t *testing.T) {
	f := newFixture(t)
	f.refuse["docsapp"] = 2
	id := f.invite("ana@example.com", plan).ID
	inv := f.until(id, "waiting", func(i identity.Invitation) bool { return i.Setup == identity.InviteSetupPending && i.Attempts == 1 })
	if !strings.Contains(inv.Error, "docsapp is busy") {
		t.Errorf("error %q", inv.Error)
	}
	sweep := func(s *service) int {
		return s.Sweep(invitationservice.SweepArgs{ServiceArgs: features.BackgroundArgs(context.Background())}).Taken
	}
	other := f.process()
	if n := sweep(other); n != 0 {
		t.Errorf("swept %d before the wait was over", n)
	}
	f.pass(2 * time.Minute)
	if n := sweep(other) + sweep(f.svc); n != 1 {
		t.Errorf("two processes took it %d times", n)
	}
	f.until(id, "failed", func(i identity.Invitation) bool { return i.Setup == identity.InviteSetupFailed })
	if len(f.mails) != 0 {
		t.Error("mailed before the tenant was ready")
	}
	if l := f.svc.List(invitationservice.ListArgs{ServiceArgs: as(tony)}); l.Invitations[0].Status != invitationservice.StatusFailed {
		t.Errorf("status %q", l.Invitations[0].Status)
	}
	if r := f.svc.Retry(invitationservice.RetryArgs{ServiceArgs: as(tony), ID: id}); r.Common.Code != 200 {
		t.Fatalf("retry: %+v", r.Common)
	}
	f.until(id, "mailed", mailed)

	// A process that stopped in the middle leaves a lease that runs out
	f.db.Model(&identity.Invitation{}).Where("id = ?", id).Updates(map[string]any{"setup": identity.InviteSetupRunning, "lease_until": f.clock().Add(lease)})
	if n := sweep(other); n != 0 {
		t.Error("took a setup another process holds")
	}
	f.pass(lease + time.Second)
	if n := sweep(other); n != 1 {
		t.Error("left a stopped process's setup")
	}
	f.until(id, "ready", func(i identity.Invitation) bool { return i.Setup == identity.InviteSetupReady })
	if len(f.mails) != 1 {
		t.Errorf("mailed %d times", len(f.mails))
	}
}

// A guest keeps their account and gets a password; the link of theirs is
// copied only by someone who may set passwords. A member accepts with the
// password they have.
func TestPeopleWithAccounts(t *testing.T) {
	f := newFixture(t)
	g := f.until(f.invite("gil@example.com", plan).ID, "mailed", mailed)
	if g.UserID != gil || !g.Guest || g.NewUser {
		t.Errorf("Gil's invitation: %+v", g)
	}
	if r := f.svc.Accept(invitationservice.AcceptArgs{ServiceArgs: nobody(), Token: f.token(g.ID), Username: "gil", Password: "a good password"}); r.Common.Code != 200 || len(r.Account.Tenants) != 1 {
		t.Errorf("Gil accepting: %+v", r)
	}
	if !identity.IsGuest(context.Background(), f.db, 1, gil) {
		t.Error("Gil is no longer a guest where he was")
	}

	m := f.until(f.invite("mia@example.com", plan).ID, "mailed", mailed)
	token := f.token(m.ID)
	if l := f.svc.Look(invitationservice.LookArgs{ServiceArgs: nobody(), Token: token}); m.UserID != mia || l.Username != "mia" {
		t.Errorf("Mia's look: %+v", l)
	}
	if r := f.svc.Accept(invitationservice.AcceptArgs{ServiceArgs: nobody(), Token: token, Username: "eve", Password: "a new password"}); r.Common.Code != 401 {
		t.Errorf("the link alone opened Mia's account: %+v", r.Common)
	}
	r := f.svc.Accept(invitationservice.AcceptArgs{ServiceArgs: nobody(), Token: token, Password: "mias password"})
	if r.Common.Code != 200 || r.Account.User.Username != "mia" || len(r.Account.Tenants) != 2 || r.Session.TenantID != m.TenantID {
		t.Errorf("Mia accepting: %+v", r)
	}
}

// A link ends with its time, and Send starts it again; a wrong or changed
// link is no invitation.
func TestLinks(t *testing.T) {
	f := newFixture(t)
	inv := f.until(f.invite("ana@example.com", plan).ID, "mailed", mailed)
	token := f.token(inv.ID)
	look := func(tok string) features.ServiceResponse {
		return f.svc.Look(invitationservice.LookArgs{ServiceArgs: nobody(), Token: tok}).Common
	}
	other := f.until(f.invite("ben@example.com", plan).ID, "mailed", mailed)
	_, mac, _ := strings.Cut(f.token(other.ID), ".")
	id, _, _ := strings.Cut(token, ".")
	for _, bad := range []string{"", "x", id, id + ".", id + "." + mac, token + "x", "zzz." + mac} {
		if r := look(bad); r.Code != 404 {
			t.Errorf("link %q: %+v", bad, r)
		}
	}
	f.pass(identity.InviteLifetime + time.Hour)
	if r := look(token); r.ErrorCode != "invitation_expired" {
		t.Errorf("after its time: %+v", r)
	}
	if r := f.svc.Accept(invitationservice.AcceptArgs{ServiceArgs: nobody(), Token: token, Username: "ana", Password: "a good password"}); r.Common.ErrorCode != "invitation_expired" {
		t.Errorf("accepting after its time: %+v", r.Common)
	}
	f.noMail = errors.New("down")
	if r := f.svc.Send(invitationservice.SendArgs{ServiceArgs: as(tony), ID: inv.ID}); r.Common.ErrorCode != "mail_failed" {
		t.Errorf("sending while mail is down: %+v", r.Common)
	}
	f.noMail = nil
	if r := f.svc.Send(invitationservice.SendArgs{ServiceArgs: as(tony), ID: inv.ID}); r.Common.Code != 200 {
		t.Errorf("sending again: %+v", r.Common)
	}
	if r := look(token); r.Code != 200 {
		t.Errorf("after sending again: %+v", r)
	}
}

// Cancelling ends the link, deletes the tenant and closes an account that
// was never used; inviting them again opens it. A tenant with someone else
// in it stays, and so does a member's account.
func TestCancel(t *testing.T) {
	f := newFixture(t)
	inv := f.until(f.invite("ana@example.com", plan).ID, "mailed", mailed)
	token := f.token(inv.ID)
	r := f.svc.Cancel(invitationservice.CancelArgs{ServiceArgs: as(tony), ID: inv.ID})
	if r.Common.Code != 200 || r.TenantKept {
		t.Fatalf("cancelling: %+v", r)
	}
	if l := f.svc.Look(invitationservice.LookArgs{ServiceArgs: nobody(), Token: token}); l.Common.ErrorCode != "invitation_cancelled" {
		t.Errorf("a cancelled link: %+v", l.Common)
	}
	var tenants int64
	f.db.Model(&identity.Tenant{}).Where("id = ?", inv.TenantID).Count(&tenants)
	var u identity.User
	f.db.First(&u, inv.UserID)
	if tenants != 0 || !u.Disabled {
		t.Errorf("left the tenant (%d) or the account open (%v)", tenants, !u.Disabled)
	}
	again := f.until(f.invite("ana@example.com", plan).ID, "mailed", mailed)
	if again.UserID != inv.UserID || !again.NewUser {
		t.Errorf("inviting again: %+v", again)
	}
	if r := f.svc.Accept(invitationservice.AcceptArgs{ServiceArgs: nobody(), Token: f.token(again.ID), Username: "ana", Password: "a good password"}); r.Common.Code != 200 {
		t.Errorf("accepting the second: %+v", r.Common)
	}

	m := f.until(f.invite("mia@example.com", plan).ID, "mailed", mailed)
	f.make(&identity.Membership{TenantID: m.TenantID, UserID: tony})
	if r := f.svc.Cancel(invitationservice.CancelArgs{ServiceArgs: as(tony), ID: m.ID}); r.Common.Code != 200 || !r.TenantKept {
		t.Errorf("cancelling with someone else there: %+v", r)
	}
	u = identity.User{}
	f.db.First(&u, uint64(mia))
	if u.Disabled {
		t.Error("cancelling disabled a member's account")
	}
	if ts, _ := identity.TenantsOf(f.db, mia); len(ts) != 1 {
		t.Errorf("Mia is in %+v", ts)
	}
}

// The password of somebody who has an account counts against the sign-in
// limits, with those given anywhere else (forge 88l-1).
func TestAcceptIsLimited(t *testing.T) {
	f := newFixture(t)
	m := f.until(f.invite("mia@example.com", invitationservice.Plan{}).ID, "mailed", mailed)
	srv := natsd.StartTest(t)
	l := &limits.Limiter{JetStream: func() jetstream.JetStream { return srv.JS() }}
	WithLimits(l)(f.svc)
	accept := func(password string) invitationservice.AcceptResponse {
		return f.svc.Accept(invitationservice.AcceptArgs{ServiceArgs: nobody(), Token: f.token(m.ID), Password: password, Visitor: "203.0.113.7"})
	}
	for i := range 9 {
		if r := accept("wrong"); r.Common.Code != 401 {
			t.Fatalf("wrong password %d: %+v", i+1, r.Common)
		}
	}
	if a := l.Try(context.Background(), "mia", "203.0.113.7"); a.Refusal(nobody()) != nil {
		t.Fatal("the tenth was refused")
	}
	if r := accept("mias password"); r.Common.ErrorCode != "too_many_attempts" || r.RetryAfter <= 0 {
		t.Fatalf("over the limit: %+v", r)
	}
}
