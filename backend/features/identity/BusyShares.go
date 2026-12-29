package identity

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
)

// BusyShare is one person showing one business when they are busy (forge
// 79c-2, features/busytimes): the times of the calendars they chose in a
// personal tenant, and nothing else, kept as a calendar of theirs there. Its
// tenant is the business, which is not told where the times come from. Only
// the person reads it.
type BusyShare struct {
	db.Model
	TenantID uint64 `gorm:"uniqueIndex:idx_busy_share;not null"`
	UserID   uint64 `gorm:"uniqueIndex:idx_busy_share;not null"`
	FromID   uint64 `gorm:"uniqueIndex:idx_busy_share;index;not null"` // the personal tenant
	// Calendars are the ones chosen, as a JSON list of ids; an empty list is
	// off, which the row outlives until what was shown is taken back.
	Calendars string `gorm:"not null;default:'[]'"`
	// Shown is the calendar in the business that holds the times, "" when
	// there is none.
	Shown string `gorm:"not null;default:''"`
	// Changed counts what may change the times, and Seen is how far it had
	// come when they were last brought in step.
	Changed    int64 `gorm:"not null;default:1"`
	Seen       int64 `gorm:"not null;default:0"`
	LeaseUntil *time.Time
	DoneAt     *time.Time
}
