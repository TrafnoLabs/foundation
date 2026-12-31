package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/gin-gonic/gin"
)

func router(handler gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Middleware())
	r.POST("/x", handler)
	return r
}

func TestTraceAndPrincipal(t *testing.T) {
	var args features.ServiceArgs
	r := router(func(c *gin.Context) {
		args = Args(c)
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodPost, "/x", nil)
	req.Header.Set(TraceHeader, "browser-trace-1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if got := w.Header().Get(TraceHeader); got != "browser-trace-1" {
		t.Errorf("echoed trace = %q", got)
	}
	if logging.TraceFrom(args.Ctx) != "browser-trace-1" {
		t.Errorf("context trace = %q", logging.TraceFrom(args.Ctx))
	}
	if args.Principal != features.LocalPrincipal() {
		t.Errorf("principal = %+v", args.Principal)
	}

	// A missing or unsafe header gets a new trace
	req = httptest.NewRequest(http.MethodPost, "/x", nil)
	req.Header.Set(TraceHeader, "bad trace\n")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if got := w.Header().Get(TraceHeader); len(got) != 32 {
		t.Errorf("new trace = %q", got)
	}
}

func TestBindFailure(t *testing.T) {
	r := router(func(c *gin.Context) {
		var req struct{ N int }
		if _, ok := Bind(c, &req); ok {
			c.Status(http.StatusNoContent)
		}
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"N":"x"}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", w.Code)
	}
	var body map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body["errorCode"] != "bad_request" || body["message"] == "" {
		t.Errorf("body = %v", body)
	}
	if _, ok := body["trace"]; ok {
		t.Error("the trace must not be in the body")
	}
}

// What people do with their account and with a tenant of their own is logged
// for no tenant: a business reads its own log (forge 79e-1).
func TestPersonsRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Middleware())
	var tenant, user string
	for _, route := range []string{"/api/v1/identity/tenants/make-personal", "/api/v1/identity/switch-tenant", "/api/v1/identity/private-address/give", "/api/v1/apps/catalog/personal", "/api/v1/apps/catalog/pay-personal", "/api/v1/identity/tenants/add-member", "/api/v1/apps/catalog/list"} {
		r.POST(route, func(c *gin.Context) { tenant, user = logging.Who(c.Request.Context()) })
		want := ""
		if strings.HasSuffix(route, "add-member") || strings.HasSuffix(route, "list") {
			want = "1"
		}
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, route, nil))
		if tenant != want || user != "1" {
			t.Errorf("%s is logged for tenant %q and user %q, not tenant %q", route, tenant, user, want)
		}
	}
}

// A request that changes something speaks for the person signed in only
// when one of the app's own pages made it.
func TestFromElsewhere(t *testing.T) {
	var got features.Principal
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Middleware())
	h := func(c *gin.Context) {
		got = Args(c).Principal
		c.Status(http.StatusNoContent)
	}
	r.POST("/x", h)
	r.GET("/x", h)
	for _, tc := range []struct {
		method, site string
		own          bool
	}{
		{http.MethodPost, "", true}, // a program, or a browser that does not say
		{http.MethodPost, "same-origin", true},
		{http.MethodPost, "none", true},
		{http.MethodPost, "cross-site", false},
		{http.MethodPost, "same-site", false}, // another host of the same domain
		{http.MethodGet, "cross-site", true},  // a link followed from elsewhere reads as before
	} {
		req := httptest.NewRequest(tc.method, "/x", nil)
		if tc.site != "" {
			req.Header.Set("Sec-Fetch-Site", tc.site)
		}
		r.ServeHTTP(httptest.NewRecorder(), req)
		if own := got == features.LocalPrincipal(); own != tc.own {
			t.Errorf("%s with Sec-Fetch-Site %q: principal %+v, own = %v, want %v", tc.method, tc.site, got, own, tc.own)
		}
		if !tc.own && got != features.AnonymousPrincipal() {
			t.Errorf("%s with Sec-Fetch-Site %q: principal %+v, want nobody", tc.method, tc.site, got)
		}
	}
}

// Who is held back reaches nothing behind RequireUser, and services are not
// people (forge 88n).
func TestHeld(t *testing.T) {
	t.Cleanup(func() { SetHeld(nil) })
	SetHeld(func(_ context.Context, p features.Principal) error {
		if p.UserID == 7 {
			return logging.In("test").Code("agreement_needed").Public("Accept it first").New("held")
		}
		return nil
	})
	for _, tc := range []struct {
		p    features.Principal
		code int
	}{
		{features.Principal{Kind: features.PrincipalUser, UserID: 7, TenantID: 1}, 403},
		{features.Principal{Kind: features.PrincipalUser, UserID: 8, TenantID: 1}, 200},
		{features.ServicePrincipal(1), 200},
		{features.AnonymousPrincipal(), 401},
	} {
		r := NewRouter()
		r.Use(Middleware(WithAuthenticate(func(*http.Request) (features.Principal, error) { return tc.p, nil })))
		r.GET("/x", RequireUser(), func(c *gin.Context) { c.Status(200) })
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))
		if w.Code != tc.code || tc.code == 403 && !strings.Contains(w.Body.String(), `"errorCode":"agreement_needed"`) {
			t.Errorf("%+v: %d %s", tc.p, w.Code, w.Body)
		}
	}
}
