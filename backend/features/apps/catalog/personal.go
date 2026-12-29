package catalog

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
)

// PersonalBill is what one person of a personal tenant said of who pays for
// them there (forge 79b-3, documentation/MultiTenant.md › Built in forge
// 79b-3), and since when nobody does (forge 79b-4). Who is paid for now is
// worked out from it, their subscriptions (Entitlement.UserID) and whom a
// business pays for, and is kept nowhere.
type PersonalBill struct {
	db.Model
	TenantID uint64 `gorm:"uniqueIndex:app_personal_bill;not null"`
	UserID   uint64 `gorm:"uniqueIndex:app_personal_bill;not null"`
	// PaysAll is the tenant while this person offers to pay for everybody in
	// it who says yes, else nil: one person at a time does.
	PaysAll   *uint64 `gorm:"uniqueIndex"`
	OfferedAt *time.Time
	// PaidBy is whose offer they said yes to, and SaidNo whose they did not
	// want.
	PaidBy uint64 `gorm:"not null;default:0"`
	SaidNo uint64 `gorm:"not null;default:0"`
	// Idle is that their subscription was set to end because nobody needed
	// it, not by them: it goes on when somebody does again.
	Idle bool `gorm:"not null;default:false"`

	// Paid is who paid for them last (Paid…), "" for nobody yet.
	Paid string `gorm:"not null;default:''"`
	// LapsedAt is when nobody did any more, nil while somebody does, and
	// FreeUntil how long everything goes on as before for them. After it they
	// read and export only. Told is the last step of that they were mailed.
	LapsedAt  *time.Time
	FreeUntil *time.Time
	Told      string `gorm:"not null;default:''"` // Tell…
}

// Who paid for a person in a personal tenant.
const (
	PaidBusiness = "business" // or they themselves, elsewhere
	PaidSelf     = "self"
	PaidOther    = "other" // somebody else in it
)

const (
	// FreeAfterBusiness is how long everything goes on for a person whom a
	// business paid for, or nobody yet (Tony, 2026-12-24: 60 free days). After
	// a Personal subscription it is Grace, as after any other.
	FreeAfterBusiness = 60 * 24 * time.Hour
	// KeepUnpaid is how long a personal tenant is kept once nobody in it can
	// change anything any more, before it is deleted.
	KeepUnpaid = 365 * 24 * time.Hour
)

// Step is what the person is to be mailed at now, or "".
func (b PersonalBill) Step(now time.Time) string {
	if b.LapsedAt == nil || b.FreeUntil == nil {
		return ""
	}
	soon := min(7*24*time.Hour, b.FreeUntil.Sub(*b.LapsedAt)/4)
	switch {
	case !now.Before(*b.FreeUntil):
		return TellEnded
	case !now.Before(b.FreeUntil.Add(-soon)):
		return TellSoon
	}
	return TellGrace
}

// PersonalEnd is a personal tenant that is deleted on a day, since nobody in
// it has been paid for in a long time (forge 79b-4). There is none while
// anybody is.
type PersonalEnd struct {
	db.Model
	TenantID uint64 `gorm:"uniqueIndex;not null"`
	EndsOn   time.Time
	Warned   int `gorm:"not null;default:0"` // how many times its people were told
}

// TableName names the table after the feature.
func (PersonalEnd) TableName() string { return "app_personal_ends" }

// TableName names the table after the feature.
func (PersonalBill) TableName() string { return "app_personal_bills" }
