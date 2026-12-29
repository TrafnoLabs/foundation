package wiring

import (
	"bytes"
	"html"
	"net/http"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/signup"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"github.com/gin-gonic/gin"
)

// onTrial marks the public pages of a tenant in its free trial (forge
// 88k-5c): anybody with a card can make one under Axiom's own address, so
// each says what it is and where to report it, and no search engine shows
// it. The feature that draws a page knows nothing of this.
func onTrial(c *gin.Context) {
	for _, n := range numbers.FindAllString(c.Request.URL.Path, -1) {
		if id, err := strconv.ParseUint(n, 10, 64); err != nil || !trial.In(id) {
			continue
		}
		c.Request.Header.Del("Accept-Encoding") // a page is marked before it is packed
		w := &marked{ResponseWriter: c.Writer, path: c.Request.URL.Path}
		c.Writer = w
		c.Next()
		w.finish()
		return
	}
}

// marked keeps a page back until it is whole; anything else goes through.
type marked struct {
	gin.ResponseWriter
	path  string
	begun bool
	page  *bytes.Buffer // nil unless it is a page
}

func (w *marked) begin() {
	if w.begun {
		return
	}
	w.begun = true
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	if strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") && w.Header().Get("Content-Encoding") == "" {
		w.page = &bytes.Buffer{}
	}
}

func (w *marked) Write(b []byte) (int, error) {
	if w.begin(); w.page != nil {
		return w.page.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

func (w *marked) WriteString(s string) (int, error) { return w.Write([]byte(s)) }

func (w *marked) WriteHeaderNow() {
	if w.begin(); w.page == nil {
		w.ResponseWriter.WriteHeaderNow()
	}
}

func (w *marked) Flush() {
	if w.begin(); w.page == nil {
		w.ResponseWriter.Flush()
	}
}

// Unwrap lets http.ResponseController reach what is beneath.
func (w *marked) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *marked) finish() {
	if w.page == nil {
		return
	}
	page := w.page.Bytes()
	if at := bytes.LastIndex(page, []byte("</body>")); at >= 0 {
		w.Header().Del("Content-Length")
		page = append(append(append(make([]byte, 0, len(page)+500), page[:at]...), markOf(w.path)...), page[at:]...)
	}
	_, _ = w.ResponseWriter.Write(page)
}

// markOf is the line at the foot of a page. It says no name of its own:
// whose page it is is for the page to say.
func markOf(path string) string {
	return `<p style="flex:none;box-sizing:border-box;width:100%;margin:0;padding:10px 16px;text-align:center;font:13px/1.5 system-ui,sans-serif;color:#3d3d46;background:#f1f1f5;border-top:1px solid #c7c7d0">Trial workspace, made with Axiom. ` +
		`<a style="color:#3d3d46;display:inline-block;padding:4px" href="` + html.EscapeString(signup.ReportLink(path)) + `" target="_blank" rel="nofollow noopener">Report this page</a></p>`
}
