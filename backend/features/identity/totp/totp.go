// Package totp is the codes an authenticator app shows (RFC 6238): six
// digits that change every 30 seconds, made from a secret the app and the
// server share, with HMAC-SHA-1 as every such app does (forge 88l-2).
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	period = 30
	digits = 6
	// skew is how many steps a clock may be off either way.
	skew = 1
)

var encoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewKey is a new 160-bit secret, in the base32 that apps take.
func NewKey() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return encoding.EncodeToString(b), nil
}

// StepAt is t's time step.
func StepAt(t time.Time) int64 { return t.Unix() / period }

// Code is key's code in a time step.
func Code(key string, step int64) (string, error) {
	secret, err := encoding.DecodeString(strings.TrimRight(strings.ToUpper(strings.ReplaceAll(key, " ", "")), "="))
	if err != nil || len(secret) == 0 {
		return "", fmt.Errorf("not an authenticator key")
	}
	return code(secret, step, digits), nil
}

func code(secret []byte, step int64, digits int) string {
	mac := hmac.New(sha1.New, secret)
	_ = binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[at:]) & 0x7fffffff
	mod := uint32(1)
	for range digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, n%mod)
}

// Check is the time step given is the code of, near now and after last (the
// step of the last code taken); false when it is none's.
func Check(key, given string, now time.Time, last int64) (int64, bool) {
	given = strings.ReplaceAll(strings.TrimSpace(given), " ", "")
	at, found := int64(0), false
	for step := StepAt(now) - skew; step <= StepAt(now)+skew; step++ {
		want, err := Code(key, step)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(given)) == 1 && step > last {
			at, found = step, true
		}
	}
	return at, found
}

// URI is what the picture an app scans says.
func URI(issuer, account, key string) string {
	q := url.Values{"secret": {key}, "issuer": {issuer}}
	return "otpauth://totp/" + url.PathEscape(issuer) + ":" + url.PathEscape(account) + "?" + strings.ReplaceAll(q.Encode(), "+", "%20")
}
