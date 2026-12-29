package removal_test

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/logs"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/secrets"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/SgtFlame/foundation/backend/features/ui"
	"github.com/SgtFlame/foundation/backend/features/usage"
	"gorm.io/gorm"
)

func appModels() []any {
	return slices.Concat(identity.Models(), logs.Models(), authz.Models(), secrets.Models(), catalog.Models())
}

func tenantModels() []any {
	return slices.Concat(config.Models(), usage.Models(), conversation.Models(), retrieval.Models(), chronicle.Models(), cognition.Models(), tools.Models(), records.Models(), ui.Models(), apps.Models())
}

var (
	namesNumber = regexp.MustCompile(`user|owner|person|(_by|_of)$`)
	namesText   = regexp.MustCompile(`email|username|owner_name|address|phone|avatar`)
)

// nobody are columns whose names only look like a person's: a time, and
// another conversation.
var nobody = []string{"helps.start_by", "conversations.branch_of"}

// TestEveryPersonColumn fails for a table that says whose a row is, or how
// somebody is reached, that no list says goes with the person or stays: add
// it to AppPersonRows or TenantPersonRows, or to PersonStays with why.
func TestEveryPersonColumn(t *testing.T) {
	w := newWorld(t)
	known := map[string]bool{}
	for _, db := range []struct {
		gdb    *gorm.DB
		models []any
		rows   []removal.PersonRows
	}{{w.s.App, appModels(), removal.AppPersonRows}, {w.s.Tenant, tenantModels(), removal.TenantPersonRows}} {
		for _, m := range db.models {
			stmt := &gorm.Statement{DB: db.gdb}
			must(t, stmt.Parse(m))
			table := stmt.Schema.Table
			for _, f := range stmt.Schema.Fields {
				if f.DBName == "" {
					continue
				}
				known[table+"."+f.DBName] = true
				text := f.IndirectFieldType.Kind() == reflect.String
				if table == "users" || slices.Contains(nobody, table+"."+f.DBName) || (text && !namesText.MatchString(f.DBName)) || (!text && (f.IndirectFieldType.Kind() != reflect.Uint64 || !namesNumber.MatchString(f.DBName))) {
					continue
				}
				goes := slices.ContainsFunc(db.rows, func(r removal.PersonRows) bool {
					_, set := r.Set[f.DBName]
					return r.Table == table && (set || strings.Contains(r.Where, f.DBName) || (text && r.Set == nil))
				})
				if _, stays := removal.PersonStays[table+"."+f.DBName]; !goes && !stays {
					t.Errorf("%s.%s names a person: does it go with them, or stay?", table, f.DBName)
				}
			}
		}
	}
	for c := range removal.PersonStays {
		if !known[c] {
			t.Errorf("PersonStays names %s, which is not there", c)
		}
	}
}

// personal writes a row of a model that is one person's: every number that
// may name them, or a row of theirs, does.
func (w *world) personal(gdb *gorm.DB, model any, user, tenant uint64) string {
	w.t.Helper()
	w.n++
	stmt := &gorm.Statement{DB: gdb}
	must(w.t, stmt.Parse(model))
	table := stmt.Schema.Table
	v := reflect.New(reflect.TypeOf(model).Elem())
	for _, f := range stmt.Schema.Fields {
		if f.DBName == "" {
			continue
		}
		text := f.IndirectFieldType.Kind() == reflect.String
		var x any
		switch {
		case f.DBName == "lifted_at": // a tenant has one open suspension at most
			x = time.Now()
		case f.DBName == "tenant_id" || f.DBName == "last_tenant_id":
			x = tenant
		case f.DBName == "scope" && table == "configurations":
			x = fmt.Sprintf("user:%d", user)
		case (f.DBName == "scope" || f.DBName == "shared") && text:
			x = ""
		case text && namesText.MatchString(f.DBName):
			x = mailOf(user)
		case f.DBName == "resource":
			x = fmt.Sprintf("tenant:%d/volume:%d", tenant, user)
		case text:
			x = fmt.Sprintf("v%d", w.n)
		case f.IndirectFieldType.Kind() == reflect.Uint64 && (f.DBName == "id" || strings.HasSuffix(f.DBName, "_id") || namesNumber.MatchString(f.DBName)):
			x = user
		default:
			continue
		}
		must(w.t, f.Set(ctx, v, x))
	}
	must(w.t, gdb.Create(v.Interface()).Error)
	return table
}

func mailOf(user uint64) string { return fmt.Sprintf("person%d@example.com", user) }

const ann, ben uint64 = 700000000000000101, 700000000000000102

// TestPerson removes a person from both databases and Vault, and leaves
// somebody else's rows, and who did what, as they were.
func TestPerson(t *testing.T) {
	w := newWorld(t)
	left := func(gdb *gorm.DB, table string, user uint64) (n int64) {
		must(t, gdb.Table(table).Where("id = ?", user).Count(&n).Error)
		return n
	}
	type at struct {
		gdb   *gorm.DB
		table string
	}
	var all []at
	for _, user := range []uint64{ann, ben} {
		for _, m := range appModels() {
			if _, ok := m.(*identity.Removal); ok {
				continue
			}
			if _, ok := m.(*identity.Tenant); ok {
				continue
			}
			if _, ok := m.(*catalog.PersonalEnd); ok {
				continue // one of a tenant, about nobody
			}
			all = append(all, at{w.s.App, w.personal(w.s.App, m, user, shop)})
		}
		for _, m := range tenantModels() {
			switch m.(type) {
			case *records.ProjectedTable, *records.DatabaseInstance:
				continue // the server's own, with no id of a row
			}
			all = append(all, at{w.s.Tenant, w.personal(w.s.Tenant, m, user, shop)})
		}
		_, err := w.s.Vault.Put(ctx, fmt.Sprintf("config/user:%d/ai.providers/gemini.apiKey", user), map[string]any{"value": "x"})
		must(t, err)
	}
	must(t, w.s.App.Model(&identity.User{}).Where("id = ?", ann).Updates(map[string]any{"username": "ann", "display_name": "Ann Example", "disabled": true, "password_hash": "x"}).Error)
	must(t, w.s.App.Model(&identity.Membership{}).Where("user_id = ?", ann).Update("tenant_id", shop).Error)
	must(t, w.s.App.Table("tenants").Where("1 = 1").Update("personal_of", 0).Error)

	copied := chronicle.ChronicleShare{Status: "approved", OwnerName: "Ann Example", Title: "Rye bread"}
	copied.OwnerID, copied.TenantID = ann, shop
	must(t, w.s.Tenant.Create(&copied).Error)
	all = append(all, at{w.s.Tenant, "chronicle_shares"})

	// A sign-up that came to nothing goes; one of a workspace holds the yes to
	// being charged, which stays
	yes := identity.SignUp{State: "done", Email: mailOf(ann), Agreed: "$12.00 a month"}
	yes.TenantID = shop
	must(t, w.s.App.Create(&yes).Error)
	must(t, w.s.App.Model(&identity.SignUp{}).Where("id IN ?", []uint64{ann, ben}).Updates(map[string]any{"tenant_id": 0, "state": identity.SignUpProved}).Error)

	removal.ContributePersonStores(w.reg, func() removal.Stores { return w.s })
	var told []string
	clock := time.Now().UTC()
	r := &removal.Remover{DB: w.s.App, Registry: w.reg, Now: func() time.Time { return clock }, Tell: func(_ context.Context, u identity.User) error { told = append(told, u.Email); return nil }}
	row := identity.Removal{Kind: identity.RemovalPerson, Subject: ann, State: identity.RemovalClosed, AskedAt: clock.Add(-8 * 24 * time.Hour), RemoveAt: clock.Add(-time.Hour)}
	must(t, w.s.App.Create(&row).Error)
	for range 12 {
		must(t, r.Sweep(ctx))
		clock = clock.Add(2 * time.Hour)
	}
	must(t, w.s.App.First(&row, row.ID).Error)
	if row.State != identity.RemovalDone || row.Error != "" {
		t.Fatalf("the removal is %s: %s", row.State, row.Error)
	}
	if !slices.Equal(told, []string{mailOf(ann)}) {
		t.Errorf("told %v", told)
	}
	gone := map[string]bool{}
	for _, r := range slices.Concat(removal.AppPersonRows, removal.TenantPersonRows) {
		gone[r.Table] = gone[r.Table] || r.Set == nil
	}
	for _, a := range all {
		if n := left(a.gdb, a.table, ann); (n == 0) != gone[a.table] {
			t.Errorf("%s has %d rows of the person", a.table, n)
		}
		if n := left(a.gdb, a.table, ben); n != 1 {
			t.Errorf("%s has %d rows of somebody else", a.table, n)
		}
	}
	if left(w.s.App, "sign_ups", yes.ID) != 1 {
		t.Error("the yes to being charged went too")
	}
	must(t, w.s.App.Delete(&yes).Error)
	// Nothing else says who they were
	for _, a := range all {
		var rows []map[string]any
		must(t, a.gdb.Table(a.table).Find(&rows).Error)
		for _, r := range rows {
			if text := fmt.Sprint(r); strings.Contains(text, mailOf(ann)) || strings.Contains(text, "Ann Example") {
				t.Errorf("%s still says who they were: %s", a.table, text)
			}
		}
	}
	var u identity.User
	must(t, w.s.App.First(&u, ann).Error)
	if u.Username != "deleted-"+strconv.FormatUint(ann, 10) || u.DisplayName != identity.DeletedName || !u.Disabled || u.PasswordHash != "" {
		t.Errorf("the account is %+v", u)
	}
	for user, want := range map[uint64]int{ann: 0, ben: 1} {
		if names, err := w.s.Vault.Walk(ctx, fmt.Sprintf("config/user:%d", user)); err != nil || len(names) != want {
			t.Errorf("Vault keeps %v of person %d (%v)", names, user, err)
		}
	}
}
