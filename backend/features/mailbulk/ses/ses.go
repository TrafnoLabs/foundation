// Package ses is Amazon SES as a mail.bulk@1 type (forge 62c-1b):
// mail.ses, on the SES v2 API signed with Signature Version 4, with the
// connection's own AWS account. The deployment's account, shared by the
// tenants it sends for, is mailbulk/shared (forge 62c-3), over the same
// session with tenants.go.
//
// A connection's settings are region, accessKeyId, secretAccessKey (a
// secret) and an optional configurationSet, whose event destination is
// an SNS topic subscribed to the connection's hook address.
//
//   - check: GET /v2/email/account.
//   - identity.status: GET /v2/email/identities/<domain>; the DKIM tokens
//     become the CNAME records to publish; an unknown domain is not
//     verified, with no records (add it in SES first).
//   - send: one POST /v2/email/outbound-emails per recipient, each with
//     its merged subject and bodies and its own headers. SES has no
//     idempotency key: the batch key is the connector ledger's, and a
//     recipient key this session already sent is a duplicate. A throttle
//     part way defers the rest of the batch (status deferred). The from
//     domain is checked first, so an unverified one is invalid.
//   - events: SES's event publishing through SNS, verified by the SNS
//     message signature (the signing certificate fetched only from an
//     SNS host), the subscription confirmed on its first message;
//     Delivery, Bounce, Complaint, Open and Click become delivered,
//     bounced, complained, opened and clicked, one per recipient.
//
// Tests run against ses/sessim, never AWS.
package ses

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/mailbulk"
)

// TypeID is the connector type.
const TypeID = "mail.ses"

// Scheme names how callbacks are verified: SNS message signatures.
const Scheme = "sns"

// SettingsSchema is mail.ses's settings.
const SettingsSchema = `{"type":"object","properties":{
  "region":{"type":"string","title":"Region","description":"The AWS region the SES account sends from, e.g. us-east-1"},
  "accessKeyId":{"type":"string","title":"Access key id","description":"An IAM access key allowed ses:SendEmail, ses:GetEmailIdentity and ses:GetAccount"},
  "secretAccessKey":{"type":"secret","title":"Secret access key","description":"The access key's secret"},
  "configurationSet":{"type":"string","title":"Configuration set","description":"The SES configuration set every send names; its event destination is an SNS topic subscribed to this connection's hook address, for bounces, complaints and deliveries"},
  "topicArn":{"type":"string","title":"SNS topic","description":"The ARN of that SNS topic; when set, messages from any other topic are refused"}},
  "required":["region","accessKeyId","secretAccessKey"]}`

// Type is mail.ses.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{mailbulk.ContractRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(SettingsSchema),
		Receives: Scheme,
		Meta:     connectors.Meta{Title: "Amazon SES", Description: "Bulk email through the tenant's own Amazon SES account: implements mail.bulk@1, sending domains with their DKIM records, sends of up to 50 recipients with merge fields and per-recipient headers (List-Unsubscribe), and bounces, complaints, deliveries, opens and clicks back through SES event publishing to SNS.", Tags: []string{"email", "bulk", "ses", "aws"}},
	}
}

// Settings are what a connection resolves to.
type Settings struct {
	Region           string `json:"region"`
	AccessKeyID      string `json:"accessKeyId"`
	SecretAccessKey  string `json:"secretAccessKey"`
	ConfigurationSet string `json:"configurationSet"`
	TopicArn         string `json:"topicArn"`
}

// Options are for tests: Endpoint the SES address for a region
// (https://email.<region>.amazonaws.com when nil), HTTP the client, Now
// the clock, SNSHost whether a host may serve SNS certificates and
// subscription links (sns.<region>.amazonaws.com when nil).
type Options struct {
	Endpoint func(region string) string
	HTTP     *http.Client
	Now      func() time.Time
	SNSHost  func(host string) bool
}

func (o Options) endpoint(region string) string {
	if o.Endpoint != nil {
		return strings.TrimRight(o.Endpoint(region), "/")
	}
	return "https://email." + region + ".amazonaws.com"
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now().UTC()
	}
	return time.Now().UTC()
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
	}, Receive: receiver{o}}
}

func readSettings(conn adapter.Connection) (Settings, error) {
	var st Settings
	if len(conn.Settings) > 0 {
		if err := json.Unmarshal(conn.Settings, &st); err != nil {
			return st, connectors.Errorf(connectors.CodeInvalid, "the connection's settings are not valid: %v", err)
		}
	}
	return st, nil
}

// Open opens a connection's session.
func Open(conn adapter.Connection, o Options) (*Session, error) {
	st, err := readSettings(conn)
	if err != nil {
		return nil, err
	}
	if st.Region == "" || st.AccessKeyID == "" || st.SecretAccessKey == "" {
		return nil, connectors.Errorf(connectors.CodeAuth, "the connection needs a region, an access key id and its secret").NotRetryable()
	}
	return &Session{o: o, st: st, hc: o.client(), sent: map[string]string{}, batches: map[string]json.RawMessage{}, verified: map[string]time.Time{}}, nil
}

// Session is one connection's SES account.
type Session struct {
	o  Options
	st Settings
	hc *http.Client

	mu       sync.Mutex
	sent     map[string]string          // recipient key → message id
	batches  map[string]json.RawMessage // batch key → its results
	verified map[string]time.Time       // domain → when it was seen verified
}

func (x *Session) Close() error { return nil }

// apiError is SES's error body.
type apiError struct {
	Type    string
	Message string `json:"message"`
}

// do sends one signed request and decodes the reply into out.
func (x *Session) do(ctx adapter.Context, method, path string, in, out any) (int, *apiError, error) {
	var body []byte
	if in != nil {
		body, _ = json.Marshal(in)
	}
	r, err := http.NewRequestWithContext(ctx, method, x.o.endpoint(x.st.Region)+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, connectors.Errorf(connectors.CodeInvalid, "%v", err)
	}
	if in != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	Sign(r, body, x.st.AccessKeyID, x.st.SecretAccessKey, x.st.Region, Service, x.o.now())
	resp, err := x.hc.Do(r)
	if err != nil {
		if ue := (*url.Error)(nil); errors.As(err, &ue) {
			err = ue.Err // the address says nothing to a person
		}
		return 0, nil, connectors.Errorf(connectors.CodeUnavailable, "SES cannot be reached: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		e := &apiError{Type: resp.Header.Get("X-Amzn-Errortype")}
		_ = json.Unmarshal(raw, e)
		if i := strings.IndexByte(e.Type, ':'); i >= 0 {
			e.Type = e.Type[:i]
		}
		if e.Message == "" {
			e.Message = http.StatusText(resp.StatusCode)
		}
		return resp.StatusCode, e, nil
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, nil, connectors.Errorf(connectors.CodeUnavailable, "SES's reply is not readable: %v", err)
		}
	}
	return resp.StatusCode, nil, nil
}

// errorOf maps an SES error to a connector error.
func errorOf(status int, e *apiError) error {
	switch {
	case status == 429 || e.Type == "TooManyRequestsException" || e.Type == "LimitExceededException" || e.Type == "Throttling":
		return connectors.Errorf(connectors.CodeRateLimited, "SES asks to slow down: %s", e.Message)
	case status == 401 || status == 403:
		return connectors.Errorf(connectors.CodeAuth, "SES refused the credentials: %s", e.Message).NotRetryable()
	case status == 404:
		return connectors.Errorf(connectors.CodeNotFound, "%s", e.Message)
	case status >= 500:
		return connectors.Errorf(connectors.CodeUnavailable, "SES failed: %s", e.Message)
	}
	return connectors.Errorf(connectors.CodeInvalid, "SES refused it (%s): %s", e.Type, e.Message)
}

type identity struct {
	IdentityType             string
	VerifiedForSendingStatus bool
	DkimAttributes           struct {
		Status string
		Tokens []string
	}
}

func (x *Session) identity(ctx adapter.Context, domain string) (mailbulk.Identity, error) {
	var id identity
	status, e, err := x.do(ctx, "GET", "/v2/email/identities/"+url.PathEscape(domain), nil, &id)
	if err != nil {
		return mailbulk.Identity{}, err
	}
	out := mailbulk.Identity{Domain: domain, DKIM: "none", Records: []mailbulk.Record{}}
	if e != nil {
		if status == 404 || e.Type == "NotFoundException" {
			return out, nil
		}
		return out, errorOf(status, e)
	}
	out.Verified = id.VerifiedForSendingStatus
	switch id.DkimAttributes.Status {
	case "SUCCESS":
		out.DKIM = "verified"
	case "PENDING", "TEMPORARY_FAILURE":
		out.DKIM = "pending"
	case "FAILED":
		out.DKIM = "failed"
	}
	for _, t := range id.DkimAttributes.Tokens {
		out.Records = append(out.Records, mailbulk.Record{Type: "CNAME", Name: t + "._domainkey." + domain, Value: t + ".dkim.amazonses.com", Purpose: "dkim"})
	}
	return out, nil
}

type content struct {
	Simple struct {
		Subject struct{ Data string } `json:"Subject"`
		Body    struct {
			Text *struct{ Data string } `json:"Text,omitempty"`
			Html *struct{ Data string } `json:"Html,omitempty"`
		} `json:"Body"`
		Headers []header `json:"Headers,omitempty"`
	} `json:"Simple"`
}

type header struct{ Name, Value string }

type tag struct{ Name, Value string }

type outbound struct {
	FromEmailAddress     string
	Destination          struct{ ToAddresses []string }
	ReplyToAddresses     []string `json:",omitempty"`
	Content              content
	EmailTags            []tag  `json:",omitempty"`
	ConfigurationSetName string `json:",omitempty"`
	TenantName           string `json:",omitempty"`
}

func (x *Session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	switch op {
	case "check":
		status, e, err := x.do(ctx, "GET", "/v2/email/account", nil, nil)
		if err != nil {
			return nil, err
		}
		if e != nil {
			return nil, errorOf(status, e)
		}
		return json.RawMessage(`{"ok":true}`), nil
	case "identity.status":
		var in struct{ Domain string }
		_ = json.Unmarshal(args, &in)
		d, err := mailbulk.CleanDomain(in.Domain)
		if err != nil {
			return nil, err
		}
		id, err := x.identity(ctx, d)
		if err != nil {
			return nil, err
		}
		return json.Marshal(id)
	case "send":
		var in mailbulk.Send
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
		}
		if err := mailbulk.CheckSend(in); err != nil {
			return nil, err
		}
		x.mu.Lock()
		done, ok := x.batches[in.Key]
		x.mu.Unlock()
		if ok {
			return done, nil
		}
		res, err := x.Send(ctx, in, As{})
		if err != nil {
			return nil, err
		}
		out, err := json.Marshal(map[string]any{"results": res})
		if err == nil {
			x.mu.Lock()
			x.batches[in.Key] = out
			x.mu.Unlock()
		}
		return out, err
	}
	return nil, connectors.Errorf(connectors.CodeNotSupported, "mail.ses has no operation %s", op)
}

// sendable says whether the from domain is verified, asking SES at most
// every ten minutes once it was.
func (x *Session) sendable(ctx adapter.Context, domain string) error {
	x.mu.Lock()
	at, ok := x.verified[domain]
	x.mu.Unlock()
	if ok && x.o.now().Sub(at) < 10*time.Minute {
		return nil
	}
	id, err := x.identity(ctx, domain)
	if err != nil {
		return err
	}
	if !id.Verified {
		return connectors.Errorf(connectors.CodeInvalid, "the domain %s is not verified in SES: add it and publish its DKIM records first", domain)
	}
	x.mu.Lock()
	x.verified[domain] = x.o.now()
	x.mu.Unlock()
	return nil
}

// Send sends a checked batch, one message per recipient, as somebody the
// account sends for when as names one.
func (x *Session) Send(ctx adapter.Context, in mailbulk.Send, as As) ([]mailbulk.Result, error) {
	if err := x.sendable(ctx, mailbulk.DomainOf(in.From)); err != nil {
		return nil, err
	}
	from := in.From
	if in.FromName != "" {
		from = fmt.Sprintf("%q <%s>", in.FromName, in.From)
	}
	out := []mailbulk.Result{}
	slow := false
	for _, r := range in.Recipients {
		x.mu.Lock()
		prev, dup := x.sent[r.Key]
		x.mu.Unlock()
		switch {
		case dup:
			out = append(out, mailbulk.Result{Key: r.Key, MessageID: prev, Status: mailbulk.Duplicate})
			continue
		case slow:
			out = append(out, mailbulk.Result{Key: r.Key, Status: mailbulk.Deferred, Reason: "SES asked to slow down"})
			continue
		case !mailbulk.ValidAddress(r.To):
			out = append(out, mailbulk.Result{Key: r.Key, Status: mailbulk.Rejected, Reason: fmt.Sprintf("%q is not an address", r.To)})
			continue
		}
		m := outbound{FromEmailAddress: from, ConfigurationSetName: x.st.ConfigurationSet, TenantName: as.Tenant}
		to := r.To
		if r.Name != "" {
			to = fmt.Sprintf("%q <%s>", r.Name, r.To)
		}
		m.Destination.ToAddresses = []string{to}
		if in.ReplyTo != "" {
			m.ReplyToAddresses = []string{in.ReplyTo}
		}
		m.Content.Simple.Subject.Data = mailbulk.Merge(in.Subject, r, false)
		if in.Text != "" {
			m.Content.Simple.Body.Text = &struct{ Data string }{mailbulk.Merge(in.Text, r, false)}
		}
		if in.HTML != "" {
			m.Content.Simple.Body.Html = &struct{ Data string }{mailbulk.Merge(in.HTML, r, true)}
		}
		for k, v := range r.Headers {
			m.Content.Simple.Headers = append(m.Content.Simple.Headers, header{k, v})
		}
		m.EmailTags = append(m.EmailTags, tag{"axiomKey", tagValue(r.Key)})
		for i, t := range in.Tags {
			m.EmailTags = append(m.EmailTags, tag{fmt.Sprintf("axiomTag%d", i+1), tagValue(t)})
		}
		for _, k := range slices.Sorted(maps.Keys(as.Tags)) {
			m.EmailTags = append(m.EmailTags, tag{k, tagValue(as.Tags[k])})
		}
		var reply struct{ MessageId string }
		status, e, err := x.do(ctx, "POST", "/v2/email/outbound-emails", m, &reply)
		if err != nil {
			if len(out) == 0 {
				return nil, err
			}
			slow = true
			out = append(out, mailbulk.Result{Key: r.Key, Status: mailbulk.Deferred, Reason: "SES could not be reached"})
			continue
		}
		if e != nil && as.Tenant != "" && stopped(e) {
			if len(out) == 0 {
				return nil, ErrStopped
			}
			slow = true
			out = append(out, mailbulk.Result{Key: r.Key, Status: mailbulk.Deferred, Reason: "SES stopped the sender"})
			continue
		}
		if e != nil {
			ce := errorOf(status, e).(*connectors.Error)
			switch ce.Code {
			case connectors.CodeRateLimited, connectors.CodeUnavailable:
				if len(out) == 0 {
					return nil, ce
				}
				slow = true
				out = append(out, mailbulk.Result{Key: r.Key, Status: mailbulk.Deferred, Reason: ce.Message})
			case connectors.CodeAuth:
				return nil, ce
			default:
				out = append(out, mailbulk.Result{Key: r.Key, Status: mailbulk.Rejected, Reason: e.Message})
			}
			continue
		}
		x.mu.Lock()
		x.sent[r.Key] = reply.MessageId
		x.mu.Unlock()
		out = append(out, mailbulk.Result{Key: r.Key, MessageID: reply.MessageId, Status: mailbulk.Accepted})
	}
	return out, nil
}

// tagValue keeps what SES allows in a tag value: letters, digits, _ and -.
func tagValue(s string) string {
	var b strings.Builder
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteRune(c)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() > 256 {
		return b.String()[:256]
	}
	return b.String()
}
