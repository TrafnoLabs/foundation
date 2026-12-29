package db

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// Rows are rows that belong to a tenant though their table has no
// tenant_id: those Where, given Arg's value, selects.
type Rows struct {
	Table, Where string
	Arg          func(tenant uint64) any
}

func (r Rows) in(gdb *gorm.DB, tenant uint64) *gorm.DB {
	return gdb.Table(r.Table).Where(r.Where, r.Arg(tenant))
}

// tenantTables lists the tables with a tenant_id column, and the large
// tables that hold the records of one tenant (rec_<tenant>_…).
func tenantTables(gdb *gorm.DB, tenant uint64) (shared, own []string, err error) {
	all, err := gdb.Migrator().GetTables()
	if err != nil {
		return nil, nil, fmt.Errorf("db: list the tables: %w", err)
	}
	prefix := "rec_" + strconv.FormatUint(tenant, 10) + "_"
	for _, t := range all {
		if strings.HasPrefix(t, prefix) {
			own = append(own, t)
			continue
		}
		if strings.HasPrefix(t, "rec_") {
			continue // another tenant's records
		}
		cols, err := gdb.Migrator().ColumnTypes(t)
		if err != nil {
			return nil, nil, fmt.Errorf("db: read the columns of %s: %w", t, err)
		}
		for _, c := range cols {
			if c.Name() == "tenant_id" {
				shared = append(shared, t)
				break
			}
		}
	}
	slices.Sort(shared)
	return shared, own, nil
}

// EraseTenant deletes a tenant's rows for good (forge 88k-10): rows first
// (in their order), then every row of every table with a tenant_id that is not in
// keep, and the tables that hold only its records. A table added later is
// covered by having the column. Running it again does nothing.
func EraseTenant(gdb *gorm.DB, tenant uint64, keep []string, rows []Rows) error {
	shared, own, err := tenantTables(gdb, tenant)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := r.in(gdb, tenant).Delete(nil).Error; err != nil {
			return fmt.Errorf("db: erase from %s: %w", r.Table, err)
		}
	}
	for _, t := range shared {
		if slices.Contains(keep, t) {
			continue
		}
		if err := gdb.Table(t).Where("tenant_id = ?", tenant).Delete(nil).Error; err != nil {
			return fmt.Errorf("db: erase from %s: %w", t, err)
		}
	}
	for _, t := range own {
		if err := gdb.Migrator().DropTable(t); err != nil {
			return fmt.Errorf("db: drop %s: %w", t, err)
		}
	}
	return nil
}

// TenantLeft lists the tables that still hold something of a tenant.
func TenantLeft(gdb *gorm.DB, tenant uint64, keep []string, rows []Rows) ([]string, error) {
	shared, out, err := tenantTables(gdb, tenant)
	if err != nil {
		return nil, err
	}
	for _, t := range shared {
		if slices.Contains(keep, t) {
			continue
		}
		var n int64
		if err := gdb.Table(t).Where("tenant_id = ?", tenant).Count(&n).Error; err != nil {
			return nil, err
		}
		if n > 0 {
			out = append(out, t)
		}
	}
	for _, r := range rows {
		var n int64
		if err := r.in(gdb, tenant).Count(&n).Error; err != nil {
			return nil, err
		}
		if n > 0 {
			out = append(out, r.Table)
		}
	}
	return out, nil
}
