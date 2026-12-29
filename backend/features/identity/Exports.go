package identity

import (
	"context"
	"io"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
	"gorm.io/gorm"
)

// KeepExport is how long somebody has to fetch the file they asked for.
const KeepExport = 7 * 24 * time.Hour

// MaxExports is how many files one person may ask for within a day, and
// one of them of everything.
const MaxExports = 5

// The states of an Export.
const (
	ExportWaiting = "waiting"
	ExportRunning = "running"
	ExportReady   = "ready"
	ExportFailed  = "failed"
)

// Export is one person's copy of what is in a tenant (forge 88k-11,
// features/takeout), made in the background and only ever theirs.
type Export struct {
	db.Model
	TenantID uint64 `gorm:"index;not null"`
	UserID   uint64 `gorm:"index;not null"`
	// Mine is what the person made themselves; without it, everything they
	// may read, which only an Owner asks for.
	Mine       bool
	State      string `gorm:"index;not null"`
	Step       string // what is being written, for whoever waits
	Items      int
	Size       int64
	Error      string // for the person
	Attempts   int
	LeaseUntil time.Time
	AskedAt    time.Time
	ReadyAt    *time.Time
	// Parting is what somebody made in a personal tenant they are no longer
	// in (forge 79a-4, Parting.go), made without their asking and kept
	// longer. Kept is what they held there, as JSON, by which it is read, and
	// Title the tenant's name, which may be closed by now.
	Parting bool   `gorm:"not null;default:false"`
	Kept    string `gorm:"not null;default:''"`
	Title   string `gorm:"not null;default:''"`
}

// TableName names the table after what it holds.
func (Export) TableName() string { return "exports" }

// Lasts is how long a ready file is kept.
func (e Export) Lasts() time.Duration {
	if e.Parting {
		return KeepParting
	}
	return KeepExport
}

// Until is when a ready file is dropped.
func (e Export) Until() time.Time {
	if e.ReadyAt == nil {
		return time.Time{}
	}
	return e.ReadyAt.Add(e.Lasts())
}

// ExportFile opens a ready export's file; ok is false when it is gone.
type ExportFile func(ctx context.Context, e Export) (r io.ReadCloser, ok bool, err error)

var exportFile atomic.Pointer[ExportFile]

// SetExportFile says where exports are kept (wiring/takeout.go).
func SetExportFile(f ExportFile) { exportFile.Store(&f) }

// OpenExport opens a ready export's file.
func OpenExport(ctx context.Context, e Export) (io.ReadCloser, bool, error) {
	f := exportFile.Load()
	if f == nil {
		return nil, false, nil
	}
	return (*f)(ctx, e)
}

// InTenant tells whether somebody is a member of a tenant now: not a guest,
// nor one who only helps there.
func InTenant(tx *gorm.DB, tenant, user uint64) (bool, error) {
	var n int64
	err := tx.Model(&Membership{}).Joins("JOIN users ON users.id = memberships.user_id").
		Where("memberships.tenant_id = ? AND memberships.user_id = ? AND memberships.kind = ? AND users.disabled = ?", tenant, user, KindMember, false).Count(&n).Error
	return n > 0, err
}
