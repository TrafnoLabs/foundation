// Package mastodon is the social.mastodon connector type (forge 62h-2b):
// social.publishing@1 on a Mastodon account on any instance, with an
// access token made in the instance's Development settings (OAuth per
// instance may follow; 62h-2 question 2).
//
//   - account.check: verify_credentials for the account, /api/v2/instance
//     for the instance's limits (characters, images, image size).
//   - post.create: images go up first with /api/v2/media (their
//     descriptions as alt text), then /api/v1/statuses with our key as the
//     Idempotency-Key header, which Mastodon keeps for an hour, so a retry
//     within it gives the status the first made. Public visibility. A
//     link counts as 23 characters, as Mastodon counts it.
//   - post.delete: DELETE the status; a 404 is deleted false.
//   - post.metrics: each status by id: favourites, boosts and replies;
//     Mastodon gives no impressions or clicks; a 404 is missing.
package mastodon

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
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
const TypeID = "social.mastodon"

// Defaults when an instance does not say.
const (
	DefaultMaxLength = 500
	DefaultMaxImages = 4
	DefaultImageSize = 16 << 20
	linkLength       = 23
)

// SettingsSchema is social.mastodon's settings.
const SettingsSchema = `{"type":"object","properties":{
  "instance":{"type":"string","title":"Instance","description":"The instance's address, e.g. https://mastodon.social"},
  "accessToken":{"type":"secret","title":"Access token","description":"An access token from the instance's Preferences › Development › New application, with the read and write scopes"}},
  "required":["instance","accessToken"]}`

// Type is social.mastodon.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{social.ContractRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(SettingsSchema),
		Meta: connectors.Meta{Title: "Mastodon", Description: "A Mastodon account on any instance, with an access token from the instance's Development settings: implements social.publishing@1, publishing public posts within the instance's length with its number of images and their descriptions, once however often a publish is retried within the hour, deleting them, and reading back their favourites, boosts and replies.", Tags: []string{"social", "publishing", "mastodon", "fediverse"}},
	}
}

// Settings are what a connection resolves to.
type Settings struct {
	Instance    string `json:"instance"`
	AccessToken string `json:"accessToken"`
}

// Options are for tests: HTTP the client, Now the clock, Poll how long
// to wait between asks for an image still processing (500 ms when zero).
type Options struct {
	HTTP *http.Client
	Now  func() time.Time
	Poll time.Duration
}

func (o Options) poll() time.Duration {
	if o.Poll > 0 {
		return o.Poll
	}
	return 500 * time.Millisecond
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

// Open opens a connection's session.
func Open(conn adapter.Connection, o Options) (*Session, error) {
	var st Settings
	if len(conn.Settings) > 0 {
		if err := json.Unmarshal(conn.Settings, &st); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the connection's settings are not valid: %v", err)
		}
	}
	if st.Instance == "" || st.AccessToken == "" {
		return nil, connectors.Errorf(connectors.CodeAuth, "the connection needs the instance and an access token")
	}
	inst := strings.TrimRight(st.Instance, "/")
	if !strings.Contains(inst, "://") {
		inst = "https://" + inst
	}
	u, err := url.Parse(inst)
	if err != nil || u.Host == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the instance %q is not an address", st.Instance)
	}
	hc := web.ConnectionClient(60 * time.Second)
	if o.HTTP != nil {
		hc = o.HTTP
	}
	return &Session{o: o, base: inst, host: u.Host, token: st.AccessToken, hc: hc}, nil
}

// Session is one connection's account.
type Session struct {
	o     Options
	base  string
	host  string
	token string
	hc    *http.Client

	mu     sync.Mutex
	limits *limits
	acct   string
}

type limits struct{ maxLength, maxImages, imageSize int }

func (x *Session) Close() error { return nil }

func (x *Session) do(method, path string, body io.Reader, contentType string, header map[string]string) (int, []byte, error) {
	req, err := http.NewRequest(method, x.base+path, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+x.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := x.hc.Do(req)
	if ce := web.RefusedError("the Mastodon instance", err); ce != nil {
		return 0, nil, ce
	}
	if err != nil {
		return 0, nil, connectors.Errorf(connectors.CodeUnavailable, "the Mastodon instance cannot be reached: %v", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode >= 300 && res.StatusCode != http.StatusNotFound {
		var e struct{ Error string }
		_ = json.Unmarshal(raw, &e)
		if e.Error == "" {
			e.Error = http.StatusText(res.StatusCode)
		}
		return res.StatusCode, raw, social.StatusError(res.StatusCode, res.Header.Get("Retry-After"), e.Error)
	}
	return res.StatusCode, raw, nil
}

func (x *Session) jsonCall(method, path string, body any, into any, header map[string]string) (int, error) {
	var rd io.Reader
	ct := ""
	if body != nil {
		raw, _ := json.Marshal(body)
		rd, ct = bytes.NewReader(raw), "application/json"
	}
	status, raw, err := x.do(method, path, rd, ct, header)
	if err != nil {
		return status, err
	}
	if into != nil && status < 300 {
		_ = json.Unmarshal(raw, into)
	}
	return status, nil
}

func (x *Session) instanceLimits() (*limits, error) {
	if x.limits != nil {
		return x.limits, nil
	}
	var inst struct {
		Configuration struct {
			Statuses struct {
				MaxCharacters       int `json:"max_characters"`
				MaxMediaAttachments int `json:"max_media_attachments"`
			} `json:"statuses"`
			MediaAttachments struct {
				ImageSizeLimit int `json:"image_size_limit"`
			} `json:"media_attachments"`
		} `json:"configuration"`
	}
	if _, err := x.jsonCall(http.MethodGet, "/api/v2/instance", nil, &inst, nil); err != nil {
		return nil, err
	}
	l := &limits{DefaultMaxLength, DefaultMaxImages, DefaultImageSize}
	c := inst.Configuration
	if c.Statuses.MaxCharacters > 0 {
		l.maxLength = c.Statuses.MaxCharacters
	}
	if c.Statuses.MaxMediaAttachments > 0 {
		l.maxImages = c.Statuses.MaxMediaAttachments
	}
	if c.MediaAttachments.ImageSizeLimit > 0 {
		l.imageSize = c.MediaAttachments.ImageSizeLimit
	}
	x.limits = l
	return l, nil
}

var linkRe = regexp.MustCompile(`https?://[^\s<>"]+`)

// Length is a text's length as Mastodon counts it: every link 23
// characters.
func Length(text string) int {
	n := social.Length(linkRe.ReplaceAllString(text, ""))
	return n + linkLength*len(linkRe.FindAllString(text, -1))
}

type status struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	CreatedAt string `json:"created_at"`
	Content   string `json:"content"`
	Text      string `json:"text"`
	Media     []struct {
		URL         string `json:"url"`
		Description string `json:"description"`
	} `json:"media_attachments"`
	Favourites int `json:"favourites_count"`
	Reblogs    int `json:"reblogs_count"`
	Replies    int `json:"replies_count"`
	Account    struct {
		ID string `json:"id"`
	} `json:"account"`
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
	switch op {
	case "check":
		if _, err := x.jsonCall(http.MethodGet, "/api/v1/accounts/verify_credentials", nil, nil, nil); err != nil {
			return nil, err
		}
		return json.RawMessage(`{"ok":true}`), nil
	case "account.check":
		var a struct {
			Username    string `json:"username"`
			DisplayName string `json:"display_name"`
			URL         string `json:"url"`
		}
		if _, err := x.jsonCall(http.MethodGet, "/api/v1/accounts/verify_credentials", nil, &a, nil); err != nil {
			return nil, err
		}
		l, err := x.instanceLimits()
		if err != nil {
			return nil, err
		}
		return json.Marshal(social.Account{Network: "mastodon", Handle: "@" + a.Username + "@" + x.host, Name: a.DisplayName, URL: a.URL, MaxLength: l.maxLength, MaxImages: l.maxImages})
	case "account.insights":
		days, err := social.InsightRange(args)
		if err != nil {
			return nil, err
		}
		var a struct {
			Followers int `json:"followers_count"`
		}
		if _, err := x.jsonCall(http.MethodGet, "/api/v1/accounts/verify_credentials", nil, &a, nil); err != nil {
			return nil, err
		}
		return json.Marshal(social.FollowersToday(days, x.o.now(), a.Followers))
	case "post.create":
		return x.create(in.Key, in.Text, in.Images)
	case "post.delete":
		if in.ID == "" {
			return nil, connectors.Errorf(connectors.CodeInvalid, "post.delete needs an id")
		}
		st, err := x.jsonCall(http.MethodDelete, "/api/v1/statuses/"+url.PathEscape(in.ID), nil, nil, nil)
		if err != nil {
			if st == http.StatusForbidden {
				return nil, connectors.Errorf(connectors.CodeInvalid, "post %s is not this account's", in.ID)
			}
			return nil, err
		}
		return json.Marshal(map[string]bool{"deleted": st != http.StatusNotFound})
	case "post.metrics":
		if len(in.IDs) == 0 || len(in.IDs) > social.MaxMetricsIDs {
			return nil, connectors.Errorf(connectors.CodeInvalid, "post.metrics takes 1 to %d ids, not %d", social.MaxMetricsIDs, len(in.IDs))
		}
		out := struct {
			Metrics []social.Metrics `json:"metrics"`
			Missing []string         `json:"missing,omitempty"`
		}{Metrics: []social.Metrics{}}
		at := x.o.now().Format(time.RFC3339)
		for _, id := range in.IDs {
			var s status
			st, err := x.jsonCall(http.MethodGet, "/api/v1/statuses/"+url.PathEscape(id), nil, &s, nil)
			if err != nil {
				return nil, err
			}
			if st == http.StatusNotFound {
				out.Missing = append(out.Missing, id)
				continue
			}
			out.Metrics = append(out.Metrics, social.Metrics{ID: id, Likes: &s.Favourites, Reposts: &s.Reblogs, Replies: &s.Replies, At: at})
		}
		return json.Marshal(out)
	}
	return nil, connectors.Errorf(connectors.CodeNotSupported, "Mastodon has no operation %s here", op)
}

func (x *Session) create(key, text string, images []social.Image) (json.RawMessage, error) {
	if key == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "a post needs a key")
	}
	if strings.TrimSpace(text) == "" && len(images) == 0 {
		return nil, connectors.Errorf(connectors.CodeInvalid, "a post needs text or an image")
	}
	l, err := x.instanceLimits()
	if err != nil {
		return nil, err
	}
	if n := Length(text); n > l.maxLength {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the text is %d characters as Mastodon counts it; the instance takes at most %d", n, l.maxLength)
	}
	data, err := social.CheckImages(images, l.maxImages, l.imageSize, base64.StdEncoding.DecodeString)
	if err != nil {
		return nil, err
	}
	var media []string
	for i, b := range data {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="file"; filename="`+strings.ReplaceAll(images[i].Name, `"`, "")+`"`)
		h.Set("Content-Type", images[i].ContentType)
		part, _ := w.CreatePart(h)
		_, _ = part.Write(b)
		if images[i].Alt != "" {
			_ = w.WriteField("description", images[i].Alt)
		}
		_ = w.Close()
		st, raw, err := x.do(http.MethodPost, "/api/v2/media", &buf, w.FormDataContentType(), nil)
		if err != nil {
			return nil, err
		}
		var m struct {
			ID  string  `json:"id"`
			URL *string `json:"url"`
		}
		_ = json.Unmarshal(raw, &m)
		// 202: still processing; wait for its URL before attaching it.
		for try := 0; st == http.StatusAccepted && try < 20; try++ {
			time.Sleep(x.o.poll())
			if _, err := x.jsonCall(http.MethodGet, "/api/v1/media/"+url.PathEscape(m.ID), nil, &m, nil); err != nil {
				return nil, err
			}
			if m.URL != nil && *m.URL != "" {
				break
			}
		}
		media = append(media, m.ID)
	}
	body := map[string]any{"status": text, "visibility": "public"}
	if len(media) > 0 {
		body["media_ids"] = media
	}
	var s status
	if _, err := x.jsonCall(http.MethodPost, "/api/v1/statuses", body, &s, map[string]string{"Idempotency-Key": key}); err != nil {
		return nil, err
	}
	out := social.Post{ID: s.ID, URL: s.URL, Key: key, Text: text, Posted: s.CreatedAt}
	for _, m := range s.Media {
		out.Images = append(out.Images, social.PostedImage{URL: m.URL, Alt: m.Description})
	}
	return json.Marshal(out)
}
