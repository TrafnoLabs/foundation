// Package gtmprefs serves the preference centre at /prefs/<token> (forge
// 62b-2): a contact opens the link from an email, without an account, and
// chooses the topics they get, unsubscribes from everything, or confirms a
// double opt-in. The token is signed for one contact of one tenant and
// expires; it lets its holder change only that contact's consents. Every
// change is recorded as a new gtmConsent through gtm.consent.record, as the
// Go to market app; the signing key lives in the tenant's JetStream, so
// every process shares it.
package gtmprefs

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// Path is where the preference centre is served; a link is Path + token.
const Path = "/prefs/"

// TTL is how long a preferences link works.
const TTL = 365 * 24 * time.Hour

// JetStreamFor gives a tenant's JetStream.
type JetStreamFor func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)

func keysBucket(tenant uint64) string { return fmt.Sprintf("gtm_keys_%d", tenant) }

// Key is the tenant's key for signing preferences links: made once, shared
// by every process.
func Key(ctx context.Context, js JetStreamFor, tenant uint64) ([]byte, error) {
	if js == nil {
		return nil, errors.New("no JetStream")
	}
	s, err := js(ctx, tenant)
	if err != nil {
		return nil, err
	}
	bucket := keysBucket(tenant)
	kv, err := s.KeyValue(ctx, bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = s.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: bucket, History: 1, Description: "Preferences links' signing key"}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = s.KeyValue(ctx, bucket)
		}
	}
	if err != nil {
		return nil, err
	}
	if e, err := kv.Get(ctx, "prefs"); err == nil {
		return e.Value(), nil
	} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, err
	}
	k := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, k); err != nil {
		return nil, err
	}
	if _, err := kv.Create(ctx, "prefs", k); err != nil && !errors.Is(err, jetstream.ErrKeyExists) {
		return nil, err
	}
	e, err := kv.Get(ctx, "prefs")
	if err != nil {
		return nil, err
	}
	return e.Value(), nil
}

func mac(k []byte, tenant uint64, contact string, exp int64) string {
	h := hmac.New(sha256.New, k)
	fmt.Fprintf(h, "prefs|%d|%s|%d", tenant, contact, exp)
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// validID tells whether s may be a contact's record id.
func validID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// Make is a token for one contact of a tenant, working until exp:
// p<tenant>_<contact>_<exp unix>_<mac>.
func Make(k []byte, tenant uint64, contact string, exp time.Time) (string, error) {
	if !validID(contact) || tenant == 0 {
		return "", errors.New("not a contact id")
	}
	e := exp.Unix()
	return fmt.Sprintf("p%d_%s_%d_%s", tenant, contact, e, mac(k, tenant, contact, e)), nil
}

// TenantOf is the tenant a token names, or false for a token that is not
// one; it says nothing of its signature.
func TenantOf(token string) (uint64, bool) {
	t, _, ok := strings.Cut(token, "_")
	if !ok || len(t) < 2 || t[0] != 'p' {
		return 0, false
	}
	id, err := strconv.ParseUint(t[1:], 10, 64)
	return id, err == nil && id != 0
}

// Errors a token is refused with.
var (
	ErrMalformed = errors.New("not a preferences link")
	ErrForged    = errors.New("the link's signature does not match")
	ErrExpired   = errors.New("the link has expired")
)

// Parse checks a token's signature and expiry and gives its contact.
func Parse(k []byte, token string, now time.Time) (tenant uint64, contact string, err error) {
	tenant, ok := TenantOf(token)
	if !ok {
		return 0, "", ErrMalformed
	}
	_, rest, _ := strings.Cut(token, "_")
	i := strings.LastIndex(rest, "_")
	if i < 0 {
		return 0, "", ErrMalformed
	}
	sig := rest[i+1:]
	rest = rest[:i]
	j := strings.LastIndex(rest, "_")
	if j < 0 {
		return 0, "", ErrMalformed
	}
	contact = rest[:j]
	exp, err := strconv.ParseInt(rest[j+1:], 10, 64)
	if err != nil || !validID(contact) || len(sig) != 32 {
		return 0, "", ErrMalformed
	}
	if !hmac.Equal([]byte(sig), []byte(mac(k, tenant, contact, exp))) {
		return 0, "", ErrForged
	}
	if !now.Before(time.Unix(exp, 0)) {
		return 0, "", ErrExpired
	}
	return tenant, contact, nil
}
