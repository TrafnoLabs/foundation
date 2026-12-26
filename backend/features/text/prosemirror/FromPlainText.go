package prosemirror

import "strings"

// FromPlainText reads a plain text file into a document (forge 81a-3). A
// file whose lines are broken at a width, with an empty line between
// paragraphs, has its paragraphs joined again; else each line is a
// paragraph. Empty lines past the one between two paragraphs are kept as
// empty paragraphs, since a wider gap may mean something, and a form feed
// is a page break.
func FromPlainText(text string) Node {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n\n", "\f", "\n\f\n").Replace(text)
	lines := strings.Split(strings.TrimRight(text, "\n "), "\n")
	wrapped := isWrapped(lines)
	doc := Node{Type: "doc"}
	var para []string
	flush := func() {
		if len(para) > 0 {
			doc.Content = append(doc.Content, Node{Type: "paragraph", Content: []Node{{Type: "text", Text: strings.Join(para, " ")}}})
			para = nil
		}
	}
	gap := 0
	for _, l := range lines {
		if strings.ContainsRune(l, '\f') {
			flush()
			doc.Content = append(doc.Content, Node{Type: "pageBreak"})
			gap = 0
			continue
		}
		t := strings.TrimSpace(stripControls(strings.ReplaceAll(l, "\t", " ")))
		if t == "" {
			flush()
			gap++
			if gap > 1 || !wrapped {
				doc.Content = append(doc.Content, Node{Type: "paragraph"})
			}
			continue
		}
		gap = 0
		para = append(para, t)
		if !wrapped {
			flush()
		}
	}
	flush()
	if len(doc.Content) == 0 {
		doc.Content = []Node{{Type: "paragraph"}}
	}
	return doc
}

// isWrapped tells whether a file's lines were broken at a width: most
// lines that another follows directly are about as long as each other and
// none is long.
func isWrapped(lines []string) bool {
	followed, full, longest := 0, 0, 0
	for _, l := range lines {
		longest = max(longest, len([]rune(strings.TrimSpace(l))))
	}
	if longest > 100 {
		return false
	}
	for i := 0; i+1 < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "" || strings.TrimSpace(lines[i+1]) == "" {
			continue
		}
		followed++
		if len([]rune(strings.TrimSpace(lines[i])))*10 >= longest*7 {
			full++
		}
	}
	return followed > 0 && full*10 >= followed*8 && longest >= 40
}
