package identity

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ConnectedProgram is a program a person let work as them (forge 077e-1),
// such as Claude: one connection, in one tenant, until it is taken away. The
// program never has the person's password or session: it exchanges the code
// they approved for tokens of its own, good for one address of this server.
type ConnectedProgram struct {
	db.Model
	UserID   uint64 `gorm:"index;not null"`
	TenantID uint64 `gorm:"not null"` // where it starts
	Client   string `gorm:"not null"` // its OAuth client id
	Name     string `gorm:"not null"`
	Resource string `gorm:"not null"` // the address its tokens are good for
	// Changes says whether it may change things, or only look.
	Changes bool `gorm:"not null"`
	// WithinTenant leaves out what the person was granted outside the
	// tenant it works in, such as Super Administrator (forge 77g-2). False
	// for connections from before there was the choice.
	WithinTenant bool `gorm:"not null;default:false"`
	// Knowledge says whether it may search the person's Volumes and
	// Chronicles, where the tenant lets programs (programs.Deps.MaySearch).
	Knowledge bool `gorm:"not null;default:false"`
	// Search is how it searches, as JSON; "" is as their chat.
	Search string `gorm:"not null;default:''"`
	// Work is where it keeps its own work without asking each time, as JSON
	// (programs.Work); "" is nowhere, and then it asks for every change.
	Work string `gorm:"not null;default:''"`
	// Notes is where it keeps what it learned and wrote without asking each
	// time, as JSON (programs.Notes); "" is nowhere.
	Notes string `gorm:"not null;default:''"`
	// The code it was approved with, as a hash, and what must come with it.
	CodeHash    string    `gorm:"uniqueIndex;not null"`
	CodeExpires time.Time `gorm:"not null"`
	CodeUsedAt  *time.Time
	Challenge   string `gorm:"not null"` // PKCE, S256
	RedirectURI string `gorm:"not null"`
	LastUsedAt  *time.Time
	RevokedAt   *time.Time
}

// ConnectedProgramToken is a connection's refresh token, stored only as its
// SHA-256 and replaced each time it is used.
type ConnectedProgramToken struct {
	db.Model
	Hash       string `gorm:"uniqueIndex;not null"`
	ProgramID  uint64 `gorm:"index;not null"`
	ExpiresAt  time.Time
	ReplacedAt *time.Time
}

// ProgramNote is one thing a program keeps for a person under a name of its
// own, a Chronicle or a file in a Library, so that it is found again and
// nothing else is ever touched. It is the person's, not the connection's: a
// program connected again goes on with the same ones.
type ProgramNote struct {
	db.Model
	UserID   uint64 `gorm:"uniqueIndex:program_note;not null"`
	TenantID uint64 `gorm:"uniqueIndex:program_note;not null"`
	// Place is the Chronicle or the Library it is kept in, and Name what the
	// program calls it.
	Place string `gorm:"uniqueIndex:program_note;not null"`
	Name  string `gorm:"uniqueIndex:program_note;not null"`
	// Ref is the Chronicle's id or the file's name, and Hash what it was when
	// the program last wrote it; "" until it did.
	Ref  string `gorm:"not null"`
	Hash string `gorm:"not null;default:''"`
}

const (
	// ProgramCodeLifetime is how long an approved code waits to be exchanged.
	ProgramCodeLifetime = 2 * time.Minute
	// programGrace is how long a replaced refresh token still gives another:
	// a program whose answer was lost asks again with the one it has.
	programGrace = 2 * time.Minute
	// kindProgram is a program's token kind: no session accepts it.
	kindProgram = "program"
)

// ErrBadGrant is a code or token that gives nothing: unknown, used, expired,
// taken away, or of a person who may no longer sign in there.
var ErrBadGrant = errors.New("identity: the program's grant is not valid")

// ErrTenantNotForPrograms is a tenant no program works in: the root tenant,
// and those that are not the person's.
var ErrTenantNotForPrograms = errors.New("identity: programs cannot work in that tenant")

// ErrTenantAsksProgram is a tenant that asks its people for two-factor
// sign-in, which this one has not set up: a program enters no tenant that its
// person may not (forge 88l-6). It is an ErrTenantNotForPrograms too.
var ErrTenantAsksProgram = fmt.Errorf("%w: it asks for two-factor sign-in", ErrTenantNotForPrograms)

// Programs keeps the connected programs, in the application database.
type Programs struct {
	DB     *gorm.DB
	Signer *Signer
	Now    func() time.Time // time.Now when nil
}

func (p Programs) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// ProgramGrant is what a person approved.
type ProgramGrant struct {
	UserID, TenantID uint64
	Client, Name     string
	Resource         string
	Changes          bool
	WithinTenant     bool
	Knowledge        bool
	Challenge        string
	RedirectURI      string
	// Since is when the approving session's token was made (Principal.Since).
	Since int64
}

// ProgramTokens is what a program gets for a code or a refresh token.
type ProgramTokens struct {
	Program ConnectedProgram
	Access  string
	Expires time.Time
	Refresh string
}

// mayWork is the person, if a program may work as them in tenant. Call it
// outside a transaction, as MustFor.
func (p Programs) mayWork(ctx context.Context, user, tenant uint64) (User, error) {
	if tenant == 0 || tenant == features.RootTenantID {
		return User{}, ErrTenantNotForPrograms
	}
	u, err := usable(p.DB.WithContext(ctx), user, tenant)
	if errors.Is(err, ErrBadRefresh) {
		return User{}, ErrTenantNotForPrograms
	}
	if err != nil {
		return User{}, err
	}
	asks, err := Sessions{DB: p.DB, Now: p.Now}.MustFor(ctx, tenant, user)
	if err == nil && asks {
		err = ErrTenantAsksProgram
	}
	return u, err
}

// Approve keeps a connection and gives the code its program exchanges.
func (p Programs) Approve(ctx context.Context, g ProgramGrant) (string, error) {
	u, err := p.mayWork(ctx, g.UserID, g.TenantID)
	if err != nil {
		return "", err
	}
	code, hash, err := NewRefreshToken()
	if err != nil {
		return "", err
	}
	return code, p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Signing out everywhere ends the connections there are, so none may
		// be made by a session it ended
		if err := LockUser(tx, &u); err != nil {
			return err
		}
		if EndedSince(u, features.Principal{Since: g.Since}) {
			return ErrTenantNotForPrograms
		}
		return tx.Create(&ConnectedProgram{UserID: g.UserID, TenantID: g.TenantID, Client: g.Client, Name: g.Name, Resource: g.Resource,
			Changes: g.Changes, WithinTenant: g.WithinTenant, Knowledge: g.Knowledge, CodeHash: hash, CodeExpires: p.now().Add(ProgramCodeLifetime), Challenge: g.Challenge, RedirectURI: g.RedirectURI}).Error
	})
}

// Exchange gives a code's tokens, once. A code used again may have been
// stolen, so its connection ends.
func (p Programs) Exchange(ctx context.Context, client, code, verifier, redirectURI, resource string) (ProgramTokens, error) {
	tx := p.DB.WithContext(ctx)
	var row ConnectedProgram
	if err := tx.Where("code_hash = ?", HashToken(code)).First(&row).Error; err != nil {
		return ProgramTokens{}, badGrant(err)
	}
	sum := sha256.Sum256([]byte(verifier))
	if row.Client != client || row.RedirectURI != redirectURI || resource != "" && resource != row.Resource ||
		subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(row.Challenge)) != 1 {
		return ProgramTokens{}, ErrBadGrant
	}
	now := p.now()
	if row.CodeUsedAt == nil && now.After(row.CodeExpires) {
		return ProgramTokens{}, ErrBadGrant
	}
	took := tx.Model(&ConnectedProgram{}).Where("id = ? AND code_used_at IS NULL AND revoked_at IS NULL", row.ID).Update("code_used_at", now)
	if took.Error != nil {
		return ProgramTokens{}, took.Error
	}
	if took.RowsAffected == 0 {
		if err := p.revoke(tx, row.ID); err != nil {
			return ProgramTokens{}, err
		}
		return ProgramTokens{}, ErrBadGrant
	}
	return p.issue(ctx, row)
}

// Refresh replaces a refresh token. One used again after the grace is taken
// as stolen, and the connection ends.
func (p Programs) Refresh(ctx context.Context, client, token, resource string) (ProgramTokens, error) {
	tx := p.DB.WithContext(ctx)
	row, t, err := p.byToken(tx, token)
	if err != nil {
		return ProgramTokens{}, err
	}
	now := p.now()
	if row.Client != client || resource != "" && resource != row.Resource || row.RevokedAt != nil || now.After(t.ExpiresAt) {
		return ProgramTokens{}, ErrBadGrant
	}
	if t.ReplacedAt != nil && now.Sub(*t.ReplacedAt) > programGrace {
		if err := p.revoke(tx, row.ID); err != nil {
			return ProgramTokens{}, err
		}
		return ProgramTokens{}, ErrBadGrant
	}
	if err := tx.Model(&ConnectedProgramToken{}).Where("id = ? AND replaced_at IS NULL", t.ID).Update("replaced_at", now).Error; err != nil {
		return ProgramTokens{}, err
	}
	return p.issue(ctx, row)
}

func (p Programs) byToken(tx *gorm.DB, token string) (ConnectedProgram, ConnectedProgramToken, error) {
	var t ConnectedProgramToken
	if err := tx.Where("hash = ?", HashToken(token)).First(&t).Error; err != nil {
		return ConnectedProgram{}, t, badGrant(err)
	}
	var row ConnectedProgram
	if err := tx.First(&row, t.ProgramID).Error; err != nil {
		return row, t, badGrant(err)
	}
	return row, t, nil
}

func badGrant(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, ErrTenantNotForPrograms) {
		return ErrBadGrant
	}
	return err
}

func (p Programs) issue(ctx context.Context, row ConnectedProgram) (ProgramTokens, error) {
	tx := p.DB.WithContext(ctx)
	if _, err := p.mayWork(ctx, row.UserID, row.TenantID); err != nil {
		return ProgramTokens{}, badGrant(err)
	}
	access, expires, err := p.Signer.issueProgram(row, p.now())
	if err != nil {
		return ProgramTokens{}, err
	}
	refresh, hash, err := NewRefreshToken()
	if err != nil {
		return ProgramTokens{}, err
	}
	now := p.now()
	if err := tx.Where("program_id = ? AND expires_at < ?", row.ID, now).Delete(&ConnectedProgramToken{}).Error; err != nil {
		return ProgramTokens{}, err
	}
	if err := tx.Create(&ConnectedProgramToken{Hash: hash, ProgramID: row.ID, ExpiresAt: now.Add(RefreshLifetime)}).Error; err != nil {
		return ProgramTokens{}, err
	}
	return ProgramTokens{Program: row, Access: access, Expires: expires, Refresh: refresh}, nil
}

// issueProgram makes a program's access token, for its resource alone.
func (s *Signer) issueProgram(row ConnectedProgram, now time.Time) (string, time.Time, error) {
	expires := now.Add(AccessLifetime)
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: issuer, Subject: strconv.FormatUint(row.UserID, 10), Audience: jwt.ClaimStrings{row.Resource},
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(expires),
		},
		TenantID: strconv.FormatUint(row.TenantID, 10), Kind: kindProgram, Program: strconv.FormatUint(row.ID, 10),
	}).SignedString(s.key)
	return token, expires, err
}

// Verify is the connection an access token is of, when it is good at
// resource and has not been taken away since: a program's token stops at
// once, unlike a session's.
func (p Programs) Verify(ctx context.Context, token, resource string) (ConnectedProgram, time.Time, error) {
	var claims Claims
	_, err := jwt.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) { return p.Signer.key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer(issuer), jwt.WithAudience(resource),
		jwt.WithExpirationRequired(), jwt.WithTimeFunc(p.now))
	if err != nil || claims.Kind != kindProgram {
		return ConnectedProgram{}, time.Time{}, ErrBadGrant
	}
	id, err := strconv.ParseUint(claims.Program, 10, 64)
	if err != nil {
		return ConnectedProgram{}, time.Time{}, ErrBadGrant
	}
	tx := p.DB.WithContext(ctx)
	var row ConnectedProgram
	if err := tx.First(&row, id).Error; err != nil {
		return row, time.Time{}, badGrant(err)
	}
	if row.RevokedAt != nil || row.Resource != resource {
		return row, time.Time{}, ErrBadGrant
	}
	if _, err := p.mayWork(ctx, row.UserID, row.TenantID); err != nil {
		return row, time.Time{}, badGrant(err)
	}
	if now := p.now(); row.LastUsedAt == nil || now.Sub(*row.LastUsedAt) > time.Minute {
		if err := tx.Model(&ConnectedProgram{}).Where("id = ?", row.ID).Update("last_used_at", now).Error; err != nil {
			return row, time.Time{}, err
		}
	}
	return row, claims.ExpiresAt.Time, nil
}

// Tenants are the tenants a program may work in as the person: theirs, but
// the root tenant.
func (p Programs) Tenants(ctx context.Context, user uint64) ([]Tenant, error) {
	var out []Tenant
	err := p.DB.WithContext(ctx).Where("id IN (?)", p.DB.Model(&Membership{}).Select("tenant_id").Where("user_id = ? AND kind <> ?", user, KindGuest)).
		Order("name").Find(&out).Error
	return slices.DeleteFunc(out, func(t Tenant) bool { return t.ID == features.RootTenantID }), err
}

// Access is a member's access token for the server itself to work with on a
// connection's behalf, in one of the person's tenants. It is never given to
// the program. It reaches no further than the person let the program.
func (p Programs) Access(ctx context.Context, row ConnectedProgram, tenant uint64) (string, error) {
	u, err := p.mayWork(ctx, row.UserID, tenant)
	if err != nil {
		return "", err
	}
	// The connection stays, and works again once the person has agreed
	due, err := AgreementDue(ctx, p.DB, u.ID)
	if err != nil {
		return "", err
	}
	if due != nil {
		return "", ErrNeedsAgreement
	}
	token, _, err := p.Signer.issueAt(p.Signer.now(), u, tenant, row.WithinTenant)
	return token, err
}

// List is a person's connections that still work, the latest first: those
// whose program came for its tokens and has not been away too long.
func (p Programs) List(ctx context.Context, user uint64) ([]ConnectedProgram, error) {
	var out []ConnectedProgram
	tx := p.DB.WithContext(ctx)
	err := tx.Where("user_id = ? AND revoked_at IS NULL AND id IN (?)", user,
		p.DB.Model(&ConnectedProgramToken{}).Select("program_id").Where("replaced_at IS NULL AND expires_at > ?", p.now())).
		Order("id DESC").Find(&out).Error
	return out, err
}

// AllowKnowledge sets whether one of a person's connections may search their
// Volumes and Chronicles; false when it is not theirs.
func (p Programs) AllowKnowledge(ctx context.Context, user, id uint64, allow bool) (bool, error) {
	res := p.DB.WithContext(ctx).Model(&ConnectedProgram{}).Where("id = ? AND user_id = ? AND revoked_at IS NULL", id, user).Update("knowledge", allow)
	return res.RowsAffected > 0, res.Error
}

// SetSearch keeps how one of a person's connections searches, as JSON; ""
// is as their chat does. False when it is not theirs.
func (p Programs) SetSearch(ctx context.Context, user, id uint64, search string) (bool, error) {
	res := p.DB.WithContext(ctx).Model(&ConnectedProgram{}).Where("id = ? AND user_id = ? AND revoked_at IS NULL", id, user).Update("search", search)
	return res.RowsAffected > 0, res.Error
}

// SetWork keeps where one of a person's connections may keep its own work, as
// JSON; "" is nowhere. False when it is not theirs, or may only look.
func (p Programs) SetWork(ctx context.Context, user, id uint64, work string) (bool, error) {
	return p.setPlace(ctx, user, id, "work", work)
}

// SetNotes is SetWork for where it keeps its notes.
func (p Programs) SetNotes(ctx context.Context, user, id uint64, notes string) (bool, error) {
	return p.setPlace(ctx, user, id, "notes", notes)
}

// Note is what a program keeps for a person in a place under a name, nil when
// there is nothing.
func (p Programs) Note(ctx context.Context, user, tenant uint64, place, name string) (*ProgramNote, error) {
	var n ProgramNote
	err := p.DB.WithContext(ctx).Where("user_id = ? AND tenant_id = ? AND place = ? AND name = ?", user, tenant, place, name).First(&n).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &n, err
}

// SaveNote keeps where a note is and what it was; of two that start the same
// one at once, the first stays and both are given it.
func (p Programs) SaveNote(ctx context.Context, n ProgramNote) (*ProgramNote, error) {
	if n.ID != 0 {
		return &n, p.DB.WithContext(ctx).Model(&ProgramNote{}).Where("id = ?", n.ID).Updates(map[string]any{"ref": n.Ref, "hash": n.Hash}).Error
	}
	if err := p.DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&n).Error; err != nil {
		return nil, err
	}
	return p.Note(ctx, n.UserID, n.TenantID, n.Place, n.Name)
}

// ForgetNote forgets where a note was.
func (p Programs) ForgetNote(ctx context.Context, id uint64) error {
	return p.DB.WithContext(ctx).Unscoped().Delete(&ProgramNote{}, id).Error
}

func (p Programs) setPlace(ctx context.Context, user, id uint64, column, place string) (bool, error) {
	tx := p.DB.WithContext(ctx).Model(&ConnectedProgram{}).Where("id = ? AND user_id = ? AND revoked_at IS NULL", id, user)
	if place != "" {
		tx = tx.Where("changes = ?", true)
	}
	res := tx.Update(column, place)
	return res.RowsAffected > 0, res.Error
}

// Disconnect ends one of a person's connections; false when it is not
// theirs.
func (p Programs) Disconnect(ctx context.Context, user, id uint64) (bool, error) {
	res := p.DB.WithContext(ctx).Model(&ConnectedProgram{}).Where("id = ? AND user_id = ? AND revoked_at IS NULL", id, user).Update("revoked_at", p.now())
	return res.RowsAffected > 0, res.Error
}

// DisconnectToken ends the connection of a refresh token, as its program
// asks; nothing when it is unknown or another program's.
func (p Programs) DisconnectToken(ctx context.Context, client, token string) error {
	tx := p.DB.WithContext(ctx)
	row, _, err := p.byToken(tx, token)
	if errors.Is(err, ErrBadGrant) || err == nil && row.Client != client {
		return nil
	}
	if err != nil {
		return err
	}
	return p.revoke(tx, row.ID)
}

func (p Programs) revoke(tx *gorm.DB, id uint64) error {
	return tx.Model(&ConnectedProgram{}).Where("id = ? AND revoked_at IS NULL", id).Update("revoked_at", p.now()).Error
}

// revokePrograms ends the connections made as a user: those starting in one
// tenant, or all of them when tenant is 0.
func revokePrograms(tx *gorm.DB, user, tenant uint64, now time.Time) error {
	q := tx.Model(&ConnectedProgram{}).Where("user_id = ? AND revoked_at IS NULL", user)
	if tenant != 0 {
		q = q.Where("tenant_id = ?", tenant)
	}
	return q.Update("revoked_at", now).Error
}
