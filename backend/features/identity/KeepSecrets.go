package identity

import (
	"context"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/samber/oops"
	"gorm.io/gorm"
)

// Who may give Axiom a password or a key of another service to keep (forge
// 88l-4): only somebody whose own sign-in asks for a second step. Every
// place that keeps such a secret for a person asks MayKeepSecrets first.

// NeedsSecondStep is the refusal's code, by which the browser knows to
// offer setting one up.
const NeedsSecondStep = "second_factor_needed"

// NeedsSecondStepText is the refusal in words.
const NeedsSecondStepText = "Set up two-factor sign-in first: it is needed to keep passwords, keys and sign-ins of other services in Axiom. It is in Account › Security."

// Kept is something a person has given Axiom to keep that is a secret of
// another service or signs in to one.
type Kept struct {
	UserID uint64
	What   string // in words, such as: the connection “Work mail”
}

// SecretRule is the rule and what it needs.
type SecretRule struct {
	DB *gorm.DB
	// NoticeDays is how long somebody who kept secrets before the rule was
	// there signs in as before.
	NoticeDays int
	// Kept lists what people have given: every person's.
	Kept func(ctx context.Context) ([]Kept, error)
	Now  func() time.Time
}

var secretRule atomic.Pointer[SecretRule]

// InstallSecretRule sets the rule (wired by serve); nil asks nothing.
// What is shown only to somebody with a second step (authz.HasSecondStep) is
// asked of the same rule.
func InstallSecretRule(r *SecretRule) {
	secretRule.Store(r)
	if r == nil {
		authz.SetSecondStep(nil)
		return
	}
	authz.SetSecondStep(func(ctx context.Context, p features.Principal) (bool, error) {
		err := MayKeepSecrets(ctx, p)
		if NeedsStep(err) {
			return false, nil
		}
		return err == nil, err
	})
}

func (r *SecretRule) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// MayKeepSecrets refuses a person whose account has no second step. It
// reads the methods anew each time, so one set up in another window counts
// at once. Principals that are no person are not asked, nor is anybody
// while the server has no accounts.
func MayKeepSecrets(ctx context.Context, p features.Principal) error {
	r := secretRule.Load()
	if r == nil || p.Kind != features.PrincipalUser {
		return nil
	}
	tx := r.DB.WithContext(ctx)
	methods, err := MethodsOf(tx, p.UserID)
	if err != nil {
		return logging.In("identity").Wrapf(err, "whether an account has a second step cannot be read")
	}
	if len(methods) > 0 {
		return nil
	}
	var accounts int64
	if err := tx.Model(&User{}).Limit(1).Count(&accounts).Error; err != nil {
		return logging.In("identity").Wrapf(err, "whether there are accounts cannot be read")
	}
	if accounts == 0 {
		return nil
	}
	return logging.In("identity").Code(NeedsSecondStep).With("userId", p.UserID).Public(NeedsSecondStepText).New("a secret to keep, from an account with no second step")
}

// NeedsStep tells whether err is MayKeepSecrets' refusal.
func NeedsStep(err error) bool {
	o, ok := oops.AsOops(err)
	return ok && o.Code() == any(NeedsSecondStep)
}

// SecretsStatus is the HTTP status of MayKeepSecrets' error.
func SecretsStatus(err error) uint16 {
	if NeedsStep(err) {
		return http.StatusForbidden
	}
	return http.StatusInternalServerError
}

// KeptBy is what the user has given Axiom to keep.
func KeptBy(ctx context.Context, user uint64) ([]string, error) {
	r := secretRule.Load()
	if r == nil || r.Kept == nil {
		return nil, nil
	}
	all, err := r.Kept(ctx)
	var out []string
	for _, k := range all {
		if k.UserID == user && !slices.Contains(out, k.What) {
			out = append(out, k.What)
		}
	}
	return out, err
}

// AskedFrom is when signing in begins to ask u to set up a second step for
// what they keep; nil when they were not told.
func AskedFrom(u User) *time.Time {
	r := secretRule.Load()
	if r == nil || u.SecretsNoticeAt == nil {
		return nil
	}
	at := u.SecretsNoticeAt.AddDate(0, 0, r.NoticeDays)
	return &at
}

// mustForSecrets tells whether signing in must set up a second step because
// u kept secrets before the rule was there and the notice has run out.
func (s Sessions) mustForSecrets(ctx context.Context, u User) bool {
	r := secretRule.Load()
	if from := AskedFrom(u); r == nil || from == nil || r.now().Before(*from) {
		return false
	}
	kept, err := KeptBy(ctx, u.ID)
	if err != nil { // never locks somebody out for a store that is down
		logging.In("identity").With("userId", u.ID).Error(ctx, err, "what an account keeps cannot be read")
		return false
	}
	if len(kept) > 0 {
		return true
	}
	// They have none of it any more
	if err := s.DB.WithContext(ctx).Model(&User{}).Where("id = ?", u.ID).Update("secrets_notice_at", nil).Error; err != nil {
		logging.In("identity").With("userId", u.ID).Error(ctx, err, "an account's notice cannot be ended")
	}
	return false
}

// NoticeSecrets starts the notice of everybody who keeps secrets without a
// second step, and gives those it started for, with the day it runs out.
// It may run in every process at every start.
func NoticeSecrets(ctx context.Context) (told []User, days int, err error) {
	r := secretRule.Load()
	if r == nil || r.Kept == nil {
		return nil, 0, nil
	}
	all, err := r.Kept(ctx)
	if err != nil {
		return nil, 0, err
	}
	var ids []uint64
	for _, k := range all {
		if k.UserID != 0 && !slices.Contains(ids, k.UserID) {
			ids = append(ids, k.UserID)
		}
	}
	for _, id := range ids {
		methods, err := MethodsOf(r.DB.WithContext(ctx), id)
		if err != nil {
			return told, r.NoticeDays, err
		}
		if len(methods) > 0 {
			continue
		}
		done := r.DB.WithContext(ctx).Model(&User{}).Where("id = ? AND disabled = ? AND secrets_notice_at IS NULL", id, false).Update("secrets_notice_at", r.now())
		if done.Error != nil {
			return told, r.NoticeDays, done.Error
		}
		if done.RowsAffected != 1 {
			continue // told already, or gone
		}
		var u User
		if err := r.DB.WithContext(ctx).First(&u, id).Error; err != nil {
			return told, r.NoticeDays, err
		}
		told = append(told, u)
	}
	return told, r.NoticeDays, nil
}
