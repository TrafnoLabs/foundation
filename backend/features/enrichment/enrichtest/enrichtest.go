// Package enrichtest is the Enrichment test server (forge 62k-1): a
// builtin connector type, enrichtest.data, implementing crm.enrichment@1
// over a pretend provider's population of people and companies in memory,
// scripted through its own contract enrichtest.control@1 (people and
// companies added, calls failing) and showing every call it answered with
// its cost, so enrichment, budgets and imports are built and tested
// without paying a real provider. Connections naming the same account
// share its population, its log and its credits.
//
// It starts with a seeded population (Seed): Northwind Robotics
// (northwind.test) with three people, Blue Fern Café (bluefern.test) with
// one, and catchall.test, whose mail server takes every address.
//
// It takes the Bulk mail test server's form; its state lives in the
// process that serves the type: give it one adapter instance.
package enrichtest

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/enrichment"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The test server's type and control contract.
const (
	TypeID     = "enrichtest.data"
	ControlID  = "enrichtest.control"
	ControlRef = "enrichtest.control@1"
)

// The credits each operation costs when it finds something.
const (
	CostPerson  = 1.0
	CostCompany = 1.0
	CostFind    = 1.0
	CostVerify  = 0.5
)

const settings = `{"type":"object","properties":{
  "account":{"type":"string","title":"Account","description":"The pretend provider account; connections naming the same one share its people, companies, log and credits. The connection's own when left empty"}}}`

// Type is the test server's connector type.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{enrichment.ContractRef, ControlRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(settings),
		Meta: connectors.Meta{Title: "Enrichment test server", Description: "A pretend data provider in memory: implements crm.enrichment@1 (people and companies enriched, work emails found, addresses verified, each lookup keyed and costed) over a seeded population, and lets tests add people and companies or fail calls through enrichtest.control@1, which also shows every call it answered with its cost. For tests and trying enrichment by hand; it costs nothing real.", Tags: []string{"crm", "enrichment", "test"}},
	}
}

const personArgs = `{"type":"object","properties":{
  "name":{"type":"string","description":"Their full name"},
  "email":{"type":"string","description":"Their work email"},
  "title":{"type":"string","description":"Their job title"},
  "seniority":{"type":"string","description":"Their level"},
  "department":{"type":"string","description":"Their department"},
  "linkedinUrl":{"type":"string","description":"Their LinkedIn profile"},
  "location":{"type":"string","description":"Where they are"},
  "phone":{"type":"string","description":"A work phone"},
  "xUrl":{"type":"string","description":"Their X profile"},
  "githubUrl":{"type":"string","description":"Their GitHub profile"},
  "company":{"type":"object","description":"Their company, by domain: {name, domain}","properties":{"name":{"type":"string","description":"Its name"},"domain":{"type":"string","description":"Its domain"}}}},"required":["name","email"]}`

// ControlContract is enrichtest.control@1.
func ControlContract() connectors.Contract {
	ok := json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean","description":"Always true"}},"required":["ok"]}`)
	return connectors.Contract{
		ID: ControlID, Version: 1,
		Meta: connectors.Meta{Title: "Enrichment test server control", Description: "Makes the Enrichment test server act like a real provider's data: people and companies it knows, mailboxes that take mail, calls failing; and shows its population, every call it answered with what it cost, the credits spent and the faults still to happen. For tests only.", Tags: []string{"crm", "enrichment", "test"}},
		Operations: []connectors.Operation{
			{
				ID: "addPerson", Title: "Add a person", Description: "The provider now knows this person (their email's mailbox takes mail); their company's domain must be known or is added by name.",
				Effect: connectors.EffectWrite, Args: json.RawMessage(personArgs), Result: ok,
				Examples: []connectors.Example{{Args: json.RawMessage(`{"name":"Lee Park","email":"lee@bluefern.test","title":"Owner","company":{"name":"Blue Fern Café","domain":"bluefern.test"}}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors:   []string{connectors.CodeInvalid},
			},
			{
				ID: "addCompany", Title: "Add a company", Description: "The provider now knows this company.",
				Effect: connectors.EffectWrite, Args: json.RawMessage(strings.Replace(enrichment.CompanySchema, `}}}`, `}},"required":["name","domain"]}`, 1)), Result: ok,
				Examples: []connectors.Example{{Args: json.RawMessage(`{"name":"Copper Kettle","domain":"copperkettle.test","industry":"Food and beverage","employees":12}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors:   []string{connectors.CodeInvalid},
			},
			{
				ID: "fail", Title: "Fail the next calls", Description: "Makes the next times calls of a crm.enrichment operation fail with the error kind given (rateLimited and unavailable are retried by jobs).",
				Effect: connectors.EffectWrite,
				Args: json.RawMessage(`{"type":"object","properties":{
  "operation":{"type":"string","description":"The crm.enrichment operation, e.g. person.enrich"},
  "times":{"type":"integer","minimum":1,"description":"How many calls fail; once when left out"},
  "kind":{"type":"string","enum":["auth","notFound","conflict","invalid","rateLimited","unavailable","notSupported"],"description":"The error code; unavailable when left out"}},"required":["operation"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"operation":"person.enrich","times":2,"kind":"rateLimited"}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors: []string{connectors.CodeInvalid},
			},
			{
				ID: "state", Title: "Show the state", Description: "The account's people and companies, every lookup it answered (oldest first, with its key, what it was asked, whether it found something and its cost; a repeated key is not charged again), the credits spent, and the faults still to happen.",
				Effect: connectors.EffectRead, Args: json.RawMessage(`{"type":"object","properties":{}}`),
				Result: json.RawMessage(`{"type":"object","properties":{
  "people":{"type":"array","items":` + enrichment.PersonSchema + `,"description":"The people it knows"},
  "companies":{"type":"array","items":` + enrichment.CompanySchema + `,"description":"The companies it knows"},
  "calls":{"type":"array","description":"The lookups it answered, oldest first","items":{"type":"object","properties":{
    "operation":{"type":"string","description":"The operation"},
    "key":{"type":"string","description":"The lookup's key"},
    "input":{"type":"string","description":"What it was asked: an email, a domain, a name at a domain"},
    "found":{"type":"boolean","description":"Whether it found something"},
    "cost":{"type":"number","description":"Credits charged"},
    "repeat":{"type":"boolean","description":"A key answered before: given the first answer, not charged"}},"required":["operation","key","input","found","cost"]}},
  "credits":{"type":"number","description":"Credits spent in all"},
  "faults":{"type":"array","description":"Faults still to happen","items":{"type":"object","properties":{"operation":{"type":"string","description":"The operation"},"times":{"type":"integer","description":"Calls left to fail"},"kind":{"type":"string","description":"The error code"}},"required":["operation"]}}},"required":["people","companies","calls","credits","faults"]}`),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"people":[],"companies":[],"calls":[],"credits":0,"faults":[]}`)}},
			},
		},
	}
}

// Contribute registers the test server's type and control contract.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, TypeID, []connectors.Contract{ControlContract()}, []connectors.Type{Type()})
}

// Server holds every account in this process.
type Server struct {
	mu       sync.Mutex
	accounts map[string]*account
}

// New makes an empty test server.
func New() *Server { return &Server{accounts: map[string]*account{}} }

// Default is the test server the builtin adapter serves.
var Default = New()

// Call is one lookup the server answered.
type Call struct {
	Operation string  `json:"operation"`
	Key       string  `json:"key"`
	Input     string  `json:"input"`
	Found     bool    `json:"found"`
	Cost      float64 `json:"cost"`
	Repeat    bool    `json:"repeat,omitempty"`
}

type fault struct {
	kind  string
	times int
}

type account struct {
	people    map[string]*enrichment.Person // by email
	companies map[string]*enrichment.Company
	answers   map[string]json.RawMessage // op/key → its answer
	calls     []Call
	credits   float64
	faults    map[string]*fault
}

// Seed is the population every account starts with.
func Seed() ([]enrichment.Company, []enrichment.Person) {
	nw := enrichment.Company{Name: "Northwind Robotics", Domain: "northwind.test", Industry: "Industrial automation", Size: "51-200", Employees: 140, Location: "Austin, Texas, United States",
		LinkedinURL: "https://www.linkedin.com/company/northwind-robotics", Description: "Warehouse picking robots for mid-size distributors.", Founded: 2016,
		Profiles: enrichment.Profiles{XURL: "https://x.com/northwindbots", InstagramURL: "https://www.instagram.com/northwindrobotics"}}
	bf := enrichment.Company{Name: "Blue Fern Café", Domain: "bluefern.test", Industry: "Food and beverage", Size: "11-50", Employees: 18, Location: "Portland, Oregon, United States",
		Description: "A neighbourhood café and bakery with two locations.", Founded: 2019}
	ca := enrichment.Company{Name: "Catchall Logistics", Domain: "catchall.test", Industry: "Logistics", Size: "201-500", Employees: 320, Location: "Rotterdam, Netherlands"}
	short := func(c enrichment.Company) *enrichment.Company {
		return &enrichment.Company{Name: c.Name, Domain: c.Domain}
	}
	return []enrichment.Company{nw, bf, ca}, []enrichment.Person{
		{Name: "Ada Byron", Email: "ada@northwind.test", Title: "VP Operations", Seniority: "executive", Department: "operations", LinkedinURL: "https://www.linkedin.com/in/ada-byron-nw", Location: "Austin, Texas, United States", Company: short(nw),
			Profiles: enrichment.Profiles{XURL: "https://x.com/adabyron_nw", GithubURL: "https://github.com/adabyron"}},
		{Name: "Grace Hopper", Email: "grace@northwind.test", Title: "Head of Engineering", Seniority: "director", Department: "engineering", LinkedinURL: "https://www.linkedin.com/in/grace-hopper-nw", Location: "Austin, Texas, United States", Phone: "+15125550142", Company: short(nw)},
		{Name: "Alan Turing", Email: "alan.turing@northwind.test", Title: "Purchasing Manager", Seniority: "manager", Department: "operations", Location: "Dallas, Texas, United States", Company: short(nw)},
		{Name: "Mia Santos", Email: "mia@bluefern.test", Title: "Owner", Seniority: "owner", Department: "management", LinkedinURL: "https://www.linkedin.com/in/mia-santos-cafe", Location: "Portland, Oregon, United States", Company: short(bf)},
	}
}

func (s *Server) account(tenant uint64, name string) *account {
	k := fmt.Sprintf("%d/%s", tenant, name)
	a := s.accounts[k]
	if a == nil {
		a = &account{people: map[string]*enrichment.Person{}, companies: map[string]*enrichment.Company{}, answers: map[string]json.RawMessage{}, faults: map[string]*fault{}}
		cs, ps := Seed()
		for i := range cs {
			a.companies[cs[i].Domain] = &cs[i]
		}
		for i := range ps {
			a.people[ps[i].Email] = &ps[i]
		}
		s.accounts[k] = a
	}
	return a
}

// Impl is the adapter implementation of the test server's type.
func (s *Server) Impl() adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		var st struct{ Account string }
		_ = json.Unmarshal(conn.Settings, &st)
		if st.Account == "" {
			st.Account = conn.ID
		}
		return &session{s: s, tenant: ctx.Tenant(), account: st.Account}, nil
	}}
}

// Options are adapter options serving only the test server, for tests.
func (s *Server) Options(name string) adapter.Options {
	return adapter.Options{Name: name, Types: []connectors.Type{Type()}, Contracts: []connectors.Contract{enrichment.Contract(), ControlContract()}, Impls: []adapter.Impl{s.Impl()}}
}

type session struct {
	s       *Server
	tenant  uint64
	account string
}

func (x *session) Close() error { return nil }

func errf(code, format string, args ...any) error { return connectors.Errorf(code, format, args...) }

func norm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func (a *account) byName(name, domain string) *enrichment.Person {
	for _, p := range a.people {
		if norm(p.Name) == norm(name) && p.Company != nil && p.Company.Domain == domain {
			return p
		}
	}
	return nil
}

func (a *account) byLinkedin(u string) *enrichment.Person {
	u = strings.TrimSuffix(norm(u), "/")
	for _, p := range a.people {
		if p.LinkedinURL != "" && strings.TrimSuffix(norm(p.LinkedinURL), "/") == u {
			return p
		}
	}
	return nil
}

// person gives a copy with the company filled from the population.
func (a *account) person(p *enrichment.Person) *enrichment.Person {
	c := *p
	if p.Company != nil {
		if co := a.companies[p.Company.Domain]; co != nil {
			cc := *co
			c.Company = &cc
		}
	}
	return &c
}

func (x *session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()
	a := x.s.account(x.tenant, x.account)
	if ctx.Contract == ControlRef {
		return x.control(a, op, args)
	}
	if f := a.faults[op]; f != nil && f.times > 0 {
		f.times--
		if f.times == 0 {
			delete(a.faults, op)
		}
		return nil, errf(f.kind, "the test server failed %s as asked", op)
	}
	if op == "check" {
		return json.RawMessage(`{"ok":true}`), nil
	}
	var in struct{ Key, Email, Name, Domain, LinkedinURL string }
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, errf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
	}
	if in.Key == "" {
		return nil, errf(connectors.CodeInvalid, "%s needs a key", op)
	}
	if prev, ok := a.answers[op+"/"+in.Key]; ok {
		for _, c := range a.calls {
			if c.Operation == op && c.Key == in.Key {
				a.calls = append(a.calls, Call{Operation: op, Key: in.Key, Input: c.Input, Found: c.Found, Repeat: true})
				break
			}
		}
		return prev, nil
	}
	var out any
	var input string
	var found bool
	var cost float64
	switch op {
	case "person.enrich":
		if err := enrichment.CheckPerson(enrichment.PersonArgs{Key: in.Key, Email: in.Email, Name: in.Name, Domain: in.Domain, LinkedinURL: in.LinkedinURL}); err != nil {
			return nil, err
		}
		var p *enrichment.Person
		switch {
		case in.Email != "":
			input, p = norm(in.Email), a.people[norm(in.Email)]
		case in.LinkedinURL != "":
			input, p = in.LinkedinURL, a.byLinkedin(in.LinkedinURL)
		default:
			input, p = in.Name+" at "+enrichment.Domain(in.Domain), a.byName(in.Name, enrichment.Domain(in.Domain))
		}
		r := enrichment.PersonResult{}
		if p != nil {
			found, cost = true, CostPerson
			r = enrichment.PersonResult{Found: true, Person: a.person(p), Confidence: 92, Cost: cost}
		}
		out = r
	case "company.enrich":
		d := enrichment.Domain(in.Domain)
		if d == "" {
			return nil, errf(connectors.CodeInvalid, "company.enrich needs a domain like northwind.test")
		}
		input = d
		r := enrichment.CompanyResult{}
		if c := a.companies[d]; c != nil {
			cc := *c
			found, cost = true, CostCompany
			r = enrichment.CompanyResult{Found: true, Company: &cc, Confidence: 95, Cost: cost}
		}
		out = r
	case "email.find":
		d := enrichment.Domain(in.Domain)
		if d == "" || strings.TrimSpace(in.Name) == "" {
			return nil, errf(connectors.CodeInvalid, "email.find needs a name and a domain")
		}
		input = in.Name + " at " + d
		r := enrichment.FindResult{}
		if p := a.byName(in.Name, d); p != nil {
			found, cost = true, CostFind
			r = enrichment.FindResult{Found: true, Email: p.Email, Confidence: 91, Cost: cost}
		}
		out = r
	case "email.verify":
		e := norm(in.Email)
		if e == "" {
			return nil, errf(connectors.CodeInvalid, "email.verify needs an email")
		}
		input, found, cost = e, true, CostVerify
		out = a.verify(e)
	default:
		return nil, errf(connectors.CodeNotSupported, "the test server has no operation %s", op)
	}
	if v, ok := out.(enrichment.Verification); ok {
		v.Cost = cost
		out = v
	}
	raw, _ := json.Marshal(out)
	a.answers[op+"/"+in.Key] = raw
	a.calls = append(a.calls, Call{Operation: op, Key: in.Key, Input: input, Found: found, Cost: cost})
	a.credits += cost
	return raw, nil
}

// verify tells as a provider's mailbox check would: a known person's
// address is valid, catchall.test takes everything, other addresses at a
// known company's domain do not exist, throwaway and free services are
// named, and the rest cannot be told.
func (a *account) verify(e string) enrichment.Verification {
	v := enrichment.Verification{Email: e}
	if why, ok := enrichment.Syntax(e); !ok {
		v.Status, v.Reason = enrichment.Invalid, why
		return v
	}
	d := e[strings.LastIndex(e, "@")+1:]
	switch {
	case a.people[e] != nil:
		v.Status, v.Reason = enrichment.Valid, "the mail server accepts this address"
	case d == "catchall.test":
		v.Status, v.Reason = enrichment.CatchAll, "the mail server accepts every address at "+d
	case a.companies[d] != nil:
		v.Status, v.Reason = enrichment.Invalid, "the mail server refuses this address"
	case enrichment.IsWebmail(d):
		v.Status, v.Reason = enrichment.Webmail, d+" is a free personal mail service"
	case strings.HasSuffix(d, "mailinator.com"):
		v.Status, v.Reason = enrichment.Disposable, d+" is a throwaway mail service"
	default:
		v.Status, v.Reason = enrichment.Unknown, "the mail server did not say"
	}
	return v
}

func (x *session) control(a *account, op string, args json.RawMessage) (json.RawMessage, error) {
	ok := json.RawMessage(`{"ok":true}`)
	switch op {
	case "addPerson":
		var p enrichment.Person
		if err := json.Unmarshal(args, &p); err != nil || p.Name == "" || !strings.Contains(p.Email, "@") {
			return nil, errf(connectors.CodeInvalid, "addPerson needs a name and an email")
		}
		p.Email = norm(p.Email)
		if p.Company == nil {
			p.Company = &enrichment.Company{Domain: p.Email[strings.LastIndex(p.Email, "@")+1:]}
		}
		p.Company.Domain = enrichment.Domain(p.Company.Domain)
		if a.companies[p.Company.Domain] == nil {
			name := p.Company.Name
			if name == "" {
				name = p.Company.Domain
			}
			a.companies[p.Company.Domain] = &enrichment.Company{Name: name, Domain: p.Company.Domain}
		}
		a.people[p.Email] = &p
		return ok, nil
	case "addCompany":
		var c enrichment.Company
		if err := json.Unmarshal(args, &c); err != nil || c.Name == "" || enrichment.Domain(c.Domain) == "" {
			return nil, errf(connectors.CodeInvalid, "addCompany needs a name and a domain")
		}
		c.Domain = enrichment.Domain(c.Domain)
		if c.Size == "" {
			c.Size = enrichment.SizeBand(c.Employees)
		}
		a.companies[c.Domain] = &c
		return ok, nil
	case "fail":
		var in struct {
			Operation, Kind string
			Times           int
		}
		_ = json.Unmarshal(args, &in)
		if in.Operation == "" {
			return nil, errf(connectors.CodeInvalid, "fail needs an operation")
		}
		if in.Kind == "" {
			in.Kind = connectors.CodeUnavailable
		}
		a.faults[in.Operation] = &fault{kind: in.Kind, times: max(in.Times, 1)}
		return ok, nil
	case "state":
		type f struct {
			Operation string `json:"operation"`
			Times     int    `json:"times"`
			Kind      string `json:"kind"`
		}
		out := struct {
			People    []*enrichment.Person  `json:"people"`
			Companies []*enrichment.Company `json:"companies"`
			Calls     []Call                `json:"calls"`
			Credits   float64               `json:"credits"`
			Faults    []f                   `json:"faults"`
		}{People: []*enrichment.Person{}, Companies: []*enrichment.Company{}, Calls: append([]Call{}, a.calls...), Credits: a.credits, Faults: []f{}}
		for _, p := range a.people {
			out.People = append(out.People, p)
		}
		sort.Slice(out.People, func(i, j int) bool { return out.People[i].Email < out.People[j].Email })
		for _, c := range a.companies {
			out.Companies = append(out.Companies, c)
		}
		sort.Slice(out.Companies, func(i, j int) bool { return out.Companies[i].Domain < out.Companies[j].Domain })
		for o, ft := range a.faults {
			out.Faults = append(out.Faults, f{Operation: o, Times: ft.times, Kind: ft.kind})
		}
		sort.Slice(out.Faults, func(i, j int) bool { return out.Faults[i].Operation < out.Faults[j].Operation })
		return json.Marshal(out)
	}
	return nil, errf(connectors.CodeNotSupported, "the test server's control has no operation %s", op)
}
