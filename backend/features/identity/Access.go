package identity

import (
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// ContributeAccess declares identity's resource types: tenants, users and
// the user's own account.
func ContributeAccess(reg *extensions.Registry) {
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "tenant", Source: "identity", Order: 10}, Title: "Tenants", Parent: "app",
		Actions: []authz.Action{
			{Name: "list", Title: "List every tenant", Class: authz.ClassRead, On: authz.OnApp},
			{Name: "create", Title: "Create tenants", Class: authz.ClassCreate, On: authz.OnApp},
			{Name: "read", Title: "See the tenant and its members", Class: authz.ClassRead},
			{Name: "update", Title: "Rename the tenant", Class: authz.ClassAdmin},
			{Name: "delete", Title: "Delete the tenant", Class: authz.ClassDelete},
			{Name: "purge", Title: "See every deleted tenant, bring one back and remove its data for good", Class: authz.ClassAdmin, On: authz.OnApp},
			// forge 88k-5: of the application, so no tenant's own people hold it
			{Name: "suspend", Title: "Suspend a tenant, which stops everything in it, and lift it", Class: authz.ClassAdmin, On: authz.OnApp},
			{Name: "sponsor", Title: "Give a tenant's members what a paid seat includes, without a subscription", Class: authz.ClassAdmin, On: authz.OnApp},
			{Name: "addMember", Title: "Add members", Class: authz.ClassAdmin},
			{Name: "removeMember", Title: "Remove members", Class: authz.ClassAdmin},
			{Name: "manageGroups", Title: "Make groups, choose their members and what they give", Class: authz.ClassAdmin},
			// forge 77b-4: with each role's own granting rule beside it
			{Name: "help", Title: "Let an account into any tenant for a while to find a defect's cause", Class: authz.ClassAdmin, On: authz.OnApp},
			// forge 26j-4a: guests are shared with, so Share holders add them
			{Name: "addGuest", Title: "Add guests, who talk to the tenant's bots but never sign in", Class: authz.ClassShare},
		},
	})
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "user", Source: "identity", Order: 11}, Title: "Users", Parent: "app",
		Actions: []authz.Action{
			{Name: "list", Title: "List users", Class: authz.ClassAdmin, On: authz.OnApp},
			{Name: "create", Title: "Create users", Class: authz.ClassAdmin, On: authz.OnApp},
			{Name: "update", Title: "Change, disable or reset users", Class: authz.ClassAdmin, On: authz.OnApp},
			// forge 88g: with tenant.create and appCatalog.offer, which inviting does too
			{Name: "invite", Title: "Invite people by email to a tenant made for them", Class: authz.ClassAdmin, On: authz.OnApp},
		},
	})
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "account", Source: "identity", Order: 12}, Title: "Your account", Parent: "app",
		Actions: []authz.Action{
			{Name: "update", Title: "Change your profile and password", Class: authz.ClassSelf, On: authz.OnApp},
			// forge 79a-1: their own personal side, what they are asked, and leaving
			{Name: "personal", Title: "Have a personal tenant, and leave a tenant", Class: authz.ClassSelf, On: authz.OnApp},
			{Name: "switchTenant", Title: "Switch between your tenants", Class: authz.ClassSelf, On: authz.OnApp},
		},
	})
}
