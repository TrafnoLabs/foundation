package impl

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// onlyServer refuses everyone but the server itself.
func onlyServer(args features.ServiceArgs) *features.ServiceResponse {
	if args.Principal.Kind == features.PrincipalService {
		return nil
	}
	return fail(args, http.StatusForbidden, "services_only", "only the server does this")
}

// Subscribed applies one event of a subscription. The row is written only
// from the state it was read in, so two processes following at once apply
// each event once.
func (s *service) Subscribed(args appcatalogservice.SubscribedArgs) appcatalogservice.SubscribedResponse {
	if f := onlyServer(args.ServiceArgs); f != nil {
		return appcatalogservice.SubscribedResponse{Common: *f}
	}
	for try := 0; ; try++ {
		done, err := s.apply(args)
		if err == nil && done {
			break
		}
		if try == 4 {
			if err == nil {
				err = log.Errorf("the subscription keeps changing")
			}
			return appcatalogservice.SubscribedResponse{Common: *internal(args.ServiceArgs, err)}
		}
	}
	return appcatalogservice.SubscribedResponse{Common: features.OK()}
}

// apply applies the event, or tells that another process was quicker.
func (s *service) apply(args appcatalogservice.SubscribedArgs) (done bool, err error) {
	gdb := s.db.WithContext(args.Context())
	var e catalog.Entitlement
	if err := gdb.Where("seller_id = ? AND subscription = ?", args.SellerID, args.Subscription).Limit(1).Find(&e).Error; err != nil {
		return false, err
	}
	if e.ID != 0 && e.Seq >= args.Seq {
		return true, nil
	}
	was := e
	fold(&e, args)
	if e.ID == 0 {
		e.SellerID, e.Subscription = args.SellerID, args.Subscription
	}
	// a customer whose subscriptions are all one tenant's makes the next
	// one for it too
	if e.TenantID == 0 && e.Customer != "" {
		var tenants []uint64
		if err := gdb.Model(&catalog.Entitlement{}).Where("seller_id = ? AND customer = ? AND tenant_id <> 0", args.SellerID, e.Customer).Distinct().Pluck("tenant_id", &tenants).Error; err != nil {
			return false, err
		}
		if len(tenants) == 1 && was.JoinedBy == 0 { // one a person joined to none stays so
			waits, err := s.reserved(gdb, e)
			if err != nil {
				return false, err
			}
			if !waits {
				e.TenantID = tenants[0]
			}
		}
	}
	if e.ID == 0 {
		// refused when another process made it first
		if err := gdb.Create(&e).Error; err != nil {
			return false, err
		}
	} else {
		err := gdb.Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&catalog.Entitlement{}).Where("id = ? AND seq = ? AND tenant_id = ? AND next_item = ?", e.ID, was.Seq, was.TenantID, was.NextItem).
				Select("Customer", "Item", "TenantID", "Status", "PaidUntil", "Ends", "OpenedAt", "StoppedAt", "TrialOver", "Told", "Seq", "Quantity", "NextItem").Updates(&e)
			if done = res.RowsAffected > 0; res.Error != nil || !done {
				return res.Error
			}
			return leave(tx, was, e)
		})
		if err != nil || !done {
			return false, err
		}
	}
	s.changed()
	return true, nil
}

// leave keeps the application a tenant had by a subscription that is for
// another now.
func leave(tx *gorm.DB, was, e catalog.Entitlement) error {
	if was.Item == e.Item || was.Item == "" || e.Item == "" || was.TenantID == 0 || was.OpenedAt == nil || was.StoppedAt != nil {
		return nil
	}
	var rows []catalog.Sale
	if err := tx.Where("seller_id = ? AND item IN ?", e.SellerID, []string{was.Item, e.Item}).Find(&rows).Error; err != nil {
		return err
	}
	apps := map[string]string{}
	for _, r := range rows {
		apps[r.Item] = r.AppID
	}
	if left := apps[was.Item]; left != "" && left != apps[e.Item] {
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&catalog.Left{SellerID: e.SellerID, TenantID: was.TenantID, AppID: left, Subscription: e.Subscription, At: time.Now().UTC()}).Error
	}
	return nil
}

// fold sets on e what the event says.
func fold(e *catalog.Entitlement, args appcatalogservice.SubscribedArgs) {
	was, had := e.Status, *e
	e.Seq = args.Seq
	text := func(field string, to *string) {
		if raw, ok := args.Values[field]; ok {
			*to = ""
			_ = json.Unmarshal(raw, to)
		}
	}
	text("customer", &e.Customer)
	text("item", &e.Item)
	text("status", &e.Status)
	if raw, ok := args.Values["quantity"]; ok {
		e.Quantity = 1
		if n := 0; json.Unmarshal(raw, &n) == nil && n > 0 {
			e.Quantity = n
		}
	}
	if raw, ok := args.Values["cancelAtPeriodEnd"]; ok {
		e.Ends = false
		_ = json.Unmarshal(raw, &e.Ends)
	}
	until := func(field string) *time.Time {
		var t *time.Time
		if raw, ok := args.Values[field]; ok && json.Unmarshal(raw, &t) == nil && t != nil && !t.IsZero() {
			utc := t.UTC()
			return &utc
		}
		return nil
	}
	if t := until("currentPeriodEnd"); t != nil {
		e.PaidUntil = t
	}
	if t := until("trialEnd"); t != nil && e.Status == "trialing" {
		e.PaidUntil = t
	}
	if args.Deleted {
		e.Status = "canceled"
	}
	// a change that waited was made, or will not be
	if e.Item != had.Item || e.Ends || over(*e) || had.PaidUntil != nil && e.PaidUntil != nil && e.PaidUntil.After(*had.PaidUntil) {
		e.NextItem = ""
	}
	// Stripe's own time of the change, so that one read late counts from
	// when it happened
	at := args.At.UTC()
	if t := until("lastEventAt"); t != nil {
		at = *t
	}
	switch {
	case catalog.Paying(e.Status):
		if e.OpenedAt == nil {
			e.OpenedAt = &at
		}
		e.StoppedAt, e.Told, e.TrialOver = nil, "", false
	case e.OpenedAt != nil && e.StoppedAt == nil:
		e.StoppedAt, e.TrialOver = &at, was == "trialing" && e.Status == "canceled"
	}
}

// Told records that a tenant was told of a step of this stopping.
func (s *service) Told(args appcatalogservice.ToldArgs) appcatalogservice.ToldResponse {
	if f := onlyServer(args.ServiceArgs); f != nil {
		return appcatalogservice.ToldResponse{Common: *f}
	}
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		var e catalog.Entitlement
		if err := tx.Where("seller_id = ? AND subscription = ?", args.SellerID, args.Subscription).Limit(1).Find(&e).Error; err != nil {
			return err
		}
		if e.StoppedAt == nil || !e.StoppedAt.Equal(args.Stopped) {
			return nil // paid, or stopped anew, meanwhile
		}
		return tx.Model(&catalog.Entitlement{}).Where("id = ?", e.ID).Update("told", args.Step).Error
	})
	if err != nil {
		return appcatalogservice.ToldResponse{Common: *internal(args.ServiceArgs, err)}
	}
	return appcatalogservice.ToldResponse{Common: features.OK()}
}
