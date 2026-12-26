// Package manuscriptnodes is the writing app's graph nodes (forge 81a-1).
package manuscriptnodes

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/manuscript/imports"
)

const source = "manuscript"

// OutlineID is Book outline.
const OutlineID = "manuscript.outline"

// Contribute registers the nodes; deps returns what reading an import
// needs, once made.
func Contribute(reg *extensions.Registry, deps func() imports.Deps) {
	contributeImports(reg, deps)
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: OutlineID, Source: source, Order: 1400}, Title: "Book outline", Category: "Writing",
		Description: "Puts books' pages in reading order with their word counts: each part, chapter and scene with its depth, what is said about it, its own words and the total with what is under it. Totals are sums made here, never stored, and leave out whatever is marked as not in the printed book.",
		Example:     "Book outline of one book's id, its pages from a query over ancestors, and its msSection records",
		Tags:        []string{"book", "outline", "chapter", "scene", "word count", "writing", "novel"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.DataPin("books", "Books", "json", "The books' page ids"),
				cognition.DataPin("pages", "Pages", "json", "docsPage records: the books' own and all under them, outside the trash, with title, parent, rank, words and lastSavedAt"),
				cognition.DataPin("sections", "Sections", "json", "The books' msSection records"),
			},
			Out: []cognition.Pin{cognition.DataPin("outlines", "Outlines", "json", "One per book in the order given: {book, words, outside, counts: {part, chapter, scene, matter}, sections: [{id, title, parent, depth, kind, status, export, inBook, words, total, target, number, subpages, synopsis, pov, place, storyTime, storyRank, rank, savedAt}]}")},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var books []string
			var pages, sections []map[string]any
			for pin, to := range map[string]any{"books": &books, "pages": &pages, "sections": &sections} {
				raw, err := json.Marshal(in[pin])
				if err != nil {
					return nil, "", err
				}
				if err := json.Unmarshal(raw, to); err != nil {
					return nil, "", err
				}
			}
			raw, err := json.Marshal(manuscript.Outlines(books, pages, sections))
			if err != nil {
				return nil, "", err
			}
			var out any
			if err := json.Unmarshal(raw, &out); err != nil {
				return nil, "", err
			}
			return cognition.Values{"outlines": out}, "", nil
		},
	})
}
