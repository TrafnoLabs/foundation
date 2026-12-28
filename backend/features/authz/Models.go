package authz

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
)

// CustomRole is a role a tenant's administrator defines (RBAC.md › Roles):
// usable only within that tenant, holding only tenant permissions. Built-in
// roles are code (Builtins), not rows. An app's roles are custom roles too,
// made at install (forge 05c, AppRoles): AppID names the app, AppRole the
// role's id in its manifest, and they change only with the app.
type CustomRole struct {
	db.Model
	TenantID    uint64 `gorm:"index;not null"`
	Name        string `gorm:"not null"`
	Description string
	Permissions string // JSON array of "<type>.<action>", or "<scope>/<type>.<action>" for an app's role
	Rules       string // an app role's row rules, JSON {key: expression}
	AppID       string `gorm:"index"`
	AppRole     string
	// AgentWarning is an app role's caution, shown when it is granted to
	// an agent (forge 7p-4).
	AgentWarning string
	// Guests tells whether a guest may hold the app role (forge 26j-4a:
	// its manifest role's guests).
	Guests bool
	// Members tells whether every member of the tenant holds the app role
	// without a grant (forge 26l-2a: its manifest role's members).
	Members bool
	// Apps tells whether every app installed in the tenant holds the app
	// role without a grant (forge 26l-5: its manifest role's apps).
	Apps bool `gorm:"not null;default:false"`
	// AppRuns lets the app's own principal run an agent holding the role
	// (forge 49e-3: its manifest role's appRuns).
	AppRuns bool
	// ByApp tells that the app grants the role itself, on one record, or
	// holds it itself, so it is not offered for a group (forge 88c: its
	// manifest role's byApp).
	ByApp    bool
	Revision int
}

// RoleGrant gives a principal a role on a resource and everything under it:
// a user, or with AgentID an agent (forge 07j; UserID is then 0). A grant
// on one record (".../entity:<type>/record:<id>") gives its role on the
// record and, through the role's row rules, on records related to it.
type RoleGrant struct {
	db.Model
	UserID    uint64 `gorm:"index;not null"`
	AgentID   uint64 `gorm:"index"`
	RoleID    uint64 `gorm:"index;not null"` // a built-in role's reserved ID, or a CustomRole
	Resource  string `gorm:"index;not null"` // "app", "tenant:1", "tenant:1/volume:42"
	GrantedBy uint64 // 0: the system (setup, migration)
	ExpiresAt *time.Time
	// Helping marks the grants of a person helping a tenant for a while
	// (forge 77b-4), who is in it without being one of its members: what
	// every member holds, they do not (IsMember, MemberGrants).
	Helping bool `gorm:"not null;default:false"`
	// A grant worked out from a group's access (forge 88c, groupGrants) has
	// no row of its own (ID 0) and names the group and the role held in it.
	// One with no RoleID says only that they are in the group: groupsOf
	// reads those and nothing that checks access sees them (forge 88e).
	GroupID     uint64 `gorm:"-"`
	GroupRoleID uint64 `gorm:"-"`
	Group       string `gorm:"-"`
	GroupRole   string `gorm:"-"`
}

// Audit kinds.
const (
	AuditGrant  = "grant"
	AuditRevoke = "revoke"
	AuditDenied = "denied"
	// AuditGroup is a change of a group, its members or its access (forge
	// 88c); Resource is the group's and Action says what was done.
	AuditGroup = "group"
	// AuditSecondStep is an account's second steps taken away for its person
	// (forge 88l-2).
	AuditSecondStep = "secondStep"
)

// AccessAudit records every grant change and every denied check of an
// action that changes something (RBAC.md › Evaluation), for the audit viewer.
type AccessAudit struct {
	db.Model
	Kind     string `gorm:"index"`
	UserID   uint64 `gorm:"index"` // whose access: the grantee, or the denied principal
	AgentID  uint64 `gorm:"index"` // an agent's access (forge 07j)
	ActorID  uint64 // who granted or revoked
	TenantID uint64
	Action   string // the denied action, or the role's name
	Resource string
	Reason   string
}

// Models are authz's tables, for the application database: grants span
// tenants.
func Models() []any {
	return []any{&CustomRole{}, &RoleGrant{}, &AccessAudit{}, &TenantGroup{}, &GroupRole{}, &GroupMember{}, &GroupAccess{}}
}
