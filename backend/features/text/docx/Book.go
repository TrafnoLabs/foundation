package docx

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// Book is a whole book for WriteBook (forge 81d-1): what stands before its
// text, and its parts, chapters and scenes in the order they are read.
type Book struct {
	Title    string
	Byline   string // the author's name as it is printed
	Sections []BookSection

	// Standard is standard manuscript format, as agents and editors ask for
	// it (after William Shunn's guide): a title page with Contact and Words,
	// the text double spaced in 12 points with its first lines indented, a
	// running Header with the page's number, and End after the last scene.
	// Otherwise the book is set to be read.
	Standard bool
	Contact  []string // the author's name and how to reach them, a line each
	Words    string   // such as "about 91,000 words"
	Header   string   // such as "Slaughter / SILVERTIDE"
	End      string   // such as "END"
	Font     string   // Times New Roman when empty

	Image func(src string) ([]byte, string, bool) // as Options.Image
	Now   time.Time
}

// BookSection is one page of a book.
type BookSection struct {
	ID string // kept as a bookmark around its text, so the file can be matched with the book again
	// Heading is its title as printed, a line each, at Level (1 to 3); a
	// section without one follows the text before it after a mark.
	Heading []string
	Level   int
	NewPage bool
	Doc     prosemirror.Node // suggestions in it are left out
}

// bookmarkOf is a section's bookmark: a letter first and at most 40
// letters, digits and underscores, as Word asks.
func bookmarkOf(id string) string {
	name := "axiom_" + strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '_'
	}, id)
	return name[:min(len(name), 40)]
}

// WriteBook writes a book as one Word document.
func WriteBook(b Book) (Written, error) {
	w := newWriter(Options{Title: b.Title, Author: b.Byline, Image: b.Image, Now: b.Now})
	var body strings.Builder
	line := func(style, text string) {
		w.paragraph(&body, []prosemirror.Node{{Type: "text", Text: text}}, style, "", blockCtx{})
	}
	if b.Standard {
		w.titlePage(&body, b)
	} else {
		line("BookTitle", b.Title)
		if b.Byline != "" {
			line("Byline", b.Byline)
		}
	}
	mark := "* * *"
	if b.Standard {
		mark = "#"
	}
	text, first := false, true // whether there is text since the last heading, and whether nothing stands before
	for i, s := range b.Sections {
		blocks := trimBlank(plainInk(prosemirror.RejectSuggestions(s.Doc)).Content)
		if len(s.Heading) > 0 {
			style := fmt.Sprintf("Heading%d", min(max(s.Level, 1), 3))
			// the text's own first page is new already
			w.heading(&body, style, s.Heading, s.NewPage && !(first && b.Standard))
			text = false
		} else if text && len(blocks) > 0 {
			line("SceneBreak", mark)
		}
		first = false
		if len(blocks) == 0 {
			continue
		}
		fmt.Fprintf(&body, `<w:bookmarkStart w:id="%d" w:name="%s"/>`, i+1, bookmarkOf(s.ID))
		for _, n := range blocks {
			w.block(&body, deeper(n), blockCtx{})
		}
		fmt.Fprintf(&body, `<w:bookmarkEnd w:id="%d"/>`, i+1)
		text = true
	}
	if b.End != "" {
		line("SceneBreak", b.End)
	}
	if !b.Standard {
		body.WriteString(w.section(map[string]any{"footer": map[string]any{"type": "doc", "content": []any{
			map[string]any{"type": "paragraph", "attrs": map[string]any{"textAlign": "center"}, "content": []any{map[string]any{"type": "pageNumber"}}}}}}))
		return w.pack(body.String(), readingStyles)
	}
	id := w.rel("header", "header.xml", false)
	w.parts["header.xml"] = xmlHead + `<w:hdr ` + ns + `><w:p><w:pPr><w:pStyle w:val="Header"/></w:pPr><w:r><w:t xml:space="preserve">` + esc(b.Header) + ` / </w:t></w:r><w:fldSimple w:instr=" PAGE "><w:r><w:t>1</w:t></w:r></w:fldSimple></w:p></w:hdr>`
	body.WriteString(`<w:sectPr><w:headerReference w:type="default" r:id="` + id + `"/>` + letterPage + `<w:pgNumType w:start="1"/></w:sectPr>`)
	font := b.Font
	if font == "" {
		font = "Times New Roman"
	}
	return w.pack(body.String(), strings.ReplaceAll(manuscriptStyles, "FONT", esc(font)))
}

// letterPage is a letter page with an inch around it.
const letterPage = `<w:pgSz w:w="12240" w:h="15840"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/>`

// titlePage is a section of its own, without a header and not counted.
func (w *writer) titlePage(body *strings.Builder, b Book) {
	contact := b.Contact
	if len(contact) == 0 {
		contact = []string{""}
	}
	for i, l := range contact {
		if i == 0 && b.Words != "" {
			l += "\t" + b.Words // across from the name
		}
		w.paragraph(body, []prosemirror.Node{{Type: "text", Text: l}}, "Contact", "", blockCtx{})
	}
	w.paragraph(body, []prosemirror.Node{{Type: "text", Text: b.Title}}, "BookTitle", "", blockCtx{})
	if b.Byline != "" {
		w.paragraph(body, []prosemirror.Node{{Type: "text", Text: "by " + b.Byline}}, "Byline", "", blockCtx{})
	}
	body.WriteString(`<w:p><w:pPr><w:pStyle w:val="Contact"/><w:sectPr>` + letterPage + `</w:sectPr></w:pPr></w:p>`)
}

func (w *writer) heading(body *strings.Builder, style string, lines []string, newPage bool) {
	if style != "Heading3" {
		// the room above is a tall empty line: Word and LibreOffice drop a
		// heading's own space at the top of a page
		body.WriteString(`<w:p><w:pPr><w:pStyle w:val="ChapterTop"/>`)
		if newPage {
			body.WriteString(`<w:pageBreakBefore/>`)
		}
		body.WriteString(`</w:pPr></w:p>`)
	}
	body.WriteString(`<w:p><w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>`)
	for i, l := range lines {
		if i > 0 {
			body.WriteString(`<w:r><w:br/></w:r>`)
		}
		w.text(body, prosemirror.Node{Type: "text"}, l)
	}
	body.WriteString(`</w:p>`)
}

// deeper moves a heading inside a section's text below the book's own.
func deeper(n prosemirror.Node) prosemirror.Node {
	if n.Type != "heading" && n.Type != "title" {
		return n
	}
	attrs := map[string]any{}
	for k, v := range n.Attrs {
		attrs[k] = v
	}
	attrs["level"] = min(max(attrInt(n, "level", 1), 1)+3, 6)
	return prosemirror.Node{Type: "heading", Attrs: attrs, Content: n.Content}
}

// trimBlank is blocks without the empty paragraphs around them.
func trimBlank(blocks []prosemirror.Node) []prosemirror.Node {
	blank := func(n prosemirror.Node) bool {
		return n.Type == "pageBreak" || n.Type == "paragraph" && len(n.Content) == 0
	}
	for len(blocks) > 0 && blank(blocks[0]) {
		blocks = blocks[1:]
	}
	for len(blocks) > 0 && blank(blocks[len(blocks)-1]) {
		blocks = blocks[:len(blocks)-1]
	}
	return blocks
}

// plainInk is a document in black on white: an author's coloring and
// highlighting are notes to themselves.
func plainInk(n prosemirror.Node) prosemirror.Node {
	if len(n.Marks) > 0 {
		n.Marks = slices.DeleteFunc(slices.Clone(n.Marks), func(m prosemirror.Mark) bool {
			return m.Type == "highlight" || m.Type == "textStyle"
		})
	}
	if len(n.Content) > 0 {
		kids := make([]prosemirror.Node, len(n.Content))
		for i, k := range n.Content {
			kids[i] = plainInk(k)
		}
		n.Content = kids
	}
	return n
}

const stylesHead = xmlHead + `<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">`

// The styles both looks need for what a text may hold.
const sharedStyles = `<w:style w:type="paragraph" w:styleId="Code"><w:name w:val="Code"/><w:basedOn w:val="Normal"/><w:pPr><w:ind w:firstLine="0"/></w:pPr><w:rPr><w:rFonts w:ascii="Courier New" w:hAnsi="Courier New" w:cs="Courier New"/></w:rPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="ListParagraph"><w:name w:val="List Paragraph"/><w:basedOn w:val="Normal"/><w:pPr><w:ind w:left="720" w:firstLine="0"/></w:pPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="FootnoteText"><w:name w:val="footnote text"/><w:basedOn w:val="Normal"/><w:pPr><w:ind w:firstLine="0"/></w:pPr></w:style>` +
	`<w:style w:type="character" w:styleId="FootnoteReference"><w:name w:val="footnote reference"/><w:rPr><w:vertAlign w:val="superscript"/></w:rPr></w:style>` +
	`<w:style w:type="character" w:styleId="Hyperlink"><w:name w:val="Hyperlink"/></w:style>` +
	`<w:style w:type="table" w:styleId="TableGrid"><w:name w:val="Table Grid"/></w:style></w:styles>`

func bookStyle(id, name, ppr, rpr string) string {
	return `<w:style w:type="paragraph" w:styleId="` + id + `"><w:name w:val="` + name + `"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:pPr>` + ppr + `</w:pPr><w:rPr>` + rpr + `</w:rPr></w:style>`
}

// chapterTop is an empty line as tall as the room above a chapter.
func chapterTop(height int) string {
	return bookStyle("ChapterTop", "Chapter top", fmt.Sprintf(`<w:keepNext/><w:spacing w:before="0" w:after="0" w:line="%d" w:lineRule="exact"/><w:ind w:firstLine="0"/>`, height), ``)
}

func innerHeadings(ppr, rpr string) string {
	var b strings.Builder
	for i := 4; i <= 6; i++ {
		b.WriteString(bookStyle(fmt.Sprintf("Heading%d", i), fmt.Sprintf("heading %d", i), `<w:keepNext/>`+ppr+fmt.Sprintf(`<w:outlineLvl w:val="%d"/>`, i-1), rpr))
	}
	return b.String()
}

// manuscriptStyles are standard manuscript format's. Lengths are in
// twentieths of a point: a chapter starts a third down its page, and the
// title half way down its own.
var manuscriptStyles = func() string {
	const single = `<w:spacing w:before="%d" w:after="0" w:line="240" w:lineRule="auto"/>`
	heading := func(id int, before int) string {
		return bookStyle(fmt.Sprintf("Heading%d", id), fmt.Sprintf("heading %d", id),
			`<w:keepNext/>`+fmt.Sprintf(`<w:spacing w:before="%d" w:after="480"/>`, before)+`<w:ind w:firstLine="0"/><w:jc w:val="center"/>`+fmt.Sprintf(`<w:outlineLvl w:val="%d"/>`, id-1), ``)
	}
	return stylesHead +
		`<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="FONT" w:hAnsi="FONT" w:cs="FONT" w:eastAsia="FONT"/><w:sz w:val="24"/><w:szCs w:val="24"/></w:rPr></w:rPrDefault><w:pPrDefault/></w:docDefaults>` +
		`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:pPr><w:widowControl w:val="0"/><w:spacing w:before="0" w:after="0" w:line="480" w:lineRule="auto"/><w:ind w:firstLine="720"/></w:pPr></w:style>` +
		heading(1, 0) + heading(2, 0) + heading(3, 480) + chapterTop(3600) + innerHeadings(`<w:ind w:firstLine="0"/>`, ``) +
		bookStyle("Contact", "Contact", `<w:tabs><w:tab w:val="right" w:pos="9360"/></w:tabs>`+fmt.Sprintf(single, 0)+`<w:ind w:firstLine="0"/>`, ``) +
		bookStyle("BookTitle", "Book title", fmt.Sprintf(single, 4800)+`<w:ind w:firstLine="0"/><w:jc w:val="center"/>`, ``) +
		bookStyle("Byline", "Byline", fmt.Sprintf(single, 240)+`<w:ind w:firstLine="0"/><w:jc w:val="center"/>`, ``) +
		bookStyle("Header", "header", fmt.Sprintf(single, 0)+`<w:ind w:firstLine="0"/><w:jc w:val="right"/>`, ``) +
		bookStyle("SceneBreak", "Scene break", `<w:ind w:firstLine="0"/><w:jc w:val="center"/>`, ``) +
		bookStyle("Quote", "Quote", `<w:ind w:left="720" w:right="720" w:firstLine="0"/>`, ``) + sharedStyles
}()

// readingStyles set a book to be read.
var readingStyles = func() string {
	heading := func(id, before, size int) string {
		return bookStyle(fmt.Sprintf("Heading%d", id), fmt.Sprintf("heading %d", id),
			`<w:keepNext/>`+fmt.Sprintf(`<w:spacing w:before="%d" w:after="480"/>`, before)+`<w:ind w:firstLine="0"/><w:jc w:val="center"/>`+fmt.Sprintf(`<w:outlineLvl w:val="%d"/>`, id-1), fmt.Sprintf(`<w:sz w:val="%d"/>`, size))
	}
	return stylesHead +
		`<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Georgia" w:hAnsi="Georgia" w:cs="Georgia"/><w:sz w:val="23"/></w:rPr></w:rPrDefault><w:pPrDefault/></w:docDefaults>` +
		`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:pPr><w:spacing w:before="0" w:after="0" w:line="324" w:lineRule="auto"/><w:ind w:firstLine="400"/></w:pPr></w:style>` +
		heading(1, 0, 36) + heading(2, 0, 32) + heading(3, 480, 26) + chapterTop(1800) + innerHeadings(`<w:spacing w:before="240" w:after="80"/><w:ind w:firstLine="0"/>`, `<w:b/>`) +
		bookStyle("BookTitle", "Book title", `<w:spacing w:before="4800" w:after="240"/><w:ind w:firstLine="0"/><w:jc w:val="center"/>`, `<w:sz w:val="56"/>`) +
		bookStyle("Byline", "Byline", `<w:ind w:firstLine="0"/><w:jc w:val="center"/>`, `<w:sz w:val="28"/>`) +
		bookStyle("SceneBreak", "Scene break", `<w:spacing w:before="240" w:after="240"/><w:ind w:firstLine="0"/><w:jc w:val="center"/>`, ``) +
		bookStyle("Quote", "Quote", `<w:spacing w:before="160" w:after="160"/><w:ind w:left="567" w:right="567" w:firstLine="0"/>`, ``) + sharedStyles
}()
