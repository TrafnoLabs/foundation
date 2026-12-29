package identity

import (
	"encoding/json"
	"time"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"gorm.io/gorm"
)

// Going out of a personal tenant, and closing one (forge 79a-4,
// MultiTenant.md › Built in forge 79a-4). Whoever is no longer in one, since
// they left, were taken out or it closed, gets what they made there as a
// download, made at that moment and theirs for KeepParting. One with others
// in it closes only CloseNotice after they were told.

const (
	// KeepParting is how long somebody has to fetch what they made in a
	// personal tenant they are no longer in.
	KeepParting = 14 * 24 * time.Hour
	// CloseNotice is how long a personal tenant with others in it stays open
	// once its person closes it.
	CloseNotice = 14 * 24 * time.Hour
)

// Part asks, inside tx, for the copy of what the user made in t, a personal
// tenant they are leaving. held is what they hold there (authz.GrantsIn),
// read before tx began.
func Part(tx *gorm.DB, t Tenant, user uint64, held []authz.RoleGrant, now time.Time) error {
	kept, err := json.Marshal(held)
	if err != nil {
		return err
	}
	// What they asked for themselves and is not made yet can no longer be
	if err := tx.Where("tenant_id = ? AND user_id = ? AND parting = ? AND state IN ?", t.ID, user, false, []string{ExportWaiting, ExportRunning}).Delete(&Export{}).Error; err != nil {
		return err
	}
	return tx.Create(&Export{TenantID: t.ID, UserID: user, Mine: true, State: ExportWaiting, AskedAt: now, Parting: true, Kept: string(kept), Title: t.Name}).Error
}

// PartingWaits tells whether a copy for somebody who left the tenant is still
// being made: it must not close meanwhile.
func PartingWaits(tx *gorm.DB, tenant uint64) (bool, error) {
	var n int64
	err := tx.Model(&Export{}).Where("tenant_id = ? AND parting = ? AND state IN ?", tenant, true, []string{ExportWaiting, ExportRunning}).Count(&n).Error
	return n > 0, err
}

// PartingUntil is until when somebody can still fetch what they made in the
// tenant, zero when nobody can.
func PartingUntil(tx *gorm.DB, tenant uint64, now time.Time) (until time.Time, err error) {
	var rows []Export
	err = tx.Where("tenant_id = ? AND parting = ? AND state = ?", tenant, true, ExportReady).Find(&rows).Error
	for _, e := range rows {
		if u := e.Until(); u.After(now) && u.After(until) {
			until = u
		}
	}
	return until, err
}

// ReadAs is the grants a parting copy is read by.
func (e Export) ReadAs() authz.Kept {
	k := authz.Kept{User: e.UserID, Tenant: e.TenantID}
	_ = json.Unmarshal([]byte(e.Kept), &k.Grants) // none reads less
	return k
}
