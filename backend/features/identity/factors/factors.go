// Package factors is the methods of an account's second step (forge
// 88l-2, documentation/MultiTenant.md › Two-factor sign-in): setting them
// up, checking what a person answers with, and the recovery codes beside
// them. When a step is asked is identity.Sessions.Begin.
package factors

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/totp"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"gorm.io/gorm"
)

var log = logging.In("identity").Tags("factors")

const (
	// Issuer is who the codes are for, as an authenticator app lists them.
	Issuer = "Axiom"
	// Most is how many methods one account may have.
	Most = 10
	// recoveryCodes is how many recovery codes are made at once, each of
	// recoveryBytes random bytes.
	recoveryCodes = 10
	recoveryBytes = 10
	// tellAfter is the wrong code in a row the person is told of, since
	// whoever types it has their password.
	tellAfter = 5
	// stopAfter is how many wrong codes in a row stop an account's app
	// codes, until a recovery code or an administrator's reset.
	stopAfter = 50
	longName  = 60
)

var (
	ErrUnknown  = errors.New("there is no such method")
	ErrWrong    = errors.New("the code is wrong")
	ErrStopped  = errors.New("too many wrong codes in a row")
	ErrTooMany  = errors.New("the account has as many methods as it may")
	ErrNoMethod = errors.New("two-factor sign-in is off")
	ErrLongName = errors.New("the name is too long")
)

// Keeper keeps the methods in the application database.
type Keeper struct {
	DB     *gorm.DB
	Cipher *config.Cipher
	Now    func() time.Time // time.Now when nil
	// Tell sends the person a notice about their account; the installed one
	// (Install) when nil.
	Tell func(ctx context.Context, u identity.User, n Notice)
	// Mail sends a letter to the account's address; the installed one
	// (InstallMail) when nil.
	Mail func(ctx context.Context, l Letter) error
}

func (k Keeper) now() time.Time {
	if k.Now != nil {
		return k.Now()
	}
	return time.Now()
}

// sealedAs is the path a method's secret is sealed under.
func sealedAs(f identity.Factor) string { return "factor/" + strconv.FormatUint(f.ID, 10) }

// Reseal seals the methods' secrets with to in place of from, leaving
// those that open with to alone (secrets.Reseal).
func Reseal(tx *gorm.DB, from, to *config.Cipher) (resealed int, err error) {
	var rows []identity.Factor
	if err := tx.Where("sealed <> ''").Find(&rows).Error; err != nil {
		return 0, err
	}
	for _, f := range rows {
		if _, err := to.Decrypt("identity", sealedAs(f), f.Sealed); err == nil {
			continue
		}
		plain, err := from.Decrypt("identity", sealedAs(f), f.Sealed)
		if err != nil {
			return resealed, log.With("factorId", f.ID).Wrap(err)
		}
		sealed, err := to.Encrypt("identity", sealedAs(f), plain)
		if err != nil {
			return resealed, err
		}
		if err := tx.Model(&identity.Factor{}).Where("id = ?", f.ID).Update("sealed", sealed).Error; err != nil {
			return resealed, err
		}
		resealed++
	}
	return resealed, nil
}

// List is the user's methods in use, oldest first, and how many recovery
// codes are left.
func (k Keeper) List(ctx context.Context, user uint64) (methods []identity.Factor, left int, err error) {
	tx := k.DB.WithContext(ctx)
	if err := tx.Where("user_id = ? AND confirmed_at IS NOT NULL", user).Order("id").Find(&methods).Error; err != nil {
		return nil, 0, err
	}
	var n int64
	err = tx.Model(&identity.RecoveryCode{}).Where("user_id = ? AND used_at IS NULL", user).Count(&n).Error
	return methods, int(n), err
}

// Pending is an authenticator app being set up: its key, once, as text and
// as what the picture says.
type Pending struct {
	ID  uint64
	Key string
	URI string
}

// BeginApp makes a key for an authenticator app, which counts once Confirm
// is given its first code. One begun before and not finished is forgotten.
func (k Keeper) BeginApp(ctx context.Context, u identity.User) (out Pending, err error) {
	key, err := totp.NewKey()
	if err != nil {
		return out, err
	}
	err = k.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ? AND kind = ? AND confirmed_at IS NULL", u.ID, identity.FactorApp).Delete(&identity.Factor{}).Error; err != nil {
			return err
		}
		if err := room(tx, u.ID); err != nil {
			return err
		}
		f := identity.Factor{UserID: u.ID, Kind: identity.FactorApp}
		if err := tx.Create(&f).Error; err != nil {
			return err
		}
		sealed, err := k.Cipher.Encrypt("identity", sealedAs(f), key)
		if err != nil {
			return err
		}
		out = Pending{ID: f.ID, Key: key, URI: totp.URI(Issuer, u.Username, key)}
		return tx.Model(&f).Update("sealed", sealed).Error
	})
	return out, err
}

func room(tx *gorm.DB, user uint64) error {
	var n int64
	if err := tx.Model(&identity.Factor{}).Where("user_id = ?", user).Count(&n).Error; err != nil {
		return err
	}
	if n >= Most {
		return ErrTooMany
	}
	return nil
}

// Confirm puts a method in use, given its first code, inside the caller's
// transaction, which holds the user (identity.LockUser). For the account's
// first it gives the recovery codes, and the caller ends the other
// sessions.
func (k Keeper) Confirm(tx *gorm.DB, u identity.User, id uint64, name, code string) (f identity.Factor, codes []string, err error) {
	if err := tx.Where("id = ? AND user_id = ? AND kind = ? AND confirmed_at IS NULL", id, u.ID, identity.FactorApp).Limit(1).Find(&f).Error; err != nil {
		return f, nil, err
	}
	if f.ID == 0 {
		return f, nil, ErrUnknown
	}
	if name, err = nameOf(name, "Authenticator app"); err != nil {
		return f, nil, err
	}
	key, err := k.Cipher.Decrypt("identity", sealedAs(f), f.Sealed)
	if err != nil {
		return f, nil, err
	}
	step, ok := totp.Check(key, code, k.now(), 0)
	if !ok {
		return f, nil, ErrWrong
	}
	now := k.now()
	f.Name, f.LastStep, f.ConfirmedAt, f.LastUsedAt = name, step, &now, &now
	codes, err = k.inUse(tx, u, f)
	return f, codes, err
}

// inUse saves f as a method in use, and gives the recovery codes when it is
// the account's first.
func (k Keeper) inUse(tx *gorm.DB, u identity.User, f identity.Factor) ([]string, error) {
	had, err := identity.MethodsOf(tx, u.ID)
	if err != nil {
		return nil, err
	}
	if err := tx.Save(&f).Error; err != nil {
		return nil, err
	}
	if err := tx.Model(&identity.User{}).Where("id = ?", u.ID).Updates(map[string]any{"must_set_up": false, "wrong_codes": 0}).Error; err != nil {
		return nil, err
	}
	if len(had) > 0 {
		return nil, nil
	}
	return k.newCodes(tx, u.ID)
}

func nameOf(name, otherwise string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return otherwise, nil
	}
	if len([]rune(name)) > longName {
		return "", ErrLongName
	}
	return name, nil
}

// Rename names a method.
func (k Keeper) Rename(ctx context.Context, user, id uint64, name string) error {
	name, err := nameOf(name, "")
	if err != nil {
		return err
	}
	if name == "" {
		return nil
	}
	r := k.DB.WithContext(ctx).Model(&identity.Factor{}).Where("id = ? AND user_id = ? AND confirmed_at IS NOT NULL", id, user).Update("name", name)
	if r.Error == nil && r.RowsAffected == 0 {
		return ErrUnknown
	}
	return r.Error
}

// Remove takes a method away; with the last one two-factor sign-in is off
// and the recovery codes go.
func (k Keeper) Remove(ctx context.Context, u identity.User, id uint64) (off bool, err error) {
	var f identity.Factor
	err = k.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := identity.LockUser(tx, &u); err != nil {
			return err
		}
		if err := tx.Where("id = ? AND user_id = ? AND confirmed_at IS NOT NULL", id, u.ID).Limit(1).Find(&f).Error; err != nil {
			return err
		}
		if f.ID == 0 {
			return ErrUnknown
		}
		if err := tx.Delete(&f).Error; err != nil {
			return err
		}
		left, err := identity.MethodsOf(tx, u.ID)
		if err != nil || len(left) > 0 {
			return err
		}
		off = true
		return tx.Where("user_id = ?", u.ID).Delete(&identity.RecoveryCode{}).Error
	})
	if err == nil {
		k.tell(ctx, u, Notice{Kind: Removed, Method: f.Name, Off: off})
	}
	return off, err
}

// Reset takes every method away and makes setting one up part of the next
// sign-in, ending every session of the user (an administrator's reset).
func (k Keeper) Reset(ctx context.Context, sessions identity.Sessions, u identity.User) error {
	return k.forget(ctx, sessions, u, Notice{Kind: WasReset}, func(tx *gorm.DB) error {
		if err := identity.ProveAddress(tx, u.ID); err != nil {
			return err
		}
		return tx.Where("user_id = ?", u.ID).Delete(&identity.LostFactor{}).Error
	})
}

// forget takes away u's methods and sessions, with what also does in the
// same transaction, and makes the next sign-in set up a new one.
func (k Keeper) forget(ctx context.Context, sessions identity.Sessions, u identity.User, n Notice, also func(tx *gorm.DB) error) error {
	err := k.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := identity.LockUser(tx, &u); err != nil {
			return err
		}
		if err := also(tx); err != nil {
			return err
		}
		for _, row := range []any{&identity.Factor{}, &identity.RecoveryCode{}} {
			if err := tx.Where("user_id = ?", u.ID).Delete(row).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&identity.User{}).Where("id = ?", u.ID).Updates(map[string]any{"must_set_up": true, "wrong_codes": 0}).Error; err != nil {
			return err
		}
		return sessions.In(tx).SignOutEverywhere(tx, u.ID)
	})
	if err == nil {
		k.tell(ctx, u, n)
	}
	return err
}

// NewCodes makes new recovery codes, ending the old.
func (k Keeper) NewCodes(ctx context.Context, u identity.User) (codes []string, err error) {
	err = k.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := identity.LockUser(tx, &u); err != nil {
			return err
		}
		methods, err := identity.MethodsOf(tx, u.ID)
		if err != nil {
			return err
		}
		if len(methods) == 0 {
			return ErrNoMethod
		}
		codes, err = k.newCodes(tx, u.ID)
		return err
	})
	if err == nil {
		k.tell(ctx, u, Notice{Kind: CodesMade})
	}
	return codes, err
}

func (k Keeper) newCodes(tx *gorm.DB, user uint64) ([]string, error) {
	if err := tx.Where("user_id = ?", user).Delete(&identity.RecoveryCode{}).Error; err != nil {
		return nil, err
	}
	codes, rows := make([]string, recoveryCodes), make([]identity.RecoveryCode, recoveryCodes)
	for i := range codes {
		b := make([]byte, recoveryBytes)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		text := strings.ToLower(base32.StdEncoding.EncodeToString(b))
		codes[i] = text[:4] + "-" + text[4:8] + "-" + text[8:12] + "-" + text[12:]
		rows[i] = identity.RecoveryCode{UserID: user, Hash: hashCode(user, codes[i])}
	}
	return codes, tx.Create(&rows).Error
}

// hashCode is a recovery code as it is kept, however it was typed.
func hashCode(user uint64, code string) string {
	code = strings.NewReplacer("-", "", " ", "").Replace(strings.ToLower(strings.TrimSpace(code)))
	return identity.HashToken("recovery:" + strconv.FormatUint(user, 10) + ":" + code)
}

// Verify checks what the user answers their second step with, by a method
// of kind, and uses it up. The try is counted before the code is looked at.
func (k Keeper) Verify(ctx context.Context, u identity.User, kind, code string) error {
	switch kind {
	case identity.FactorApp:
		return k.verifyApp(ctx, u, code)
	case identity.FactorRecovery:
		return k.verifyRecovery(ctx, u, code)
	}
	return ErrUnknown
}

func (k Keeper) verifyApp(ctx context.Context, u identity.User, code string) error {
	tx := k.DB.WithContext(ctx)
	r := tx.Model(&identity.User{}).Where("id = ? AND wrong_codes < ?", u.ID, stopAfter).Update("wrong_codes", gorm.Expr("wrong_codes + 1"))
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return ErrStopped
	}
	var methods []identity.Factor
	if err := tx.Where("user_id = ? AND kind = ? AND confirmed_at IS NOT NULL", u.ID, identity.FactorApp).Order("id").Find(&methods).Error; err != nil {
		return err
	}
	for _, f := range methods {
		key, err := k.Cipher.Decrypt("identity", sealedAs(f), f.Sealed)
		if err != nil {
			return log.With("factorId", f.ID).Wrap(err)
		}
		step, ok := totp.Check(key, code, k.now(), f.LastStep)
		if !ok {
			continue
		}
		// Of two requests with one code, one moves the step
		r := tx.Model(&identity.Factor{}).Where("id = ? AND last_step < ?", f.ID, step).Updates(map[string]any{"last_step": step, "last_used_at": k.now()})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 1 {
			return k.right(tx, u.ID)
		}
	}
	return k.wrong(ctx, u)
}

func (k Keeper) verifyRecovery(ctx context.Context, u identity.User, code string) error {
	tx := k.DB.WithContext(ctx)
	r := tx.Model(&identity.RecoveryCode{}).Where("user_id = ? AND hash = ? AND used_at IS NULL", u.ID, hashCode(u.ID, code)).Update("used_at", k.now())
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		if err := tx.Model(&identity.User{}).Where("id = ?", u.ID).Update("wrong_codes", gorm.Expr("wrong_codes + 1")).Error; err != nil {
			return err
		}
		return k.wrong(ctx, u)
	}
	if err := k.right(tx, u.ID); err != nil {
		return err
	}
	_, left, err := k.List(ctx, u.ID)
	if err != nil {
		return err
	}
	k.tell(ctx, u, Notice{Kind: CodeUsed, Left: left})
	return nil
}

func (k Keeper) right(tx *gorm.DB, user uint64) error {
	return tx.Model(&identity.User{}).Where("id = ?", user).Update("wrong_codes", 0).Error
}

// wrong is a wrong code's answer, telling the person at the fifth in a row.
func (k Keeper) wrong(ctx context.Context, u identity.User) error {
	var now identity.User
	if err := k.DB.WithContext(ctx).Select("id", "wrong_codes").First(&now, u.ID).Error; err != nil {
		return err
	}
	if now.WrongCodes == tellAfter {
		log.With("userId", u.ID).Warn(ctx, "%d wrong second steps in a row after the right password", now.WrongCodes)
		k.tell(ctx, u, Notice{Kind: WrongCodes})
	}
	return ErrWrong
}
