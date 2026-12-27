package githubtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Installation is an account that installed the GitHub App (forge 393e).
type Installation struct {
	Login        string
	Organization bool
	// CanCreate gives the App the repository_creation permission.
	CanCreate bool
	// Chosen lets the App reach only the repositories chosen for it.
	Chosen    bool
	Suspended bool
	// Closed keeps a repository the person makes from being chosen by
	// itself, as GitHub does for its maker otherwise; NoChoosing refuses
	// choosing it through the API too.
	Closed, NoChoosing bool

	id int64
}

// host is what the fake knows beyond its first repository.
type host struct {
	// Login is who the token is of.
	Login string
	// Installations are the accounts that installed the App; the
	// personal token's organizations when it is used without a sign-in.
	Installations []*Installation
	repos         map[string]*repo
	chosen        map[string]bool // owner/name an account with Chosen lets the App reach
	hidden        map[string]bool // access taken away
	// next, once: lose the answer to a creation, or make it public
	lose, public bool
	ids          int64
	// Made counts the repositories made through the API.
	Made int
}

func newHost() host {
	return host{Login: "ann", repos: map[string]*repo{}, chosen: map[string]bool{}, hidden: map[string]bool{}, ids: 1000}
}

func key(repository string) string { return strings.ToLower(repository) }

func (s *Server) add(owner, name string) *repo {
	r := newRepo(owner, name, s.clock)
	s.ids++
	r.id, r.created = s.ids, time.Now().UTC().Truncate(time.Second)
	s.repos[key(owner+"/"+name)] = r
	return r
}

// Install lets the App into an account.
func (s *Server) Install(i Installation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ids++
	i.id = s.ids
	s.Installations = append(s.Installations, &i)
}

// Add makes a repository outside the API, made ago before now.
func (s *Server) Add(owner, name string, private bool, ago time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.add(owner, name)
	r.private, r.created = private, r.created.Add(-ago)
	s.chosen[key(owner+"/"+name)] = true
}

// Hide takes away the App's access to a repository.
func (s *Server) Hide(repository string) {
	s.mu.Lock()
	s.hidden[key(repository)] = true
	s.mu.Unlock()
}

// LoseNext makes the next repository but answers 502, as when the
// connection breaks after GitHub made it.
func (s *Server) LoseNext() { s.mu.Lock(); s.lose = true; s.mu.Unlock() }

// PublicNext makes the next repository public though asked for private.
func (s *Server) PublicNext() { s.mu.Lock(); s.public = true; s.mu.Unlock() }

func (s *Server) installed(login string) *Installation {
	for _, i := range s.Installations {
		if strings.EqualFold(i.Login, login) {
			return i
		}
	}
	return nil
}

// visible is a repository the token may see; nil for GitHub's 404.
func (s *Server) visible(repository string) *repo {
	k := key(repository)
	r := s.repos[k]
	if r == nil || s.hidden[k] {
		return nil
	}
	if i := s.installed(r.Owner); i != nil && (i.Suspended || i.Chosen && !s.chosen[k]) {
		return nil
	}
	return r
}

func (s *repo) json() map[string]any {
	return map[string]any{"node_id": fmt.Sprintf("R_%d", s.id), "id": s.id, "name": s.Repo, "full_name": s.Owner + "/" + s.Repo, "owner": map[string]any{"login": s.Owner}, "private": s.private,
		"description": s.description, "created_at": s.created.Format(time.RFC3339), "updated_at": s.clock.t.Format(time.RFC3339),
		"default_branch": "main", "size": 2048, "html_url": "https://github.com/" + s.Owner + "/" + s.Repo, "permissions": map[string]bool{"push": !s.readOnly, "pull": true}}
}

func (i *Installation) json() map[string]any {
	kind, page, selection := "User", fmt.Sprintf("https://github.com/settings/installations/%d", i.id), "all"
	if i.Organization {
		kind, page = "Organization", fmt.Sprintf("https://github.com/organizations/%s/settings/installations/%d", i.Login, i.id)
	}
	if i.Chosen {
		selection = "selected"
	}
	may := map[string]string{"contents": "write", "pull_requests": "write", "metadata": "read"}
	if i.CanCreate {
		may["repository_creation"] = "write"
	}
	var suspended any
	if i.Suspended {
		suspended = "2026-12-01T00:00:00Z"
	}
	return map[string]any{"id": i.id, "account": map[string]any{"login": i.Login, "type": kind}, "html_url": page, "permissions": may, "repository_selection": selection, "suspended_at": suspended}
}

// page cuts all to the request's page.
func page[T any](r *http.Request, all []T) []T {
	n, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	if size <= 0 {
		size = 30
	}
	from := min(max(n-1, 0)*size, len(all))
	return all[from:min(from+size, len(all))]
}

// serveHost answers /user… and /orgs/….
func (s *Server) serveHost(w http.ResponseWriter, r *http.Request, path string) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	seen := func(owner string) []map[string]any {
		out := []map[string]any{}
		names := make([]string, 0, len(s.repos))
		for k := range s.repos {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			if o := s.visible(k); o != nil && (owner == "" || strings.EqualFold(o.Owner, owner)) {
				out = append(out, o.json())
			}
		}
		return out
	}
	byID := func(id string) *Installation {
		for _, i := range s.Installations {
			if strconv.FormatInt(i.id, 10) == id {
				return i
			}
		}
		return nil
	}
	switch {
	case r.Method == http.MethodGet && path == "/user":
		write(w, 200, map[string]any{"login": s.Login, "type": "User"})
	case r.Method == http.MethodGet && path == "/user/orgs":
		out := []map[string]any{}
		for _, i := range s.Installations {
			if i.Organization {
				out = append(out, map[string]any{"login": i.Login})
			}
		}
		write(w, 200, page(r, out))
	case r.Method == http.MethodGet && path == "/user/repos":
		write(w, 200, page(r, seen("")))
	case r.Method == http.MethodGet && path == "/user/installations":
		out := []map[string]any{}
		for _, i := range s.Installations {
			out = append(out, i.json())
		}
		write(w, 200, map[string]any{"total_count": len(out), "installations": page(r, out)})
	case r.Method == http.MethodGet && len(parts) == 4 && parts[1] == "installations" && parts[3] == "repositories":
		i := byID(parts[2])
		if i == nil {
			fail(w, 404, "Not Found")
			return
		}
		out := seen(i.Login)
		write(w, 200, map[string]any{"total_count": len(out), "repositories": page(r, out)})
	case r.Method == http.MethodPut && len(parts) == 5 && parts[1] == "installations" && parts[3] == "repositories":
		i := byID(parts[2])
		if i == nil || i.NoChoosing {
			fail(w, 403, "Resource not accessible by integration")
			return
		}
		for k, o := range s.repos {
			if strconv.FormatInt(o.id, 10) == parts[4] {
				s.chosen[k] = true
				w.WriteHeader(204)
				return
			}
		}
		fail(w, 404, "Not Found")
	case r.Method == http.MethodPost && (path == "/user/repos" || len(parts) == 3 && parts[0] == "orgs" && parts[2] == "repos"):
		owner := s.Login
		if parts[0] == "orgs" {
			owner = parts[1]
		}
		var a struct {
			Name, Description string
			Private           bool
			AutoInit          bool `json:"auto_init"`
		}
		_ = json.NewDecoder(r.Body).Decode(&a)
		i := s.installed(owner)
		if i == nil || !i.CanCreate {
			fail(w, 403, "Resource not accessible by integration")
			return
		}
		if s.repos[key(owner+"/"+a.Name)] != nil {
			write(w, 422, map[string]any{"message": "Repository creation failed.", "errors": []map[string]string{{"resource": "Repository", "code": "custom", "field": "name", "message": "name already exists on this account"}}})
			return
		}
		o := s.add(owner, a.Name)
		s.Made++
		o.private, o.description = a.Private && !s.public, a.Description
		if !a.AutoInit {
			o.refs = map[string]string{}
		}
		s.public = false
		s.chosen[key(owner+"/"+a.Name)] = !i.Closed
		if s.lose {
			s.lose = false
			fail(w, 502, "Bad Gateway")
			return
		}
		write(w, 201, o.json())
	default:
		fail(w, 404, "Not Found")
	}
}
