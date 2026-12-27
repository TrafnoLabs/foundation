package docs

import (
	"maps"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/text"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// FromAI is what one save changed about text a model wrote (forge 81d-1).
// Accepting a suggestion takes its marks away, and with them whose it was,
// so it is told from the document before the save and after it.
type FromAI struct {
	At   int64       `json:"at"`   // when it was saved, in milliseconds: an older one never undoes a newer
	Took []TakenText `json:"took"` // suggestions accepted
	Back []string    `json:"back"` // suggestions that wait again, such as after an undo
}

// TakenText is one suggestion that became the page's own text.
type TakenText struct {
	ID    string `json:"id"`
	Words int    `json:"words"`
}

// aiSuggestion tells whether a suggestion was made by a model: in a chat
// round or a graph's run (docstools.SuggestedBy), or by an agent.
func aiSuggestion(id, author string) bool {
	return strings.HasPrefix(id, "round-") || strings.HasPrefix(id, "run-") || strings.HasPrefix(author, "agent:")
}

// suggested are the texts models suggest adding to a document, a text for
// each stretch of a paragraph, by suggestion.
func suggested(doc prosemirror.Node) map[string][]string {
	out := map[string][]string{}
	var walk func(n prosemirror.Node)
	walk = func(n prosemirror.Node) {
		last := ""
		for _, c := range n.Content {
			id := ""
			if c.Type == "text" {
				for _, m := range c.Marks {
					if m.Type != prosemirror.MarkInsertion {
						continue
					}
					sid, _ := m.Attrs["id"].(string)
					author, _ := m.Attrs["author"].(string)
					if sid != "" && aiSuggestion(sid, author) {
						id = sid
					}
				}
			}
			switch {
			case id != "" && id == last: // formatted within
				out[id][len(out[id])-1] += c.Text
			case id != "":
				out[id] = append(out[id], c.Text)
			}
			last = id
			walk(c)
		}
	}
	walk(doc)
	return out
}

// ChangedFromAI compares a page's document before a save with it after: nil
// when nothing changed about what models suggested. A suggestion that is
// gone was accepted as far as its text now stands in the page more often
// than before; otherwise it was turned down.
func ChangedFromAI(was, now []byte) *FromAI {
	if !strings.Contains(string(was), prosemirror.MarkInsertion) && !strings.Contains(string(now), prosemirror.MarkInsertion) {
		return nil
	}
	before, err := prosemirror.Parse(was)
	if err != nil {
		return nil
	}
	after, err := prosemirror.Parse(now)
	if err != nil {
		return nil
	}
	old, new := suggested(before), suggested(after)
	c := &FromAI{Took: []TakenText{}, Back: []string{}}
	stood, stands := prosemirror.PlainText(before), prosemirror.PlainText(after)
	for _, id := range slices.Sorted(maps.Keys(old)) {
		if new[id] != nil {
			continue
		}
		words := 0
		for _, t := range old[id] {
			if t = strings.TrimSpace(t); t != "" && strings.Count(stands, t) > strings.Count(stood, t) {
				words += text.CountWords(t)
			}
		}
		if words > 0 {
			c.Took = append(c.Took, TakenText{ID: id, Words: words})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(new)) {
		if old[id] == nil {
			c.Back = append(c.Back, id)
		}
	}
	if len(c.Took)+len(c.Back) == 0 {
		return nil
	}
	return c
}
