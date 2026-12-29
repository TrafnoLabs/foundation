package identity

import (
	"context"
	"errors"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The second step of signing in (forge 88l-2, documentation/MultiTenant.md
// › Two-factor sign-in). An account with a method in use has only sessions
// that passed it, so everything else may ask about the account and never
// about the session. What a method checks is features/identity/factors.

const (
	// StepLifetime is how long a sign-in waits for its second step.
	StepLifetime = 5 * time.Minute
	// StepTries is how many wrong codes end one.
	StepTries = 5
	// ConfirmedFor is how long proving who one is lets a person change how
	// they sign in.
	ConfirmedFor = 10 * time.Minute
)

// StepAddress is the method of a step that asks for a code mailed to the
// private address (forge 79a-3).
const StepAddress = "address"

// Step is what a right password gives in place of a session when the
// account has a second step, or must set one up.
type Step struct {
	ID string
	// Methods are the kinds the account may answer with; none when SetUp.
	Methods   []string
	SetUp     bool
	ExpiresAt time.Time
	// ForTenant is the tenant that asks for it, when that is the only reason
	// for SetUp: the person may go to another of theirs (forge 88l-6).
	ForTenant uint64
}

// Begin signs u in to tenant after a right password: a session, or the step
// that is left when the account has a method in use. The caller has checked
// the password.
func (s Sessions) Begin(ctx context.Context, u User, tenant uint64) (out Session, step *Step, err error) {
	must := s.mustForSecrets(ctx, u)
	asks, err := s.MustFor(ctx, tenant, u.ID)
	if err != nil {
		return out, nil, err
	}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := LockUser(tx, &u); err != nil {
			return err
		}
		methods, err := MethodsOf(tx, u.ID)
		if err != nil {
			return err
		}
		if len(methods) == 0 && !u.MustSetUp && !must && !asks && !u.ProveAddress {
			now := s.now()
			out, err = s.issue(tx, u, tenant, features.NewTSID(), &now)
			return err
		}
		id, hash, err := NewRefreshToken()
		if err != nil {
			return err
		}
		prove := len(methods) == 0 && u.ProveAddress
		if prove { // before anything is set up
			methods = []string{StepAddress}
		}
		row := SignInStep{Hash: hash, UserID: u.ID, TenantID: tenant, SetUp: len(methods) == 0, Address: prove, ExpiresAt: s.now().Add(StepLifetime)}
		if err := tx.Where("expires_at < ?", s.now()).Delete(&SignInStep{}).Error; err != nil {
			return err
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		step = &Step{ID: id, Methods: methods, SetUp: row.SetUp, ExpiresAt: row.ExpiresAt}
		if step.SetUp && !u.MustSetUp && !must {
			step.ForTenant = tenant
		}
		return nil
	})
	return out, step, err
}

// Proved signs u in to tenant without a password, after a passkey that
// checked the person, which is both steps (forge 88l-5).
func (s Sessions) Proved(ctx context.Context, u User, tenant uint64) (out Session, err error) {
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := LockUser(tx, &u); err != nil {
			return err
		}
		now := s.now()
		out, err = s.issue(tx, u, tenant, features.NewTSID(), &now)
		return err
	})
	return out, err
}

// Continue begins a session for somebody whose session here passed all that
// signing in asks: another tenant, a new password, the first account.
// Signing in is Begin.
func (s Sessions) Continue(ctx context.Context, u User, tenant uint64) (Session, error) {
	return s.issue(s.DB.WithContext(ctx), u, tenant, features.NewTSID(), nil)
}

// ErrStepEnded is a step that is unknown, expired, already taken or had too
// many wrong codes: signing in starts again.
var ErrStepEnded = errors.New("identity: the sign-in step has ended")

// FindStep is the open step with id, and its user.
func (s Sessions) FindStep(ctx context.Context, id string) (SignInStep, User, error) {
	tx := s.DB.WithContext(ctx)
	var row SignInStep
	if err := tx.Where("hash = ?", HashToken(id)).Limit(1).Find(&row).Error; err != nil {
		return row, User{}, err
	}
	if row.ID == 0 || row.Wrong >= StepTries || s.now().After(row.ExpiresAt) {
		return SignInStep{}, User{}, ErrStepEnded
	}
	u, err := usable(tx, row.UserID, row.TenantID)
	if errors.Is(err, ErrBadRefresh) {
		err = ErrStepEnded
	}
	return row, u, err
}

// TryStep takes one of the step's tries, before its code is looked at, so
// that many at once get no more of them.
func (s Sessions) TryStep(ctx context.Context, row SignInStep) error {
	r := s.DB.WithContext(ctx).Model(&SignInStep{}).Where("id = ? AND wrong < ?", row.ID, StepTries).Update("wrong", gorm.Expr("wrong + 1"))
	if r.Error == nil && r.RowsAffected == 0 {
		return ErrStepEnded
	}
	return r.Error
}

// EndStep takes the step without a session.
func (s Sessions) EndStep(ctx context.Context, row SignInStep) error {
	return s.DB.WithContext(ctx).Where("id = ?", row.ID).Delete(&SignInStep{}).Error
}

// Passed takes the step, once, and begins its session. first, when given,
// is what goes with it in the same transaction: the method being set up.
func (s Sessions) Passed(ctx context.Context, row SignInStep, u User, first func(tx *gorm.DB) error) (out Session, err error) {
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r := tx.Where("id = ?", row.ID).Delete(&SignInStep{})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrStepEnded
		}
		if first != nil {
			if err := first(tx); err != nil {
				return err
			}
		}
		now := s.now()
		out, err = s.issue(tx, u, row.TenantID, features.NewTSID(), &now)
		return err
	})
	return out, err
}

// Confirm notes that the person in the refresh token's session proved who
// they are just now.
func (s Sessions) Confirm(ctx context.Context, token string) error {
	tx := s.DB.WithContext(ctx)
	family, err := s.familyOf(tx, token)
	if err != nil {
		return err
	}
	return tx.Model(&RefreshToken{}).Where("family = ? AND revoked_at IS NULL", family).Update("confirmed_at", s.now()).Error
}

// Confirmed tells whether the person in the refresh token's session, which
// must be user's, proved who they are in the last ConfirmedFor.
func (s Sessions) Confirmed(ctx context.Context, token string, user uint64) (bool, error) {
	tx := s.DB.WithContext(ctx)
	family, err := s.familyOf(tx, token)
	if errors.Is(err, ErrBadRefresh) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var n int64
	err = tx.Model(&RefreshToken{}).Where("family = ? AND user_id = ? AND revoked_at IS NULL AND confirmed_at > ?", family, user, s.now().Add(-ConfirmedFor)).Count(&n).Error
	return n > 0, err
}

func (s Sessions) familyOf(tx *gorm.DB, token string) (uint64, error) {
	if token == "" {
		return 0, ErrBadRefresh
	}
	var row RefreshToken
	if err := tx.Where("hash = ?", HashToken(token)).Limit(1).Find(&row).Error; err != nil {
		return 0, err
	}
	if row.ID == 0 {
		return 0, ErrBadRefresh
	}
	return row.Family, nil
}

// LockUser reads u again and holds its row until tx ends, so that signing
// in and a change to the methods take turns: neither misses the other.
func LockUser(tx *gorm.DB, u *User) error {
	// The write takes the lock where rows cannot be locked by reading (SQLite)
	if err := tx.Model(&User{}).Where("id = ?", u.ID).UpdateColumn("wrong_codes", gorm.Expr("wrong_codes")).Error; err != nil {
		return err
	}
	fresh := User{}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&fresh, u.ID).Error; err != nil {
		return err
	}
	fresh.SuperAdmin = u.SuperAdmin
	*u = fresh
	return nil
}

// MethodsOf are the kinds of method the user has in use, recovery codes
// among them while any is left; none without two-factor sign-in.
func MethodsOf(tx *gorm.DB, user uint64) ([]string, error) {
	var kinds []string
	if err := tx.Model(&Factor{}).Where("user_id = ? AND confirmed_at IS NOT NULL", user).Distinct().Order("kind").Pluck("kind", &kinds).Error; err != nil || len(kinds) == 0 {
		return nil, err
	}
	var left int64
	if err := tx.Model(&RecoveryCode{}).Where("user_id = ? AND used_at IS NULL", user).Count(&left).Error; err != nil {
		return nil, err
	}
	if left > 0 {
		kinds = append(kinds, FactorRecovery)
	}
	return kinds, nil
}

// EndedSince tells whether p's session was ended by signing u out
// everywhere after its token was made.
func EndedSince(u User, p features.Principal) bool {
	return p.Since != 0 && p.Since < u.SignedOutBefore
}
