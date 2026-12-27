package prosemirror

import (
	"slices"
	"strings"
)

// TextBlock is a paragraph, heading or other block with text of its own.
type TextBlock struct {
	Path []int  // to it, from the document
	Text string // as it reads with every suggestion rejected, an inline atom as U+FFFC
}

// TextBlocks are a document's, in its order.
func TextBlocks(doc Node) []TextBlock {
	var out []TextBlock
	var walk func(n Node, path []int)
	walk = func(n Node, path []int) {
		if isTextblock(n) {
			out = append(out, TextBlock{Path: slices.Clone(path), Text: visibleText(n)})
			return
		}
		for i, c := range n.Content {
			walk(c, append(path, i))
		}
	}
	walk(doc, nil)
	return out
}

// ReplaceText is doc with the text from from to to of a text block, as
// TextBlocks has it, replaced. The new text has the marks of the first it
// replaces, everything around it stays, and so does text only suggested
// there. False when there is no such text, or an inline atom in it.
func ReplaceText(doc Node, block TextBlock, from, to int, replace string) (Node, bool) {
	if from < 0 || to > len(block.Text) || from >= to || strings.Contains(block.Text[from:to], object) {
		return doc, false
	}
	n := doc
	for _, i := range block.Path {
		if i >= len(n.Content) {
			return doc, false
		}
		n = n.Content[i]
	}
	if !isTextblock(n) || visibleText(n) != block.Text {
		return doc, false
	}
	return at(doc, block.Path, func(block Node) Node {
		var out []Node
		v, put := 0, false
		for _, c := range block.Content {
			if c.Type != "text" {
				v += len(object)
				out = append(out, c)
				continue
			}
			if hasMark(c.Marks, MarkInsertion) {
				out = append(out, c)
				continue
			}
			a, b := v, v+len(c.Text)
			v = b
			lo, hi := max(a, from), min(b, to)
			if lo >= hi {
				out = append(out, c)
				continue
			}
			text := c.Text[:lo-a]
			if !put {
				text, put = text+replace, true
			}
			if c.Text = text + c.Text[hi-a:]; c.Text != "" {
				out = append(out, c)
			}
		}
		block.Content = joinText(out)
		return block
	}), true
}
