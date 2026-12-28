package factors

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/passkey"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Passkeys and security keys (forge 88l-5): a method of the second step,
// or, where the device checked the person, both steps at once.
//
// A question to an authenticator goes out sealed and comes back with its
// answer, so asking stores nothing for people who are not signed in; the
// first right answer writes the question down as spent.

// What a question was asked for. An answer counts for that alone.
const (
	ForAdding  = "add"
	ForStep    = "step"
	ForSigning = "sign-in"
)

// questionLifetime is how long an authenticator is waited for.
const questionLifetime = 5 * time.Minute

// ErrAsked is a question that is unknown, too old, answered before or
// another person's.
var ErrAsked = errors.New("the question to the passkey has ended")

// Question is what a page asks an authenticator: Options is for the
// browser, and ID comes back with the answer.
type Question struct {
	ID      string
	Options json.RawMessage
}

type asked struct {
	For    string          `json:"for"`
	User   uint64          `json:"user,omitempty"`
	Until  time.Time       `json:"until"`
	Expect json.RawMessage `json:"expect"`
}

const askedAs = "passkey/question"

func (k Keeper) seal(q passkey.Question, about string, user uint64) (Question, error) {
	raw, err := json.Marshal(asked{For: about, User: user, Until: k.now().Add(questionLifetime), Expect: q.Expect})
	if err != nil {
		return Question{}, err
	}
	id, err := k.Cipher.Encrypt("identity", askedAs, string(raw))
	return Question{ID: id, Options: q.Options}, err
}

func (k Keeper) openAsked(id, about string, user uint64) (out asked, err error) {
	raw, err := k.Cipher.Decrypt("identity", askedAs, id)
	if err != nil {
		return out, ErrAsked
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return out, err
	}
	if out.For != about || out.User != user || k.now().After(out.Until) {
		return out, ErrAsked
	}
	return out, nil
}

// spend uses the question up: of two right answers to one, the first
// counts.
func (k Keeper) spend(tx *gorm.DB, id string, until time.Time) error {
	if err := tx.Where("expires_at < ?", k.now()).Delete(&identity.SpentQuestion{}).Error; err != nil {
		return err
	}
	r := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&identity.SpentQuestion{Hash: identity.HashToken(id), ExpiresAt: until})
	if r.Error == nil && r.RowsAffected != 1 {
		return ErrAsked
	}
	return r.Error
}

func (k Keeper) person(tx *gorm.DB, u identity.User) (passkey.Person, error) {
	p := passkey.Person{ID: u.ID, Name: u.Username}
	err := tx.Model(&identity.Factor{}).Where("user_id = ? AND kind = ? AND confirmed_at IS NOT NULL", u.ID, identity.FactorPasskey).Order("id").Pluck("credential", &p.Keys).Error
	return p, err
}

// AskNewPasskey asks for a new passkey of u.
func (k Keeper) AskNewPasskey(ctx context.Context, u identity.User, origin string) (Question, error) {
	tx := k.DB.WithContext(ctx)
	if err := room(tx, u.ID); err != nil {
		return Question{}, err
	}
	p, err := k.person(tx, u)
	if err != nil {
		return Question{}, err
	}
	q, err := passkey.AskNew(origin, p)
	if err != nil {
		return Question{}, err
	}
	return k.seal(q, ForAdding, u.ID)
}

// AddPasskey puts a new passkey in use, given its answer, inside the
// caller's transaction as Confirm does.
func (k Keeper) AddPasskey(tx *gorm.DB, u identity.User, id string, answer json.RawMessage, name, origin string) (f identity.Factor, codes []string, err error) {
	q, err := k.openAsked(id, ForAdding, u.ID)
	if err != nil {
		return f, nil, err
	}
	if name, err = nameOf(name, "Passkey"); err != nil {
		return f, nil, err
	}
	key, err := passkey.Made(origin, passkey.Person{ID: u.ID, Name: u.Username}, q.Expect, answer)
	if err != nil {
		return f, nil, err
	}
	if err := k.spend(tx, id, q.Until); err != nil {
		return f, nil, err
	}
	if err := room(tx, u.ID); err != nil {
		return f, nil, err
	}
	now := k.now()
	f = identity.Factor{UserID: u.ID, Kind: identity.FactorPasskey, Name: name, CredentialID: key.ID, Credential: key.Record, Synced: key.Synced, ConfirmedAt: &now, LastUsedAt: &now}
	var taken int64
	if err := tx.Model(&identity.Factor{}).Where("kind = ? AND credential_id = ?", f.Kind, f.CredentialID).Count(&taken).Error; err != nil {
		return f, nil, err
	}
	if taken > 0 {
		return f, nil, passkey.ErrWrong
	}
	codes, err = k.inUse(tx, u, f)
	return f, codes, err
}

// AskPasskey asks u for one of their passkeys as their second step.
func (k Keeper) AskPasskey(ctx context.Context, u identity.User, origin string) (Question, error) {
	p, err := k.person(k.DB.WithContext(ctx), u)
	if err != nil {
		return Question{}, err
	}
	if len(p.Keys) == 0 {
		return Question{}, ErrUnknown
	}
	q, err := passkey.Ask(origin, p)
	if err != nil {
		return Question{}, err
	}
	return k.seal(q, ForStep, u.ID)
}

// VerifyPasskey checks u's answer to AskPasskey.
func (k Keeper) VerifyPasskey(ctx context.Context, u identity.User, id string, answer json.RawMessage, origin string) error {
	q, err := k.openAsked(id, ForStep, u.ID)
	if err != nil {
		return err
	}
	tx := k.DB.WithContext(ctx)
	p, err := k.person(tx, u)
	if err != nil {
		return err
	}
	got, err := passkey.Check(origin, p, q.Expect, answer)
	if err != nil {
		return err
	}
	return k.passkeyUsed(ctx, u.ID, id, q, got)
}

// AskAnyPasskey asks whoever is there to sign in with a passkey alone.
func (k Keeper) AskAnyPasskey(origin string) (Question, error) {
	q, err := passkey.AskAnyone(origin)
	if err != nil {
		return Question{}, err
	}
	return k.seal(q, ForSigning, 0)
}

// WhosePasskey checks an answer to AskAnyPasskey, and gives whose it is.
func (k Keeper) WhosePasskey(ctx context.Context, id string, answer json.RawMessage, origin string) (u identity.User, err error) {
	q, err := k.openAsked(id, ForSigning, 0)
	if err != nil {
		return u, err
	}
	tx := k.DB.WithContext(ctx)
	got, err := passkey.CheckAnyone(origin, q.Expect, answer, func(user uint64) (passkey.Person, error) {
		if err := tx.First(&u, user).Error; err != nil {
			return passkey.Person{}, err
		}
		return k.person(tx, u)
	})
	if err != nil {
		return identity.User{}, err
	}
	return u, k.passkeyUsed(ctx, u.ID, id, q, got)
}

func (k Keeper) passkeyUsed(ctx context.Context, user uint64, id string, q asked, got passkey.Given) error {
	if got.Copied {
		log.With("userId", user, "credentialId", got.Key.ID).Warn(ctx, "a passkey's count went back, as it would for a copy of it")
	}
	return k.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := k.spend(tx, id, q.Until); err != nil {
			return err
		}
		r := tx.Model(&identity.Factor{}).Where("user_id = ? AND kind = ? AND credential_id = ?", user, identity.FactorPasskey, got.Key.ID).
			Updates(map[string]any{"credential": got.Key.Record, "synced": got.Key.Synced, "last_used_at": k.now()})
		if r.Error == nil && r.RowsAffected != 1 { // taken away meanwhile
			return ErrUnknown
		}
		if r.Error != nil {
			return r.Error
		}
		return k.right(tx, user)
	})
}
