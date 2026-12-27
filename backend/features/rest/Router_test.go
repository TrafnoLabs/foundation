package rest_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// A visitor who writes addresses into their own request is still known by
// the one the proxy saw, or by their own when there is no proxy.
func TestClientIP(t *testing.T) {
	r := rest.NewRouter()
	r.GET("/", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })
	for name, c := range map[string]struct{ from, forwarded, want string }{
		"behind the proxy":             {"10.107.0.1:5000", "203.0.113.7", "203.0.113.7"},
		"one address made up":          {"10.107.0.1:5000", "198.51.100.1, 203.0.113.7", "203.0.113.7"},
		"a private one made up":        {"127.0.0.1:5000", "10.1.1.1, 2001:db8::7", "2001:db8::7"},
		"no proxy, an address made up": {"203.0.113.9:5000", "198.51.100.1", "203.0.113.9"},
		"no proxy":                     {"127.0.0.1:5000", "", "127.0.0.1"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = c.from
		if c.forwarded != "" {
			req.Header.Set("X-Forwarded-For", c.forwarded)
		}
		w := httptest.NewRecorder()
		if r.ServeHTTP(w, req); w.Body.String() != c.want {
			t.Errorf("%s: %s, not %s", name, w.Body, c.want)
		}
	}
}

// Two visitors are told apart, but not two addresses of one IPv6 network.
func TestVisitor(t *testing.T) {
	r := rest.NewRouter()
	r.GET("/", func(c *gin.Context) { c.String(http.StatusOK, rest.Visitor(c)) })
	for from, want := range map[string]string{
		"[2001:db8:1:2:3::4]:1": "2001:db8:1:2::", "[2001:db8:1:2:ffff::9]:1": "2001:db8:1:2::", "[2001:db8:1:3::4]:1": "2001:db8:1:3::",
		"203.0.113.9:1": "203.0.113.9", "[::ffff:203.0.113.9]:1": "203.0.113.9",
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = from
		w := httptest.NewRecorder()
		if r.ServeHTTP(w, req); w.Body.String() != want {
			t.Errorf("%s is %s, not %s", from, w.Body, want)
		}
	}
}
