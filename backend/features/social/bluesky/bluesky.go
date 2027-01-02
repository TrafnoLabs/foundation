// Package bluesky is the social.bluesky connector type (forge 62h-2b):
// social.publishing@1 on a Bluesky account (or any AT Protocol server),
// signed in with an app password.
//
//   - Sign-in: com.atproto.server.createSession with the handle and the
//     app password; an expired access token is refreshed once with
//     refreshSession, else the session is made again.
//   - post.create: the record key is a TID made from our key (a hash of it
//     for the clock id and a time in the decade from 2023), so a retry
//     finds the post already there with getRecord and publishes nothing.
//     Images go up first with uploadBlob and ride in an
//     app.bsky.embed.images embed with their descriptions; links and
//     hashtags get facets (byte offsets) so they are clickable. The
//     post's id is its at:// URI and its address the bsky.app page.
//   - post.delete: getRecord says whether it is there, then deleteRecord.
//   - post.metrics: app.bsky.feed.getPosts, 25 URIs a call: likes,
//     reposts, replies and quotes; Bluesky gives no impressions or clicks,
//     and a post it does not return is missing.
//   - Limits: 300 characters, 4 images of at most 1,000,000 bytes.
package bluesky

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/social"
	"github.com/SgtFlame/foundation/backend/features/web"
)

// TypeID is the connector type.
const TypeID = "social.bluesky"

// Service is Bluesky's own server.
const Service = "https://bsky.social"

// Limits.
const (
	MaxLength     = 300
	MaxImages     = 4
	MaxImageBytes = 1_000_000
	getPostsBatch = 25
	collection    = "app.bsky.feed.post"
)

// SettingsSchema is social.bluesky's settings.
const SettingsSchema = `{"type":"object","properties":{
  "handle":{"type":"string","title":"Handle","description":"The account's handle, e.g. axiom.bsky.social, or its email"},
  "appPassword":{"type":"secret","title":"App password","description":"An app password made in Bluesky's Settings › Privacy and security › App passwords; never the account's own password"},
  "service":{"type":"string","title":"Server","description":"The account's AT Protocol server; https://bsky.social when left empty"}},
  "required":["handle","appPassword"]}`

// Type is social.bluesky.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{social.ContractRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(SettingsSchema),
		Meta: connectors.Meta{Title: "Bluesky", Description: "A Bluesky account, signed in with an app password: implements social.publishing@1, publishing posts of up to 300 characters with up to four images and their descriptions (links and hashtags clickable), once however often a publish is retried, deleting them, and reading back their likes, reposts, replies and quotes.", Tags: []string{"social", "publishing", "bluesky", "atproto"}},
	}
}

// Settings are what a connection resolves to.
type Settings struct {
	Handle      string `json:"handle"`
	AppPassword string `json:"appPassword"`
	Service     string `json:"service"`
}

// Options are for tests: HTTP the client, Service the server's address
// (the settings', else Service), Now the clock, App the address post
// pages are on (https://bsky.app when empty).
type Options struct {
	HTTP    *http.Client
	Service string
	Now     func() time.Time
	App     string
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now().UTC()
	}
	return time.Now().UTC()
}

// Impl is the adapter implementation.
func Impl(o Options) adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		return Open(conn, o)
	}}
}

// Open opens a connection's session; it signs in on its first call.
func Open(conn adapter.Connection, o Options) (*Session, error) {
	var st Settings
	if len(conn.Settings) > 0 {
		if err := json.Unmarshal(conn.Settings, &st); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the connection's settings are not valid: %v", err)
		}
	}
	if st.Handle == "" || st.AppPassword == "" {
		return nil, connectors.Errorf(connectors.CodeAuth, "the connection needs the handle and an app password")
	}
	svc := st.Service
	if o.Service != "" {
		svc = o.Service
	}
	if svc == "" {
		svc = Service
	}
	svc = strings.TrimRight(svc, "/")
	hc := &http.Client{Timeout: 30 * time.Second}
	if svc != Service {
		hc = web.ConnectionClient(30 * time.Second)
	}
	if o.HTTP != nil {
		hc = o.HTTP
	}
	app := o.App
	if app == "" {
		app = "https://bsky.app"
	}
	return &Session{o: o, st: st, svc: svc, app: app, hc: hc}, nil
}

// Session is one connection's account.
type Session struct {
	o   Options
	st  Settings
	svc string
	app string
	hc  *http.Client

	mu      sync.Mutex
	access  string
	refresh string
	did     string
	handle  string
}

func (x *Session) Close() error { return nil }

type xrpcErr struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

// do sends one XRPC request; body is JSON unless contentType is given.
func (x *Session) do(method, nsid string, q url.Values, body any, contentType, token string) (int, []byte, http.Header, error) {
	u := x.svc + "/xrpc/" + nsid
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		if b, ok := body.([]byte); ok {
			rd = bytes.NewReader(b)
		} else {
			raw, _ := json.Marshal(body)
			rd = bytes.NewReader(raw)
			contentType = "application/json"
		}
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		return 0, nil, nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := x.hc.Do(req)
	if ce := web.RefusedError("the Bluesky server", err); ce != nil {
		return 0, nil, nil, ce
	}
	if err != nil {
		return 0, nil, nil, connectors.Errorf(connectors.CodeUnavailable, "Bluesky cannot be reached: %v", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	return res.StatusCode, raw, res.Header, nil
}

func failure(status int, raw []byte, h http.Header) *connectors.Error {
	var e xrpcErr
	_ = json.Unmarshal(raw, &e)
	msg := strings.TrimSpace(e.Error + " " + e.Message)
	if msg == "" {
		msg = http.StatusText(status)
	}
	if status == http.StatusBadRequest && (e.Error == "ExpiredToken" || e.Error == "InvalidToken") {
		status = http.StatusUnauthorized
	}
	if status == http.StatusBadRequest && e.Error == "AuthFactorTokenRequired" {
		status = http.StatusUnauthorized
	}
	return social.StatusError(status, h.Get("Retry-After"), msg)
}

func (x *Session) signIn() error {
	status, raw, h, err := x.do(http.MethodPost, "com.atproto.server.createSession", nil, map[string]string{"identifier": x.st.Handle, "password": x.st.AppPassword}, "", "")
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		if status == http.StatusBadRequest || status == http.StatusUnauthorized {
			status = http.StatusUnauthorized
		}
		return failure(status, raw, h)
	}
	var s struct{ AccessJwt, RefreshJwt, Handle, Did string }
	if err := json.Unmarshal(raw, &s); err != nil || s.AccessJwt == "" {
		return connectors.Errorf(connectors.CodeUnavailable, "Bluesky's sign-in answer cannot be read")
	}
	x.access, x.refresh, x.handle, x.did = s.AccessJwt, s.RefreshJwt, s.Handle, s.Did
	return nil
}

func (x *Session) refreshSession() error {
	status, raw, _, err := x.do(http.MethodPost, "com.atproto.server.refreshSession", nil, nil, "", x.refresh)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return x.signIn()
	}
	var s struct{ AccessJwt, RefreshJwt, Handle, Did string }
	if err := json.Unmarshal(raw, &s); err != nil || s.AccessJwt == "" {
		return x.signIn()
	}
	x.access, x.refresh = s.AccessJwt, s.RefreshJwt
	if s.Handle != "" {
		x.handle = s.Handle
	}
	return nil
}

// call sends an authenticated request, signing in first and once more
// when the token has expired.
func (x *Session) call(method, nsid string, q url.Values, body any, contentType string) (int, []byte, http.Header, error) {
	if x.access == "" {
		if err := x.signIn(); err != nil {
			return 0, nil, nil, err
		}
	}
	status, raw, h, err := x.do(method, nsid, q, body, contentType, x.access)
	if err != nil {
		return 0, nil, nil, err
	}
	if fe := failure(status, raw, h); status != http.StatusOK && fe.Code == connectors.CodeAuth {
		if err := x.refreshSession(); err != nil {
			return 0, nil, nil, err
		}
		return x.do(method, nsid, q, body, contentType, x.access)
	}
	return status, raw, h, nil
}

// TID is the record key Bluesky gets for our key: a valid TID (13
// characters of base32-sortable) whose time is in the decade from
// November 2023 and whose clock id come from a hash of the key, so the
// same key always names the same record.
func TID(key string) string {
	sum := sha256.Sum256([]byte(key))
	h := binary.BigEndian.Uint64(sum[:8])
	const start, span = uint64(1_700_000_000_000_000), uint64(315_000_000_000_000)
	micros := start + h%span
	clock := uint64(sum[8])<<2 | uint64(sum[9]>>6)
	v := micros<<10 | clock
	const alphabet = "234567abcdefghijklmnopqrstuvwxyz"
	out := make([]byte, 13)
	for i := 12; i >= 0; i-- {
		out[i] = alphabet[v&31]
		v >>= 5
	}
	return string(out)
}

var (
	linkRe = regexp.MustCompile(`https?://[^\s<>"]+[^\s<>".,;:!?)\]]`)
	tagRe  = regexp.MustCompile(`(^|\s)(#[\pL\pN_]*\pL[\pL\pN_]*)`)
)

// Facets are the link and hashtag facets of a text, by UTF-8 byte offsets.
func Facets(text string) []map[string]any {
	var out []map[string]any
	for _, m := range linkRe.FindAllStringIndex(text, -1) {
		out = append(out, map[string]any{"index": map[string]int{"byteStart": m[0], "byteEnd": m[1]},
			"features": []any{map[string]string{"$type": "app.bsky.richtext.facet#link", "uri": text[m[0]:m[1]]}}})
	}
	for _, m := range tagRe.FindAllStringSubmatchIndex(text, -1) {
		s, e := m[4], m[5]
		out = append(out, map[string]any{"index": map[string]int{"byteStart": s, "byteEnd": e},
			"features": []any{map[string]string{"$type": "app.bsky.richtext.facet#tag", "tag": text[s+1 : e]}}})
	}
	return out
}

func (x *Session) postURL(rkey string) string {
	return x.app + "/profile/" + x.handle + "/post/" + rkey
}

// rkeyOf is the record key of a post's at:// URI.
func rkeyOf(uri string) string {
	if i := strings.LastIndex(uri, "/"); i >= 0 {
		return uri[i+1:]
	}
	return uri
}

type record struct {
	URI   string          `json:"uri"`
	Value json.RawMessage `json:"value"`
}

// get reads one of the account's posts; ok false when there is none.
func (x *Session) get(rkey string) (record, bool, error) {
	status, raw, h, err := x.call(http.MethodGet, "com.atproto.repo.getRecord", url.Values{"repo": {x.did}, "collection": {collection}, "rkey": {rkey}}, nil, "")
	if err != nil {
		return record{}, false, err
	}
	if status == http.StatusOK {
		var r record
		_ = json.Unmarshal(raw, &r)
		return r, true, nil
	}
	var e xrpcErr
	_ = json.Unmarshal(raw, &e)
	if status == http.StatusNotFound || e.Error == "RecordNotFound" {
		return record{}, false, nil
	}
	return record{}, false, failure(status, raw, h)
}

type postRecord struct {
	Text      string `json:"text"`
	CreatedAt string `json:"createdAt"`
	Embed     *struct {
		Images []struct {
			Alt   string `json:"alt"`
			Image struct {
				Ref struct {
					Link string `json:"$link"`
				} `json:"ref"`
			} `json:"image"`
		} `json:"images"`
	} `json:"embed"`
}

func (x *Session) post(key, uri string, value json.RawMessage) social.Post {
	var p postRecord
	_ = json.Unmarshal(value, &p)
	out := social.Post{ID: uri, URL: x.postURL(rkeyOf(uri)), Key: key, Text: p.Text, Posted: p.CreatedAt}
	if p.Embed != nil {
		for _, im := range p.Embed.Images {
			out.Images = append(out.Images, social.PostedImage{URL: "https://cdn.bsky.app/img/feed_fullsize/plain/" + x.did + "/" + im.Image.Ref.Link, Alt: im.Alt})
		}
	}
	return out
}

func (x *Session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	var in struct {
		Key    string         `json:"key"`
		Text   string         `json:"text"`
		Images []social.Image `json:"images"`
		ID     string         `json:"id"`
		IDs    []string       `json:"ids"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
	}
	if x.access == "" {
		if err := x.signIn(); err != nil {
			return nil, err
		}
	}
	switch op {
	case "check":
		return json.RawMessage(`{"ok":true}`), nil
	case "account.check":
		status, raw, h, err := x.call(http.MethodGet, "app.bsky.actor.getProfile", url.Values{"actor": {x.did}}, nil, "")
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, failure(status, raw, h)
		}
		var p struct{ Handle, DisplayName string }
		_ = json.Unmarshal(raw, &p)
		if p.Handle != "" {
			x.handle = p.Handle
		}
		return json.Marshal(social.Account{Network: "bluesky", Handle: x.handle, Name: p.DisplayName, URL: x.app + "/profile/" + x.handle, MaxLength: MaxLength, MaxImages: MaxImages})
	case "account.insights":
		days, err := social.InsightRange(args)
		if err != nil {
			return nil, err
		}
		status, raw, h, err := x.call(http.MethodGet, "app.bsky.actor.getProfile", url.Values{"actor": {x.did}}, nil, "")
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, failure(status, raw, h)
		}
		var p struct{ FollowersCount int }
		_ = json.Unmarshal(raw, &p)
		return json.Marshal(social.FollowersToday(days, x.o.now(), p.FollowersCount))
	case "post.create":
		return x.create(in.Key, in.Text, in.Images)
	case "post.delete":
		if in.ID == "" {
			return nil, connectors.Errorf(connectors.CodeInvalid, "post.delete needs an id")
		}
		if strings.HasPrefix(in.ID, "at://") && !strings.HasPrefix(in.ID, "at://"+x.did+"/") {
			return nil, connectors.Errorf(connectors.CodeInvalid, "post %s is not this account's", in.ID)
		}
		rkey := rkeyOf(in.ID)
		_, ok, err := x.get(rkey)
		if err != nil {
			return nil, err
		}
		if !ok {
			return json.RawMessage(`{"deleted":false}`), nil
		}
		status, raw, h, err := x.call(http.MethodPost, "com.atproto.repo.deleteRecord", nil, map[string]string{"repo": x.did, "collection": collection, "rkey": rkey}, "")
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, failure(status, raw, h)
		}
		return json.RawMessage(`{"deleted":true}`), nil
	case "post.metrics":
		return x.metrics(in.IDs)
	}
	return nil, connectors.Errorf(connectors.CodeNotSupported, "Bluesky has no operation %s here", op)
}

func (x *Session) create(key, text string, images []social.Image) (json.RawMessage, error) {
	if key == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "a post needs a key")
	}
	rkey := TID(key)
	if r, ok, err := x.get(rkey); err != nil {
		return nil, err
	} else if ok {
		return json.Marshal(x.post(key, r.URI, r.Value))
	}
	if strings.TrimSpace(text) == "" && len(images) == 0 {
		return nil, connectors.Errorf(connectors.CodeInvalid, "a post needs text or an image")
	}
	if l := social.Length(text); l > MaxLength {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the text is %d characters; Bluesky takes at most %d", l, MaxLength)
	}
	data, err := social.CheckImages(images, MaxImages, MaxImageBytes, base64.StdEncoding.DecodeString)
	if err != nil {
		return nil, err
	}
	rec := map[string]any{"$type": collection, "text": text, "createdAt": x.o.now().Format("2006-01-02T15:04:05.000Z")}
	if f := Facets(text); len(f) > 0 {
		rec["facets"] = f
	}
	if len(images) > 0 {
		var ims []any
		for i, b := range data {
			status, raw, h, err := x.call(http.MethodPost, "com.atproto.repo.uploadBlob", nil, b, images[i].ContentType)
			if err != nil {
				return nil, err
			}
			if status != http.StatusOK {
				return nil, failure(status, raw, h)
			}
			var up struct {
				Blob json.RawMessage `json:"blob"`
			}
			_ = json.Unmarshal(raw, &up)
			ims = append(ims, map[string]any{"alt": images[i].Alt, "image": up.Blob})
		}
		rec["embed"] = map[string]any{"$type": "app.bsky.embed.images", "images": ims}
	}
	status, raw, h, err := x.call(http.MethodPost, "com.atproto.repo.createRecord", nil, map[string]any{"repo": x.did, "collection": collection, "rkey": rkey, "record": rec}, "")
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		// Made meanwhile by another try: give that one.
		if r, ok, gerr := x.get(rkey); gerr == nil && ok {
			return json.Marshal(x.post(key, r.URI, r.Value))
		}
		return nil, failure(status, raw, h)
	}
	var made struct{ URI string }
	_ = json.Unmarshal(raw, &made)
	recRaw, _ := json.Marshal(rec)
	return json.Marshal(x.post(key, made.URI, recRaw))
}

func (x *Session) metrics(ids []string) (json.RawMessage, error) {
	if len(ids) == 0 || len(ids) > social.MaxMetricsIDs {
		return nil, connectors.Errorf(connectors.CodeInvalid, "post.metrics takes 1 to %d ids, not %d", social.MaxMetricsIDs, len(ids))
	}
	out := struct {
		Metrics []social.Metrics `json:"metrics"`
		Missing []string         `json:"missing,omitempty"`
	}{Metrics: []social.Metrics{}}
	found := map[string]social.Metrics{}
	at := x.o.now().Format(time.RFC3339)
	for i := 0; i < len(ids); i += getPostsBatch {
		batch := ids[i:min(i+getPostsBatch, len(ids))]
		status, raw, h, err := x.call(http.MethodGet, "app.bsky.feed.getPosts", url.Values{"uris": batch}, nil, "")
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, failure(status, raw, h)
		}
		var res struct {
			Posts []struct {
				URI                                            string
				LikeCount, RepostCount, ReplyCount, QuoteCount int
			}
		}
		_ = json.Unmarshal(raw, &res)
		for _, p := range res.Posts {
			p := p
			found[p.URI] = social.Metrics{ID: p.URI, Likes: &p.LikeCount, Reposts: &p.RepostCount, Replies: &p.ReplyCount, Quotes: &p.QuoteCount, At: at}
		}
	}
	for _, id := range ids {
		if m, ok := found[id]; ok {
			out.Metrics = append(out.Metrics, m)
		} else {
			out.Missing = append(out.Missing, id)
		}
	}
	return json.Marshal(out)
}
