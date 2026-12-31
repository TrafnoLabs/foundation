package identity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
	"go.yaml.in/yaml/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The license agreement (forge 88n, MultiTenant.md › The license agreement):
// whoever signs in agrees to the server's before they go on, once for each
// version of it. Its words come with the program that runs, so an upgrade
// that brings a new version asks everybody again. Foundation has none.

// Agreement is what people agree to. Version 0 is none, and asks nobody.
type Agreement struct {
	Version int    `yaml:"version"` // raised whenever the words change
	Title   string `yaml:"title"`
	Text    string `yaml:"-"` // Markdown
}

// Hash is the SHA-256 of the words, kept with each yes to them.
func (a Agreement) Hash() string {
	sum := sha256.Sum256([]byte(a.Title + "\n" + a.Text))
	return hex.EncodeToString(sum[:])
}

// ParseAgreement reads a Markdown file that begins with a YAML front matter
// of version and title.
func ParseAgreement(raw []byte) (a Agreement, err error) {
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	rest, ok := bytes.CutPrefix(raw, []byte("---\n"))
	head, text, found := bytes.Cut(rest, []byte("\n---\n"))
	if !ok || !found {
		return a, errors.New("the agreement does not begin with a front matter of version and title")
	}
	if err := yaml.Unmarshal(head, &a); err != nil {
		return Agreement{}, fmt.Errorf("the agreement's front matter: %w", err)
	}
	a.Text = strings.TrimSpace(string(text))
	if a.Version < 0 || a.Version > 0 && (a.Title == "" || a.Text == "") {
		return Agreement{}, errors.New("an agreement needs a version, a title and its words")
	}
	return a, nil
}

var agreement atomic.Pointer[Agreement]

// InstallAgreement sets the server's agreement; one of version 0 takes it
// away.
func InstallAgreement(a Agreement) { agreement.Store(&a) }

// CurrentAgreement is the server's agreement, false while it has none.
func CurrentAgreement() (Agreement, bool) {
	a := agreement.Load()
	if a == nil || a.Version <= 0 {
		return Agreement{}, false
	}
	return *a, true
}

// AgreementAcceptance is somebody's yes to a version. It is never changed,
// and stays when their account is deleted, as proof.
type AgreementAcceptance struct {
	db.Model
	UserID     uint64    `gorm:"uniqueIndex:agreement_user_version;not null"`
	Version    int       `gorm:"uniqueIndex:agreement_user_version;not null"`
	Title      string    `gorm:"not null"`
	Hash       string    `gorm:"not null"` // Agreement.Hash
	AcceptedAt time.Time `gorm:"not null"`
}

// AgreementDue is the agreement user must agree to before they go on, nil
// when there is none or they agreed to this version or a later one, which a
// server that went back a release may find. An account that is not there, as
// in single-user mode, is asked nothing.
func AgreementDue(ctx context.Context, gdb *gorm.DB, user uint64) (*Agreement, error) {
	a, ok := CurrentAgreement()
	if !ok || gdb == nil || user == 0 {
		return nil, nil
	}
	var n int64
	tx := gdb.WithContext(ctx)
	err := tx.Model(&User{}).Where("id = ?", user).
		Where("NOT EXISTS (?)", gdb.Model(&AgreementAcceptance{}).Select("1").Where("user_id = users.id AND version >= ?", a.Version)).Count(&n).Error
	if err != nil || n == 0 {
		return nil, err
	}
	return &a, nil
}

// AcceptAgreement keeps user's yes to a. Said twice, the first stands.
func AcceptAgreement(ctx context.Context, gdb *gorm.DB, user uint64, a Agreement, at time.Time) error {
	return gdb.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).
		Create(&AgreementAcceptance{UserID: user, Version: a.Version, Title: a.Title, Hash: a.Hash(), AcceptedAt: at.UTC()}).Error
}

// AgreementAccepted is when user agreed to version, nil if they have not.
func AgreementAccepted(ctx context.Context, gdb *gorm.DB, user uint64, version int) (*time.Time, error) {
	var row AgreementAcceptance
	err := gdb.WithContext(ctx).Where("user_id = ? AND version = ?", user, version).Limit(1).Find(&row).Error
	if err != nil || row.ID == 0 {
		return nil, err
	}
	return &row.AcceptedAt, nil
}

// NeedsAgreement is the error code of whatever waits for the person's yes.
const NeedsAgreement = "agreement_needed"

// ErrNeedsAgreement is a program working as somebody who has to agree first.
var ErrNeedsAgreement = errors.New("open Axiom in a browser and accept the license agreement first")
