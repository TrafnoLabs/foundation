// Package exasim is a stand-in for Exa's search API (forge 67b), written
// from Exa's API reference (2026-12), so web.exa is tested without
// api.exa.ai: POST /search and /contents with Exa's shapes, its rules for
// domains (a bare host is that host alone, *.host its subdomains) and for
// the categories that take no dates or excluded domains, its price per
// request and its error bodies. Its pages are the Web search test
// server's.
package exasim

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/SgtFlame/foundation/backend/features/web/search/exa"
	"github.com/SgtFlame/foundation/backend/features/web/search/searchtest"
)

// Key is the API key the simulator accepts.
const Key = "exa-test-key"

// Now is the simulator's day, which recency counts back from.
var Now = time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

// Request is one request it answered.
type Request struct {
	Path string
	Body string
}

// Simulator is the stand-in.
type Simulator struct {
	Server *httptest.Server

	mu       sync.Mutex
	fail     []exa.Failure
	statuses []int
	requests []Request
	n        int
}

// New starts a simulator.
func New() *Simulator {
	s := &Simulator{}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// Close stops it.
func (s *Simulator) Close() { s.Server.Close() }

// Options point web.exa at the simulator.
func (s *Simulator) Options() exa.Options {
	return exa.Options{BaseURL: s.Server.URL, HTTP: s.Server.Client(), Now: func() time.Time { return Now }}
}

// Settings are a connection's settings with the accepted key.
func (s *Simulator) Settings() string { return `{"apiKey":"` + Key + `"}` }

// Fail makes the next request fail with a status and tag.
func (s *Simulator) Fail(status int, tag, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.statuses, s.fail = append(s.statuses, status), append(s.fail, exa.Failure{Tag: tag, Error: message})
}

// Requests are the requests it answered, oldest first.
func (s *Simulator) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

func (s *Simulator) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	id := fmt.Sprintf("req_%d", s.n)
	refuse := func(status int, tag, message string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(exa.Failure{RequestID: id, Error: message, Tag: tag})
	}
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
		refuse(400, "INVALID_REQUEST", "POST a JSON body")
		return
	}
	if r.Header.Get("x-api-key") != Key {
		refuse(401, "INVALID_API_KEY", "Invalid API key")
		return
	}
	if len(s.statuses) > 0 {
		status, f := s.statuses[0], s.fail[0]
		s.statuses, s.fail = s.statuses[1:], s.fail[1:]
		refuse(status, f.Tag, f.Error)
		return
	}
	var raw json.RawMessage
	_ = json.NewDecoder(r.Body).Decode(&raw)
	s.requests = append(s.requests, Request{r.URL.Path, string(raw)})
	switch r.URL.Path {
	case "/search":
		var in exa.SearchRequest
		if err := json.Unmarshal(raw, &in); err != nil || strings.TrimSpace(in.Query) == "" || in.NumResults < 1 || in.NumResults > 100 || in.Type != exa.KindAuto && in.Type != exa.KindLite {
			refuse(400, "INVALID_REQUEST_BODY", "the body is not a search")
			return
		}
		dated := in.StartPublishedDate != "" || in.EndPublishedDate != ""
		if (in.Category == "company" || in.Category == "people") && dated || in.Category == "people" && len(in.ExcludeDomains) > 0 {
			refuse(400, "INVALID_REQUEST_BODY", "the category does not support this filter")
			return
		}
		if in.Category != "" && !slices.Contains([]string{"company", "publication", "news", "personal site", "financial report", "people"}, in.Category) {
			refuse(400, "INVALID_REQUEST_BODY", "unknown category")
			return
		}
		cost := 0.007
		if in.Type == exa.KindLite {
			cost = 0.004
		}
		if in.NumResults > 10 {
			cost += 0.001 * float64(in.NumResults-10)
		}
		out := exa.Response{RequestID: id, Results: find(in), CostDollars: &exa.Cost{Total: cost}}
		if strings.Contains(in.Query, "site:") {
			out.Warnings = []json.RawMessage{json.RawMessage(`{"tag":"SITE_OPERATOR","message":"Use includeDomains in place of site:"}`)}
		}
		_ = json.NewEncoder(w).Encode(out)
	case "/contents":
		var in exa.ContentsRequest
		if err := json.Unmarshal(raw, &in); err != nil || len(in.URLs) == 0 {
			refuse(400, "INVALID_REQUEST_BODY", "urls is empty")
			return
		}
		out := map[string]any{"requestId": id, "costDollars": exa.Cost{Total: 0.001}}
		results, statuses := []exa.Page{}, []any{}
		for _, u := range in.URLs {
			i := slices.IndexFunc(pages(), func(p searchtest.Page) bool { return strings.TrimRight(p.URL, "/") == strings.TrimRight(u, "/") })
			if i < 0 {
				statuses = append(statuses, map[string]any{"id": u, "status": "error", "error": map[string]any{"tag": "CRAWL_NOT_FOUND", "httpStatusCode": 404}})
				continue
			}
			results = append(results, page(pages()[i], exa.Contents{Text: in.Text}, nil))
			statuses = append(statuses, map[string]any{"id": u, "status": "success", "source": "cached"})
		}
		out["results"], out["statuses"] = results, statuses
		_ = json.NewEncoder(w).Encode(out)
	default:
		refuse(404, "NOT_FOUND", "no such endpoint")
	}
}

func pages() []searchtest.Page { return searchtest.Fixtures(searchtest.SiteBase) }

// on reports whether an address is within one of Exa's domain entries.
func on(address string, entries []string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	host := strings.TrimPrefix(u.Hostname(), "www.")
	return slices.ContainsFunc(entries, func(e string) bool {
		if sub, ok := strings.CutPrefix(e, "*."); ok {
			return strings.HasSuffix(host, "."+sub)
		}
		return host == e
	})
}

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) > 2 {
			out[w] = true
		}
	}
	return out
}

func find(in exa.SearchRequest) []exa.Page {
	type hit struct {
		p searchtest.Page
		n int
	}
	query := words(in.Query)
	var hits []hit
	for _, p := range pages() {
		if len(in.IncludeDomains) > 0 && !on(p.URL, in.IncludeDomains) || on(p.URL, in.ExcludeDomains) || in.Category != "" && p.Category != in.Category {
			continue
		}
		if in.StartPublishedDate != "" && (p.Published == "" || p.Published < in.StartPublishedDate) || in.EndPublishedDate != "" && (p.Published == "" || p.Published >= in.EndPublishedDate) {
			continue
		}
		n := 0
		for w := range words(p.Title + " " + p.Text) {
			if query[w] {
				n++
			}
		}
		if n > 0 {
			hits = append(hits, hit{p, n})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return b.n - a.n })
	out := []exa.Page{}
	for _, h := range hits[:min(len(hits), in.NumResults)] {
		out = append(out, page(h.p, in.Contents, query))
	}
	return out
}

func page(p searchtest.Page, c exa.Contents, query map[string]bool) exa.Page {
	out := exa.Page{ID: p.URL, URL: p.URL, Title: p.Title, Author: p.Author}
	if p.Published != "" {
		out.PublishedDate = strings.TrimSuffix(p.Published, "Z") + ".000Z"
	}
	if c.Text != nil {
		out.Text = p.Text[:min(len(p.Text), c.Text.MaxCharacters)]
	}
	if c.Highlights != nil {
		left := c.Highlights.MaxCharacters
		for _, s := range strings.SplitAfter(p.Text, ". ") {
			for w := range words(s) {
				if query[w] && len(s) <= left {
					out.Highlights, left = append(out.Highlights, strings.TrimSpace(s)), left-len(s)
					break
				}
			}
		}
		if first := strings.SplitAfter(p.Text, ". ")[0]; len(out.Highlights) == 0 && len(first) <= left {
			out.Highlights = []string{strings.TrimSpace(first)}
		}
	}
	return out
}
