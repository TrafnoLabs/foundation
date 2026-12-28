// Package sessim is a stand-in for Amazon SES v2 and its SNS event
// publishing (forge 62c-1b), written from AWS's API reference, so
// mail.ses is tested without an AWS account: an HTTPS server that checks
// each request's Signature Version 4, keeps the account's identities and
// sent messages, answers as SES does (errors in X-Amzn-Errortype), and
// raises the SES events of each message as SNS notifications signed by a
// certificate it serves itself.
//
// The mailbox simulator's addresses act as SES's do: success@ delivers,
// bounce@ bounces permanently, complaint@ delivers then complains, each
// with +labels; any other address delivers.
package sessim

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/mailbulk/ses"
)

// Simulator is one SES account in one region.
type Simulator struct {
	Region, KeyID, Secret, TopicArn string
	Server                          *httptest.Server

	key     *rsa.PrivateKey
	certPEM []byte

	mu         sync.Mutex
	identities map[string]*Identity
	messages   []*Message
	throttle   int // sends refused with a throttle after the next `allow`
	allow      int
	confirmed  bool
	n          int
	sns        []Notification // every notification, in order
	tenants    map[string]*Tenant
	sandbox    bool
}

// Tenant is a tenant of the account, which sends only from what is
// associated with it.
type Tenant struct {
	Resources []string // ARNs
	Stopped   bool
}

// Identity is a domain in the account.
type Identity struct {
	Verified bool
	DKIM     string // SUCCESS, PENDING, FAILED
	Tokens   []string
}

// Message is one sent message, as SES received it.
type Message struct {
	ID, From, To, Subject, Text, HTML, ConfigurationSet string
	Tenant                                              string
	ReplyTo                                             []string
	Headers                                             map[string]string
	Tags                                                map[string]string
	Events                                              []string
}

// Notification is an SNS HTTP delivery: its headers and body.
type Notification struct {
	MessageID string // the SES message's, "" for a subscription
	Header    http.Header
	Body      []byte
}

// New starts a simulator; Close stops it.
func New() *Simulator {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "sns.sessim.invalid"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		panic(err)
	}
	s := &Simulator{Region: "us-east-1", KeyID: "AKIDSESSIM", Secret: "sessim-secret", TopicArn: "arn:aws:sns:us-east-1:123456789012:axiom-ses",
		key: key, certPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), identities: map[string]*Identity{}, tenants: map[string]*Tenant{}}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(s.serve))
	return s
}

// Close stops the server.
func (s *Simulator) Close() { s.Server.Close() }

// Host is the server's host:port, which plays SNS's host too.
func (s *Simulator) Host() string { u, _ := url.Parse(s.Server.URL); return u.Host }

// Options are mail.ses's options for this simulator.
func (s *Simulator) Options() ses.Options {
	return ses.Options{
		Endpoint: func(string) string { return s.Server.URL },
		HTTP:     s.Server.Client(),
		SNSHost:  func(h string) bool { return h == s.Host() },
	}
}

// Settings are a connection's settings for this account.
func (s *Simulator) Settings() string {
	raw, _ := json.Marshal(map[string]string{"region": s.Region, "accessKeyId": s.KeyID, "secretAccessKey": s.Secret, "configurationSet": "axiom", "topicArn": s.TopicArn})
	return string(raw)
}

// Verify adds a domain, verified with DKIM SUCCESS (or the state given).
func (s *Simulator) Verify(domain string, dkim ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := "SUCCESS"
	if len(dkim) > 0 {
		st = dkim[0]
	}
	s.identities[strings.ToLower(domain)] = identity(domain, st)
}

func identity(domain, st string) *Identity {
	return &Identity{Verified: st == "SUCCESS", DKIM: st, Tokens: []string{"tok1" + domain[:1], "tok2" + domain[:1], "tok3" + domain[:1]}}
}

// Account is the account's id, as its ARNs carry it.
const Account = "123456789012"

// Tenant gives a tenant of the account, false when there is none.
func (s *Simulator) Tenant(name string) (Tenant, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tenants[name]
	if !ok {
		return Tenant{}, false
	}
	return Tenant{Resources: append([]string(nil), t.Resources...), Stopped: t.Stopped}, true
}

// Stop has SES stop a tenant's sending, as its reputation policy does.
func (s *Simulator) Stop(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.tenants[name]; t != nil {
		t.Stopped = true
	}
}

// Sandbox puts the account in SES's sandbox, or takes it out.
func (s *Simulator) Sandbox(in bool) {
	s.mu.Lock()
	s.sandbox = in
	s.mu.Unlock()
}

// Add adds a domain still waiting for its DKIM records.
func (s *Simulator) Add(domain string) { s.Verify(domain, "PENDING") }

// Throttle lets the next allow sends through, then refuses the next n
// with TooManyRequestsException.
func (s *Simulator) Throttle(allow, n int) {
	s.mu.Lock()
	s.allow, s.throttle = allow, n
	s.mu.Unlock()
}

// Messages are the sent messages.
func (s *Simulator) Messages() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Message, len(s.messages))
	for i, m := range s.messages {
		out[i] = *m
	}
	return out
}

// Events are a message's SES events so far, by SES's names.
func (s *Simulator) Events(messageID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.messages {
		if m.ID == messageID {
			return append([]string(nil), m.Events...)
		}
	}
	return nil
}

// Notifications are the SNS deliveries of a message's events, or with ""
// every delivery (the subscription's included).
func (s *Simulator) Notifications(messageID string) []Notification {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Notification
	for _, n := range s.sns {
		if messageID == "" || n.MessageID == messageID {
			out = append(out, n)
		}
	}
	return out
}

// Confirmed says whether the subscription link was visited.
func (s *Simulator) Confirmed() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.confirmed }

// Subscribe makes the SubscriptionConfirmation SNS sends a new
// subscriber.
func (s *Simulator) Subscribe() Notification {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := ses.SNSMessage{Type: "SubscriptionConfirmation", MessageId: s.id("sub"), Token: "tok-confirm", TopicArn: s.TopicArn,
		Message:      "You have chosen to subscribe to the topic " + s.TopicArn,
		SubscribeURL: s.Server.URL + "/confirm?Action=ConfirmSubscription&Token=tok-confirm"}
	n := s.sign(m, "")
	return n
}

// Open and Click raise those events on a message (with SES's tracking).
func (s *Simulator) Open(messageID string) error { return s.raise(messageID, "Open", nil) }

// Click raises a click on link.
func (s *Simulator) Click(messageID, link string) error {
	return s.raise(messageID, "Click", map[string]any{"click": map[string]any{"timestamp": now(), "link": link, "ipAddress": "192.0.2.1"}})
}

// Forge signs a notification with another key, as a forger would.
func (s *Simulator) Forge(messageID string) Notification {
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.notification(messageID, "Delivery", nil)
	d := ses.Digest(crypto.SHA256, m.StringToSign())
	sig, _ := rsa.SignPKCS1v15(rand.Reader, other, crypto.SHA256, d)
	m.Signature = base64.StdEncoding.EncodeToString(sig)
	return s.deliver(m, messageID)
}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

func (s *Simulator) id(prefix string) string {
	s.n++
	return fmt.Sprintf("%s-%08d-0000-4000-8000-%012d", prefix, s.n, s.n)
}

func (s *Simulator) message(id string) *Message {
	for _, m := range s.messages {
		if m.ID == id {
			return m
		}
	}
	return nil
}

func (s *Simulator) raise(messageID, kind string, extra map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.message(messageID) == nil {
		return fmt.Errorf("no message %s", messageID)
	}
	s.event(messageID, kind, extra)
	return nil
}

// notification is the SNS message of one SES event on a message.
func (s *Simulator) notification(messageID, kind string, extra map[string]any) ses.SNSMessage {
	m := s.message(messageID)
	tags := map[string][]string{}
	for k, v := range m.Tags {
		tags[k] = []string{v}
	}
	ev := map[string]any{"eventType": kind, "mail": map[string]any{"timestamp": now(), "messageId": messageID, "source": m.From,
		"destination": []string{m.To}, "tags": tags}}
	for k, v := range extra {
		ev[k] = v
	}
	if kind == "Open" {
		ev["open"] = map[string]any{"timestamp": now(), "ipAddress": "192.0.2.1", "userAgent": "sessim"}
	}
	body, _ := json.Marshal(ev)
	return ses.SNSMessage{Type: "Notification", MessageId: s.id("sns"), TopicArn: s.TopicArn, Subject: "Amazon SES Email Event Notification", Message: string(body)}
}

func (s *Simulator) event(messageID, kind string, extra map[string]any) {
	n := s.notification(messageID, kind, extra)
	s.message(messageID).Events = append(s.message(messageID).Events, kind)
	s.sign(n, messageID)
}

// sign signs m with SignatureVersion 2 and keeps its delivery.
func (s *Simulator) sign(m ses.SNSMessage, messageID string) Notification {
	m.Timestamp = now()
	m.SignatureVersion = "2"
	m.SigningCertURL = s.Server.URL + "/SimpleNotificationService-sessim.pem"
	if m.Type == "Notification" {
		m.UnsubscribeURL = s.Server.URL + "/unsubscribe"
	}
	sig, _ := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, ses.Digest(crypto.SHA256, m.StringToSign()))
	m.Signature = base64.StdEncoding.EncodeToString(sig)
	return s.deliver(m, messageID)
}

func (s *Simulator) deliver(m ses.SNSMessage, messageID string) Notification {
	body, _ := json.Marshal(m)
	h := http.Header{}
	h.Set("Content-Type", "text/plain; charset=UTF-8")
	h.Set("X-Amz-Sns-Message-Type", m.Type)
	h.Set("X-Amz-Sns-Message-Id", m.MessageId)
	h.Set("X-Amz-Sns-Topic-Arn", m.TopicArn)
	n := Notification{MessageID: messageID, Header: h, Body: body}
	s.sns = append(s.sns, n)
	return n
}

func fail(w http.ResponseWriter, status int, typ, msg string) {
	w.Header().Set("X-Amzn-Errortype", typ+":http://internal.amazon.com/coral/com.amazonaws.sesv2/")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": msg})
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Simulator) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == "GET" && strings.HasSuffix(r.URL.Path, ".pem"):
		_, _ = w.Write(s.certPEM)
		return
	case r.Method == "GET" && r.URL.Path == "/confirm":
		s.mu.Lock()
		ok := r.URL.Query().Get("Token") == "tok-confirm"
		s.confirmed = s.confirmed || ok
		s.mu.Unlock()
		if !ok {
			http.Error(w, "bad token", 400)
			return
		}
		_, _ = w.Write([]byte("<ConfirmSubscriptionResponse/>"))
		return
	}
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	if err := ses.Verify(r, body, func(k string) (string, bool) { return s.Secret, k == s.KeyID }, s.Region, ses.Service, time.Now()); err != nil {
		fail(w, 403, "SignatureDoesNotMatch", err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case r.Method == "GET" && r.URL.Path == "/v2/email/account":
		reply(w, map[string]any{"SendingEnabled": true, "ProductionAccessEnabled": !s.sandbox, "SendQuota": map[string]any{"Max24HourSend": 50000, "MaxSendRate": 14}})
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/v2/email/identities/"):
		d := strings.ToLower(strings.TrimPrefix(r.URL.Path, "/v2/email/identities/"))
		id, ok := s.identities[d]
		if !ok {
			fail(w, 404, "NotFoundException", "Email identity "+d+" does not exist.")
			return
		}
		reply(w, map[string]any{"IdentityType": "DOMAIN", "VerifiedForSendingStatus": id.Verified, "VerificationStatus": map[bool]string{true: "SUCCESS", false: "PENDING"}[id.Verified],
			"DkimAttributes": map[string]any{"SigningEnabled": true, "Status": id.DKIM, "Tokens": id.Tokens, "SigningAttributesOrigin": "AWS_SES"}})
	case r.Method == "POST" && r.URL.Path == "/v2/email/outbound-emails":
		s.send(w, body)
	case r.Method == "POST" && r.URL.Path == "/v2/email/identities":
		var in struct{ EmailIdentity string }
		_ = json.Unmarshal(body, &in)
		d := strings.ToLower(in.EmailIdentity)
		if _, ok := s.identities[d]; ok {
			fail(w, 400, "AlreadyExistsException", "Email identity "+d+" already exist.")
			return
		}
		s.identities[d] = identity(d, "PENDING")
		reply(w, map[string]any{"IdentityType": "DOMAIN", "VerifiedForSendingStatus": false})
	case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/v2/email/identities/"):
		delete(s.identities, strings.ToLower(strings.TrimPrefix(r.URL.Path, "/v2/email/identities/")))
		reply(w, map[string]any{})
	case strings.HasPrefix(r.URL.Path, "/v2/email/tenants"), strings.HasPrefix(r.URL.Path, "/v2/email/reputation/"):
		s.tenant(w, r, body)
	default:
		fail(w, 404, "NotFoundException", "no route "+r.Method+" "+r.URL.Path)
	}
}

func (s *Simulator) tenantARN(name string) string {
	return "arn:aws:ses:" + s.Region + ":" + Account + ":tenant/" + name + "/tn-" + name
}

// tenant answers the calls about the account's tenants.
func (s *Simulator) tenant(w http.ResponseWriter, r *http.Request, body []byte) {
	var in struct{ TenantName, ResourceArn, SendingStatus string }
	_ = json.Unmarshal(body, &in)
	if name, ok := strings.CutPrefix(r.URL.Path, "/v2/email/reputation/entities/RESOURCE/"); ok && r.Method == "PUT" {
		for n, t := range s.tenants {
			if s.tenantARN(n)+"/customer-managed-status" == name {
				t.Stopped = in.SendingStatus == "DISABLED"
				reply(w, map[string]any{})
				return
			}
		}
		fail(w, 404, "NotFoundException", "no entity "+name)
		return
	}
	t, ok := s.tenants[in.TenantName]
	about := func() map[string]any {
		return map[string]any{"TenantName": in.TenantName, "TenantId": "tn-" + in.TenantName, "TenantArn": s.tenantARN(in.TenantName), "SendingStatus": map[bool]string{true: "DISABLED", false: "ENABLED"}[s.tenants[in.TenantName].Stopped]}
	}
	switch {
	case r.Method != "POST":
		fail(w, 404, "NotFoundException", "no route "+r.Method+" "+r.URL.Path)
	case r.URL.Path == "/v2/email/tenants" && ok:
		fail(w, 400, "AlreadyExistsException", "Tenant "+in.TenantName+" already exists")
	case r.URL.Path == "/v2/email/tenants":
		s.tenants[in.TenantName] = &Tenant{}
		reply(w, about())
	case !ok:
		fail(w, 404, "NotFoundException", "Tenant "+in.TenantName+" does not exist")
	case r.URL.Path == "/v2/email/tenants/get":
		reply(w, map[string]any{"Tenant": about()})
	case r.URL.Path == "/v2/email/tenants/resources" && slices.Contains(t.Resources, in.ResourceArn):
		fail(w, 400, "AlreadyExistsException", "The resource is already associated")
	case r.URL.Path == "/v2/email/tenants/resources":
		t.Resources = append(t.Resources, in.ResourceArn)
		reply(w, map[string]any{})
	case r.URL.Path == "/v2/email/tenants/resources/delete":
		t.Resources = slices.DeleteFunc(t.Resources, func(a string) bool { return a == in.ResourceArn })
		reply(w, map[string]any{})
	default:
		fail(w, 404, "NotFoundException", "no route "+r.Method+" "+r.URL.Path)
	}
}

type outbound struct {
	FromEmailAddress     string
	Destination          struct{ ToAddresses []string }
	ReplyToAddresses     []string
	ConfigurationSetName string
	Content              struct {
		Simple *struct {
			Subject struct{ Data string }
			Body    struct {
				Text *struct{ Data string }
				Html *struct{ Data string }
			}
			Headers []struct{ Name, Value string }
		}
	}
	EmailTags  []struct{ Name, Value string }
	TenantName string
}

func (s *Simulator) send(w http.ResponseWriter, body []byte) {
	var in outbound
	if err := json.Unmarshal(body, &in); err != nil || in.Content.Simple == nil {
		fail(w, 400, "BadRequestException", "the request body is not a SendEmail request")
		return
	}
	if s.allow > 0 {
		s.allow--
	} else if s.throttle > 0 {
		s.throttle--
		fail(w, 429, "TooManyRequestsException", "Maximum sending rate exceeded.")
		return
	}
	from, err := mail.ParseAddress(in.FromEmailAddress)
	if err != nil {
		fail(w, 400, "BadRequestException", "Illegal address")
		return
	}
	domain := strings.ToLower(from.Address[strings.LastIndexByte(from.Address, '@')+1:])
	if id, ok := s.identities[domain]; !ok || !id.Verified {
		fail(w, 400, "MessageRejected", "Email address is not verified. The following identities failed the check in region "+strings.ToUpper(s.Region)+": "+from.Address)
		return
	}
	if len(in.Destination.ToAddresses) != 1 {
		fail(w, 400, "BadRequestException", "sessim takes one recipient per send")
		return
	}
	to, err := mail.ParseAddress(in.Destination.ToAddresses[0])
	if err != nil {
		fail(w, 400, "BadRequestException", "Illegal address")
		return
	}
	if in.TenantName != "" {
		t, ok := s.tenants[in.TenantName]
		arn := "arn:aws:ses:" + s.Region + ":" + Account + ":"
		switch {
		case !ok:
			fail(w, 404, "NotFoundException", "Tenant "+in.TenantName+" does not exist")
			return
		case !slices.Contains(t.Resources, arn+"identity/"+domain) || !slices.Contains(t.Resources, arn+"configuration-set/"+in.ConfigurationSetName):
			fail(w, 403, "AccessDeniedException", "The tenant is not associated with what it sends from")
			return
		case t.Stopped:
			fail(w, 400, "MessageRejected", "Sending disabled for "+s.tenantARN(in.TenantName))
			return
		}
	}
	m := &Message{ID: s.id("0100018c"), Tenant: in.TenantName, From: from.Address, To: strings.ToLower(to.Address), Subject: in.Content.Simple.Subject.Data,
		ReplyTo: in.ReplyToAddresses, ConfigurationSet: in.ConfigurationSetName, Headers: map[string]string{}, Tags: map[string]string{}}
	if b := in.Content.Simple.Body.Text; b != nil {
		m.Text = b.Data
	}
	if b := in.Content.Simple.Body.Html; b != nil {
		m.HTML = b.Data
	}
	for _, h := range in.Content.Simple.Headers {
		m.Headers[h.Name] = h.Value
	}
	for _, t := range in.EmailTags {
		m.Tags[t.Name] = t.Value
	}
	s.messages = append(s.messages, m)
	if m.ConfigurationSet != "" {
		local, host, _ := strings.Cut(m.To, "@")
		local, _, _ = strings.Cut(local, "+")
		switch {
		case host == "simulator.amazonses.com" && local == "bounce":
			s.event(m.ID, "Bounce", map[string]any{"bounce": map[string]any{"bounceType": "Permanent", "bounceSubType": "General", "timestamp": now(),
				"bouncedRecipients": []map[string]string{{"emailAddress": m.To, "action": "failed", "status": "5.1.1", "diagnosticCode": "smtp; 550 5.1.1 user unknown"}}}})
		case host == "simulator.amazonses.com" && local == "complaint":
			s.event(m.ID, "Delivery", map[string]any{"delivery": map[string]any{"timestamp": now(), "recipients": []string{m.To}, "smtpResponse": "250 2.6.0 Message received"}})
			s.event(m.ID, "Complaint", map[string]any{"complaint": map[string]any{"timestamp": now(), "complaintFeedbackType": "abuse",
				"complainedRecipients": []map[string]string{{"emailAddress": m.To}}}})
		default:
			s.event(m.ID, "Delivery", map[string]any{"delivery": map[string]any{"timestamp": now(), "recipients": []string{m.To}, "smtpResponse": "250 2.6.0 Message received"}})
		}
	}
	reply(w, map[string]string{"MessageId": m.ID})
}
