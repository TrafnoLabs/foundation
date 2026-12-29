package impl

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/payments"
	"gorm.io/gorm"
)

const (
	// pageTime is how long Stripe's page is open: Stripe's least is 30
	// minutes.
	pageTime = 32 * time.Minute
	// giveUp is how long the plan's applications are tried to be installed
	// after paying; they can be installed by hand too.
	giveUp = time.Hour
	// paidHere is where Stripe's page leads back to.
	paidHere = "workbench:account/tenants"
)

func stripe[T any](ctx context.Context, s *service, p catalog.Purchase, operation string, args any) (T, error) {
	var out T
	call := s.deps().Till.Stripe
	if call == nil {
		return out, log.Errorf("this server cannot reach Stripe")
	}
	raw, e := call(ctx, p.SellerID, p.Connection, operation, args)
	if e != nil {
		return out, e
	}
	return out, json.Unmarshal(raw, &out)
}

// customer is who pays in the seller's Billing.
type customer struct {
	Customer string `json:"customer"`
	Shop     struct {
		Connection string `json:"connection"`
		Prices     []struct {
			Item  string `json:"item"`
			Price string `json:"price"`
			Rate  string `json:"rate"`
		} `json:"prices"`
	} `json:"shop"`
}

// PayPersonal gives the page where the caller pays.
func (s *service) PayPersonal(args appcatalogservice.PayPersonalArgs) appcatalogservice.PayPersonalResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.PayPersonalResponse {
		return appcatalogservice.PayPersonalResponse{Common: *f}
	}
	no := func(code, format string, a ...any) appcatalogservice.PayPersonalResponse {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, code, format, a...))
	}
	me, f := s.asPerson(args.ServiceArgs)
	if f != nil {
		return refuse(f)
	}
	ctx := args.Context()
	gdb := s.db.WithContext(ctx)
	if !identity.PersonalOn(ctx) {
		return no("personal_off", "Personal tenants are switched off on this server")
	}
	if err := identity.NeedsAddress(gdb, me.ID); err != nil {
		return refuse(identity.FailPersonal(args.ServiceArgs, err))
	}
	defer s.lock(me.ID)() // one press of theirs at a time
	broke := func(err error) appcatalogservice.PayPersonalResponse { return refuse(internal(args.ServiceArgs, err)) }
	if waiting, err := s.finish(ctx, me.ID, false); err != nil {
		return broke(err)
	} else if len(waiting) > 0 {
		return no("finishing", "What you paid for is being put in place. Wait a moment")
	}
	people, name := 1, identity.PersonalName(me)
	if args.TenantID == 0 {
		if err := identity.OnePersonal(gdb, me.ID, 0); err != nil {
			return refuse(identity.FailPersonal(args.ServiceArgs, err))
		}
		if free, err := identity.Sponsored(gdb, me.ID); err != nil {
			return broke(err)
		} else if free {
			return no("costs_nothing", "It costs you nothing: make it without paying")
		}
	} else {
		t, f := s.mine(args.ServiceArgs, args.TenantID)
		if f != nil {
			return refuse(f)
		}
		name, people = t.tenant.Name, t.wants(me.ID)
		e := t.own(t.id, me.ID)
		switch {
		case t.tenant.ClosesAt != nil:
			return no("closing", "%s closes on %s", name, t.tenant.ClosesAt.Format(day))
		case isPaying(e) && e.Ends:
			return no("ends", "Your subscription is paid already, and ends. Keep it instead")
		case isPaying(e):
			return no("paid_already", "You pay already")
		case e != nil && !done(*e):
			pay := s.deps().PayLink
			if pay == nil {
				return no("no_pay_link", "A link to pay cannot be made here")
			}
			link, err := pay(ctx, e.SellerID, e.Subscription, e.Customer, e.Item, false)
			if err != nil {
				log.Error(ctx, err, "a link to pay a personal subscription cannot be made")
				return refuse(fail(args.ServiceArgs, http.StatusBadGateway, "no_pay_link", "The link to pay cannot be made now. Try again in a moment"))
			}
			return appcatalogservice.PayPersonalResponse{Common: features.OK(), URL: link}
		case t.takes(me.ID) && isPaying(t.own(t.id, t.payer())):
			return no("paid_for", "%s pays for you. Say no to that first", t.name(t.payer()))
		case people == 0:
			return no("nobody_to_pay", "There is nobody here to pay for")
		}
	}
	items, _, err := s.planItems(ctx)
	if err != nil {
		return broke(err)
	}
	var item appcatalogservice.SaleItem
	for _, it := range items {
		if it.Item == args.Item {
			item = it
		}
	}
	if item.Item == "" {
		return no("not_sold", "This cannot be paid for here now")
	}
	seller, f := s.needsSeller(args.ServiceArgs)
	if f != nil {
		return refuse(f)
	}

	// a page opened before is the one to go on with, or can no longer be paid
	var before []catalog.Purchase
	if err := pending(gdb, me.ID).Where("tenant_id = ?", args.TenantID).Find(&before).Error; err != nil {
		return broke(err)
	}
	for _, p := range before {
		c, err := stripe[payments.Session](ctx, s, p, "checkout.get", map[string]any{"id": p.Session})
		if err != nil {
			return broke(err)
		}
		if c.Status == "open" && c.URL != "" && p.Item == item.Item && p.Quantity == people {
			return appcatalogservice.PayPersonalResponse{Common: features.OK(), URL: c.URL}
		}
		if c.Status == "open" {
			if _, err := stripe[payments.Session](ctx, s, p, "checkout.expire", map[string]any{"key": p.Key + "-close", "id": p.Session}); err != nil {
				return broke(err)
			}
		}
	}

	address, err := identity.PrivateAddressOf(gdb, me.ID)
	if err != nil {
		return broke(err)
	}
	id := strconv.FormatUint(me.ID, 10)
	out, _, f := s.billing(args.ServiceArgs, "fn-billing-signUpCustomer", map[string]any{"id": "personal-" + id, "name": cmp.Or(me.DisplayName, me.Username), "person": cmp.Or(me.DisplayName, me.Username),
		"email": address.Address, "items": []string{item.Item}})
	if f != nil { // why is the seller's to know, in the log
		log.Error(ctx, asError(f), "somebody could not pay for their personal tenant")
		return refuse(fail(args.ServiceArgs, http.StatusBadGateway, "cannot_pay", "This cannot be paid for now. We were told; try again later"))
	}
	var who customer
	raw, err := json.Marshal(out)
	if err == nil {
		err = json.Unmarshal(raw, &who)
	}
	price := ""
	for _, x := range who.Shop.Prices {
		if x.Item == item.Item && x.Rate == item.Rate {
			price = x.Price
		}
	}
	if err == nil && (price == "" || who.Customer == "") {
		err = log.Errorf("Stripe's price of %s is not the one shown", item.Name)
	}
	if err != nil {
		return broke(err)
	}
	server := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(seller)}
	key := "personal-" + id + "-" + strconv.FormatUint(features.NewTSID(), 10)
	until := s.now().Add(pageTime)
	if r := s.Reserve(appcatalogservice.ReserveArgs{ServiceArgs: server, Key: key, Item: item.Item, Quantity: people, TenantID: args.TenantID, Personal: true, UserID: me.ID, By: me.ID,
		Customer: who.Customer, Until: until.Add(2 * giveUp)}); r.Common.Code >= 300 {
		return refuse(&r.Common)
	}
	back := func(how string) string {
		return s.deps().Base() + "/workbench?" + url.Values{"open": {paidHere}, "paid": {how}}.Encode()
	}
	c, err := stripe[payments.Session](ctx, s, catalog.Purchase{SellerID: seller, Connection: who.Shop.Connection}, "checkout.create", payments.CheckoutArgs{Key: key, Mode: "subscription", CustomerEmail: address.Address,
		Lines: []payments.Line{{Price: price, Quantity: int64(people)}}, SuccessURL: back("yes"), CancelURL: back("no"), ClientReference: key,
		Metadata: map[string]string{"company": who.Customer, "item": item.Item}, ExpiresAt: until.Format(time.RFC3339), CardOnly: true})
	if err != nil {
		return broke(err)
	}
	if err := gdb.Model(&catalog.Purchase{}).Where("seller_id = ? AND key = ?", seller, key).Updates(map[string]any{"session": c.ID, "connection": who.Shop.Connection}).Error; err != nil {
		return broke(err)
	}
	return appcatalogservice.PayPersonalResponse{Common: features.OK(), URL: c.URL}
}

// pending are the purchases on Stripe's page that are not settled, of one
// person or, for 0, of everybody.
func pending(tx *gorm.DB, user uint64) *gorm.DB {
	q := tx.Where("session <> '' AND settled_at IS NULL")
	if user != 0 {
		q = q.Where("user_id = ?", user)
	}
	return q.Order("id")
}

// finish goes on with what was paid for, and gives the tenants, 0 for one to
// be made, in which that is not done yet. The applications, which take a
// while, are installed only in the background. A failure is tried again later.
func (s *service) finish(ctx context.Context, user uint64, install bool) (waiting []uint64, err error) {
	// somebody who closes the page meanwhile stops nothing halfway
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
	defer cancel()
	var all []catalog.Purchase
	if err := pending(s.db.WithContext(ctx), user).Find(&all).Error; err != nil {
		return nil, err
	}
	for _, p := range all {
		paid, done, err := s.settlePurchase(ctx, &p, install)
		if err != nil {
			log.With("purchase", p.Key).Warn(ctx, "what was paid for a personal tenant is not in place; trying again: %v", err)
		}
		if paid && !done {
			waiting = append(waiting, p.TenantID)
		}
	}
	return waiting, nil
}

// settlePurchase reads from Stripe what became of a page, never from the browser
// that came back, and puts what was paid for in place. Every step may be
// done again, and by two processes at once.
func (s *service) settlePurchase(ctx context.Context, p *catalog.Purchase, install bool) (paid, done bool, err error) {
	gdb := s.db.WithContext(ctx)
	settled := func() (first bool, err error) {
		r := gdb.Model(&catalog.Purchase{}).Where("id = ? AND settled_at IS NULL", p.ID).Update("settled_at", s.now())
		return r.RowsAffected > 0, r.Error
	}
	server := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(p.SellerID)}
	if p.JoinedAt == nil {
		c, err := stripe[payments.Session](ctx, s, *p, "checkout.get", map[string]any{"id": p.Session})
		if err != nil {
			return false, false, err
		}
		switch {
		case c.Status == "expired":
			_, err := settled()
			return false, true, err
		case c.Status != "complete":
			return false, false, nil
		case c.Subscription == "":
			return true, false, log.Errorf("Stripe's session %s is complete without a subscription", c.ID)
		}
		sub, err := stripe[payments.Subscription](ctx, s, *p, "subscription.get", map[string]any{"id": c.Subscription})
		if err != nil {
			return true, false, err
		}
		tenant, why, err := s.place(ctx, *p, sub.ID)
		if err != nil {
			return true, false, err
		}
		if why == "" {
			// kept longer, when a server was off
			if err := gdb.Model(&catalog.Purchase{}).Where("id = ? AND joined_at IS NULL", p.ID).Update("expires_at", s.now().Add(giveUp)).Error; err != nil {
				return true, false, err
			}
			until, _ := time.Parse(time.RFC3339, sub.CurrentPeriodEnd)
			r := s.JoinPurchase(appcatalogservice.JoinPurchaseArgs{ServiceArgs: server, Key: p.Key, Subscription: sub.ID, Item: p.Item, Quantity: p.Quantity, Status: sub.Status, PaidUntil: until, TenantID: tenant, UserID: p.UserID})
			switch {
			case r.Common.Code < 300:
			case r.Common.ErrorCode == "purchase_differs":
				why = "it was for another tenant"
			default:
				return true, false, asError(&r.Common)
			}
		}
		if why != "" {
			if err := s.giveBack(ctx, *p, sub); err != nil {
				return true, false, err
			}
			first, err := settled()
			if first {
				s.tell(ctx, []uint64{p.UserID}, "What you paid for could not be used", "You just paid for a personal tenant, and "+why+". So the subscription is canceled, and what was charged is on its way back to your card. You owe nothing.")
			}
			return true, true, err
		}
		// who pays for themselves is on nobody's bill
		if err := gdb.Model(&catalog.PersonalBill{}).Where("tenant_id = ? AND user_id = ?", tenant, p.UserID).Updates(map[string]any{"paid_by": 0, "idle": false}).Error; err != nil {
			return true, false, err
		}
		now := s.now()
		p.TenantID, p.JoinedAt = tenant, &now
	}
	as := features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: p.UserID, TenantID: p.TenantID}}
	if authz.Check(ctx, as.Principal, "app.install", tenantResource(p.TenantID)).Allowed {
		if !install {
			return true, false, nil
		}
		r := s.Install(appcatalogservice.InstallArgs{ServiceArgs: as, App: catalog.PersonalPlan, TenantID: p.TenantID})
		if r.Common.Code >= 300 && r.Common.ErrorCode != "app_installed" {
			if s.now().Before(p.JoinedAt.Add(giveUp)) {
				return true, false, asError(&r.Common)
			}
			log.With("tenantId", p.TenantID).Error(ctx, asError(&r.Common), "the applications of a personal tenant that is paid for could not be installed; its person can in Administration")
		}
	}
	_, err = settled()
	return true, true, err
}

// place is the tenant that was paid for, made when it is to be, or why the
// payment is of no use.
func (s *service) place(ctx context.Context, p catalog.Purchase, subscription string) (tenant uint64, why string, err error) {
	gdb := s.db.WithContext(ctx)
	if p.TenantID != 0 {
		plans, err := readPlans(gdb, s.now())
		if err != nil {
			return 0, "", err
		}
		t, err := s.shared(gdb, plans, p.TenantID)
		if err != nil {
			return 0, "", err
		}
		e := t.own(t.id, p.UserID)
		switch {
		case !t.open || !t.tenant.Personal():
			return 0, "it is closed", nil
		case !t.member(p.UserID):
			return 0, "you are no longer in it", nil
		case isPaying(e) && e.Subscription != subscription:
			return 0, "you were paying for it already", nil
		}
		return t.id, "", nil
	}
	var me identity.User
	if err := gdb.Where("id = ?", p.UserID).Limit(1).Find(&me).Error; err != nil {
		return 0, "", err
	}
	if me.ID == 0 || me.Disabled {
		return 0, "your account is closed", nil
	}
	had, err := identity.PersonalTenant(gdb, me.ID)
	if err != nil {
		return 0, "", err
	}
	if had.ID == 0 {
		err := gdb.Transaction(func(tx *gorm.DB) (err error) {
			had, err = identity.NewPersonal(ctx, tx, me, identity.PersonalName(me))
			return err
		})
		identity.Changed()
		if err != nil { // another process may have been quicker: the next try sees it
			return 0, "", err
		}
		log.With("tenantId", had.ID).Info(ctx, "a personal tenant was made, as it is paid for")
		return had.ID, "", nil
	}
	if had.CreatedAt.Before(p.CreatedAt.Add(-clocks)) {
		return 0, "you have one already", nil
	}
	return had.ID, "", nil
}

// giveBack ends a subscription that is of no use and returns what it cost.
func (s *service) giveBack(ctx context.Context, p catalog.Purchase, sub payments.Subscription) error {
	gdb := s.db.WithContext(ctx)
	// noted as nobody's before Billing hears of it, so that no tenant of
	// theirs gets it by itself
	e := catalog.Entitlement{SellerID: p.SellerID, Subscription: sub.ID, Customer: p.Customer, Item: p.Item, Status: sub.Status, Quantity: p.Quantity, JoinedBy: p.UserID}
	var had catalog.Entitlement
	if err := gdb.Where("seller_id = ? AND subscription = ?", p.SellerID, sub.ID).Limit(1).Find(&had).Error; err != nil {
		return err
	}
	var err error
	if had.ID == 0 {
		err = gdb.Create(&e).Error
	} else {
		err = gdb.Model(&catalog.Entitlement{}).Where("id = ?", had.ID).Updates(map[string]any{"tenant_id": 0, "user_id": 0, "joined_by": p.UserID}).Error
	}
	if err != nil {
		return err
	}
	if sub.Status != "canceled" && sub.Status != "incompleteExpired" {
		if _, err := stripe[payments.Subscription](ctx, s, p, "subscription.cancel", map[string]any{"key": p.Key + "-cancel", "id": sub.ID}); err != nil {
			return err
		}
	}
	if sub.Invoice == "" {
		return nil
	}
	by, err := stripe[struct{ Payment string }](ctx, s, p, "invoice.payment", map[string]any{"id": sub.Invoice})
	if err != nil || by.Payment == "" {
		return err
	}
	_, err = stripe[payments.Refund](ctx, s, p, "refund.create", map[string]any{"key": p.Key + "-refund", "paymentIntent": by.Payment})
	return err
}
