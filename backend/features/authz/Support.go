package authz

import (
	"github.com/SgtFlame/foundation/backend/features"
)

// RoleSupport is the contributed role of whoever looks for the cause of a
// defect in a tenant (forge 77b-4, RBAC.md): it reads what the tenant is
// made of and how it runs, and changes, gives and opens nothing.
const RoleSupport uint64 = 121

// Support is that role, which the server contributes. It names neither
// record.read nor the Volumes, conversations, usage captures or settings:
// what people keep in the tenant is opened by an app's own role, given
// beside this one.
func Support() Role {
	return Role{ID: RoleSupport, Name: "Support", Scope: OnTenant,
		Description: "Looks for the cause of a defect: reads the tenant's logs, everyone's background jobs, its members, and its apps, graphs, pages and data model with their history. Opens no records, documents, chats or secrets, and changes nothing",
		Permissions: []string{"tenant.read", "role.read", "logs.read", "job.read", "job.readAll", "ui.read", "app.read", "cognition.read", "prefabs.read", "records.read", "guide.read", "connector.read", "connection.read"}}
}

// helps tells whether user helps tenant for a while rather than being a
// member of it: they hold a grant marked Helping there. An expired one
// counts until the help is taken away, so nobody becomes a member in
// between.
func (pol *Policy) helps(user, tenant uint64) (bool, error) {
	all, err := pol.remembered(grantee{id: user})
	if err != nil {
		return false, err
	}
	for _, g := range all {
		if g.Helping && TenantOf(g.Resource) == tenant {
			return true, nil
		}
	}
	return false, nil
}

// Helping tells whether p is in their tenant to help it for a while, not as
// a member. When that cannot be read they are taken for a helper, who may
// do less.
func Helping(p features.Principal) bool {
	pol := installed.Load()
	if pol == nil || p.Kind != features.PrincipalUser || p.UserID == 0 {
		return false
	}
	h, err := pol.helps(p.UserID, p.TenantID)
	return err != nil || h
}

// HoldsAppRole tells whether p was given a role of the app in their tenant,
// anywhere in it.
func HoldsAppRole(p features.Principal, app string) bool {
	pol := installed.Load()
	if pol == nil || app == "" || p.Kind != features.PrincipalUser {
		return false
	}
	grants, err := pol.userGrants(p)
	if err != nil {
		return false
	}
	roles, err := pol.Roles()
	if err != nil {
		return false
	}
	for _, g := range grants {
		if r := roles[g.RoleID]; r.App == app && r.TenantID == p.TenantID {
			return true
		}
	}
	return false
}
