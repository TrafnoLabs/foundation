package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/connectors"
)

// A person's own pictures come with the same guard as pages (forge 74e-1).
func TestPicture(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/owl.jpg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("jpeg bytes"))
	})
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/owl.jpg", http.StatusFound) })
	mux.HandleFunc("/inside", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
	})
	mux.HandleFunc("/page", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>not a picture</html>")) })
	mux.HandleFunc("/big.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(bytes.Repeat([]byte("x"), MaxPicture+10))
	})
	mux.HandleFunc("/busy.jpg", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	f := NewFetcher(Memory(), Hosts{host: true})
	f.Gap = 0
	for _, path := range []string{"/owl.jpg", "/moved"} {
		if r, e := f.Picture(t.Context(), 1, srv.URL+path); e != nil || string(r.Body) != "jpeg bytes" || r.ContentType != "image/jpeg" {
			t.Fatalf("%s: %v %+v", path, e, r)
		}
	}
	for path, code := range map[string]string{"/inside": connectors.CodeRefused, "/page": connectors.CodeRefused, "/big.png": connectors.CodeRefused, "/gone.jpg": connectors.CodeNotFound, "/busy.jpg": connectors.CodeUnavailable} {
		if _, e := f.Picture(t.Context(), 1, srv.URL+path); e == nil || string(e.Code) != code {
			t.Errorf("%s: %v, want %s", path, e, code)
		}
	}
	// nothing inside the network, said outright or behind a name
	for _, u := range []string{"http://127.0.0.1:8222/a.jpg", "http://10.0.0.4/a.jpg", "http://[::1]/a.jpg", "file:///etc/passwd", "http://169.254.169.254/a.jpg"} {
		if _, e := f.Picture(t.Context(), 1, u); e == nil {
			t.Errorf("%s was fetched", u)
		}
	}
}
