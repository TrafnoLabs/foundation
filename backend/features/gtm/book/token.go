// Package gtmbook is Go to market's booking pages (forge 62g-2), a kind of
// those calendar/book serves at /book/<token>.
// The page token is signed for one booking page of one tenant with the
// tenant's Go to market key (gtmprefs.Key) and does not expire: it is the
// page's public address until the page is paused. Everything runs as the
// Go to market app: the free times through its gtm.bookingSlots tool, a
// booking through gtm.booking.make, a cancellation through
// gtm.booking.cancel with the booking's secret.
package gtmbook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"

	calendarbook "github.com/SgtFlame/foundation/backend/features/calendar/book"
)

func mac(k []byte, tenant uint64, page string) string {
	h := hmac.New(sha256.New, k)
	h.Write([]byte("book|" + strconv.FormatUint(tenant, 10) + "|" + page))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil)[:18])
}

// Make is a booking page's token: b<tenant>.<page>.<mac>.
func Make(k []byte, tenant uint64, page string) (string, error) {
	if len(k) == 0 || !calendarbook.ValidID(page) {
		return "", errors.New("a token needs a key and a page id")
	}
	return "b" + strconv.FormatUint(tenant, 10) + "." + page + "." + mac(k, tenant, page), nil
}

// TenantOf reads the tenant a token names, before its key is read.
func TenantOf(token string) (uint64, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || !strings.HasPrefix(parts[0], "b") {
		return 0, false
	}
	t, err := strconv.ParseUint(parts[0][1:], 10, 64)
	return t, err == nil && t > 0
}

// Parse checks a token with the tenant's key and gives its page.
func Parse(k []byte, token string) (tenant uint64, page string, err error) {
	parts := strings.Split(token, ".")
	t, ok := TenantOf(token)
	if !ok || !calendarbook.ValidID(parts[1]) {
		return 0, "", errors.New("not a booking link")
	}
	if !hmac.Equal([]byte(parts[2]), []byte(mac(k, t, parts[1]))) {
		return 0, "", errors.New("not a booking link")
	}
	return t, parts[1], nil
}
