// Package hunter is Hunter.io as a crm.enrichment@1 type (forge 62k-2):
// enrich.hunter, on Hunter's API v2 with the tenant's own API key (sent
// as the X-API-KEY header, never in a URL).
//
//   - check: GET /account.
//   - person.enrich: by email GET /people/find; by LinkedIn profile GET
//     /people/find?linkedin_handle; by name and domain GET /email-finder,
//     whose answer carries the person's position, LinkedIn and company.
//   - company.enrich: GET /companies/find.
//   - email.find: GET /email-finder (full_name and domain).
//   - email.verify: GET /email-verifier; Hunter's accept_all is catchAll,
//     and its 202 (still checking) and 222 (try later) are unavailable, so
//     a job tries again.
//
// Hunter answers 404 when it knows nothing, which costs no credit: found
// is false. A person who asked Hunter to stop processing their data (451,
// claimed_email) is found false too, and nothing about them is kept.
// Hunter has no idempotency key: the session answers a key it already
// looked up with its first answer (Hunter is not asked again), and the connector ledger keeps
// keyed results across processes.
//
// Costs are Hunter's credits as its pricing gives them: a search or an
// enrichment that found something 1, a verification 0.5. Every request is
// counted through the Meter (Usage, feature "enrich").
//
// Tests run against hunter/huntersim, never api.hunter.io.
package hunter

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/enrichment"
	"github.com/SgtFlame/foundation/backend/features/web/social"
)

// TypeID is the connector type.
const TypeID = "enrich.hunter"

// BaseURL is Hunter's API.
const BaseURL = "https://api.hunter.io/v2"

// Credits Hunter charges.
const (
	CostSearch = 1.0
	CostVerify = 0.5
)

// SettingsSchema is enrich.hunter's settings.
const SettingsSchema = `{"type":"object","properties":{
  "apiKey":{"type":"secret","title":"API key","description":"The Hunter.io API key of the tenant's account (Dashboard › API)"}},
  "required":["apiKey"]}`

// Type is enrich.hunter.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{enrichment.ContractRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(SettingsSchema),
		Meta: connectors.Meta{Title: "Hunter.io", Description: "Enrichment through the tenant's own Hunter.io account: implements crm.enrichment@1, a person's title, seniority, LinkedIn, X, GitHub and Facebook profiles and company from their email, LinkedIn profile or name and domain; a company's industry, size, location, profiles and description from its domain; a work email from a name and domain, with Hunter's score; and whether an address takes mail. Lookups that find nothing cost no credit.", Tags: []string{"crm", "enrichment", "email", "verification", "hunter"}},
	}
}

// Settings are what a connection resolves to.
type Settings struct {
	APIKey string `json:"apiKey"`
}

// Options are for serve and tests: BaseURL Hunter's address (BaseURL when
// empty), HTTP the client, Meter what counts each request.
type Options struct {
	BaseURL string
	HTTP    *http.Client
	Meter   func() enrichment.Meter
}

func (o Options) base() string {
	if o.BaseURL != "" {
		return strings.TrimRight(o.BaseURL, "/")
	}
	return BaseURL
}

func (o Options) client() *http.Client {
	if o.HTTP != nil {
		return o.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// Impl is the adapter implementation.
func Impl(o Options) adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		return Open(conn, o)
	}}
}

// Open opens a connection's session.
func Open(conn adapter.Connection, o Options) (*Session, error) {
	var st Settings
	if len(conn.Settings) > 0 {
		if err := json.Unmarshal(conn.Settings, &st); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the connection's settings are not valid: %v", err)
		}
	}
	if st.APIKey == "" {
		return nil, connectors.Errorf(connectors.CodeAuth, "the connection needs a Hunter.io API key").NotRetryable()
	}
	return &Session{o: o, st: st, hc: o.client(), done: map[string]json.RawMessage{}}, nil
}

// Session is one connection's Hunter account.
type Session struct {
	o  Options
	st Settings
	hc *http.Client

	mu   sync.Mutex
	done map[string]json.RawMessage // op/key → its first answer, cost 0
}

func (x *Session) Close() error { return nil }

// apiErrors is Hunter's error body.
type apiErrors struct {
	Errors []struct {
		ID      string `json:"id"`
		Code    int    `json:"code"`
		Details string `json:"details"`
	} `json:"errors"`
}

func (e apiErrors) first() (string, string) {
	if len(e.Errors) == 0 {
		return "", ""
	}
	return e.Errors[0].ID, e.Errors[0].Details
}

// get sends one GET and decodes data into out. It returns the status;
// 404 and 451 are no error (found false), 202 and 222 unavailable.
func (x *Session) get(ctx adapter.Context, op, path string, q url.Values, out any) (int, error) {
	start := time.Now()
	u := x.o.base() + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	r, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return 0, connectors.Errorf(connectors.CodeInvalid, "%v", err)
	}
	r.Header.Set("Accept", "application/json")
	r.Header.Set("X-API-KEY", x.st.APIKey)
	resp, err := x.hc.Do(r)
	if err != nil {
		return 0, connectors.Errorf(connectors.CodeUnavailable, "Hunter.io cannot be reached: %v", err)
	}
	defer resp.Body.Close()
	if x.o.Meter != nil {
		if m := x.o.Meter(); m != nil {
			m(ctx.Args.CallContext(), "hunter", op, resp.StatusCode, start)
		}
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	switch s := resp.StatusCode; {
	case s == 200:
		var body struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &body); err != nil || out == nil {
			if err != nil {
				return s, connectors.Errorf(connectors.CodeUnavailable, "Hunter.io's reply is not readable: %v", err)
			}
			return s, nil
		}
		if err := json.Unmarshal(body.Data, out); err != nil {
			return s, connectors.Errorf(connectors.CodeUnavailable, "Hunter.io's reply is not readable: %v", err)
		}
		return s, nil
	case s == 404 || s == 451:
		return s, nil
	default:
		var e apiErrors
		_ = json.Unmarshal(raw, &e)
		return s, errorOf(s, e)
	}
}

// errorOf maps a Hunter error to a connector error: 401 is auth, 403 and
// 429 a rate limit (Hunter's table gives 403 for too many requests), 202
// and 222 and 5xx unavailable (try again), the rest invalid.
func errorOf(status int, e apiErrors) error {
	id, details := e.first()
	if details == "" {
		details = http.StatusText(status)
	}
	switch {
	case status == 401:
		return connectors.Errorf(connectors.CodeAuth, "Hunter.io refused the API key: %s", details).NotRetryable()
	case status == 403 || status == 429:
		return connectors.Errorf(connectors.CodeRateLimited, "Hunter.io asks to slow down: %s", details)
	case status == 202 || status == 222 || status >= 500:
		return connectors.Errorf(connectors.CodeUnavailable, "Hunter.io cannot answer yet (%d): %s", status, details)
	}
	return connectors.Errorf(connectors.CodeInvalid, "Hunter.io refused it (%s): %s", id, details).NotRetryable()
}

// Call runs one operation.
func (x *Session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	if op == "check" {
		if _, err := x.get(ctx, op, "/account", nil, nil); err != nil {
			return nil, err
		}
		return json.RawMessage(`{"ok":true}`), nil
	}
	var key struct {
		Key string `json:"key"`
	}
	_ = json.Unmarshal(args, &key)
	if key.Key != "" {
		x.mu.Lock()
		prev, ok := x.done[op+"/"+key.Key]
		x.mu.Unlock()
		if ok {
			return prev, nil
		}
	}
	var out any
	var err error
	switch op {
	case "person.enrich":
		out, err = x.person(ctx, args)
	case "company.enrich":
		out, err = x.company(ctx, args)
	case "email.find":
		out, err = x.find(ctx, args)
	case "email.verify":
		out, err = x.verify(ctx, args)
	default:
		return nil, connectors.Errorf(connectors.CodeNotSupported, "enrich.hunter has no operation %q", op)
	}
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(out)
	if key.Key != "" {
		x.mu.Lock()
		x.done[op+"/"+key.Key] = raw
		x.mu.Unlock()
	}
	return raw, nil
}

// HPerson is Hunter's person (people/find's data).
type HPerson struct {
	Name struct {
		FullName   string `json:"fullName"`
		GivenName  string `json:"givenName"`
		FamilyName string `json:"familyName"`
	} `json:"name"`
	Email      string `json:"email"`
	Location   string `json:"location"`
	Geo        HGeo   `json:"geo"`
	Employment struct {
		Domain    string `json:"domain"`
		Name      string `json:"name"`
		Title     string `json:"title"`
		Role      string `json:"role"`
		Seniority string `json:"seniority"`
	} `json:"employment"`
	Linkedin HHandle `json:"linkedin"`
	Twitter  HHandle `json:"twitter"`
	Github   HHandle `json:"github"`
	Facebook HHandle `json:"facebook"`
	Phone    string  `json:"phone"`
	Fuzzy    bool    `json:"fuzzy"`
}

// HHandle is an account on a network, null when Hunter knows none.
type HHandle struct {
	Handle string `json:"handle"`
}

// HGeo is Hunter's place.
type HGeo struct {
	City    string `json:"city"`
	State   string `json:"state"`
	Country string `json:"country"`
}

func (g HGeo) String() string {
	var parts []string
	for _, p := range []string{g.City, g.State, g.Country} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

// HCompany is Hunter's company (companies/find's data).
type HCompany struct {
	Name     string `json:"name"`
	Domain   string `json:"domain"`
	Category struct {
		Industry string `json:"industry"`
		Sector   string `json:"sector"`
	} `json:"category"`
	Description string  `json:"description"`
	FoundedYear int     `json:"foundedYear"`
	Location    string  `json:"location"`
	Geo         HGeo    `json:"geo"`
	Linkedin    HHandle `json:"linkedin"`
	Twitter     HHandle `json:"twitter"`
	Facebook    HHandle `json:"facebook"`
	Instagram   HHandle `json:"instagram"`
	Metrics     struct {
		Employees      string `json:"employees"`
		EmployeesCount int    `json:"employeesCount"`
	} `json:"metrics"`
}

// HFound is email-finder's data.
type HFound struct {
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	Email       string `json:"email"`
	Score       int    `json:"score"`
	Domain      string `json:"domain"`
	Position    string `json:"position"`
	LinkedinURL string `json:"linkedin_url"`
	Twitter     string `json:"twitter"`
	Phone       string `json:"phone_number"`
	Company     string `json:"company"`
}

// HVerification is email-verifier's data.
type HVerification struct {
	Status     string `json:"status"`
	Result     string `json:"result"`
	Score      int    `json:"score"`
	Email      string `json:"email"`
	MXRecords  bool   `json:"mx_records"`
	SMTPCheck  bool   `json:"smtp_check"`
	AcceptAll  bool   `json:"accept_all"`
	Disposable bool   `json:"disposable"`
	Webmail    bool   `json:"webmail"`
	Block      bool   `json:"block"`
}

func place(s string, g HGeo) string {
	if l := g.String(); l != "" {
		return l
	}
	return s
}

func linkedinPerson(h string) string {
	if h == "" || strings.HasPrefix(h, "http") {
		return h
	}
	return "https://www.linkedin.com/in/" + h
}

func linkedinCompany(h string) string {
	if h == "" || strings.HasPrefix(h, "http") {
		return h
	}
	if strings.HasPrefix(h, "company/") {
		return "https://www.linkedin.com/" + h
	}
	return "https://www.linkedin.com/company/" + h
}

// profile is a handle's address on a network, in the one form the CRM
// keeps: a handle may come as a name, @name or a whole address, and one
// that is no profile there gives nothing.
func profile(site, handle string) string {
	h := strings.TrimPrefix(strings.TrimSpace(handle), "@")
	if h == "" {
		return ""
	}
	if !strings.Contains(h, "://") {
		if strings.HasPrefix(strings.ToLower(h), site+"/") {
			h = h[len(site)+1:]
		}
		h = "https://" + site + "/" + h
	}
	p, ok := social.Recognize(h)
	if !ok {
		return ""
	}
	return p.URL
}

// handleOf is a LinkedIn profile URL's handle: /in/<handle>.
func handleOf(u string) string {
	u = strings.TrimRight(strings.TrimSpace(u), "/")
	if i := strings.Index(u, "/in/"); i >= 0 {
		u = u[i+4:]
	}
	if i := strings.IndexAny(u, "/?#"); i >= 0 {
		u = u[:i]
	}
	return u
}

// seniority keeps Hunter's levels the contract names.
func seniority(s string) string {
	switch s = strings.ToLower(s); s {
	case "executive", "director", "manager", "senior", "junior", "owner", "entry":
		if s == "junior" {
			return "entry"
		}
		return s
	}
	return ""
}

func (x *Session) person(ctx adapter.Context, args json.RawMessage) (enrichment.PersonResult, error) {
	var a enrichment.PersonArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return enrichment.PersonResult{}, connectors.Errorf(connectors.CodeInvalid, "%v", err)
	}
	if err := enrichment.CheckPerson(a); err != nil {
		return enrichment.PersonResult{}, err
	}
	if a.Email == "" && a.LinkedinURL == "" {
		d := enrichment.Domain(a.Domain)
		if d == "" {
			return enrichment.PersonResult{}, connectors.Errorf(connectors.CodeInvalid, "%q is not a domain", a.Domain)
		}
		var f HFound
		status, err := x.get(ctx, "person.enrich", "/email-finder", url.Values{"domain": {d}, "full_name": {a.Name}}, &f)
		if err != nil || status != 200 || f.Email == "" {
			return enrichment.PersonResult{}, err
		}
		name := strings.TrimSpace(f.FirstName + " " + f.LastName)
		if name == "" {
			name = a.Name
		}
		return enrichment.PersonResult{Found: true, Confidence: clamp(f.Score), Cost: CostSearch, Person: &enrichment.Person{
			Name: name, Email: strings.ToLower(f.Email), Title: f.Position, LinkedinURL: f.LinkedinURL, Phone: f.Phone, Profiles: enrichment.Profiles{XURL: profile("x.com", f.Twitter)},
			Company: &enrichment.Company{Name: f.Company, Domain: enrichment.Domain(f.Domain)},
		}}, nil
	}
	q := url.Values{}
	if a.LinkedinURL != "" {
		q.Set("linkedin_handle", handleOf(a.LinkedinURL))
	} else {
		q.Set("email", strings.ToLower(strings.TrimSpace(a.Email)))
	}
	var p HPerson
	status, err := x.get(ctx, "person.enrich", "/people/find", q, &p)
	if err != nil || status != 200 {
		return enrichment.PersonResult{}, err
	}
	conf := 90
	if p.Fuzzy {
		conf = 60
	}
	out := &enrichment.Person{
		Name: p.Name.FullName, Email: strings.ToLower(p.Email), Title: p.Employment.Title, Seniority: seniority(p.Employment.Seniority),
		Department: p.Employment.Role, LinkedinURL: linkedinPerson(p.Linkedin.Handle), Location: place(p.Location, p.Geo), Phone: p.Phone,
		Profiles: enrichment.Profiles{XURL: profile("x.com", p.Twitter.Handle), GithubURL: profile("github.com", p.Github.Handle), FacebookURL: profile("facebook.com", p.Facebook.Handle)},
	}
	if out.Name == "" {
		out.Name = strings.TrimSpace(p.Name.GivenName + " " + p.Name.FamilyName)
	}
	if p.Employment.Domain != "" || p.Employment.Name != "" {
		out.Company = &enrichment.Company{Name: p.Employment.Name, Domain: enrichment.Domain(p.Employment.Domain)}
	}
	return enrichment.PersonResult{Found: true, Person: out, Confidence: conf, Cost: CostSearch}, nil
}

var bands = map[string]bool{"1-10": true, "11-50": true, "51-200": true, "201-500": true, "501-1000": true, "1001-5000": true, "5001+": true}

func (x *Session) company(ctx adapter.Context, args json.RawMessage) (enrichment.CompanyResult, error) {
	var a struct {
		Domain string `json:"domain"`
	}
	_ = json.Unmarshal(args, &a)
	d := enrichment.Domain(a.Domain)
	if d == "" {
		return enrichment.CompanyResult{}, connectors.Errorf(connectors.CodeInvalid, "%q is not a domain", a.Domain)
	}
	var c HCompany
	status, err := x.get(ctx, "company.enrich", "/companies/find", url.Values{"domain": {d}}, &c)
	if err != nil || status != 200 {
		return enrichment.CompanyResult{}, err
	}
	size := enrichment.SizeBand(c.Metrics.EmployeesCount)
	if size == "" && bands[c.Metrics.Employees] {
		size = c.Metrics.Employees
	}
	industry := c.Category.Industry
	if industry == "" {
		industry = c.Category.Sector
	}
	domain := enrichment.Domain(c.Domain)
	if domain == "" {
		domain = d
	}
	return enrichment.CompanyResult{Found: true, Confidence: 90, Cost: CostSearch, Company: &enrichment.Company{
		Name: c.Name, Domain: domain, Industry: industry, Size: size, Employees: c.Metrics.EmployeesCount,
		Location: place(c.Location, c.Geo), LinkedinURL: linkedinCompany(c.Linkedin.Handle), Description: c.Description, Founded: c.FoundedYear,
		Profiles: enrichment.Profiles{XURL: profile("x.com", c.Twitter.Handle), FacebookURL: profile("facebook.com", c.Facebook.Handle), InstagramURL: profile("instagram.com", c.Instagram.Handle)},
	}}, nil
}

func (x *Session) find(ctx adapter.Context, args json.RawMessage) (enrichment.FindResult, error) {
	var a struct {
		Name   string `json:"name"`
		Domain string `json:"domain"`
	}
	_ = json.Unmarshal(args, &a)
	d := enrichment.Domain(a.Domain)
	if d == "" || strings.TrimSpace(a.Name) == "" {
		return enrichment.FindResult{}, connectors.Errorf(connectors.CodeInvalid, "email.find needs a name and a domain")
	}
	var f HFound
	status, err := x.get(ctx, "email.find", "/email-finder", url.Values{"domain": {d}, "full_name": {strings.TrimSpace(a.Name)}}, &f)
	if err != nil || status != 200 || f.Email == "" {
		return enrichment.FindResult{}, err
	}
	return enrichment.FindResult{Found: true, Email: strings.ToLower(f.Email), Confidence: clamp(f.Score), Cost: CostSearch}, nil
}

func (x *Session) verify(ctx adapter.Context, args json.RawMessage) (enrichment.Verification, error) {
	var a struct {
		Email string `json:"email"`
	}
	_ = json.Unmarshal(args, &a)
	email := strings.ToLower(strings.TrimSpace(a.Email))
	if reason, ok := enrichment.Syntax(email); !ok {
		return enrichment.Verification{Email: email, Status: enrichment.Invalid, Reason: reason}, nil
	}
	var v HVerification
	status, err := x.get(ctx, "email.verify", "/email-verifier", url.Values{"email": {email}}, &v)
	if err != nil {
		return enrichment.Verification{}, err
	}
	if status == 451 {
		return enrichment.Verification{Email: email, Status: enrichment.Unknown, Reason: "the person asked Hunter.io not to process their address"}, nil
	}
	if status != 200 {
		return enrichment.Verification{Email: email, Status: enrichment.Unknown, Reason: fmt.Sprintf("Hunter.io answered %d", status)}, nil
	}
	return Verification(email, v), nil
}

// Verification maps Hunter's verification to the contract's.
func Verification(email string, v HVerification) enrichment.Verification {
	out := enrichment.Verification{Email: email, Cost: CostVerify}
	switch v.Status {
	case "valid":
		out.Status, out.Reason = enrichment.Valid, "the mail server accepts this address"
	case "invalid":
		out.Status, out.Reason = enrichment.Invalid, "the mail server refuses this address"
		if !v.MXRecords {
			out.Reason = "the domain has no mail server"
		}
	case "accept_all":
		out.Status, out.Reason = enrichment.CatchAll, "the domain accepts every address, so this one cannot be told"
	case "webmail":
		out.Status, out.Reason = enrichment.Webmail, "a personal mailbox at a free webmail service"
	case "disposable":
		out.Status, out.Reason = enrichment.Disposable, "a throwaway address service"
	default:
		out.Status, out.Reason = enrichment.Unknown, "the mail server did not tell"
		if v.Block {
			out.Reason = "the mail server blocks verification"
		}
	}
	return out
}

func clamp(n int) int {
	if n < 0 {
		return 0
	}
	if n > 100 {
		return 100
	}
	return n
}
