package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/SgtFlame/foundation/backend/features/connectors"
)

// UserAgent is how the fetcher names itself to sites.
const UserAgent = "AxiomResearch/1 (+https://codeandcastles.com/bot)"

// Defaults of the fetcher.
const (
	// MaxPage is the most bytes kept of a page; a longer one is cut.
	MaxPage = 2 << 20
	// MaxAPI is the most bytes kept of an API's answer (a long thread).
	MaxAPI = 8 << 20
	// MaxRedirects is the most redirects a fetch follows.
	MaxRedirects = 5
	// PageTimeout is how long one request may take.
	PageTimeout = 15 * time.Second
	// HostGap is the least time between two requests to one host.
	HostGap = time.Second
)

// readable are the media types the fetcher keeps.
var readable = map[string]bool{
	"text/html": true, "application/xhtml+xml": true, "text/xml": true, "application/xml": true,
	"application/rss+xml": true, "application/atom+xml": true, "application/rdf+xml": true, "text/plain": true,
}

// apiTypes are the media types API reads the fetcher keeps (forge 63m-1).
var apiTypes = map[string]bool{"application/json": true, "text/json": true}

// Response is a page fetched.
type Response struct {
	URL         string `json:"url"`
	FinalURL    string `json:"finalUrl"`
	Status      int    `json:"status"`
	ContentType string `json:"contentType"`
	Body        []byte `json:"body"`
	Truncated   bool   `json:"truncated,omitempty"`
	FetchedAt   string `json:"fetchedAt"`
}

// Fetcher fetches public web pages politely: it checks every address
// (Guard.go), honours robots.txt, takes turns per host across processes,
// caches pages for a day and keeps at most MaxPage bytes of readable types.
type Fetcher struct {
	Allow    Hosts
	Store    Store
	MaxBytes int
	Gap      time.Duration
	client   *http.Client
	// once reads each origin's robots.txt once at a time in this process
	once singleflight.Group
}

// NewFetcher makes a fetcher over a store (KV in a server, Memory in tests).
func NewFetcher(store Store, allow Hosts) *Fetcher {
	d := newDialer(allow)
	d.net.Timeout = 10 * time.Second
	t := &http.Transport{
		Proxy:                  nil, // never through a proxy that could reach inside
		DialContext:            d.DialContext,
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  PageTimeout,
		MaxResponseHeaderBytes: 64 << 10,
		MaxIdleConns:           20,
		IdleConnTimeout:        30 * time.Second,
	}
	return &Fetcher{Allow: allow, Store: store, MaxBytes: MaxPage, Gap: HostGap, client: &http.Client{
		Transport:     t,
		Timeout:       PageTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Fetch reads a page as tenant's research does, from the cache when it
// was read in the last day.
func (f *Fetcher) Fetch(ctx context.Context, tenant uint64, raw string) (Response, *connectors.Error) {
	u, e := CheckURL(raw, f.Allow)
	if e != nil {
		return Response{}, e
	}
	key := Key("page", u.String())
	if b, ok := f.Store.Get(ctx, tenant, key); ok {
		if r, ok := decode(b); ok {
			return r, nil
		}
	}
	r, e := f.follow(ctx, tenant, u)
	if e != nil {
		return Response{}, e
	}
	if r.Status == http.StatusOK {
		f.Store.Put(ctx, tenant, key, encode(r))
	}
	return r, nil
}

// API reads one answer of a public JSON API for an adapter (forge 63m-1:
// Hacker News), with the same checks as a page (address, redirects,
// robots.txt, a turn per host) but taking only JSON and never caching,
// since an API's lists change by the minute.
func (f *Fetcher) API(ctx context.Context, tenant uint64, raw string) (Response, *connectors.Error) {
	u, e := CheckURL(raw, f.Allow)
	if e != nil {
		return Response{}, e
	}
	return f.followAs(ctx, tenant, u, true)
}

// follow fetches u and the redirects it leads to, checking each.
func (f *Fetcher) follow(ctx context.Context, tenant uint64, u *url.URL) (Response, *connectors.Error) {
	return f.followAs(ctx, tenant, u, false)
}

func (f *Fetcher) followAs(ctx context.Context, tenant uint64, u *url.URL, api bool) (Response, *connectors.Error) {
	first := u.String()
	for hop := 0; ; hop++ {
		if e := f.allowed(ctx, tenant, u); e != nil {
			return Response{}, e
		}
		res, e := f.get(ctx, tenant, u, api)
		if e != nil {
			return Response{}, e
		}
		if res.StatusCode >= 300 && res.StatusCode < 400 && res.Header.Get("Location") != "" {
			res.Body.Close()
			if hop >= MaxRedirects {
				return Response{}, connectors.Errorf(connectors.CodeUnavailable, "%s redirects more than %d times", first, MaxRedirects)
			}
			next, err := u.Parse(res.Header.Get("Location"))
			if err != nil {
				return Response{}, connectors.Errorf(connectors.CodeUnavailable, "%s redirects to an address that cannot be read", u)
			}
			checked, ce := CheckURL(next.String(), f.Allow)
			if ce != nil {
				return Response{}, connectors.Errorf(ce.Code, "%s redirects to %s, which is not read: %s", u, next, ce.Message)
			}
			u = checked
			continue
		}
		defer res.Body.Close()
		return f.body(res, first, u, api)
	}
}

func (f *Fetcher) get(ctx context.Context, tenant uint64, u *url.URL, api bool) (*http.Response, *connectors.Error) {
	gap := f.Gap
	if rb := f.robots(ctx, tenant, u); rb.Delay > 0 {
		gap = max(gap, time.Duration(rb.Delay*float64(time.Second)))
	}
	if err := f.Store.Turn(ctx, tenant, u.Host, gap); err != nil {
		return nil, connectors.Errorf(connectors.CodeRateLimited, "%v", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "%v", err)
	}
	if api {
		req.Header.Set("Accept", "application/json")
	} else {
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,application/rss+xml;q=0.9,application/atom+xml;q=0.9,text/plain;q=0.5")
	}
	req.Header.Set("Accept-Language", "en;q=1, *;q=0.5")
	return f.do(req, u)
}

// do sends a request as the fetcher, saying in plain words why u could not
// be reached.
func (f *Fetcher) do(req *http.Request, u *url.URL) (*http.Response, *connectors.Error) {
	req.Header.Set("User-Agent", UserAgent)
	res, err := f.client.Do(req)
	if err != nil {
		var refused refusedDial
		if errors.As(err, &refused) {
			return nil, connectors.Errorf(connectors.CodeRefused, "%s resolves to a private or reserved address", u.Hostname())
		}
		var dns *net.DNSError
		if errors.As(err, &dns) && dns.IsNotFound {
			return nil, connectors.Errorf(connectors.CodeNotFound, "%s does not exist", u.Hostname())
		}
		return nil, connectors.Errorf(connectors.CodeUnavailable, "%s cannot be reached: %v", u.Hostname(), short(err))
	}
	return res, nil
}

// refusedStatus is why an answer other than a good one is not read.
func refusedStatus(res *http.Response, u *url.URL) *connectors.Error {
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return connectors.Errorf(connectors.CodeNotFound, "%s does not exist (%d)", u, res.StatusCode)
	case res.StatusCode == http.StatusTooManyRequests:
		return connectors.Errorf(connectors.CodeRateLimited, "%s asks to slow down", u.Host)
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return connectors.Errorf(connectors.CodeRefused, "%s refuses to be read (%d)", u, res.StatusCode)
	case res.StatusCode >= 500:
		return connectors.Errorf(connectors.CodeUnavailable, "%s failed (%d)", u, res.StatusCode)
	case res.StatusCode >= 400:
		return connectors.Errorf(connectors.CodeInvalid, "%s answered %d", u, res.StatusCode)
	}
	return nil
}

// body keeps a response's bytes, refusing types it does not read.
func (f *Fetcher) body(res *http.Response, first string, u *url.URL, api bool) (Response, *connectors.Error) {
	if e := refusedStatus(res, u); e != nil {
		return Response{}, e
	}
	ct := res.Header.Get("Content-Type")
	media, _, _ := mime.ParseMediaType(ct)
	if media == "" {
		media = "text/html"
	}
	if api && !apiTypes[media] {
		return Response{}, connectors.Errorf(connectors.CodeRefused, "%s is %s, not JSON", u, media)
	}
	if !api && !readable[media] {
		return Response{}, connectors.Errorf(connectors.CodeRefused, "%s is %s, not a page that is read", u, media)
	}
	limit := f.MaxBytes
	if limit <= 0 {
		limit = MaxPage
	}
	if api {
		limit = max(limit, MaxAPI)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil && len(b) == 0 {
		return Response{}, connectors.Errorf(connectors.CodeUnavailable, "%s could not be read: %v", u, short(err))
	}
	r := Response{URL: first, FinalURL: u.String(), Status: res.StatusCode, ContentType: ct, Body: b, FetchedAt: time.Now().UTC().Format(time.RFC3339)}
	if len(b) > limit {
		if api {
			return Response{}, connectors.Errorf(connectors.CodeUnavailable, "%s answered more than %d bytes", u, limit)
		}
		r.Body, r.Truncated = b[:limit], true
	}
	return r, nil
}

// allowed checks robots.txt for u.
func (f *Fetcher) allowed(ctx context.Context, tenant uint64, u *url.URL) *connectors.Error {
	if u.Path == "/robots.txt" {
		return nil
	}
	path := u.EscapedPath()
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	if rb := f.robots(ctx, tenant, u); !rb.Allows(path) {
		if rb.DenyAll {
			return connectors.Errorf(connectors.CodeRefused, "%s does not let robots read it now", u.Host)
		}
		return connectors.Errorf(connectors.CodeRefused, "%s asks robots not to read %s", u.Host, u.Path)
	}
	return nil
}

// robots reads a host's robots.txt, from the store when read in the last
// day. A missing file allows everything; one the site refuses or fails
// to serve allows nothing (and is not cached, so a later read retries).
func (f *Fetcher) robots(ctx context.Context, tenant uint64, u *url.URL) Robots {
	origin := u.Scheme + "://" + u.Host
	key := Key("robots", origin)
	if r, ok := f.cachedRobots(ctx, tenant, key); ok {
		return r
	}
	v, _, _ := f.once.Do(fmt.Sprint(tenant, " ", origin), func() (any, error) {
		if r, ok := f.cachedRobots(ctx, tenant, key); ok {
			return r, nil
		}
		return f.fetchRobots(ctx, tenant, u, origin, key), nil
	})
	return v.(Robots)
}

func (f *Fetcher) cachedRobots(ctx context.Context, tenant uint64, key string) (Robots, bool) {
	var r Robots
	b, ok := f.Store.Get(ctx, tenant, key)
	return r, ok && json.Unmarshal(b, &r) == nil
}

func (f *Fetcher) fetchRobots(ctx context.Context, tenant uint64, u *url.URL, origin, key string) Robots {
	ru, _ := url.Parse(origin + "/robots.txt")
	r := Robots{}
	if err := f.Store.Turn(ctx, tenant, u.Host, f.Gap); err != nil {
		return Robots{DenyAll: true}
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ru.String(), nil)
	req.Header.Set("User-Agent", UserAgent)
	res, err := f.client.Do(req)
	keep := true
	switch {
	case err != nil:
		r.DenyAll, keep = true, false
	case res.StatusCode == http.StatusOK:
		b, _ := io.ReadAll(io.LimitReader(res.Body, 512<<10))
		r = ParseRobots(b, UserAgent)
	case res.StatusCode >= 300 && res.StatusCode < 400:
		// a redirected robots.txt (often to the home page) is treated as missing
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
		r.DenyAll, keep = true, false
	}
	if res != nil {
		res.Body.Close()
	}
	if keep {
		b, _ := json.Marshal(r)
		f.Store.Put(ctx, tenant, key, b)
	}
	return r
}

// short is an error's message without the address chain Go adds.
func short(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i >= 0 && len(s)-i < 120 {
		return s[i+2:]
	}
	return fmt.Sprint(s)
}
