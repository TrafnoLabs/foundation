package removal

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"gorm.io/gorm"
)

// Person is somebody whose account was deleted and whose seven days are
// over (forge 88k-9). Email and Username are empty once the account's row
// has lost them, which is the last thing to go.
type Person struct {
	ID              uint64
	Email, Username string
	// Tenants are those that may hold something of theirs, but for those that
	// are deleted themselves.
	Tenants []uint64
}

// PersonPart is one kind of thing that is somebody's own, and how it goes.
// What they wrote for others stays, by identity.DeletedName. Both functions
// may be run any number of times, and in any process.
type PersonPart struct {
	extensions.Descriptor
	// Title says what it is, for whoever watches.
	Title string
	// Remove removes it for good.
	Remove func(ctx context.Context, p Person) error
	// Left names what is still there after Remove (optional).
	Left func(ctx context.Context, p Person) ([]string, error)
}

// People are contributed by whatever keeps something that is one person's
// own. A table with an owner, or a record type kept for one person, that none
// of them names fails a test (features/identity/personal).
var People = extensions.NewPoint[PersonPart]("identity.personal", "What is a person's own, and how it is removed when they deleted their account")

// lastTries is how often the last letter is tried before the rest goes on
// without it.
const lastTries = 5

// person does what is to be done about one deleted person now.
func (r *Remover) person(ctx context.Context, row identity.Removal) error {
	now := r.now()
	switch {
	case row.State == identity.RemovalAsked && !now.Before(row.RemoveAt): // the address never answered
		return r.rows(ctx).Where("id = ? AND state = ?", row.ID, identity.RemovalAsked).Delete(&identity.Removal{}).Error
	case row.State == identity.RemovalClosed && !now.Before(row.RemoveAt):
		return r.beginPerson(ctx, row)
	case row.State != identity.RemovalRunning || !r.due(row):
		return nil
	}
	var u identity.User
	if err := r.DB.WithContext(ctx).Limit(1).Find(&u, row.Subject).Error; err != nil {
		return err
	}
	if u.ID != 0 && !u.Disabled { // such as after one database alone was restored
		return fmt.Errorf("the account of person %d is in use: nothing of theirs is removed", row.Subject)
	}
	snap := row.ReadPerson()
	p := Person{ID: row.Subject, Email: u.Email, Username: u.Username}
	for _, t := range snap.Tenants {
		if !tenancy.Closed(t) {
			p.Tenants = append(p.Tenants, t)
		}
	}
	jobs := []job{{title: "The last letter", remove: func(ctx context.Context) error {
		if snap.Told {
			return nil
		}
		if u.Email != "" && r.Tell != nil {
			if err := r.Tell(ctx, u); err != nil {
				if row.Attempts+1 < lastTries {
					return err
				}
				log.With("personId", u.ID).Error(ctx, err, "the last letter to a deleted person was not sent")
			}
		}
		snap.Told = true
		return r.rows(ctx).Where("id = ?", row.ID).Update("snapshot", snap.Text()).Error
	}}}
	for _, part := range People.All(r.Registry) {
		j := job{title: part.Title}
		if part.Remove != nil {
			j.remove = func(ctx context.Context) error { return part.Remove(ctx, p) }
		}
		if part.Left != nil {
			j.left = func(ctx context.Context) ([]string, error) { return part.Left(ctx, p) }
		}
		jobs = append(jobs, j)
	}
	return r.remove(ctx, row, jobs)
}

// beginPerson turns the last page for a person: from here there is no way
// back. The tenants deleted with them that nobody else was in go as well.
func (r *Remover) beginPerson(ctx context.Context, row identity.Removal) error {
	now := r.now()
	began := false
	err := r.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		snap := row.ReadPerson()
		var err error
		if snap.Tenants, err = tenantsOf(tx, row.Subject); err != nil {
			return err
		}
		res := tx.Model(&identity.Removal{}).Where("id = ? AND state = ?", row.ID, identity.RemovalClosed).
			Updates(map[string]any{"state": identity.RemovalRunning, "state_at": now, "next_at": now, "snapshot": snap.Text(), "hash": "", "clean": 0, "attempts": 0, "error": ""})
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		began = true
		var with []identity.Removal
		if len(snap.Deleted) > 0 {
			if err := tx.Where("kind = ? AND subject IN ? AND state = ?", identity.RemovalTenant, snap.Deleted, identity.RemovalClosed).Find(&with).Error; err != nil {
				return err
			}
		}
		for _, t := range with {
			s, ok := t.ReadSnapshot()
			if !ok || slices.ContainsFunc(s.Members, func(m identity.Membership) bool { return m.UserID != row.Subject }) {
				continue // the others may still want it: it keeps its own time
			}
			if err := tx.Model(&identity.Removal{}).Where("id = ?", t.ID).Update("ordered_by", row.Subject).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil || !began {
		return err
	}
	log.With("personId", row.Subject).Info(ctx, "removing what was deleted person %d's", row.Subject)
	return identity.HearRemovals(ctx, r.DB)
}

// tenantsOf are the tenants that may hold something of a person's: those
// they are in, those they held or asked for anything in, and those they
// left.
func tenantsOf(tx *gorm.DB, user uint64) ([]uint64, error) {
	seen := map[uint64]bool{}
	for _, model := range []any{&identity.Membership{}, &identity.RefreshToken{}, &identity.Export{}, &authz.AccessAudit{}} {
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
