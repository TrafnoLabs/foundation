package search

import (
	"context"
	"fmt"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
)

// SourcePages is the most pages one retrieval takes from the web.
const SourcePages = 8

// ContributeSource registers the web retrieval source (forge 67c): searched
// only by a retrieval that names it, as RAG Search's Web switch and a model
// node's Retrieval group do. Its query is the retrieval's, cut to what a
// search takes; a chat mode that may not search finds nothing, and any
// other refusal is said to the person (retrieval.Told).
func ContributeSource(reg *extensions.Registry, deps func() Deps) {
	retrieval.Sources.Register(reg, retrieval.Source{
		Descriptor: extensions.Descriptor{ID: SourceID, Source: source, Order: 60},
		Title:      "Web", Axis: retrieval.AxisLibrary, Optional: true,
		KeywordSearch: func(ctx context.Context, query string, k int, _ retrieval.Filter) ([]retrieval.Segment, error) {
			p, meta, ok := features.CallFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("a web search needs a principal")
			}
			args := features.ServiceArgs{Ctx: ctx, Principal: p, Meta: meta}
			r, e := Search(args, deps(), "", Args{Query: Words(query), Limit: min(k, SourcePages), Contents: ContentsHighlights})
			switch {
			case e == errMode:
				return nil, nil
			case e != nil:
				return nil, &retrieval.Told{Text: "The web was not searched: " + e.Message + "."}
			}
			out := make([]retrieval.Segment, 0, len(r.Results))
			for _, page := range r.Results {
				out = append(out, segmentOf(page))
			}
			return out, nil
		},
	})
}

// Words is a message as a search's query: one line, cut between words to
// the longest query a search takes.
func Words(text string) string {
	q := strings.Join(strings.Fields(text), " ")
	if len(q) <= MaxQuery {
		return q
	}
	q = q[:MaxQuery]
	if i := strings.LastIndexByte(q, ' '); i > MaxQuery/2 {
		return q[:i]
	}
	return strings.ToValidUTF8(q, "")
}

// passageOf is what a page is cited for: its matching passages, else its
// text or snippet, cut to 2 KB.
func passageOf(p Result) string {
	passage := p.Snippet
	if len(p.Highlights) > 0 {
		passage = strings.Join(p.Highlights, "\n…\n")
	} else if p.Text != "" {
		passage = p.Text
	}
	return clip(passage, 2<<10)
}

// segmentOf is a page as a citable segment: its address is its key and
// link, and its title names the site and the day.
func segmentOf(p Result) retrieval.Segment {
	label := p.Site
	if d := dateOf(p.Published); d != "" {
		label += ", " + d
	}
	return retrieval.Segment{SourceID: SourceID, ID: p.URL, Key: p.URL, Title: fmt.Sprintf("%s (%s)", p.Title, label),
		Text: p.Title + "\n\n" + passageOf(p), Class: dataclass.Public, Location: retrieval.Location{Link: p.URL}}
}
