package connections_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors/oauth"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

// The provider's page sends a browser back without the session's
// SameSite=Strict cookie: the callback loads itself once more from this
// site before it decides anything, and a browser that really has no
// session is told so.
func TestOAuthCallbackFromAnotherSite(t *testing.T) {
	f, prov, od := oauthSetup(t)
	c := f.create(map[string]any{"type": "test.oauth", "name": "Ann's", "settings": map[string]any{"label": "a"}})
	r := gin.New()
	r.Use(rest.Middleware(rest.WithAuthenticate(func(r *http.Request) (features.Principal, error) {
		if _, err := r.Cookie("session"); err != nil {
			return features.AnonymousPrincipal(), nil
		}
		return args().Principal, nil
	})))
	oauth.Register(r.Group("/api/v1"), func() oauth.Deps { return od })
	srv := httptest.NewServer(r)
	defer srv.Close()
	get := func(q url.Values, session bool) string {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, srv.URL+oauth.CallbackPath+"?"+q.Encode(), nil)
		if session {
			req.AddCookie(&http.Cookie{Name: "session", Value: "x"})
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return string(body)
	}
	u, err := oauth.Start(args(), od, c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	_, q, err := prov.Consent(u)
	if err != nil {
		t.Fatal(err)
	}
	if body := get(q, false); !strings.Contains(body, "window.location.replace(to.href)") || strings.Contains(body, "failed") {
		t.Fatalf("the first load, without the session: %s", body)
	}
	q.Set("again", "1")
	if body := get(q, false); !strings.Contains(body, "The sign-in failed") {
		t.Fatalf("no session on the second load either: %s", body)
	}
	if body := get(q, true); !strings.Contains(body, "Signed in as ann@example.com") {
		t.Fatalf("the second load: %s", body)
	}
}

// The app's name is taken from its whole address too.
func TestAppPageForAnAddress(t *testing.T) {
	_, prov, _ := oauthSetup(t)
	p := prov.Provider()
	for _, app := range []string{"axiom-test", " https://example.com/apps/axiom-test/ "} {
		if got := p.AppPageFor(app); got != "https://example.com/apps/axiom-test/add" {
			t.Errorf("AppPageFor(%q) = %s", app, got)
		}
	}
}
