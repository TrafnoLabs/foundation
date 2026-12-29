package identity

import (
	"context"
	"errors"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"gorm.io/gorm"
)

// Session is what signing in, refreshing or switching tenants gives the
// browser: the access token and, unless a refresh within the grace period
// reused the current one, a new refresh token. Handlers put them in cookies.
type Session struct {
	Access         string
	AccessExpires  time.Time
	Refresh        string // empty: keep the cookie the browser has
	RefreshExpires time.Time
	User           User
	TenantID       uint64
}

// Sessions starts, rotates and revokes sessions in the application
// database.
type Sessions struct {
	DB     *gorm.DB
	Signer *Signer
	Now    func() time.Time // time.Now when nil
}

func (s Sessions) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// In is s writing through tx, inside a caller's transaction.
func (s Sessions) In(tx *gorm.DB) Sessions {
	s.DB = tx
	return s
}

func (s Sessions) issue(tx *gorm.DB, u User, tenant, family uint64, confirmed *time.Time) (Session, error) {
	access, expires, err := s.Signer.issueAt(s.now(), u, tenant, false)
	if err != nil {
		return Session{}, err
	}
	refresh, hash, err := NewRefreshToken()
	if err != nil {
		return Session{}, err
	}
	row := RefreshToken{Hash: hash, Family: family, UserID: u.ID, TenantID: tenant, ExpiresAt: s.now().Add(RefreshLifetime), ConfirmedAt: confirmed}
	if err := tx.Create(&row).Error; err != nil {
		return Session{}, err
	}
	return Session{Access: access, AccessExpires: expires, Refresh: refresh, RefreshExpires: row.ExpiresAt, User: u, TenantID: tenant}, nil
}

// Refresh errors: the token is unknown, expired or revoked, or its user may
// no longer use its tenant. Each one means signing in again.
var (
	ErrBadRefresh = errors.New("identity: the refresh token is not valid")
	ErrReused     = errors.New("identity: a replaced refresh token was used again")
)

// Rotate replaces the refresh token with a new one and issues an access
// token with the user's current flags. A token replaced less than
// RefreshGrace ago only gets a new access token; one replaced earlier is
// taken as stolen, and its whole family is revoked.
func (s Sessions) Rotate(ctx context.Context, token string) (Session, error) {
	return s.rotate(ctx, token, false)
}

// StartGuest begins a guest session for u (forge 68b-1): no tenant, so
// its token is a guest's; u needs a guest membership somewhere.
func (s Sessions) StartGuest(ctx context.Context, u User) (Session, error) {
	tx := s.DB.WithContext(ctx)
	if _, err := usable(tx, u.ID, 0); err != nil {
		return Session{}, err
	}
	return s.issue(tx, u, 0, features.NewTSID(), nil)
}

// RotateGuest is Rotate for a guest session's refresh token (forge
// 68b-1): it re-reads the guest memberships, and the last one gone ends
// the session.
func (s Sessions) RotateGuest(ctx context.Context, token string) (Session, error) {
	return s.rotate(ctx, token, true)
}

func (s Sessions) rotate(ctx context.Context, token string, guest bool) (Session, error) {
	var out Session
	var reused bool
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row RefreshToken
		err := tx.Where("hash = ?", HashToken(token)).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrBadRefresh
		}
		if err != nil {
			return err
		}
		if (row.TenantID == 0) != guest {
			return ErrBadRefresh // the other kind of session's token
		}
		now := s.now()
		inGrace := row.ReplacedAt != nil && now.Sub(*row.ReplacedAt) < RefreshGrace
		if inGrace {
			// Only while its replacement is alive: not after signing out
			var alive int64
			if err := tx.Model(&RefreshToken{}).Where("family = ? AND revoked_at IS NULL", row.Family).Count(&alive).Error; err != nil {
				return err
			}
			inGrace = alive > 0
		}
		switch {
		case row.RevokedAt != nil && !inGrace:
			if row.ReplacedAt != nil {
				reused = true
			}
			return ErrBadRefresh
		case now.After(row.ExpiresAt):
			return ErrBadRefresh
		}
		u, err := usable(tx, row.UserID, row.TenantID)
		if err != nil {
			return err
		}
		if inGrace {
			access, expires, err := s.Signer.issueAt(s.now(), u, row.TenantID, false)
			out = Session{Access: access, AccessExpires: expires, User: u, TenantID: row.TenantID}
			return err
		}
		if err := tx.Model(&row).Updates(map[string]any{"revoked_at": now, "replaced_at": now}).Error; err != nil {
			return err
		}
		out, err = s.issue(tx, u, row.TenantID, row.Family, row.ConfirmedAt)
		return err
	})
	if reused {
		if rerr := s.revokeFamilyOf(ctx, token); rerr != nil {
			return Session{}, rerr
		}
		return Session{}, ErrReused
	}
	return out, err
}

// usable is the user, if they are enabled and a member of tenant; for
// tenant 0 (a guest session, forge 68b-1), a guest somewhere.
func usable(tx *gorm.DB, userID, tenant uint64) (User, error) {
	var u User
	if err := tx.First(&u, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return User{}, ErrBadRefresh
		}
		return User{}, err
	}
	if u.Disabled {
		return User{}, ErrBadRefresh
	}
	var n int64
	q := tx.Model(&Membership{}).Where("tenant_id = ? AND user_id = ? AND kind <> ?", tenant, userID, KindGuest)
	if tenant == 0 {
		q = tx.Model(&Membership{}).Where("user_id = ? AND kind = ?", userID, KindGuest)
	}
	if err := q.Count(&n).Error; err != nil {
		return User{}, err
	}
	if n == 0 {
		return User{}, ErrBadRefresh
	}
	if tenant != 0 {
		if off, err := IsSuspended(tx, tenant); err != nil || off {
			if err == nil {
				err = ErrBadRefresh
			}
			return User{}, err
		}
	}
	return u, nil
}

// End revokes the session the refresh token belongs to (signing out).
func (s Sessions) End(ctx context.Context, token string) error {
	return s.revokeFamilyOf(ctx, token)
}

func (s Sessions) revokeFamilyOf(ctx context.Context, token string) error {
	var row RefreshToken
	err := s.DB.WithContext(ctx).Where("hash = ?", HashToken(token)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.DB.WithContext(ctx).Model(&RefreshToken{}).Where("family = ? AND revoked_at IS NULL", row.Family).
		Update("revoked_at", s.now()).Error
}

// RevokeUser revokes the user's sessions: in one tenant, or in all of them
// when tenant is 0, and the programs connected as them there. Their access
// tokens still work until they expire; a program's do not.
func (s Sessions) RevokeUser(tx *gorm.DB, userID, tenant uint64) error {
	q := tx.Model(&RefreshToken{}).Where("user_id = ? AND revoked_at IS NULL", userID)
	if tenant != 0 {
		q = q.Where("tenant_id = ?", tenant)
	}
	if err := q.Update("revoked_at", s.now()).Error; err != nil {
		return err
	}
	return revokePrograms(tx, userID, tenant, s.now())
}

// SignOutEverywhere ends every session of the user (forge 88l-2): their
// refresh tokens, their live connections within moments, and what may be
// started with an access token they still hold. A session begun after it,
// in the same transaction too, is not touched.
func (s Sessions) SignOutEverywhere(tx *gorm.DB, userID uint64) error {
	if err := s.RevokeUser(tx, userID, 0); err != nil {
		return err
	}
	if err := tx.Where("user_id = ?", userID).Delete(&SignInStep{}).Error; err != nil {
		return err
	}
	return tx.Model(&User{}).Where("id = ?", userID).Update("signed_out_before", s.now().UnixMilli()).Error
}

// TenantFor is where u's session starts: want if u is a member there, else
// the tenant they last used, else their first. ok is false when u belongs
// to no tenant. A guest membership never counts (forge 26j-4a),
// nor a tenant that is suspended (forge 88k-5).
func TenantFor(tx *gorm.DB, u User, want uint64) (uint64, bool, error) {
	var tenants []uint64
	if err := tx.Model(&Membership{}).Where("user_id = ? AND kind <> ? AND tenant_id NOT IN ("+suspendedNow+")", u.ID, KindGuest).Order("tenant_id").Pluck("tenant_id", &tenants).Error; err != nil {
		return 0, false, err
	}
	if len(tenants) == 0 {
		return 0, false, nil
	}
	for _, pick := range []uint64{want, u.LastTenantID} {
		for _, t := range tenants {
			if pick != 0 && t == pick {
				return t, true, nil
			}
		}
	}
	return tenants[0], true, nil
}
