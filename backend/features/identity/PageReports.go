package identity

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
)

// PageReport is a visitor's word that a public page should not be there
// (forge 88k-5c, signup's /report). Who they are is not asked. It goes with
// its tenant, and a year after it was looked at.
type PageReport struct {
	db.Model
	TenantID uint64 `gorm:"index;not null"`
	Page     string `gorm:"not null"` // its path on this server
	Kind     string `gorm:"not null"`
	Why      string `gorm:"not null;default:''"`
	SeenAt   *time.Time
	SeenBy   uint64 `gorm:"not null;default:0"`
}
