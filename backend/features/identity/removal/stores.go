package removal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/secrets/vault"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Stores are where the server keeps what tenants have. What of a tenant is
// in them is found by its id, so a table, stream or bucket added later is
// covered without being named here.
type Stores struct {
	// App and Tenant are the application and the tenant database.
	App, Tenant *gorm.DB
	// JetStream is the services account's; Accounts gives each tenant's
	// own, nil where all share JetStream.
	JetStream jetstream.JetStream
	Accounts  natsd.Accounts
	// Dirs is the folder of a tenant under each root, and Roots lists the
	// tenants that have one.
	Dirs  func(tenant uint64) []string
	Roots func() ([]uint64, error)
	// Volumes is the one of them its Volumes are in, whose size a trial's
	// limit counts (forge 88k-5b).
	Volumes func(tenant uint64) string
	// Vault is where secret settings are kept, nil when they are in the
	// databases.
	Vault *vault.KV
	// Entries is the search table of Chronicle entries (forge 88k-9b).
	Entries interface {
		Delete(ctx context.Context, id uint64) error
	}
}

// kept are the tables a removed tenant stays in: what was paid for it is
// the seller's accounting, and a person's yes to being charged is kept as proof
// for some years (signup.Purge, forge 88k-3).
var kept = []string{"app_entitlements", "sign_ups"}

func named(tenant uint64) any {
	on := authz.Resource("tenant", tenant)
	return map[string]any{"on": on, "under": on + "/%"}
}

func plain(tenant uint64) any { return tenant }

// appRows and tenantRows are the rows that belong to a tenant in tables
// without a tenant_id.
var (
	appRows = []db.Rows{
		{Table: "role_grants", Where: "resource = @on OR resource LIKE @under", Arg: named},
		{Table: "group_roles", Where: "group_id IN (SELECT id FROM tenant_groups WHERE tenant_id = ?)", Arg: plain},
		{Table: "group_members", Where: "group_id IN (SELECT id FROM tenant_groups WHERE tenant_id = ?)", Arg: plain},
		{Table: "group_accesses", Where: "group_id IN (SELECT id FROM tenant_groups WHERE tenant_id = ?)", Arg: plain},
		{Table: "connected_program_tokens", Where: "program_id IN (SELECT id FROM connected_programs WHERE tenant_id = ?)", Arg: plain},
	}
	tenantRows = []db.Rows{
		{Table: "configuration_revisions", Where: "configuration_id IN (SELECT id FROM configurations WHERE scope = ?)", Arg: scope},
		{Table: "configurations", Where: "scope = ?", Arg: scope},
	}
)

func scope(tenant uint64) any { return "tenant:" + strconv.FormatUint(tenant, 10) }

// ContributeStores contributes the parts every server has.
func ContributeStores(reg *extensions.Registry, stores func() Stores) {
	part := func(order int, id, title string, p Part) {
		p.Descriptor = extensions.Descriptor{ID: id, Order: order, Source: "identity"}
		p.Title = title
		Parts.Register(reg, p)
	}
	part(100, "database", "Records and settings in the databases", Part{
		Remove: func(ctx context.Context, t uint64) error {
			s := stores()
			if err := s.App.WithContext(ctx).Model(&identity.User{}).Where("last_tenant_id = ?", t).UpdateColumn("last_tenant_id", 0).Error; err != nil {
				return err
			}
			if err := db.EraseTenant(s.App.WithContext(ctx), t, kept, appRows); err != nil {
				return err
			}
			return db.EraseTenant(s.Tenant.WithContext(ctx), t, kept, tenantRows)
		},
		Left: func(ctx context.Context, t uint64) ([]string, error) {
			s := stores()
			a, err := db.TenantLeft(s.App.WithContext(ctx), t, kept, appRows)
			if err != nil {
				return nil, err
			}
			b, err := db.TenantLeft(s.Tenant.WithContext(ctx), t, kept, tenantRows)
			return append(a, b...), err
		},
	})
	part(200, "streams", "Everything its applications keep, and its files", Part{
		Remove: func(ctx context.Context, t uint64) error {
			return stores().each(ctx, t, func(js jetstream.JetStream) error { return natsd.EraseStreams(ctx, js, t) })
		},
		Left: func(ctx context.Context, t uint64) (left []string, err error) {
			err = stores().each(ctx, t, func(js jetstream.JetStream) error {
				names, err := natsd.StreamsOf(ctx, js, t)
				left = append(left, names...)
				return err
			})
			return left, err
		},
	})
	part(300, "shared", "What the server keeps of every tenant in one place", Part{
		Remove: func(ctx context.Context, t uint64) error {
			return stores().each(ctx, features.RootTenantID, func(js jetstream.JetStream) error {
				keys, err := natsd.SharedKeys(ctx, js, t, about(t))
				if err != nil {
					return err
				}
				return natsd.EraseKeys(ctx, js, keys)
			})
		},
		Left: func(ctx context.Context, t uint64) (left []string, err error) {
			err = stores().each(ctx, features.RootTenantID, func(js jetstream.JetStream) error {
				keys, err := natsd.SharedKeys(ctx, js, t, about(t))
				for _, k := range keys {
					if !slices.Contains(left, k.Bucket) {
						left = append(left, k.Bucket)
					}
				}
				return err
			})
			return left, err
		},
	})
	part(400, "folders", "Its Libraries and search indexes on disk", Part{
		Here: func(_ context.Context, t uint64) error {
			for _, dir := range stores().Dirs(t) {
				if err := os.RemoveAll(dir); err != nil {
					return err
				}
			}
			return nil
		},
		Left: func(_ context.Context, t uint64) (left []string, err error) {
			for _, dir := range stores().Dirs(t) {
				if _, err := os.Stat(dir); err == nil {
					left = append(left, "a folder on this server")
				} else if !errors.Is(err, os.ErrNotExist) {
					return nil, err
				}
			}
			return left, nil
		},
	})
	part(900, "secrets", "Its passwords and keys in Vault", Part{
		Remove: func(ctx context.Context, t uint64) error {
			return stores().destroy(ctx, "config/"+scope(t).(string))
		},
		Left: func(ctx context.Context, t uint64) ([]string, error) {
			kv := stores().Vault
			if kv == nil {
				return nil, nil
			}
			return kv.Walk(ctx, "config/"+scope(t).(string))
		},
	})
}

// destroy destroys every secret under a path, with its old versions.
func (s Stores) destroy(ctx context.Context, path string) error {
	kv := s.Vault
	if kv == nil {
		return nil
	}
	names, err := kv.Walk(ctx, path)
	if err != nil {
		return err
	}
	for _, name := range names {
		err := kv.Destroy(ctx, name)
		var refused *vault.Error
		if errors.As(err, &refused) && refused.Status == http.StatusForbidden {
			// Unreadable at least, until the policy allows the rest
			if err := kv.Delete(ctx, name); err != nil {
				return err
			}
			return fmt.Errorf("its secrets are deleted, but Vault does not let this server destroy their old versions: run scripts/secrets/init.sh again")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// each calls do with the services' JetStream and a tenant's own account's.
func (s Stores) each(ctx context.Context, tenant uint64, do func(js jetstream.JetStream) error) error {
	if err := do(s.JetStream); err != nil {
		return err
	}
	if s.Accounts == nil {
		return nil
	}
	// Not through natsd.For, which gives a tenant that is gone nothing
	js, err := s.Accounts.For(ctx, tenant)
	if err != nil {
		return err
	}
	return do(js)
}

// about tells of a shared bucket's value whether it says it is the
// tenant's: a JSON object with its id as tenant or tenantId.
func about(tenant uint64) func(bucket, key string, value []byte) bool {
	id := strconv.FormatUint(tenant, 10)
	return func(_, _ string, value []byte) bool {
		if len(value) == 0 || value[0] != '{' || !strings.Contains(string(value), id) {
			return false
		}
		var v struct{ Tenant, TenantID json.RawMessage }
		if json.Unmarshal(value, &v) != nil {
			return false
		}
		return strings.Trim(string(v.Tenant), `"`) == id || strings.Trim(string(v.TenantID), `"`) == id
	}
}

// scratch is where ids begin that no tenant ever has: a server's tools work
// in such a place of their own (Forge's golden tests).
const scratch = uint64(0x7fff) << 48

// Leftovers lists as closed what is still there of tenants deleted
// before deleting kept a record (forge 88k-10): nothing can bring them back,
// and only somebody's word removes them.
func Leftovers(ctx context.Context, s Stores, now time.Time) (int, error) {
	found := map[uint64]bool{}
	names := s.JetStream.StreamNames(ctx)
	for name := range names.Name() {
		if id, ok := natsd.TenantOfName(name); ok && name == "EVT_"+strconv.FormatUint(id, 10)+"_def" {
			found[id] = true
		}
	}
	if err := names.Err(); err != nil && !errors.Is(err, jetstream.ErrEndOfData) {
		return 0, err
	}
	if s.Roots != nil {
		ids, err := s.Roots()
		if err != nil {
			return 0, err
		}
		for _, id := range ids {
			found[id] = true
		}
	}
	// Read after what is there: a tenant being made now has its row first
	var there, listed []uint64
	if err := s.App.WithContext(ctx).Model(&identity.Tenant{}).Pluck("id", &there).Error; err != nil {
		return 0, err
	}
	if err := s.App.WithContext(ctx).Model(&identity.Removal{}).Where("kind = ?", identity.RemovalTenant).Pluck("subject", &listed).Error; err != nil {
		return 0, err
	}
	n := 0
	for id := range found {
		if id <= features.RootTenantID || id >= scratch || slices.Contains(there, id) || slices.Contains(listed, id) {
			continue
		}
		row := identity.Removal{Kind: identity.RemovalTenant, Subject: id, State: identity.RemovalClosed, AskedAt: now, StateAt: now}
		res := s.App.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		if res.Error != nil {
			return n, res.Error
		}
		n += int(res.RowsAffected)
	}
	return n, nil
}
