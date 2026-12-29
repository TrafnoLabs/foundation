package traces

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/db"
)

// Forget deletes the tenant's traces that hold one of ids, as a text of
// its own in what a step was given or gave (forge 7t-2: what was moved to
// another tenant is not left behind in traces). It looks at every step of
// the tenant, so it is for rare work.
func (s *Store) Forget(ctx context.Context, tenant uint64, ids []string) error {
	var where []string
	var args []any
	for _, id := range ids {
		if id == "" {
			continue
		}
		like := "%\"" + strings.NewReplacer(`!`, `!!`, `%`, `!%`, `_`, `!_`).Replace(id) + "\"%"
		where = append(where, "inputs LIKE ? ESCAPE '!'", "outputs LIKE ? ESCAPE '!'")
		args = append(args, like, like)
	}
	if len(where) == 0 {
		return nil
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var runs []uint64
		if err := tx.Model(&cognition.Step{}).Scopes(db.InTenant(tenant)).Where("("+strings.Join(where, " OR ")+")", args...).Distinct().Pluck("run_id", &runs).Error; err != nil {
			return err
		}
		for len(runs) > 0 {
			n := min(len(runs), 500)
			if err := tx.Where("run_id IN ?", runs[:n]).Delete(&cognition.Step{}).Error; err != nil {
				return err
			}
			if err := tx.Scopes(db.InTenant(tenant)).Where("id IN ?", runs[:n]).Delete(&cognition.Run{}).Error; err != nil {
				return err
			}
			runs = runs[n:]
		}
		return nil
	})
}
