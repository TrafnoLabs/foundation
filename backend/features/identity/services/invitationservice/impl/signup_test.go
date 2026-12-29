package impl

import (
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
