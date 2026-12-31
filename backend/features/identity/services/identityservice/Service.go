package identityservice

import (
	"encoding/json"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/leaving"
)

// Service signs users in and out and keeps their sessions
// (documentation/MultiTenant.md › Built in slice 10). Its operations
// that start a session return it for the handler to put in cookies.
type Service interface {
	// Status is whether sign-in is required and who is signed in.
	Status(args StatusArgs) StatusResponse
	// Agreement is the server's license agreement and when the signed-in
	// person accepted it (forge 88n); none while Version is 0.
	Agreement(args AgreementArgs) AgreementResponse
	// AcceptAgreement keeps the person's yes to the words with Hash. 409
	// agreement_changed when the server's are others by now.
	AcceptAgreement(args AcceptAgreementArgs) AgreementResponse
	// Setup makes the first tenant and administrator, ending single-user
	// mode, and signs them in. 409 setup_done once a user exists.
	Setup(args SetupArgs) SetupResponse
	// Login checks a username and password. An account with a second step
	// gets a Step in place of a session (forge 88l-2).
	Login(args LoginArgs) LoginResponse
	// GiveStep answers a sign-in's second step with a code, and starts the
	// session; for a step that sets one up, the code is the new method's
	// first, and the response has the recovery codes.
	GiveStep(args GiveStepArgs) LoginResponse
	// SetUpStep makes the key of the authenticator app that a step must set
	// up.
	SetUpStep(args SetUpStepArgs) BeginFactorResponse
	// Refresh rotates a refresh token; 401 session_ended means signing in
	// again.
	Refresh(args RefreshArgs) RefreshResponse
	Logout(args LogoutArgs) LogoutResponse
	// SwitchTenant starts a session in another of the user's tenants.
	SwitchTenant(args SwitchTenantArgs) SwitchTenantResponse
	// UpdateAccount changes the user's own name, email or password. A new
	// password ends their other sessions and starts a new one.
	UpdateAccount(args UpdateAccountArgs) UpdateAccountResponse
	// Confirm proves again who the signed-in person is, by their password
	// or a second step, which lets them change how they sign in for
	// identity.ConfirmedFor.
	Confirm(args ConfirmArgs) ConfirmResponse
	// Factors lists the person's methods. The operations that change them
	// answer 403 confirm_needed until Confirm.
	Factors(args FactorsArgs) FactorsResponse
	// BeginFactor makes the key of a new authenticator app, which counts
	// once ConfirmFactor is given its first code.
	BeginFactor(args BeginFactorArgs) BeginFactorResponse
	// ConfirmFactor puts a method in use. The account's first ends every
	// other session of the person, and gives the recovery codes.
	ConfirmFactor(args ConfirmFactorArgs) FactorsResponse
	// AskPasskey makes a question for the browser's authenticator (forge
	// 88l-5): to add a passkey, which needs Confirm first, or to answer a
	// sign-in's second step, Confirm or PasskeySignIn with one. 409
	// no_passkeys on a server without a public address.
	AskPasskey(args AskPasskeyArgs) AskPasskeyResponse
	// AddPasskey puts a new passkey in use, as ConfirmFactor does an app.
	AddPasskey(args AddPasskeyArgs) FactorsResponse
	// PasskeySignIn signs in with a passkey alone, whose device checked the
	// person.
	PasskeySignIn(args PasskeySignInArgs) LoginResponse
	// LoseStep is for somebody whose password was right and who lost their
	// second step and recovery codes (forge 88l-6): they are mailed a link
	// that begins a wait of factors.LostWait, in which the account's person is
	// told each day; 409 no_way_back or lost_stopped.
	LoseStep(args LoseStepArgs) LostResponse
	// Lost says what a mailed link does, begins the wait with it, or stops
	// the wait: with the link in a letter, or as the signed-in person.
	Lost(args LostArgs) LostResponse
	// ReturnLost lets them in after the wait, with the second link and the
	// password, at the step that sets up a new method.
	ReturnLost(args ReturnLostArgs) LoginResponse
	// Leaving is what the signed-in person must settle before they delete
	// their account (forge 88k-9).
	Leaving(args LeavingArgs) LeavingResponse
	// Leave deletes the signed-in person's account, with the tenants in With,
	// which they alone own: it is closed at once and can be brought back for
	// leaving.Wait. 403 confirm_needed until Confirm, 409 settle_first.
	Leave(args LeaveArgs) LeavingResponse
	// LeavingLink says what a mailed link does, deletes the account with it
	// or brings it back.
	LeavingLink(args LeavingLinkArgs) LeavingResponse
	// ComeBack brings a deleted account back with its password, for
	// somebody Login answered with account_closing.
	ComeBack(args ComeBackArgs) ComeBackResponse
	// MailStep mails the code that a step asks for whose method is
	// identity.StepAddress, and gives the address so that its person knows
	// it (forge 79a-3).
	MailStep(args MailStepArgs) MailStepResponse
	// ForgotPassword mails the link to a new password to the private address
	// of the account, if there is one. Its answer is always the same.
	ForgotPassword(args ForgotPasswordArgs) ForgotPasswordResponse
	// NewPassword sets the password that such a link is for, once; signing
	// in comes after it.
	NewPassword(args NewPasswordArgs) NewPasswordResponse
	// PrivateAddress is the signed-in person's address that no business sees
	// (identity.PrivateAddress), and nobody else's.
	PrivateAddress(args PrivateAddressArgs) PrivateAddressResponse
	// GiveAddress mails a code to the address that is to be it, once
	// confirmed (Confirm); ConfirmAddress takes the code.
	GiveAddress(args GiveAddressArgs) PrivateAddressResponse
	ConfirmAddress(args ConfirmAddressArgs) PrivateAddressResponse
	RenameFactor(args RenameFactorArgs) FactorsResponse
	RemoveFactor(args RemoveFactorArgs) FactorsResponse
	// RecoveryCodes makes new recovery codes; the old no longer work.
	RecoveryCodes(args RecoveryCodesArgs) FactorsResponse
}

type AgreementArgs struct {
	features.ServiceArgs
}

type AcceptAgreementArgs struct {
	features.ServiceArgs
	Version int
	Hash    string // identity.Agreement.Hash of the words they were shown
}

type AgreementResponse struct {
	Common     features.ServiceResponse
	Agreement  identity.Agreement
	AcceptedAt *time.Time
}

// Browser is what signs in: Device is the token of its cookie that tells it
// from others, "" before it has one, and Name what it calls itself.
type Browser struct {
	Device string
	Name   string
}

type MailStepArgs struct {
	features.ServiceArgs
	ID string
}

type MailStepResponse struct {
	Common  features.ServiceResponse
	Address string // enough of it to know it by
}

type ForgotPasswordArgs struct {
	features.ServiceArgs
	Username string
	Visitor  string // who asks (rest.Visitor)
}

type ForgotPasswordResponse struct {
	Common     features.ServiceResponse
	RetryAfter time.Duration
}

type NewPasswordArgs struct {
	features.ServiceArgs
	Token    string // after the # of the mailed link
	Password string
}

type NewPasswordResponse struct {
	Common features.ServiceResponse
}

type PrivateAddressArgs struct {
	features.ServiceArgs
}

// PrivateAddressResponse is the person's private address, "" while there is
// none, and the one that waits for its code.
type PrivateAddressResponse struct {
	Common  features.ServiceResponse
	Address string
	Since   *time.Time
	Pending string
}

type GiveAddressArgs struct {
	features.ServiceArgs
	Address string
	// Mine: nobody but the person reads the account's own address, which
	// Address is.
	Mine  bool
	Token string // the refresh cookie
}

type ConfirmAddressArgs struct {
	features.ServiceArgs
	Code string
}

// GiveStepArgs answers the step ID with a Code of the Method
// (identity.FactorApp, FactorRecovery), or a Passkey (FactorPasskey).
type GiveStepArgs struct {
	features.ServiceArgs
	ID      string
	Method  string
	Code    string
	Passkey PasskeyAnswer
	// FactorID and Name are the method being set up, for a step that does.
	FactorID uint64
	Name     string
	Visitor  string // who asks (rest.Visitor)
	Browser  Browser
}

type SetUpStepArgs struct {
	features.ServiceArgs
	ID string
}

// PasskeyAnswer is what an authenticator said to the question ID of
// AskPasskey, as the browser gives it, on a page of Origin (the request's
// Origin header, which counts on localhost alone).
type PasskeyAnswer struct {
	ID     string
	Answer json.RawMessage
	Origin string
}

// What AskPasskey asks for.
const (
	PasskeyToAdd     = "add"
	PasskeyToStep    = "step"    // the sign-in StepID's second step
	PasskeyToConfirm = "confirm" // who is signed in, for Confirm
	PasskeyToSignIn  = "sign-in"
)

type AskPasskeyArgs struct {
	features.ServiceArgs
	For    string
	StepID string
	Token  string // the refresh cookie
	Origin string
}

type AskPasskeyResponse struct {
	Common  features.ServiceResponse
	ID      string
	Options json.RawMessage // for navigator.credentials, as JSON
}

type AddPasskeyArgs struct {
	features.ServiceArgs
	Token   string // the refresh cookie
	Name    string
	Passkey PasskeyAnswer
}

type LoseStepArgs struct {
	features.ServiceArgs
	StepID string
}

// What Lost does.
const (
	LostLook  = "look"
	LostStart = "start"
	LostStop  = "stop" // with a letter's link, or no Token as the person signed in
)

type LostArgs struct {
	features.ServiceArgs
	Token string // after the # of a mailed link
	Do    string
}

type LostResponse struct {
	Common features.ServiceResponse
	Does   string     // what the link does (factors.LinkStarts and so on)
	Until  *time.Time // when the wait ends
	// Username is whose password the link changes (LostSetsPassword).
	Username string
}

type ReturnLostArgs struct {
	features.ServiceArgs
	Token    string
	Password string
	Visitor  string // who asks (rest.Visitor)
}

type PasskeySignInArgs struct {
	features.ServiceArgs
	Passkey  PasskeyAnswer
	TenantID uint64 // optional: where to start
	Visitor  string // who asks (rest.Visitor)
	Browser  Browser
}

// ConfirmArgs has either the Password, or a Method and its Code or Passkey.
type ConfirmArgs struct {
	features.ServiceArgs
	Passkey  PasskeyAnswer
	Password string
	Method   string
	Code     string
	Token    string // the refresh cookie, whose session is confirmed
	Visitor  string // who asks, for the limits (rest.Visitor)
}

type ConfirmResponse struct {
	Common     features.ServiceResponse
	RetryAfter time.Duration
}

type FactorsArgs struct {
	features.ServiceArgs
	Token string // the refresh cookie
}

// FactorsResponse is the person's methods. Session is set when it replaces
// the browser's, and Codes, once, when recovery codes were made.
type FactorsResponse struct {
	Common    features.ServiceResponse
	Factors   []identity.Factor
	CodesLeft int
	// Confirmed: they may change them now.
	Confirmed bool
	Codes     []string
	Session   *identity.Session
	// Needed: they must have one before Axiom keeps a password or key of
	// another service for them, and have none.
	Needed bool
	// Kept is what Axiom keeps for them that needs one, in words, and
	// AskedFrom when signing in asks them to set one up because of it.
	Kept      []string
	AskedFrom *time.Time
	// AskedBy are their tenants that ask for it (forge 88l-6).
	AskedBy []TenantAsk
}

// TenantAsk is a tenant that asks for two-factor sign-in from a day on.
type TenantAsk struct {
	Name string
	From time.Time
}

type BeginFactorArgs struct {
	features.ServiceArgs
	Token string // the refresh cookie
}

// BeginFactorResponse is an authenticator app's key, given once: as text,
// and as what the picture to scan says.
type BeginFactorResponse struct {
	Common   features.ServiceResponse
	FactorID uint64
	Key      string
	URI      string
}

type ConfirmFactorArgs struct {
	features.ServiceArgs
	Token    string // the refresh cookie
	FactorID uint64
	Name     string
	Code     string
}

type RenameFactorArgs struct {
	features.ServiceArgs
	Token    string // the refresh cookie
	FactorID uint64
	Name     string
}

type RemoveFactorArgs struct {
	features.ServiceArgs
	Token    string // the refresh cookie
	FactorID uint64
}

type RecoveryCodesArgs struct {
	features.ServiceArgs
	Token string // the refresh cookie
}

// Account is the signed-in user and the tenants they may switch to.
type Account struct {
	User     identity.User
	TenantID uint64
	Tenants  []identity.Tenant
	// LostUntil is when somebody gets into the account without its second
	// step, unless the person stops it (forge 88l-6).
	LostUntil *time.Time
	// Asks is how many questions about personal sides wait for them (79a-1).
	Asks int
	// Agreement is what the person must accept before they go on (88n).
	Agreement *identity.Agreement
}

type StatusArgs struct {
	features.ServiceArgs
}

type StatusResponse struct {
	Common features.ServiceResponse
	// SingleUser: no user exists yet, so everyone is the implicit
	// administrator and setup is available.
	SingleUser bool
	SignedIn   bool
	Account    *Account // when a user is signed in
	// PasskeyHost is the host whose pages may use passkeys; none when empty.
	PasskeyHost string
}

type SetupArgs struct {
	features.ServiceArgs
	TenantName  string
	Username    string
	DisplayName string
	Email       string
	Password    string
}

type SetupResponse struct {
	Common  features.ServiceResponse
	Session identity.Session
	Account Account
}

type LoginArgs struct {
	features.ServiceArgs
	Username string
	Password string
	TenantID uint64 // optional: where to start
	Visitor  string // who asks, for the limits (rest.Visitor)
	Browser  Browser
}

// LoginResponse is 401 bad_credentials for a wrong username or password,
// 403 account_disabled, 403 no_tenant for a user in no tenant, and 429
// too_many_attempts with how long to wait (features/identity/limits). With
// a Step there is no session yet: GiveStep comes next, which answers 401
// step_ended when signing in must start again, and 403 wrong_code or
// codes_stopped.
type LoginResponse struct {
	Common     features.ServiceResponse
	Session    identity.Session
	Account    Account
	RetryAfter time.Duration
	Step       *identity.Step
	Codes      []string // the recovery codes, once, after setting up
	// Elsewhere are the person's tenants they may enter without setting one
	// up, when a tenant is why Step asks (forge 88l-6).
	Elsewhere []identity.Tenant
	// Device is what the browser keeps to be known again, when it changed.
	Device string
}

type RefreshArgs struct {
	features.ServiceArgs
	Token   string // the refresh cookie
	Visitor string // who asks (rest.Visitor)
}

type RefreshResponse struct {
	Common  features.ServiceResponse
	Session identity.Session
	// LostUntil is as in Account, so that every place signed in learns of it.
	LostUntil *time.Time
}

type LogoutArgs struct {
	features.ServiceArgs
	Token string // the refresh cookie, if any
}

type LogoutResponse struct {
	Common features.ServiceResponse
}

type SwitchTenantArgs struct {
	features.ServiceArgs
	TenantID uint64
	Token    string // the refresh cookie, whose session ends
	Browser  Browser
}

// SwitchTenantResponse is 404 tenant_not_found unless the user is a member.
type SwitchTenantResponse struct {
	Common  features.ServiceResponse
	Session identity.Session
	Account Account
	// Device is what the browser keeps to be known again, when it changed.
	Device string
}

// UpdateAccountArgs changes what is set. A new password needs the current
// one.
type UpdateAccountArgs struct {
	features.ServiceArgs
	DisplayName     *string
	Email           *string
	CurrentPassword string
	NewPassword     string
	Token           string // the refresh cookie: another Email needs it confirmed
	Visitor         string // who asks, for the limits (rest.Visitor)
}

// UpdateAccountResponse has a Session only when the password changed, and
// RetryAfter with 429 too_many_attempts.
type UpdateAccountResponse struct {
	RetryAfter time.Duration
	Common     features.ServiceResponse
	Account    Account
	Session    *identity.Session
}

type LeavingArgs struct {
	features.ServiceArgs
}

type LeaveArgs struct {
	features.ServiceArgs
	Session string   // the refresh cookie, whose session was confirmed
	With    []uint64 // the tenants deleted together with the account
}

// What LeavingLink does.
const (
	LeavingLook    = "look"
	LeavingConfirm = "confirm"
	LeavingUndo    = "undo"
)

type LeavingLinkArgs struct {
	features.ServiceArgs
	Token string // after the # of a mailed link
	Do    string
	With  []uint64 // for LeavingConfirm, as in LeaveArgs
}

type LeavingResponse struct {
	Common features.ServiceResponse
	Does   string     // what the link does (leaving.LinkConfirms, LinkUndoes)
	Until  *time.Time // when the link, or changing their mind, is over
	Name   string     // whose account a link is about
	Guest  bool       // a guest's, who signs in on the guest host
	Settle leaving.Settle
}

type ComeBackArgs struct {
	features.ServiceArgs
	Username string
	Password string
	Visitor  string // who asks (rest.Visitor)
}

type ComeBackResponse struct {
	Common     features.ServiceResponse
	RetryAfter time.Duration
}
