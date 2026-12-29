// Package invitationservice invites people by email to a tenant made and
// filled for them (forge 88g, documentation/MultiTenant.md › Built in
// forge 88g).
package invitationservice

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
)

// Service invites people. Every operation but Look, Accept, Sweep and SignUp needs
// user.invite, tenant.create and appCatalog.offer on the application, since
// an invitation does all three.
type Service interface {
	// Options is what the form offers: presets, applications, and whether
	// the deployment can send mail.
	Options(args OptionsArgs) OptionsResponse
	// Create makes the tenant, the person's account in it as its Owner, and
	// the invitation, and starts the setup, which mails the link when it is
	// done. 409 no_accounts in single-user mode.
	Create(args CreateArgs) CreateResponse
	// List is every invitation, newest first.
	List(args ListArgs) ListResponse
	// Link is an open invitation's link, to copy.
	Link(args LinkArgs) LinkResponse
	// Send mails the link again and gives it its full time.
	Send(args SendArgs) SendResponse
	// Retry tries a failed setup again.
	Retry(args RetryArgs) RetryResponse
	// Cancel ends the link and deletes the tenant, unless someone else is
	// in it by now.
	Cancel(args CancelArgs) CancelResponse
	// SignUp makes a tenant for somebody who signed up on the public page
	// and paid (forge 88k-3), as an invitation nobody sent, once for each
	// sign-up. It is set up, and the link mailed, once it is asked again
	// with Ready, when the tenant has what was paid for. Only service
	// principals may call it.
	//svc:idempotent
	SignUp(args SignUpArgs) SignUpResponse
	// Look is what the accept page shows of a link; anyone holding it asks.
	// Of one into a personal side (identity.PersonalLink, forge 79a-3) it
	// says who asks, and into what.
	Look(args LookArgs) LookResponse
	// Accept gives the invited person their username and password, or checks
	// the password they have, and signs them in to the tenant.
	Accept(args AcceptArgs) AcceptResponse
	// Sweep takes up the setups that are due, for the server alone; it
	// answers before they are done.
	Sweep(args SweepArgs) SweepResponse
}

// The statuses of an invitation.
const (
	StatusSettingUp = "settingUp"
	StatusFailed    = "failed" // the setup gave up: Error says why
	StatusInvited   = "invited"
	StatusAccepted  = "accepted"
	StatusExpired   = "expired"
	StatusCancelled = "cancelled"
)

// StatusOf is where inv is at now.
func StatusOf(inv identity.Invitation, now time.Time) string {
	switch {
	case inv.RevokedAt != nil:
		return StatusCancelled
	case inv.AcceptedAt != nil:
		return StatusAccepted
	case now.After(inv.ExpiresAt):
		return StatusExpired
	case inv.Setup == identity.InviteSetupFailed:
		return StatusFailed
	case inv.Setup != identity.InviteSetupReady:
		return StatusSettingUp
	}
	return StatusInvited
}

// App is an application that can be installed or offered.
type App struct {
	App         string
	Name        string
	Description string
	Icon        string
	Kind        string
	Requires    []string // a bundle's: the applications it holds
	OfferedAll  bool     // offered to every tenant already
}

type OptionsArgs struct {
	features.ServiceArgs
}

type OptionsResponse struct {
	Common  features.ServiceResponse
	Presets []Preset
	Apps    []App
	Mail    bool
}

type CreateArgs struct {
	features.ServiceArgs
	Email      string
	Name       string
	TenantName string
	Preset     string
	Note       string
	Plan       Plan
	Mail       bool
	Base       string // the workbench's address as the inviter's browser has it
}

type CreateResponse struct {
	Common     features.ServiceResponse
	Invitation identity.Invitation
}

type ListArgs struct {
	features.ServiceArgs
}

// Item is an invitation with its inviter's name.
type Item struct {
	Invitation identity.Invitation
	Plan       Plan
	InvitedBy  string
	Status     string
}

type ListResponse struct {
	Common      features.ServiceResponse
	Invitations []Item
}

type LinkArgs struct {
	features.ServiceArgs
	ID uint64
}

type LinkResponse struct {
	Common features.ServiceResponse
	URL    string
}

type SendArgs struct {
	features.ServiceArgs
	ID uint64
}

type SendResponse struct {
	Common features.ServiceResponse
}

type RetryArgs struct {
	features.ServiceArgs
	ID uint64
}

type RetryResponse struct {
	Common features.ServiceResponse
}

type CancelArgs struct {
	features.ServiceArgs
	ID uint64
}

type CancelResponse struct {
	Common features.ServiceResponse
	// TenantKept tells that someone else is in the tenant, so it was not
	// deleted.
	TenantKept bool
}

type LookArgs struct {
	features.ServiceArgs
	Token string
}

type LookResponse struct {
	Common     features.ServiceResponse
	Email      string
	Name       string
	TenantName string
	InvitedBy  string
	FirstStep  string
	Ready      bool // the tenant is set up
	// Username is the account of someone who has a password already: they
	// accept with it.
	Username string
	// Personal: the link leads into a personal side, where People are. Me is
	// the caller's username, who may join as they are, and MyAddress tells
	// that they have a private address already.
	Personal  bool
	People    []string
	Me        string
	MyAddress bool
	// SameAddress: Email is the address of Me's account, so that joining
	// needs AcceptArgs.Mine.
	SameAddress bool
	SignUp      bool // they signed up themselves
}

// SignUpArgs are a sign-up whose card was taken.
type SignUpArgs struct {
	features.ServiceArgs
	SignUp     uint64
	Email      string // proved to be theirs
	Name       string
	TenantName string
	Preset     string // the kind of tenant, "" for none
	App        string // the bundle that was paid for, "" for none
	Personal   bool   // the tenant is their own, and TenantName is not asked for
	Note       string // what is charged and when, in the email
	Base       string
	Ready      bool
}

type SignUpResponse struct {
	Common     features.ServiceResponse
	Invitation identity.Invitation
	URL        string // where the person goes in
}

type AcceptArgs struct {
	features.ServiceArgs
	Token       string
	Username    string // for someone without a password yet
	DisplayName string
	Password    string
	Visitor     string // who asks, for the limits (rest.Visitor)
	// For a link into a personal side: AsMe joins as the caller, whose
	// Refresh cookie shows that they proved who they are (403
	// confirm_needed), No declines, and Mine is GiveAddressArgs'.
	AsMe    bool
	No      bool
	Mine    bool
	Refresh string
}

type AcceptResponse struct {
	Common     features.ServiceResponse
	Session    identity.Session
	Account    identityservice.Account
	RetryAfter time.Duration // with 429 too_many_attempts
	// Step is what is left, in place of the session, for an account with a
	// second step (forge 88l-2): identityservice.GiveStep.
	Step *identity.Step
	// Joined is the tenant the caller joined as they are: no session began.
	Joined uint64
}

type SweepArgs struct {
	features.ServiceArgs
}

type SweepResponse struct {
	Common features.ServiceResponse
	Taken  int
}
