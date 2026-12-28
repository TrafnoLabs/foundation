// Package exa is Exa as a web.search@1 type (forge 67b): web.exa, on
// Exa's search API with the tenant's own API key (sent as the x-api-key
// header, never in a URL).
//
//   - search: POST /search at the connection's kind of search (auto or
//     lite). Sites go as the host and its subdomains (example.com and
//     *.example.com), recency and dates as startPublishedDate and
//     endPublishedDate, contents as highlights or text; contents none asks
//     for one short passage, which is the snippet.
//   - similar: Exa's own /findSimilar is deprecated in favour of searching
//     with a description of the page, so the page's title and first words
//     are read with POST /contents and searched for, off its own site.
//   - check: a one-result lite search, the cheapest Exa has.
//
// What Exa cannot apply is refused, never dropped: a language, and dates
// or sites left out with the categories that do not take them. Its deep
// searches, answers and agents are not used: planning, reading and writing
// stay in graphs, where the model policy, the budgets and the citations
// are. Its warnings and notices become the result's notices, for a person.
//
// Tests run against exa/exasim, never api.exa.ai.
package exa

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/web/search"
)

// TypeID is the connector type.
const TypeID = "web.exa"

// BaseURL is Exa's API.
const BaseURL = "https://api.exa.ai"

// The kinds of search a connection may run.
const (
	KindAuto = "auto"
	KindLite = "lite"
)

// What a search of up to ten results costs in millionths of a US dollar
// (Exa's list prices, 2026-12-22), for a reply that does not say.
const (
	CostAuto = 7000
	CostLite = 4000
)

// How much of a page is asked for, in characters.
const (
	snippetChars   = 300
	highlightChars = 2000
	describeChars  = 600
)

func init() {
	search.RegisterProfile(TypeID, search.Profile{
		Supports:   []string{search.SupportsCategory, search.SupportsRecency, search.SupportsDates, search.SupportsSites, search.SupportsText, search.SupportsSimilar},
		CostMicros: CostAuto, Currency: "USD",
	})
}

// SettingsSchema is web.exa's settings.
const SettingsSchema = `{"type":"object","properties":{
  "apiKey":{"type":"secret","title":"API key","description":"The API key of the tenant's Exa account (dashboard.exa.ai › API keys)"},
  "kind":{"type":"enum","title":"Search","enum":["auto","lite"],"default":"auto","description":"auto finds the best pages; lite is faster and cheaper and reads less into the question"}},
  "required":["apiKey"]}`

// Type is web.exa.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{search.ContractRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(SettingsSchema), Group: search.Group,
		Meta: connectors.Meta{Title: "Exa", Description: "Web search through the tenant's own Exa account: implements web.search@1 over the whole web, by meaning as well as by words, with the passages that match, narrowed by dates, by sites and to news, company sites, people's pages or publications, and pages like a given page. It cannot narrow by language, nor company and people searches by date.", Tags: []string{"web", "search", "research", "news", "exa"}},
	}
}

// Settings are what a connection resolves to.
type Settings struct {
	APIKey string `json:"apiKey"`
	Kind   string `json:"kind"`
}

// Options are for serve and tests: Exa's address (BaseURL when empty), the
// client and the clock.
type Options struct {
	BaseURL string
	HTTP    *http.Client
	Now     func() time.Time
}

// Impl is the adapter implementation.
func Impl(o Options) adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(_ adapter.Context, conn adapter.Connection) (adapter.Session, error) {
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
	if st.APIKey == "" {
		return nil, connectors.Errorf(connectors.CodeAuth, "the connection needs an Exa API key").NotRetryable()
	}
	if st.Kind == "" {
		st.Kind = KindAuto
	}
	if st.Kind != KindAuto && st.Kind != KindLite {
		return nil, connectors.Errorf(connectors.CodeInvalid, "Exa has no %q search: choose auto or lite", st.Kind)
	}
	if o.BaseURL == "" {
		o.BaseURL = BaseURL
	}
	o.BaseURL = strings.TrimRight(o.BaseURL, "/")
	if o.HTTP == nil {
		o.HTTP = &http.Client{Timeout: 30 * time.Second}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Session{o: o, st: st}, nil
}

// Session is one connection's Exa account.
type Session struct {
	o  Options
	st Settings
}

func (x *Session) Close() error { return nil }

// Limit is how much of a page's text or passages Exa gives.
type Limit struct {
	MaxCharacters int `json:"maxCharacters"`
}

// Contents say what Exa gives of each page.
type Contents struct {
	Text       *Limit `json:"text,omitempty"`
	Highlights *Limit `json:"highlights,omitempty"`
}

// SearchRequest is POST /search's body, as far as web.exa uses it.
type SearchRequest struct {
	Query              string   `json:"query"`
	Type               string   `json:"type"`
	NumResults         int      `json:"numResults"`
	Category           string   `json:"category,omitempty"`
	IncludeDomains     []string `json:"includeDomains,omitempty"`
	ExcludeDomains     []string `json:"excludeDomains,omitempty"`
	StartPublishedDate string   `json:"startPublishedDate,omitempty"`
	EndPublishedDate   string   `json:"endPublishedDate,omitempty"`
	Contents           Contents `json:"contents"`
}

// ContentsRequest is POST /contents' body.
type ContentsRequest struct {
	URLs []string `json:"urls"`
	Text *Limit   `json:"text,omitempty"`
}

// Page is one of Exa's results.
type Page struct {
	ID            string   `json:"id"`
	URL           string   `json:"url"`
	Title         string   `json:"title"`
	PublishedDate string   `json:"publishedDate,omitempty"`
	Author        string   `json:"author,omitempty"`
	Text          string   `json:"text,omitempty"`
	Highlights    []string `json:"highlights,omitempty"`
}

// Response is what both endpoints answer.
type Response struct {
	RequestID   string            `json:"requestId"`
	Results     []Page            `json:"results"`
	Statuses    []Status          `json:"statuses,omitempty"`
	CostDollars *Cost             `json:"costDollars,omitempty"`
	Warnings    []json.RawMessage `json:"warnings,omitempty"`
	Notices     []json.RawMessage `json:"notices,omitempty"`
}

// Status is how /contents fared with one address.
type Status struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Error  *struct {
		Tag            string `json:"tag"`
		HTTPStatusCode int    `json:"httpStatusCode"`
	} `json:"error,omitempty"`
}

// Cost is what a request cost, in US dollars.
type Cost struct {
	Total float64 `json:"total"`
}

// Failure is Exa's error body.
type Failure struct {
	RequestID string `json:"requestId"`
	Error     string `json:"error"`
	Tag       string `json:"tag"`
}

func (r Response) micros(def int64) int64 {
	if r.CostDollars == nil {
		return def
	}
	return int64(math.Round(r.CostDollars.Total * 1e6))
}

// said are Exa's remarks as text: each a string, or an object with a
// message.
func said(lists ...[]json.RawMessage) []string {
	var out []string
	for _, list := range lists {
		for _, raw := range list {
			var s string
			if json.Unmarshal(raw, &s) != nil {
				var o struct{ Message string }
				_ = json.Unmarshal(raw, &o)
				s = o.Message
			}
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, clip(s, 500))
			}
		}
	}
	return out
}

func (x *Session) post(ctx adapter.Context, path string, in any) (Response, error) {
	body, _ := json.Marshal(in)
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, x.o.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return Response{}, connectors.Errorf(connectors.CodeInvalid, "%v", err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json")
	r.Header.Set("x-api-key", x.st.APIKey)
	resp, err := x.o.HTTP.Do(r)
	if err != nil {
		return Response{}, connectors.Errorf(connectors.CodeUnavailable, "Exa cannot be reached: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return Response{}, connectors.Errorf(connectors.CodeUnavailable, "Exa's reply stopped short: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		var f Failure
		_ = json.Unmarshal(raw, &f)
		return Response{}, errorOf(resp.StatusCode, f)
	}
	var out Response
	if err := json.Unmarshal(raw, &out); err != nil {
		return Response{}, connectors.Errorf(connectors.CodeUnavailable, "Exa's reply is not readable: %v", err)
	}
	return out, nil
}

// errorOf maps Exa's statuses: a refused key is auth, spent credits and a
// refused question refused (trying again helps neither), too many requests
// a rate limit, its own trouble unavailable.
func errorOf(status int, f Failure) error {
	text := f.Error
	if text == "" {
		text = http.StatusText(status)
	}
	text = clip(text, 500)
	switch {
	case status == 401 || status == 403 && f.Tag == "FEATURE_DISABLED":
		return connectors.Errorf(connectors.CodeAuth, "Exa refused the API key: %s", text).NotRetryable()
	case status == 402:
		return connectors.Errorf(connectors.CodeRefused, "the Exa account has no credit left, or reached its budget: %s", text).NotRetryable()
	case status == 403:
		return connectors.Errorf(connectors.CodeRefused, "Exa refused the search: %s", text).NotRetryable()
	case status == 429:
		return connectors.Errorf(connectors.CodeRateLimited, "Exa asks to slow down: %s", text)
	case status >= 500:
		return connectors.Errorf(connectors.CodeUnavailable, "Exa cannot answer now (%d): %s", status, text)
	}
	return connectors.Errorf(connectors.CodeInvalid, "Exa refused the request: %s", text).NotRetryable()
}

// Call runs one operation.
func (x *Session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	var out any
	var err error
	switch op {
	case "check":
		_, err = x.post(ctx, "/search", SearchRequest{Query: "web search", Type: KindLite, NumResults: 1})
		out = map[string]bool{"ok": true}
	case "search":
		var a search.Args
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
		}
		if a, err = search.Normalize(a); err == nil {
			out, err = x.search(ctx, a)
		}
	case "similar":
		var a search.SimilarArgs
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
		}
		if a, err = search.NormalizeSimilar(a); err == nil {
			out, err = x.similar(ctx, a)
		}
	default:
		return nil, connectors.Errorf(connectors.CodeNotSupported, "web.exa has no operation %q", op)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

// domains are sites as Exa names them, each with its subdomains.
func domains(sites []string) []string {
	var out []string
	for _, s := range sites {
		out = append(out, s, "*."+s)
	}
	return out
}

// request is a search as Exa takes it, or notSupported for what it cannot
// apply.
func (x *Session) request(a search.Args) (SearchRequest, error) {
	since, _ := search.Date("since", a.Since)
	if r := search.Since(a.Recency, x.o.Now().UTC()); r.After(since) {
		since = r
	}
	until, _ := search.Date("until", a.Until)
	switch {
	case a.Lang != "":
		return SearchRequest{}, connectors.Errorf(connectors.CodeNotSupported, "Exa cannot narrow a search by language: ask in that language instead").NotRetryable()
	case (a.Category == "company" || a.Category == "people") && (!since.IsZero() || !until.IsZero()):
		return SearchRequest{}, connectors.Errorf(connectors.CodeNotSupported, "Exa cannot narrow a %s search by date: leave out the dates or the category", a.Category).NotRetryable()
	case a.Category == "people" && len(a.ExcludeSites) > 0:
		return SearchRequest{}, connectors.Errorf(connectors.CodeNotSupported, "Exa cannot leave sites out of a people search: leave out excludeSites or the category").NotRetryable()
	}
	r := SearchRequest{Query: a.Query, Type: x.st.Kind, NumResults: a.Limit, Category: a.Category,
		IncludeDomains: domains(a.Sites), ExcludeDomains: domains(a.ExcludeSites)}
	if !since.IsZero() {
		r.StartPublishedDate = since.Format(time.RFC3339)
	}
	if !until.IsZero() {
		r.EndPublishedDate = until.Format(time.RFC3339)
	}
	switch a.Contents {
	case search.ContentsText:
		r.Contents.Text = &Limit{search.MaxText}
	case search.ContentsHighlights:
		r.Contents.Highlights = &Limit{highlightChars}
	default:
		r.Contents.Highlights = &Limit{snippetChars}
	}
	return r, nil
}

func (x *Session) cost() int64 {
	if x.st.Kind == KindLite {
		return CostLite
	}
	return CostAuto
}

func (x *Session) search(ctx adapter.Context, a search.Args) (search.Results, error) {
	req, err := x.request(a)
	if err != nil {
		return search.Results{}, err
	}
	resp, err := x.post(ctx, "/search", req)
	if err != nil {
		return search.Results{}, err
	}
	return x.results(resp, a.Limit, a.Contents, resp.micros(x.cost())), nil
}

// similar reads what the page is about and searches for that, off its own
// site: Exa deprecates its own similar search and says to do so.
func (x *Session) similar(ctx adapter.Context, a search.SimilarArgs) (search.Results, error) {
	about, err := x.post(ctx, "/contents", ContentsRequest{URLs: []string{a.URL}, Text: &Limit{describeChars}})
	if err != nil {
		return search.Results{}, err
	}
	if len(about.Results) == 0 {
		return search.Results{Results: []search.Result{}, Provider: TypeID, SearchID: about.RequestID, CostMicros: about.micros(0), Currency: "USD",
			Notices: []string{"Exa cannot read " + a.URL + ", so nothing like it was looked for"}}, nil
	}
	page := about.Results[0]
	query := clip(strings.Join(strings.Fields("Pages like this one: "+page.Title+". "+page.Text), " "), search.MaxQuery)
	req := SearchRequest{Query: query, Type: x.st.Kind, NumResults: a.Limit, ExcludeDomains: domains([]string{search.SiteOf(a.URL)}), Contents: Contents{Highlights: &Limit{snippetChars}}}
	resp, err := x.post(ctx, "/search", req)
	if err != nil {
		return search.Results{}, err
	}
	return x.results(resp, a.Limit, search.ContentsNone, about.micros(1000)+resp.micros(x.cost())), nil
}

func (x *Session) results(resp Response, limit int, contents string, micros int64) search.Results {
	out := search.Results{Results: []search.Result{}, Provider: TypeID, SearchID: resp.RequestID, Notices: said(resp.Warnings, resp.Notices), CostMicros: micros, Currency: "USD"}
	for _, p := range resp.Results {
		site := search.SiteOf(p.URL)
		if site == "" || len(out.Results) == limit {
			continue
		}
		r := search.Result{URL: p.URL, Title: strings.TrimSpace(p.Title), Author: p.Author, Site: site}
		if r.Title == "" {
			r.Title = p.URL
		}
		if at, err := search.Date("published", p.PublishedDate); err == nil && !at.IsZero() {
			r.Published = at.Format(time.RFC3339)
		}
		passage := p.Text
		if len(p.Highlights) > 0 {
			passage = p.Highlights[0]
		}
		r.Snippet = clip(strings.Join(strings.Fields(passage), " "), snippetChars)
		switch contents {
		case search.ContentsHighlights:
			r.Highlights = p.Highlights
		case search.ContentsText:
			r.Text = clip(p.Text, search.MaxText)
		}
		out.Results = append(out.Results, r)
	}
	return out
}

// clip keeps s within n bytes at a rune boundary.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
