package volumehandlers

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/gin-gonic/gin"
)

// oneFile is a Volume service holding what ReadFile gives, which keeps what
// it was asked.
type oneFile struct {
	volumeservice.Service
	name, typ, content string
	asked              volumeservice.ReadFileArgs
	piece              volumeservice.UploadPieceArgs
}

type seeker struct{ *bytes.Reader }

func (seeker) Close() error { return nil }

func (s *oneFile) ReadFile(args volumeservice.ReadFileArgs) volumeservice.ReadFileResponse {
	s.asked = args
	return volumeservice.ReadFileResponse{Common: features.OK(), Name: s.name,
		Entry:   volumeservice.FileEntry{Name: "x", Type: s.typ, Size: int64(len(s.content)), Modified: time.Unix(1_800_000_000, 0)},
		Content: seeker{bytes.NewReader([]byte(s.content))}}
}

func (s *oneFile) UploadPiece(args volumeservice.UploadPieceArgs) volumeservice.UploadPieceResponse {
	s.piece = args
	return volumeservice.UploadPieceResponse{Common: features.OK()}
}

func ask(s volumeservice.Service, method, url string, header map[string]string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	(&VolumeHandler{}).Register(r, s)
	req := httptest.NewRequest(method, url, strings.NewReader("abc"))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// TestReadFile: a file is a download, a PDF shown only when asked, a part of
// it given alone, and nothing sent again that the browser still has.
func TestReadFile(t *testing.T) {
	s := &oneFile{name: "Résumé.pdf", typ: "pdf", content: "%PDF-1.7 and more"}
	w := ask(s, "GET", "/kb/files/content?path=handbook%2FHR%2FR%C3%A9sum%C3%A9.pdf", nil)
	if w.Code != 200 || w.Body.String() != s.content || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	if strings.Join(s.asked.Path.Folders(), "/") != "handbook/HR/Résumé" || s.asked.Type != "pdf" {
		t.Errorf("asked for %+v", s.asked.Path)
	}
	w = ask(s, "GET", "/kb/files/content?path=v%2Fa.pdf&inline=1", map[string]string{"Range": "bytes=5-7"})
	if w.Code != http.StatusPartialContent || w.Body.String() != "1.7" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "inline") {
		t.Errorf("a part: %d %q %v", w.Code, w.Body, w.Header())
	}
	if w = ask(s, "GET", "/kb/files/content?path=v%2Fa.pdf", map[string]string{"If-None-Match": w.Header().Get("ETag")}); w.Code != http.StatusNotModified {
		t.Errorf("asked again: %d", w.Code)
	}
	word := &oneFile{name: "a.docx", typ: "word", content: "PK"}
	if w = ask(word, "GET", "/kb/files/content?path=v%2Fa.docx&inline=1", nil); !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
		t.Errorf("a Word file is shown: %v", w.Header())
	}
	if w = ask(word, "GET", "/kb/files/content?path=v%2Fa.exe", nil); w.Code != 404 {
		t.Errorf("another kind: %d", w.Code)
	}
}

// TestUploadPiece: the body is the piece, and its folder and place are in the
// address.
func TestUploadPiece(t *testing.T) {
	s := &oneFile{}
	if w := ask(s, "POST", "/kb/files/pieces/abc123/2?folder=handbook%2FHR", nil); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	raw, _ := io.ReadAll(s.piece.Content)
	if s.piece.Upload != "abc123" || s.piece.Index != 2 || strings.Join(s.piece.Path.Folders(), "/") != "handbook/HR" || string(raw) != "abc" {
		t.Errorf("%+v", s.piece)
	}
	if w := ask(s, "POST", "/kb/files/pieces/abc123/x", nil); w.Code != 400 {
		t.Errorf("no place: %d", w.Code)
	}
}
