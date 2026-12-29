package identity

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"gorm.io/gorm"
)

// Personal sides (forge 79a-1, MultiTenant.md › Built in forge 79a-1): a
// tenant that is a person's own, kept apart from every business they work
// for. It is a tenant like any other but for its Kind: at most
// MaxPersonalPeople are in it, each because they said yes, and each person
// has at most one of their own. Every way into a tenant makes a Membership,
// so the rule is Membership's own hook, which no way in can forget; the one
// other way, a guest made a member, asks Admit too.

// TenantPersonal is the kind of a tenant that is a person's own.
const TenantPersonal = "personal"

const (
	// MaxPersonalPeople is how many may be in a personal side, its Owner
	// and those asked counted (Tony, 2026-12-28: two or three).
	MaxPersonalPeople = 3
	// MaxPersonalGuests is how many guests it may have.
	MaxPersonalGuests = 10
	// PersonalAskLifetime is how long a question waits for its answer, and
	// PersonalNoStands how long a no is not asked again.
	PersonalAskLifetime = 14 * 24 * time.Hour
	PersonalNoStands    = 30 * 24 * time.Hour
	// PersonalMailsPerDay is how many a person may ask in by email in a day.
	PersonalMailsPerDay = 10
	// PersonalLink begins the token of a link AskJoin was mailed with.
	PersonalLink = "p."
)

// What a person is asked.
const (
	AskTurn = "turn" // a tenant they are in would become somebody's personal side
	AskJoin = "join" // to come into one
	AskOwn  = "own"  // to have the one they are in handed to them
	AskHelp = "help" // to let an account in for a while (forge 79a-2)
)

// PersonalAsk is a question about a personal side that waits for a person,
// or that they answered. It is kept here, where no business can read it.
type PersonalAsk struct {
	db.Model
	TenantID uint64 `gorm:"index;not null"`
	// UserID is who is asked, 0 when nobody has the username that was typed:
	// the asker is not told, and it counts as any other.
	UserID     uint64 `gorm:"index;not null;default:0"`
	Username   string `gorm:"not null;default:''"`
	Kind       string `gorm:"not null"`
	AskedBy    uint64 `gorm:"not null"`
	ExpiresAt  time.Time
	AnsweredAt *time.Time
	Yes        bool `gorm:"not null;default:false"`
	// Helper is the account AskHelp would let in, for Hours, and Note why.
	Helper uint64     `gorm:"not null;default:0"`
	Hours  int        `gorm:"not null;default:0"`
	Note   string     `gorm:"not null;default:''"`
	ToldAt *time.Time // when the person's bell said so, for AskHelp
	// Email is whom AskJoin was mailed to in place of a Username, and
	// LinkHash the hash of the letter's link (forge 79a-3).
	Email    string `gorm:"not null;default:''"`
	LinkHash string `gorm:"index;not null;default:''"`
}

// Personal tells whether the tenant is a person's own.
func (t Tenant) Personal() bool { return t.Kind == TenantPersonal }

// PersonalRefusal is why something may not be done with a personal side, in
// words for whoever asked.
type PersonalRefusal struct {
	Code string
	Text string
}

func (r *PersonalRefusal) Error() string { return r.Text }

// Refusal is what authzservice answers with (authz.Refused).
func (r *PersonalRefusal) Refusal() (code, text string) { return r.Code, r.Text }

// Refuse is a refusal to answer with.
func Refuse(code, format string, args ...any) error {
	return &PersonalRefusal{Code: code, Text: fmt.Sprintf(format, args...)}
}

// FailPersonal answers err: 409 with its words when it is a refusal, else a
// failure of the server's.
func FailPersonal(args features.ServiceArgs, err error) *features.ServiceResponse {
	var r *PersonalRefusal
	if errors.As(err, &r) {
		return args.Fail(http.StatusConflict, log.Code(r.Code).Public(r.Text).Wrap(err))
	}
	return args.Fail(http.StatusInternalServerError, log.Wrap(err))
}

const agreedSetting = "identity:agreed"

// Agreed marks tx as one that puts into a personal side only people who said
// yes. Nothing but an answered question, or bringing back what was there,
// uses it.
func Agreed(tx *gorm.DB) *gorm.DB { return tx.Set(agreedSetting, true).Session(&gorm.Session{}) }

// BeforeCreate gives the row its id and holds a personal side to its rule.
func (m *Membership) BeforeCreate(tx *gorm.DB) error {
	if err := m.Model.BeforeCreate(tx); err != nil {
		return err
	}
	return Admit(tx, m.TenantID, m.UserID, m.Kind)
}

// LockTenant reads the tenant and holds its row until tx ends, so that two
// who change who is in it take turns, in whichever process they are. A
// tenant that does not exist is one with no ID.
func LockTenant(tx *gorm.DB, id uint64) (Tenant, error) {
	var t Tenant
	fresh := tx.Session(&gorm.Session{NewDB: true})
	if err := fresh.Exec("UPDATE tenants SET kind = kind WHERE id = ?", id).Error; err != nil {
		return t, err
	}
	err := fresh.Where("id = ?", id).Limit(1).Find(&t).Error
	return t, err
}

// Admit refuses, inside tx, to put the user in a personal side as kind unless
// they agreed (Agreed) and there is room, and a new member in a tenant whose
// seats are taken (Seats.go). Somebody who is there as that kind already is
// no news, and any other tenant takes whom it is given. Bringing back what
// was there (Agreed) takes no new seat.
func Admit(tx *gorm.DB, tenant, user uint64, kind string) error {
	yes, _ := tx.Get(agreedSetting)
	t, err := LockTenant(tx, tenant)
	if err != nil {
		return err
	}
	if !t.Personal() {
		if err := trialRoom(tx, tenant, user, kind); err != nil {
			return err
		}
		if kind != KindMember || yes == true {
			return nil
		}
		return seatFor(tx, tenant, user)
	}
	q := func() *gorm.DB {
		return tx.Session(&gorm.Session{NewDB: true}).Model(&Membership{}).Where("tenant_id = ?", tenant)
	}
	var there, n int64
	if err := q().Where("user_id = ? AND kind = ?", user, kind).Count(&there).Error; err != nil || there > 0 {
		return err
	}
	switch kind {
	case KindGuest:
		if err := q().Where("kind = ?", KindGuest).Count(&n).Error; err != nil {
			return err
		}
		if n >= MaxPersonalGuests {
			return Refuse("personal_guests", "A personal tenant has at most %d guests: remove one first", MaxPersonalGuests)
		}
		return nil
	case KindMember:
		if yes != true {
			return Refuse("personal_not_agreed", "This is somebody's personal tenant. Its Owner asks a person in from Account › Tenants, and they say yes")
		}
		return PersonalRoom(tx, tenant)
	case KindHelper:
		if yes == true {
			return nil
		}
	}
	return Refuse("personal_side", "Nobody is let into a personal tenant this way")
}

// trialRoom refuses one more member or guest than a free trial takes (forge
// 88k-5b); tx holds the tenant's row.
func trialRoom(tx *gorm.DB, tenant, user uint64, kind string) error {
	l, ok := trial.Of(tenant)
	most, what := l.Members, "members"
	if kind == KindGuest {
		most, what = l.Guests, "guests"
	}
	if !ok || most <= 0 || (kind != KindGuest && kind != KindMember) {
		return nil
	}
	q := func() *gorm.DB {
		return tx.Session(&gorm.Session{NewDB: true}).Model(&Membership{}).Where("tenant_id = ? AND kind = ?", tenant, kind)
	}
	var there, n int64
	if err := q().Where("user_id = ?", user).Count(&there).Error; err != nil || there > 0 {
		return err
	}
	if err := q().Count(&n).Error; err != nil {
		return err
	}
	if n >= int64(most) {
		return Refuse("trial_"+what, "A free trial has up to %d %s. %s", most, what, trial.Lift)
	}
	return nil
}

// PersonalRoom refuses one more person in a personal side that is full,
// those asked to join counted; tx holds its row (LockTenant).
func PersonalRoom(tx *gorm.DB, tenant uint64) error {
	n, err := personalPeople(tx, tenant)
	if err != nil {
		return err
	}
	if n >= MaxPersonalPeople {
		return Refuse("personal_full", "At most %d people may be in a personal tenant, those you have asked counted", MaxPersonalPeople)
	}
	return nil
}

// personalPeople counts a tenant's members and those asked to join.
func personalPeople(tx *gorm.DB, tenant uint64) (int64, error) {
	fresh := func() *gorm.DB { return tx.Session(&gorm.Session{NewDB: true}) }
	var members, asked int64
	if err := fresh().Model(&Membership{}).Where("tenant_id = ? AND kind = ?", tenant, KindMember).Count(&members).Error; err != nil {
		return 0, err
	}
	err := OpenAsks(fresh()).Model(&PersonalAsk{}).Where("tenant_id = ? AND kind = ?", tenant, AskJoin).Count(&asked).Error
	return members + asked, err
}

// OpenAsks narrows to the questions that still wait for an answer.
func OpenAsks(tx *gorm.DB) *gorm.DB {
	return tx.Where("answered_at IS NULL AND expires_at > ?", time.Now().UTC())
}

// PersonalProblem is something to settle before a tenant can become a
// personal side.
type PersonalProblem struct {
	Code string
	Text string
}

// personalBlockers are what other features have against it.
var personalBlockers struct {
	sync.Mutex
	by map[string]PersonalBlocker
}

// PersonalBlocker tells what stops a tenant from becoming a personal side,
// "" when nothing does.
type PersonalBlocker func(ctx context.Context, tenant uint64) (string, error)

// SetPersonalBlocker makes a feature's reason one of those asked for, under
// its name; nil forgets it.
func SetPersonalBlocker(name string, f PersonalBlocker) {
	personalBlockers.Lock()
	defer personalBlockers.Unlock()
	if personalBlockers.by == nil {
		personalBlockers.by = map[string]PersonalBlocker{}
	}
	if f == nil {
		delete(personalBlockers.by, name)
		return
	}
	personalBlockers.by[name] = f
}

// PersonalBlocked asks every feature, outside any transaction.
func PersonalBlocked(ctx context.Context, tenant uint64) (out []PersonalProblem, err error) {
	personalBlockers.Lock()
	by := make(map[string]PersonalBlocker, len(personalBlockers.by))
	for name, f := range personalBlockers.by {
		by[name] = f
	}
	personalBlockers.Unlock()
	for _, name := range slices.Sorted(maps.Keys(by)) {
		text, err := by[name](ctx, tenant)
		if err != nil {
			return nil, err
		}
		if text != "" {
			out = append(out, PersonalProblem{Code: name, Text: text})
		}
	}
	return out, nil
}

// PersonalProblems is what stops the tenant from becoming user's personal
// side, as far as identity knows, read inside tx.
func PersonalProblems(tx *gorm.DB, t Tenant, user uint64) (out []PersonalProblem, err error) {
	add := func(code, format string, args ...any) {
		out = append(out, PersonalProblem{Code: code, Text: fmt.Sprintf(format, args...)})
	}
	fresh := func() *gorm.DB { return tx.Session(&gorm.Session{NewDB: true}) }
	if t.ID == features.LocalTenantID || t.ID == features.GlobalTenantID || t.ID == features.RootTenantID {
		add("reserved", "This tenant belongs to the server itself")
	}
	if own, err := PersonalTenant(fresh(), user); err != nil {
		return nil, err
	} else if own.ID != 0 && own.ID != t.ID {
		add("has_one", "You have a personal tenant already: %s", own.Name)
	}
	var in []Membership
	if err := fresh().Where("tenant_id = ?", t.ID).Find(&in).Error; err != nil {
		return nil, err
	}
	members, guests, helping, there := 0, 0, false, []uint64{0}
	for _, m := range in {
		switch m.Kind {
		case KindGuest:
			guests++
		case KindHelper:
			helping = true
		default:
			members++
		}
		there = append(there, m.UserID)
	}
	if members > MaxPersonalPeople {
		add("too_many", "%d people are in it, and a personal tenant has at most %d", members, MaxPersonalPeople)
	}
	if guests > MaxPersonalGuests {
		add("too_many_guests", "It has %d guests, and a personal tenant has at most %d", guests, MaxPersonalGuests)
	}
	if helping {
		add("helping", "Somebody from Axiom is helping in it. End that first, in Administration › Tenants")
	}
	var invited int64
	if err := fresh().Model(&Invitation{}).Where("tenant_id = ? AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > ?", t.ID, time.Now().UTC()).Count(&invited).Error; err != nil {
		return nil, err
	}
	if invited > 0 {
		add("invited", "Somebody invited to it has not answered yet")
	}
	if pol := authz.Installed(); pol != nil {
		grants, err := pol.GrantsOn(fresh(), authz.Resource("tenant", t.ID), true)
		if err != nil {
			return nil, err
		}
		others := map[uint64]bool{}
		for _, g := range grants {
			if g.UserID != 0 && g.AgentID == 0 && !slices.Contains(there, g.UserID) && (g.ExpiresAt == nil || g.ExpiresAt.After(time.Now())) {
				others[g.UserID] = true
			}
		}
		if len(others) > 0 {
			add("strangers", "%d who are not in it hold roles in it. Take those away first, in Administration › Roles", len(others))
		}
	}
	return out, nil
}

// PersonalTenant is user's own personal side; its ID is 0 when they have
// none.
func PersonalTenant(tx *gorm.DB, user uint64) (t Tenant, err error) {
	if user != 0 {
		err = tx.Where("personal_of = ?", user).Limit(1).Find(&t).Error
	}
	return t, err
}

// PersonalGuard answers authz.SetTenantGuard: in a personal side only those
// who are there hold roles, and the person whose side it is stays its Owner.
func PersonalGuard(gdb *gorm.DB) authz.TenantGuard {
	return func(ctx context.Context, tx *gorm.DB, tenant, user uint64, taking bool) error {
		if tx == nil {
			tx = gdb
		}
		var t Tenant
		if err := tx.WithContext(ctx).Where("id = ? AND kind = ?", tenant, TenantPersonal).Limit(1).Find(&t).Error; err != nil || t.ID == 0 {
			return err
		}
		if taking {
			if t.PersonalOf == user {
				return Refuse("personal_owner", "This is their personal tenant, so they stay its Owner")
			}
			return nil
		}
		var n int64
		if err := tx.WithContext(ctx).Model(&Membership{}).Where("tenant_id = ? AND user_id = ?", tenant, user).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return Refuse("personal_side", "Only the people in a personal tenant hold roles in it")
		}
		return nil
	}
}

// OwnTenants answers authz.SetOwnTenants.
func OwnTenants(gdb *gorm.DB) authz.OwnTenants {
	return func(ctx context.Context) (out []uint64, err error) {
		err = gdb.WithContext(ctx).Model(&Tenant{}).Where("kind = ?", TenantPersonal).Order("id").Pluck("id", &out).Error
		if err != nil {
			return nil, err
		}
		var deleted []uint64 // what is left of them is as closed as they were
		if err := gdb.WithContext(ctx).Model(&Removal{}).Where("kind = ? AND personal = ?", RemovalTenant, true).Order("subject").Pluck("subject", &deleted).Error; err != nil {
			return nil, err
		}
		for _, id := range deleted {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		return out, nil
	}
}

// personalOn says whether people may have personal sides on this server.
var personalOn atomic.Pointer[func(ctx context.Context) bool]

// SetPersonalOn sets who answers PersonalOn; nil forgets it.
func SetPersonalOn(f func(ctx context.Context) bool) {
	if f == nil {
		personalOn.Store(nil)
		return
	}
	personalOn.Store(&f)
}

// PersonalOn tells whether a personal side may be made here (the setting
// identity.personal). Those there are stay when it is turned off.
func PersonalOn(ctx context.Context) bool {
	f := personalOn.Load()
	return f == nil || (*f)(ctx)
}

// StaffTenants is AllTenants as whoever looks after the server sees it: a
// personal side by whose it is, never by its name.
func StaffTenants(ctx context.Context, gdb *gorm.DB) ([]Tenant, error) {
	all, err := AllTenants(ctx, gdb)
	if err != nil {
		return nil, err
	}
	err = HidePersonal(ctx, gdb, all, 0)
	slices.SortStableFunc(all, func(a, b Tenant) int { return strings.Compare(a.Name, b.Name) })
	return all, err
}

// HidePersonal gives the personal sides among tenants the name that staff
// see, but for those reader is in.
func HidePersonal(ctx context.Context, gdb *gorm.DB, tenants []Tenant, reader uint64) error {
	var whose, mine []uint64
	for _, t := range tenants {
		if t.Personal() {
			whose = append(whose, t.PersonalOf)
		}
	}
	if len(whose) == 0 {
		return nil
	}
	if reader != 0 {
		if err := gdb.WithContext(ctx).Model(&Membership{}).Where("user_id = ?", reader).Pluck("tenant_id", &mine).Error; err != nil {
			return err
		}
	}
	var users []User
	if err := gdb.WithContext(ctx).Select("id", "username").Where("id IN ?", whose).Find(&users).Error; err != nil {
		return err
	}
	names := map[uint64]string{}
	for _, u := range users {
		names[u.ID] = u.Username
	}
	for i, t := range tenants {
		if !t.Personal() || slices.Contains(mine, t.ID) {
			continue
		}
		tenants[i].Name = "A personal tenant"
		if name := names[t.PersonalOf]; name != "" {
			tenants[i].Name = "Personal tenant of " + name
		}
	}
	return nil
}

// StaffTenantName is TenantName as staff see it.
func StaffTenantName(ctx context.Context, gdb *gorm.DB, tenant uint64) string {
	if gdb == nil {
		return ""
	}
	var t []Tenant
	if err := gdb.WithContext(ctx).Where("id = ?", tenant).Limit(1).Find(&t).Error; err != nil || len(t) == 0 || HidePersonal(ctx, gdb, t, 0) != nil {
		return ""
	}
	return t[0].Name
}

// PersonalName is how a personal side is first called.
func PersonalName(u User) string {
	name := u.DisplayName
	if name == "" {
		name = u.Username
	}
	first, _, _ := strings.Cut(strings.TrimSpace(name), " ")
	return first + "’s own"
}
