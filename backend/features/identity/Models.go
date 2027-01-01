// Package identity is who uses Foundation: tenants, users and their
// memberships, local sign-in with argon2id passwords, and sessions as a
// short-lived JWT plus a rotating refresh token
// (documentation/MultiTenant.md › Built in slice 10). Its tables live
// in the application database, which spans tenants.
package identity

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
)

// Tenant is an organisation or workspace. The first one, made by setup,
// has the reserved ID features.LocalTenantID, so rows written in
// single-user mode stay its own.
type Tenant struct {
	db.Model
	Name string `gorm:"not null"`
	// SecondFactor is whom the tenant asks for two-factor sign-in (forge
	// 88l-6, TenantAsks.go), and SecondFactorSince when it began to.
	SecondFactor      string `gorm:"not null;default:''"`
	SecondFactorSince *time.Time
	// Kind is empty for a business's tenant, or TenantPersonal (forge 79a-1,
	// Personal.go), and PersonalOf the person whose side a personal one is,
	// 0 for any other. Each person has at most one.
	Kind       string `gorm:"not null;default:''"`
	PersonalOf uint64 `gorm:"not null;default:0;uniqueIndex:tenant_personal_of,where:personal_of <> 0"`
	// ClosesAt is when a personal one closes, once its person said so while
	// others are in it (forge 79a-4, Parting.go).
	ClosesAt *time.Time
	// Sponsors tells that its members have what a paid seat includes without
	// anybody paying, which a Super Administrator says (forge 79b-2).
	Sponsors bool `gorm:"not null;default:false"`
	// KeepsIn tells that nothing may be copied out of a business's tenant into
	// another (Copy to…, forge 79c-3), which its Owner decides. A personal one
	// never does.
	KeepsIn bool `gorm:"not null;default:false"`
}

// User is a person who signs in. The first one, made by setup, has the
// reserved ID features.LocalUserID and holds Super Administrator.
type User struct {
	db.Model
	Username     string `gorm:"uniqueIndex;not null"` // lower case
	DisplayName  string
	Email        string
	PasswordHash string `gorm:"not null"` // argon2id, in PHC form
	// SuperAdmin tells whether the user holds Super Administrator on the
	// application: not a column but read from the grants (MarkSuperAdmins),
	// which replaced slice 10's administrator flag (RBAC question 7).
	SuperAdmin bool `gorm:"-"`
	Disabled   bool
	// LastTenantID is the tenant the user last worked in, where sign-in
	// starts.
	LastTenantID uint64
	// PolicyVersion goes up whenever what the user may do changes; tokens
	// carry it (MultiTenant.md › Identity).
	PolicyVersion int
	// SignInMethod is how the person signs in as a guest (forge 68b-2):
	// empty until they choose, code, or password. Codes always work.
	SignInMethod string `gorm:"not null;default:''"`
	// CodeSignIns counts their guest sign-ins by code; after the second,
	// the guest client asks once how they want to sign in.
	CodeSignIns int `gorm:"not null;default:0"`
	// AskMethodAfter is when to ask again after *Ask me later*.
	AskMethodAfter *time.Time
	// PersonalOfferedAt is when they answered that they may have a personal
	// tenant (forge 79b-2, Sponsor.go); they are told once.
	PersonalOfferedAt *time.Time
	// Avatar is the picture shown beside the name in every tenant (forge
	// 68d-2), a small image as a data URL; empty shows initials.
	Avatar string `gorm:"not null;default:''"`
	// Zone is the person's time zone (an IANA name, from the browser).
	Zone string `gorm:"not null;default:''"`
	// Digest is how often a guest is mailed the mentions and replies they
	// have not seen (forge 68d-2, Tony 2026-12-12): hourly, daily (the
	// default), weekly or off; empty is daily.
	Digest string `gorm:"not null;default:'daily'"`
	// DigestDay is a weekly digest's day, 0 Sunday to 6 Saturday (1).
	DigestDay int `gorm:"not null;default:1"`
	// SignedOutBefore ends every session whose token was made before it, in
	// milliseconds since 1970 (forge 88l-2, SignOutEverywhere).
	SignedOutBefore int64 `gorm:"not null;default:0"`
	// WrongCodes counts the second steps failed in a row (forge 88l-2).
	WrongCodes int `gorm:"not null;default:0"`
	// MustSetUp makes setting up a second step part of the next sign-in
	// (forge 88l-2: after an administrator's reset).
	MustSetUp bool `gorm:"not null;default:false"`
	// SecretsNoticeAt is when somebody who keeps secrets without a second
	// step was told that signing in will ask for one (forge 88l-4).
	SecretsNoticeAt *time.Time
	// EmailSince is when Email became the account's (forge 88l-6); nil when
	// it is as old as the account.
	EmailSince *time.Time
	// ProveAddress makes signing in ask for a code mailed to the private
	// address, unless a second step is given (forge 79a-3, ProveAddress).
	ProveAddress bool `gorm:"not null;default:false"`
}

// The guest sign-in methods (forge 68b-2).
const (
	SignInCode     = "code"
	SignInPassword = "password"
)

// Membership puts a user in a tenant. What they may do there comes from
// their role grants (features/authz).
type Membership struct {
	db.Model
	TenantID uint64 `gorm:"uniqueIndex:membership;not null"`
	UserID   uint64 `gorm:"uniqueIndex:membership;index;not null"`
	// Kind is member (empty, as before forge 26j-4a) or guest: a person
	// the tenant added who never signs in there, yet holds roles and is
	// the principal of the bot runs they start (Guests.go).
	Kind string `gorm:"not null;default:''"`
	// Via is space for a guest whose only access is space membership
	// (forge 68c-2): such guests count against the tenant's space guests
	// allowance, not the cap on other guests. It is share for one whom
	// something was shared with by email (forge 83d-1), and nothing else.
	Via string `gorm:"not null;default:''"`
}

// The kinds of membership (forge 26j-4a).
const (
	KindMember = ""
	KindGuest  = "guest"
	// KindHelper is someone helping the tenant for a while (forge 77b-4,
	// Help.go): they sign in to it, and are not one of its members.
	KindHelper = "helper"
	// ViaSpace marks a guest who joined a space (forge 68c-2).
	ViaSpace = "space"
	// ViaShare marks a guest somebody shared a thing of an app with
	// (forge 83d-1): they are a guest for as long as anything is shared.
	ViaShare = "share"
)

// RefreshToken is a session's refresh token, stored only as its SHA-256.
// Each use replaces it with a new one of the same Family; using a replaced
// one again (after a short grace) revokes the whole family.
type RefreshToken struct {
	db.Model
	Hash       string `gorm:"uniqueIndex;not null"`
	Family     uint64 `gorm:"index;not null"`
	UserID     uint64 `gorm:"index;not null"`
	TenantID   uint64 `gorm:"not null"`
	ExpiresAt  time.Time
	RevokedAt  *time.Time
	ReplacedAt *time.Time // when it was rotated, for the grace period
	// ConfirmedAt is when the person last proved in this session's family
	// who they are (forge 88l-2, Sessions.Confirmed).
	ConfirmedAt *time.Time
}

// Factor is a method of an account's second step (forge 88l-2). It counts
// once ConfirmedAt is set.
type Factor struct {
	db.Model
	UserID uint64 `gorm:"index;not null"`
	Kind   string `gorm:"not null"` // FactorApp, FactorPasskey
	Name   string `gorm:"not null;default:''"`
	// Sealed is an authenticator app's secret, sealed by config.Cipher as
	// the signing key is.
	Sealed string `gorm:"not null;default:''"`
	// LastStep is the time step of the last code taken, so that each code
	// works once.
	LastStep int64 `gorm:"not null;default:0"`
	// CredentialID, Credential and Synced are a passkey's (forge 88l-5):
	// what finds it, its public key and count (passkey.Key), and whether
	// the person's other devices have it too.
	CredentialID string `gorm:"index;not null;default:''"`
	Credential   string `gorm:"not null;default:''"`
	Synced       bool   `gorm:"not null;default:false"`
	ConfirmedAt  *time.Time
	LastUsedAt   *time.Time
}

// The methods of a second step.
const (
	FactorApp      = "app"      // an authenticator app's codes
	FactorPasskey  = "passkey"  // a passkey or security key (forge 88l-5)
	FactorRecovery = "recovery" // a recovery code: beside another, never alone
)

// RecoveryCode is one of an account's codes for a lost method (forge
// 88l-2), stored only as its hash. Each works once.
type RecoveryCode struct {
	db.Model
	UserID uint64 `gorm:"index;not null"`
	Hash   string `gorm:"uniqueIndex;not null"`
	UsedAt *time.Time
}

// SignInStep is a sign-in whose password was right and that waits for its
// second step (forge 88l-2), stored under its id's hash and deleted when it
// is taken.
type SignInStep struct {
	db.Model
	Hash     string `gorm:"uniqueIndex;not null"`
	UserID   uint64 `gorm:"index;not null"`
	TenantID uint64 `gorm:"not null"`
	// SetUp: the account has no method, and must set one up to go on.
	SetUp     bool `gorm:"not null;default:false"`
	Wrong     int  `gorm:"not null;default:0"`
	ExpiresAt time.Time
	// Address: a code from the private address is what it asks for.
	Address bool `gorm:"not null;default:false"`
}

// SpentQuestion is a question to a passkey that was answered (forge
// 88l-5), kept as its hash until it would have expired, so that no answer
// counts twice.
type SpentQuestion struct {
	db.Model
	Hash      string `gorm:"uniqueIndex;not null"`
	ExpiresAt time.Time
}

// LostFactor is somebody getting back in to their account without its
// second step (forge 88l-6, factors.Keeper.Lose); each account has at most
// one.
type LostFactor struct {
	db.Model
	UserID  uint64 `gorm:"uniqueIndex;not null"`
	Address string `gorm:"not null"` // where its letters go
	// Hash is the last mailed link's, and MailedAt when it was mailed.
	Hash     string `gorm:"index;not null;default:''"`
	MailedAt time.Time
	// OpensAt is when the wait ends; nil until the first link is used.
	OpensAt *time.Time
	// TellAt is when the person is told next.
	TellAt *time.Time `gorm:"index"`
	// StoppedAt: the person said that it was not them. It stays until the
	// password changes.
	StoppedAt *time.Time
}

// SigningKey is the key tokens are signed with, sealed by config.Cipher,
// whose key is Vault's server/db-key when the server uses Vault
// (Secrets.md). There is one row.
type SigningKey struct {
	db.Model
	Sealed string `gorm:"not null"`
}

// Models are identity's tables, for the application database.
func Models() []any {
	return []any{&Tenant{}, &User{}, &Membership{}, &RefreshToken{}, &SigningKey{}, &Invitation{}, &SignUp{}, &SignUpClaim{}, &Help{}, &Factor{}, &RecoveryCode{}, &SignInStep{}, &SpentQuestion{}, &LostFactor{}, &ConnectedProgram{}, &ConnectedProgramToken{}, &ProgramNote{}, &PersonalAsk{}, &PrivateAddress{}, &KnownDevice{}, &Removal{}, &Export{}, &Suspension{}, &PageReport{}, &BusyShare{}, &AgreementAcceptance{}}
}

// The guest digest's frequencies (forge 68d-2).
const (
	DigestHourly = "hourly"
	DigestDaily  = "daily"
	DigestWeekly = "weekly"
	DigestOff    = "off"
)

// DigestOf is u's digest frequency, daily when unset.
func DigestOf(u User) string {
	switch u.Digest {
	case DigestHourly, DigestWeekly, DigestOff:
		return u.Digest
	}
	return DigestDaily
}
