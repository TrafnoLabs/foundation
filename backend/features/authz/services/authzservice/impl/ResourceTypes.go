package impl

import (
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/authz/services/authzservice"
)

// ResourceTypes is every declared resource type, for the permission matrix,
// but those of apps the caller's tenant does not have.
func (s *service) ResourceTypes(args authzservice.ResourceTypesArgs) authzservice.ResourceTypesResponse {
	types := slices.DeleteFunc(slices.Clone(authz.ResourceTypes.All(s.pol.Registry())), func(t authz.ResourceType) bool {
		return !authz.HasApp(args.Principal.TenantID, t.App)
	})
	for i := range types {
		for j := range types[i].Actions {
			if types[i].Actions[j].On == "" {
				types[i].Actions[j].On = authz.OnTenant
			}
		}
	}
	return authzservice.ResourceTypesResponse{Common: features.OK(), Types: types}
}
