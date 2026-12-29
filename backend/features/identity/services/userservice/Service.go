package userservice

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
)

// Service manages users, for administrators (the User editor;
// documentation/MultiTenant.md › Built in slice 10). Users are
// disabled here; deleting an account is its person's own to do (AskToLeave).
type Service interface {
	List(args ListArgs) ListResponse
	Create(args CreateArgs) CreateResponse
	// Update changes what is set. Granting or revoking Super Administrator,
	// disabling or setting a password ends the user's sessions. A Super
	// Administrator cannot demote or disable themselves, and one enabled
	// Super Administrator always remains.
	Update(args UpdateArgs) UpdateResponse
	// ResetFactors takes a person's second steps away when they lost them
	// (forge 88l-2), ends their sessions and makes their next sign-in set
	// one up. Only a Super Administrator may, since an account is its
	// person's in every tenant.
	ResetFactors(args ResetFactorsArgs) ResetFactorsResponse
	// AskToLeave mails a person who wrote in and cannot sign in the link
	// that deletes their account (forge 88k-9): nothing happens until their
	// address has answered. 409 no_address.
	AskToLeave(args AskToLeaveArgs) AskToLeaveResponse
	// Leavers lists the people whose account was asked to be deleted, or
	// was, the last one first; those that are gone without a name.
	Leavers(args LeaversArgs) LeaversResponse
	// Names gives the names of those of IDs who are members of the
	// principal's tenant, for a relation to user (records' expansions,
	// forge 21d-1). Only Go code calls it.
	//svc:idempotent
	Names(args NamesArgs) NamesResponse
}

// NamesArgs names users of the principal's tenant.
type NamesArgs struct {
	features.ServiceArgs
	IDs []uint64
}

// Name is how a user is shown.
type Name struct {
	Username    string
	DisplayName string
}

type NamesResponse struct {
	Common features.ServiceResponse
	// Users are by id, as text: a JSON object's keys are strings.
	Users map[string]Name
}

// Summary is a user with the tenants they belong to.
type Summary struct {
	identity.User
	TenantIDs []uint64
	// SecondStep: they have two-factor sign-in on (forge 88l-2).
	SecondStep bool
}

type ResetFactorsArgs struct {
	features.ServiceArgs
	UserID uint64
}

type ResetFactorsResponse struct {
	Common features.ServiceResponse
	User   Summary
}

type ListArgs struct {
	features.ServiceArgs
}

type ListResponse struct {
	Common features.ServiceResponse
	Users  []Summary
}

// CreateArgs makes a user in TenantIDs (at least one).
type CreateArgs struct {
	features.ServiceArgs
	Username    string
	DisplayName string
	Email       string
	Password    string
	SuperAdmin  bool     // grant Super Administrator on the application
	TenantIDs   []uint64 // each membership gets identity.DefaultMemberRole
}

type CreateResponse struct {
	Common features.ServiceResponse
	User   Summary
}

type UpdateArgs struct {
	features.ServiceArgs
	UserID      uint64
	DisplayName *string
	Email       *string
	SuperAdmin  *bool // grant or revoke Super Administrator
	Disabled    *bool
	Password    string // a new password, set by the administrator
}

type UpdateResponse struct {
	Common features.ServiceResponse
	User   Summary
}

type AskToLeaveArgs struct {
	features.ServiceArgs
	UserID uint64
}

type AskToLeaveResponse struct {
	Common features.ServiceResponse
}

type LeaversArgs struct {
	features.ServiceArgs
}

type LeaversResponse struct {
	Common  features.ServiceResponse
	Leavers []Leaver
}

// Leaver is somebody whose account goes, or went.
type Leaver struct {
	UserID   uint64
	Name     string // empty once they are gone
	State    string // asked, closed, undone, running or done (identity.Removal)
	AskedAt  time.Time
	RemoveAt time.Time
	DoneAt   *time.Time
	Step     string // what is being removed now
	Error    string // why it did not go on; it is tried again
	OnAsk    bool   // an administrator began it for them
}
