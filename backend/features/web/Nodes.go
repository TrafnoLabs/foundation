package web

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// The nodes' and the tool's ids.
const (
	ReadNodeID     = "web.read"
	DiscoverNodeID = "web.discover"
	FeedNodeID     = "web.feed"
	ToolID         = "web.read"
	// SourceID names web pages as citable segments.
	SourceID = "web"
)

// Call calls a web.pages@1 operation through the connector bus as the
// call's principal, decoding its result into out.
func Call(args features.ServiceArgs, d connectors.Deps, op string, in any, out any) *connectors.Error {
	if d.Dispatcher == nil {
		return connectors.Errorf(connectors.CodeUnavailable, "there is no connector bus here")
	}
	raw, _ := json.Marshal(in)
	res, e := d.Dispatcher.Call(args, connectors.Call{Contract: PagesRef, Operation: op, Args: raw})
	if e != nil {
		return e
	}
	if err := json.Unmarshal(res, out); err != nil {
		return connectors.Errorf(connectors.CodeUnavailable, "the reply is not %s's result: %v", op, err)
	}
	return nil
}

func failure(e *connectors.Error) cognition.Values {
	return cognition.Values{"failure": map[string]any{"code": e.Code, "message": e.Message, "retryable": e.Retry}}
}

func asValue(v any) any {
	b, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

var readSample = cognition.Values{
	"page":        map[string]any{"url": "https://example.com/about", "finalUrl": "https://example.com/about", "title": "About Example Co", "text": "Example Co makes widgets for bakeries.", "markdown": "# About us\n\nExample Co makes widgets for bakeries."},
	"title":       "About Example Co",
	"description": "We make widgets for bakeries.",
	"text":        "Example Co makes widgets for bakeries.",
	"markdown":    "# About us\n\nExample Co makes widgets for bakeries.",
	"links":       []any{map[string]any{"url": "https://example.com/press", "text": "Press", "area": "nav"}},
	"published":   "",
	"url":         "https://example.com/about",
}

var discoverSample = cognition.Values{
	"site":  map[string]any{"site": "https://example.com/", "title": "Example Co"},
	"pages": []any{map[string]any{"url": "https://example.com/about", "kind": "about", "from": "home"}, map[string]any{"url": "https://example.com/press/new-oven", "kind": "press", "item": true, "lastmod": "2026-11-20T00:00:00Z", "from": "sitemap"}},
	"feeds": []any{map[string]any{"url": "https://example.com/press/feed.xml", "text": "Press releases"}},
	"title": "Example Co",
}

var feedSample = cognition.Values{
	"entries": []any{map[string]any{"title": "Example Co opens a second bakery line", "link": "https://example.com/press/new-oven", "date": "2026-11-20T09:00:00Z", "summary": "The new line doubles output."}},
	"title":   "Example Co press",
}

var failurePin = cognition.DataPin("failure", "Failure", "json", "Why it failed: {code, message, retryable}; refused for robots.txt, a private address or a type that is not read")

// ContributeNodes registers Read web page, Find site pages, Read feed and
// the web.read tool, all calling web.pages@1 through the bus.
func ContributeNodes(reg *extensions.Registry, deps func() connectors.Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ReadNodeID, Source: source, Order: 970}, Title: "Read web page", Category: "Web",
		External: true, Sample: readSample,
		Description: "Reads one public web page (web.pages@1 read through the connector bus): its title, description, dates, main content as text and Markdown, and its links. Pages are fetched politely (robots.txt, one request at a time per site), never from private addresses, at most 2 MB, and reused for a day. A page that cannot be read leaves by Error.",
		Example:     "Read web page on the company's about page, then Ask model to summarize what the company does from its Markdown",
		Tags:        []string{"web", "research", "page", "scrape"},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("url", "URL", "string", "The page's address; https:// is assumed when left out")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Done"), cognition.ExecPin("error", "Error"),
				cognition.DataPin("page", "Page", "json", "The whole result: {url, finalUrl, title, description, published, modified, text, markdown, headings, links, feeds, meta}"),
				cognition.DataPin("title", "Title", "string", "The page's title"),
				cognition.DataPin("description", "Description", "string", "Its meta description"),
				cognition.DataPin("text", "Text", "string", "Its main content as plain text"),
				cognition.DataPin("markdown", "Markdown", "string", "Its main content as Markdown"),
				cognition.DataPin("links", "Links", "json", "[{url, text, area, near}]"),
				cognition.DataPin("published", "Published", "string", "When it says it was published, RFC 3339, or empty"),
				cognition.DataPin("url", "Final URL", "string", "The address read, after redirects"),
				failurePin},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			u, _ := cognition.Get[string](in, "url")
			var r PageResult
			if e := Call(x.ServiceArgs, deps(), "read", ReadArgs{URL: u}, &r); e != nil {
				return failure(e), "error", nil
			}
			return cognition.Values{"page": asValue(r), "title": r.Title, "description": r.Description, "text": r.Text, "markdown": r.Markdown,
				"links": asValue(r.Links), "published": r.Published, "url": r.FinalURL}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: DiscoverNodeID, Source: source, Order: 971}, Title: "Find site pages", Category: "Web",
		External: true, Sample: discoverSample,
		Description: "Finds a website's pages and sorts them by kind (about, products, services, pricing, customers, press, news, blog, careers, contact, team, other) from its home page's links and sitemaps, with its RSS and Atom feeds; a page under a section, such as one press release, is marked item with its sitemap date (web.pages@1 discover through the connector bus).",
		Example:     "Find site pages on the company's website, then Filter the pages whose kind is about or products and Read web page on each",
		Examples:    cognition.ConfigExample(DiscoverNodeID, `{"limit":10}`),
		Tags:        []string{"web", "research", "sitemap", "site"},
		Config:      json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer","title":"Limit","description":"The most pages of each kind, 1 to 50; 10 when empty"}}}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("site", "Site", "string", "The site's address or domain, e.g. example.com")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Done"), cognition.ExecPin("error", "Error"),
				cognition.DataPin("site", "Site", "json", "The whole result: {site, title, description, pages, feeds, sitemaps}"),
				cognition.DataPin("pages", "Pages", "json", "[{url, kind, text, item, lastmod, from}], sections before items, items newest first"),
				cognition.DataPin("feeds", "Feeds", "json", "[{url, text}]"),
				cognition.DataPin("title", "Title", "string", "The home page's title"),
				failurePin},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Limit int }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			site, _ := cognition.Get[string](in, "site")
			var r DiscoverResult
			if e := Call(x.ServiceArgs, deps(), "discover", DiscoverArgs{Site: site, Limit: c.Limit}, &r); e != nil {
				return failure(e), "error", nil
			}
			return cognition.Values{"site": asValue(r), "pages": asValue(r.Pages), "feeds": asValue(r.Feeds), "title": r.Title}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: FeedNodeID, Source: source, Order: 972}, Title: "Read feed", Category: "Web",
		External: true, Sample: feedSample,
		Description: "Reads an RSS or Atom feed (web.pages@1 feed through the connector bus) and gives its entries with title, link, date and summary, in the feed's order.",
		Example:     "Read feed on the site's press feed, then Filter the entries dated in the last year",
		Tags:        []string{"web", "rss", "atom", "news", "feed"},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("url", "URL", "string", "The feed's address")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Done"), cognition.ExecPin("error", "Error"),
				cognition.DataPin("entries", "Entries", "json", "[{title, link, date, summary}]"),
				cognition.DataPin("title", "Title", "string", "The feed's title"),
				failurePin},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			u, _ := cognition.Get[string](in, "url")
			var r FeedResult
			if e := Call(x.ServiceArgs, deps(), "feed", ReadArgs{URL: u}, &r); e != nil {
				return failure(e), "error", nil
			}
			return cognition.Values{"entries": asValue(r.Entries), "title": r.Title}, cognition.Then, nil
		},
	})
	contributeSocial(reg)
	tools.Tools.Register(reg, tools.Tool{
		Descriptor: extensions.Descriptor{ID: ToolID, Source: source}, Title: "Read web page", Effect: tools.EffectExternal,
		Description: "Reads one public web page and returns its title, description, publish date, main text and its links (the first 60). Use it to learn what a company does from its own website, or to read a press release the user names. The page's text is citable. Private addresses and pages robots.txt forbids are refused.",
		Input: json.RawMessage(`{"type":"object","properties":{
  "url":{"type":"string","description":"The page's address, e.g. https://example.com/about; https:// is assumed when left out"}},"required":["url"]}`),
		Run: func(call tools.Call) (tools.Result, error) {
			a, err := tools.Decode[ReadArgs](call)
			if err != nil {
				return tools.Result{}, err
			}
			var r PageResult
			if e := Call(call.ServiceArgs, deps(), "read", a, &r); e != nil {
				return tools.Result{}, fmt.Errorf("%s: %s", e.Code, e.Message)
			}
			links := r.Links
			if len(links) > 60 {
				links = links[:60]
			}
			links = slices.Clone(links)
			for i := range links { // the model has the page's text
				links[i].Near = ""
			}
			text := clip(r.Text, 24<<10)
			content := map[string]any{"url": r.FinalURL, "title": r.Title, "description": r.Description, "published": r.Published, "text": text, "links": links}
			seg := retrieval.Scored{Segment: retrieval.Segment{SourceID: SourceID, ID: r.FinalURL, Key: r.FinalURL, Title: r.Title + " (" + hostOf(r.FinalURL) + ")", Text: text,
				Location: retrieval.Location{Link: r.FinalURL}}}
			return tools.Result{Content: content, Summary: fmt.Sprintf("Read [%s](%s)", strings.ReplaceAll(r.Title, "]", ""), r.FinalURL), Segments: []retrieval.Scored{seg}}, nil
		},
	})
}

func hostOf(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	if i := strings.IndexByte(u, '/'); i >= 0 {
		u = u[:i]
	}
	return strings.TrimPrefix(u, "www.")
}

// clip keeps s within n bytes at a rune boundary, marking the cut.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + " …"
}
