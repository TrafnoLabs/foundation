package identity

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// KeepDeleted is how long a deleted tenant can be brought back before its
// data is removed for good (Tony, 2026-12-28: 60 days).
const KeepDeleted = 60 * 24 * time.Hour

// The states of a Removal.
const (
	// RemovalClosed: deleted, and everything still there. It can be undone.
	RemovalClosed = "closed"
	// RemovalUndone: brought back.
	RemovalUndone = "undone"
	// RemovalRunning: its data is being removed; there is no way back.
	RemovalRunning = "running"
	// RemovalDone: nothing of it is left but this row.
	RemovalDone = "done"
)

// RemovalTenant is the Removal kind of a tenant.
const RemovalTenant = "tenant"

// Removal is a deleted tenant on its way out (forge 88k-10,
// MultiTenant.md › Deleting a tenant). The row stays when nothing else is
// left: the day it was asked for and the day it was done, without a name.
type Removal struct {
	db.Model
	Kind    string `gorm:"uniqueIndex:removal;not null"`
	Subject uint64 `gorm:"uniqueIndex:removal;not null"` // the tenant's id
	Name    string `gorm:"not null;default:''"`          // cleared once it is done
	// Personal: it was a person's own, and its logs stay closed to staff when
	// the snapshot is gone (OwnTenants)
	Personal bool   `gorm:"not null;default:false"`
	State    string `gorm:"index;not null"`
	// Snapshot is what deleting took out of the application database, for
	// bringing it back (Snapshot); empty for what was deleted before there
	// was one, and cleared when removing begins.
	Snapshot string `gorm:"not null;default:''"`
	AskedBy  uint64
	AskedAt  time.Time
	// RemoveAt is when removing may begin by itself, if it is switched on
	// (RemovalSettings). OrderedBy is who said to do it at once.
	RemoveAt  time.Time
	OrderedBy uint64
	// StateAt is when State became what it is. Every process has heard of it
	// a little later, which removing waits for.
	StateAt time.Time
	// Quiet says that what still ran for it outside was stopped.
	Quiet bool `gorm:"not null;default:false"`
	// Clean counts the looks in a row that found nothing left.
	Clean      int `gorm:"not null;default:0"`
	Step       string
	Attempts   int
	Error      string
	NextAt     time.Time
	LeaseUntil time.Time
	DoneAt     *time.Time
	UndoneAt   *time.Time
}

// TableName names the table after what it holds.
func (Removal) TableName() string { return "removals" }

// Snapshot is what of a tenant is in the application database and goes
// when it is deleted.
type Snapshot struct {
	Tenant      Tenant
	Members     []Membership
	Grants      []authz.RoleGrant
	Groups      []authz.TenantGroup
	GroupRoles  []authz.GroupRole
	GroupPeople []authz.GroupMember
	GroupAccess []authz.GroupAccess
}

// Owners are the people who owned it.
func (s Snapshot) Owners() []uint64 {
	if s.Tenant.Personal() {
		return []uint64{s.Tenant.PersonalOf}
	}
	var out []uint64
	on := authz.Resource("tenant", s.Tenant.ID)
	for _, g := range s.Grants {
		if g.RoleID == authz.RoleOwner && g.Resource == on && g.AgentID == 0 && g.GroupID == 0 {
			out = append(out, g.UserID)
		}
	}
	return out
}

// TakeSnapshot reads a tenant's Snapshot inside tx.
func TakeSnapshot(tx *gorm.DB, t Tenant) (Snapshot, error) {
	s := Snapshot{Tenant: t}
	if err := tx.Where("tenant_id = ? AND kind <> ?", t.ID, KindHelper).Order("id").Find(&s.Members).Error; err != nil {
		return s, err
	}
	on := authz.Resource("tenant", t.ID)
	if err := tx.Where("(resource = ? OR resource LIKE ?) AND helping = ?", on, on+"/%", false).Order("id").Find(&s.Grants).Error; err != nil {
		return s, err
	}
	if err := tx.Where("tenant_id = ?", t.ID).Order("id").Find(&s.Groups).Error; err != nil {
		return s, err
	}
	var ids []uint64
	for _, g := range s.Groups {
		ids = append(ids, g.ID)
	}
	for _, rows := range []any{&s.GroupRoles, &s.GroupPeople, &s.GroupAccess} {
		if len(ids) == 0 {
			break
		}
		if err := tx.Where("group_id IN ?", ids).Order("id").Find(rows).Error; err != nil {
			return s, err
		}
	}
	return s, nil
}

// PutBack writes a Snapshot's rows again inside tx, but for those of people
// who are no longer there.
func (s Snapshot) PutBack(tx *gorm.DB) error {
	var there []uint64
	if err := tx.Model(&User{}).Where("disabled = ?", false).Pluck("id", &there).Error; err != nil {
		return err
	}
	here := map[uint64]bool{0: true, features.LocalUserID: true}
	for _, id := range there {
		here[id] = true
	}
	t := s.Tenant
	if err := tx.Create(&t).Error; err != nil {
		return err
	}
	for _, m := range s.Members {
		if here[m.UserID] {
			if err := again(Agreed(tx)).Create(&m).Error; err != nil {
				return err
			}
		}
	}
	for _, g := range s.Grants {
		if here[g.UserID] {
			if err := again(tx).Create(&g).Error; err != nil {
				return err
			}
		}
	}
	for _, g := range s.Groups {
		if err := again(tx).Create(&g).Error; err != nil {
			return err
		}
	}
	for _, g := range s.GroupRoles {
		if err := again(tx).Create(&g).Error; err != nil {
			return err
		}
	}
	for _, g := range s.GroupPeople {
		if here[g.UserID] {
			if err := again(tx).Create(&g).Error; err != nil {
				return err
			}
		}
	}
	for _, g := range s.GroupAccess {
		if err := again(tx).Create(&g).Error; err != nil {
			return err
		}
	}
	return nil
}

func again(tx *gorm.DB) *gorm.DB { return tx.Clauses(clause.OnConflict{DoNothing: true}) }

// ReadSnapshot is the row's Snapshot; ok is false when it has none.
func (r Removal) ReadSnapshot() (s Snapshot, ok bool) {
	if r.Snapshot == "" {
		return s, false
	}
	return s, json.Unmarshal([]byte(r.Snapshot), &s) == nil
}

// HearRemovals tells this process which tenants were deleted
// (features/tenancy). Every process does it now and then, and whoever
// changes one at once.
func HearRemovals(ctx context.Context, gdb *gorm.DB) error {
	var rows []Removal
	if err := gdb.WithContext(ctx).Select("subject", "state", "undone_at").Where("kind = ?", RemovalTenant).Find(&rows).Error; err != nil {
		return err
	}
	// One that is there is open, whatever a row says: a database may have
	// been restored without the other
	var there []uint64
	if len(rows) > 0 {
		if err := gdb.WithContext(ctx).Model(&Tenant{}).Where("id IN (SELECT subject FROM removals WHERE kind = ?)", RemovalTenant).Pluck("id", &there).Error; err != nil {
			return err
		}
	}
	all := make([]tenancy.State, 0, len(rows))
	for _, r := range rows {
		if r.State != RemovalUndone && slices.Contains(there, r.Subject) {
			continue
		}
		s := tenancy.State{Tenant: r.Subject, Closed: r.State != RemovalUndone, Gone: r.State == RemovalRunning || r.State == RemovalDone}
		if r.State == RemovalUndone && r.UndoneAt != nil {
			s.OpenSince = *r.UndoneAt
		}
		all = append(all, s)
	}
	tenancy.Set(all)
	return nil
}
