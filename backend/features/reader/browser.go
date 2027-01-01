package reader

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// Browser keeps a reader's place and look in cookies of their own browser
// (forge 81n-5), for a book that anybody with its address reads: each
// browser has a place of its own, and the server knows nobody and keeps
// nothing. What a cookie says is its sender's word, so it is checked as any
// other input is.
type Browser struct {
	c          *gin.Context
	book, look string
}

// InBrowser is the browser a request comes from. Its place is kept for the
// addresses under book, and its look for those under look.
func InBrowser(c *gin.Context, book, look string) *Browser {
	return &Browser{c: c, book: book, look: look}
}

const (
	placeCookie = "reader_place"
	lookCookie  = "reader_look"
	// browserKeeps is the longest a browser keeps a cookie; each page read
	// begins it anew.
	browserKeeps = 400 * 24 * time.Hour
)

func (b *Browser) load(name string, v any) bool {
	got, err := b.c.Cookie(name)
	if err != nil {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(got)
	return err == nil && json.Unmarshal(raw, v) == nil
}

func (b *Browser) store(name, path string, v any) {
	raw, _ := json.Marshal(v)
	http.SetCookie(b.c.Writer, &http.Cookie{Name: name, Value: base64.RawURLEncoding.EncodeToString(raw), Path: path, MaxAge: int(browserKeeps.Seconds()),
		HttpOnly: true, Secure: b.c.Request.TLS != nil || b.c.GetHeader("X-Forwarded-Proto") == "https", SameSite: http.SameSiteLaxMode})
}
