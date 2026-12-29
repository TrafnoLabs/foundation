package impl

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
)

const (
	tony, ana, ben, cal, dee = 1, 2, 3, 4, 5 // tony is Super Administrator
	server, books, shop      = 1, 10, 11     // tenants; books is ana's, shop is dee's
)

type side struct {
	*testing.T
	db       *gorm.DB
	pol      *authz.Policy
	one, two *service // two processes over one database
}

func personalFixture(t *testing.T) side {
	t.Helper()
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, append(identity.Models(), authz.Models()...)...); err != nil {
		t.Fatal(err)
	}
	rows := []any{&identity.Tenant{Model: db.Model{ID: server}, Name: "Axiom"}, &identity.Tenant{Model: db.Model{ID: books}, Name: "Books"}, &identity.Tenant{Model: db.Model{ID: shop}, Name: "Shop"}}
	for id, name := range map[uint64]string{tony: "tony", ana: "ana", ben: "ben", cal: "cal", dee: "dee"} {
		rows = append(rows, &identity.User{Model: db.Model{ID: id}, Username: name, DisplayName: strings.ToUpper(name[:1]) + name[1:]}, &identity.Membership{TenantID: server, UserID: id},
			&identity.PrivateAddress{UserID: id, Address: name + "@home.example"})
	}
	rows = append(rows, &identity.Membership{TenantID: books, UserID: ana}, &identity.Membership{TenantID: shop, UserID: dee})
	for _, r := range rows {
		if err := gdb.Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	identity.ContributeAccess(reg)
	pol := authz.NewPolicy(gdb, reg)
	authz.Install(pol)
	authz.SetGuests(identity.GuestFinder(gdb))
	authz.SetTenantGuard(identity.PersonalGuard(gdb))
	authz.SetOwnTenants(identity.OwnTenants(gdb))
	t.Cleanup(func() { authz.Install(nil); authz.SetGuests(nil); authz.SetTenantGuard(nil); authz.SetOwnTenants(nil) })
	s := side{T: t, db: gdb, pol: pol, one: newService(WithDB(gdb)), two: newService(WithDB(gdb))}
	s.grant(tony, authz.RoleSuperAdmin, "app")
	s.grant(tony, authz.RoleOwner, "tenant:1")
	s.grant(ana, authz.RoleOwner, "tenant:10")
	s.grant(dee, authz.RoleOwner, "tenant:11")
	return s
}

func (s side) grant(user, role uint64, on string) {
	s.Helper()
	if err := identity.Grant(context.Background(), s.db, authz.GrantArgs{UserID: user, RoleID: role, Resource: on}); err != nil {
		s.Fatal(err)
	}
	s.pol.Changed()
}

func (s side) as(user uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: server}}
}

func (s side) want(what string, got features.ServiceResponse, code string) {
	s.Helper()
	if got.ErrorCode != code || (code == "") != (got.Code < 300) {
		s.Errorf("%s: %d %q %q, not %q", what, got.Code, got.ErrorCode, got.Message, code)
	}
}

func (s side) add(tenant, user uint64) {
	s.Helper()
	s.want("adding", s.one.AddMember(tenantservice.AddMemberArgs{ServiceArgs: s.as(tony), TenantID: tenant, UserID: user}).Common, "")
}

func (s side) make(user, tenant uint64) tenantservice.MakePersonalResponse {
	return s.one.MakePersonal(tenantservice.MakePersonalArgs{ServiceArgs: s.as(user), TenantID: tenant})
}

// answer says yes or no to the one question user is asked.
func (s side) answer(user uint64, yes bool) features.ServiceResponse {
	s.Helper()
	q := s.one.MySides(tenantservice.MySidesArgs{ServiceArgs: s.as(user)}).Questions
	if len(q) != 1 {
		s.Fatalf("%d is asked %+v", user, q)
	}
	return s.two.AnswerPersonal(tenantservice.AnswerPersonalArgs{ServiceArgs: s.as(user), QuestionID: q[0].ID, Yes: yes}).Common
}

func (s side) ask(user, tenant uint64, name string) features.ServiceResponse {
	return s.one.AskPersonal(tenantservice.AskPersonalArgs{ServiceArgs: s.as(user), TenantID: tenant, Username: name}).Common
}

func (s side) tenant(id uint64) (t identity.Tenant) {
	s.Helper()
	if err := s.db.Where("id = ?", id).Limit(1).Find(&t).Error; err != nil {
		s.Fatal(err)
	}
	return t
}

func (s side) people(tenant uint64) (n int64) {
	s.db.Model(&identity.Membership{}).Where("tenant_id = ? AND kind = ''", tenant).Count(&n)
	return n
}

func (s side) mine(user, tenant uint64) tenantservice.MySide {
	s.Helper()
	for _, m := range s.one.MySides(tenantservice.MySidesArgs{ServiceArgs: s.as(user)}).Sides {
		if m.Tenant.ID == tenant {
			return m
		}
	}
	s.Fatalf("%d has no tenant %d", user, tenant)
	return tenantservice.MySide{}
}

// A tenant with others in it becomes personal only once each has said yes,
// and everybody keeps the roles they had.
func TestTurnPersonal(t *testing.T) {
	s := personalFixture(t)
	s.add(books, ben)
	s.add(books, cal)
	s.grant(cal, authz.RoleAdmin, "tenant:10")

	s.want("by a member", s.make(ben, books).Common, "not_owner")
	s.want("by a Super Administrator", s.make(tony, books).Common, "not_owner")
	s.want("the server's own", s.make(tony, server).Common, "personal_problems")

	got := s.make(ana, books)
	if s.want("asking", got.Common, ""); got.Tenant.Personal() || fmt.Sprint(got.Waiting) != "[Ben Cal]" {
		t.Fatalf("asked: %+v", got)
	}
	if again := s.make(ana, books); len(again.Waiting) != 2 {
		t.Errorf("asked again: %+v", again)
	}
	if s.want("ben's yes", s.answer(ben, true), ""); s.tenant(books).Personal() {
		t.Fatal("it is personal before cal has answered")
	}
	if s.want("cal's no", s.answer(cal, false), ""); s.tenant(books).Personal() {
		t.Fatal("a no made it personal")
	}
	s.want("after a no", s.make(ana, books).Common, "said_no")
	s.db.Model(&identity.PersonalAsk{}).Where("user_id = ?", cal).Update("answered_at", time.Now().Add(-31*24*time.Hour))
	s.want("a month later", s.make(ana, books).Common, "")
	s.want("cal's yes", s.answer(cal, true), "")

	b := s.tenant(books)
	if !b.Personal() || b.PersonalOf != ana {
		t.Fatalf("after the last yes: %+v", b)
	}
	roles, err := identity.RolesOn("tenant:10", []uint64{ana, ben, cal})
	if err != nil || fmt.Sprint(roles) != fmt.Sprint(map[uint64][]string{ana: {"Owner"}, ben: {"Editor"}, cal: {"Editor", "Administrator"}}) {
		t.Errorf("roles after: %v %v", roles, err)
	}
	if m := s.mine(ben, books); len(m.People) != 3 || m.Owner || m.CannotLeave != "" {
		t.Errorf("as ben sees it: %+v", m)
	}
}

// Each thing to settle first is named, and nothing changes.
func TestTurnProblems(t *testing.T) {
	s := personalFixture(t)
	for name, c := range map[string]struct {
		do, undo func()
		code     string
	}{
		"a helper": {func() {
			s.want("help", s.one.Help(tenantservice.HelpArgs{ServiceArgs: s.as(tony), TenantID: books, UserID: cal}).Common, "")
		}, func() { s.one.EndHelp(tenantservice.EndHelpArgs{ServiceArgs: s.as(ana), TenantID: books, UserID: cal}) }, "helping"},
		"an invitation": {func() {
			s.db.Create(&identity.Invitation{TenantID: books, Email: "x@example.com", Nonce: "n", Setup: "ready", ExpiresAt: time.Now().Add(time.Hour)})
		}, func() { s.db.Where("tenant_id = ?", books).Delete(&identity.Invitation{}) }, "invited"},
		"somebody outside with a role": {func() { s.grant(dee, authz.RoleViewer, "tenant:10/volume:4") },
			func() { _ = identity.RevokeUnder(context.Background(), s.db, dee, "tenant:10", 0) }, "strangers"},
		"another feature": {func() {
			identity.SetPersonalBlocker("shop", func(_ context.Context, tenant uint64) (string, error) { return "Its shop is open", nil })
		}, func() { identity.SetPersonalBlocker("shop", nil) }, "shop"},
	} {
		t.Run(name, func(t *testing.T) {
			c.do()
			defer c.undo()
			p := s.mine(ana, books).Problems
			if len(p) != 1 || p[0].Code != c.code {
				t.Errorf("problems: %+v", p)
			}
			s.want(name, s.make(ana, books).Common, "personal_problems")
		})
	}
	for _, u := range []uint64{ben, cal, dee} {
		s.add(books, u)
	}
	if p := s.mine(ana, books).Problems; len(p) != 1 || p[0].Code != "too_many" {
		t.Errorf("four people: %+v", p)
	}
	s.want("four people", s.make(ana, books).Common, "personal_problems")
	if s.tenant(books).Personal() {
		t.Fatal("a refusal changed it")
	}
}

// Nobody comes into a personal side but by their own yes, and never a fourth.
func TestWaysIn(t *testing.T) {
	s := personalFixture(t)
	ctx := context.Background()
	s.want("ana's", s.make(ana, books).Common, "")
	if !s.tenant(books).Personal() {
		t.Fatal("alone in it, nobody else need say yes")
	}
	s.want("a member", s.one.AddMember(tenantservice.AddMemberArgs{ServiceArgs: s.as(ana), TenantID: books, UserID: ben}).Common, "personal_not_agreed")
	if h := s.one.Help(tenantservice.HelpArgs{ServiceArgs: s.as(tony), TenantID: books, UserID: cal}); !h.Asked {
		t.Errorf("a helper is not asked for: %+v", h)
	}
	if err := identity.Grant(ctx, s.db, authz.GrantArgs{UserID: dee, RoleID: authz.RoleViewer, Resource: "tenant:10"}); err == nil {
		t.Error("a role for somebody outside")
	}
	guest := s.one.AddGuest(tenantservice.AddGuestArgs{ServiceArgs: s.as(ana), TenantID: books, Email: "g@example.com"})
	s.want("a guest", guest.Common, "")
	s.want("a guest made a member", s.one.AddMember(tenantservice.AddMemberArgs{ServiceArgs: s.as(ana), TenantID: books, UserID: guest.UserID}).Common, "personal_not_agreed")
	for i := 1; i < identity.MaxPersonalGuests; i++ {
		s.want("more guests", s.one.AddGuest(tenantservice.AddGuestArgs{ServiceArgs: s.as(ana), TenantID: books, Email: fmt.Sprintf("g%d@example.com", i)}).Common, "")
	}
	s.want("one guest too many", s.one.AddGuest(tenantservice.AddGuestArgs{ServiceArgs: s.as(ana), TenantID: books, Email: "last@example.com"}).Common, "personal_guests")
	if n := s.people(books); n != 1 {
		t.Fatalf("%d people came in without a yes", n)
	}

	// A name nobody has is asked as any other, and takes a place
	s.want("nobody", s.ask(ana, books, "nobody"), "")
	s.want("ben", s.ask(ana, books, "Ben"), "")
	s.want("twice", s.ask(ana, books, "ben"), "already_asked")
	s.want("a fourth", s.ask(ana, books, "cal"), "personal_full")
	s.want("by a member of another", s.ask(dee, books, "cal"), "not_owner")
	s.want("into a business", s.ask(dee, shop, "cal"), "not_personal")
	q := s.mine(ana, books).Questions
	if len(q) != 2 || q[0].State != "waiting" || q[1].State != "waiting" {
		t.Fatalf("both wait alike: %+v", q)
	}
	s.want("ben's yes", s.answer(ben, true), "")
	for _, a := range q {
		if a.Name == "nobody" {
			s.want("taking it back", s.one.WithdrawPersonal(tenantservice.WithdrawPersonalArgs{ServiceArgs: s.as(ana), QuestionID: a.ID}).Common, "")
		}
	}
	s.want("cal", s.ask(ana, books, "cal"), "")
	s.want("cal's yes", s.answer(cal, true), "")
	if n := s.people(books); n != 3 {
		t.Fatalf("%d people", n)
	}
	s.want("a fourth again", s.ask(ana, books, "dee"), "personal_full")
	if !authz.Check(ctx, features.Principal{Kind: features.PrincipalUser, UserID: ben, TenantID: books}, "volume.read", "tenant:10").Allowed && !authz.Check(ctx, features.Principal{Kind: features.PrincipalUser, UserID: ben, TenantID: books}, "tenant.read", "tenant:10").Allowed {
		t.Error("ben came in and may do nothing")
	}
}

// Two who come in, or a member added while it turns, take turns: one is
// refused.
func TestLastPlace(t *testing.T) {
	s := personalFixture(t)
	s.want("ana's", s.make(ana, books).Common, "")
	s.db.Create(&identity.Membership{TenantID: books, UserID: ben, Kind: "x"}) // no kind there is
	if n := s.people(books); n != 1 {
		t.Fatal("an unknown kind came in")
	}
	in := make([]error, 6)
	var wg sync.WaitGroup
	for i := range in {
		u := identity.User{Username: fmt.Sprintf("many%d", i)}
		if err := s.db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			in[i] = s.db.Transaction(func(tx *gorm.DB) error {
				return identity.Agreed(tx).Create(&identity.Membership{TenantID: books, UserID: u.ID}).Error
			})
		}()
	}
	wg.Wait()
	if n := s.people(books); n != identity.MaxPersonalPeople {
		t.Errorf("%d people after six at once: %v", n, in)
	}

	// An Owner turns it while an administrator adds members
	for _, u := range []uint64{ana, ben, cal} {
		s.add(shop, u)
	}
	s.one.RemoveMember(tenantservice.RemoveMemberArgs{ServiceArgs: s.as(dee), TenantID: shop, UserID: ana})
	s.want("asking two", s.make(dee, shop).Common, "")
	s.want("ben", s.answer(ben, true), "")
	var add, yes features.ServiceResponse
	wg.Add(2)
	go func() {
		defer wg.Done()
		add = s.two.AddMember(tenantservice.AddMemberArgs{ServiceArgs: s.as(dee), TenantID: shop, UserID: tony}).Common
	}()
	go func() { defer wg.Done(); yes = s.answer(cal, true) }()
	wg.Wait()
	if personal := s.tenant(shop).Personal(); personal == (add.Code < 300) || yes.Code >= 300 {
		t.Errorf("personal %v with an added fourth %+v, %+v", personal, add, yes)
	}
}

// Leaving, being taken out, and handing over.
func TestLeaveAndHandOver(t *testing.T) {
	s := personalFixture(t)
	leave := func(user, tenant uint64) features.ServiceResponse {
		return s.one.Leave(tenantservice.LeaveArgs{ServiceArgs: s.as(user), TenantID: tenant}).Common
	}
	handOver := func(by, to uint64) features.ServiceResponse {
		return s.one.HandOver(tenantservice.HandOverArgs{ServiceArgs: s.as(by), TenantID: books, UserID: to}).Common
	}
	s.want("a business's only Owner", leave(dee, shop), "cannot_leave")
	s.want("ana's", s.make(ana, books).Common, "")
	s.want("one's own", leave(ana, books), "cannot_leave")
	s.want("somebody not there", leave(cal, books), "tenant_not_found")
	s.want("ben", s.ask(ana, books, "ben"), "")
	s.want("ben's yes", s.answer(ben, true), "")
	s.grant(ben, authz.RoleOwner, "tenant:10")

	// ben, an Owner too, cannot take it from ana
	s.want("taking ana out", s.one.RemoveMember(tenantservice.RemoveMemberArgs{ServiceArgs: s.as(ben), TenantID: books, UserID: ana}).Common, "personal_owner")
	var g authz.RoleGrant
	s.db.Where("user_id = ? AND role_id = ? AND resource = ?", ana, authz.RoleOwner, "tenant:10").First(&g)
	if _, err := s.pol.Revoke(context.Background(), nil, g.ID, ben); err == nil {
		t.Error("ana is no longer the Owner of her own side")
	}

	s.want("by ben", handOver(ben, ana), "not_yours")
	s.want("to somebody outside", handOver(ana, cal), "not_there")
	s.want("to ben", handOver(ana, ben), "")
	s.want("twice", handOver(ana, ben), "already_asked")
	s.want("ben's yes", s.answer(ben, true), "")
	if b := s.tenant(books); b.PersonalOf != ben {
		t.Fatalf("handed over: %+v", b)
	}
	s.want("ana leaves", leave(ana, books), "")
	if n := s.people(books); n != 1 {
		t.Errorf("%d people left", n)
	}

	// ben has one now, and cannot take another, new or old
	s.add(shop, ben)
	s.want("dee's", s.make(dee, shop).Common, "")
	s.want("ben is asked", s.answer(ben, true), "")
	s.want("dee hands hers over", s.one.HandOver(tenantservice.HandOverArgs{ServiceArgs: s.as(dee), TenantID: shop, UserID: ben}).Common, "")
	s.want("ben has one", s.answer(ben, true), "has_one")
	if s.tenant(shop).PersonalOf != dee {
		t.Error("a refused hand-over took it from dee")
	}
	s.want("a new one for ben", s.make(ben, 0).Common, "access_denied")
	fresh := s.make(tony, 0)
	if s.want("a new one", fresh.Common, ""); fresh.Tenant.Name != "Tony’s own" || fresh.Tenant.PersonalOf != tony {
		t.Errorf("tony's: %+v", fresh.Tenant)
	}
	s.want("a second", s.make(tony, 0).Common, "has_one")

	// Closed, it leaves nothing in the way of another
	s.want("closing", s.one.Delete(tenantservice.DeleteArgs{ServiceArgs: s.as(tony), TenantID: fresh.Tenant.ID}).Common, "")
	s.want("a new one after", s.make(tony, 0).Common, "")
}

// Every way into a tenant makes a Membership through GORM, whose hook holds
// the rule, and only joining makes a guest a member. Raw SQL, a map or a
// changed kind would go round it.
func TestOnlyWaysIn(t *testing.T) {
	into := map[string]bool{}
	err := filepath.WalkDir("../../../..", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		raw, err := os.ReadFile(path)
		src := string(raw)
		for _, bad := range []string{"INSERT INTO memberships", "UPDATE memberships", "SkipHooks", `Table("memberships")`} {
			if strings.Contains(src, bad) {
				t.Errorf("%s has %q, which goes round identity.Admit", path, bad)
			}
		}
		if strings.Contains(src, "KindMember)") && strings.Contains(src, `Update("kind"`) || strings.Contains(src, "identity.Agreed(") {
			into[filepath.Base(filepath.Dir(path))+"/"+filepath.Base(path)] = true
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(into) != "map[identity/Join.go:true impl/Create.go:true impl/Help.go:true impl/Personal.go:true]" {
		t.Errorf("people are put in a tenant in %v", into)
	}
}
