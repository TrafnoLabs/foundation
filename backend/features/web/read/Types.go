// Package read turns what a web server sent (an HTML page, an RSS or Atom
// feed, a sitemap) into plain data (forge 63l-1, documentation Web.md). A
// page comes from a stranger and may be built to attack its reader, so a
// server reads it only in a child process (Child, as docx.ChildReader
// reads a Word document); Read is the same code in this process, for the
// child itself and for tests.
package read

import (
	"context"
	"encoding/json"
)

// Limits on what is read and what is given back.
const (
	// MaxInput is the most bytes the reader takes; the fetcher cuts pages
	// before this.
	MaxInput = 8 << 20
	// MaxText caps a page's text and Markdown, in bytes.
	MaxText = 256 << 10
	// MaxLinks caps a page's links.
	MaxLinks = 600
	// MaxJSONLD caps the structured data objects kept from a page.
	MaxJSONLD = 20
	// MaxNear caps the text kept beside a link.
	MaxNear = 300
	// MaxEntries caps a feed's entries and a sitemap's URLs.
	MaxEntries = 2000
)

// Kind is what the bytes are read as.
type Kind string

// The kinds the reader reads.
const (
	KindHTML    Kind = "html"
	KindFeed    Kind = "feed"
	KindSitemap Kind = "sitemap"
	// KindFragments is a JSON array of short HTML snippets (a forum's
	// posts, forge 63m-1), each read as its plain text and links.
	KindFragments Kind = "fragments"
)

// MaxFragments caps the snippets one fragments read takes.
const MaxFragments = 500

// Input is one thing to read: its kind, the URL it came from (to resolve
// relative links), its media type (for the character set) and its bytes.
type Input struct {
	Kind        Kind   `json:"kind"`
	URL         string `json:"url"`
	ContentType string `json:"contentType,omitempty"`
	Body        []byte `json:"body"`
}

// Output is what one Input reads as: one of Page, Feed or Sitemap.
type Output struct {
	Page    *Page    `json:"page,omitempty"`
	Feed    *Feed    `json:"feed,omitempty"`
	Sitemap *Sitemap `json:"sitemap,omitempty"`
	// Fragments are a fragments read's snippets, in order.
	Fragments []Fragment `json:"fragments,omitempty"`
}

// Fragment is one HTML snippet read: its plain text (paragraphs on their
// own lines) and the absolute links it holds, in order.
type Fragment struct {
	Text  string   `json:"text"`
	Links []string `json:"links,omitempty"`
}

// Page is an HTML page read.
type Page struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Lang        string `json:"lang,omitempty"`
	// Published and Modified are RFC 3339 times from the page's metadata,
	// when it gives them.
	Published string `json:"published,omitempty"`
	Modified  string `json:"modified,omitempty"`
	// Text is the page's main content as plain text, Markdown the same
	// with headings, lists and links.
	Text     string    `json:"text"`
	Markdown string    `json:"markdown"`
	Headings []Heading `json:"headings,omitempty"`
	Links    []Link    `json:"links,omitempty"`
	// Feeds are the RSS and Atom feeds the page names.
	Feeds []Link `json:"feeds,omitempty"`
	Meta  Meta   `json:"meta"`
	// Truncated says the text was cut at MaxText.
	Truncated bool `json:"truncated,omitempty"`
}

// Heading is one heading of a page's main content.
type Heading struct {
	Level int    `json:"level"`
	Text  string `json:"text"`
}

// Link is a link on a page: its absolute URL, its text, its rel and where
// on the page it is (nav, header, footer or main).
type Link struct {
	URL  string `json:"url"`
	Text string `json:"text,omitempty"`
	Rel  string `json:"rel,omitempty"`
	Area string `json:"area,omitempty"`
	// Near is the text beside a link to another site in the page's
	// content: that of the smallest block round it that says something
	// besides its links, such as a person's card on a team page (forge
	// 099-086); empty when that block is longer than MaxNear.
	Near string `json:"near,omitempty"`
}

// Meta is a page's metadata: its Open Graph properties and its JSON-LD
// objects of the kinds research uses, kept whole.
type Meta struct {
	OG     map[string]string `json:"og,omitempty"`
	JSONLD []json.RawMessage `json:"jsonLd,omitempty"`
}

// Feed is an RSS or Atom feed read.
type Feed struct {
	Title   string      `json:"title"`
	Link    string      `json:"link,omitempty"`
	Entries []FeedEntry `json:"entries"`
}

// FeedEntry is one entry of a feed; Date is RFC 3339 when it parses.
type FeedEntry struct {
	Title   string `json:"title"`
	Link    string `json:"link"`
	Date    string `json:"date,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// Sitemap is a sitemap read: its pages, or the sitemaps an index names.
type Sitemap struct {
	URLs     []SitemapURL `json:"urls,omitempty"`
	Sitemaps []string     `json:"sitemaps,omitempty"`
}

// SitemapURL is one page of a sitemap.
type SitemapURL struct {
	Loc     string `json:"loc"`
	LastMod string `json:"lastmod,omitempty"`
}

// Reader reads one Input: Child in a server, InProcess in tests.
type Reader func(ctx context.Context, in Input) (Output, error)
