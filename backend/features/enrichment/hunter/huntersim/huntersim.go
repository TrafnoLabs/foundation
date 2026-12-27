// Package huntersim is a stand-in for Hunter.io's API v2 (forge 62k-2),
// written from Hunter's API documentation, so enrich.hunter is tested
// without api.hunter.io: /account, /people/find, /companies/find,
// /email-finder and /email-verifier with Hunter's shapes, statuses (404
// for nothing known, 451 for a claimed address, 202 while a verification
// is still running) and error bodies.
package huntersim

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"github.com/SgtFlame/foundation/backend/features/enrichment/hunter"
)

// Key is the API key the simulator accepts.
const Key = "hunter-test-key"

// Simulator is the stand-in.
type Simulator struct {
	Server *httptest.Server

	mu        sync.Mutex
	people    map[string]hunter.HPerson  // email → person
	companies map[string]hunter.HCompany // domain → company
	claimed   map[string]bool
	catchAll  map[string]bool
	pending   map[string]int // email → how many 202s before an answer
	throttle  bool
	requests  []string
}

// New starts a simulator with a known company and its people:
// ledgerly.test (Dana Reyes, dana@ledgerly.test; Sam Ito, sam@), a
// catch-all domain catchall.test, and a claimed address.
func New() *Simulator {
	s := &Simulator{people: map[string]hunter.HPerson{}, companies: map[string]hunter.HCompany{}, claimed: map[string]bool{}, catchAll: map[string]bool{}, pending: map[string]int{}}
	var c hunter.HCompany
	c.Name, c.Domain, c.Description, c.FoundedYear = "Ledgerly", "ledgerly.test", "Bookkeeping software for small agencies.", 2019
	c.Category.Industry, c.Category.Sector = "Accounting software", "Information Technology"
	c.Geo = hunter.HGeo{City: "Denver", State: "Colorado", Country: "United States"}
	c.Linkedin.Handle = "company/ledgerly"
	c.Twitter.Handle, c.Facebook.Handle, c.Instagram.Handle = "ledgerlyhq", "ledgerly", "https://www.instagram.com/ledgerly/"
	c.Metrics.Employees, c.Metrics.EmployeesCount = "11-50", 34
	s.companies[c.Domain] = c
	s.AddPerson("Dana Reyes", "dana@ledgerly.test", "Head of Growth", "director", "marketing", "dana-reyes-ledgerly")
	dana := s.people["dana@ledgerly.test"]
	dana.Twitter.Handle, dana.Github.Handle, dana.Facebook.Handle = "@danareyes", "dreyes", "100004212345678"
	s.people[dana.Email] = dana
	s.AddPerson("Sam Ito", "sam@ledgerly.test", "CTO", "executive", "engineering", "")
	s.catchAll["catchall.test"] = true
	s.claimed["claimed@ledgerly.test"] = true
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// Close stops it.
func (s *Simulator) Close() { s.Server.Close() }

// Options point enrich.hunter at the simulator.
func (s *Simulator) Options() hunter.Options {
	return hunter.Options{BaseURL: s.Server.URL + "/v2", HTTP: s.Server.Client()}
}

// Settings are a connection's settings with the accepted key.
func (s *Simulator) Settings() string { return `{"apiKey":"` + Key + `"}` }

// AddPerson adds a person at their email's company.
func (s *Simulator) AddPerson(name, email, title, seniority, role, linkedin string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var p hunter.HPerson
	p.Name.FullName = name
	if f := strings.Fields(name); len(f) > 1 {
		p.Name.GivenName, p.Name.FamilyName = f[0], strings.Join(f[1:], " ")
	}
	p.Email = email
	domain := email[strings.LastIndex(email, "@")+1:]
	p.Employment.Domain, p.Employment.Name = domain, s.companies[domain].Name
	p.Employment.Title, p.Employment.Seniority, p.Employment.Role = title, seniority, role
	p.Linkedin.Handle = linkedin
	p.Geo = hunter.HGeo{City: "Denver", State: "Colorado", Country: "United States"}
	s.people[email] = p
}

// Pending makes the next n verifications of email answer 202.
func (s *Simulator) Pending(email string, n int) {
	s.mu.Lock()
	s.pending[email] = n
	s.mu.Unlock()
}

// Throttle makes every request answer 429 until turned off.
func (s *Simulator) Throttle(on bool) {
	s.mu.Lock()
	s.throttle = on
	s.mu.Unlock()
}

// Requests are the paths asked so far, with their query.
func (s *Simulator) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

func reply(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data, "meta": map[string]any{}})
}

func fail(w http.ResponseWriter, status int, id, details string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"errors": []map[string]any{{"id": id, "code": status, "details": details}}})
}

func (s *Simulator) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r.URL.Path+"?"+r.URL.RawQuery)
	key := r.Header.Get("X-API-KEY")
	if key == "" {
		key = r.URL.Query().Get("api_key")
	}
	if key != Key {
		fail(w, 401, "authentication_failed", "No user found for the API key supplied")
		return
	}
	if s.throttle {
		fail(w, 429, "too_many_requests", "You have reached the rate limit")
		return
	}
	q := r.URL.Query()
	switch strings.TrimPrefix(r.URL.Path, "/v2") {
	case "/account":
		reply(w, 200, map[string]any{"email": "owner@ledgerly.test", "plan_name": "Starter", "requests": map[string]any{"searches": map[string]int{"used": 0, "available": 500}, "verifications": map[string]int{"used": 0, "available": 1000}}})
	case "/people/find":
		email, handle := strings.ToLower(q.Get("email")), q.Get("linkedin_handle")
		if email == "" && handle == "" {
			fail(w, 400, "wrong_params", "You are missing the email or linkedin_handle parameter")
			return
		}
		if s.claimed[email] {
			fail(w, 451, "claimed_email", "The person behind this email address has asked us to stop processing it")
			return
		}
		if handle != "" {
			for _, p := range s.people {
				if p.Linkedin.Handle == handle {
					reply(w, 200, p)
					return
				}
			}
		} else if p, ok := s.people[email]; ok {
			reply(w, 200, p)
			return
		}
		fail(w, 404, "not_found", "No person found")
	case "/companies/find":
		d := strings.ToLower(q.Get("domain"))
		if d == "" {
			fail(w, 400, "wrong_params", "You are missing the domain parameter")
			return
		}
		if c, ok := s.companies[d]; ok {
			reply(w, 200, c)
			return
		}
		fail(w, 404, "not_found", "No company found")
	case "/email-finder":
		d, name := strings.ToLower(q.Get("domain")), strings.ToLower(q.Get("full_name"))
		if d == "" || name == "" {
			fail(w, 400, "wrong_params", "You are missing the domain or full_name parameter")
			return
		}
		for _, p := range s.people {
			if p.Employment.Domain == d && strings.ToLower(p.Name.FullName) == name {
				reply(w, 200, hunter.HFound{FirstName: p.Name.GivenName, LastName: p.Name.FamilyName, Email: p.Email, Score: 94, Domain: d,
					Position: p.Employment.Title, LinkedinURL: linkedin(p.Linkedin.Handle), Company: p.Employment.Name})
				return
			}
		}
		// Hunter answers 200 with a null email when it found no one.
		reply(w, 200, map[string]any{"first_name": nil, "last_name": nil, "email": nil, "score": nil, "domain": d})
	case "/email-verifier":
		email := strings.ToLower(q.Get("email"))
		if !strings.Contains(email, "@") {
			fail(w, 400, "invalid_email", "The email address is invalid")
			return
		}
		if n := s.pending[email]; n > 0 {
			s.pending[email] = n - 1
			fail(w, 202, "verification_in_progress", "The verification is still in progress")
			return
		}
		if s.claimed[email] {
			fail(w, 451, "claimed_email", "The person behind this email address has asked us to stop processing it")
			return
		}
		domain := email[strings.LastIndex(email, "@")+1:]
		v := hunter.HVerification{Email: email, MXRecords: true, SMTPCheck: true}
		switch _, known := s.people[email]; {
		case known:
			v.Status, v.Result, v.Score = "valid", "deliverable", 96
		case s.catchAll[domain]:
			v.Status, v.Result, v.Score, v.AcceptAll = "accept_all", "risky", 70, true
		case domain == "gmail.com":
			v.Status, v.Result, v.Score, v.Webmail = "webmail", "deliverable", 80, true
		case domain == "mailinator.com":
			v.Status, v.Result, v.Score, v.Disposable = "disposable", "risky", 30, true
		case s.companies[domain].Name != "":
			v.Status, v.Result, v.Score = "invalid", "undeliverable", 10
		default:
			v.Status, v.Result, v.MXRecords, v.SMTPCheck = "unknown", "risky", false, false
		}
		reply(w, 200, v)
	default:
		fail(w, 404, "not_found", "No such endpoint")
	}
}

func linkedin(h string) string {
	if h == "" {
		return ""
	}
	return "https://www.linkedin.com/in/" + h
}
