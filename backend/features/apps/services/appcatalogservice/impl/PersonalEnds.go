package impl

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"gorm.io/gorm"
)

// When nobody pays for somebody in a personal tenant any more (forge 79b-4,
// documentation/MultiTenant.md › Built in forge 79b-4): everything goes on
// for them for some days, then they read and export only, and the others
// notice nothing. A tenant in which that is so of everybody is deleted a
// year later, after three warnings. Only the days are kept
// (catalog.PersonalBill, catalog.PersonalEnd); whether somebody is paid for
// is worked out whenever it is asked, so paying opens it at once.

const (
	aDay = 24 * time.Hour
	// paidTrial is somebody in the free trial of their own plan: covered, and
	// what becomes of a trial is sign-up's (forge 88k-4)
	paidTrial = "trial"
)

// warnings are the least time between each warning and the day it names.
var warnings = []time.Duration{90 * aDay, 30 * aDay, 7 * aDay}

// paidBy is who pays for the person now (catalog.Paid…), or "".
func (t shared) paidBy(user uint64) string {
	own := t.own(t.id, user)
	switch {
	case t.elsewhere[user]:
		return catalog.PaidBusiness
	case isPaying(own) && own.Status == "trialing":
		return paidTrial
	case isPaying(own):
		return catalog.PaidSelf
	case t.takes(user) && isPaying(t.own(t.id, t.payer())):
		return catalog.PaidOther
	}
	return ""
}

// ended tells whether what is not paid for is over for the person.
func (t shared) ended(user uint64) bool {
	b := t.bills[user]
	return b.LapsedAt != nil && b.FreeUntil != nil && !t.now.Before(*b.FreeUntil) && t.paidBy(user) == ""
}

// had tells whether the tenant has or had the plan. One that never did owes
// nothing.
func (t shared) had() bool {
	for _, u := range t.people {
		if by := t.paidBy(u.ID); t.bills[u.ID].Paid != "" || by != "" && by != paidTrial {
			return true
		}
	}
	return false
}

// needed are the plan's applications that nothing else gives the tenant.
func (s *service) needed(o offers, tenant uint64) map[string]bool {
	var others []string
	for _, x := range o.sales {
		if x.TenantID == tenant && x.live() && x.app != catalog.PersonalPlan {
			others = append(others, x.app)
		}
	}
	return s.less(o, tenant, catalog.PersonalPlan, others...)
}

// lapses keeps since when nobody pays for each person, and tells them, at
// their own address: that it is so, and never why.
func (s *service) lapses(ctx context.Context, t shared) error {
	if !t.open || !t.sold || !t.had() {
		return nil
	}
	o, err := s.offers(ctx)
	if err != nil {
		return err
	}
	owes := len(s.needed(o, t.id)) > 0
	gdb := s.db.WithContext(ctx)
	for _, u := range t.people {
		b, by := t.bills[u.ID], t.paidBy(u.ID)
		switch {
		case by == paidTrial:
			by = b.Paid
			fallthrough
		case by != "" || !owes:
			if b.LapsedAt != nil || b.Paid != by && by != "" {
				if err := say(gdb, t.id, u.ID, map[string]any{"paid": cmp.Or(by, b.Paid), "lapsed_at": nil, "free_until": nil, "told": ""}); err != nil {
					return err
				}
			}
			continue
		case b.LapsedAt == nil:
			from, free := t.now, catalog.FreeAfterBusiness
			switch b.Paid {
			case catalog.PaidSelf:
				free = catalog.Grace
				if e := t.own(t.id, u.ID); e != nil && e.StoppedAt != nil {
					from = *e.StoppedAt
				}
			case catalog.PaidOther:
				free = catalog.Grace
			}
			until := from.Add(free)
			if b.ID == 0 {
				if err := say(gdb, t.id, u.ID, map[string]any{"told": ""}); err != nil {
					return err
				}
			}
			r := gdb.Model(&catalog.PersonalBill{}).Where("tenant_id = ? AND user_id = ? AND lapsed_at IS NULL", t.id, u.ID).Updates(map[string]any{"lapsed_at": from, "free_until": until, "told": ""})
			if r.Error != nil {
				return r.Error
			}
			if r.RowsAffected == 0 {
				continue // another process was first, and tells them
			}
			b.LapsedAt, b.FreeUntil, b.Told = &from, &until, ""
		}
		step := b.Step(t.now)
		if step == b.Told || !s.mayTry(t.id, u.ID) {
			continue
		}
		r := gdb.Model(&catalog.PersonalBill{}).Where("tenant_id = ? AND user_id = ? AND lapsed_at IS NOT NULL AND told = ?", t.id, u.ID, b.Told).Update("told", step)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected > 0 {
			subject, body := lapseMail(t.tenant.Name, b, step)
			s.tellLapse(ctx, t.id, u.ID, b.Told, step, subject, body)
		}
	}
	return nil
}

// tellLapse mails the person, without making whoever asked wait. A mail that
// could not go out, as while a server starts, is tried again in some minutes.
func (s *service) tellLapse(ctx context.Context, tenant, user uint64, was, step, subject, body string) {
	ctx = context.WithoutCancel(ctx)
	send := func() {
		if s.reach(ctx, []uint64{user}, subject, body) > 0 {
			return
		}
		s.tried.Store([2]uint64{tenant, user}, s.now())
		if err := s.db.WithContext(ctx).Model(&catalog.PersonalBill{}).Where("tenant_id = ? AND user_id = ? AND told = ?", tenant, user, step).Update("told", was).Error; err != nil {
			log.With("tenantId", tenant).Warn(ctx, "that somebody could not be told is not kept: %v", err)
		}
	}
	if s.deps().Reach != nil { // given, it answers at once
		send()
		return
	}
	go send()
}

// mayTry tells whether the last mail to the person that failed is long ago.
func (s *service) mayTry(tenant, user uint64) bool {
	at, ok := s.tried.Load([2]uint64{tenant, user})
	return !ok || s.now().Sub(at.(time.Time)) >= 5*time.Minute
}

func lapseMail(name string, b catalog.PersonalBill, step string) (subject, body string) {
	pay := "\n\nYou can pay for it in " + inAccount + ". Everything then works again as you left it."
	until := b.FreeUntil.Format(day)
	switch {
	case step == catalog.TellEnded:
		return "You can read and export " + name + ", and not change it",
			"Your Personal plan in the personal tenant " + name + " is not paid for, so you can read and export what is in its applications, but not change it. Nothing was deleted: it is kept for at least a year." + pay
	case step == catalog.TellSoon:
		return "You can change things in " + name + " until " + until,
			"Your Personal plan in the personal tenant " + name + " is not paid for. After " + until + " you can read and export what is in its applications, but not change it. Nothing is deleted then." + pay
	case b.Paid == "":
		return "Your Personal plan in " + name,
			"Nobody pays for your Personal plan in the personal tenant " + name + " yet. Everything works all the same until " + until + ". After that you can read and export what is in its applications, but not change it." + pay
	}
	return "Your Personal plan in " + name + " is no longer paid for",
		"Nobody pays for your Personal plan in the personal tenant " + name + " any more. Everything goes on as before until " + until + ". After that you can read and export what is in its applications, but not change it. Nothing is deleted then." + pay
}

// stillFree tells whether everything goes on in the tenant for somebody whom
// nobody pays for any more.
func (s *service) stillFree(ctx context.Context, tenant uint64) (bool, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&catalog.PersonalBill{}).Where("tenant_id = ? AND lapsed_at IS NOT NULL AND free_until > ?", tenant, s.now()).Count(&n).Error
	return n > 0, err
}

// ownPlans are the subscriptions to a person's own plan in a personal tenant,
// which hold back that person alone (personHolds). One whose free trial was
// never paid is a trial's end like any other.
func (s *service) ownPlans(ctx context.Context, o offers) (map[uint64]bool, error) {
	out := map[uint64]bool{}
	in := map[uint64][]uint64{}
	for _, x := range o.sales {
		if x.app == catalog.PersonalPlan && x.UserID != 0 && x.StoppedAt != nil && !x.TrialOver {
			in[x.TenantID] = append(in[x.TenantID], x.ID)
		}
	}
	if len(in) == 0 {
		return out, nil
	}
	var personal []uint64
	if err := s.db.WithContext(ctx).Model(&identity.Tenant{}).Where("id IN ? AND kind = ?", slices.Collect(maps.Keys(in)), identity.TenantPersonal).Pluck("id", &personal).Error; err != nil {
		return nil, err
	}
	for _, id := range personal {
		for _, sub := range in[id] {
			out[sub] = true
		}
	}
	return out, nil
}

// personHolds is what is held for each person nobody pays for any more, and
// for a whole tenant, its own work too, when that is everybody.
func (s *service) personHolds(ctx context.Context, o offers) ([]appcatalogservice.Hold, error) {
	gdb := s.db.WithContext(ctx)
	var over []uint64
	if err := gdb.Model(&catalog.PersonalBill{}).Where("lapsed_at IS NOT NULL AND free_until <= ?", s.now()).Distinct().Order("tenant_id").Pluck("tenant_id", &over).Error; err != nil || len(over) == 0 {
		return nil, err
	}
	p, err := readPlans(gdb, s.now())
	if err != nil || !p.sold {
		return nil, err
	}
	var out []appcatalogservice.Hold
	for _, id := range over {
		t, err := s.shared(gdb, p, id)
		if err != nil {
			return nil, err
		}
		if !t.open || !t.tenant.Personal() {
			continue
		}
		var held []uint64
		for _, u := range t.people {
			if t.ended(u.ID) {
				held = append(held, u.ID)
			}
		}
		if len(held) == 0 {
			continue
		}
		if len(held) == len(t.people) {
			held = []uint64{0}
		}
		for _, app := range slices.Sorted(maps.Keys(s.needed(o, id))) {
			name := app
			if pkg, ok := catalog.Find(s.deps().Registry, app); ok {
				name = pkg.Title
			}
			for _, u := range held {
				out = append(out, appcatalogservice.Hold{TenantID: id, App: app, Name: name, Personal: true, UserID: u})
			}
		}
	}
	return out, nil
}

// stands says how it stands for the caller when nobody pays for them.
func (s *service) stands(gdb *gorm.DB, t shared, me uint64, out *appcatalogservice.PersonalPlan) error {
	b := t.bills[me]
	if t.sold && b.LapsedAt != nil && t.paidBy(me) == "" {
		out.FreeUntil, out.Held = b.FreeUntil, t.ended(me)
	}
	var row catalog.PersonalEnd
	if err := gdb.Where("tenant_id = ? AND warned > 0", t.id).Limit(1).Find(&row).Error; err != nil {
		return err
	}
	if row.ID != 0 && t.allEnded() {
		out.Goes = &row.EndsOn
	}
	return nil
}

func (t shared) allEnded() bool {
	return len(t.people) > 0 && !slices.ContainsFunc(t.people, func(u identity.User) bool { return !t.ended(u.ID) })
}

// wholeLook tells, once an hour in each process, to go through every
// personal tenant rather than those somebody said something in; and once more
// five minutes after the process started, when mail may not go out yet.
func (s *service) wholeLook() bool {
	now := s.now().Unix()
	last, next := s.looked.Load(), now
	if last == 0 {
		next = now - 3600 + 300
	}
	return (last == 0 || now-last >= 3600) && s.looked.CompareAndSwap(last, next)
}

// ends warns the people of a tenant nobody has been able to change anything
// in for long, and deletes it. Each step is taken by one process, and the day
// moves on when a warning went out late, or reached nobody.
func (s *service) ends(args features.ServiceArgs, tenant uint64) error {
	ctx := args.Context()
	gdb := s.db.WithContext(ctx)
	p, err := readPlans(gdb, s.now())
	if err != nil {
		return err
	}
	t, err := s.shared(gdb, p, tenant)
	if err != nil {
		return err
	}
	var row catalog.PersonalEnd
	if err := gdb.Where("tenant_id = ?", tenant).Limit(1).Find(&row).Error; err != nil {
		return err
	}
	goes, since, err := s.unpaid(ctx, t)
	if err != nil {
		return err
	}
	if !goes { // begun again from the first warning, should it ever come to it
		if row.ID == 0 {
			return nil
		}
		return gdb.Where("id = ?", row.ID).Delete(&catalog.PersonalEnd{}).Error
	}
	on := row.EndsOn
	if row.ID == 0 {
		on = since.Add(catalog.KeepUnpaid)
	}
	if row.Warned >= len(warnings) {
		if t.now.Before(on) {
			return nil
		}
		return s.end(args, t)
	}
	was := on
	lead := warnings[row.Warned]
	left := on.Sub(t.now)
	if left > lead {
		return nil
	}
	if row.ID == 0 || left < lead-2*aDay {
		on = noon(later(on, t.now.Add(lead)).Add(aDay)) // when it is that day all over the world
	}
	next := catalog.PersonalEnd{TenantID: tenant, EndsOn: on, Warned: row.Warned + 1}
	if row.ID == 0 {
		if err := gdb.Create(&next).Error; err != nil {
			return err // another process was first
		}
	} else {
		r := gdb.Model(&catalog.PersonalEnd{}).Where("id = ? AND warned = ?", row.ID, row.Warned).Updates(map[string]any{"ends_on": on, "warned": next.Warned})
		if r.Error != nil || r.RowsAffected == 0 {
			return r.Error
		}
		next.ID = row.ID
	}
	var to []uint64
	for _, u := range t.people {
		to = append(to, u.ID)
	}
	subject, body := goodbye(t.tenant.Name, on, next.Warned == len(warnings))
	if s.reach(ctx, to, subject, body) > 0 {
		return nil
	}
	// nothing is deleted that nobody could be told of
	if err := gdb.Model(&catalog.PersonalEnd{}).Where("id = ?", next.ID).Updates(map[string]any{"warned": row.Warned, "ends_on": was}).Error; err != nil {
		return err
	}
	return errors.New("nobody in it could be told that it goes")
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func noon(t time.Time) time.Time { return t.UTC().Truncate(aDay).Add(aDay / 2) }

func goodbye(name string, on time.Time, last bool) (subject, body string) {
	when := on.Format("January 2, 2006")
	body = "Nobody has paid for the personal tenant " + name + " in a long time. On " + when + " it is deleted, with everything in it.\n\n" +
		"To keep it, pay for your Personal plan before that day, in " + inAccount + ". Everything then works again as you left it.\n\n" +
		"To take your things with you, choose \"Take your things\" there. You get a file with your documents and records that opens without Axiom.\n\n"
	if last {
		return "The personal tenant " + name + " is deleted on " + when, body + "This is the last mail about it."
	}
	return "The personal tenant " + name + " is deleted on " + when, body + "If you want neither, you need do nothing. We write again before that day."
}

func (s *service) reach(ctx context.Context, users []uint64, subject, body string) int {
	if reach := s.deps().Reach; reach != nil {
		return reach(ctx, users, subject, body)
	}
	return factors.Keeper{DB: s.db}.Reach(ctx, users, subject, body)
}

// unpaid tells whether nobody in the tenant is paid for, nor it by anything
// else, and since when nobody can change anything there. A new reason to
// keep a personal tenant belongs here.
func (s *service) unpaid(ctx context.Context, t shared) (bool, time.Time, error) {
	var since time.Time
	if !t.open || !t.tenant.Personal() || t.tenant.ClosesAt != nil || tenancy.Suspended(t.id) || !t.sold || !t.allEnded() {
		return false, since, nil
	}
	for _, u := range t.people {
		since = later(since, *t.bills[u.ID].FreeUntil)
	}
	gdb := s.db.WithContext(ctx)
	o, err := s.offers(ctx)
	if err != nil {
		return false, since, err
	}
	for app, to := range o.tenants { // offered to it by a person
		if o.audience[app] == catalog.OfferSelected && slices.Contains(to, t.id) {
			return false, since, nil
		}
	}
	var subs []catalog.Entitlement
	if err := gdb.Where("tenant_id = ?", t.id).Find(&subs).Error; err != nil {
		return false, since, err
	}
	for _, e := range subs {
		if st, until := e.Standing(t.now); catalog.Paying(e.Status) || st == catalog.StandingPaid || st == catalog.StandingGrace {
			return false, since, nil
		} else {
			since = later(since, until)
		}
	}
	var waiting int64 // somebody is paying just now
	if err := gdb.Model(&catalog.Purchase{}).Where("tenant_id = ? AND session <> '' AND settled_at IS NULL", t.id).Count(&waiting).Error; err != nil {
		return false, since, err
	}
	return waiting == 0, since, nil
}

// end deletes it, once Stripe asks for nothing for it any more.
func (s *service) end(args features.ServiceArgs, t shared) error {
	for _, e := range t.subs {
		if e.TenantID == t.id && e.Status != "canceled" && e.Status != "incompleteExpired" && !e.Ends {
			if _, f := s.change(args, e, 0, appcatalogservice.EndsYes); f != nil {
				return asError(f)
			}
		}
	}
	end := s.deps().End
	if end == nil {
		return errors.New("tenants cannot be deleted here")
	}
	if err := end(args.Context(), t.id); err != nil {
		return err
	}
	log.With("tenantId", t.id).Info(args.Context(), "a personal tenant nobody had paid for in a year was deleted")
	return s.db.WithContext(args.Context()).Where("tenant_id = ?", t.id).Delete(&catalog.PersonalEnd{}).Error
}
