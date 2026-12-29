package wiring

import (
	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity/leaving"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	tenantimpl "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/impl"
	tenantproxy "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/proxy"
)

// Deleting an account (forge 88k-9) deletes the tenants its person alone
// owns, and brings them back with it, through the tenant service.
func init() {
	Register(Feature{
		Name: "leaving",
		Contribute: func(_ *extensions.Registry, env *Env) error {
			if env == nil {
				return nil
			}
			service := func() tenantservice.Service {
				return tenantproxy.Use(env.Services(), func() tenantservice.Service { return tenantimpl.CreateService(tenantimpl.WithDB(env.Identity.DB)) })
			}
			answer := func(r foundation.ServiceResponse) *foundation.ServiceResponse {
				if r.Code < 300 {
					return nil
				}
				return &r
			}
			leaving.InstallTenants(leaving.Tenants{
				Delete: func(args foundation.ServiceArgs, tenant uint64) *foundation.ServiceResponse {
					return answer(service().Delete(tenantservice.DeleteArgs{ServiceArgs: args, TenantID: tenant}).Common)
				},
				Restore: func(args foundation.ServiceArgs, tenant uint64) *foundation.ServiceResponse {
					return answer(service().Restore(tenantservice.RestoreArgs{ServiceArgs: args, TenantID: tenant}).Common)
				},
			})
			return nil
		},
	})
}
