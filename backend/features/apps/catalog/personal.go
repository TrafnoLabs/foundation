package catalog

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
)

// PersonalBill is what one person of a personal tenant said of who pays for
// them there (forge 79b-3, documentation/MultiTenant.md › Built in forge
// 79b-3). Who is paid for is worked out from it, their subscriptions
// (Entitlement.UserID) and whom a business pays for, and is kept nowhere.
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
}

// TableName names the table after the feature.
func (PersonalBill) TableName() string { return "app_personal_bills" }
