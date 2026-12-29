package impl

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/factors"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"gorm.io/gorm"
)

// Paying for the Personal plan in a personal tenant (forge 79b-3,
// documentation/MultiTenant.md › Built in forge 79b-3). Every subscription is
// one person's (Entitlement.UserID): one bill for everybody is the payer's
// own, for as many people as nobody else pays for. Who that is is worked out
// here whenever it is asked, from what each said (catalog.PersonalBill), the
// subscriptions and whom a business pays for.

// PersonalPays tells whether the user has a plan that is paid for, or was so
// lately that it still counts; a free trial is not.
func PersonalPays(tx *gorm.DB, user uint64, now time.Time) (bool, error) {
	p, err := readPlans(tx, now, user)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(p.subs, p.counts), nil
}

// plans are the subscriptions to people's own plans.
type plans struct {
	seller   uint64
	sold     bool // the plan is sold here, so whoever needs it can have it
	now      time.Time
	subs     []catalog.Entitlement
	business map[uint64]bool // the tenants of theirs that are no personal ones
}

func readPlans(tx *gorm.DB, now time.Time, users ...uint64) (p plans, err error) {
	q := func() *gorm.DB { return tx.Session(&gorm.Session{NewDB: true}) }
	p.now, p.business = now, map[uint64]bool{}
	var seller catalog.Seller
	if err := q().Where("name = ?", catalog.SalesID).Limit(1).Find(&seller).Error; err != nil || seller.TenantID == 0 {
		return p, err
	}
	p.seller = seller.TenantID
	var n int64
	if err := q().Model(&catalog.Sale{}).Where("seller_id = ? AND plan = ?", p.seller, true).Count(&n).Error; err != nil {
		return p, err
	}
	p.sold = n > 0
	of := q().Where("seller_id = ? AND user_id <> 0 AND tenant_id <> 0 AND item IN (?)", p.seller,
		q().Model(&catalog.Sale{}).Select("item").Where("seller_id = ? AND plan = ?", p.seller, true))
	if len(users) > 0 {
		of = of.Where("user_id IN ?", users)
	}
	if err := of.Order("id").Find(&p.subs).Error; err != nil || len(p.subs) == 0 {
		return p, err
	}
	var in, business []uint64
	for _, e := range p.subs {
		in = append(in, e.TenantID)
	}
	if err := q().Model(&identity.Tenant{}).Where("id IN ? AND kind <> ?", in, identity.TenantPersonal).Pluck("id", &business).Error; err != nil {
		return p, err
	}
	for _, id := range business {
		p.business[id] = true
	}
	return p, nil
}

// counts tells whether the subscription is paid, or stopped lately.
func (p plans) counts(e catalog.Entitlement) bool {
	s, _ := e.Standing(p.now)
	return (s == catalog.StandingPaid || s == catalog.StandingGrace) && e.Status != "trialing"
}

// own is the user's subscription in the tenant that matters: one that is
// paid, else the last.
func (p plans) own(tenant, user uint64) *catalog.Entitlement {
	var best *catalog.Entitlement
	for i, e := range p.subs {
		if e.TenantID == tenant && e.UserID == user && (best == nil || catalog.Paying(e.Status) || !catalog.Paying(best.Status)) {
			best = &p.subs[i]
		}
	}
	return best
}

// done tells whether a subscription will never be paid again, one that is
// only unpaid too: its person pays anew.
func done(e catalog.Entitlement) bool {
	return e.Status == "canceled" || e.Status == "incompleteExpired" || e.Status == "unpaid"
}

func isPaying(e *catalog.Entitlement) bool { return e != nil && catalog.Paying(e.Status) }

// shared is one personal tenant with what each person in it said and pays.
type shared struct {
	plans
	tenant    identity.Tenant // ID 0 once it is gone
	id        uint64
	open      bool
	people    []identity.User
	bills     map[uint64]catalog.PersonalBill
	elsewhere map[uint64]bool
}

func (s *service) shared(tx *gorm.DB, p plans, tenant uint64) (t shared, err error) {
	t = shared{plans: p, id: tenant, bills: map[uint64]catalog.PersonalBill{}, elsewhere: map[uint64]bool{}}
	q := func() *gorm.DB { return tx.Session(&gorm.Session{NewDB: true}) }
	if err := q().Where("id = ?", tenant).Limit(1).Find(&t.tenant).Error; err != nil {
		return t, err
	}
	t.open = t.tenant.ID != 0 && !tenancy.Closed(tenant)
	if err := q().Joins("JOIN memberships ON memberships.user_id = users.id").
		Where("memberships.tenant_id = ? AND memberships.kind = ?", tenant, identity.KindMember).Order("users.username").Find(&t.people).Error; err != nil {
		return t, err
	}
	var bills []catalog.PersonalBill
	if err := q().Where("tenant_id = ?", tenant).Find(&bills).Error; err != nil {
		return t, err
	}
	for _, b := range bills {
		t.bills[b.UserID] = b
	}
	for _, u := range t.people {
		if t.elsewhere[u.ID], err = identity.Sponsored(tx, u.ID); err != nil {
			return t, err
		}
		if t.elsewhere[u.ID] {
			continue
		}
		mine := t.own(tenant, u.ID)
		t.elsewhere[u.ID] = slices.ContainsFunc(p.subs, func(e catalog.Entitlement) bool {
			// of two in personal tenants the first is needed, the other not
			return e.UserID == u.ID && e.TenantID != tenant && p.counts(e) && (p.business[e.TenantID] || !isPaying(mine) || e.ID < mine.ID)
		})
	}
	return t, nil
}

func (t shared) member(user uint64) bool {
	return slices.ContainsFunc(t.people, func(u identity.User) bool { return u.ID == user })
}

func (t shared) name(user uint64) string {
	for _, u := range t.people {
		if u.ID == user {
			return cmp.Or(u.DisplayName, u.Username)
		}
	}
	return "Somebody"
}

// payer is who offers to pay for everybody, 0 for nobody.
func (t shared) payer() uint64 {
	for id, b := range t.bills {
		if b.PaysAll != nil {
			return id
		}
	}
	return 0
}

// takes tells whether the user said yes to who offers now.
func (t shared) takes(user uint64) bool {
	by := t.payer()
	return by != 0 && by != user && t.bills[user].PaidBy == by && t.member(user)
}

// lasts tells whether the user's subscription is paid and goes on.
func (t shared) lasts(user uint64) bool {
	e := t.own(t.id, user)
	return isPaying(e) && (!e.Ends || t.bills[user].Idle)
}

// billed tells whether the user is on the bill of whoever's offer they took.
// Until the days they paid for themselves are over, they are not.
func (t shared) billed(user uint64) bool {
	return t.takes(user) && !t.elsewhere[user] && !isPaying(t.own(t.id, user))
}

// wants is how many people the user's subscription is to be for.
func (t shared) wants(user uint64) int {
	if !t.open || !t.member(user) {
		return 0
	}
	n := 0
	if !t.elsewhere[user] {
		n++
	}
	if t.payer() != user {
		return n
	}
	for _, u := range t.people {
		if t.billed(u.ID) {
			n++
		}
	}
	return n
}

// tell mails people at their private addresses, never at a business's.
func (s *service) tell(ctx context.Context, users []uint64, subject, body string) {
	if tell := s.deps().Tell; tell != nil {
		tell(ctx, users, subject, body)
		return
	}
	factors.Keeper{DB: s.db}.TellPrivately(ctx, users, subject, body)
}

// asPerson refuses everyone but a person with an account, and gives them.
func (s *service) asPerson(args features.ServiceArgs) (u identity.User, f *features.ServiceResponse) {
	if f := check(args, "account.personal", tenantResource(args.Principal.TenantID)); f != nil {
		return u, f
	}
	if args.Principal.Kind != features.PrincipalUser || args.Principal.UserID == 0 || args.Principal.Guest {
		return u, fail(args, http.StatusForbidden, "access_denied", "Only a person has a personal tenant")
	}
	if err := s.db.WithContext(args.Context()).Where("id = ?", args.Principal.UserID).Limit(1).Find(&u).Error; err != nil {
		return u, internal(args, err)
	}
	if u.ID == 0 {
		return u, fail(args, http.StatusConflict, "no_account", "Set up accounts first")
	}
	return u, nil
}

// mine is the personal tenant with the caller in it, or a refusal.
func (s *service) mine(args features.ServiceArgs, tenant uint64) (t shared, f *features.ServiceResponse) {
	gdb := s.db.WithContext(args.Context())
	p, err := readPlans(gdb, s.now())
	if err == nil {
		t, err = s.shared(gdb, p, tenant)
	}
	switch {
	case err != nil:
		return t, internal(args, err)
	case !t.open || !t.tenant.Personal() || !t.member(args.Principal.UserID):
		return t, fail(args, http.StatusNotFound, "tenant_not_found", "You are in no such personal tenant")
	}
	return t, nil
}

// planItems are what the plan can be paid by, the month first.
func (s *service) planItems(ctx context.Context) (items []appcatalogservice.SaleItem, shop appcatalogservice.Shop, err error) {
	items = []appcatalogservice.SaleItem{}
	seller, sales, _, err := s.ofSeller(ctx)
	read := s.deps().Selling
	if err != nil || seller == 0 || read == nil || s.deps().Till.Stripe == nil {
		return items, shop, err
	}
	plan := func(x catalog.Sale) bool { return x.Plan && (x.AppID == "" || x.AppID == catalog.PersonalPlan) }
	any := false
	for _, x := range sales {
		any = any || plan(x)
	}
	if !any {
		return items, shop, nil
	}
	if shop, err = read(ctx, seller); err != nil {
		return items, shop, err
	}
	for _, it := range shop.Items {
		if plan(sales[it.Item]) && !it.Ended && (it.Interval == "month" || it.Interval == "year") {
			said(&it, sales[it.Item])
			items = append(items, it)
		}
	}
	slices.SortFunc(items, func(a, b appcatalogservice.SaleItem) int {
		return cmp.Or(strings.Compare(a.Interval, b.Interval), cheaper(a, b))
	})
	return items, shop, nil
}

// PersonalPlans is who pays in each of the caller's personal tenants.
func (s *service) PersonalPlans(args appcatalogservice.PersonalPlansArgs) appcatalogservice.PersonalPlansResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.PersonalPlansResponse {
		return appcatalogservice.PersonalPlansResponse{Common: *f}
	}
	me, f := s.asPerson(args.ServiceArgs)
	if f != nil {
		return refuse(f)
	}
	ctx := args.Context()
	gdb := s.db.WithContext(ctx)
	waiting, err := s.finish(ctx, me.ID, false)
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	items, shop, err := s.planItems(ctx)
	if err != nil { // what is paid already is still shown
		log.Warn(ctx, "what the Personal plan costs cannot be read: %v", err)
	}
	out := appcatalogservice.PersonalPlansResponse{Common: features.OK(), Items: items, Currency: cmp.Or(shop.Currency, "usd"), Tenants: []appcatalogservice.PersonalPlan{}}
	if !identity.PersonalOn(ctx) {
		out.Items = []appcatalogservice.SaleItem{}
	}
	p, err := readPlans(gdb, s.now())
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	tenants, err := identity.TenantsOf(gdb, me.ID)
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	has := false
	for _, x := range tenants {
		has = has || x.PersonalOf == me.ID
		if !x.Personal() {
			continue
		}
		t, err := s.shared(gdb, p, x.ID)
		if err != nil {
			return refuse(internal(args.ServiceArgs, err))
		}
		one := t.as(me.ID, shop)
		if one.Covered, err = identity.PersonalCovered(gdb, x.ID); err != nil {
			return refuse(internal(args.ServiceArgs, err))
		}
		one.Finishing = slices.Contains(waiting, x.ID)
		if err := s.stands(gdb, t, me.ID, &one); err != nil {
			return refuse(internal(args.ServiceArgs, err))
		}
		out.Tenants = append(out.Tenants, one)
	}
	out.Finishing = slices.Contains(waiting, 0)
	if !has && !out.Finishing && len(out.Items) > 0 {
		free, err := identity.Sponsored(gdb, me.ID)
		if err != nil {
			return refuse(internal(args.ServiceArgs, err))
		}
		out.New = !free
	}
	return out
}

// as is the tenant as one person in it may know it: never why somebody else
// is not on a bill.
func (t shared) as(me uint64, shop appcatalogservice.Shop) appcatalogservice.PersonalPlan {
	out := appcatalogservice.PersonalPlan{TenantID: t.id, Pays: t.wants(me), Offers: t.payer() == me}
	bill, e := t.bills[me], t.own(t.id, me)
	if e != nil && !done(*e) {
		b := shop.Bills[e.Subscription]
		sub := &appcatalogservice.PersonalSubscription{Ends: e.Ends, Unneeded: bill.Idle, Unpaid: !isPaying(e), People: max(e.Quantity, 1), Rate: b.Rate, Interval: b.Interval}
		if e.PaidUntil != nil {
			sub.Until = *e.PaidUntil
		}
		out.Subscription, out.By = sub, appcatalogservice.PersonalSelf
	}
	by := t.payer()
	switch {
	case t.elsewhere[me] && (out.Subscription == nil || out.Pays == 0):
		out.By = appcatalogservice.PersonalElsewhere
	case out.Subscription != nil:
	case t.takes(me) && isPaying(t.own(t.id, by)):
		out.By = appcatalogservice.PersonalOther
	case t.takes(me):
		out.By = appcatalogservice.PersonalWaits
	}
	if out.Offers {
		for _, u := range t.people {
			if u.ID == me {
				continue
			}
			x := appcatalogservice.PersonalOnBill{UserID: u.ID, Name: t.name(u.ID), Billed: t.billed(u.ID)}
			switch {
			case t.bills[u.ID].PaidBy == me:
				x.Answer = appcatalogservice.PersonalAnswerYes
			case t.bills[u.ID].SaidNo == me:
				x.Answer = appcatalogservice.PersonalAnswerNo
			}
			out.People = append(out.People, x)
		}
	} else if by != 0 {
		out.Payer = &appcatalogservice.PersonalPayer{UserID: by, Name: t.name(by)}
		if pays := t.own(t.id, by); isPaying(pays) {
			out.Payer.Pays, out.Payer.Ends = true, !t.lasts(by)
			if pays.PaidUntil != nil {
				out.Payer.Until = *pays.PaidUntil
			}
		}
		switch by {
		case bill.PaidBy:
			out.Answer = appcatalogservice.PersonalAnswerYes
		case bill.SaidNo:
			out.Answer = appcatalogservice.PersonalAnswerNo
		}
	}
	return out
}

// say writes what the user said of who pays in the tenant.
func say(tx *gorm.DB, tenant, user uint64, set map[string]any) error {
	fresh := func() *gorm.DB { return tx.Session(&gorm.Session{NewDB: true}) }
	r := fresh().Model(&catalog.PersonalBill{}).Where("tenant_id = ? AND user_id = ?", tenant, user).Updates(set)
	if r.Error != nil || r.RowsAffected > 0 {
		return r.Error
	}
	if err := fresh().Create(&catalog.PersonalBill{TenantID: tenant, UserID: user}).Error; err != nil {
		return err
	}
	return fresh().Model(&catalog.PersonalBill{}).Where("tenant_id = ? AND user_id = ?", tenant, user).Updates(set).Error
}

// release takes the user's offer back and gives whom they paid for: once,
// however many processes do.
func (s *service) release(ctx context.Context, tenant, user uint64) (paid []uint64, err error) {
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := func() *gorm.DB { return tx.Session(&gorm.Session{NewDB: true}).Model(&catalog.PersonalBill{}) }
		r := q().Where("tenant_id = ? AND user_id = ? AND pays_all IS NOT NULL", tenant, user).Update("pays_all", nil)
		if r.Error != nil || r.RowsAffected == 0 {
			return r.Error
		}
		if err := q().Where("tenant_id = ? AND paid_by = ?", tenant, user).Pluck("user_id", &paid).Error; err != nil {
			return err
		}
		return q().Where("tenant_id = ? AND paid_by = ?", tenant, user).Update("paid_by", 0).Error
	})
	return paid, err
}

const (
	day       = "January 2"
	inAccount = "Account › Tenants"
)

// SetPersonalBill says who pays for whom.
func (s *service) SetPersonalBill(args appcatalogservice.SetPersonalBillArgs) appcatalogservice.SetPersonalBillResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.SetPersonalBillResponse {
		return appcatalogservice.SetPersonalBillResponse{Common: *f}
	}
	no := func(code, format string, a ...any) appcatalogservice.SetPersonalBillResponse {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, code, format, a...))
	}
	u, f := s.asPerson(args.ServiceArgs)
	if f != nil {
		return refuse(f)
	}
	defer s.lock(args.TenantID)()
	t, f := s.mine(args.ServiceArgs, args.TenantID)
	if f != nil {
		return refuse(f)
	}
	ctx, me := args.Context(), u.ID
	gdb := s.db.WithContext(ctx)
	sub, by, name := t.own(t.id, me), t.payer(), t.tenant.Name
	var err error
	var told []func()
	tell := func(subject, body string, to ...uint64) {
		if len(to) > 0 {
			told = append(told, func() { s.tell(ctx, to, subject, body) })
		}
	}
	switch args.Do {
	case appcatalogservice.PersonalPayAll:
		switch {
		case by == me:
			return appcatalogservice.SetPersonalBillResponse{Common: features.OK()}
		case by != 0:
			return no("payer_exists", "%s offers to pay for everybody already", t.name(by))
		case len(t.people) < 2:
			return no("alone", "There is nobody else in %s", name)
		case isPaying(sub) && !t.lasts(me):
			return no("ends", "Your subscription ends. Keep it first")
		}
		err = gdb.Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&catalog.PersonalBill{}).Where("tenant_id = ? AND said_no = ?", t.id, me).Update("said_no", 0).Error; err != nil {
				return err
			}
			return say(tx, t.id, me, map[string]any{"pays_all": t.id, "offered_at": s.now(), "paid_by": 0, "said_no": 0})
		})
		if err != nil { // somebody else was quicker
			if now, f := s.mine(args.ServiceArgs, args.TenantID); f == nil && now.payer() != 0 && now.payer() != me {
				return no("payer_exists", "%s offers to pay for everybody already", now.name(now.payer()))
			}
		}
		for _, x := range t.people {
			if x.ID != me {
				tell(t.name(me)+" offers to pay for you in "+name, t.name(me)+" offers to pay for everybody in the personal tenant "+name+", you too. Answer in "+inAccount+". Nothing changes until you say yes.", x.ID)
			}
		}
	case appcatalogservice.PersonalPayMine:
		if by != me {
			return no("offer_over", "You pay for nobody else here")
		}
		var paid []uint64
		if paid, err = s.release(ctx, t.id, me); err == nil {
			tell(t.name(me)+" no longer pays for you in "+name, t.name(me)+" pays only for themselves in the personal tenant "+name+" from now on. You can pay for yourself in "+inAccount+".", paid...)
		}
	case appcatalogservice.PersonalYes:
		if by == 0 || by == me || by != args.From {
			return no("offer_over", "That offer was taken back")
		}
		if e := t.own(t.id, by); isPaying(e) && !t.lasts(by) {
			return no("offer_over", "%s stops paying", t.name(by))
		}
		err = say(gdb, t.id, me, map[string]any{"paid_by": by, "said_no": 0})
	case appcatalogservice.PersonalNo:
		if by == 0 || by == me || by != args.From {
			return no("offer_over", "That offer was taken back")
		}
		err = say(gdb, t.id, me, map[string]any{"paid_by": 0, "said_no": by})
	case appcatalogservice.PersonalStop:
		if !isPaying(sub) {
			return no("nothing_paid", "You pay for nothing here")
		}
		if !sub.Ends {
			if _, f := s.change(args.ServiceArgs, *sub, 0, appcatalogservice.EndsYes); f != nil {
				return refuse(f)
			}
		}
		err = say(gdb, t.id, me, map[string]any{"idle": false})
		var paid []uint64
		for _, x := range t.people {
			if t.takes(x.ID) && by == me {
				paid = append(paid, x.ID)
			}
		}
		if sub.PaidUntil != nil && (!sub.Ends || t.bills[me].Idle) {
			tell(t.name(me)+" stops paying for you in "+name, t.name(me)+" pays for you in the personal tenant "+name+" until "+sub.PaidUntil.Format(day)+". Nothing changes before then; after it you can pay for yourself in "+inAccount+".", paid...)
		}
	case appcatalogservice.PersonalKeep:
		if !isPaying(sub) || !sub.Ends {
			return no("nothing_ends", "You have no subscription here that ends")
		}
		b := t.bills[me]
		b.PaidBy, t.bills[me] = 0, b
		n := t.wants(me)
		if n == 0 {
			return no("nobody_to_pay", "There is nobody here to pay for")
		}
		if _, f := s.change(args.ServiceArgs, *sub, n, appcatalogservice.EndsNo); f != nil {
			return refuse(f)
		}
		err = say(gdb, t.id, me, map[string]any{"idle": false, "paid_by": 0})
	default:
		return refuse(fail(args.ServiceArgs, http.StatusBadRequest, "bad_request", "say what to do"))
	}
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	for _, f := range told {
		f()
	}
	if err := s.syncOne(args.ServiceArgs, t.id); err != nil { // it is said, and done within a minute
		log.With("tenantId", t.id).Warn(ctx, "who a personal subscription is for is not in step: %v", err)
	}
	s.changed()
	return appcatalogservice.SetPersonalBillResponse{Common: features.OK()}
}

// change has the seller's Billing change a subscription in Stripe, and keeps
// what it is now; the event that follows says the same. Of two processes that
// do it at once, one is first.
func (s *service) change(args features.ServiceArgs, e catalog.Entitlement, quantity int, ends string) (first bool, f *features.ServiceResponse) {
	if _, _, f := s.billing(args, "fn-billing-changeSubscription", map[string]any{"subscription": e.Subscription, "quantity": quantity, "ends": ends, "discount": "",
		// Billing hears of the change before this one only from Stripe
		"once": strconv.FormatUint(features.NewTSID(), 10)}); f != nil {
		return false, f
	}
	gdb := s.db.WithContext(args.Context())
	for range 3 { // the event of an earlier change may come meanwhile
		set := map[string]any{}
		if quantity > 0 && quantity != e.Quantity {
			set["quantity"] = quantity
		}
		if ends != "" && e.Ends != (ends == appcatalogservice.EndsYes) {
			set["ends"] = !e.Ends
		}
		if len(set) == 0 {
			return false, nil
		}
		r := gdb.Model(&catalog.Entitlement{}).Where("id = ? AND seq = ? AND quantity = ? AND ends = ?", e.ID, e.Seq, e.Quantity, e.Ends).Updates(set)
		if r.Error != nil {
			return false, internal(args, r.Error)
		}
		if r.RowsAffected > 0 {
			return true, nil
		}
		if err := gdb.Where("id = ?", e.ID).First(&e).Error; err != nil {
			return false, internal(args, err)
		}
	}
	return false, nil
}

func asError(f *features.ServiceResponse) error {
	if f == nil {
		return nil
	}
	return errors.New(cmp.Or(f.Message, f.ErrorCode, "it failed"))
}

func (s *service) syncOne(args features.ServiceArgs, tenant uint64) error {
	gdb := s.db.WithContext(args.Context())
	p, err := readPlans(gdb, s.now())
	if err != nil {
		return err
	}
	return s.sync(args, p, tenant)
}

// sync keeps each payer's subscription in the tenant at the people it is for,
// and ends the ones nobody needs. A payer's own end of theirs stands.
func (s *service) sync(args features.ServiceArgs, p plans, tenant uint64) error {
	ctx := args.Context()
	gdb := s.db.WithContext(ctx)
	t, err := s.shared(gdb, p, tenant)
	if err != nil || p.business[tenant] || t.tenant.ID != 0 && !t.tenant.Personal() {
		return err
	}
	// who left, or whose subscription is over, offers nothing any more
	var gone []uint64
	for user, b := range t.bills {
		e := t.own(tenant, user)
		away := !t.member(user) && t.open
		finished := b.PaysAll != nil && b.OfferedAt != nil && e != nil && done(*e) && e.StoppedAt != nil && e.StoppedAt.After(*b.OfferedAt)
		if !away && !finished {
			continue
		}
		paid, err := s.release(ctx, tenant, user)
		if err != nil {
			return err
		}
		if len(paid) > 0 {
			name := cmp.Or(identity.UserName(ctx, s.db, user), "Somebody")
			s.tell(ctx, slices.DeleteFunc(paid, func(id uint64) bool {
				// whom they did pay for hears of it with the days they have (lapses)
				return !t.member(id) || t.sold && t.bills[id].Paid == catalog.PaidOther
			}), name+" no longer pays for you in "+t.tenant.Name,
				name+" no longer pays for you in the personal tenant "+t.tenant.Name+". You can pay for yourself in "+inAccount+".")
		}
		if away {
			gone = append(gone, user)
		}
	}
	if len(gone) > 0 {
		if err := gdb.Where("tenant_id = ? AND user_id IN ?", tenant, gone).Delete(&catalog.PersonalBill{}).Error; err != nil {
			return err
		}
	}
	if len(t.bills) > 0 { // read again with what was released
		if t, err = s.shared(gdb, p, tenant); err != nil {
			return err
		}
	}
	var failed []error
	to := func(e catalog.Entitlement, quantity int, ends string) (first, ok bool) {
		first, f := s.change(args, e, quantity, ends)
		if f != nil {
			failed = append(failed, asError(f))
		}
		return first, f == nil
	}
	for i, e := range t.subs {
		if e.TenantID != tenant || !catalog.Paying(e.Status) {
			continue
		}
		user := e.UserID
		idle := func(yes bool) {
			if err := say(gdb, tenant, user, map[string]any{"idle": yes}); err != nil {
				failed = append(failed, err)
			}
		}
		n := t.wants(user)
		switch {
		case t.own(tenant, user) != &t.subs[i], t.open && !t.member(user), t.tenant.ID == 0:
			// a second of theirs, or they or the tenant are gone for good
			if !e.Ends {
				to(e, 0, appcatalogservice.EndsYes)
			}
		case t.takes(user) && t.lasts(t.payer()):
			// the other pays once the days they paid for are over
			if !e.Ends {
				to(e, 0, appcatalogservice.EndsYes)
			} else if t.bills[user].Idle {
				idle(false)
			}
		case n == 0:
			if !e.Ends {
				if _, ok := to(e, 0, appcatalogservice.EndsYes); ok {
					idle(true)
				}
			}
		case e.Ends && !t.bills[user].Idle:
		case e.Ends:
			if _, ok := to(e, n, appcatalogservice.EndsNo); ok {
				idle(false)
			}
		case n != max(e.Quantity, 1):
			if first, _ := to(e, n, ""); first {
				who := "you alone"
				if n > 1 {
					who = "you and one more person"
				}
				if n > 2 {
					who = "you and two more people"
				}
				if t.elsewhere[user] {
					who = map[bool]string{true: "one person", false: "two people"}[n == 1]
				}
				s.tell(ctx, []uint64{user}, "What you pay for in "+t.tenant.Name+" changed",
					"Your subscription for the personal tenant "+t.tenant.Name+" is now for "+who+". The difference for the rest of the time you have paid for is on your next bill.\n\nYou see and change whom you pay for in "+inAccount+".")
			}
		}
	}
	if err := s.lapses(ctx, t); err != nil {
		failed = append(failed, err)
	}
	return errors.Join(failed...)
}

// KeepPersonal finishes what was paid for and keeps every payer's
// subscription in step.
func (s *service) KeepPersonal(args appcatalogservice.KeepPersonalArgs) appcatalogservice.KeepPersonalResponse {
	if f := onlyServer(args.ServiceArgs); f != nil {
		return appcatalogservice.KeepPersonalResponse{Common: *f}
	}
	broke := func(err error) appcatalogservice.KeepPersonalResponse {
		return appcatalogservice.KeepPersonalResponse{Common: *internal(args.ServiceArgs, err)}
	}
	ctx := args.Context()
	gdb := s.db.WithContext(ctx)
	if seller, err := s.seller(ctx); err != nil || seller == 0 {
		if err != nil {
			return broke(err)
		}
		return appcatalogservice.KeepPersonalResponse{Common: features.OK()}
	}
	if _, err := s.finish(ctx, 0, true); err != nil {
		return broke(err)
	}
	p, err := readPlans(gdb, s.now())
	if err != nil {
		return broke(err)
	}
	var tenants []uint64
	if err := gdb.Model(&catalog.PersonalBill{}).Distinct().Pluck("tenant_id", &tenants).Error; err != nil {
		return broke(err)
	}
	for _, e := range p.subs {
		if catalog.Paying(e.Status) && !p.business[e.TenantID] {
			tenants = append(tenants, e.TenantID)
		}
	}
	// Whoever came in lately and was not seen yet: a business that stops within
	// the hour would leave them without the days they have (forge 79e-1)
	var fresh []uint64
	if err := gdb.Model(&identity.Membership{}).
		Joins("JOIN tenants ON tenants.id = memberships.tenant_id AND tenants.kind = ?", identity.TenantPersonal).
		Where("memberships.kind = ? AND memberships.created_at > ?", identity.KindMember, s.now().Add(-2*time.Hour)).
		Where("NOT EXISTS (SELECT 1 FROM app_personal_bills b WHERE b.tenant_id = memberships.tenant_id AND b.user_id = memberships.user_id)").
		Distinct().Pluck("memberships.tenant_id", &fresh).Error; err != nil {
		return broke(err)
	}
	if p.sold {
		tenants = append(tenants, fresh...)
	}
	whole := s.wholeLook()
	if whole && p.sold { // somebody a business paid for has said nothing yet
		var all []uint64
		if err := gdb.Model(&identity.Tenant{}).Where("kind = ?", identity.TenantPersonal).Pluck("id", &all).Error; err != nil {
			return broke(err)
		}
		tenants = append(tenants, all...)
	}
	slices.Sort(tenants)
	for _, id := range slices.Compact(tenants) {
		func() {
			defer s.lock(id)()
			if err := s.syncOne(args.ServiceArgs, id); err != nil {
				log.With("tenantId", id).Warn(ctx, "who a personal subscription is for is not in step; trying again: %v", err)
				return
			}
			if !whole {
				return
			}
			if err := s.ends(args.ServiceArgs, id); err != nil {
				log.With("tenantId", id).Warn(ctx, "whether a personal tenant nobody pays for goes is not seen to; trying again: %v", err)
			}
		}()
	}
	return appcatalogservice.KeepPersonalResponse{Common: features.OK()}
}
