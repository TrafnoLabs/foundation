package impl

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
)

func (s side) help(by uint64, args tenantservice.HelpArgs) tenantservice.HelpResponse {
	args.ServiceArgs, args.TenantID, args.UserID = s.as(by), books, max(args.UserID, dee)
	return s.one.Help(args)
}

func (s side) may(user uint64, action string) bool {
	return authz.Check(context.Background(), s.as(user).Principal, action, "tenant:10").Allowed
}

// A tenant closes to whoever looks after the server the moment it becomes a
// person's own, in every process and whatever they hold on the server, and
// the list keeps its name from them (forge 79a-2).
func TestPersonalIsClosed(t *testing.T) {
	s := personalFixture(t)
	if !s.may(tony, "tenant.read") {
		t.Fatal("a Super Administrator cannot read a business's tenant")
	}
	s.want("personal", s.make(ana, books).Common, "")
	for _, a := range []string{"tenant.read", "tenant.update", "tenant.delete", "tenant.addMember", "grant.read", "grant.write"} {
		if s.may(tony, a) {
			t.Errorf("a Super Administrator may %s in it", a)
		}
		if a != "tenant.delete" && !s.may(ana, a) {
			t.Errorf("its Owner may not %s", a)
		}
	}
	owns := s.as(tony).Principal
	if !authz.IsOwner(context.Background(), owns) {
		t.Error("a Super Administrator is no Owner in the server's own tenant")
	}
	if owns.TenantID = books; authz.IsOwner(context.Background(), owns) {
		t.Error("a Super Administrator counts as the Owner of it")
	}
	s.want("its people", s.one.Members(tenantservice.MembersArgs{ServiceArgs: s.as(tony), TenantID: books}).Common, "access_denied")
	names := map[uint64]string{}
	for _, x := range s.one.List(tenantservice.ListArgs{ServiceArgs: s.as(tony)}).Tenants {
		names[x.Tenant.ID] = x.Tenant.Name
	}
	if names[books] != "Personal tenant of ana" || names[shop] != "Shop" {
		t.Errorf("listed as %v", names)
	}
	// In it they reach it as anybody asked in does, by the role given there
	s.want("asking", s.ask(ana, books, "tony"), "")
	s.want("a yes", s.answer(tony, true), "")
	if !s.may(tony, "tenant.read") || s.may(tony, "grant.write") {
		t.Error("a Super Administrator asked in is not an Editor there")
	}
	// Not knowing which tenants are personal opens none
	authz.SetOwnTenants(func(context.Context) ([]uint64, error) { return nil, errors.New("no database") })
	s.pol.Changed()
	if authz.Check(context.Background(), s.as(tony).Principal, "tenant.read", "tenant:11").Allowed {
		t.Error("a tenant is open while nobody can tell whose it is")
	}
}

// Help in a personal tenant begins with a yes of whose it is, ends by
// itself or when anybody in it says so, and stays listed.
func TestHelpByConsent(t *testing.T) {
	s := personalFixture(t)
	s.add(books, ben)
	s.want("turning", s.make(ana, books).Common, "")
	s.want("ben agrees", s.answer(ben, true), "")

	s.want("by a member", s.help(ben, tenantservice.HelpArgs{}).Common, "access_denied")
	s.want("with a role", s.help(tony, tenantservice.HelpArgs{RoleIDs: []uint64{authz.RoleEditor}}).Common, "bad_help")
	got := s.help(tony, tenantservice.HelpArgs{For: 5 * time.Hour, Note: " The board\n is empty "})
	if s.want("asking", got.Common, ""); !got.Asked {
		t.Fatalf("not asked: %+v", got)
	}
	s.want("twice", s.help(tony, tenantservice.HelpArgs{}).Common, "already_asked")
	if s.may(dee, "logs.read") || s.may(dee, "tenant.read") {
		t.Fatal("help began before a yes")
	}
	q := s.one.MySides(tenantservice.MySidesArgs{ServiceArgs: s.as(ana)}).Questions
	if len(q) != 1 || q[0].Kind != identity.AskHelp || q[0].Helper != "Dee" || q[0].Hours != 5 || q[0].Note != "The board is empty" || q[0].From != "Tony" {
		t.Fatalf("asked: %+v", q)
	}
	if b := s.one.MySides(tenantservice.MySidesArgs{ServiceArgs: s.as(ben)}); len(b.Questions) != 0 {
		t.Errorf("ben is asked for what is ana's: %+v", b.Questions)
	}
	server := s.as(tony)
	server.Principal.Kind, server.Principal.UserID = "service", 0
	told, helps := 0, []uint64(nil)
	sweep := func(x *service) {
		s.want("sweep", x.SweepHelp(tenantservice.SweepHelpArgs{ServiceArgs: server,
			Tell: func(_ context.Context, _ identity.Help, _ string, people []uint64) error { helps = people; return nil },
			TellAsked: func(_ context.Context, a identity.PersonalAsk, account string) error {
				if told++; a.UserID != ana || account != "Dee" {
					t.Errorf("told %d of %s", a.UserID, account)
				}
				return nil
			}}).Common, "")
	}
	sweep(s.one)
	if sweep(s.two); told != 1 || helps != nil {
		t.Errorf("told %d times, of help %v", told, helps)
	}
	if h := s.one.Helping(tenantservice.HelpingArgs{ServiceArgs: s.as(tony), TenantID: books}); len(h.Asked) != 1 || len(h.Roles) != 0 || h.Common.Code != 200 {
		t.Errorf("what waits: %+v", h)
	}

	s.want("no", s.answer(ana, false), "")
	if s.may(dee, "tenant.read") {
		t.Fatal("a no let them in")
	}
	s.want("asking again", s.help(tony, tenantservice.HelpArgs{For: 5 * time.Hour}).Common, "")
	s.want("yes", s.answer(ana, true), "")
	if !s.may(dee, "tenant.read") || s.may(dee, "tenant.update") || s.may(tony, "tenant.read") {
		t.Error("the helper alone reads how it runs")
	}
	if sweep(s.one); !slices.Equal(helps, []uint64{ana, ben}) {
		t.Errorf("told %v that it began", helps)
	}
	if s.people(books) != 2 {
		t.Error("a helper takes a place")
	}
	if m := s.mine(ben, books); len(m.Helps) != 1 || m.Helps[0].Name != "Dee" || m.Helps[0].Over || time.Until(m.Helps[0].Until) > 5*time.Hour {
		t.Errorf("ben sees %+v", m.Helps)
	}
	end := func(by uint64) string {
		return s.two.EndHelp(tenantservice.EndHelpArgs{ServiceArgs: s.as(by), TenantID: books, UserID: dee}).Common.ErrorCode
	}
	if end(cal) != "access_denied" || end(ben) != "" || s.may(dee, "tenant.read") {
		t.Error("anybody in it ends it, and nobody else")
	}
	if m := s.mine(ana, books); len(m.Helps) != 1 || !m.Helps[0].Over || m.Helps[0].Until.After(time.Now()) {
		t.Errorf("afterwards ana sees %+v", m.Helps)
	}

	// A yes counts for nothing once who asked no longer looks after the server
	s.want("a third time", s.help(tony, tenantservice.HelpArgs{}).Common, "")
	s.db.Where("user_id = ? AND resource = ?", tony, "").Or("user_id = ? AND resource = ?", tony, "app").Delete(&authz.RoleGrant{})
	s.pol.Changed()
	s.want("too late", s.answer(ana, true), "asker_gone")
	if s.may(dee, "tenant.read") {
		t.Error("and let them in")
	}
}

// Handing it over takes back what was asked of whose it was, and a server
// that has them switched off makes no more.
func TestPersonalOffAndHandedOver(t *testing.T) {
	s := personalFixture(t)
	identity.SetPersonalOn(func(context.Context) bool { return false })
	t.Cleanup(func() { identity.SetPersonalOn(nil) })
	s.want("off", s.make(ana, books).Common, "personal_off")
	if m := s.one.MySides(tenantservice.MySidesArgs{ServiceArgs: s.as(ana)}); !m.Off || m.MayMake {
		t.Errorf("off: %+v", m)
	}
	identity.SetPersonalOn(nil)
	s.add(books, ben)
	s.want("on", s.make(ana, books).Common, "")
	s.want("ben agrees", s.answer(ben, true), "")
	s.want("asking to help", s.help(tony, tenantservice.HelpArgs{}).Common, "")
	s.want("handing over", s.one.HandOver(tenantservice.HandOverArgs{ServiceArgs: s.as(ana), TenantID: books, UserID: ben}).Common, "")
	s.want("ben takes it", s.answer(ben, true), "")
	if q := s.one.MySides(tenantservice.MySidesArgs{ServiceArgs: s.as(ana)}).Questions; len(q) != 0 {
		t.Errorf("ana is still asked %+v", q)
	}
	s.want("asking ben", s.help(tony, tenantservice.HelpArgs{}).Common, "")
}
