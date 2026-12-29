package signup

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/payments"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
)

// The workspace of a trial that ended unpaid (forge 88k-4b,
// documentation/SignUp.md) is kept for 60 days, for reading and exporting.
// Then it is deleted, after two warnings. Whatever opens it meanwhile, a
// payment or somebody offering it its applications, stops that, and it is
// never deleted sooner than the warnings said.

const (
	// KeepEnded is how long a workspace is kept after its trial ended unpaid.
	KeepEnded = 60 * 24 * time.Hour
	// firstWarning and lastWarning are the least time between each warning
	// and the day it names, whatever went by while the server was off.
	firstWarning = 30 * 24 * time.Hour
	lastWarning  = 7 * 24 * time.Hour
	aDay         = 24 * time.Hour
)

// Removals warns of and deletes the workspaces of trials long over, in
// whichever process. What fails is tried again the next time.
func Removals(ctx context.Context, d Deps) error {
	now := d.now()
	var rows []identity.SignUp
	if err := d.DB.WithContext(ctx).Where("trial = ? AND state = ? AND tenant_id <> 0 AND lifted_at IS NULL AND ended_at <= ?", true, identity.SignUpDone, now.Add(firstWarning-KeepEnded)).Find(&rows).Error; err != nil {
		return err
	}
	for _, s := range rows {
		if err := d.removal(ctx, s, now); err != nil && ctx.Err() == nil {
			log.With("signUpId", s.ID).Warn(ctx, "the workspace of a trial long over was not seen to: %v", err)
		}
	}
	return nil
}

func (d Deps) removal(ctx context.Context, s identity.SignUp, now time.Time) error {
	// moves the row on from where it was read, and tells whether it was this
	// process that did
	move := func(set map[string]any) (bool, error) {
		q := d.DB.WithContext(ctx).Model(&identity.SignUp{}).Where("id = ? AND warned = ? AND lifted_at IS NULL", s.ID, s.Warned)
		if s.RemoveOn == nil {
			q = q.Where("remove_on IS NULL")
		} else {
			q = q.Where("remove_on = ?", *s.RemoveOn)
		}
		r := q.UpdateColumns(set)
		return r.RowsAffected > 0, r.Error
	}
	open, err := d.opened(ctx, s, now)
	if err != nil {
		return err
	}
	if open {
		// Begun again from the first warning, should it ever stop once more
		if s.RemoveOn != nil || s.Warned != 0 {
			_, err = move(map[string]any{"remove_on": nil, "warned": 0})
		}
		return err
	}
	settle := func(on time.Time, warned int) error { // the day is kept before anybody is told it
		on = on.UTC().Truncate(aDay).Add(aDay / 2) // when it is that day all over the world
		if mine, err := move(map[string]any{"remove_on": on, "warned": warned}); err != nil || !mine {
			return cmp.Or(err, errElsewhere)
		}
		s.RemoveOn, s.Warned = &on, warned
		return nil
	}
	warn := func(n int) error {
		if err := d.warn(ctx, s, n); err != nil {
			return err
		}
		_, err := move(map[string]any{"warned": n})
		return err
	}
	later := func(a, b time.Time) time.Time {
		if a.After(b) {
			return a
		}
		return b
	}
	switch {
	case s.Warned == 0:
		if s.RemoveOn == nil || s.RemoveOn.Sub(now) < firstWarning-2*aDay { // or a mail server was away for days
			if err := settle(later(s.EndedAt.Add(KeepEnded), now.Add(firstWarning)).Add(aDay), 0); err != nil {
				return done(err)
			}
		}
		return warn(1)
	case s.Warned == 1 && s.RemoveOn.Sub(now) <= lastWarning:
		if s.RemoveOn.Sub(now) < lastWarning-2*aDay {
			if err := settle(now.Add(lastWarning+aDay), 1); err != nil {
				return done(err)
			}
		}
		return warn(2)
	case s.Warned >= 2 && !now.Before(*s.RemoveOn):
		return d.remove(ctx, s, now, func() error {
			_, err := move(map[string]any{"remove_on": nil, "warned": 0}) // for one that is brought back
			return err
		})
	}
	return nil
}

var errElsewhere = errors.New("another process sees to it")

func done(err error) error {
	if errors.Is(err, errElsewhere) {
		return nil
	}
	return err
}

// opened tells whether a workspace is not to be deleted for its trial's end:
// it is gone, suspended, which shuts out whoever would pay, or in use.
func (d Deps) opened(ctx context.Context, s identity.SignUp, now time.Time) (bool, error) {
	if tenancy.Gone(s.TenantID) || tenancy.Closed(s.TenantID) {
		return true, nil
	}
	// a personal tenant somebody was paid for in goes by a rule of its own,
	// a year later (forge 79b-4)
	var own int64
	if err := d.DB.WithContext(ctx).Model(&catalog.PersonalBill{}).Where("tenant_id = ? AND paid <> ''", s.TenantID).Count(&own).Error; err != nil || own > 0 {
		return own > 0, err
	}
	subs, err := d.subscriptions(ctx, s)
	if err != nil {
		return false, err
	}
	for _, e := range subs {
		if standing, _ := e.Standing(now); catalog.Paying(e.Status) || standing == catalog.StandingPaid || standing == catalog.StandingGrace {
			return true, nil
		}
	}
	var offered int64 // by a person, whatever was tried
	if err := d.DB.WithContext(ctx).Model(&catalog.OfferTenant{}).Where("tenant_id = ?", s.TenantID).Count(&offered).Error; err != nil || offered > 0 {
		return offered > 0, err
	}
	over, err := d.Shop.Over(ctx, s.TenantID, s.Subscription)
	return !over, err
}

// subscriptions are all of its workspace's.
func (d Deps) subscriptions(ctx context.Context, s identity.SignUp) (subs []catalog.Entitlement, err error) {
	return subs, d.DB.WithContext(ctx).Where("tenant_id = ?", s.TenantID).Order("id").Find(&subs).Error
}

// warn writes to whoever may pay that the workspace is deleted on its day.
// One of them reached is enough; when nobody is, nothing is deleted, and the
// administrators are told.
func (d Deps) warn(ctx context.Context, s identity.SignUp, n int) error {
	var t identity.Tenant
	if err := d.DB.WithContext(ctx).Where("id = ?", s.TenantID).Limit(1).Find(&t).Error; err != nil {
		return err
	}
	to, err := d.payers(ctx, s)
	if err != nil {
		return err
	}
	var failed error
	reached := 0
	for _, p := range to {
		m := guest.Message{To: p.Email, Subject: "Your Axiom workspace is deleted on " + day(*s.RemoveOn), Body: d.warning(s, t, n),
			ID: fmt.Sprintf("trial-remove-%d-%d-%s-%d", s.ID, p.User, s.RemoveOn.UTC().Format("20060102"), n)}
		if err := d.Guest.Send(ctx, m); err != nil {
			failed = errors.Join(failed, errors.New(strings.ReplaceAll(err.Error(), p.Email, "the address")))
			continue
		}
		reached++
	}
	if reached == 0 {
		d.Shop.Alarm(ctx, "trial-unreached-"+strconv.FormatUint(s.ID, 10), "Nobody can be told that a trial's workspace goes",
			"The trial of a workspace ended unpaid long ago, and the mail that says when it is deleted reaches nobody who may pay for it. It is kept until one does: look at tenant "+strconv.FormatUint(s.TenantID, 10)+" in Administration › Tenants, and delete it there if it is not wanted.")
		return errors.Join(errors.New("nobody was reached"), failed)
	}
	return nil
}

func (d Deps) warning(s identity.SignUp, t identity.Tenant, n int) string {
	here := strings.TrimRight(d.Base(), "/") + "/workbench"
	var b strings.Builder
	fmt.Fprintf(&b, "Hello,\n\nthe free trial of your Axiom workspace %q ended on %s, and nobody has subscribed since. On %s the workspace is deleted, with everything in it. It cannot be brought back after that.\n", t.Name, day(s.EndedAt.UTC()), day(*s.RemoveOn))
	fmt.Fprintf(&b, "\nTo keep it, subscribe before that day, and everything opens again as you left it: sign in at %s and open Administration › Tenants › Applications.\n", here)
	fmt.Fprintf(&b, "\nTo take your things with you, sign in, open Account › Tenants and choose \"Take your things\". You get a file with your documents and records.\n")
	if n == 2 {
		b.WriteString("\nThis is the last mail about it.\n")
	} else {
		b.WriteString("\nIf you want neither, you need do nothing. We write once more a week before.\n")
	}
	return b.String()
}

// remove deletes the workspace. What of its subscriptions still waits for
// money is canceled first, so that nobody pays for what is gone.
func (d Deps) remove(ctx context.Context, s identity.SignUp, now time.Time, forget func() error) error {
	subs, err := d.subscriptions(ctx, s)
	if err != nil {
		return err
	}
	w := &work{d: d, ctx: ctx, s: s}
	for _, e := range subs {
		if e.SellerID != s.Seller || e.Status == "canceled" || e.Status == "incompleteExpired" {
			continue
		}
		is, err := stripe[payments.Subscription](w, "subscription.get", map[string]any{"id": e.Subscription})
		if err != nil {
			return err
		}
		if catalog.Paying(is.Status) {
			return errors.New("it was paid just now")
		}
		if is.Status == "canceled" || is.Status == "incompleteExpired" {
			continue
		}
		if _, err := stripe[payments.Subscription](w, "subscription.cancel", map[string]any{"key": "removal-" + e.Subscription, "id": e.Subscription}); err != nil {
			return err
		}
	}
	if err := d.Shop.Delete(ctx, s.TenantID, now); err != nil {
		d.Shop.Alarm(ctx, "trial-kept-"+strconv.FormatUint(s.ID, 10)+"-"+s.RemoveOn.UTC().Format("20060102"), "A trial's workspace could not be deleted",
			"The trial of tenant "+strconv.FormatUint(s.TenantID, 10)+" ended unpaid, its owners were warned twice, and its day has come, but it was not deleted: "+err.Error()+" It is tried again every hour.")
		return err
	}
	log.With("signUpId", s.ID, "tenantId", s.TenantID).Info(ctx, "the workspace of a trial that ended unpaid was deleted")
	return forget()
}
