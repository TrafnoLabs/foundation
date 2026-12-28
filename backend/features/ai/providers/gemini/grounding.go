package gemini

import (
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"google.golang.org/genai"
)

// Grounding with Google Search (forge 67d): what a reply rests on, from the
// response's grounding metadata.

// ground takes a response's (or a stream chunk's) metadata. A stream gives
// it whole with its last words, and may repeat it: later metadata replaces
// what it holds of earlier.
func ground(out *chatservice.ChatOutput, m *genai.GroundingMetadata) {
	g := out.Grounding
	if g == nil {
		g = &chatservice.Grounding{}
	}
	queries := slices.DeleteFunc(slices.Clone(m.WebSearchQueries), func(q string) bool { return strings.TrimSpace(q) == "" })
	g.Queries = max(g.Queries, len(queries))
	if m.SearchEntryPoint != nil && m.SearchEntryPoint.RenderedContent != "" {
		g.Suggestions = m.SearchEntryPoint.RenderedContent
	}
	at := make([]int, len(m.GroundingChunks)) // a chunk's source
	if len(m.GroundingChunks) > 0 {
		g.Sources, g.Marks = nil, nil
	}
	for i, c := range m.GroundingChunks {
		at[i] = -1
		if c == nil || c.Web == nil || c.Web.URI == "" {
			continue
		}
		at[i] = slices.IndexFunc(g.Sources, func(s chatservice.GroundingSource) bool { return s.URL == c.Web.URI })
		if at[i] < 0 {
			at[i] = len(g.Sources)
			title := c.Web.Title
			if title == "" {
				title = c.Web.URI
			}
			g.Sources = append(g.Sources, chatservice.GroundingSource{Title: title, URL: c.Web.URI})
		}
	}
	for _, s := range m.GroundingSupports {
		if s == nil || s.Segment == nil {
			continue
		}
		mark := chatservice.GroundingMark{End: int(s.Segment.EndIndex), Text: s.Segment.Text}
		for _, i := range s.GroundingChunkIndices {
			if int(i) < len(at) && i >= 0 && at[i] >= 0 && !slices.Contains(mark.Sources, at[i]) {
				mark.Sources = append(mark.Sources, at[i])
			}
		}
		if len(mark.Sources) > 0 {
			g.Marks = append(g.Marks, mark)
		}
	}
	if g.Queries > 0 || g.Suggestions != "" || len(g.Sources) > 0 {
		out.Grounding = g
	}
}

// place puts each mark after the words it is about, wherever the reply's
// parts put them, drops those outside the reply, and orders the rest.
func place(g *chatservice.Grounding, reply string) {
	if g == nil {
		return
	}
	for i, m := range g.Marks {
		if m.Text == "" || m.End > 0 && m.End <= len(reply) && strings.HasSuffix(reply[:m.End], m.Text) {
			continue
		}
		at := strings.Index(reply, m.Text)
		if at < 0 {
			at = -len(m.Text) // nowhere: dropped below
		}
		g.Marks[i].End = at + len(m.Text)
	}
	g.Marks = slices.DeleteFunc(g.Marks, func(m chatservice.GroundingMark) bool { return m.End <= 0 || m.End > len(reply) })
	slices.SortStableFunc(g.Marks, func(a, b chatservice.GroundingMark) int { return a.End - b.End })
}
