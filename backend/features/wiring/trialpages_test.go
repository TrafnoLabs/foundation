package wiring

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"github.com/gin-gonic/gin"
)

// The public pages of a trial say so and can be reported, whatever feature
// draws them; its files, and everybody else's pages, are as they were.
func TestOnTrial(t *testing.T) {
	trial.Set(map[uint64]trial.Limits{42: {Members: 3}})
	t.Cleanup(func() { trial.Set(nil) })
	r := gin.New()
	g := r.Group("", onTrial)
	g.GET("/f/:token", func(c *gin.Context) {
		if c.GetHeader("Accept-Encoding") != "" && strings.Contains(c.Param("token"), "42") {
			t.Error("the page may come packed")
		}
		c.Header("X-Robots-Tag", "noindex")
		c.Data(http.StatusTeapot, "text/html; charset=utf-8", []byte("<body><p>hello</p></body></html>"))
	})
	g.GET("/part/:tenant", func(c *gin.Context) { c.Data(http.StatusOK, "text/html", []byte("<li>one</li>")) })
	g.GET("/i/:tenant", func(c *gin.Context) { c.Data(http.StatusOK, "image/png", []byte("</body>")) })
	g.GET("/to/:tenant", func(c *gin.Context) { c.Redirect(http.StatusSeeOther, "/elsewhere") })
	g.GET("/none/:tenant", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		r.ServeHTTP(w, req)
		return w
	}
	w := get("/f/f42_ab<c")
	body := w.Body.String()
	if w.Code != http.StatusTeapot || w.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Errorf("%d %v", w.Code, w.Header())
	}
	if !strings.HasPrefix(body, "<body><p>hello</p><p ") || !strings.HasSuffix(body, "</p></body></html>") || !strings.Contains(body, "Trial workspace") || !strings.Contains(body, `href="/report?page=%2Ff%2Ff42_ab%3Cc"`) {
		t.Errorf("the page: %s", body)
	}
	if w := get("/f/f43_abc"); strings.Contains(w.Body.String(), "Trial") || w.Header().Get("X-Robots-Tag") != "noindex" {
		t.Errorf("another's: %s", w.Body)
	}
	if w := get("/part/42"); w.Body.String() != "<li>one</li>" {
		t.Errorf("a part of a page: %s", w.Body)
	}
	if w := get("/i/42"); w.Body.String() != "</body>" || w.Header().Get("X-Robots-Tag") == "" {
		t.Errorf("a picture: %s", w.Body)
	}
	if w := get("/to/42"); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/elsewhere" {
		t.Errorf("elsewhere: %d", w.Code)
	}
	if w := get("/none/42"); w.Code != http.StatusNoContent {
		t.Errorf("nothing: %d", w.Code)
	}
}
