package removal

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"gorm.io/gorm"
)

// SinceTable is where a restore leaves what was deleted after its backup was
// taken (forge 88k-9c, documentation/MultiTenant.md › After a restore): a line
// for each row of removals the server or its newest backup had, as JSON
// (since). The deploy's script makes it, so it need not exist.
const SinceTable = "removals_since"

// since is a row of removals as PostgreSQL's to_jsonb writes it, without
// names: a tenant's snapshot is left out, a person's holds ids alone.
type since struct {
	Kind      string     `json:"kind"`
	Subject   uint64     `json:"subject"`
	State     string     `json:"state"`
	Snapshot  string     `json:"snapshot"`
	Hash      string     `json:"hash"`
	AskedBy   uint64     `json:"asked_by"`
	OrderedBy uint64     `json:"ordered_by"`
	AskedAt   time.Time  `json:"asked_at"`
	RemoveAt  time.Time  `json:"remove_at"`
	StateAt   time.Time  `json:"state_at"`
	UndoneAt  *time.Time `json:"undone_at"`
}

// ApplySince deletes again whatever had been deleted when a backup from
// before was put back, and brings back whatever had been brought back. serve
// calls it before anybody is let in and before anything runs; the data itself
// is removed as any other, once the restored server's work is released. It
// is the database's alone, so it may run in every process at once. A line it
// cannot apply stays for the next start and is in the error.
func ApplySince(ctx context.Context, gdb *gorm.DB) (n int, err error) {
	if !gdb.Migrator().HasTable(SinceTable) {
		return 0, nil
	}
	var failed []error
	err = gdb.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Another process that is at it is waited for, and leaves nothing
		if err := tx.Exec("UPDATE " + SinceTable + " SET line = line").Error; err != nil {
			return err
		}
		var lines []string
		if err := tx.Table(SinceTable).Pluck("line", &lines).Error; err != nil {
			return err
		}
		type key struct {
			kind    string
			subject uint64
		}
		last, of := map[key]since{}, map[key][]string{}
		for _, line := range lines {
			var s since
			if err := json.Unmarshal([]byte(line), &s); err != nil || s.Subject == 0 {
				failed = append(failed, log.Code("bad_removal").Errorf("a deletion after the backup cannot be read: %v", err))
				continue
			}
			k := key{s.Kind, s.Subject}
			of[k] = append(of[k], line)
			if was, ok := last[k]; !ok || s.StateAt.After(was.StateAt) {
				last[k] = s
			}
		}
		all := make([]since, 0, len(last))
		for _, s := range last {
			all = append(all, s)
		}
		slices.SortFunc(all, func(a, b since) int {
			if a.Kind != b.Kind && a.Kind == identity.RemovalTenant { // a person's may go with them
				return -1
			}
			if a.Kind != b.Kind {
				return 1
			}
			return a.StateAt.Compare(b.StateAt)
		})
		for _, s := range all {
			did := false
			if err := tx.Transaction(func(tx *gorm.DB) (err error) { did, err = s.apply(ctx, tx); return err }); err != nil {
				failed = append(failed, log.Code("removal_not_applied").With(s.Kind+"Id", s.Subject).Wrapf(err, "%s %d was deleted or brought back after the backup, which could not be done again", s.Kind, s.Subject))
				continue
			}
			if did {
				n++
			}
			if err := tx.Exec("DELETE FROM "+SinceTable+" WHERE line IN ?", of[key{s.Kind, s.Subject}]).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, errors.Join(failed...)
}

// apply brings one tenant or person to where they were.
func (s since) apply(ctx context.Context, tx *gorm.DB) (bool, error) {
	var cur identity.Removal
	if err := tx.Where("kind = ? AND subject = ?", s.Kind, s.Subject).Limit(1).Find(&cur).Error; err != nil {
		return false, err
	}
	if cur.ID != 0 && !s.StateAt.After(cur.StateAt) || cur.State == identity.RemovalRunning || cur.State == identity.RemovalDone {
		return false, nil // the backup knows as much, or goes on by itself
	}
	row := identity.Removal{AskedBy: s.AskedBy, AskedAt: s.AskedAt, StateAt: s.StateAt, RemoveAt: s.RemoveAt, OrderedBy: s.OrderedBy}
	over := s.State == identity.RemovalRunning || s.State == identity.RemovalDone
	switch {
	case s.State == identity.RemovalUndone:
		return s.bringBack(tx, cur)
	case s.State != identity.RemovalClosed && !over: // only asked
		return false, nil
	case s.Kind == identity.RemovalTenant:
		return s.closeTenant(ctx, tx, cur, row, over)
	case s.Kind == identity.RemovalPerson:
		return s.closePerson(tx, row, over)
	}
	return false, nil
}

func (s since) bringBack(tx *gorm.DB, cur identity.Removal) (bool, error) {
	if cur.State != identity.RemovalClosed {
		return false, nil
	}
	if s.Kind == identity.RemovalTenant {
		snap, ok := cur.ReadSnapshot()
		if !ok {
			return false, nil
		}
		if err := snap.PutBack(tx); err != nil {
			return false, err
		}
		if err := identity.RemoveAgain(tx, snap, s.StateAt); err != nil {
			return false, err
		}
	} else if err := tx.Model(&identity.User{}).Where("id = ?", s.Subject).
		Updates(map[string]any{"disabled": cur.ReadPerson().WasDisabled, "policy_version": gorm.Expr("policy_version + 1")}).Error; err != nil {
		return false, err
	}
	at := s.StateAt
	if s.UndoneAt != nil {
		at = *s.UndoneAt
	}
	return true, tx.Model(&identity.Removal{}).Where("id = ?", cur.ID).
		Updates(map[string]any{"state": identity.RemovalUndone, "state_at": s.StateAt, "undone_at": at, "snapshot": "", "name": "", "hash": "", "ordered_by": 0, "quiet": false, "error": ""}).Error
}

func (s since) closeTenant(ctx context.Context, tx *gorm.DB, cur, row identity.Removal, over bool) (bool, error) {
	var t identity.Tenant
	if err := tx.Limit(1).Find(&t, s.Subject).Error; err != nil {
		return false, err
	}
	switch {
	case s.Subject <= features.RootTenantID || t.ID == 0 && cur.State != identity.RemovalClosed:
		return false, nil // made after the backup: nothing of it came back
	case t.ID != 0:
		if err := identity.CloseTenant(ctx, tx, t, row); err != nil {
			return false, err
		}
	}
	set := map[string]any{"state_at": s.StateAt, "remove_at": s.RemoveAt, "ordered_by": s.OrderedBy}
	if over {
		// Nobody can bring it back any more, and it goes at the first look:
		// what still ran for it outside is stopped before
		set["snapshot"] = ""
		if s.OrderedBy == 0 {
			set["ordered_by"] = max(s.AskedBy, features.LocalUserID)
		}
	}
	return true, tx.Model(&identity.Removal{}).Where("kind = ? AND subject = ?", s.Kind, s.Subject).Updates(set).Error
}

func (s since) closePerson(tx *gorm.DB, row identity.Removal, over bool) (bool, error) {
	var u identity.User
	if err := tx.Limit(1).Find(&u, s.Subject).Error; err != nil || u.ID == 0 {
		return false, err
	}
	row.Snapshot, row.Hash = s.Snapshot, s.Hash
	p := (identity.Removal{Snapshot: s.Snapshot}).ReadPerson()
	if over {
		in, err := identity.MayHold(tx, u.ID)
		if err != nil {
			return false, err
		}
		for _, t := range in {
			if !slices.Contains(p.Tenants, t) {
				p.Tenants = append(p.Tenants, t)
			}
		}
		// The last letter went out before the restore
		p.Told = p.Told || s.State == identity.RemovalDone
		row.Hash, row.Snapshot = "", p.Text()
	}
	if err := identity.ClosePerson(tx, u, row); err != nil {
		return false, err
	}
	if !over {
		return true, nil
	}
	return true, tx.Model(&identity.Removal{}).Where("kind = ? AND subject = ?", s.Kind, s.Subject).
		Updates(map[string]any{"state": identity.RemovalRunning, "next_at": s.StateAt}).Error
}
