package docs

import (
	"strings"

	"github.com/SgtFlame/foundation/backend/features/text"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// Words is how many words a document's own text holds: suggestions nobody
// has accepted are left out, and so is what is not its text, such as a
// picture's description or a linked page's title (forge 81a-1).
func Words(doc prosemirror.Node) int {
	var b strings.Builder
	var walk func(prosemirror.Node)
	walk = func(n prosemirror.Node) {
		if n.Type == "text" {
			b.WriteString(n.Text)
			return
		}
		for _, c := range n.Content {
			walk(c)
		}
		if n.Type != "chip" {
			b.WriteByte(' ')
		}
	}
	walk(prosemirror.RejectSuggestions(doc))
	return text.CountWords(b.String())
}
