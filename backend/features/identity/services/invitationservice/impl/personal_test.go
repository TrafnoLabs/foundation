package impl

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	tenantimpl "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/impl"
)

const own = 70 // mia's personal tenant

// home is mia's personal side, and the post that leaves the server.
type home struct {
	*fixture
	tenants tenantservice.Service
	post    chan factors.Letter
	down    bool
}

func newHome(t *testing.T) *home {
	h := &home{fixture: newFixture(t), post: make(chan factors.Letter, 50)}
	h.now = time.Now()
	h.tenants = tenantimpl.New(tenantimpl.WithDB(h.db))
	authz.SetTenantGuard(identity.PersonalGuard(h.db))
	authz.SetOwnTenants(identity.OwnTenants(h.db))
	factors.InstallMail(func(_ context.Context, l factors.Letter) error {
		if h.down {
			return errors.New("the mail server is away")
		}
		h.post <- l
		return nil
	})
	t.Cleanup(func() {
		authz.SetTenantGuard(nil)
		authz.SetOwnTenants(nil)
		factors.InstallMail(func(context.Context, factors.Letter) error { return factors.ErrNoWayBack })
	})
	tx := identity.Agreed(h.db)
	for _, row := range []any{&identity.Tenant{Model: db.Model{ID: own}, Name: "Mia's own", Kind: identity.TenantPersonal, PersonalOf: mia}, &identity.Membership{TenantID: own, UserID: mia},
		&identity.PrivateAddress{UserID: mia, Address: "mia@home.example"}} {
		if err := tx.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := identity.Grant(context.Background(), h.db, authz.GrantArgs{UserID: mia, RoleID: authz.RoleOwner, Resource: fmt.Sprintf("tenant:%d", own)}); err != nil {
		t.Fatal(err)
	}
	h.pol.Changed()
	return h
}

func (h *home) want(what string, got features.ServiceResponse, code string) {
	h.t.Helper()
	if got.ErrorCode != code || (code == "") != (got.Code < 300) {
		h.t.Fatalf("%s: %d %q %q, not %q", what, got.Code, got.ErrorCode, got.Message, code)
	}
}

func (h *home) to(address, about string) factors.Letter {
	h.t.Helper()
	select {
	case l := <-h.post:
		if l.To != address || !strings.Contains(l.Subject, about) {
			h.t.Fatalf("a letter to %s about %q", l.To, l.Subject)
		}
		return l
	case <-time.After(5 * time.Second):
		h.t.Fatalf("no letter to %s about %q", address, about)
	}
	return factors.Letter{}
}

func (h *home) ask(email, code string) (token string) {
	h.t.Helper()
	h.want("asking "+email, h.tenants.AskPersonal(tenantservice.AskPersonalArgs{ServiceArgs: as(mia), TenantID: own, Email: email}).Common, code)
	if code != "" {
		return ""
	}
	l := h.to(strings.ToLower(email), "asks you into")
	_, token, ok := strings.Cut(l.Path, "/invite#")
	if !ok || !strings.HasPrefix(token, identity.PersonalLink) || strings.Contains(l.Body, token) || strings.Contains(l.Subject+l.Body, "Mia's own") {
		h.t.Fatalf("the letter %+v", l)
	}
	return token
}

func (h *home) look(args features.ServiceArgs, token, code string) invitationservice.LookResponse {
	h.t.Helper()
	r := h.svc.Look(invitationservice.LookArgs{ServiceArgs: args, Token: token})
	h.want("looking", r.Common, code)
	return r
}

func (h *home) address(user uint64) string {
	h.t.Helper()
	a, err := identity.PrivateAddressOf(h.db, user)
	if err != nil {
		h.t.Fatal(err)
	}
	return a.Address
}

// session is a session of user's, who has just said their password.
func (h *home) session(user uint64) string {
	h.t.Helper()
	var u identity.User
	if err := h.db.First(&u, user).Error; err != nil {
		h.t.Fatal(err)
	}
	s, _, err := identity.Sessions{DB: h.db, Signer: h.svc.signer, Now: h.clock}.Begin(context.Background(), u, 1)
	if err != nil {
		h.t.Fatal(err)
	}
	return s.Refresh
}

// Somebody without an account gets one by the link, and the address is their
// private one, never the account's, which administrators read.
func TestPersonalLinkForSomebodyNew(t *testing.T) {
	h := newHome(t)
	token := h.ask("Ana@Home.example", "")
	h.ask("ana@home.example", "already_asked")
	l := h.look(nobody(), token, "")
	if !l.Personal || l.Email != "ana@home.example" || l.InvitedBy != "Mia" || l.TenantName != "Mia's own" || l.Me != "" || len(l.People) != 0 {
		t.Fatalf("the page shows %+v", l)
	}
	h.look(nobody(), identity.PersonalLink+"made-up", "invitation_not_found")
	h.look(nobody(), identity.PersonalLink, "invitation_not_found")
	accept := func(name string) invitationservice.AcceptResponse {
		return h.svc.Accept(invitationservice.AcceptArgs{ServiceArgs: nobody(), Token: token, Username: name, DisplayName: "Ana", Password: "a long enough one"})
	}
	h.want("somebody's username", accept("tony").Common, "username_taken")
	h.want("no username", accept("").Common, "invalid_invitation")

	var wg sync.WaitGroup
	got := make([]invitationservice.AcceptResponse, 4)
	for i := range got { // pressed at once
		wg.Go(func() { got[i] = accept(fmt.Sprintf("ana%d", i)) })
	}
	wg.Wait()
	var in invitationservice.AcceptResponse
	ok := 0
	for _, r := range got {
		if r.Common.Code == 200 {
			in, ok = r, ok+1
		} else if r.Common.ErrorCode != "invitation_accepted" {
			t.Errorf("%+v", r.Common)
		}
	}
	if ok != 1 || in.Account.TenantID != own || in.Session.Access == "" {
		t.Fatalf("%d got in: %+v", ok, in)
	}
	ana := in.Account.User.ID
	if in.Account.User.Email != "" || h.address(ana) != "ana@home.example" {
		t.Errorf("the account has %q and the private address is %q", in.Account.User.Email, h.address(ana))
	}
	if !identity.IsMember(context.Background(), h.db, own, ana) {
		t.Error("ana is not in it")
	}
	h.to("mia@home.example", "came into")
	h.look(nobody(), token, "invitation_accepted")
	h.want("leaving", h.tenants.Leave(tenantservice.LeaveArgs{ServiceArgs: as(ana), TenantID: own}).Common, "cannot_leave")
}

// Somebody with an account joins as who they are signed in as, once they
// have shown that it is them.
func TestPersonalLinkAsMe(t *testing.T) {
	h := newHome(t)
	token := h.ask("tony@example.com", "") // his account's address: the answer does not say so
	accept := func(args features.ServiceArgs, refresh string, mine bool) invitationservice.AcceptResponse {
		return h.svc.Accept(invitationservice.AcceptArgs{ServiceArgs: args, Token: token, AsMe: true, Refresh: refresh, Mine: mine})
	}
	if l := h.look(as(tony), token, ""); l.Me != "tony" || l.MyAddress || !l.SameAddress {
		t.Fatalf("the page shows %+v", l)
	}
	if l := h.look(as(gil), token, ""); l.MyAddress || l.SameAddress {
		t.Fatalf("the page shows gil %+v", l)
	}
	h.want("nobody", accept(nobody(), "", false).Common, "unauthenticated")
	h.want("not shown", accept(as(tony), "", false).Common, "confirm_needed")
	h.want("another's session", accept(as(tony), h.session(tina), false).Common, "confirm_needed")
	mias := h.session(mia)
	h.want("who asked", accept(as(mia), mias, false).Common, "already_member")
	his := h.session(tony)
	h.pass(11 * time.Minute)
	h.want("long ago", accept(as(tony), his, false).Common, "confirm_needed")
	his = h.session(tony)
	h.want("the account's address", accept(as(tony), his, false).Common, "same_address")
	if identity.IsMember(context.Background(), h.db, own, tony) {
		t.Fatal("tony is in it")
	}
	r := accept(as(tony), his, true)
	if h.want("his alone", r.Common, ""); r.Joined != own || r.Session.Access != "" {
		t.Fatalf("%+v", r)
	}
	if h.address(tony) != "tony@example.com" {
		t.Errorf("the private address is %q", h.address(tony))
	}
	h.to("mia@home.example", "came into")

	// Forwarded: who has a private address keeps it
	h.make(&identity.PrivateAddress{UserID: tina, Address: "tina@home.example"})
	token = h.ask("other@home.example", "")
	h.want("somebody else", accept(as(tina), h.session(tina), false).Common, "")
	if h.address(tina) != "tina@home.example" {
		t.Errorf("tina's address became %q", h.address(tina))
	}
}

// What was asked is limited, can be taken back, declined and ends.
func TestPersonalMails(t *testing.T) {
	h := newHome(t)
	h.ask("not an address", "invalid_tenant")
	h.want("not hers", h.tenants.AskPersonal(tenantservice.AskPersonalArgs{ServiceArgs: as(tina), TenantID: own, Email: "x@home.example"}).Common, "not_owner")
	h.down = true
	h.ask("ana@home.example", "no_mail")
	h.down = false
	token := h.ask("ana@home.example", "") // the one not mailed is no question
	second := h.ask("ben@home.example", "")
	h.ask("cal@home.example", "personal_full") // the asked are counted

	h.want("no", h.svc.Accept(invitationservice.AcceptArgs{ServiceArgs: nobody(), Token: token, No: true}).Common, "")
	h.look(nobody(), token, "invitation_accepted")
	h.ask("ana@home.example", "said_no")

	waiting := func() (ids []uint64) {
		for _, s := range h.tenants.MySides(tenantservice.MySidesArgs{ServiceArgs: as(mia)}).Sides {
			for _, a := range s.Questions {
				if a.State == "waiting" {
					ids = append(ids, a.ID)
				}
			}
		}
		return ids
	}
	take := func() {
		t.Helper()
		ids := waiting()
		if len(ids) != 1 {
			t.Fatalf("waiting: %v", ids)
		}
		h.want("taking back", h.tenants.WithdrawPersonal(tenantservice.WithdrawPersonalArgs{ServiceArgs: as(mia), QuestionID: ids[0]}).Common, "")
	}
	take()
	h.pass(time.Second)
	h.look(nobody(), second, "invitation_expired")
	for i := 3; i <= identity.PersonalMailsPerDay; i++ { // taking back wins no more of them
		h.ask(fmt.Sprintf("p%d@home.example", i), "")
		take()
	}
	h.ask("p11@home.example", "too_many_mails")

	h.db.Model(&identity.PersonalAsk{}).Where("1 = 1").Update("created_at", time.Now().Add(-25*time.Hour))
	token = h.ask("dee@home.example", "")
	h.pass(identity.PersonalAskLifetime + time.Minute)
	h.look(nobody(), token, "invitation_expired")
	h.now = time.Now()
	// Whoever asked is no longer its Owner
	h.look(nobody(), token, "")
	if err := h.db.Where("user_id = ?", mia).Delete(&authz.RoleGrant{}).Error; err != nil {
		t.Fatal(err)
	}
	h.pol.Changed()
	h.look(nobody(), token, "invitation_cancelled")
}
