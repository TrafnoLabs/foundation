package library

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text"
)

// Quotes of a space's Library (forge 68t-1): a message may carry docQuote
// {source, title, text, headingPath, context, version}, where source is
// workbench:nexusLibrary/<space>?volume=<id>&path=<file> and text the
// passage as the quoter selected it. The passage itself is copied into the
// message, so every reader of the message reads it; nexus.quote finds it
// again in the file as it is now, for those who may read the file.

const (
	// MaxQuoteChars bounds a quote's passage
	MaxQuoteChars = 2000
	// QuoteScheme starts a Library quote's source
	QuoteScheme = "workbench:nexusLibrary/"
)

// Quote is a message's docQuote. One of a book shared in a channel (forge
// 81n-2) has a source of nexus/files' BookScheme and is opened by the
// reader, which finds its words again itself.
type Quote struct {
	Source      string   `json:"source"`
	Title       string   `json:"title,omitempty"`
	Text        string   `json:"text"`
	HeadingPath []string `json:"headingPath,omitempty"`
	Context     string   `json:"context,omitempty"`
	Version     string   `json:"version,omitempty"`
}

// QuoteSource is where a Library quote's source points.
type QuoteSource struct {
	Space, Volume, Path string
}

// ParseQuoteSource reads workbench:nexusLibrary/<space>?volume=…&path=….
func ParseQuoteSource(src string) (QuoteSource, bool) {
	if !strings.HasPrefix(src, QuoteScheme) {
		return QuoteSource{}, false
	}
	rest := strings.TrimPrefix(src, QuoteScheme)
	space, query, _ := strings.Cut(rest, "?")
	q, err := url.ParseQuery(query)
	if err != nil || !live.ValidToken(space) {
		return QuoteSource{}, false
	}
	s := QuoteSource{Space: space, Volume: q.Get("volume"), Path: strings.Trim(q.Get("path"), "/")}
	if !live.ValidToken(s.Volume) || s.Path == "" || strings.Contains(s.Path, "..") {
		return QuoteSource{}, false
	}
	return s, true
}

// QuoteSourceOf is the source link of a file of a space's Library.
func QuoteSourceOf(space, volume, file string) string {
	return QuoteScheme + space + "?" + url.Values{"volume": {volume}, "path": {strings.Trim(file, "/")}}.Encode()
}

// Located is nexus.quote's value.
type Located struct {
	Source string `json:"source"`
	Space  string `json:"space,omitempty"`
	Volume string `json:"volume,omitempty"`
	Path   string `json:"path,omitempty"`
	// Readable tells whether the caller may open the source; Refused why not
	Readable bool   `json:"readable"`
	Refused  string `json:"refused,omitempty"`
	// Found tells the passage is in the file as it is now; Changed that it
	// is not (Changed since quoted); Edited that it was found with words
	// changed
	Found   bool `json:"found"`
	Changed bool `json:"changed"`
	Edited  bool `json:"edited"`
	// Line is the line (from 1) the passage starts on; Passage the file's
	// Markdown there now
	Line        int      `json:"line,omitempty"`
	Passage     string   `json:"passage,omitempty"`
	HeadingPath []string `json:"headingPath"`
	// Warn is set when the channel named has readers who cannot open the
	// source (the composer's warning, open question 22)
	Warn string `json:"warn,omitempty"`
}

// Locate finds a quote in its file as p reads it now.
func Locate(ctx context.Context, d Deps, p features.Principal, q Quote) Located {
	out := Located{Source: q.Source, HeadingPath: []string{}}
	src, ok := ParseQuoteSource(q.Source)
	if !ok {
		out.Refused = "the quote's source is not a file of a space's library"
		return out
	}
	out.Space, out.Volume, out.Path = src.Space, src.Volume, src.Path
	f := File(ctx, d, p, src.Space, src.Volume, src.Path, true)
	if f.Refused != "" {
		out.Refused = f.Refused
		return out
	}
	out.Readable = true
	a := text.Resolve(f.Text, q.Text, q.HeadingPath, q.Context)
	if !a.Found {
		out.Changed = true
		return out
	}
	rs := []rune(f.Text)
	out.Found, out.Edited = true, a.Score < 1
	out.Passage = string(rs[a.Start:a.End])
	out.Line = 1 + strings.Count(string(rs[:a.Start]), "\n")
	out.HeadingPath = a.HeadingPath
	return out
}

// Warning is the composer's warning for quoting source in channel: set when
// the channel is not in the source's space, so some of its readers may not
// open the source (they still read the passage).
func Warning(ctx context.Context, d Deps, p features.Principal, source, channel string) string {
	src, ok := ParseQuoteSource(source)
	if !ok || channel == "" || !live.ValidToken(channel) {
		return ""
	}
	c, _, err := data.Get(features.ServiceArgs{Ctx: ctx, Principal: p}, d.Records, "nexusChannel", channel)
	if err != nil || c == nil {
		return ""
	}
	if s := str(c["space"]); s != src.Space {
		return "Some readers of this channel cannot open the quoted file: they will read the passage only"
	}
	return ""
}

// messageQuote reads a message's docQuote as p.
func messageQuote(ctx context.Context, d Deps, p features.Principal, message string) (Quote, string) {
	if !live.ValidToken(message) {
		return Quote{}, "there is no such message"
	}
	m, _, err := data.Get(features.ServiceArgs{Ctx: ctx, Principal: p}, d.Records, "nexusMessage", message)
	if err != nil || m == nil {
		return Quote{}, "there is no such message"
	}
	var q Quote
	if raw := m["docQuote"]; len(raw) == 0 || json.Unmarshal(raw, &q) != nil || q.Source == "" {
		return Quote{}, "the message quotes no document"
	}
	return q, ""
}

// ContributeQuotes registers nexus.quote.
func ContributeQuotes(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "nexus.quote", Source: "nexus"}, Title: "Where a quote is now",
		Description: "Finds a quoted passage of a space's library file again in the file as it is now (forge 68t-1), for whoever may read the file, guests included: {source, space, volume, path, readable, refused, found, changed, edited, line, passage, headingPath, warn}. Given message, the quote that message carries; else source (workbench:nexusLibrary/<space>?volume=…&path=…), text, headingPath and context. changed is Changed since quoted (the passage is no longer in the file); edited that it was found with words changed. Given channel, warn says when some of the channel's readers cannot open the source.",
		Params:      json.RawMessage(`{"type":"object","properties":{"message":{"type":"string","description":"A message whose docQuote is located"},"source":{"type":"string","description":"The quote's source link, when no message is named"},"text":{"type":"string","description":"The quoted passage"},"headingPath":{"type":"array","items":{"type":"string"},"description":"The headings the passage was under"},"context":{"type":"string","description":"Words near the passage when quoted"},"channel":{"type":"string","description":"The channel the quote is posted in, for warn"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"message":"1797000000000000003"}`)},
		Guests:      true,
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct {
				Message, Source, Text, Context, Channel string
				HeadingPath                             []string
			}
			_ = json.Unmarshal(f.Params(), &p)
			return poll(f, func(ctx context.Context) any {
				pr := f.Args().Principal
				q := Quote{Source: p.Source, Text: p.Text, HeadingPath: p.HeadingPath, Context: p.Context}
				if p.Message != "" {
					var why string
					if q, why = messageQuote(ctx, deps(), pr, p.Message); why != "" {
						return plain(Located{Refused: why, HeadingPath: []string{}})
					}
				}
				if q.Source == "" {
					return plain(Located{HeadingPath: []string{}})
				}
				out := Locate(ctx, deps(), pr, q)
				out.Warn = Warning(ctx, deps(), pr, q.Source, p.Channel)
				return plain(out)
			})
		},
	})
}

// plain is a value as JSON reads it, so graphs (a prefab's logic) read its
// fields by their JSON names.
func plain(v any) any {
	raw, _ := json.Marshal(v)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}
