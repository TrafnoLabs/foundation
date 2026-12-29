package impl

import (
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"gorm.io/gorm"
)

// AddGuest adds a guest by email (forge 26j-4a). The user with that email
// is reused, else made with no password, so they never sign in; a guest
// membership gets no role. Adding a guest again does nothing; adding a
// member as a guest is refused, but for a space's or a share's, which gives
// the member back.
func (s *service) AddGuest(args tenantservice.AddGuestArgs) tenantservice.AddGuestResponse {
	if f := check(args.ServiceArgs, "tenant.addGuest", args.TenantID); f != nil {
		return tenantservice.AddGuestResponse{Common: *f}
	}
	if _, f := s.find(args.ServiceArgs, args.TenantID); f != nil {
		return tenantservice.AddGuestResponse{Common: *f}
	}
	email := strings.ToLower(strings.TrimSpace(args.Email))
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
		return tenantservice.AddGuestResponse{Common: *invalid(args.ServiceArgs, errors.New("give the guest's email address"))}
	}
	name := strings.TrimSpace(args.Name)
	if name == "" {
		name = email
	}
	var user uint64
	var member bool
	var joining uint64
	var refused *features.ServiceResponse
	err := s.db.WithContext(args.Context()).Transaction(func(tx *gorm.DB) error {
		var found []identity.User
		if err := tx.Where("LOWER(email) = ? OR username = ?", email, email).Order("id").Limit(1).Find(&found).Error; err != nil {
			return err
		}
		if len(found) == 1 {
			user = found[0].ID
			var m []identity.Membership
			if err := tx.Where("tenant_id = ? AND user_id = ?", args.TenantID, user).Limit(1).Find(&m).Error; err != nil {
				return err
			}
			if len(m) == 1 {
				if m[0].Kind != identity.KindGuest && (args.Space || args.Share) {
					member = true
					return nil
				}
				if m[0].Kind != identity.KindGuest {
					refused = args.Fail(http.StatusConflict, log.Code("already_member").With("userId", user).Public(email+" is already a member of this tenant").New("a member cannot be added as a guest"))
				}
				if !args.Space || m[0].Via != identity.ViaShare {
					return nil
				}
				// Somebody a thing is shared with joins a space: from here on
				// they are its guest, as anybody who joins one
				joining = m[0].ID
			}
		}
		via, limit := "", s.maxGuests
		if seats, err := identity.SeatsOf(tx, args.TenantID); err != nil {
			return err
		} else if seats.Limited {
			limit = identity.GuestsPerSeat * seats.Total
		}
		switch {
		case args.Space:
			via, limit = identity.ViaSpace, args.Allowance
		case args.Share:
			via = identity.ViaShare
		}
		var guests int64
		q := tx.Model(&identity.Membership{}).Where("tenant_id = ? AND kind = ?", args.TenantID, identity.KindGuest)
		if args.Space {
			q = q.Where("via = ?", identity.ViaSpace)
		} else {
			q = q.Where("via <> ?", identity.ViaSpace)
		}
		if err := q.Count(&guests).Error; err != nil {
			return err
		}
		if args.Space && limit > 0 && int(guests) >= limit {
			refused = args.Fail(http.StatusConflict, log.Code("space_full").With("tenantId", args.TenantID).
				Public("This space is full").New("the space guests allowance is reached"))
			return nil
		}
		if !args.Space && int(guests) >= limit {
			refused = args.Fail(http.StatusConflict, log.Code("too_many_guests").With("tenantId", args.TenantID).
				Public(fmt.Sprintf("This tenant has its %d guests: remove one first", limit)).New("the guest cap is reached"))
			return nil
		}
		if joining != 0 {
			return tx.Model(&identity.Membership{}).Where("id = ?", joining).UpdateColumn("via", via).Error
		}
		if user == 0 {
			u := identity.User{Username: email, DisplayName: name, Email: email, PasswordHash: identity.NoPasswordGuest}
			if err := tx.Create(&u).Error; err != nil {
				return err
			}
			user = u.ID
		}
		if err := tx.Create(&identity.Membership{TenantID: args.TenantID, UserID: user, Kind: identity.KindGuest, Via: via}).Error; err != nil {
			return err
		}
		return tx.Model(&identity.User{}).Where("id = ?", user).UpdateColumn("policy_version", gorm.Expr("policy_version + 1")).Error
	})
	if err != nil {
		return tenantservice.AddGuestResponse{Common: *identity.FailPersonal(args.ServiceArgs, err)}
	}
	if refused != nil {
		return tenantservice.AddGuestResponse{Common: *refused}
	}
	if member {
		return tenantservice.AddGuestResponse{Common: features.OK(), UserID: user, Member: true}
	}
	identity.Changed()
	log.With("tenantId", args.TenantID, "userId", user).Info(args.Context(), "added a guest")
	return tenantservice.AddGuestResponse{Common: features.OK(), UserID: user}
}
