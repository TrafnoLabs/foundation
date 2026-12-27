// Package lfstest is a stand-in for a host's Git LFS server (forge 393j-2):
// the batch API with the basic transfer, over objects in memory. A git
// host's own stand-in hands it the requests under a repository's
// /info/lfs, and those under /lfs/ that its answers name.
package lfstest

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/SgtFlame/foundation/backend/features/connectors/git"
)

// Server is one LFS server. Token is what a batch request signs in with.
type Server struct {
	Token string

	mu      sync.Mutex
	objects map[string][]byte
	full    bool
	// Sent and Fetched count the objects that went over the wire.
	sent, fetched int
}

// New makes an empty server.
func New(token string) *Server { return &Server{Token: token, objects: map[string][]byte{}} }

// Full sets whether the storage is used up.
func (s *Server) Full(full bool) { s.mu.Lock(); s.full = full; s.mu.Unlock() }

// Lose forgets every object, as if their owner had never sent them.
func (s *Server) Lose() { s.mu.Lock(); clear(s.objects); s.mu.Unlock() }

// Put keeps an object, as a clone's push does.
func (s *Server) Put(data []byte) git.Pointer {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := git.PointerTo(data)
	s.objects[p.SHA256] = data
	return p
}

// Counts are how many objects were sent and fetched.
func (s *Server) Counts() (sent, fetched int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sent, s.fetched
}

// Mine is whether a request is this server's to answer.
func Mine(path string) bool {
	return strings.HasPrefix(path, "/lfs/") || strings.HasSuffix(path, "/info/lfs/objects/batch")
}

const signature = "signed-for-one-transfer"

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	answer := func(status int, v any) {
		w.Header().Set("Content-Type", "application/vnd.git-lfs+json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	refuse := func(status int, message string) { answer(status, map[string]any{"message": message}) }
	oid, transfer := strings.CutPrefix(r.URL.Path, "/lfs/")
	if !transfer {
		if _, token, _ := r.BasicAuth(); token != s.Token {
			refuse(http.StatusUnauthorized, "Credentials needed")
			return
		}
		s.batch(r, answer, refuse)
		return
	}
	// A transfer is signed by itself: the repository's token stays with the
	// host
	if r.Header.Get("X-Signature") != signature || r.Header.Get("Authorization") != "" {
		refuse(http.StatusForbidden, "The transfer is not signed")
		return
	}
	switch r.Method {
	case http.MethodPut:
		data, err := io.ReadAll(r.Body)
		if err != nil || git.PointerTo(data).SHA256 != oid {
			refuse(http.StatusBadRequest, "The content is not what was announced")
			return
		}
		s.objects[oid] = data
		s.sent++
	case http.MethodPost: // verify
		var o struct {
			OID  string `json:"oid"`
			Size int    `json:"size"`
		}
		_ = json.NewDecoder(r.Body).Decode(&o)
		if data, ok := s.objects[o.OID]; !ok || len(data) != o.Size {
			refuse(http.StatusNotFound, "The object is not here")
		}
	default:
		data, ok := s.objects[oid]
		if !ok {
			refuse(http.StatusNotFound, "The object is not here")
			return
		}
		s.fetched++
		_, _ = w.Write(data)
	}
}

func (s *Server) batch(r *http.Request, answer func(int, any), refuse func(int, string)) {
	var in struct {
		Operation string
		Objects   []struct {
			OID  string `json:"oid"`
			Size int    `json:"size"`
		}
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		refuse(http.StatusUnprocessableEntity, "The request cannot be read")
		return
	}
	scheme := "http://"
	if r.TLS != nil {
		scheme = "https://"
	}
	objects := []any{}
	for _, o := range in.Objects {
		out := map[string]any{"oid": o.OID, "size": o.Size}
		action := map[string]any{"href": scheme + r.Host + "/lfs/" + o.OID, "header": map[string]string{"X-Signature": signature}}
		_, have := s.objects[o.OID]
		switch {
		case in.Operation == "upload" && have: // nothing to do
		case in.Operation == "upload" && s.full:
			refuse(http.StatusForbidden, "This repository exceeded its LFS budget. The account responsible for the budget should increase it to restore access.")
			return
		case in.Operation == "upload":
			out["actions"] = map[string]any{"upload": action, "verify": action}
		case have:
			out["actions"] = map[string]any{"download": action}
		default:
			out["error"] = map[string]any{"code": http.StatusNotFound, "message": "Object does not exist on the server"}
		}
		objects = append(objects, out)
	}
	answer(http.StatusOK, map[string]any{"transfer": "basic", "objects": objects})
}
