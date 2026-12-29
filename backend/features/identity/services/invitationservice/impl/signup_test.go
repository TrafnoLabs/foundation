package impl

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
)

// A sign-up's tenant is made once, whoever asks, set up only once it has
// what was paid for, and with nothing that was not.
func TestSignUp(t *testing.T) {
	f := newFixture(t)
	args := invitationservice.SignUpArgs{ServiceArgs: features.ServiceArgs{Principal: features.ServicePrincipal(1)}, SignUp: 77, Email: "Ana@example.com", Name: "Ana Lima", TenantName: "Lima Studio",
		Preset: "sales", App: "docsapp", Note: "Your card is first charged on January 21.", Base: "https://axiom.example.com"}
	if r := f.svc.SignUp(invitationservice.SignUpArgs{ServiceArgs: as(tony), SignUp: 77}); r.Common.ErrorCode != "services_only" {
		t.Fatalf("a person asked for one: %+v", r.Common)
	}
	var wg sync.WaitGroup
	got := make([]invitationservice.SignUpResponse, 5)
	for i := range got {
		wg.Go(func() { got[i] = f.process().SignUp(args) })
	}
	wg.Wait()
	for _, r := range got {
		if r.Common.Code != 200 || r.Invitation.ID != got[0].Invitation.ID || r.URL != got[0].URL || !strings.HasPrefix(r.URL, "https://axiom.example.com/invite#") {
			t.Fatalf("%+v", r)
		}
	}
	var tenants, users int64
	f.db.Model(&identity.Tenant{}).Where("name = ?", "Lima Studio").Count(&tenants)
	f.db.Model(&identity.User{}).Where("email = ?", "ana@example.com").Count(&users)
	if tenants != 1 || users != 1 {
		t.Fatalf("%d tenants, %d accounts", tenants, users)
	}
	f.svc.Sweep(invitationservice.SweepArgs{ServiceArgs: args.ServiceArgs})
	if did := f.log(); len(did) != 0 {
		t.Fatalf("set up before it was paid for: %q", did)
	}
	args.Ready = true
	for range 3 {
		if r := f.svc.SignUp(args); r.Common.Code != 200 {
			t.Fatalf("%+v", r.Common)
		}
	}
	inv := f.until(got[0].Invitation.ID, "mailed", mailed)
	// the preset's CRM is not in the bundle
	if did, want := f.log(), []string{"install docsapp", "mail ana@example.com"}; !slices.Equal(did, want) {
		t.Errorf("the setup did %q, not %q", did, want)
	}
	if m := f.mails[0]; m.Subject != "Your Axiom workspace is ready" || strings.Contains(m.Body, "invited") || !strings.Contains(m.Body, "January 21") || !strings.Contains(m.Body, got[0].URL) {
		t.Errorf("the email: %+v", m)
	}
	_, token, _ := strings.Cut(got[0].URL, "#")
	if look := f.svc.Look(invitationservice.LookArgs{ServiceArgs: nobody(), Token: token}); !look.SignUp || !look.Ready || look.InvitedBy != "" {
		t.Errorf("look: %+v", look)
	}
	if r := f.svc.Cancel(invitationservice.CancelArgs{ServiceArgs: as(tony), ID: inv.ID}); r.Common.ErrorCode != "signed_up" {
		t.Errorf("an administrator deleted what somebody pays for: %+v", r.Common)
	}
	if r := f.svc.Cancel(invitationservice.CancelArgs{ServiceArgs: args.ServiceArgs, ID: inv.ID}); r.Common.Code != 200 {
		t.Errorf("the server cannot take it back: %+v", r.Common)
	}
	if r := f.svc.SignUp(args); r.Common.ErrorCode != "invitation_cancelled" {
		t.Errorf("after it was taken back: %+v", r.Common)
	}
	args.SignUp, args.Email = 78, "elena@example.com"
	if r := f.svc.SignUp(args); r.Common.ErrorCode != "account_disabled" {
		t.Errorf("a disabled account: %+v", r.Common)
	}
}

func TestPaidPlan(t *testing.T) {
	apps := []invitationservice.App{{App: "b", Requires: []string{"x", "y"}}, {App: "x"}, {App: "y"}, {App: "free", OfferedAll: true}, {App: "other"}}
	pin := func(a string) invitationservice.Pin { return invitationservice.AppPin(a, a) }
	chat := invitationservice.Pin{Link: "command:open-chat", Title: "Chat"}
	p := invitationservice.Preset{Descriptor: extensions.Descriptor{ID: "p"}, Plan: invitationservice.Plan{Install: []string{"other", "free", "x"}, Offer: []string{"y"}, Pins: []invitationservice.Pin{chat, pin("other"), pin("y"), pin("free")}}}
	got := paidPlan("b", p, apps)
	if !slices.Equal(got.Install, []string{"b", "free", "x"}) || len(got.Offer) != 0 || !slices.Equal(got.Pins, []invitationservice.Pin{chat, pin("y"), pin("free")}) {
		t.Errorf("%+v", got)
	}
	if got := paidPlan("", invitationservice.Preset{}, apps); len(got.Install) != 0 {
		t.Errorf("a plan alone installs %q", got.Install)
	}
}

// Who signs up for a plan alone gets a personal tenant and an account that
// says nothing of their address (forge 79a-3), and staff learn neither its
// name nor its link.
func TestSignUpPersonal(t *testing.T) {
	h := newHome(t)
	f := h.fixture
	args := invitationservice.SignUpArgs{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(features.LocalTenantID)}, SignUp: 90, Email: "ana@home.example", Name: "Ana Lima",
		Personal: true, Base: "https://axiom.example.com", Ready: true}
	r := f.svc.SignUp(args)
	if r.Common.Code != 200 || r.Invitation.TenantName != "A personal tenant" {
		t.Fatalf("%+v", r)
	}
	if again := f.process().SignUp(args); again.Invitation.ID != r.Invitation.ID {
		t.Fatalf("made twice: %+v", again)
	}
	var side identity.Tenant
	var u identity.User
	f.db.First(&side, r.Invitation.TenantID)
	f.db.First(&u, r.Invitation.UserID)
	if !side.Personal() || side.PersonalOf != u.ID || side.Name != "Ana’s own" || u.Email != "" || strings.Contains(u.Username, "ana") || !identity.IsMember(context.Background(), f.db, side.ID, u.ID) {
		t.Fatalf("%+v of %+v", side, u)
	}
	if row, _ := identity.PrivateAddressOf(f.db, u.ID); row.Address != "ana@home.example" {
		t.Errorf("the private address: %+v", row)
	}
	inv := f.until(r.Invitation.ID, "mailed", mailed)
	if m := f.mails[0]; !strings.Contains(m.Body, "Ana’s own") {
		t.Errorf("the email: %s", m.Body)
	}
	list := f.svc.List(invitationservice.ListArgs{ServiceArgs: as(tony)})
	if len(list.Invitations) != 1 || strings.Contains(fmt.Sprintf("%+v", list.Invitations), "own") {
		t.Errorf("staff are told %+v", list.Invitations)
	}
	h.want("its link", f.svc.Link(invitationservice.LinkArgs{ServiceArgs: as(tony), ID: inv.ID}).Common, "personal_side")
	// a second sign-up with an address that an account has, private or not
	for id, address := range map[uint64]string{91: "ana@home.example", 92: "mia@home.example", 93: "mia@example.com"} {
		args.SignUp, args.Email = id, address
		h.want(address, f.svc.SignUp(args).Common, "account_exists")
	}
	_, token, _ := strings.Cut(r.URL, "#")
	if look := f.svc.Look(invitationservice.LookArgs{ServiceArgs: nobody(), Token: token}); look.TenantName != "Ana’s own" || !look.SignUp {
		t.Errorf("look: %+v", look)
	}
	in := f.svc.Accept(invitationservice.AcceptArgs{ServiceArgs: nobody(), Token: token, Username: "ana.l", DisplayName: "Ana Lima", Password: "correct horse battery"})
	if in.Common.Code != 200 || in.Account.TenantID != side.ID || in.Account.User.Username != "ana.l" {
		t.Errorf("went in: %+v", in)
	}
	// one that is taken back leaves nothing in the way of another
	args.SignUp, args.Email = 94, "bo@home.example"
	r = f.svc.SignUp(args)
	h.want("bo's", r.Common, "")
	h.want("taken back", f.svc.Cancel(invitationservice.CancelArgs{ServiceArgs: args.ServiceArgs, ID: r.Invitation.ID}).Common, "")
	args.SignUp = 95
	h.want("bo's second", f.svc.SignUp(args).Common, "")
}
