package companion

import (
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	docstools "github.com/SgtFlame/foundation/backend/features/docs/tools"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
)

// Near finds what of a writing project's pages is near some words in
// meaning, for a person who looks for a passage (forge 81a-8), leaving the
// files except out. False when the words could not be compared by meaning:
// what the index then finds by words alone is no answer to that.
func Near(d docstools.Deps, args features.ServiceArgs, project, words string, except []string) ([]story.Near, bool) {
	if d.Retrieval == nil {
		return nil, false
	}
	resp := d.Retrieval.Retrieve(retrievalservice.RetrieveArgs{ServiceArgs: args, Query: words, LexicalSemantic: 5, TopK: 30, Apart: true,
		Sources: []string{"library"}, ExceptPaths: except, Fiction: fiction.Rule{Only: project}})
	if resp.Common.Code >= 300 || resp.VectorSkipped {
		return nil, false
	}
	var out []story.Near
	for _, s := range resp.Segments {
		if page, ok := docstools.PageOf(s.Location.Path); ok {
			out = append(out, story.Near{Page: page, Text: s.Text})
		}
	}
	return out, true
}

// Closest is which of some paragraphs are nearest to words in meaning, best
// first (forge 81a-8): the index finds the stretch of a book something is in,
// which is hundreds of words, and this the paragraph.
func Closest(embed embedservice.Service, args features.ServiceArgs, words string, texts []string) ([]int, bool) {
	if embed == nil {
		return nil, false
	}
	items := make([]embedservice.RankItem, 0, min(len(texts), embedservice.MaxRankItems))
	for i, t := range texts[:cap(items)] {
		items = append(items, embedservice.RankItem{ID: strconv.Itoa(i), Text: t})
	}
	resp := embed.Rank(embedservice.RankArgs{ServiceArgs: args, Query: words, Items: items, Limit: 15})
	if resp.Common.Code >= 300 {
		return nil, false
	}
	out := make([]int, 0, len(resp.Matches))
	for _, m := range resp.Matches {
		if i, err := strconv.Atoi(m.ID); err == nil && i >= 0 && i < len(texts) {
			out = append(out, i)
		}
	}
	return out, true
}
