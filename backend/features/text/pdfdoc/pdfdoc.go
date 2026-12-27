// Package pdfdoc draws a document as a PDF from a simplified layout
// (forge 55e): headings, text, side-by-side columns, tables, totals,
// rules, space and links, on Letter or A4 pages with a footer and page
// numbers, in one accent colour. A business document (an invoice, a
// quote) is a layout made by a graph, never HTML, and it is drawn with
// go-pdf/fpdf (MIT) in a child process of the server (Child), as charts
// are, never with a headless browser. Text uses the PDF core fonts, so
// characters outside Windows-1252 are drawn as "?".
package pdfdoc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"
)

// Doc is a document's layout.
type Doc struct {
	Size   string  `json:"size,omitempty"`   // letter (default), a4 or label (4 by 6 inches, no footer)
	Title  string  `json:"title,omitempty"`  // the PDF's title
	Author string  `json:"author,omitempty"` // the PDF's author, such as the business
	Accent string  `json:"accent,omitempty"` // #rrggbb for headings, table heads and rules
	Footer string  `json:"footer,omitempty"` // a line at the foot of every page, beside "Page n of m"
	Blocks []Block `json:"blocks"`
}

// Block is one piece of the layout.
type Block struct {
	Type    string     `json:"type"` // heading, text, columns, table, totals, rule, space, link, page (what follows starts a new one)
	Text    string     `json:"text,omitempty"`
	Level   int        `json:"level,omitempty"` // heading: 1 (largest) to 3
	Align   string     `json:"align,omitempty"` // left, center, right
	Size    float64    `json:"size,omitempty"`  // text: points, 6 to 36 (10)
	Bold    bool       `json:"bold,omitempty"`
	Muted   bool       `json:"muted,omitempty"` // grey text
	URL     string     `json:"url,omitempty"`   // link: http(s) or mailto
	Columns [][]Block  `json:"columns,omitempty"`
	Head    []string   `json:"head,omitempty"`   // table: column titles
	Rows    [][]string `json:"rows,omitempty"`   // table: cells
	Widths  []float64  `json:"widths,omitempty"` // table: relative column widths
	Aligns  []string   `json:"aligns,omitempty"` // table: each column's alignment
	Items   []Total    `json:"items,omitempty"`  // totals
	Height  float64    `json:"height,omitempty"` // space: points (12)
}

// Total is a label and a value on the right, such as Subtotal or Balance due.
type Total struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Bold  bool   `json:"bold,omitempty"`
}

// Limits on a layout.
const (
	MaxBlocks = 2000
	MaxRows   = 2000
	MaxCols   = 12
	MaxText   = 10000
)

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Check tells what is wrong with a layout, or nil.
func Check(d Doc) error {
	if d.Size != "" && d.Size != "letter" && d.Size != "a4" && d.Size != "label" {
		return fmt.Errorf("size is letter, a4 or label, not %q", d.Size)
	}
	if d.Accent != "" && !hexColor.MatchString(d.Accent) {
		return fmt.Errorf("accent is a colour like #1f6feb, not %q", d.Accent)
	}
	n := 0
	var walk func(bs []Block, depth int) error
	walk = func(bs []Block, depth int) error {
		for i, b := range bs {
			n++
			if n > MaxBlocks {
				return fmt.Errorf("a document has at most %d blocks", MaxBlocks)
			}
			if len(b.Text) > MaxText {
				return fmt.Errorf("block %d's text is longer than %d characters", i+1, MaxText)
			}
			switch b.Type {
			case "heading", "text", "rule", "space":
			case "page":
				if depth > 0 {
					return fmt.Errorf("block %d: a new page does not start inside a column", i+1)
				}
			case "link":
				if !strings.HasPrefix(b.URL, "https://") && !strings.HasPrefix(b.URL, "http://") && !strings.HasPrefix(b.URL, "mailto:") {
					return fmt.Errorf("block %d: a link's url starts https://, http:// or mailto:", i+1)
				}
			case "columns":
				if depth > 0 {
					return fmt.Errorf("block %d: columns do not nest", i+1)
				}
				if len(b.Columns) < 1 || len(b.Columns) > 4 {
					return fmt.Errorf("block %d: columns takes 1 to 4 columns", i+1)
				}
				for _, c := range b.Columns {
					for _, x := range c {
						if x.Type == "table" || x.Type == "totals" || x.Type == "columns" {
							return fmt.Errorf("block %d: a column holds headings, text, links, rules and space only", i+1)
						}
					}
					if err := walk(c, depth+1); err != nil {
						return err
					}
				}
			case "table":
				cols := len(b.Head)
				if cols == 0 && len(b.Rows) > 0 {
					cols = len(b.Rows[0])
				}
				if cols < 1 || cols > MaxCols {
					return fmt.Errorf("block %d: a table has 1 to %d columns", i+1, MaxCols)
				}
				if len(b.Rows) > MaxRows {
					return fmt.Errorf("block %d: a table has at most %d rows", i+1, MaxRows)
				}
				for _, r := range b.Rows {
					for _, c := range r {
						if len(c) > MaxText {
							return fmt.Errorf("block %d: a cell is longer than %d characters", i+1, MaxText)
						}
					}
				}
			case "totals":
				if len(b.Items) > 50 {
					return fmt.Errorf("block %d: totals take at most 50 lines", i+1)
				}
			default:
				return fmt.Errorf("block %d: %q is not a block type (heading, text, columns, table, totals, rule, space, link, page)", i+1, b.Type)
			}
		}
		return nil
	}
	return walk(d.Blocks, 0)
}

// FromJSON reads a layout given as JSON, or as a value a graph holds.
func FromJSON(v any) (Doc, error) {
	var raw []byte
	switch x := v.(type) {
	case string:
		raw = []byte(x)
	case []byte:
		raw = x
	default:
		raw, _ = json.Marshal(v)
	}
	var d Doc
	if err := json.Unmarshal(raw, &d); err != nil {
		return d, fmt.Errorf("the layout is not a document: %v", err)
	}
	return d, Check(d)
}

func rgb(hex string) (int, int, int) {
	if !hexColor.MatchString(hex) {
		return 0x1f, 0x3a, 0x5f
	}
	r, _ := strconv.ParseUint(hex[1:3], 16, 8)
	g, _ := strconv.ParseUint(hex[3:5], 16, 8)
	b, _ := strconv.ParseUint(hex[5:7], 16, 8)
	return int(r), int(g), int(b)
}

func align(a string) string {
	switch a {
	case "center":
		return "C"
	case "right":
		return "R"
	}
	return "L"
}

type drawer struct {
	pdf         *fpdf.Fpdf
	tr          func(string) string
	r, g, b     int
	left, width float64
}

// PDF draws a layout as a PDF.
func PDF(d Doc) ([]byte, error) {
	if err := Check(d); err != nil {
		return nil, err
	}
	size := "Letter"
	if d.Size == "a4" {
		size = "A4"
	}
	pdf := fpdf.New("P", "pt", size, "")
	margin, foot := 54.0, 60.0
	if d.Size == "label" {
		pdf = fpdf.NewCustom(&fpdf.InitType{OrientationStr: "P", UnitStr: "pt", Size: fpdf.SizeType{Wd: 288, Ht: 432}})
		margin, foot = 22, 22
	}
	pdf.SetMargins(margin, margin, margin)
	pdf.SetAutoPageBreak(true, foot)
	pdf.AliasNbPages("{nb}")
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.SetTitle(d.Title, true)
	pdf.SetAuthor(d.Author, true)
	pdf.SetCreator("Axiom", true)
	r, g, b := rgb(d.Accent)
	footer := d.Footer
	pdf.SetFooterFunc(func() {
		if d.Size == "label" {
			return
		}
		pdf.SetY(-42)
		pdf.SetFont("Helvetica", "", 8)
		pdf.SetTextColor(120, 120, 120)
		w, _ := pdf.GetPageSize()
		pdf.CellFormat(w-108-80, 12, tr(footer), "", 0, "L", false, 0, "")
		pdf.CellFormat(80, 12, fmt.Sprintf("Page %d of {nb}", pdf.PageNo()), "", 0, "R", false, 0, "")
	})
	pdf.AddPage()
	w, _ := pdf.GetPageSize()
	dr := &drawer{pdf: pdf, tr: tr, r: r, g: g, b: b, left: margin, width: w - 2*margin}
	for _, bl := range d.Blocks {
		dr.block(bl, dr.left, dr.width)
	}
	if err := pdf.Error(); err != nil {
		return nil, fmt.Errorf("the document could not be drawn: %v", err)
	}
	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		return nil, fmt.Errorf("the document could not be drawn: %v", err)
	}
	return out.Bytes(), nil
}

func (d *drawer) text(b Block) {
	size := b.Size
	if size < 6 || size > 36 {
		size = 10
	}
	style := ""
	if b.Bold {
		style = "B"
	}
	d.pdf.SetFont("Helvetica", style, size)
	if b.Muted {
		d.pdf.SetTextColor(110, 110, 110)
	} else {
		d.pdf.SetTextColor(20, 20, 20)
	}
}

// block draws one block at x across width, from the current y.
func (d *drawer) block(b Block, x, width float64) {
	p := d.pdf
	p.SetX(x)
	switch b.Type {
	case "page":
		p.AddPage()
	case "heading":
		sizes := map[int]float64{1: 22, 2: 15, 3: 12}
		s := sizes[b.Level]
		if s == 0 {
			s = 15
		}
		p.SetFont("Helvetica", "B", s)
		p.SetTextColor(d.r, d.g, d.b)
		p.MultiCell(width, s*1.25, d.tr(b.Text), "", align(b.Align), false)
	case "text":
		d.text(b)
		_, lh := p.GetFontSize()
		p.MultiCell(width, lh*1.35, d.tr(b.Text), "", align(b.Align), false)
	case "link":
		d.text(b)
		p.SetTextColor(d.r, d.g, d.b)
		_, lh := p.GetFontSize()
		t := b.Text
		if t == "" {
			t = b.URL
		}
		p.MultiCell(width, lh*1.35, d.tr(t), "", align(b.Align), false)
		y := p.GetY()
		p.LinkString(x, y-lh*1.35, width, lh*1.35, b.URL)
	case "rule":
		p.SetDrawColor(d.r, d.g, d.b)
		p.SetLineWidth(0.8)
		y := p.GetY() + 4
		p.Line(x, y, x+width, y)
		p.SetY(y + 6)
	case "space":
		h := b.Height
		if h <= 0 || h > 400 {
			h = 12
		}
		p.Ln(h)
	case "columns":
		n := float64(len(b.Columns))
		gap := 18.0
		cw := (width - gap*(n-1)) / n
		top := p.GetY()
		page := p.PageNo()
		bottom, bottomPage := top, page
		for i, col := range b.Columns {
			p.SetPage(page)
			p.SetY(top)
			cx := x + float64(i)*(cw+gap)
			for _, c := range col {
				d.block(c, cx, cw)
			}
			if p.PageNo() > bottomPage || (p.PageNo() == bottomPage && p.GetY() > bottom) {
				bottom, bottomPage = p.GetY(), p.PageNo()
			}
		}
		p.SetPage(bottomPage)
		p.SetY(bottom)
	case "table":
		d.table(b, x, width)
	case "totals":
		lw, vw := width*0.25, width*0.18
		for _, t := range b.Items {
			style := ""
			if t.Bold {
				style = "B"
			}
			p.SetFont("Helvetica", style, 10)
			p.SetTextColor(20, 20, 20)
			p.SetX(x + width - lw - vw)
			p.CellFormat(lw, 16, d.tr(t.Label), "", 0, "R", false, 0, "")
			p.CellFormat(vw, 16, d.tr(t.Value), "", 1, "R", false, 0, "")
		}
	}
}

func (d *drawer) table(b Block, x, width float64) {
	p := d.pdf
	cols := len(b.Head)
	if cols == 0 && len(b.Rows) > 0 {
		cols = len(b.Rows[0])
	}
	ws := make([]float64, cols)
	total := 0.0
	for i := range ws {
		ws[i] = 1
		if i < len(b.Widths) && b.Widths[i] > 0 {
			ws[i] = b.Widths[i]
		}
		total += ws[i]
	}
	for i := range ws {
		ws[i] = ws[i] / total * width
	}
	al := func(i int) string {
		if i < len(b.Aligns) {
			return align(b.Aligns[i])
		}
		return "L"
	}
	head := func() {
		if len(b.Head) == 0 {
			return
		}
		p.SetFont("Helvetica", "B", 9)
		p.SetFillColor(d.r, d.g, d.b)
		p.SetTextColor(255, 255, 255)
		p.SetX(x)
		for i := 0; i < cols; i++ {
			t := ""
			if i < len(b.Head) {
				t = b.Head[i]
			}
			p.CellFormat(ws[i], 18, d.tr(t), "", 0, al(i), true, 0, "")
		}
		p.Ln(18)
	}
	head()
	p.SetDrawColor(220, 220, 220)
	p.SetLineWidth(0.5)
	_, pageH := p.GetPageSize()
	for _, row := range b.Rows {
		p.SetFont("Helvetica", "", 9)
		p.SetTextColor(20, 20, 20)
		// the row's height is its tallest cell's
		lines := 1
		for i := 0; i < cols && i < len(row); i++ {
			if n := len(p.SplitText(d.tr(row[i]), ws[i]-6)); n > lines {
				lines = n
			}
		}
		h := float64(lines)*12 + 6
		if p.GetY()+h > pageH-60 {
			p.AddPage()
			head()
			p.SetFont("Helvetica", "", 9)
			p.SetTextColor(20, 20, 20)
		}
		top := p.GetY()
		cx := x
		for i := 0; i < cols; i++ {
			t := ""
			if i < len(row) {
				t = row[i]
			}
			p.SetXY(cx+3, top+3)
			p.MultiCell(ws[i]-6, 12, d.tr(t), "", al(i), false)
			cx += ws[i]
		}
		p.Line(x, top+h, x+width, top+h)
		p.SetXY(x, top+h)
	}
	p.Ln(6)
}
