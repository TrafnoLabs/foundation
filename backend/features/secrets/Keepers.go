package secrets

import (
	"context"

	"gorm.io/gorm"
)

// Keepers are the server's secrets that somebody gave on a page and that
// were not deleted since, with who last gave each (forge 88l-4).
func Keepers(ctx context.Context, gdb *gorm.DB) (map[string]uint64, error) {
	var rows []SecretAudit
	if err := gdb.WithContext(ctx).Where("name LIKE ?", "server/%").Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := map[string]uint64{}
	for _, r := range rows {
		if r.Action == AuditDelete {
			delete(out, r.Name)
		} else {
			out[r.Name] = r.UserID
		}
	}
	return out, nil
}
