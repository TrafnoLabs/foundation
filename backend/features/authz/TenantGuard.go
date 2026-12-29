package authz

import (
	"context"
	"errors"
	"sync/atomic"

	"gorm.io/gorm"
)

// TenantGuard refuses, inside tx when given, a role in tenant to user, or
// with taking, that their Owner role on the tenant is taken from them (forge
// 79a-1). Identity answers it, since only it knows which tenants are a
// person's own.
type TenantGuard func(ctx context.Context, tx *gorm.DB, tenant, user uint64, taking bool) error

var tenantGuard atomic.Pointer[TenantGuard]

// SetTenantGuard sets who answers; nil forgets it, and nothing is refused.
func SetTenantGuard(f TenantGuard) {
	if f == nil {
		tenantGuard.Store(nil)
		return
	}
	tenantGuard.Store(&f)
}

func guardTenant(ctx context.Context, tx *gorm.DB, tenant, user uint64, taking bool) error {
	f := tenantGuard.Load()
	if f == nil || tenant == 0 || user == 0 {
		return nil
	}
	return (*f)(ctx, tx, tenant, user, taking)
}

// Refused is the code and the words of a refusal that says so itself, as a
// TenantGuard's does.
func Refused(err error) (code, text string, ok bool) {
	var r interface{ Refusal() (code, text string) }
	if !errors.As(err, &r) {
		return "", "", false
	}
	code, text = r.Refusal()
	return code, text, true
}
