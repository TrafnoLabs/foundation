package identity

import (
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
	"gorm.io/gorm"
)

// A person's private address (forge 79a-3, MultiTenant.md › Built in forge
// 79a-3): a mailbox that no business has a hand in, beside the address of
// the account, which their tenants know. It is a table of its own, so that
// whatever reads a User cannot give it away, and only its person ever gets
// it. What gets somebody back into the account is mailed there once it is
// confirmed, and what a personal side has to tell.

// PrivateAddress is a person's, and the code that waits to confirm one.
type PrivateAddress struct {
	db.Model
	UserID uint64 `gorm:"uniqueIndex;not null"`
	// Address is the confirmed one, "" while there is none, and Since when.
	Address string `gorm:"not null;default:''"`
	Since   *time.Time
	// Pending is the address a code was mailed to, Code that code, sealed.
	Pending   string `gorm:"not null;default:''"`
	Code      string `gorm:"not null;default:''"`
	CodeUntil *time.Time
	Wrong     int `gorm:"not null;default:0"`
	// Mailed counts the codes mailed since MailedFrom, for the limit.
	Mailed     int `gorm:"not null;default:0"`
	MailedFrom *time.Time
	// ResetHash is the mailed link's that sets a new password, until
	// ResetUntil.
	ResetHash  string `gorm:"index;not null;default:''"`
	ResetUntil *time.Time
}

// KnownDevice is a browser somebody opened a personal side with: only the
// hash of what its cookie holds.
type KnownDevice struct {
	db.Model
	UserID uint64 `gorm:"index;not null"`
	Hash   string `gorm:"uniqueIndex;not null"`
	SeenAt time.Time
}

// PrivateAddressOf is user's row; its Address is "" when none is confirmed.
func PrivateAddressOf(tx *gorm.DB, user uint64) (row PrivateAddress, err error) {
	if user != 0 {
		err = tx.Where("user_id = ?", user).Limit(1).Find(&row).Error
	}
	return row, err
}

// HasAccount tells whether an account in use has the address, as its own or
// as its private one. Only who proved that they read it is told.
func HasAccount(tx *gorm.DB, address string) (bool, error) {
	var n int64
	fresh := func() *gorm.DB { return tx.Session(&gorm.Session{NewDB: true}) }
	err := fresh().Model(&User{}).Where("disabled = ? AND (LOWER(email) = ? OR id IN (?))", false, strings.ToLower(address),
		fresh().Model(&PrivateAddress{}).Select("user_id").Where("LOWER(address) = ?", strings.ToLower(address))).Count(&n).Error
	return n > 0, err
}

// NeedsAddress refuses somebody who has confirmed no private address: a
// personal side has nowhere else to tell them something.
func NeedsAddress(tx *gorm.DB, user uint64) error {
	row, err := PrivateAddressOf(tx, user)
	if err == nil && row.Address == "" {
		err = Refuse("needs_address", "Give a private email address first, one that no business can read")
	}
	return err
}

// MaskAddress is enough of an address for its person to know it by.
func MaskAddress(address string) string {
	name, host, ok := strings.Cut(address, "@")
	if !ok || name == "" {
		return ""
	}
	return string([]rune(name)[:1]) + "…@" + host
}

// ProveAddress makes the next sign-in ask for a code from user's private
// address, inside tx: somebody else changed how the account signs in, and
// whoever signs in reaches their personal side. It does nothing to whoever
// has no private address or is in no personal side.
func ProveAddress(tx *gorm.DB, user uint64) error {
	fresh := func() *gorm.DB { return tx.Session(&gorm.Session{NewDB: true}) }
	row, err := PrivateAddressOf(fresh(), user)
	if err != nil || row.Address == "" {
		return err
	}
	return fresh().Model(&User{}).Where("id = ? AND id IN (?)", user,
		fresh().Model(&Membership{}).Select("memberships.user_id").Joins("JOIN tenants ON tenants.id = memberships.tenant_id").
			Where("memberships.kind = ? AND tenants.kind = ?", KindMember, TenantPersonal)).UpdateColumn("prove_address", true).Error
}
