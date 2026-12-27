package ses

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Service is SES's signing name.
const Service = "ses"

// Sign signs a request with AWS Signature Version 4 (the header form) for
// the access key, secret, region and service: it sets X-Amz-Date,
// X-Amz-Content-Sha256 and Authorization. The body is the request's whole
// body.
func Sign(r *http.Request, body []byte, key, secret, region, service string, now time.Time) {
	now = now.UTC()
	amz := now.Format("20060102T150405Z")
	day := now.Format("20060102")
	sum := sha256.Sum256(body)
	payload := hex.EncodeToString(sum[:])
	r.Header.Set("X-Amz-Date", amz)
	r.Header.Set("X-Amz-Content-Sha256", payload)
	if r.Host == "" {
		r.Host = r.URL.Host
	}
	signed, canonical := canonicalRequest(r, payload)
	scope := day + "/" + region + "/" + service + "/aws4_request"
	h := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + amz + "\n" + scope + "\n" + hex.EncodeToString(h[:])
	k := hmacOf([]byte("AWS4"+secret), day)
	k = hmacOf(k, region)
	k = hmacOf(k, service)
	k = hmacOf(k, "aws4_request")
	sig := hex.EncodeToString(hmacOf(k, toSign))
	r.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", key, scope, signed, sig))
}

// Verify checks a request's Signature Version 4 against the secret for its
// access key, as a service would (the simulator's check): the key, scope
// and signature, and a date within 15 minutes of now.
func Verify(r *http.Request, body []byte, secretOf func(key string) (string, bool), region, service string, now time.Time) error {
	auth := r.Header.Get("Authorization")
	var key, scope, signed string
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 ") {
		return fmt.Errorf("no signature")
	}
	for _, part := range strings.Split(strings.TrimPrefix(auth, "AWS4-HMAC-SHA256 "), ", ") {
		k, v, _ := strings.Cut(part, "=")
		switch k {
		case "Credential":
			key, scope, _ = strings.Cut(v, "/")
		case "SignedHeaders":
			signed = v
		}
	}
	secret, ok := secretOf(key)
	if !ok {
		return fmt.Errorf("the access key %q is not known", key)
	}
	at, err := time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date"))
	if err != nil || now.Sub(at) > 15*time.Minute || at.Sub(now) > 15*time.Minute {
		return fmt.Errorf("the request's date is missing or too far from now")
	}
	if scope != at.Format("20060102")+"/"+region+"/"+service+"/aws4_request" {
		return fmt.Errorf("the credential scope %q is wrong", scope)
	}
	sum := sha256.Sum256(body)
	if r.Header.Get("X-Amz-Content-Sha256") != hex.EncodeToString(sum[:]) || signed == "" {
		return fmt.Errorf("the payload hash does not match")
	}
	c := r.Clone(r.Context())
	c.Header = r.Header.Clone()
	Sign(c, body, key, secret, region, service, at)
	if !hmac.Equal([]byte(c.Header.Get("Authorization")), []byte(auth)) {
		return fmt.Errorf("the signature does not match")
	}
	return nil
}

func hmacOf(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

// canonicalRequest gives the signed header names and the canonical request.
func canonicalRequest(r *http.Request, payload string) (string, string) {
	names := []string{"host"}
	for k := range r.Header {
		lk := strings.ToLower(k)
		if lk == "authorization" || lk == "user-agent" || lk == "accept-encoding" || lk == "content-length" {
			continue
		}
		names = append(names, lk)
	}
	sort.Strings(names)
	var hs strings.Builder
	for _, n := range names {
		v := r.Host
		if n != "host" {
			v = strings.Join(r.Header.Values(n), ",")
		}
		hs.WriteString(n + ":" + strings.TrimSpace(v) + "\n")
	}
	path := r.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	segs := strings.Split(path, "/")
	for i, s := range segs {
		segs[i] = escape(s) // encoded already: SigV4 encodes a path twice, but for S3
	}
	path = strings.Join(segs, "/")
	q := r.URL.Query()
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var qs []string
	for _, k := range keys {
		vs := q[k]
		sort.Strings(vs)
		for _, v := range vs {
			qs = append(qs, escape(k)+"="+escape(v))
		}
	}
	signed := strings.Join(names, ";")
	return signed, strings.Join([]string{r.Method, path, strings.Join(qs, "&"), hs.String(), signed, payload}, "\n")
}

// escape is SigV4's URI encoding: everything but unreserved characters.
func escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
