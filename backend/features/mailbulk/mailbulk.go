// Package mailbulk is the contract for bulk email providers (forge 62c-1a):
// mail.bulk@1, which the Bulk mail test server (mailbulk/bulktest) and
// Amazon SES implement, so a go-to-market send goes the same way through
// every provider. Every type passes mailbulk/contracttest.
package mailbulk

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The contract's reference.
const (
	ContractID  = "mail.bulk"
	ContractRef = "mail.bulk@1"
)

// MaxBatch is how many recipients one send may carry (SES's bulk limit).
const MaxBatch = 50

// Identity is a sending domain's state at the provider (identity.status).
type Identity struct {
	Domain   string   `json:"domain"`
	Verified bool     `json:"verified"`
	DKIM     string   `json:"dkim"` // verified, pending, failed or none
	Records  []Record `json:"records"`
}

// Record is a DNS record the provider asks the domain to publish.
type Record struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Value   string `json:"value"`
	Purpose string `json:"purpose"`
}

// Recipient is one recipient of a send, with its own key, merge fields
// and headers (the unsubscribe link differs per recipient).
type Recipient struct {
	Key     string            `json:"key"`
	To      string            `json:"to"`
	Name    string            `json:"name,omitempty"`
	Merge   map[string]string `json:"merge,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// Send is send's arguments.
type Send struct {
	Key        string      `json:"key"`
	From       string      `json:"from"`
	FromName   string      `json:"fromName,omitempty"`
	ReplyTo    string      `json:"replyTo,omitempty"`
	Subject    string      `json:"subject"`
	HTML       string      `json:"html,omitempty"`
	Text       string      `json:"text,omitempty"`
	Tags       []string    `json:"tags,omitempty"`
	Recipients []Recipient `json:"recipients"`
}

// Result is one recipient's outcome: accepted (a new message), duplicate
// (its key was sent before; the first message's id), rejected (with why;
// the others in the batch still go) or deferred (not sent because the
// provider asked to slow down part way: send it again later, under the
// same key).
type Result struct {
	Key       string `json:"key"`
	MessageID string `json:"messageId,omitempty"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
}

// The statuses of a Result.
const (
	Accepted  = "accepted"
	Duplicate = "duplicate"
	Rejected  = "rejected"
	Deferred  = "deferred"
)

var field = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.]+)\s*\}\}`)

// Merge fills {{field}} placeholders from the recipient's merge fields,
// plus to and name; an unknown field becomes empty. html escapes the
// values for HTML.
func Merge(s string, r Recipient, html bool) string {
	return field.ReplaceAllStringFunc(s, func(m string) string {
		k := field.FindStringSubmatch(m)[1]
		v, ok := r.Merge[k]
		if !ok {
			switch k {
			case "to", "email":
				v = r.To
			case "name":
				v = r.Name
			}
		}
		if html {
			v = htmlEscape.Replace(v)
		}
		return v
	})
}

var htmlEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&#34;", "'", "&#39;")

// CheckSend checks a send's arguments the same way for every type: a from
// address, a subject, a body, 1 to MaxBatch recipients with distinct keys
// and an address each. A recipient's own fault is not an error here: the
// type rejects that recipient alone.
func CheckSend(s Send) error {
	switch {
	case s.Key == "":
		return connectors.Errorf(connectors.CodeInvalid, "a send needs a key")
	case !strings.Contains(s.From, "@"):
		return connectors.Errorf(connectors.CodeInvalid, "from is an address like news@example.com")
	case strings.TrimSpace(s.Subject) == "":
		return connectors.Errorf(connectors.CodeInvalid, "a send needs a subject")
	case s.HTML == "" && s.Text == "":
		return connectors.Errorf(connectors.CodeInvalid, "a send needs html or text")
	case len(s.Recipients) == 0 || len(s.Recipients) > MaxBatch:
		return connectors.Errorf(connectors.CodeInvalid, "a send takes 1 to %d recipients, not %d", MaxBatch, len(s.Recipients))
	}
	seen := map[string]bool{}
	for i, r := range s.Recipients {
		if r.Key == "" {
			return connectors.Errorf(connectors.CodeInvalid, "recipient %d has no key", i+1)
		}
		if seen[r.Key] {
			return connectors.Errorf(connectors.CodeInvalid, "key %q is given twice", r.Key)
		}
		seen[r.Key] = true
	}
	return nil
}

// ValidAddress is a plain check that an address has one @ with text on
// both sides and a dot in its domain.
func ValidAddress(a string) bool {
	at := strings.LastIndex(a, "@")
	return at > 0 && at < len(a)-1 && strings.Count(a, "@") == 1 && strings.Contains(a[at+1:], ".") && !strings.ContainsAny(a, " \t\r\n<>,")
}

// CleanDomain is a sending domain as it is asked for, lowercased.
func CleanDomain(s string) (string, error) {
	d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
	if len(d) > 253 || !domainName.MatchString(d) {
		return "", connectors.Errorf(connectors.CodeInvalid, "domain is a domain like news.example.com")
	}
	return d, nil
}

var domainName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]*[a-z0-9]$`)

// DomainOf is an address's domain, lowercased.
func DomainOf(a string) string {
	return strings.ToLower(a[strings.LastIndex(a, "@")+1:])
}

func obj(props string, required ...string) json.RawMessage {
	r := ""
	if len(required) > 0 {
		b, _ := json.Marshal(required)
		r = `,"required":` + string(b)
	}
	return json.RawMessage(`{"type":"object","properties":{` + props + `}` + r + `}`)
}

// IdentitySchema is identity.status's result's JSON Schema.
const IdentitySchema = `{"type":"object","description":"A sending domain at the provider","properties":{
  "domain":{"type":"string","description":"The domain"},
  "verified":{"type":"boolean","description":"Whether the provider lets the domain send"},
  "dkim":{"type":"string","enum":["verified","pending","failed","none"],"description":"Whether the provider signs its mail with DKIM keys the domain publishes"},
  "records":{"type":"array","description":"The DNS records the provider asks the domain to publish","items":{"type":"object","properties":{
    "type":{"type":"string","description":"CNAME, TXT or MX"},
    "name":{"type":"string","description":"The record's name"},
    "value":{"type":"string","description":"Its value"},
    "purpose":{"type":"string","description":"What it is for: dkim, verification, mailFrom"}},"required":["type","name","value","purpose"]}}},"required":["domain","verified","dkim","records"]}`

const recipientSchema = `{"type":"object","description":"One recipient","properties":{
  "key":{"type":"string","description":"Our id for this recipient's message, the idempotency key"},
  "to":{"type":"string","description":"The address"},
  "name":{"type":"string","description":"The recipient's name, shown in To and as {{name}}"},
  "merge":{"type":"object","additionalProperties":{"type":"string"},"description":"Values for {{field}} placeholders in the subject and body"},
  "headers":{"type":"object","additionalProperties":{"type":"string"},"description":"Headers of this recipient's message, e.g. List-Unsubscribe"}},"required":["key","to"]}`

const resultSchema = `{"type":"object","description":"One recipient's outcome","properties":{
  "key":{"type":"string","description":"The recipient's key"},
  "messageId":{"type":"string","description":"The provider's message id"},
  "status":{"type":"string","enum":["accepted","duplicate","rejected","deferred"],"description":"accepted: sent now; duplicate: its key was sent before (the first message's id); rejected: not sent; deferred: not sent yet because the provider asked to slow down, send again later"},
  "reason":{"type":"string","description":"Why it was rejected"}},"required":["key","status"]}`

const notice = `"id":{"type":"string","description":"The event's id at the provider"},
  "messageId":{"type":"string","description":"The message's id, as send gave it"},
  "to":{"type":"string","description":"The recipient's address"},
  "at":{"type":"string","description":"When it happened, RFC 3339"}`

// Contract is mail.bulk@1.
func Contract() connectors.Contract {
	retryable := []string{connectors.CodeRateLimited, connectors.CodeUnavailable}
	both := []string{connectors.DeliveryWatch, connectors.DeliveryCallback}
	return connectors.Contract{
		ID: ContractID, Version: 1,
		Meta: connectors.Meta{Title: "Bulk email", Description: "Sends marketing and newsletter email through a bulk provider account the tenant owns (Amazon SES, later Postmark and SendGrid): the state of a sending domain with the DNS records it needs, sending one message to up to 50 recipients with their own merge fields and headers (keyed per recipient, so a retry sends once), and the provider's reports back as events: delivered, bounced, complained, opened and clicked.", Tags: []string{"email", "bulk", "newsletter", "marketing", "deliverability"}},
		Operations: []connectors.Operation{
			{
				ID: "identity.status", Title: "Check a sending domain", Description: "Whether the provider lets a domain send, whether its DKIM signing is verified, and the DNS records the provider asks the domain to publish.",
				Effect:   connectors.EffectRead,
				Args:     obj(`"domain":{"type":"string","description":"The domain, e.g. news.example.com"}`, "domain"),
				Result:   json.RawMessage(IdentitySchema),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"domain":"ledgerly.test"}`), Result: json.RawMessage(`{"domain":"ledgerly.test","verified":true,"dkim":"verified","records":[{"type":"CNAME","name":"k1._domainkey.ledgerly.test","value":"k1.dkim.bulktest.invalid","purpose":"dkim"}]}`)}},
				Errors:   append([]string{connectors.CodeInvalid, connectors.CodeAuth}, retryable...),
			},
			{
				ID: "send", Title: "Send to recipients", Description: "Sends one message to up to 50 recipients, each its own copy with {{field}} placeholders in the subject and body filled from its merge fields (and {{name}}, {{to}}) and its own headers. The batch and each recipient are keyed: a key already sent gives duplicate with the first message's id and sends nothing. A recipient the provider refuses (a bad address, a suppressed one) is rejected with a reason while the others go. From must be on a verified domain.",
				Effect: connectors.EffectSend, Key: "key",
				Args: obj(`"key":{"type":"string","description":"Our id for this batch, so a retried call gives the first one's results"},
  "from":{"type":"string","description":"The sending address, on a verified domain"},
  "fromName":{"type":"string","description":"The sender's name"},
  "replyTo":{"type":"string","description":"Where replies go"},
  "subject":{"type":"string","description":"The subject, with {{field}} placeholders"},
  "html":{"type":"string","description":"The HTML body, with {{field}} placeholders (values HTML-escaped)"},
  "text":{"type":"string","description":"The plain-text body, with {{field}} placeholders"},
  "tags":{"type":"array","items":{"type":"string"},"description":"Labels the provider keeps on the messages, e.g. the campaign"},
  "recipients":{"type":"array","minItems":1,"maxItems":50,"items":`+recipientSchema+`,"description":"The recipients"}`, "key", "from", "subject", "recipients"),
				Result:   obj(`"results":{"type":"array","items":`+resultSchema+`,"description":"Each recipient's outcome, in order"}`, "results"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"key":"s1-b1","from":"news@ledgerly.test","subject":"Hello {{name}}","text":"Hi {{name}}","recipients":[{"key":"s1-c1","to":"dana@example.com","name":"Dana"}]}`), Result: json.RawMessage(`{"results":[{"key":"s1-c1","messageId":"m-1","status":"accepted"}]}`)}},
				Errors:   append([]string{connectors.CodeInvalid, connectors.CodeAuth}, retryable...),
			},
			{
				ID: "check", Title: "Check", Description: "Signs in: whether the connection's credentials work.",
				Effect: connectors.EffectRead, Args: obj(``),
				Result:   obj(`"ok":{"type":"boolean","description":"Always true: a failure is an error"}`, "ok"),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors:   []string{connectors.CodeAuth, connectors.CodeUnavailable},
			},
		},
		Events: []connectors.EventDef{
			{
				ID: "delivered", Title: "Delivered", Description: "The recipient's mail server accepted the message.",
				Payload: obj(notice, "id", "messageId", "to", "at"), Example: json.RawMessage(`{"id":"e-1","messageId":"m-1","to":"dana@example.com","at":"2026-12-10T15:00:05Z"}`),
				IDFields: []string{"id"}, Delivery: both, Subscription: "Delivery",
			},
			{
				ID: "bounced", Title: "Bounced", Description: "The message could not be delivered: permanent (the address does not exist; never send to it again) or transient (a full mailbox, try later).",
				Payload: obj(notice+`,
  "type":{"type":"string","enum":["permanent","transient"],"description":"permanent or transient"},
  "reason":{"type":"string","description":"The receiving server's reason"}`, "id", "messageId", "to", "at", "type"),
				Example:  json.RawMessage(`{"id":"e-2","messageId":"m-2","to":"nobody@example.com","at":"2026-12-10T15:00:06Z","type":"permanent","reason":"550 5.1.1 user unknown"}`),
				IDFields: []string{"id"}, Delivery: both, Subscription: "Bounce",
			},
			{
				ID: "complained", Title: "Marked as spam", Description: "The recipient marked the message as spam; never send them marketing again.",
				Payload: obj(notice, "id", "messageId", "to", "at"), Example: json.RawMessage(`{"id":"e-3","messageId":"m-1","to":"dana@example.com","at":"2026-12-10T16:00:00Z"}`),
				IDFields: []string{"id"}, Delivery: both, Subscription: "Complaint",
			},
			{
				ID: "opened", Title: "Opened", Description: "The message's tracking image loaded; unreliable, since mail apps load or block images on their own.",
				Payload: obj(notice, "id", "messageId", "to", "at"), Example: json.RawMessage(`{"id":"e-4","messageId":"m-1","to":"dana@example.com","at":"2026-12-10T16:00:00Z"}`),
				IDFields: []string{"id"}, Delivery: both, Subscription: "Open",
			},
			{
				ID: "clicked", Title: "Clicked", Description: "The recipient followed a link the provider tracks.",
				Payload: obj(notice+`,
  "url":{"type":"string","description":"The link followed"}`, "id", "messageId", "to", "at", "url"),
				Example:  json.RawMessage(`{"id":"e-5","messageId":"m-1","to":"dana@example.com","at":"2026-12-10T16:01:00Z","url":"https://ledgerly.test/pricing"}`),
				IDFields: []string{"id"}, Delivery: both, Subscription: "Click",
			},
		},
	}
}

// Contribute registers mail.bulk@1.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, "mailbulk", []connectors.Contract{Contract()}, nil)
}
