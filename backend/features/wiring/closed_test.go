package wiring

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"github.com/gin-gonic/gin"
)

// A deleted tenant's public addresses answer nothing, whichever feature's
// they are; another tenant's do.
func TestClosedPages(t *testing.T) {
	defer tenancy.Set(nil)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Group("", notClosed).GET("/*any", func(c *gin.Context) { c.String(http.StatusOK, "here") })
	code := func(path string) int {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w.Code
	}
	const closed = "131206742859213227"
	if got := code("/f/f" + closed + "_4029fa"); got != http.StatusOK {
		t.Fatalf("an open tenant's form: %d", got)
	}
	tenancy.Set([]tenancy.State{{Tenant: 131206742859213227, Closed: true}, {Tenant: 7}})
	for path, want := range map[string]int{
		"/f/f" + closed + "_4029fa": 404, "/p/" + closed + "/spring": 404, "/shop/" + closed + "/main/cart": 404,
		"/f/f131206742911192558_4029fa": 200, "/p/7/spring": 200, "/f/f1312067428592132271_4": 200,
	} {
		if got := code(path); got != want {
			t.Errorf("%s: %d, not %d", path, got, want)
		}
	}
}
