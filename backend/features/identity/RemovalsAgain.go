package identity

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PutRemoval writes a Removal in place of an earlier one of the same tenant
// or person: deleted again after it was brought back, it begins anew.
func PutRemoval(tx *gorm.DB, row Removal) error {
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "kind"}, {Name: "subject"}}, UpdateAll: true}).Create(&row).Error
}

// Shown is the name u goes by.
func (u User) Shown() string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Username
}

// LeaveTenant removes the user from the tenant inside tx, with their grants
// there, ending their sessions there and raising their policy version. by is
// who does it.
func LeaveTenant(ctx context.Context, tx *gorm.DB, tenant, user, by uint64) error {
	if err := tx.Where("tenant_id = ? AND user_id = ?", tenant, user).Delete(&Membership{}).Error; err != nil {
		return err
	}
	if err := tx.Model(&Help{}).Where("tenant_id = ? AND user_id = ? AND ended_at IS NULL", tenant, user).
		Updates(map[string]any{"ended_at": time.Now().UTC(), "ended_by": by}).Error; err != nil {
		return err
	}
	if err := RevokeUnder(ctx, tx, user, authz.Resource("tenant", tenant), by); err != nil {
		return err
	}
	if err := (Sessions{}).RevokeUser(tx, user, tenant); err != nil {
		return err
	}
	return tx.Model(&User{}).Where("id = ?", user).UpdateColumn("policy_version", gorm.Expr("policy_version + 1")).Error
}

// CloseTenant takes a tenant out of the application database inside tx, for
// everybody in it, and keeps what goes in its Removal (Snapshot.PutBack). row
// says who asked, and when; the caller has checked that they may.
func CloseTenant(ctx context.Context, tx *gorm.DB, t Tenant, row Removal) error {
	snap, err := TakeSnapshot(tx, t)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	var members []uint64
	if err := tx.Model(&Membership{}).Where("tenant_id = ?", t.ID).Pluck("user_id", &members).Error; err != nil {
		return err
	}
	for _, u := range members {
		if err := LeaveTenant(ctx, tx, t.ID, u, row.AskedBy); err != nil {
			return err
		}
	}
	if err := RevokeUnder(ctx, tx, 0, authz.Resource("tenant", t.ID), row.AskedBy); err != nil {
		return err
	}
	row.Kind, row.Subject, row.Name, row.Personal, row.State, row.Snapshot = RemovalTenant, t.ID, t.Name, t.Personal(), RemovalClosed, string(raw)
	if err := PutRemoval(tx, row); err != nil {
		return err
	}
	if err := tx.Where("tenant_id = ?", t.ID).Delete(&PersonalAsk{}).Error; err != nil {
		return err
	}
	return tx.Delete(&Tenant{}, t.ID).Error
}

// ClosePerson closes u's account inside tx: nobody signs in to it, and
// nothing runs as it. row says who asked, when it goes, the hash of the link
// that undoes it and its PersonSnapshot.
func ClosePerson(tx *gorm.DB, u User, row Removal) error {
	row.Kind, row.Subject, row.Name, row.State, row.Quiet = RemovalPerson, u.ID, u.Shown(), RemovalClosed, true
	if err := PutRemoval(tx, row); err != nil {
		return err
	}
	if err := tx.Model(&User{}).Where("id = ?", u.ID).Updates(map[string]any{"disabled": true, "policy_version": gorm.Expr("policy_version + 1")}).Error; err != nil {
		return err
	}
	return (Sessions{}).SignOutEverywhere(tx, u.ID)
}

// RemoveAgain begins again with the people whose account was removed while a
// tenant was closed, once it is brought back: what was theirs in it is still
// there.
func RemoveAgain(tx *gorm.DB, s Snapshot, now time.Time) error {
	was := map[uint64]bool{}
	for _, m := range s.Members {
		was[m.UserID] = true
	}
	for _, g := range s.Grants {
		was[g.UserID] = true
	}
	for _, g := range s.GroupPeople {
		was[g.UserID] = true
	}
	var rows []Removal
	if err := tx.Where("kind = ? AND state IN ?", RemovalPerson, []string{RemovalRunning, RemovalDone}).Find(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		p := r.ReadPerson()
		if !slices.Contains(p.Tenants, s.Tenant.ID) {
			if !was[r.Subject] {
				continue
			}
			p.Tenants = append(p.Tenants, s.Tenant.ID)
		}
		if err := tx.Model(&Removal{}).Where("id = ?", r.ID).Updates(map[string]any{"state": RemovalRunning, "state_at": now, "next_at": now,
			"clean": 0, "attempts": 0, "error": "", "done_at": nil, "snapshot": p.Text()}).Error; err != nil {
			return err
		}
	}
	return nil
}

// MayHold are the tenants that may hold something of a person's: those
// they are in, those they held or asked for anything in, and those they
// left.
func MayHold(tx *gorm.DB, user uint64) ([]uint64, error) {
	seen := map[uint64]bool{}
	for _, model := range []any{&Membership{}, &RefreshToken{}, &Export{}, &authz.AccessAudit{}} {
		var ids []uint64
		if err := tx.Model(model).Where("user_id = ?", user).Distinct().Pluck("tenant_id", &ids).Error; err != nil {
			return nil, err
		}
		for _, id := range ids {
			seen[id] = true
		}
	}
	var on []string
	for _, model := range []any{&authz.RoleGrant{}, &authz.AccessAudit{}} {
		var some []string
		if err := tx.Model(model).Where("user_id = ? AND resource LIKE ?", user, "tenant:%").Distinct().Pluck("resource", &some).Error; err != nil {
			return nil, err
		}
		on = append(on, some...)
	}
	for _, res := range on {
		id, _, _ := strings.Cut(strings.TrimPrefix(res, "tenant:"), "/")
		if n, err := strconv.ParseUint(id, 10, 64); err == nil {
			seen[n] = true
		}
	}
	var out []uint64
	for id := range seen {
		if id != 0 && !tenancy.Gone(id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out, nil
}
