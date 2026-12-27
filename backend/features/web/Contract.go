// Package web reads public web pages (forge 63l-1, documentation Web.md):
// the contract web.pages@1 (read a page, discover a site's pages and
// feeds, read a feed), the in-process type web.fetch that implements it
// (the guarded, polite fetcher in this process, the bytes read in a child
// process by web/read), the Read web page, Find site pages and Read feed
// nodes and the web.read tool. Every call goes through the connector bus.
package web

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The contract and the type.
const (
	PagesID  = "web.pages"
	PagesRef = "web.pages@1"
	TypeID   = "web.fetch"
	source   = "web"
)

const linkSchema = `{"type":"object","description":"A link","properties":{
  "url":{"type":"string","description":"Its absolute address"},
  "text":{"type":"string","description":"Its text"},
  "rel":{"type":"string","description":"Its rel, or a feed's media type"},
  "area":{"type":"string","description":"Where on the page it is: nav, header, footer or main"},
  "near":{"type":"string","description":"For a link to another site in the page's content: the text beside it, such as the card it stands on"}},"required":["url"]}`

var pageResult = `{"type":"object","properties":{
  "url":{"type":"string","description":"The address asked for"},
  "finalUrl":{"type":"string","description":"The address read, after redirects"},
  "status":{"type":"integer","description":"The HTTP status"},
  "title":{"type":"string","description":"The page's title"},
  "description":{"type":"string","description":"Its meta description"},
  "lang":{"type":"string","description":"Its language"},
  "published":{"type":"string","description":"When it says it was published, RFC 3339"},
  "modified":{"type":"string","description":"When it says it was changed, RFC 3339"},
  "text":{"type":"string","description":"Its main content as plain text"},
  "markdown":{"type":"string","description":"Its main content as Markdown, with headings, lists and links"},
  "headings":{"type":"array","description":"The content's headings","items":{"type":"object","properties":{"level":{"type":"integer","description":"1 to 6"},"text":{"type":"string","description":"The heading"}}}},
  "links":{"type":"array","description":"Its links, with where each sits","items":` + linkSchema + `},
  "feeds":{"type":"array","description":"RSS and Atom feeds it names","items":` + linkSchema + `},
  "meta":{"type":"object","description":"Open Graph properties (og) and JSON-LD objects (jsonLd) of organizations, articles, press releases, events and products"},
  "truncated":{"type":"boolean","description":"Set when the page or its text was cut at the size limit"},
  "fetchedAt":{"type":"string","description":"When it was fetched, RFC 3339; a page is reused for a day"}},"required":["url","finalUrl","title","text"]}`

// Contract is web.pages@1.
func Contract() connectors.Contract {
	kinds, _ := json.Marshal(append(append([]string{}, Kinds...), KindOther))
	return connectors.Contract{
		ID: PagesID, Version: 1,
		Meta: connectors.Meta{Title: "Web pages", Description: "Reads public web pages: a page's main text, metadata and links; a site's pages sorted by what they are (about, products, press, news, careers…) from its sitemap and navigation; and RSS or Atom feeds. For researching a company from its own website.", Tags: []string{"web", "research", "pages", "feeds", "sitemap"}},
		Operations: []connectors.Operation{
			{
				ID: "read", Title: "Read web page", Description: "Fetches one public page (honouring robots.txt, refusing private addresses, at most 2 MB of HTML or XML) and gives its title, description, dates, main content as text and Markdown, headings, links, feeds and structured data. A page read in the last day is reused.",
				Effect: connectors.EffectRead,
				Args: json.RawMessage(`{"type":"object","properties":{
  "url":{"type":"string","description":"The page's address; https:// is assumed when left out"}},"required":["url"]}`),
				Result:   json.RawMessage(pageResult),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"url":"https://example.com/about"}`), Result: json.RawMessage(`{"url":"https://example.com/about","finalUrl":"https://example.com/about","status":200,"title":"About Example Co","description":"We make widgets for bakeries.","text":"About us\nExample Co makes widgets for bakeries.","markdown":"# About us\n\nExample Co makes widgets for bakeries.","links":[{"url":"https://example.com/press","text":"Press","area":"nav"}],"fetchedAt":"2026-12-09T10:00:00Z"}`)}},
				Errors:   []string{connectors.CodeInvalid, connectors.CodeRefused, connectors.CodeNotFound, connectors.CodeRateLimited, connectors.CodeUnavailable},
			},
			{
				ID: "discover", Title: "Find site pages", Description: "Finds a site's pages and sorts them by kind (about, products, services, pricing, customers, press, news, blog, careers, contact, team, other) from its home page's links and its sitemaps, with its feeds; a page under a section (one press release) is marked item, with its sitemap date. Reads at most a few pages of the site.",
				Effect: connectors.EffectRead,
				Args: json.RawMessage(`{"type":"object","properties":{
  "site":{"type":"string","description":"The site's address or domain, e.g. example.com"},
  "limit":{"type":"integer","minimum":1,"maximum":50,"description":"The most pages to give of each kind; 10 when left out"}},"required":["site"]}`),
				Result: json.RawMessage(`{"type":"object","properties":{
  "site":{"type":"string","description":"The site's home page as read"},
  "title":{"type":"string","description":"The home page's title"},
  "description":{"type":"string","description":"The home page's description"},
  "pages":{"type":"array","description":"Pages by kind, section pages before items, items newest first","items":{"type":"object","properties":{
    "url":{"type":"string","description":"The page"},
    "kind":{"type":"string","enum":` + string(kinds) + `,"description":"What it is"},
    "text":{"type":"string","description":"The text a link to it had"},
    "item":{"type":"boolean","description":"Set for a page under its kind's section, such as one press release"},
    "lastmod":{"type":"string","description":"Its sitemap date, RFC 3339"},
    "from":{"type":"string","description":"Where it was found: home or sitemap"}},"required":["url","kind","from"]}},
  "feeds":{"type":"array","description":"The site's RSS and Atom feeds","items":` + linkSchema + `},
  "sitemaps":{"type":"array","description":"The sitemaps read","items":{"type":"string"}}},"required":["site","pages","feeds"]}`),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"site":"example.com"}`), Result: json.RawMessage(`{"site":"https://example.com/","title":"Example Co","pages":[{"url":"https://example.com/about","kind":"about","text":"About","from":"home"},{"url":"https://example.com/press","kind":"press","text":"Press","from":"home"},{"url":"https://example.com/press/new-oven","kind":"press","item":true,"lastmod":"2026-11-20T00:00:00Z","from":"sitemap"}],"feeds":[{"url":"https://example.com/press/feed.xml","text":"Press releases"}],"sitemaps":["https://example.com/sitemap.xml"]}`)}},
				Errors:   []string{connectors.CodeInvalid, connectors.CodeRefused, connectors.CodeNotFound, connectors.CodeRateLimited, connectors.CodeUnavailable},
			},
			{
				ID: "feed", Title: "Read feed", Description: "Fetches an RSS or Atom feed and gives its entries (title, link, date, summary) in the feed's order.",
				Effect: connectors.EffectRead,
				Args: json.RawMessage(`{"type":"object","properties":{
  "url":{"type":"string","description":"The feed's address"}},"required":["url"]}`),
				Result: json.RawMessage(`{"type":"object","properties":{
  "url":{"type":"string","description":"The feed read"},
  "title":{"type":"string","description":"The feed's title"},
  "link":{"type":"string","description":"The site it belongs to"},
  "entries":{"type":"array","description":"Its entries","items":{"type":"object","properties":{
    "title":{"type":"string","description":"The entry's title"},
    "link":{"type":"string","description":"Its page"},
    "date":{"type":"string","description":"Its date, RFC 3339"},
    "summary":{"type":"string","description":"Its summary as text"}},"required":["title","link"]}}},"required":["url","entries"]}`),
				Examples: []connectors.Example{{Args: json.RawMessage(`{"url":"https://example.com/press/feed.xml"}`), Result: json.RawMessage(`{"url":"https://example.com/press/feed.xml","title":"Example Co press","entries":[{"title":"Example Co opens a second bakery line","link":"https://example.com/press/new-oven","date":"2026-11-20T09:00:00Z","summary":"The new line doubles output."}]}`)}},
				Errors:   []string{connectors.CodeInvalid, connectors.CodeRefused, connectors.CodeNotFound, connectors.CodeRateLimited, connectors.CodeUnavailable},
			},
			{
				ID: "check", Title: "Check web reading", Description: "Reports whether this server can read web pages.",
				Effect:   connectors.EffectRead,
				Args:     json.RawMessage(`{"type":"object","properties":{}}`),
				Result:   json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean","description":"Always true; otherwise an error"}},"required":["ok"]}`),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors:   []string{connectors.CodeUnavailable},
			},
		},
	}
}

// Type is web.fetch, which needs no connection.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{PagesRef}, Source: connectors.SourceBuiltin, NoConnection: true,
		Meta: connectors.Meta{Title: "Web fetcher", Description: "Axiom's own web reader: fetches public pages over HTTP(S) as AxiomResearch, honouring robots.txt and one request at a time per site, refusing private and reserved addresses, caching pages for a day, and reading the HTML or XML in a separate child process.", Tags: []string{"web", "fetch", "research"}},
	}
}

// Contribute registers the contract and the type.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, source, []connectors.Contract{Contract()}, []connectors.Type{Type()})
}
