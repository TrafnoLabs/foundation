package impl

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"gorm.io/gorm"
)

// clocks is how far apart the clocks of two of the deployment's machines
// may be.
const clocks = time.Minute

// purchase is what a key was reserved for, with no id when it was not.
func purchase(tx *gorm.DB, seller uint64, key string) (p catalog.Purchase, err error) {
	return p, tx.Where("seller_id = ? AND key = ?", seller, key).Limit(1).Find(&p).Error
}

// Reserve keeps what somebody is about to pay for.
func (s *service) Reserve(args appcatalogservice.ReserveArgs) appcatalogservice.ReserveResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.ReserveResponse {
		return appcatalogservice.ReserveResponse{Common: *f}
	}
	if f := onlyServer(args.ServiceArgs); f != nil {
		return refuse(f)
	}
	seller, f := s.needsSeller(args.ServiceArgs)
	if f != nil {
		return refuse(f)
	}
	now := s.now()
	if args.Key == "" || args.Item == "" || args.Quantity < 0 || !args.Until.After(now) {
		return refuse(fail(args.ServiceArgs, http.StatusBadRequest, "bad_purchase", "a purchase needs a key, an item and a time until which it is kept"))
	}
	if args.TenantID != 0 {
		if f := s.tenant(args.ServiceArgs, args.TenantID); f != nil {
			return refuse(f)
		}
	}
	db := s.db.WithContext(args.Context())
	want := catalog.Purchase{SellerID: seller, Key: args.Key, Item: args.Item, Quantity: max(args.Quantity, 1), TenantID: args.TenantID, Personal: args.Personal,
		UserID: args.UserID, By: args.By, Customer: args.Customer, ExpiresAt: args.Until.UTC()}
	want.CreatedAt = now
	made := db.Create(&want).Error
	if made == nil {
		return appcatalogservice.ReserveResponse{Common: features.OK()}
	}
	had, err := purchase(db, seller, args.Key)
	if err != nil || had.ID == 0 { // it was not the key that stood in the way
		return refuse(internal(args.ServiceArgs, errors.Join(made, err)))
	}
	if had.Item != want.Item || had.Quantity != want.Quantity || had.Personal != want.Personal || had.Customer != want.Customer ||
		had.JoinedAt == nil && (had.TenantID != want.TenantID || had.UserID != want.UserID) {
		return refuse(fail(args.ServiceArgs, http.StatusConflict, "purchase_differs", "this purchase was begun for something else"))
	}
	if err := db.Model(&catalog.Purchase{}).Where("id = ? AND joined_at IS NULL AND expires_at < ?", had.ID, want.ExpiresAt).Update("expires_at", want.ExpiresAt).Error; err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	return appcatalogservice.ReserveResponse{Common: features.OK()}
}

// reserved tells whether a subscription may be one that somebody is paying
// for now, which is joined when they have and not by whose it is.
func (s *service) reserved(tx *gorm.DB, e catalog.Entitlement) (bool, error) {
	at := s.now()
	if e.ID != 0 && e.CreatedAt.Before(at) { // it stays so, however long the join took
		at = e.CreatedAt
	}
	var n int64
	err := tx.Model(&catalog.Purchase{}).Where("seller_id = ? AND customer = ? AND item = ? AND joined_at IS NULL AND expires_at > ?", e.SellerID, e.Customer, e.Item, at).Count(&n).Error
	return n > 0, err
}

// refused is a join that was not made, with why.
type refused struct{ code, why string }

func (r refused) Error() string { return r.why }

// JoinPurchase joins the subscription somebody paid for.
func (s *service) JoinPurchase(args appcatalogservice.JoinPurchaseArgs) appcatalogservice.JoinPurchaseResponse {
	refuse := func(f *features.ServiceResponse) appcatalogservice.JoinPurchaseResponse {
		return appcatalogservice.JoinPurchaseResponse{Common: *f}
	}
	if f := onlyServer(args.ServiceArgs); f != nil {
		return refuse(f)
	}
	seller, f := s.needsSeller(args.ServiceArgs)
	if f != nil {
		return refuse(f)
	}
	if f := s.tenant(args.ServiceArgs, args.TenantID); f != nil {
		return refuse(f)
	}
	if args.Key == "" || args.Subscription == "" {
		return refuse(fail(args.ServiceArgs, http.StatusBadRequest, "bad_purchase", "say which purchase and which subscription"))
	}
	var made time.Time
	if read := s.deps().TenantMade; read != nil {
		var err error
		if made, err = read(args.Context(), args.TenantID); err != nil {
			return refuse(internal(args.ServiceArgs, err))
		}
	}
	var err error
	for range 5 { // Billing's event may make the subscription's row meanwhile
		err = s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error { return s.joinPurchase(tx, seller, made, args) })
		if no := (refused{}); err == nil || errors.As(err, &no) {
			break
		}
	}
	if no := (refused{}); errors.As(err, &no) {
		if no.code == "purchase_not_found" {
			return refuse(fail(args.ServiceArgs, http.StatusNotFound, no.code, "%s", no.why))
		}
		return refuse(fail(args.ServiceArgs, http.StatusConflict, no.code, "%s", no.why))
	}
	if err != nil {
		return refuse(internal(args.ServiceArgs, err))
	}
	s.audit(args.ServiceArgs, "subscription", args.TenantID, "sales", args.Subscription+" for tenant "+strconv.FormatUint(args.TenantID, 10)+", as it was bought for ("+args.Key+")")
	s.changed()
	return appcatalogservice.JoinPurchaseResponse{Common: features.OK()}
}

func (s *service) joinPurchase(tx *gorm.DB, seller uint64, made time.Time, args appcatalogservice.JoinPurchaseArgs) error {
	p, err := purchase(tx, seller, args.Key)
	if err != nil {
		return err
	}
	now := s.now()
	switch {
	case p.ID == 0:
		return refused{"purchase_not_found", "nothing was reserved with this key"}
	case p.JoinedAt != nil && (p.Subscription != args.Subscription || p.TenantID != args.TenantID):
		return refused{"purchase_used", "this purchase has joined a subscription already"}
	case p.JoinedAt != nil:
		return nil
	case !now.Before(p.ExpiresAt):
		return refused{"purchase_late", "it was paid too late for what was reserved"}
	case p.Item != args.Item || p.Quantity != max(args.Quantity, 1):
		return refused{"purchase_differs", "the subscription is for something else than what was reserved"}
	case p.TenantID != 0 && p.TenantID != args.TenantID, p.TenantID == 0 && made.Before(p.CreatedAt.Add(-clocks)):
		return refused{"purchase_differs", "it was reserved for another tenant"}
	case p.UserID != 0 && args.UserID != 0 && p.UserID != args.UserID:
		return refused{"purchase_differs", "it was reserved for another person"}
	}
	user := p.UserID
	if user == 0 {
		user = args.UserID
	}
	if p.Personal && user == 0 {
		return refused{"purchase_differs", "it is for one person, and nobody is named"}
	}
	if !p.Personal {
		user = 0
	}
	// one of two joins at once finds it joined
	r := tx.Model(&catalog.Purchase{}).Where("id = ? AND joined_at IS NULL", p.ID).
		Updates(map[string]any{"joined_at": now, "subscription": args.Subscription, "tenant_id": args.TenantID, "user_id": user})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return errors.New("the purchase was joined just now")
	}
	var e catalog.Entitlement
	if err := tx.Where("seller_id = ? AND subscription = ?", seller, args.Subscription).Limit(1).Find(&e).Error; err != nil {
		return err
	}
	switch {
	case e.ID == 0:
		// Billing has not heard of it yet: what Stripe said stands until its
		// first event, which comes after it
		e = catalog.Entitlement{SellerID: seller, Subscription: args.Subscription, Customer: p.Customer, Item: p.Item, TenantID: args.TenantID, Status: args.Status,
			Quantity: p.Quantity, PurchaseID: p.ID, UserID: user}
		if catalog.Paying(args.Status) {
			e.OpenedAt = &now
		}
		if !args.PaidUntil.IsZero() {
			until := args.PaidUntil.UTC()
			e.PaidUntil = &until
		}
		return tx.Create(&e).Error
	case e.PurchaseID != 0 || e.TenantID != 0 && e.TenantID != args.TenantID:
		return refused{"subscription_joined", "the subscription is joined to a tenant already"}
	}
	r = tx.Model(&catalog.Entitlement{}).Where("id = ? AND tenant_id = ? AND purchase_id = 0", e.ID, e.TenantID).
		Updates(map[string]any{"tenant_id": args.TenantID, "purchase_id": p.ID, "user_id": user, "told": ""})
	if r.Error == nil && r.RowsAffected == 0 {
		return errors.New("the subscription was joined just now")
	}
	return r.Error
}
