package ses

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/mailbulk"
)

// SNSMessage is an SNS HTTP(S) delivery's body.
type SNSMessage struct {
	Type             string
	MessageId        string
	Token            string `json:",omitempty"`
	TopicArn         string
	Subject          string `json:",omitempty"`
	Message          string
	SubscribeURL     string `json:",omitempty"`
	Timestamp        string
	SignatureVersion string
	Signature        string
	SigningCertURL   string
	UnsubscribeURL   string `json:",omitempty"`
}

// StringToSign is what SNS signs: the fields of its type, each name then
// its value on their own lines, in this order.
func (m SNSMessage) StringToSign() string {
	var b strings.Builder
	add := func(k, v string) { b.WriteString(k + "\n" + v + "\n") }
	add("Message", m.Message)
	add("MessageId", m.MessageId)
	if m.Type == "Notification" {
		if m.Subject != "" {
			add("Subject", m.Subject)
		}
	} else {
		add("SubscribeURL", m.SubscribeURL)
	}
	add("Timestamp", m.Timestamp)
	if m.Type != "Notification" {
		add("Token", m.Token)
	}
	add("TopicArn", m.TopicArn)
	add("Type", m.Type)
	return b.String()
}

// HashOf is the hash a SignatureVersion names: 1 SHA1, 2 SHA256.
func HashOf(version string) (crypto.Hash, bool) {
	switch version {
	case "1":
		return crypto.SHA1, true
	case "2":
		return crypto.SHA256, true
	}
	return 0, false
}

// Digest hashes the string to sign with h.
func Digest(h crypto.Hash, s string) []byte {
	if h == crypto.SHA1 {
		d := sha1.Sum([]byte(s))
		return d[:]
	}
	d := sha256.Sum256([]byte(s))
	return d[:]
}

var snsHost = regexp.MustCompile(`^sns\.[a-z0-9-]+\.amazonaws\.com(\.cn)?$`)

func (o Options) snsHost(host string) bool {
	if o.SNSHost != nil {
		return o.SNSHost(host)
	}
	return snsHost.MatchString(host)
}

// snsURL checks that a certificate or subscription link is https on an
// SNS host, so a forged message cannot make us fetch anything else.
func (o Options) snsURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || !o.snsHost(u.Host) || u.User != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "%q is not an SNS address", raw)
	}
	return u, nil
}

var certs sync.Map // certificate URL → *x509.Certificate

func (o Options) cert(ctx adapter.Context, raw string) (*x509.Certificate, error) {
	if c, ok := certs.Load(raw); ok {
		return c.(*x509.Certificate), nil
	}
	u, err := o.snsURL(raw)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(u.Path, ".pem") {
		return nil, connectors.Errorf(connectors.CodeInvalid, "%q is not a certificate", raw)
	}
	r, _ := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	resp, err := o.client().Do(r)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "SNS's certificate cannot be fetched: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "SNS's certificate cannot be fetched: %s", resp.Status)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	block, _ := pem.Decode(body)
	if block == nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "SNS's certificate is not PEM")
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "SNS's certificate cannot be read: %v", err)
	}
	if now := o.now(); now.Before(c.NotBefore) || now.After(c.NotAfter) {
		return nil, connectors.Errorf(connectors.CodeInvalid, "SNS's certificate is not valid now")
	}
	certs.Store(raw, c)
	return c, nil
}

// VerifySNS checks an SNS message's signature against its certificate.
func (o Options) VerifySNS(ctx adapter.Context, m SNSMessage) error {
	h, ok := HashOf(m.SignatureVersion)
	if !ok {
		return connectors.Errorf(connectors.CodeInvalid, "SNS signature version %q is not known", m.SignatureVersion)
	}
	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil || len(sig) == 0 {
		return connectors.Errorf(connectors.CodeInvalid, "the SNS signature is missing")
	}
	c, err := o.cert(ctx, m.SigningCertURL)
	if err != nil {
		return err
	}
	pub, ok := c.PublicKey.(*rsa.PublicKey)
	if !ok {
		return connectors.Errorf(connectors.CodeInvalid, "SNS's certificate is not RSA")
	}
	if err := rsa.VerifyPKCS1v15(pub, h, Digest(h, m.StringToSign()), sig); err != nil {
		return connectors.Errorf(connectors.CodeInvalid, "the SNS signature does not match")
	}
	return nil
}

type receiver struct{ o Options }

// Receive verifies an SNS delivery: a subscription is confirmed by
// visiting its link, a notification becomes one event per recipient.
func (r receiver) Receive(ctx adapter.Context, conn adapter.Connection, cb adapter.Callback) ([]adapter.Event, error) {
	st, err := readSettings(conn)
	if err != nil {
		return nil, err
	}
	m, err := r.o.Accept(ctx, st.TopicArn, cb.Body)
	if err != nil || m == nil {
		return nil, err
	}
	return EventsOf(conn.ID, *m)
}

// Accept verifies one SNS delivery from topic (any when empty) and gives
// its notification: nil for one about the subscription itself, which is
// confirmed by visiting its link.
func (o Options) Accept(ctx adapter.Context, topic string, body []byte) (*SNSMessage, error) {
	var m SNSMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the body is not an SNS message")
	}
	if err := o.VerifySNS(ctx, m); err != nil {
		return nil, err
	}
	if topic != "" && m.TopicArn != topic {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the message is from topic %s, not the connection's", m.TopicArn)
	}
	switch m.Type {
	case "SubscriptionConfirmation":
		u, err := o.snsURL(m.SubscribeURL)
		if err != nil {
			return nil, err
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
		resp, err := o.client().Do(req)
		if err != nil {
			return nil, connectors.Errorf(connectors.CodeUnavailable, "the SNS subscription cannot be confirmed: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, connectors.Errorf(connectors.CodeUnavailable, "the SNS subscription cannot be confirmed: %s", resp.Status)
		}
		return nil, nil
	case "UnsubscribeConfirmation":
		return nil, nil
	case "Notification":
		return &m, nil
	}
	return nil, connectors.Errorf(connectors.CodeInvalid, "SNS message type %q is not known", m.Type)
}

// TagsOf are the tags of the message a notification is about, as Send
// gave them.
func TagsOf(m SNSMessage) map[string]string {
	var e struct {
		Mail struct {
			Tags map[string][]string `json:"tags"`
		} `json:"mail"`
	}
	_ = json.Unmarshal([]byte(m.Message), &e)
	out := map[string]string{}
	for k, v := range e.Mail.Tags {
		if len(v) > 0 {
			out[k] = v[0]
		}
	}
	return out
}

// sesEvent is an SES event (event publishing) or notification (feedback
// forwarding), as an SNS notification's Message holds it.
type sesEvent struct {
	EventType        string `json:"eventType"`
	NotificationType string `json:"notificationType"`
	Mail             struct {
		Timestamp   string   `json:"timestamp"`
		MessageID   string   `json:"messageId"`
		Destination []string `json:"destination"`
	} `json:"mail"`
	Bounce struct {
		BounceType        string `json:"bounceType"`
		Timestamp         string `json:"timestamp"`
		BouncedRecipients []struct {
			EmailAddress   string `json:"emailAddress"`
			DiagnosticCode string `json:"diagnosticCode"`
			Status         string `json:"status"`
		} `json:"bouncedRecipients"`
	} `json:"bounce"`
	Complaint struct {
		Timestamp            string `json:"timestamp"`
		ComplainedRecipients []struct {
			EmailAddress string `json:"emailAddress"`
		} `json:"complainedRecipients"`
	} `json:"complaint"`
	Delivery struct {
		Timestamp  string   `json:"timestamp"`
		Recipients []string `json:"recipients"`
	} `json:"delivery"`
	Open struct {
		Timestamp string `json:"timestamp"`
	} `json:"open"`
	Click struct {
		Timestamp string `json:"timestamp"`
		Link      string `json:"link"`
	} `json:"click"`
}

func bare(addr string) string {
	if a, err := mail.ParseAddress(addr); err == nil {
		return strings.ToLower(a.Address)
	}
	return strings.ToLower(strings.TrimSpace(addr))
}

func token(s string) string {
	var b strings.Builder
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// EventsOf turns an SNS notification of an SES event into mail.bulk
// events, one per recipient, with ids from the SNS message id (SNS sends
// a message again with the same id, so a repeat is one event).
func EventsOf(connection string, m SNSMessage) ([]adapter.Event, error) {
	var e sesEvent
	if err := json.Unmarshal([]byte(m.Message), &e); err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the notification is not an SES event")
	}
	kind := e.EventType
	if kind == "" {
		kind = e.NotificationType
	}
	type one struct {
		name, to, at string
		extra        map[string]any
	}
	var out []one
	switch kind {
	case "Delivery":
		for _, to := range e.Delivery.Recipients {
			out = append(out, one{"delivered", to, e.Delivery.Timestamp, nil})
		}
	case "Bounce":
		typ := "transient"
		if e.Bounce.BounceType == "Permanent" {
			typ = "permanent"
		}
		for _, b := range e.Bounce.BouncedRecipients {
			reason := b.DiagnosticCode
			if reason == "" {
				reason = strings.TrimSpace(e.Bounce.BounceType + " " + b.Status)
			}
			out = append(out, one{"bounced", b.EmailAddress, e.Bounce.Timestamp, map[string]any{"type": typ, "reason": reason}})
		}
	case "Complaint":
		for _, c := range e.Complaint.ComplainedRecipients {
			out = append(out, one{"complained", c.EmailAddress, e.Complaint.Timestamp, nil})
		}
	case "Open":
		for _, to := range e.Mail.Destination {
			out = append(out, one{"opened", to, e.Open.Timestamp, nil})
		}
	case "Click":
		for _, to := range e.Mail.Destination {
			out = append(out, one{"clicked", to, e.Click.Timestamp, map[string]any{"url": e.Click.Link}})
		}
	default: // Send, Reject, DeliveryDelay, Rendering Failure, Subscription: not mail.bulk's
		return nil, nil
	}
	id := token(m.MessageId)
	if id == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the SNS message has no id")
	}
	events := make([]adapter.Event, 0, len(out))
	for i, x := range out {
		at, err := time.Parse(time.RFC3339Nano, x.at)
		if err != nil {
			at, _ = time.Parse(time.RFC3339Nano, m.Timestamp)
		}
		at = at.UTC()
		eid := id + "-" + strconv.Itoa(i)
		p := map[string]any{"id": eid, "messageId": e.Mail.MessageID, "to": bare(x.to), "at": at.Format(time.RFC3339)}
		for k, v := range x.extra {
			p[k] = v
		}
		raw, _ := json.Marshal(p)
		events = append(events, adapter.Event{Contract: mailbulk.ContractRef, Name: x.name, ID: connection + "-" + eid, Payload: raw, At: at})
	}
	return events, nil
}
