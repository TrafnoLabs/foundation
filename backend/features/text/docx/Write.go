package docx

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// Options are what Write takes beside the document.
type Options struct {
	Title    string
	Author   string
	Comments []Comment // anchored to the first place their quote is found
	// Image gives the bytes and content type of an image whose src is not
	// a data URL (a page's file); nil, or false back, drops it with a
	// warning.
	Image func(src string) ([]byte, string, bool)
	Now   time.Time // the core properties' times; time.Now() when zero
}

// Written is a Word document written and what it could not hold.
type Written struct {
	Bytes    []byte
	Warnings []string
}

type writer struct {
	opts      Options
	rels      []string // the main part's relationships after the fixed ones
	media     map[string][]byte
	mediaType map[string]string
	footnotes []string
	nums      []bool // a num per list, true when ordered
	comments  []Comment
	placed    map[int]bool // comments whose quote was placed
	warned    map[string]bool
	warnings  []string
	parts     map[string]string // header and footer parts by file name
	imageID   int
	trackID   int
}

func (w *writer) warn(format string, a ...any) {
	s := fmt.Sprintf(format, a...)
	if !w.warned[s] {
		w.warned[s] = true
		w.warnings = append(w.warnings, s)
	}
}

// rel adds a relationship of the main part and returns its id.
func (w *writer) rel(typ, target string, external bool) string {
	id := fmt.Sprintf("rId%d", 10+len(w.rels))
	mode := ""
	if external {
		mode = ` TargetMode="External"`
	}
	w.rels = append(w.rels, fmt.Sprintf(`<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/%s" Target="%s"%s/>`, id, typ, esc(target), mode))
	return id
}

// Write writes a document file ({format: 1, doc}, or a bare doc) as a
// Word document.
func Write(file []byte, opts Options) (Written, error) {
	doc, err := prosemirror.Parse(file)
	if err != nil {
		return Written{}, err
	}
	w := newWriter(opts)
	var body strings.Builder
	for _, n := range doc.Content {
		w.block(&body, n, blockCtx{})
	}
	body.WriteString(w.section(doc.Attrs))
	return w.pack(body.String(), stylesXML)
}

func newWriter(opts Options) *writer {
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	return &writer{opts: opts, media: map[string][]byte{}, mediaType: map[string]string{}, comments: opts.Comments, placed: map[int]bool{}, warned: map[string]bool{}, parts: map[string]string{}}
}

// pack puts the document together around its body, in the styles given.
func (w *writer) pack(body, styles string) (Written, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	put := func(name, content string) error {
		f, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = f.Write([]byte(content))
		return err
	}
	files := map[string]string{
		"[Content_Types].xml":          w.contentTypes(),
		"_rels/.rels":                  rootRels,
		"docProps/core.xml":            w.core(),
		"word/document.xml":            xmlHead + `<w:document ` + ns + `><w:body>` + body + `</w:body></w:document>`,
		"word/styles.xml":              styles,
		"word/numbering.xml":           w.numbering(),
		"word/footnotes.xml":           w.footnotesXML(),
		"word/comments.xml":            w.commentsXML(),
		"word/settings.xml":            settingsXML,
		"word/_rels/document.xml.rels": w.documentRels(),
	}
	for name, content := range w.parts {
		files["word/"+name] = content
	}
	// [Content_Types].xml first, as Word expects
	order := []string{"[Content_Types].xml", "_rels/.rels", "docProps/core.xml", "word/document.xml", "word/_rels/document.xml.rels", "word/styles.xml", "word/numbering.xml", "word/footnotes.xml", "word/comments.xml", "word/settings.xml"}
	for name := range w.parts {
		order = append(order, "word/"+name)
	}
	for _, name := range order {
		if err := put(name, files[name]); err != nil {
			return Written{}, err
		}
	}
	for name, b := range w.media {
		f, err := z.Create("word/media/" + name)
		if err != nil {
			return Written{}, err
		}
		if _, err := f.Write(b); err != nil {
			return Written{}, err
		}
	}
	if err := z.Close(); err != nil {
		return Written{}, err
	}
	for i, c := range w.comments {
		if c.Quote != "" && !w.placed[i] {
			w.warn("a comment's quoted text was not found; it is on the document's start")
		}
	}
	return Written{Bytes: buf.Bytes(), Warnings: w.warnings}, nil
}

const xmlHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

const ns = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"`

func esc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(stripControl(s)))
	return b.String()
}

// stripControl drops characters XML 1.0 cannot hold.
func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r != 0xFFFE && r != 0xFFFF {
			return r
		}
		return -1
	}, s)
}

type blockCtx struct {
	style  string // a paragraph style for every paragraph (Quote, Code)
	num    int    // the list's num id, 0 for none
	level  int
	prefix string // a task item's box
}

func attrString(n prosemirror.Node, k string) string {
	if v, ok := n.Attrs[k]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

func attrInt(n prosemirror.Node, k string, def int) int {
	switch v := n.Attrs[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return def
}

// block writes one block node.
func (w *writer) block(b *strings.Builder, n prosemirror.Node, c blockCtx) {
	switch n.Type {
	case "paragraph":
		w.paragraph(b, n.Content, c.style, attrString(n, "textAlign"), c)
	case "heading", "title":
		level := attrInt(n, "level", 1)
		if level < 1 || level > 6 {
			level = 1
		}
		w.paragraph(b, n.Content, fmt.Sprintf("Heading%d", level), attrString(n, "textAlign"), blockCtx{})
	case "blockquote":
		for _, k := range n.Content {
			w.block(b, k, blockCtx{style: "Quote", num: c.num, level: c.level})
		}
	case "codeBlock", "code_block":
		text := ""
		for _, k := range n.Content {
			text += k.Text
		}
		for _, line := range strings.Split(text, "\n") {
			w.paragraph(b, []prosemirror.Node{{Type: "text", Text: line}}, "Code", "", blockCtx{})
		}
	case "bulletList", "bullet_list", "orderedList", "ordered_list", "taskList":
		ordered := n.Type == "orderedList" || n.Type == "ordered_list"
		num := c.num
		level := 0
		if num != 0 {
			level = c.level + 1
		}
		if num == 0 || ordered != w.nums[num-1] {
			w.nums = append(w.nums, ordered)
			num = len(w.nums)
		}
		for _, item := range n.Content {
			prefix := ""
			if n.Type == "taskList" {
				prefix = "☐ "
				if v, _ := item.Attrs["checked"].(bool); v {
					prefix = "☑ "
				}
			}
			first := true
			for _, k := range item.Content {
				switch k.Type {
				case "bulletList", "bullet_list", "orderedList", "ordered_list", "taskList":
					w.block(b, k, blockCtx{num: num, level: level})
				default:
					if first {
						w.block(b, k, blockCtx{style: c.style, num: num, level: level, prefix: prefix})
						first = false
					} else {
						w.block(b, k, blockCtx{style: c.style})
					}
				}
			}
		}
	case "table":
		w.table(b, n)
	case prosemirror.BoundTable, prosemirror.BoundFigure:
		for _, k := range prosemirror.BoundBlocks(n) {
			w.block(b, k, c)
		}
	case "image":
		w.paragraph(b, []prosemirror.Node{n}, "", "", blockCtx{})
		if caption, _ := n.Attrs["caption"].(string); caption != "" {
			w.paragraph(b, []prosemirror.Node{{Type: "text", Text: caption, Marks: []prosemirror.Mark{{Type: "italic"}}}}, "", "", blockCtx{})
		}
	case "horizontalRule", "horizontal_rule":
		b.WriteString(`<w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="auto"/></w:pBdr></w:pPr></w:p>`)
	case "pageBreak", "sectionBreak":
		b.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
	case "mathBlock", "math_display", "blockMath":
		w.warn("equations were written as their LaTeX")
		w.paragraph(b, []prosemirror.Node{{Type: "text", Text: attrString(n, "latex")}}, "Code", "", blockCtx{})
	case "tableOfContents":
		w.warn("the table of contents was left out")
	case "callout", "toggle", "toggleTitle", "columns", "column", "poem":
		for _, k := range n.Content {
			w.block(b, k, c)
		}
	case "pageLink", "fileBlock", "embed":
		label := attrString(n, "title")
		if label == "" {
			label = attrString(n, "name")
		}
		if label == "" {
			label = attrString(n, "url")
		}
		w.paragraph(b, []prosemirror.Node{{Type: "text", Text: label}}, c.style, "", blockCtx{})
	default:
		if len(n.Content) > 0 {
			if isInlineNode(n.Content[0].Type) {
				w.paragraph(b, n.Content, c.style, "", c)
			} else {
				for _, k := range n.Content {
					w.block(b, k, c)
				}
			}
		}
	}
}

func isInlineNode(t string) bool {
	switch t {
	case "text", "hardBreak", "hard_break", "footnote", "mention", "chip", "mathInline", "pageNumber", "image":
		return true
	}
	return false
}

// seg is a run of a paragraph: text with its marks, or an atom.
type seg struct {
	node prosemirror.Node
	text string // for text nodes, possibly a part of node.Text
}

// paragraph writes a w:p of inline nodes.
func (w *writer) paragraph(b *strings.Builder, content []prosemirror.Node, style, align string, c blockCtx) {
	b.WriteString("<w:p>")
	var ppr strings.Builder
	if style != "" {
		fmt.Fprintf(&ppr, `<w:pStyle w:val="%s"/>`, style)
	} else if c.num != 0 {
		ppr.WriteString(`<w:pStyle w:val="ListParagraph"/>`)
	}
	if c.num != 0 && c.prefix != "-" {
		fmt.Fprintf(&ppr, `<w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr>`, min(c.level, 8), c.num)
	}
	switch align {
	case "center", "right":
		fmt.Fprintf(&ppr, `<w:jc w:val="%s"/>`, align)
	case "justify":
		ppr.WriteString(`<w:jc w:val="both"/>`)
	}
	if ppr.Len() > 0 {
		b.WriteString("<w:pPr>" + ppr.String() + "</w:pPr>")
	}
	if c.prefix != "" {
		content = append([]prosemirror.Node{{Type: "text", Text: c.prefix}}, content...)
	}
	// the paragraph's text, to place the comments quoting it
	var text strings.Builder
	var segs []seg
	for _, n := range content {
		if n.Type == "text" {
			segs = append(segs, seg{node: n, text: n.Text})
			text.WriteString(n.Text)
		} else {
			segs = append(segs, seg{node: n})
		}
	}
	type cut struct {
		at    int
		start bool
		id    int
	}
	var cuts []cut
	plain := text.String()
	for i, cm := range w.comments {
		if w.placed[i] || cm.Quote == "" {
			continue
		}
		if at := strings.Index(plain, cm.Quote); at >= 0 {
			w.placed[i] = true
			cuts = append(cuts, cut{at, true, i}, cut{at + len(cm.Quote), false, i})
		}
	}
	pos := 0
	emitCuts := func(upTo int, inclusiveEnd bool) {
		for _, ct := range cuts {
			if ct.at == upTo {
				if ct.start {
					fmt.Fprintf(b, `<w:commentRangeStart w:id="%d"/>`, ct.id)
				} else {
					fmt.Fprintf(b, `<w:commentRangeEnd w:id="%d"/><w:r><w:commentReference w:id="%d"/></w:r>`, ct.id, ct.id)
				}
			}
		}
	}
	emitted := map[int]bool{}
	emitAt := func(at int) {
		if emitted[at] {
			return
		}
		emitted[at] = true
		emitCuts(at, false)
	}
	for _, s := range segs {
		if s.node.Type != "text" {
			emitAt(pos)
			w.inline(b, s.node)
			continue
		}
		t := s.text
		start := pos
		// split at the cuts inside this text
		var points []int
		for _, ct := range cuts {
			if ct.at > start && ct.at < start+len(t) {
				points = append(points, ct.at)
			}
		}
		sortInts(points)
		emitAt(start)
		prev := start
		for _, p := range points {
			w.text(b, s.node, t[prev-start:p-start])
			emitAt(p)
			prev = p
		}
		w.text(b, s.node, t[prev-start:])
		pos = start + len(t)
	}
	emitAt(pos)
	// comments not found anywhere go on the first paragraph
	b.WriteString("</w:p>")
}

func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// rpr is the run properties of a text's marks.
func rpr(marks []prosemirror.Mark) string {
	var b strings.Builder
	for _, m := range marks {
		switch m.Type {
		case "code":
			b.WriteString(`<w:rFonts w:ascii="Courier New" w:hAnsi="Courier New" w:cs="Courier New"/>`)
		}
	}
	for _, m := range marks {
		switch m.Type {
		case "bold", "strong":
			b.WriteString(`<w:b/>`)
		}
	}
	for _, m := range marks {
		switch m.Type {
		case "italic", "em":
			b.WriteString(`<w:i/>`)
		}
	}
	for _, m := range marks {
		switch m.Type {
		case "strike", "strikethrough":
			b.WriteString(`<w:strike/>`)
		}
	}
	for _, m := range marks {
		if m.Type == "textStyle" {
			if c := hexOf(fmt.Sprint(m.Attrs["color"])); c != "" {
				fmt.Fprintf(&b, `<w:color w:val="%s"/>`, c)
			}
		}
	}
	for _, m := range marks {
		if m.Type == "underline" {
			b.WriteString(`<w:u w:val="single"/>`)
		}
	}
	for _, m := range marks {
		if m.Type == "highlight" {
			c := hexOf(fmt.Sprint(m.Attrs["color"]))
			if c == "" {
				c = "FFFF00"
			}
			fmt.Fprintf(&b, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, c)
		}
	}
	for _, m := range marks {
		switch m.Type {
		case "superscript":
			b.WriteString(`<w:vertAlign w:val="superscript"/>`)
		case "subscript":
			b.WriteString(`<w:vertAlign w:val="subscript"/>`)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "<w:rPr>" + b.String() + "</w:rPr>"
}

// hexOf is a CSS #rrggbb (or #rgb) colour as Word's RRGGBB.
func hexOf(c string) string {
	c = strings.TrimPrefix(strings.TrimSpace(c), "#")
	if len(c) == 3 {
		c = string([]byte{c[0], c[0], c[1], c[1], c[2], c[2]})
	}
	if !isHex(c) {
		return ""
	}
	return strings.ToUpper(c)
}

func markOf(marks []prosemirror.Mark, t string) (prosemirror.Mark, bool) {
	for _, m := range marks {
		if m.Type == t {
			return m, true
		}
	}
	return prosemirror.Mark{}, false
}

// text writes a text run, in a hyperlink and an insertion or deletion as
// its marks say.
func (w *writer) text(b *strings.Builder, n prosemirror.Node, t string) {
	if t == "" {
		return
	}
	del, isDel := markOf(n.Marks, "deletion")
	ins, isIns := markOf(n.Marks, "insertion")
	tag := "w:t"
	if isDel {
		tag = "w:delText"
	}
	var run strings.Builder
	run.WriteString("<w:r>" + rpr(n.Marks))
	parts := strings.Split(t, "\t")
	for i, p := range parts {
		if i > 0 {
			run.WriteString("<w:tab/>")
		}
		if p != "" {
			fmt.Fprintf(&run, `<%s xml:space="preserve">%s</%s>`, tag, esc(p), tag)
		}
	}
	run.WriteString("</w:r>")
	out := run.String()
	if l, ok := markOf(n.Marks, "link"); ok {
		href := fmt.Sprint(l.Attrs["href"])
		if safeHref(href) {
			out = fmt.Sprintf(`<w:hyperlink r:id="%s">%s</w:hyperlink>`, w.rel("hyperlink", href, true), strings.Replace(out, "<w:r>", `<w:r><w:rPr><w:rStyle w:val="Hyperlink"/></w:rPr>`, 1))
			out = strings.Replace(out, `</w:rPr><w:rPr>`, ``, 1)
		}
	}
	track := func(kind string, m prosemirror.Mark) string {
		w.trackID++
		name := fmt.Sprint(m.Attrs["name"])
		if name == "" || name == "<nil>" {
			name = strings.TrimPrefix(fmt.Sprint(m.Attrs["author"]), "docx:")
		}
		date := fmt.Sprint(m.Attrs["time"])
		if _, err := time.Parse(time.RFC3339, date); err != nil {
			date = w.opts.Now.UTC().Format(time.RFC3339)
		}
		return fmt.Sprintf(`<w:%s w:id="%d" w:author="%s" w:date="%s">%s</w:%s>`, kind, w.trackID, esc(name), date, out, kind)
	}
	if isIns {
		out = track("ins", ins)
	} else if isDel {
		out = track("del", del)
	}
	b.WriteString(out)
}

// inline writes an inline node that is not text.
func (w *writer) inline(b *strings.Builder, n prosemirror.Node) {
	switch n.Type {
	case "hardBreak", "hard_break":
		b.WriteString(`<w:r><w:br/></w:r>`)
	case "footnote", "footnoteReference":
		text := ""
		for _, k := range n.Content {
			text += k.Text
		}
		w.footnotes = append(w.footnotes, text)
		fmt.Fprintf(b, `<w:r><w:rPr><w:rStyle w:val="FootnoteReference"/></w:rPr><w:footnoteReference w:id="%d"/></w:r>`, len(w.footnotes))
	case "mention":
		w.text(b, prosemirror.Node{Type: "text"}, "@"+firstNonEmpty(attrString(n, "label"), attrString(n, "id")))
	case "chip":
		w.text(b, prosemirror.Node{Type: "text"}, prosemirror.ChipText(n))
	case "mathInline", "math_inline", "inlineMath":
		w.warn("equations were written as their LaTeX")
		w.text(b, prosemirror.Node{Type: "text"}, attrString(n, "latex"))
	case "pageNumber":
		b.WriteString(`<w:fldSimple w:instr=" PAGE "><w:r><w:t>1</w:t></w:r></w:fldSimple>`)
	case "image":
		w.image(b, n)
	}
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}

var extOf = map[string]string{"image/png": "png", "image/jpeg": "jpeg", "image/gif": "gif", "image/webp": "webp", "image/bmp": "bmp"}

// image writes a picture inline, sized from its pixels (at 96 per inch)
// up to 6 inches wide.
func (w *writer) image(b *strings.Builder, n prosemirror.Node) {
	src := attrString(n, "src")
	var data []byte
	var ct string
	if strings.HasPrefix(src, "data:") {
		head, payload, ok := strings.Cut(strings.TrimPrefix(src, "data:"), ",")
		if ok && strings.HasSuffix(head, ";base64") {
			ct = strings.TrimSuffix(head, ";base64")
			data, _ = base64.StdEncoding.DecodeString(payload)
		}
	} else if w.opts.Image != nil {
		if d, t, ok := w.opts.Image(src); ok {
			data, ct = d, t
		}
	}
	ext := extOf[ct]
	if len(data) == 0 || ext == "" {
		w.warn("left out a picture it could not read")
		return
	}
	w.imageID++
	name := fmt.Sprintf("image%d.%s", w.imageID, ext)
	w.media[name] = data
	w.mediaType[ext] = ct
	id := w.rel("image", "media/"+name, false)
	wpx, hpx := imageSize(data)
	if wpx <= 0 || hpx <= 0 {
		wpx, hpx = 480, 360
	}
	cx := int64(wpx) * 9525
	cy := int64(hpx) * 9525
	if maxCX := int64(6 * 914400); cx > maxCX {
		cy = int64(math.Round(float64(cy) * float64(maxCX) / float64(cx)))
		cx = maxCX
	}
	alt := esc(attrString(n, "alt"))
	fmt.Fprintf(b, `<w:r><w:drawing><wp:inline><wp:extent cx="%d" cy="%d"/><wp:docPr id="%d" name="Picture %d" descr="%s"/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="%d" name="%s" descr="%s"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`,
		cx, cy, w.imageID, w.imageID, alt, w.imageID, name, alt, id, cx, cy)
}

// table writes a table, merged cells by gridSpan and vMerge.
func (w *writer) table(b *strings.Builder, n prosemirror.Node) {
	// lay out the grid: which cells cover which columns of each row
	type placed struct {
		cell      prosemirror.Node
		col       int
		span      int
		continue_ bool
	}
	cols := 0
	grid := make([][]placed, len(n.Content))
	taken := map[[2]int]bool{}
	for ri, row := range n.Content {
		col := 0
		for _, cell := range row.Content {
			for taken[[2]int{ri, col}] {
				grid[ri] = append(grid[ri], placed{col: col, span: 1, continue_: true})
				col++
			}
			span := max(attrInt(cell, "colspan", 1), 1)
			rs := max(attrInt(cell, "rowspan", 1), 1)
			grid[ri] = append(grid[ri], placed{cell: cell, col: col, span: span})
			for r := 1; r < rs && ri+r < len(n.Content); r++ {
				for c := 0; c < span; c++ {
					taken[[2]int{ri + r, col + c}] = true
				}
			}
			col += span
		}
		for taken[[2]int{ri, col}] {
			grid[ri] = append(grid[ri], placed{col: col, span: 1, continue_: true})
			col++
		}
		cols = max(cols, col)
	}
	b.WriteString(`<w:tbl><w:tblPr><w:tblStyle w:val="TableGrid"/><w:tblW w:w="5000" w:type="pct"/><w:tblBorders>`)
	for _, side := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		fmt.Fprintf(b, `<w:%s w:val="single" w:sz="4" w:space="0" w:color="auto"/>`, side)
	}
	b.WriteString(`</w:tblBorders></w:tblPr><w:tblGrid>`)
	for i := 0; i < cols; i++ {
		fmt.Fprintf(b, `<w:gridCol w:w="%d"/>`, 9000/max(cols, 1))
	}
	b.WriteString(`</w:tblGrid>`)
	for ri, row := range n.Content {
		b.WriteString("<w:tr>")
		header := len(row.Content) > 0 && row.Content[0].Type == "tableHeader"
		if header {
			b.WriteString(`<w:trPr><w:tblHeader/></w:trPr>`)
		}
		for _, p := range grid[ri] {
			if p.continue_ {
				// the span of the cell above it, as one merged cell
				span := 1
				for _, q := range grid[ri-1] {
					if q.col == p.col {
						span = q.span
					}
				}
				_ = span
				b.WriteString(`<w:tc><w:tcPr><w:vMerge/></w:tcPr><w:p/></w:tc>`)
				continue
			}
			b.WriteString("<w:tc><w:tcPr>")
			if p.span > 1 {
				fmt.Fprintf(b, `<w:gridSpan w:val="%d"/>`, p.span)
			}
			if attrInt(p.cell, "rowspan", 1) > 1 {
				b.WriteString(`<w:vMerge w:val="restart"/>`)
			}
			b.WriteString("</w:tcPr>")
			if len(p.cell.Content) == 0 {
				b.WriteString("<w:p/>")
			}
			for _, k := range p.cell.Content {
				w.block(b, k, blockCtx{})
			}
			b.WriteString("</w:tc>")
		}
		b.WriteString("</w:tr>")
	}
	b.WriteString("</w:tbl>")
}

// section is the body's w:sectPr from the doc's page setup, headers and
// footers.
func (w *writer) section(attrs map[string]any) string {
	page, _ := attrs["page"].(map[string]any)
	num := func(m map[string]any, k string, def float64) float64 {
		switch v := m[k].(type) {
		case float64:
			return v
		case int:
			return float64(v)
		}
		return def
	}
	width, height := num(page, "width", 612), num(page, "height", 792)
	landscape, _ := page["landscape"].(bool)
	margins, _ := page["margins"].(map[string]any)
	var b strings.Builder
	b.WriteString("<w:sectPr>")
	for _, kind := range []string{"header", "footer", "firstHeader", "firstFooter"} {
		sub, ok := attrs[kind]
		if !ok {
			continue
		}
		raw, _ := jsonMarshal(sub)
		var d prosemirror.Node
		if err := jsonUnmarshal(raw, &d); err != nil || d.Type != "doc" {
			continue
		}
		var body strings.Builder
		for _, k := range d.Content {
			w.block(&body, k, blockCtx{})
		}
		if body.Len() == 0 {
			body.WriteString("<w:p/>")
		}
		tag := "hdr"
		typ := "header"
		if strings.Contains(strings.ToLower(kind), "footer") {
			tag, typ = "ftr", "footer"
		}
		name := kind + ".xml"
		w.parts[name] = xmlHead + `<w:` + tag + ` ` + ns + `>` + body.String() + `</w:` + tag + `>`
		id := w.rel(typ, name, false)
		which := "default"
		if strings.HasPrefix(kind, "first") {
			which = "first"
		}
		fmt.Fprintf(&b, `<w:%sReference w:type="%s" r:id="%s"/>`, typ, which, id)
	}
	pw, ph := width, height
	orient := ""
	if landscape {
		pw, ph = height, width
		orient = ` w:orient="landscape"`
	}
	fmt.Fprintf(&b, `<w:pgSz w:w="%d" w:h="%d"%s/>`, int(pw*20+0.5), int(ph*20+0.5), orient)
	fmt.Fprintf(&b, `<w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="720" w:footer="720" w:gutter="0"/>`,
		int(num(margins, "top", 72)*20+0.5), int(num(margins, "right", 72)*20+0.5), int(num(margins, "bottom", 72)*20+0.5), int(num(margins, "left", 72)*20+0.5))
	if v, _ := page["differentFirst"].(bool); v {
		b.WriteString(`<w:titlePg/>`)
	}
	b.WriteString("</w:sectPr>")
	return b.String()
}

func (w *writer) documentRels() string {
	var b strings.Builder
	b.WriteString(xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i, t := range []string{"styles", "numbering", "footnotes", "comments", "settings"} {
		fmt.Fprintf(&b, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/%s" Target="%s.xml"/>`, i+1, t, t)
	}
	for _, r := range w.rels {
		b.WriteString(r)
	}
	b.WriteString(`</Relationships>`)
	return b.String()
}

func (w *writer) contentTypes() string {
	var b strings.Builder
	b.WriteString(xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>`)
	for ext, ct := range w.mediaType {
		fmt.Fprintf(&b, `<Default Extension="%s" ContentType="%s"/>`, ext, ct)
	}
	main := "application/vnd.openxmlformats-officedocument.wordprocessingml."
	for part, ct := range map[string]string{"/word/document.xml": "document.main+xml", "/word/styles.xml": "styles+xml", "/word/numbering.xml": "numbering+xml",
		"/word/footnotes.xml": "footnotes+xml", "/word/comments.xml": "comments+xml", "/word/settings.xml": "settings+xml"} {
		fmt.Fprintf(&b, `<Override PartName="%s" ContentType="%s%s"/>`, part, main, ct)
	}
	for name := range w.parts {
		ct := "header+xml"
		if strings.Contains(strings.ToLower(name), "footer") {
			ct = "footer+xml"
		}
		fmt.Fprintf(&b, `<Override PartName="/word/%s" ContentType="%s%s"/>`, name, main, ct)
	}
	b.WriteString(`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/></Types>`)
	return b.String()
}

func (w *writer) core() string {
	now := w.opts.Now.UTC().Format(time.RFC3339)
	return xmlHead + `<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
		`<dc:title>` + esc(w.opts.Title) + `</dc:title><dc:creator>` + esc(w.opts.Author) + `</dc:creator>` +
		`<dcterms:created xsi:type="dcterms:W3CDTF">` + now + `</dcterms:created><dcterms:modified xsi:type="dcterms:W3CDTF">` + now + `</dcterms:modified></cp:coreProperties>`
}

func (w *writer) numbering() string {
	var b strings.Builder
	b.WriteString(xmlHead + `<w:numbering ` + ns + `>`)
	bullets := []string{"•", "◦", "▪"}
	for a, ordered := range []bool{false, true} {
		fmt.Fprintf(&b, `<w:abstractNum w:abstractNumId="%d"><w:multiLevelType w:val="hybridMultilevel"/>`, a)
		for l := 0; l < 9; l++ {
			if ordered {
				fmts := []string{"decimal", "lowerLetter", "lowerRoman"}
				fmt.Fprintf(&b, `<w:lvl w:ilvl="%d"><w:start w:val="1"/><w:numFmt w:val="%s"/><w:lvlText w:val="%%%d."/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr></w:lvl>`, l, fmts[l%3], l+1, 720*(l+1))
			} else {
				fmt.Fprintf(&b, `<w:lvl w:ilvl="%d"><w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="%s"/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr></w:lvl>`, l, bullets[l%3], 720*(l+1))
			}
		}
		b.WriteString(`</w:abstractNum>`)
	}
	for i, ordered := range w.nums {
		a := 0
		if ordered {
			a = 1
		}
		fmt.Fprintf(&b, `<w:num w:numId="%d"><w:abstractNumId w:val="%d"/>`, i+1, a)
		if ordered {
			b.WriteString(`<w:lvlOverride w:ilvl="0"><w:startOverride w:val="1"/></w:lvlOverride>`)
		}
		b.WriteString(`</w:num>`)
	}
	b.WriteString(`</w:numbering>`)
	return b.String()
}

func (w *writer) footnotesXML() string {
	var b strings.Builder
	b.WriteString(xmlHead + `<w:footnotes ` + ns + `><w:footnote w:type="separator" w:id="-1"><w:p><w:r><w:separator/></w:r></w:p></w:footnote><w:footnote w:type="continuationSeparator" w:id="0"><w:p><w:r><w:continuationSeparator/></w:r></w:p></w:footnote>`)
	for i, t := range w.footnotes {
		fmt.Fprintf(&b, `<w:footnote w:id="%d"><w:p><w:pPr><w:pStyle w:val="FootnoteText"/></w:pPr><w:r><w:rPr><w:rStyle w:val="FootnoteReference"/></w:rPr><w:footnoteRef/></w:r><w:r><w:t xml:space="preserve"> %s</w:t></w:r></w:p></w:footnote>`, i+1, esc(t))
	}
	b.WriteString(`</w:footnotes>`)
	return b.String()
}

func (w *writer) commentsXML() string {
	var b strings.Builder
	b.WriteString(xmlHead + `<w:comments ` + ns + `>`)
	for i, c := range w.comments {
		date := c.Date
		if _, err := time.Parse(time.RFC3339, date); err != nil {
			date = w.opts.Now.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(&b, `<w:comment w:id="%d" w:author="%s" w:date="%s">`, i, esc(c.Author), date)
		for _, line := range strings.Split(c.Text, "\n") {
			fmt.Fprintf(&b, `<w:p><w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, esc(line))
		}
		b.WriteString(`</w:comment>`)
	}
	b.WriteString(`</w:comments>`)
	return b.String()
}

const rootRels = xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`

const settingsXML = xmlHead + `<w:settings xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:defaultTabStop w:val="720"/><w:compat><w:compatSetting w:name="compatibilityMode" w:uri="http://schemas.microsoft.com/office/word" w:val="15"/></w:compat></w:settings>`

var stylesXML = func() string {
	var b strings.Builder
	b.WriteString(xmlHead + `<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">`)
	b.WriteString(`<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:cs="Calibri"/><w:sz w:val="22"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="160" w:line="259" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>`)
	b.WriteString(`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>`)
	sizes := []int{32, 26, 24, 22, 22, 22}
	for i, sz := range sizes {
		fmt.Fprintf(&b, `<w:style w:type="paragraph" w:styleId="Heading%d"><w:name w:val="heading %d"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="240" w:after="80"/><w:outlineLvl w:val="%d"/></w:pPr><w:rPr><w:b/><w:sz w:val="%d"/></w:rPr></w:style>`, i+1, i+1, i, sz)
	}
	b.WriteString(`<w:style w:type="paragraph" w:styleId="Quote"><w:name w:val="Quote"/><w:basedOn w:val="Normal"/><w:pPr><w:ind w:left="720"/></w:pPr><w:rPr><w:i/></w:rPr></w:style>`)
	b.WriteString(`<w:style w:type="paragraph" w:styleId="Code"><w:name w:val="Code"/><w:basedOn w:val="Normal"/><w:pPr><w:spacing w:after="0"/></w:pPr><w:rPr><w:rFonts w:ascii="Courier New" w:hAnsi="Courier New" w:cs="Courier New"/><w:sz w:val="20"/></w:rPr></w:style>`)
	b.WriteString(`<w:style w:type="paragraph" w:styleId="ListParagraph"><w:name w:val="List Paragraph"/><w:basedOn w:val="Normal"/><w:pPr><w:ind w:left="720"/><w:contextualSpacing/></w:pPr></w:style>`)
	b.WriteString(`<w:style w:type="paragraph" w:styleId="FootnoteText"><w:name w:val="footnote text"/><w:basedOn w:val="Normal"/><w:rPr><w:sz w:val="20"/></w:rPr></w:style>`)
	b.WriteString(`<w:style w:type="character" w:styleId="FootnoteReference"><w:name w:val="footnote reference"/><w:rPr><w:vertAlign w:val="superscript"/></w:rPr></w:style>`)
	b.WriteString(`<w:style w:type="character" w:styleId="Hyperlink"><w:name w:val="Hyperlink"/><w:rPr><w:color w:val="0563C1"/><w:u w:val="single"/></w:rPr></w:style>`)
	b.WriteString(`<w:style w:type="table" w:styleId="TableGrid"><w:name w:val="Table Grid"/></w:style>`)
	b.WriteString(`</w:styles>`)
	return b.String()
}()
