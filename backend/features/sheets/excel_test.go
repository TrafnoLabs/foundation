package sheets

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/SgtFlame/foundation/backend/features/text/xlsx"
)

// A person's spreadsheet goes out as an Excel file and comes back the same;
// a file that is none is refused in words, and a stranger is not served.
func TestExcelRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	as := features.LocalPrincipal()
	router := gin.New()
	router.Use(rest.Middleware(rest.WithAuthenticate(func(*http.Request) (features.Principal, error) { return as, nil })))
	RegisterExcel(router, func() xlsx.Converter { return xlsx.InProcess{} })
	post := func(what string, body []byte) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, ExcelPath+"/"+what, bytes.NewReader(body)))
		return w
	}
	out := post("write", []byte(`{"sheets":[{"name":"Costs","cells":[[0,0,-1,"Rent"],[0,1,-1,2600,"1300*2"]]}]}`))
	if out.Code != http.StatusOK || !strings.HasPrefix(out.Header().Get("Content-Type"), "application/vnd.openxmlformats") {
		t.Fatalf("%d %s", out.Code, out.Body)
	}
	in := post("read", out.Body.Bytes())
	if in.Code != http.StatusOK || !strings.Contains(in.Body.String(), `[0,1,-1,2600,"1300*2"]`) {
		t.Fatalf("%d %s", in.Code, in.Body)
	}
	if w := post("read", []byte("Line,Jan\n")); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "not one") {
		t.Errorf("text: %d %s", w.Code, w.Body)
	}
	if w := post("read", make([]byte, xlsx.MaxBytes+1)); w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), "10 MB") {
		t.Errorf("large: %d %s", w.Code, w.Body)
	}
	as = features.AnonymousPrincipal()
	if w := post("read", out.Body.Bytes()); w.Code != http.StatusUnauthorized {
		t.Errorf("a stranger: %d %s", w.Code, w.Body)
	}
}
