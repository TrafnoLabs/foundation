// Package leaving is a person deleting their account (forge 88k-9,
// documentation/MultiTenant.md › Deleting an account): what they must settle
// first, closing it at once, and seven days to change their mind. Removing
// what was theirs is features/identity/removal's.
package leaving

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var log = logging.In("identity").Tags("leaving")

const (
	// Wait is how long a person can change their mind (Tony, 2026-12-28).
	Wait = 7 * 24 * time.Hour
	// askFor is how long the link counts that asks an address whether its
	// person wants to go.
	askFor = 7 * 24 * time.Hour
)

var (
	// ErrEnded is a link that is unknown, too old or used, and an account
	// that is not closed or cannot come back.
	ErrEnded = errors.New("the link has ended")
	// ErrUnsettled is an account with something to settle first (Settle).
	ErrUnsettled = errors.New("something must be settled first")
	// ErrGoing is an account that is closed already.
	ErrGoing = errors.New("the account is closed already")
	// ErrNoAddress is a person who cannot be asked by mail.
	ErrNoAddress = errors.New("the account has no address, or the server sends no mail")
)

// Tenants deletes and restores tenants as the person, by the tenant service.
type Tenants struct {
	Delete, Restore func(args features.ServiceArgs, tenant uint64) *features.ServiceResponse // nil when it did
}

var tenants atomic.Pointer[Tenants]

// InstallTenants sets who deletes and restores tenants (wired by serve).
func InstallTenants(t Tenants) { tenants.Store(&t) }

// Keeper closes accounts and brings them back.
type Keeper struct {
	DB      *gorm.DB
	Now     func() time.Time                                  // time.Now when nil
	Mail    func(ctx context.Context, l factors.Letter) error // the installed one when nil
	Tenants *Tenants                                          // the installed ones when nil
}

func (k Keeper) now() time.Time {
	if k.Now != nil {
		return k.Now().UTC()
	}
	return time.Now().UTC()
}

func (k Keeper) mail(ctx context.Context, l factors.Letter) error {
	if k.Mail != nil {
		return k.Mail(ctx, l)
	}
	return factors.SendLetter(ctx, l)
}

func (k Keeper) tenants() Tenants {
	if k.Tenants != nil {
		return *k.Tenants
	}
	if t := tenants.Load(); t != nil {
		return *t
	}
	none := func(args features.ServiceArgs, _ uint64) *features.ServiceResponse {
		return args.Fail(http.StatusServiceUnavailable, log.Code("unavailable").Public("Try again in a minute").New("no tenant service"))
	}
	return Tenants{Delete: none, Restore: none}
}

// Held is a tenant the person alone owns: it is handed to somebody, or
// deleted with them.
type Held struct {
	ID       uint64
	Name     string
	People   int  // the others in it, guests among them
	Personal bool // their own, which goes with them
	Paid     bool // it has a subscription that would be charged again
	// Stays: it cannot be deleted (the first tenants, one that sells the
	// deployment's applications), so somebody else must own it.
	Stays bool
}

// Settle is what a person has to settle before their account can close.
type Settle struct {
	// LastAdmin: nobody else is Super Administrator.
	LastAdmin bool
	Tenants   []Held
}

// Settled tells whether nothing is in the way when the tenants in with are
// deleted together with the account.
func (s Settle) Settled(with []uint64) bool {
	if s.LastAdmin {
		return false
	}
	for _, t := range s.Tenants {
		if t.Paid || t.Stays || !slices.Contains(with, t.ID) {
			return false
		}
	}
	return true
}

// Look is what the person has to settle.
func (k Keeper) Look(ctx context.Context, user uint64) (out Settle, err error) {
	tx := k.DB.WithContext(ctx)
	supers, err := identity.SuperAdmins(tx)
	if err != nil {
		return out, err
	}
	if slices.Contains(supers, user) {
		var others int64
		if err := tx.Model(&identity.User{}).Where("id IN ? AND id <> ? AND disabled = ?", supers, user, false).Count(&others).Error; err != nil {
			return out, err
		}
		out.LastAdmin = others == 0
	}
	in, err := identity.TenantsOf(tx, user)
	if err != nil {
		return out, err
	}
	for _, t := range in {
		if t.Personal() && t.PersonalOf != user {
			continue
		}
		var here []uint64
		if err := tx.Model(&identity.Membership{}).Joins("JOIN users ON users.id = memberships.user_id").
			Where("memberships.tenant_id = ? AND memberships.user_id <> ? AND memberships.kind <> ? AND users.disabled = ?", t.ID, user, identity.KindHelper, false).
			Pluck("memberships.user_id", &here).Error; err != nil {
			return out, err
		}
		if !t.Personal() && len(here) > 0 {
			var owners []uint64
			if err := tx.Model(&authz.RoleGrant{}).Where("resource = ? AND role_id = ? AND agent_id = 0 AND helping = ? AND (expires_at IS NULL OR expires_at > ?)",
				authz.Resource("tenant", t.ID), authz.RoleOwner, false, k.now()).Pluck("user_id", &owners).Error; err != nil {
				return out, err
			}
			if !slices.Contains(owners, user) || slices.ContainsFunc(owners, func(o uint64) bool { return slices.Contains(here, o) }) {
				continue
			}
		}
		sells, paid, err := catalog.Unsettled(tx, t.ID)
		if err != nil {
			return out, err
		}
		out.Tenants = append(out.Tenants, Held{ID: t.ID, Name: t.Name, People: len(here), Personal: t.Personal(), Paid: paid, Stays: sells || t.ID <= features.RootTenantID})
	}
	return out, nil
}

// Of is the person's Removal; its ID is 0 when there is none.
func Of(tx *gorm.DB, user uint64) (r identity.Removal, err error) {
	return r, tx.Where("kind = ? AND subject = ?", identity.RemovalPerson, user).Limit(1).Find(&r).Error
}

// Closed is when what was the person's is removed, for an account that can
// still be brought back; nil for any other.
func Closed(tx *gorm.DB, user uint64) (*time.Time, error) {
	r, err := Of(tx, user)
	if err != nil || r.State != identity.RemovalClosed || r.ReadPerson().WasDisabled {
		return nil, err
	}
	return &r.RemoveAt, nil
}

// Close deletes u's account: the tenants in with first, which u alone owns,
// and then nobody is let in as them, nor does anything run as them. The
// caller knows that it is u who asks. by is who began it.
func (k Keeper) Close(args features.ServiceArgs, u identity.User, with []uint64, by uint64) (until time.Time, f *features.ServiceResponse) {
	ctx := args.Context()
	fail := func(err error) (time.Time, *features.ServiceResponse) { return until, k.Fail(args, err) }
	settle, err := k.Look(ctx, u.ID)
	if err != nil {
		return fail(err)
	}
	if !settle.Settled(with) {
		return fail(ErrUnsettled)
	}
	if gone, err := identity.Leaving(k.DB.WithContext(ctx), u.ID); err != nil || gone {
		return fail(errors.Join(err, ErrGoing))
	}
	as := args
	as.Principal = features.Principal{Kind: features.PrincipalUser, UserID: u.ID}
	var deleted []uint64
	back := func() {
		for _, t := range deleted {
			if f := k.tenants().Restore(as, t); f != nil {
				log.With("tenantId", t).Error(ctx, errors.New(f.Message), "a tenant deleted with an account that stayed was not brought back")
			}
		}
	}
	// Their personal one, which is nobody else's, goes last
	slices.SortStableFunc(settle.Tenants, func(a, b Held) int { return cmp.Compare(last(a), last(b)) })
	for _, t := range settle.Tenants {
		as.Principal.TenantID = t.ID
		if f := k.tenants().Delete(as, t.ID); f != nil {
			back()
			return until, f
		}
		deleted = append(deleted, t.ID)
	}
	token, hash, err := identity.NewRefreshToken()
	if err != nil {
		back()
		return fail(err)
	}
	now := k.now()
	until = now.Add(Wait)
	err = k.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := identity.LockUser(tx, &u); err != nil {
			return err
		}
		if gone, err := identity.Leaving(tx, u.ID); err != nil || gone {
			return errors.Join(err, ErrGoing)
		}
		// Again, now that nobody else can be the last one at the same time
		if left, err := (Keeper{DB: tx, Now: k.Now}).Look(ctx, u.ID); err != nil || !left.Settled(nil) {
			return errors.Join(err, ErrUnsettled)
		}
		row := identity.Removal{Kind: identity.RemovalPerson, Subject: u.ID, Name: name(u), State: identity.RemovalClosed, Hash: hash,
			Snapshot: identity.PersonSnapshot{WasDisabled: u.Disabled, Deleted: deleted}.Text(), AskedBy: by, AskedAt: now, StateAt: now, RemoveAt: until, Quiet: true}
		if err := put(tx, &row); err != nil {
			return err
		}
		if err := tx.Model(&identity.User{}).Where("id = ?", u.ID).Updates(map[string]any{"disabled": true, "policy_version": gorm.Expr("policy_version + 1")}).Error; err != nil {
			return err
		}
		return (identity.Sessions{Now: k.Now}).SignOutEverywhere(tx, u.ID)
	})
	if err != nil {
		back()
		return fail(err)
	}
	k.changed(ctx)
	log.With("userId", u.ID).Info(ctx, "an account was deleted; it can be brought back until %s", until.Format(time.DateOnly))
	if err := k.write(ctx, u, closedLetter(u, until, token), false); err != nil && !errors.Is(err, ErrNoAddress) { // signing in brings it back too
		log.With("userId", u.ID).Error(ctx, err, "the letter about a deleted account was not mailed")
	}
	return until, nil
}

// write mails l to every address of u's, their private one too (forge
// 79a-3), which no error names: a business may read the other. It is no
// error when one of them got it, and ErrNoAddress when they have none.
// alone leaves the other out when there is a private one: what the letter
// leads to names their personal tenant, and can delete it.
func (k Keeper) write(ctx context.Context, u identity.User, l factors.Letter, alone bool) error {
	row, err := identity.PrivateAddressOf(k.DB.WithContext(ctx), u.ID)
	if err != nil {
		return err
	}
	all := []string{u.Email, row.Address}
	if alone && row.Address != "" {
		all = all[1:]
	}
	var to []string
	for _, a := range all {
		if a != "" && !slices.Contains(to, a) {
			to = append(to, a)
		}
	}
	if len(to) == 0 {
		return ErrNoAddress
	}
	var failed []error
	for _, a := range to {
		l.To = a
		if err := (factors.Keeper{Mail: k.mail}).Send(ctx, l); err != nil {
			failed = append(failed, err)
		}
	}
	if len(failed) == len(to) {
		return errors.Join(failed...)
	}
	return nil
}

// TellGone mails u that it is over, before their addresses are removed.
func (k Keeper) TellGone(ctx context.Context, u identity.User) error {
	if err := k.write(ctx, u, lastLetter(u), false); !errors.Is(err, ErrNoAddress) {
		return err
	}
	return nil
}

func last(t Held) int {
	if t.Personal {
		return 1
	}
	return 0
}

func name(u identity.User) string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Username
}

func put(tx *gorm.DB, row *identity.Removal) error {
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "kind"}, {Name: "subject"}}, UpdateAll: true}).Create(row).Error
}

// changed tells this process at once what the others hear within seconds.
func (k Keeper) changed(ctx context.Context) {
	if err := identity.HearRemovals(ctx, k.DB); err != nil {
		log.Warn(ctx, "the deleted accounts cannot be read now: %v", err)
	}
	identity.Changed()
}

// Ask mails u the link that begins it, for somebody who wrote in and cannot
// sign in: nothing happens until their address has answered.
func (k Keeper) Ask(ctx context.Context, u identity.User, by uint64) error {
	token, hash, err := identity.NewRefreshToken()
	if err != nil {
		return err
	}
	now := k.now()
	err = k.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := identity.LockUser(tx, &u); err != nil {
			return err
		}
		if gone, err := identity.Leaving(tx, u.ID); err != nil || gone {
			return errors.Join(err, ErrGoing)
		}
		return put(tx, &identity.Removal{Kind: identity.RemovalPerson, Subject: u.ID, Name: name(u), State: identity.RemovalAsked, Hash: hash,
			AskedBy: by, AskedAt: now, StateAt: now, RemoveAt: now.Add(askFor), Quiet: true})
	})
	if err != nil {
		return err
	}
	if err := k.write(ctx, u, askLetter(u, token), true); err != nil {
		_ = k.DB.WithContext(ctx).Where("kind = ? AND subject = ? AND hash = ?", identity.RemovalPerson, u.ID, hash).Delete(&identity.Removal{}).Error
		return errors.Join(ErrNoAddress, err)
	}
	return nil
}

// What a link does.
const (
	LinkConfirms = "confirm"
	LinkUndoes   = "undo"
)

// Link is what a mailed link does.
type Link struct {
	Does   string
	Until  time.Time // when it is over
	User   identity.User
	Settle Settle // before it can close, for LinkConfirms
	Guest  bool   // they are a guest and no more, who signs in elsewhere
}

// LookLink says what a link does. Opening one changes nothing, since mail
// programs open them too.
func (k Keeper) LookLink(ctx context.Context, token string) (l Link, err error) {
	if token == "" {
		return l, ErrEnded
	}
	tx := k.DB.WithContext(ctx)
	var r identity.Removal
	if err := tx.Where("kind = ? AND hash = ?", identity.RemovalPerson, identity.HashToken(token)).Limit(1).Find(&r).Error; err != nil {
		return l, err
	}
	switch {
	case r.ID == 0 || !k.now().Before(r.RemoveAt):
		return l, ErrEnded
	case r.State == identity.RemovalAsked:
		l.Does = LinkConfirms
	case r.State == identity.RemovalClosed:
		l.Does = LinkUndoes
	default:
		return l, ErrEnded
	}
	l.Until = r.RemoveAt
	if err := tx.First(&l.User, r.Subject).Error; err != nil {
		return l, err
	}
	var kinds []string
	if err := tx.Model(&identity.Membership{}).Where("user_id = ?", r.Subject).Distinct().Pluck("kind", &kinds).Error; err != nil {
		return l, err
	}
	l.Guest = len(kinds) == 1 && kinds[0] == identity.KindGuest
	if l.Does == LinkConfirms {
		l.Settle, err = k.Look(ctx, r.Subject)
	}
	return l, err
}

// Undo brings the user's account back, with the tenants deleted with it.
func (k Keeper) Undo(args features.ServiceArgs, user uint64) error {
	ctx, now := args.Context(), k.now()
	var snap identity.PersonSnapshot
	err := k.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r, err := Of(tx, user)
		if err != nil {
			return err
		}
		snap = r.ReadPerson()
		// Only while it is closed: removing may begin at this moment
		res := tx.Model(&identity.Removal{}).Where("id = ? AND state = ? AND remove_at > ?", r.ID, identity.RemovalClosed, now).
			Updates(map[string]any{"state": identity.RemovalUndone, "state_at": now, "undone_at": now, "snapshot": "", "name": "", "hash": ""})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrEnded
		}
		return tx.Model(&identity.User{}).Where("id = ?", user).Updates(map[string]any{"disabled": snap.WasDisabled, "policy_version": gorm.Expr("policy_version + 1")}).Error
	})
	if err != nil {
		return err
	}
	k.changed(ctx)
	as := args
	as.Principal = features.Principal{Kind: features.PrincipalUser, UserID: user}
	for _, t := range snap.Deleted {
		as.Principal.TenantID = t
		if f := k.tenants().Restore(as, t); f != nil && f.Code != http.StatusNotFound { // Tenants › Deleted still offers it
			log.With("userId", user, "tenantId", t).Error(ctx, errors.New(f.Message), "a tenant deleted with an account was not brought back with it")
		}
	}
	log.With("userId", user).Info(ctx, "a deleted account was brought back")
	return nil
}

// Fail is the answer to an error of this package.
func (k Keeper) Fail(args features.ServiceArgs, err error) *features.ServiceResponse {
	switch {
	case errors.Is(err, ErrUnsettled):
		return args.Fail(http.StatusConflict, log.Code("settle_first").Public("Something has to be settled before this account can be deleted").Wrap(err))
	case errors.Is(err, ErrGoing):
		return args.Fail(http.StatusConflict, log.Code("account_closing").Public("This account was deleted already").Wrap(err))
	case errors.Is(err, ErrNoAddress):
		return args.Fail(http.StatusConflict, log.Code("no_address").Public("No letter can be sent: the account has no email address, or this server sends no mail").Wrap(err))
	case errors.Is(err, ErrEnded):
		return args.Fail(http.StatusGone, log.Code("link_ended").Public("This link has ended or was used already").Wrap(err))
	}
	return args.Fail(http.StatusInternalServerError, log.Wrap(err))
}

// Path is the page the letters lead to, the token after its #.
const Path = "/leaving#"

func day(t time.Time) string { return t.UTC().Format("January 2, 2006 at 15:04") + " UTC" }

func closedLetter(u identity.User, until time.Time, token string) factors.Letter {
	return factors.Letter{Subject: "Your account was deleted",
		Body: "Your Axiom account (" + u.Username + ") is closed: nobody can sign in to it, and nothing runs as you.\n\nWhat is yours is removed for good on " + day(until) +
			". Until then you can change your mind, with this link or by signing in as you always do.\n\nIf it was not you, bring it back now and then change your password:",
		Path: Path + token}
}

func askLetter(u identity.User, token string) factors.Letter {
	return factors.Letter{Subject: "Do you want your account deleted?",
		Body: "Somebody asked for your Axiom account (" + u.Username + ") to be deleted.\n\nIf it was you, open this link within a week. It says what goes and what stays, and nothing is deleted until you say so there.\n\nIf it was not you, do nothing.",
		Path: Path + token}
}

func lastLetter(u identity.User) factors.Letter {
	return factors.Letter{Subject: "Your account is gone",
		Body: "The seven days are over. What was yours in Axiom is being removed for good now, this address with it, and it cannot be brought back. Backups keep it until they run out.\n\nThis is the last letter you get from us about this account."}
}
