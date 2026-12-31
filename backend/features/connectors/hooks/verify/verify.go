// Package verify checks the signatures of callbacks services push to a
// hook (forge 26b-1), one function per scheme a type's Receives names:
// stripe, github, standard-webhooks, hmac-sha256, google-channel,
// graph-client-state and slack. sns (Amazon SNS, forge 62c-1b) is
// connectors.Receivers' too, but signed with a certificate SNS serves,
// so mail.ses verifies it itself; postmark (a secret header the type
// registered, Postmark signing nothing) and sendgrid (ECDSA with the
// public key SendGrid gives a webhook) are verified by mail.postmark and
// mail.sendgrid (forge 62c-2); twilio, whose signature covers the hook's
// whole address, by voice.twilio (forge 63c-4). A type's Receive
// calls Verify with its connection's signing secret before it reads the
// body. Sign makes a signed request for tests, as each service would.
package verify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Tolerance is how far a signed timestamp may be from now (Stripe's and
// Standard Webhooks' five minutes), against replays.
const Tolerance = 5 * time.Minute

// The schemes, as connectors.Receivers names them.
const (
	Stripe           = "stripe"
	GitHub           = "github"
	StandardWebhooks = "standard-webhooks"
	HMACSHA256       = "hmac-sha256"
	// GoogleChannel is a Google push channel's token (forge 28j): the
	// secret given when the channel was opened, sent back in
	// X-Goog-Channel-Token with every ping, which carries no body to sign.
	GoogleChannel = "google-channel"
	// GraphClientState is a Microsoft Graph change notification's
	// clientState (forge 28k): the secret given when the subscription was
	// made, sent back inside every notification of the body's value list,
	// which is not signed.
	GraphClientState = "graph-client-state"
	// Slack is Slack's request signing (forge 26g): v0= and the hex
	// HMAC-SHA256 of "v0:<timestamp>:<body>" under the app's signing
	// secret, with the timestamp in X-Slack-Request-Timestamp.
	Slack = "slack"
	// SNS is an Amazon SNS message signature (forge 62c-1b): RSA over
	// the message's fields with a certificate SNS serves, which Verify
	// does not fetch; mail.ses verifies it itself.
	SNS = "sns"
	// Postmark is the secret header mail.postmark puts on the webhooks it
	// registers (forge 62c-2); mail.postmark checks it itself.
	Postmark = "postmark"
	// SendGrid is SendGrid's signed event webhook (forge 62c-2): ECDSA
	// P-256 over the timestamp and body with the webhook's public key;
	// mail.sendgrid verifies it itself.
	SendGrid = "sendgrid"
	// Twilio is Twilio's X-Twilio-Signature (forge 63c-4): HMAC-SHA1 over
	// the hook's whole address and the form's fields; voice.twilio verifies
	// it itself.
	Twilio = "twilio"
)

// The headers each scheme reads.
const (
	StripeHeader    = "Stripe-Signature"
	GitHubHeader    = "X-Hub-Signature-256"
	WebhookID       = "Webhook-Id"
	WebhookTime     = "Webhook-Timestamp"
	WebhookSig      = "Webhook-Signature"
	SignatureHeader = "X-Signature-256"
	TimestampHeader = "X-Signature-Timestamp"
	ChannelToken    = "X-Goog-Channel-Token"
	SlackSignature  = "X-Slack-Signature"
	SlackTimestamp  = "X-Slack-Request-Timestamp"
)

// ErrSignature is a signature that does not match, or is missing.
var ErrSignature = errors.New("the signature does not match")

// ErrExpired is a signed timestamp outside the tolerance.
var ErrExpired = errors.New("the signature's time is too far from now")

// Verify checks a callback's headers and body against the secret, at now.
func Verify(scheme, secret string, h http.Header, body []byte, now time.Time) error {
	if secret == "" {
		return fmt.Errorf("no signing secret is set: %w", ErrSignature)
	}
	switch scheme {
	case Stripe:
		return stripe(secret, h, body, now)
	case GitHub:
		return github(secret, h, body)
	case StandardWebhooks:
		return standard(secret, h, body, now)
	case HMACSHA256:
		return generic(secret, h, body, now)
	case Slack:
		ts := h.Get(SlackTimestamp)
		if err := fresh(ts, now); err != nil {
			return err
		}
		sig, ok := strings.CutPrefix(h.Get(SlackSignature), "v0=")
		if !ok || !equalHex(mac([]byte(secret), "v0:"+ts+":"+string(body)), sig) {
			return ErrSignature
		}
		return nil
	case GoogleChannel:
		if !hmac.Equal([]byte(h.Get(ChannelToken)), []byte(secret)) {
			return ErrSignature
		}
		return nil
	case GraphClientState:
		var b struct {
			Value []struct {
				ClientState string `json:"clientState"`
			} `json:"value"`
		}
		if err := json.Unmarshal(body, &b); err != nil || len(b.Value) == 0 {
			return fmt.Errorf("the body holds no notifications: %w", ErrSignature)
		}
		for _, n := range b.Value {
			if !hmac.Equal([]byte(n.ClientState), []byte(secret)) {
				return ErrSignature
			}
		}
		return nil
	}
	return fmt.Errorf("%q is not a callback scheme", scheme)
}

// Sign gives the headers a service would send with body at now.
func Sign(scheme, secret string, body []byte, now time.Time) http.Header {
	h := http.Header{}
	ts := strconv.FormatInt(now.Unix(), 10)
	switch scheme {
	case Stripe:
		h.Set(StripeHeader, "t="+ts+",v1="+hexMAC([]byte(secret), ts+"."+string(body)))
	case GitHub:
		h.Set(GitHubHeader, "sha256="+hexMAC([]byte(secret), string(body)))
	case StandardWebhooks:
		id := "msg_" + hexMAC([]byte(secret), string(body))[:16]
		h.Set(WebhookID, id)
		h.Set(WebhookTime, ts)
		h.Set(WebhookSig, "v1,"+base64.StdEncoding.EncodeToString(mac(standardKey(secret), id+"."+ts+"."+string(body))))
	case HMACSHA256:
		h.Set(TimestampHeader, ts)
		h.Set(SignatureHeader, "sha256="+hexMAC([]byte(secret), ts+"."+string(body)))
	case Slack:
		h.Set(SlackTimestamp, ts)
		h.Set(SlackSignature, "v0="+hexMAC([]byte(secret), "v0:"+ts+":"+string(body)))
	case GoogleChannel:
		h.Set(ChannelToken, secret)
	case GraphClientState:
		// The secret is in the body (GraphBody), not a header.
	}
	return h
}

// GraphBody is a Graph notification body carrying clientState around
// the given notification fields, for tests.
func GraphBody(secret string, fields map[string]any) []byte {
	n := map[string]any{"clientState": secret}
	for k, v := range fields {
		n[k] = v
	}
	raw, _ := json.Marshal(map[string]any{"value": []any{n}})
	return raw
}

func mac(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

func hexMAC(key []byte, msg string) string { return hex.EncodeToString(mac(key, msg)) }

func equalHex(want []byte, got string) bool {
	b, err := hex.DecodeString(got)
	return err == nil && hmac.Equal(want, b)
}

func fresh(ts string, now time.Time) error {
	n, err := strconv.ParseInt(strings.TrimSpace(ts), 10, 64)
	if err != nil {
		return fmt.Errorf("the timestamp is not readable: %w", ErrSignature)
	}
	if d := now.Sub(time.Unix(n, 0)); d > Tolerance || d < -Tolerance {
		return ErrExpired
	}
	return nil
}

// stripe: Stripe-Signature t=<unix>,v1=<hex HMAC of "t.body">, maybe
// several v1 while a secret rolls.
func stripe(secret string, h http.Header, body []byte, now time.Time) error {
	var ts string
	var sigs []string
	for _, part := range strings.Split(h.Get(StripeHeader), ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sigs = append(sigs, v)
		}
	}
	if ts == "" || len(sigs) == 0 {
		return ErrSignature
	}
	want := mac([]byte(secret), ts+"."+string(body))
	for _, s := range sigs {
		if equalHex(want, s) {
			return fresh(ts, now)
		}
	}
	return ErrSignature
}

// github: X-Hub-Signature-256 sha256=<hex HMAC of the body>. GitHub signs
// no time; its delivery id makes a repeat one event.
func github(secret string, h http.Header, body []byte) error {
	sig, ok := strings.CutPrefix(h.Get(GitHubHeader), "sha256=")
	if !ok || !equalHex(mac([]byte(secret), string(body)), sig) {
		return ErrSignature
	}
	return nil
}

// standardKey is a Standard Webhooks secret's key: whsec_<base64>, else
// the secret's bytes.
func standardKey(secret string) []byte {
	if b64, ok := strings.CutPrefix(secret, "whsec_"); ok {
		if key, err := base64.StdEncoding.DecodeString(b64); err == nil {
			return key
		}
	}
	return []byte(secret)
}

// standard: Webhook-Id, Webhook-Timestamp and Webhook-Signature
// "v1,<base64 HMAC of id.timestamp.body>", space separated when several.
func standard(secret string, h http.Header, body []byte, now time.Time) error {
	id, ts := h.Get(WebhookID), h.Get(WebhookTime)
	if id == "" || ts == "" {
		return ErrSignature
	}
	want := mac(standardKey(secret), id+"."+ts+"."+string(body))
	for _, s := range strings.Fields(h.Get(WebhookSig)) {
		v, sig, ok := strings.Cut(s, ",")
		if !ok || v != "v1" {
			continue
		}
		got, err := base64.StdEncoding.DecodeString(sig)
		if err == nil && hmac.Equal(want, got) {
			return fresh(ts, now)
		}
	}
	return ErrSignature
}

// generic: X-Signature-256 sha256=<hex HMAC>, of "timestamp.body" when
// X-Signature-Timestamp is sent (then checked against the tolerance), else
// of the body.
func generic(secret string, h http.Header, body []byte, now time.Time) error {
	sig, ok := strings.CutPrefix(h.Get(SignatureHeader), "sha256=")
	if !ok {
		return ErrSignature
	}
	ts := h.Get(TimestampHeader)
	msg := string(body)
	if ts != "" {
		msg = ts + "." + msg
	}
	if !equalHex(mac([]byte(secret), msg), sig) {
		return ErrSignature
	}
	if ts != "" {
		return fresh(ts, now)
	}
	return nil
}
