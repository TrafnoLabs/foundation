package identityhandlers

import (
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	"github.com/gin-gonic/gin"
)

// setSession puts a session's tokens in their cookies: HTTP-only,
// SameSite=Strict, and Secure when the request came over HTTPS. A session
// without a new refresh token keeps the browser's.
func setSession(c *gin.Context, s identity.Session) {
	setCookie(c, identity.AccessCookie, s.Access, identity.AccessPath, s.AccessExpires)
	if s.Refresh != "" {
		setCookie(c, identity.RefreshCookie, s.Refresh, identity.RefreshPath, s.RefreshExpires)
	}
}

// SetSession is setSession for the other handlers that start one (forge
// 88g: accepting an invitation).
func SetSession(c *gin.Context, s identity.Session) { setSession(c, s) }

// RefusedOnGuestHost is refusedOnGuestHost for them.
func RefusedOnGuestHost(c *gin.Context) bool { return refusedOnGuestHost(c) }

// RetryAfter tells the browser when to try again, in whole seconds, on an
// answer that refuses for now; nothing for 0.
func RetryAfter(c *gin.Context, d time.Duration) {
	if d > 0 {
		c.Header("Retry-After", strconv.Itoa(int(math.Ceil(d.Seconds()))))
	}
}

// clearSession removes both cookies.
func clearSession(c *gin.Context) {
	setCookie(c, identity.AccessCookie, "", identity.AccessPath, time.Unix(0, 0))
	setCookie(c, identity.RefreshCookie, "", identity.RefreshPath, time.Unix(0, 0))
}

func setCookie(c *gin.Context, name, value, path string, expires time.Time) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: name, Value: value, Path: path, Expires: expires,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https",
	})
}

// refreshToken is the request's refresh cookie, or "".
func refreshToken(c *gin.Context) string {
	cookie, err := c.Request.Cookie(identity.RefreshCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// deviceCookie tells a browser that opened a personal side from others
// (forge 79a-3). It lets nobody in.
const (
	deviceCookie = "foundation_device"
	deviceFor    = 400 * 24 * time.Hour // as long as browsers keep one
)

func browser(c *gin.Context) identityservice.Browser {
	b := identityservice.Browser{Name: c.Request.UserAgent()}
	if cookie, err := c.Request.Cookie(deviceCookie); err == nil {
		b.Device = cookie.Value
	}
	return b
}

func keepDevice(c *gin.Context, token string) {
	if token != "" {
		setCookie(c, deviceCookie, token, identity.RefreshPath, time.Now().Add(deviceFor))
	}
}

// RefreshToken is refreshToken for the other handlers.
func RefreshToken(c *gin.Context) string { return refreshToken(c) }

// refusedOnGuestHost answers 403 wrong_host when the request came to a
// guest host, where only guests sign in (forge 68b-1), and says whether it
// did.
func refusedOnGuestHost(c *gin.Context) bool {
	if !identity.OnGuestHost(c.Request) {
		return false
	}
	c.JSON(http.StatusForbidden, gin.H{"message": "this address is for guests; members sign in at the workbench's address", "errorCode": "wrong_host"})
	return true
}
