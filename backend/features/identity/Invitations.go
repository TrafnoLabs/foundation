package identity

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
	"gorm.io/gorm"
)

// InviteLifetime is how long an invitation's link works after it was made
// or last sent (forge 88g).
const InviteLifetime = 14 * 24 * time.Hour

// How far the setup of an invitation's tenant is.
const (
	InviteSetupWaiting = "waiting" // a sign-up's, until what was paid for is the tenant's (forge 88k-3)
	InviteSetupPending = "pending" // due at NextAt
	InviteSetupRunning = "running" // held until LeaseUntil
	InviteSetupReady   = "ready"
	InviteSetupFailed  = "failed" // after its last attempt
)

// Password hashes nobody's password matches: a guest's (forge 26j-4a) and
// an invited person's before they accept (forge 88g).
const (
	NoPasswordGuest   = "!guest"
	NoPasswordInvited = "!invited"
)

// HasPassword tells whether u ever chose a password.
func HasPassword(u User) bool { return strings.HasPrefix(u.PasswordHash, "$") }

// Invitation is a person invited by email to a tenant made for them
// (forge 88g). The tenant, their account and its Owner grant are made with
// it; its setup installs applications and pins favorites, then mails the
// link they accept with.
type Invitation struct {
	db.Model
	Email      string `gorm:"index;not null"` // lower case
	Name       string
	TenantName string
	Preset     string // the preset the form was filled from, "" for none
	Note       string // the inviter's words, in the email
	TenantID   uint64 `gorm:"index"`
	UserID     uint64 `gorm:"index"`
	InvitedBy  uint64
	Plan       string // what the setup does, JSON (invitationservice.Plan)
	Base       string // the workbench's address, for the link
	Nonce      string `gorm:"not null"` // what the link's signature covers
	Mail       bool   // mail the link once the tenant is ready
	NewUser    bool   // the account was made for this invitation
	Guest      bool   // the person was a guest with no password
	ExpiresAt  time.Time
	AcceptedAt *time.Time
	RevokedAt  *time.Time

	Setup      string `gorm:"index;not null"`
	Step       string // what the setup is doing
	Attempts   int
	NextAt     time.Time
	LeaseUntil time.Time
	Error      string
	MailedAt   *time.Time
	MailError  string
	// SignUpID is the public sign-up it was made for, which nobody invited
	// (forge 88k-3).
	SignUpID *uint64 `gorm:"uniqueIndex"`
	// Personal tells that the tenant is the person's own (forge 79a-1), whose
	// name nobody else is told, TenantName included.
	Personal bool `gorm:"not null;default:false"`
}

// NewNonce is a random value for a link's signature.
func NewNonce() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *Signer) inviteMAC(id uint64, nonce string) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte("invitation:" + strconv.FormatUint(id, 10) + ":" + nonce))
	return m.Sum(nil)
}

// InviteToken is an invitation's link's token: its id, signed with its
// nonce. It is the same each time, so the link can be sent again.
func (s *Signer) InviteToken(inv Invitation) string {
	return strconv.FormatUint(inv.ID, 36) + "." + base64.RawURLEncoding.EncodeToString(s.inviteMAC(inv.ID, inv.Nonce))
}

// InviteID is the invitation a token names; IsInvite then checks it.
func InviteID(token string) (uint64, bool) {
	id, _, ok := strings.Cut(token, ".")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(id, 36, 64)
	return n, err == nil
}

// IsInvite tells whether token is inv's.
func (s *Signer) IsInvite(token string, inv Invitation) bool {
	_, mac, _ := strings.Cut(token, ".")
	got, err := base64.RawURLEncoding.DecodeString(mac)
	return err == nil && inv.Nonce != "" && hmac.Equal(got, s.inviteMAC(inv.ID, inv.Nonce))
}

// TenantsOf are the tenants a user is a member of, by name; a guest
// membership does not count.
func TenantsOf(tx *gorm.DB, user uint64) ([]Tenant, error) {
	var tenants []Tenant
	err := tx.Joins("JOIN memberships ON memberships.tenant_id = tenants.id").
		Where("memberships.user_id = ? AND memberships.kind <> ?", user, KindGuest).Order("tenants.name").Find(&tenants).Error
	return tenants, err
}

// TenantLister is TenantsOf for a feature that holds no database.
func TenantLister(gdb *gorm.DB) func(ctx context.Context, user uint64) ([]Tenant, error) {
	return func(ctx context.Context, user uint64) ([]Tenant, error) { return TenantsOf(gdb.WithContext(ctx), user) }
}
