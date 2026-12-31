// Package drivetest is an in-memory Google Drive API (v3) for the
// docs.google type's tests (forge 35d-2), written from Drive's API
// reference: files.list with q (mimeType, trashed, name contains,
// parents), orderBy and page tokens, files.get with its media, shortcuts,
// resource keys, files.export and about.get, behind a bearer token, with Drive's error bodies.
package drivetest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// File is a file in the drive.
type File struct {
	ID       string
	Name     string
	MimeType string
	Modified string // RFC 3339
	Trashed  bool
	// Docx is what an export as Word gives
	Docx []byte
	// Parent is the folder it is in, Body what downloading it gives
	Parent string
	Body   []byte
	// Target is what a shortcut points at
	Target string
	// Key is the resource key a link to it must carry
	Key string
	// Hidden is a file the account may not open
	Hidden bool
}

// Server is the drive. Token is the access token it accepts, Account the
// account's email, PageSize the most a page holds whatever is asked (0
// for no cap).
type Server struct {
	Token    string
	Account  string
	PageSize int

	mu      sync.Mutex
	files   []File
	fail    map[string]int // path prefix → status, once
	Exports int
	// scopeless: the token was not given drive.readonly (Unscope)
	scopeless bool
	// Downloads counts the files' media asked for
	Downloads int
}

// New makes an empty drive.
func New(token, account string) *Server {
	return &Server{Token: token, Account: account, fail: map[string]int{}}
}

// Add puts files in the drive.
func (s *Server) Add(fs ...File) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files = append(s.files, fs...)
}

// Expire makes the token refused from now on.
func (s *Server) Expire() { s.mu.Lock(); s.Token = "expired-" + s.Token; s.mu.Unlock() }

// Unscope makes the token one that may not read the drive, or, with false,
// one that may again.
func (s *Server) Unscope(on bool) { s.mu.Lock(); s.scopeless = on; s.mu.Unlock() }

// FailOnce makes the next request under the path (such as /files/x/export)
// answer status, with Drive's reason for it.
func (s *Server) FailOnce(path string, status int) {
	s.mu.Lock()
	s.fail[path] = status
	s.mu.Unlock()
}

func driveError(w http.ResponseWriter, status int, reason, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": status, "message": msg,
		"errors": []any{map[string]any{"domain": "global", "reason": reason, "message": msg}}}})
}

var reasons = map[int]string{401: "authError", 403: "rateLimitExceeded", 404: "notFound", 429: "rateLimitExceeded", 500: "backendError", 503: "backendError"}

var nameContains = regexp.MustCompile(`name contains '((?:[^'\\]|\\.)*)'`)

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+s.Token {
		driveError(w, 401, "authError", "Invalid Credentials")
		return
	}
	if s.scopeless {
		driveError(w, 403, "insufficientPermissions", "Request had insufficient authentication scopes.")
		return
	}
	for p, status := range s.fail {
		if strings.HasPrefix(r.URL.Path, p) {
			delete(s.fail, p)
			driveError(w, status, reasons[status], http.StatusText(status))
			return
		}
	}
	path := strings.TrimPrefix(r.URL.Path, "/drive/v3")
	switch {
	case path == "/about":
		writeJSON(w, map[string]any{"user": map[string]any{"emailAddress": s.Account}})
	case path == "/files":
		s.list(w, r)
	case strings.HasSuffix(path, "/export"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/files/"), "/export")
		f, ok := s.find(id)
		switch {
		case !ok:
			driveError(w, 404, "notFound", "File not found: "+id+".")
		case f.MimeType != "application/vnd.google-apps.document":
			driveError(w, 403, "fileNotExportable", "Export only supports Docs Editors files.")
		case r.URL.Query().Get("mimeType") != "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
			driveError(w, 400, "badRequest", "The requested conversion is not supported.")
		default:
			s.Exports++
			w.Header().Set("Content-Type", r.URL.Query().Get("mimeType"))
			_, _ = w.Write(f.Docx)
		}
	case strings.HasPrefix(path, "/files/"):
		f, ok := s.find(strings.TrimPrefix(path, "/files/"))
		if !ok || f.Key != "" && r.Header.Get("X-Goog-Drive-Resource-Keys") != f.ID+"/"+f.Key {
			driveError(w, 404, "notFound", "File not found.")
			return
		}
		if r.URL.Query().Get("alt") == "media" {
			if strings.HasPrefix(f.MimeType, "application/vnd.google-apps.") {
				driveError(w, 403, "fileNotDownloadable", "Only files with binary content can be directly downloaded. Use Export with Docs Editors files.")
				return
			}
			s.Downloads++
			w.Header().Set("Content-Type", f.MimeType)
			_, _ = w.Write(f.Body)
			return
		}
		writeJSON(w, s.describe(f))
	default:
		driveError(w, 404, "notFound", "Not found")
	}
}

func (s *Server) find(id string) (File, bool) {
	for _, f := range s.files {
		if f.ID == id && !f.Trashed && !f.Hidden {
			return f, true
		}
	}
	return File{}, false
}

// describe is a file as the API gives it; the server is locked.
func (s *Server) describe(f File) map[string]any {
	d := map[string]any{"id": f.ID, "name": f.Name, "mimeType": f.MimeType, "modifiedTime": f.Modified}
	if f.Parent != "" {
		d["parents"] = []any{f.Parent}
	}
	if !strings.HasPrefix(f.MimeType, "application/vnd.google-apps.") {
		d["size"] = strconv.Itoa(len(f.Body))
	}
	if f.Target != "" {
		t, _ := s.find(f.Target)
		d["shortcutDetails"] = map[string]any{"targetId": f.Target, "targetMimeType": t.MimeType}
	}
	return d
}

var inParents = regexp.MustCompile(`'([^']+)' in parents`)

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := q.Get("q")
	var out []File
	for _, f := range s.files {
		if strings.Contains(query, "trashed = false") && f.Trashed || f.Hidden {
			continue
		}
		if ps := inParents.FindAllStringSubmatch(query, -1); ps != nil && !slices.ContainsFunc(ps, func(m []string) bool { return m[1] == f.Parent }) {
			continue
		}
		if strings.Contains(query, "mimeType = 'application/vnd.google-apps.document'") && f.MimeType != "application/vnd.google-apps.document" {
			continue
		}
		if m := nameContains.FindStringSubmatch(query); m != nil {
			want := strings.NewReplacer(`\'`, `'`, `\\`, `\`).Replace(m[1])
			if !strings.Contains(strings.ToLower(f.Name), strings.ToLower(want)) {
				continue
			}
		}
		out = append(out, f)
	}
	if q.Get("orderBy") == "modifiedTime desc" {
		sort.SliceStable(out, func(i, j int) bool { return out[i].Modified > out[j].Modified })
	}
	if q.Get("orderBy") == "name_natural" {
		sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	}
	size, _ := strconv.Atoi(q.Get("pageSize"))
	if size <= 0 {
		size = 100
	}
	if s.PageSize > 0 && size > s.PageSize {
		size = s.PageSize
	}
	start := 0
	if t := q.Get("pageToken"); t != "" {
		n, err := strconv.Atoi(strings.TrimPrefix(t, "p"))
		if err != nil || !strings.HasPrefix(t, "p") {
			driveError(w, 400, "invalid", "Invalid Value")
			return
		}
		start = n
	}
	end := min(start+size, len(out))
	page := map[string]any{"files": []any{}}
	files := []any{}
	for _, f := range out[min(start, len(out)):end] {
		files = append(files, s.describe(f))
	}
	page["files"] = files
	if end < len(out) {
		page["nextPageToken"] = fmt.Sprintf("p%d", end)
	}
	writeJSON(w, page)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
