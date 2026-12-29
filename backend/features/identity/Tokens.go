package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
)

// Lifetimes of a session's two tokens (MultiTenant.md question 2).
const (
	AccessLifetime  = 15 * time.Minute
	RefreshLifetime = 30 * 24 * time.Hour
	// RefreshGrace is how long a rotated refresh token still gives a new
	// access token, without revoking its family: two browser tabs refreshing
	// at once both send the old one.
	RefreshGrace = 30 * time.Second
)

const issuer = "foundation"

// Claims are an access token's: the user (subject), the active tenant and
// the user's policy version. Grants are never in the
// token (RBAC.md › Evaluation).
type Claims struct {
	jwt.RegisteredClaims
	TenantID      string `json:"tid"`
	PolicyVersion int    `json:"pv"`
	// Kind is guest for a guest session (forge 68b-1), which has no
	// tenant; empty for a member's.
	Kind string `json:"knd,omitempty"`
	// At is when it was made, in milliseconds (forge 88l-2): iat has only
	// seconds.
	At int64 `json:"at,omitempty"`
	// Program is the connection of a program's token (forge 077e-1).
	Program string `json:"pid,omitempty"`
	// Within holds the principal to its tenant (forge 77g-2): a token the
	// server made to work for a program connected without the person's roles
	// over the whole deployment.
	Within bool `json:"wtn,omitempty"`
}

// KindGuestSession is a guest session's token kind (forge 68b-1).
const KindGuestSession = "guest"

// Signer signs and verifies access tokens with HMAC-SHA256.
type Signer struct {
	key    []byte
	now    func() time.Time
	cipher *config.Cipher
}

// NewSigner signs with key.
func NewSigner(key []byte) *Signer {
	sum := sha256.Sum256(append([]byte("identity cipher"), key...))
	cipher, _ := config.NewCipher(sum[:]) // 32 bytes always do
	return &Signer{key: key, now: time.Now, cipher: cipher}
}

// Cipher seals what else identity keeps (forge 88l-2: authenticator apps'
// secrets): the one the signing key was loaded with.
func (s *Signer) Cipher() *config.Cipher { return s.cipher }

// LoadSigner reads the signing key from the application database, sealed
// by cipher, making one on first use.
func LoadSigner(gdb *gorm.DB, cipher *config.Cipher) (*Signer, error) {
	var row SigningKey
	err := gdb.First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		sealed, err := cipher.Encrypt("identity", "signingKey", base64.StdEncoding.EncodeToString(key))
		if err != nil {
			return nil, err
		}
		if err := gdb.Create(&SigningKey{Sealed: sealed}).Error; err != nil {
			return nil, err
		}
		return sealing(key, cipher), nil
	}
	if err != nil {
		return nil, err
	}
	plain, err := cipher.Decrypt("identity", "signingKey", row.Sealed)
	if err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(plain)
	if err != nil {
		return nil, err
	}
	return sealing(key, cipher), nil
}

func sealing(key []byte, cipher *config.Cipher) *Signer {
	s := NewSigner(key)
	s.cipher = cipher
	return s
}

// Issue makes an access token for u in tenant, and its expiry. Tenant 0
// is a guest session (forge 68b-1): a guest token, which only
// VerifyGuest accepts.
func (s *Signer) Issue(u User, tenant uint64) (string, time.Time, error) {
	return s.issueAt(s.now(), u, tenant, false)
}

func (s *Signer) issueAt(now time.Time, u User, tenant uint64, within bool) (string, time.Time, error) {
	expires := now.Add(AccessLifetime)
	claims := Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Subject:   strconv.FormatUint(u.ID, 10),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expires),
		},
		TenantID:      strconv.FormatUint(tenant, 10),
		PolicyVersion: u.PolicyVersion,
		At:            now.UnixMilli(),
		Within:        within,
	}
	if tenant == 0 {
		claims.Kind = KindGuestSession
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.key)
	return token, expires, err
}

// ErrExpired is Verify's error for a token that was valid but has expired,
// which rest.RequireUser answers with session_expired.
var ErrExpired = rest.ErrExpired

// ErrWrongKind is a member token given where a guest's is wanted, or the
// reverse (forge 68b-1).
var ErrWrongKind = errors.New("identity: a token of the other kind of session")

// Verify checks a member's access token and returns its principal; a
// guest's is refused (forge 68b-1).
func (s *Signer) Verify(token string) (features.Principal, error) {
	p, kind, err := s.verify(token)
	if err == nil && kind != "" {
		return features.Principal{}, ErrWrongKind
	}
	return p, err
}

// VerifyGuest checks a guest session's access token (forge 68b-1): its
// principal is the user with no tenant, marked a guest. A member's token
// is refused.
func (s *Signer) VerifyGuest(token string) (features.Principal, error) {
	p, kind, err := s.verify(token)
	if err == nil && kind != KindGuestSession {
		return features.Principal{}, ErrWrongKind
	}
	p.Guest = err == nil
	return p, err
}

func (s *Signer) verify(token string) (features.Principal, string, error) {
	var claims Claims
	_, err := jwt.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) { return s.key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer(issuer),
		jwt.WithExpirationRequired(), jwt.WithTimeFunc(s.now))
	if errors.Is(err, jwt.ErrTokenExpired) {
		return features.Principal{}, "", ErrExpired
	}
	if err != nil {
		return features.Principal{}, "", err
	}
	user, err := strconv.ParseUint(claims.Subject, 10, 64)
	if err != nil {
		return features.Principal{}, "", err
	}
	tenant, err := strconv.ParseUint(claims.TenantID, 10, 64)
	if err != nil {
		return features.Principal{}, "", err
	}
	if (tenant == 0) != (claims.Kind == KindGuestSession) {
		return features.Principal{}, "", ErrWrongKind
	}
	since := claims.At
	if since == 0 && claims.IssuedAt != nil { // made before forge 88l-2
		since = claims.IssuedAt.UnixMilli()
	}
	return features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: tenant, Since: since, WithinTenant: claims.Within}, claims.Kind, nil
}

// NewRefreshToken makes a random refresh token: what the cookie holds, and
// the hash stored in its place.
func NewRefreshToken() (token, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token), nil
}

// HashToken is the stored form of a refresh token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
