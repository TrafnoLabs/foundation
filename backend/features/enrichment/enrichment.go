// Package enrichment is the contract for data providers that fill in what
// is known about a person or a company (forge 62k-1): crm.enrichment@1,
// which the Enrichment test server (enrichment/enrichtest) and Hunter.io
// implement, so the CRM enriches the same way through every provider and
// 63a can ask several in order. Every type passes enrichment/contracttest.
//
// It also holds email verification that needs no provider (VerifyEmail:
// syntax, disposable domains, MX records), never an SMTP probe from
// Axiom's own addresses.
package enrichment

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The contract's reference.
const (
	ContractID  = "crm.enrichment"
	ContractRef = "crm.enrichment@1"
)

// Profiles are the addresses of a person's or a company's profiles beside
// LinkedIn (forge 099-086); a provider gives those it has.
type Profiles struct {
	XURL         string `json:"xUrl,omitempty"`
	GithubURL    string `json:"githubUrl,omitempty"`
	FacebookURL  string `json:"facebookUrl,omitempty"`
	InstagramURL string `json:"instagramUrl,omitempty"`
}

const profileProps = `
  "xUrl":{"type":"string","description":"The X (once Twitter) profile"},
  "githubUrl":{"type":"string","description":"The GitHub profile or organization"},
  "facebookUrl":{"type":"string","description":"The Facebook page"},
  "instagramUrl":{"type":"string","description":"The Instagram profile"}`

// Company is what a provider knows of a company.
type Company struct {
	Name        string `json:"name,omitempty"`
	Domain      string `json:"domain,omitempty"`
	Industry    string `json:"industry,omitempty"`
	Size        string `json:"size,omitempty"` // a band, SizeBand
	Employees   int    `json:"employees,omitempty"`
	Location    string `json:"location,omitempty"`
	LinkedinURL string `json:"linkedinUrl,omitempty"`
	Description string `json:"description,omitempty"`
	Founded     int    `json:"founded,omitempty"`
	Profiles
}

// Person is what a provider knows of a person.
type Person struct {
	Name        string `json:"name,omitempty"`
	Email       string `json:"email,omitempty"`
	Title       string `json:"title,omitempty"`
	Seniority   string `json:"seniority,omitempty"`
	Department  string `json:"department,omitempty"`
	LinkedinURL string `json:"linkedinUrl,omitempty"`
	Location    string `json:"location,omitempty"`
	Phone       string `json:"phone,omitempty"`
	Profiles
	Company *Company `json:"company,omitempty"`
}

// PersonResult is person.enrich's result.
type PersonResult struct {
	Found      bool    `json:"found"`
	Person     *Person `json:"person,omitempty"`
	Confidence int     `json:"confidence"`
	Cost       float64 `json:"cost"`
}

// CompanyResult is company.enrich's result.
type CompanyResult struct {
	Found      bool     `json:"found"`
	Company    *Company `json:"company,omitempty"`
	Confidence int      `json:"confidence"`
	Cost       float64  `json:"cost"`
}

// FindResult is email.find's result.
type FindResult struct {
	Found      bool    `json:"found"`
	Email      string  `json:"email,omitempty"`
	Confidence int     `json:"confidence"`
	Cost       float64 `json:"cost"`
}

// Verification is email.verify's result, and VerifyEmail's.
type Verification struct {
	Email  string  `json:"email"`
	Status string  `json:"status"`
	Reason string  `json:"reason,omitempty"`
	Cost   float64 `json:"cost"`
}

// The statuses of a Verification: valid (the mailbox takes mail), invalid
// (it does not, or the address cannot exist), catchAll (the domain takes
// every address, so this one cannot be told), disposable (a throwaway
// service), webmail (a personal mailbox at a free service: kept, but not
// a work address), unknown (could not be told).
const (
	Valid      = "valid"
	Invalid    = "invalid"
	CatchAll   = "catchAll"
	Disposable = "disposable"
	Webmail    = "webmail"
	Unknown    = "unknown"
)

// PersonArgs are person.enrich's arguments: an email, or a name with the
// company's domain, or a LinkedIn profile URL.
type PersonArgs struct {
	Key         string `json:"key"`
	Email       string `json:"email,omitempty"`
	Name        string `json:"name,omitempty"`
	Domain      string `json:"domain,omitempty"`
	LinkedinURL string `json:"linkedinUrl,omitempty"`
}

// CheckPerson checks person.enrich's arguments the same way for every
// type.
func CheckPerson(a PersonArgs) error {
	switch {
	case a.Key == "":
		return connectors.Errorf(connectors.CodeInvalid, "person.enrich needs a key")
	case a.Email == "" && a.LinkedinURL == "" && (a.Name == "" || a.Domain == ""):
		return connectors.Errorf(connectors.CodeInvalid, "person.enrich needs an email, a LinkedIn URL, or a name with the company's domain")
	case a.Email != "" && !strings.Contains(a.Email, "@"):
		return connectors.Errorf(connectors.CodeInvalid, "%q is not an email address", a.Email)
	}
	return nil
}

// Domain normalizes a domain or a website: lower case, no scheme, no
// www., no path; "" when it is not a domain.
func Domain(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, p := range []string{"https://", "http://"} {
		s = strings.TrimPrefix(s, p)
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	s = strings.TrimPrefix(strings.TrimSuffix(s, "."), "www.")
	if !strings.Contains(s, ".") || strings.ContainsAny(s, " \t:") {
		return ""
	}
	return s
}

// SizeBand is a company's size band from its number of employees.
func SizeBand(employees int) string {
	switch {
	case employees <= 0:
		return ""
	case employees <= 10:
		return "1-10"
	case employees <= 50:
		return "11-50"
	case employees <= 200:
		return "51-200"
	case employees <= 500:
		return "201-500"
	case employees <= 1000:
		return "501-1000"
	case employees <= 5000:
		return "1001-5000"
	}
	return "5001+"
}

func obj(props string, required ...string) json.RawMessage {
	r := ""
	if len(required) > 0 {
		b, _ := json.Marshal(required)
		r = `,"required":` + string(b)
	}
	return json.RawMessage(`{"type":"object","properties":{` + props + `}` + r + `}`)
}

// CompanySchema is a company's JSON Schema.
const CompanySchema = `{"type":"object","description":"What the provider knows of a company","properties":{
  "name":{"type":"string","description":"The company's name"},
  "domain":{"type":"string","description":"Its web domain, e.g. northwind.test"},
  "industry":{"type":"string","description":"Its industry"},
  "size":{"type":"string","enum":["1-10","11-50","51-200","201-500","501-1000","1001-5000","5001+"],"description":"Its size band by employees"},
  "employees":{"type":"integer","description":"About how many people work there"},
  "location":{"type":"string","description":"Where it is based: city, region, country"},
  "linkedinUrl":{"type":"string","description":"Its LinkedIn page"},
  "description":{"type":"string","description":"What it does, in a sentence or two"},
  "founded":{"type":"integer","description":"The year it was founded"},` + profileProps + `}}`

// PersonSchema is a person's JSON Schema.
const PersonSchema = `{"type":"object","description":"What the provider knows of a person","properties":{
  "name":{"type":"string","description":"Their full name"},
  "email":{"type":"string","description":"Their work email"},
  "title":{"type":"string","description":"Their job title"},
  "seniority":{"type":"string","description":"Their level: owner, executive, director, manager, senior, entry"},
  "department":{"type":"string","description":"Their department, e.g. sales, engineering, operations"},
  "linkedinUrl":{"type":"string","description":"Their LinkedIn profile"},
  "location":{"type":"string","description":"Where they are: city, region, country"},
  "phone":{"type":"string","description":"A work phone, E.164"},` + profileProps + `,
  "company":` + CompanySchema + `}}`

const costProp = `"cost":{"type":"number","description":"Credits the call spent at the provider; 0 when nothing was found or the answer came from its cache"}`
const confProp = `"confidence":{"type":"integer","minimum":0,"maximum":100,"description":"How sure the provider is, 0 to 100"}`

// VerificationSchema is a verification's JSON Schema.
const VerificationSchema = `{"type":"object","description":"Whether an address takes mail","properties":{
  "email":{"type":"string","description":"The address checked, lower case"},
  "status":{"type":"string","enum":["valid","invalid","catchAll","disposable","webmail","unknown"],"description":"valid: takes mail; invalid: does not or cannot exist; catchAll: the domain takes every address; disposable: a throwaway service; webmail: a personal mailbox at a free service; unknown: could not be told"},
  "reason":{"type":"string","description":"Why, in plain words"},
  ` + costProp + `},"required":["email","status","cost"]}`

// Contract is crm.enrichment@1.
func Contract() connectors.Contract {
	paid := []string{connectors.CodeInvalid, connectors.CodeAuth, connectors.CodeRateLimited, connectors.CodeUnavailable, connectors.CodeNotSupported}
	keyProp := `"key":{"type":"string","description":"Our id for this lookup, so a retried call is answered from the first and pays once"}`
	return connectors.Contract{
		ID: ContractID, Version: 1,
		Meta: connectors.Meta{Title: "Enrichment", Description: "Fills in what a data provider the tenant pays for knows about a person or a company (Hunter.io, later People Data Labs and Apollo): a person's title, seniority, LinkedIn, X, GitHub and other profiles, location and company from their email or name; a company's industry, size, location, profiles and description from its domain; a likely work email from a name and domain; and whether an address takes mail. Each lookup is keyed so a retry pays once and says what it cost; nothing found costs nothing.", Tags: []string{"crm", "enrichment", "prospecting", "email", "verification"}},
		Operations: []connectors.Operation{
			{
				ID: "person.enrich", Title: "Enrich a person", Description: "What the provider knows of a person, found by their email, by their name with their company's domain, or by their LinkedIn profile URL. found is false (and nothing is charged) when the provider does not know them.",
				Effect: connectors.EffectRead, Key: "key",
				Args: obj(keyProp+`,
  "email":{"type":"string","description":"Their email address"},
  "name":{"type":"string","description":"Their full name, with domain"},
  "domain":{"type":"string","description":"Their company's domain, with name"},
  "linkedinUrl":{"type":"string","description":"Their LinkedIn profile URL"}`, "key"),
				Result: obj(`"found":{"type":"boolean","description":"Whether the provider knows them"},
  "person":`+PersonSchema+`,
  `+confProp+`,
  `+costProp, "found", "confidence", "cost"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"key":"c-1","email":"ada@northwind.test"}`), Result: json.RawMessage(`{"found":true,"person":{"name":"Ada Byron","email":"ada@northwind.test","title":"VP Operations","seniority":"executive","department":"operations","linkedinUrl":"https://www.linkedin.com/in/ada-byron-nw","location":"Austin, Texas, United States","company":{"name":"Northwind Robotics","domain":"northwind.test"}},"confidence":92,"cost":1}`)}},
				Errors:   paid,
			},
			{
				ID: "company.enrich", Title: "Enrich a company", Description: "What the provider knows of a company, found by its web domain. found is false (and nothing is charged) when the provider does not know it.",
				Effect: connectors.EffectRead, Key: "key",
				Args: obj(keyProp+`,
  "domain":{"type":"string","description":"The company's web domain, e.g. northwind.test"}`, "key", "domain"),
				Result: obj(`"found":{"type":"boolean","description":"Whether the provider knows it"},
  "company":`+CompanySchema+`,
  `+confProp+`,
  `+costProp, "found", "confidence", "cost"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"key":"co-1","domain":"northwind.test"}`), Result: json.RawMessage(`{"found":true,"company":{"name":"Northwind Robotics","domain":"northwind.test","industry":"Industrial automation","size":"51-200","employees":140,"location":"Austin, Texas, United States","linkedinUrl":"https://www.linkedin.com/company/northwind-robotics","description":"Warehouse picking robots for mid-size distributors.","founded":2016},"confidence":95,"cost":1}`)}},
				Errors:   paid,
			},
			{
				ID: "email.find", Title: "Find a work email", Description: "The most likely work email of a person at a company, from their name and the company's domain, with how sure the provider is. found is false (and nothing is charged) when it cannot tell.",
				Effect: connectors.EffectRead, Key: "key",
				Args: obj(keyProp+`,
  "name":{"type":"string","description":"Their full name"},
  "domain":{"type":"string","description":"The company's domain"}`, "key", "name", "domain"),
				Result: obj(`"found":{"type":"boolean","description":"Whether an address was found"},
  "email":{"type":"string","description":"The address"},
  `+confProp+`,
  `+costProp, "found", "confidence", "cost"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"key":"f-1","name":"Ada Byron","domain":"northwind.test"}`), Result: json.RawMessage(`{"found":true,"email":"ada@northwind.test","confidence":91,"cost":1}`)}},
				Errors:   paid,
			},
			{
				ID: "email.verify", Title: "Verify an email", Description: "Whether an address takes mail, as the provider tells by asking its mail server (never by sending it mail): valid, invalid, catchAll, disposable, webmail or unknown, with why.",
				Effect: connectors.EffectRead, Key: "key",
				Args: obj(keyProp+`,
  "email":{"type":"string","description":"The address"}`, "key", "email"),
				Result:   json.RawMessage(VerificationSchema),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"key":"v-1","email":"ada@northwind.test"}`), Result: json.RawMessage(`{"email":"ada@northwind.test","status":"valid","reason":"the mail server accepts this address","cost":0.5}`)}},
				Errors:   paid,
			},
			{
				ID: "check", Title: "Check", Description: "Signs in: whether the connection's credentials work.",
				Effect: connectors.EffectRead, Args: obj(``),
				Result:   obj(`"ok":{"type":"boolean","description":"Always true: a failure is an error"}`, "ok"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors:   []string{connectors.CodeAuth, connectors.CodeUnavailable},
			},
		},
	}
}

// Contribute registers crm.enrichment@1.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, "enrichment", []connectors.Contract{Contract()}, nil)
}

// Meter counts one lookup a provider type made (forge 62k-2): the
// provider, the operation, the outside service's HTTP status (404 when it
// knew nothing) and when it started. Serve hands the types one that
// writes a usage record of feature "enrich" (usage.Recorder.Lookup); nil
// counts nothing.
type Meter func(ctx context.Context, provider, op string, status int, start time.Time)
