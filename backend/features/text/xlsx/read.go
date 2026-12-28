package xlsx

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/SgtFlame/foundation/backend/features/text/sheet"
)

// Excelize opens the file and knows its styles and theme. The sheets are
// read here, once from top to bottom, since asking it for each cell in turn
// takes minutes for a large one.

var errBroken = errors.New("this Excel file is damaged, or is not one")

// Read reads an .xlsx or .xlsm file. Its errors are told to the person.
func Read(raw []byte) (*Book, error) {
	if len(raw) > MaxBytes {
		return nil, ErrTooLarge
	}
	if bytes.HasPrefix(raw, []byte{0xd0, 0xcf, 0x11, 0xe0}) {
		return nil, errors.New("this is an old .xls file, or one with a password. Save it in Excel as .xlsx, without a password, and bring that in")
	}
	f, err := excelize.OpenReader(bytes.NewReader(raw), excelize.Options{UnzipSizeLimit: MaxUnzipped, UnzipXMLSizeLimit: MaxUnzipped})
	if err != nil {
		if strings.Contains(err.Error(), "unzip size") {
			return nil, errors.New("this file unpacks to more than can be read")
		}
		return nil, errBroken
	}
	defer f.Close()
	r := &reader{f: f, looks: map[int]int{}, seen: map[sheet.Look]int{}, book: &Book{}}
	if err := r.workbook(); err != nil {
		return nil, err
	}
	return r.book, nil
}

type reader struct {
	f       *excelize.File
	book    *Book
	strings []string
	looks   map[int]int        // a style's look in the book, -1 for none
	seen    map[sheet.Look]int // a look's place in the book
	cells   int
}

func (r *reader) part(name string) []byte {
	if v, ok := r.f.Pkg.Load(name); ok {
		b, _ := v.([]byte)
		return b
	}
	return nil
}

type rel struct {
	ID     string `xml:"Id,attr"`
	Type   string `xml:"Type,attr"`
	Target string `xml:"Target,attr"`
	Mode   string `xml:"TargetMode,attr"`
}

func (l rel) is(kind string) bool { return strings.HasSuffix(l.Type, "/"+kind) }

// rels are what a part names, each with its whole path. What is outside the
// file is left out: nothing here ever follows a link.
func (r *reader) rels(part string) []rel {
	var all struct {
		Rel []rel `xml:"Relationship"`
	}
	_ = xml.Unmarshal(r.part(path.Join(path.Dir(part), "_rels", path.Base(part)+".rels")), &all)
	out := all.Rel[:0]
	for _, l := range all.Rel {
		if strings.EqualFold(l.Mode, "External") {
			continue
		}
		if strings.HasPrefix(l.Target, "/") {
			l.Target = strings.TrimPrefix(path.Clean(l.Target), "/")
		} else {
			l.Target = path.Join(path.Dir(part), l.Target)
		}
		out = append(out, l)
	}
	return out
}

func (r *reader) workbook() error {
	main := "xl/workbook.xml"
	var top struct {
		Rel []rel `xml:"Relationship"`
	}
	if xml.Unmarshal(r.part("_rels/.rels"), &top) == nil {
		for _, l := range top.Rel {
			if l.is("officeDocument") {
				main = strings.TrimPrefix(path.Clean("/"+l.Target), "/")
			}
		}
	}
	var wb struct {
		Pr struct {
			Date1904 bool `xml:"date1904,attr"`
		} `xml:"workbookPr"`
		Sheets []struct {
			Name  string     `xml:"name,attr"`
			State string     `xml:"state,attr"`
			Attrs []xml.Attr `xml:",any,attr"`
		} `xml:"sheets>sheet"`
		Names []struct {
			Name   string `xml:"name,attr"`
			Local  *int   `xml:"localSheetId,attr"`
			Hidden bool   `xml:"hidden,attr"`
			Means  string `xml:",chardata"`
		} `xml:"definedNames>definedName"`
	}
	if err := xml.Unmarshal(r.part(main), &wb); err != nil || len(wb.Sheets) == 0 {
		return errBroken
	}
	r.book.From1904 = wb.Pr.Date1904
	for _, n := range wb.Names {
		if n.Hidden || strings.HasPrefix(n.Name, "_xlnm.") || len(r.book.Names) >= 1000 || len(n.Means) > 1000 {
			continue
		}
		name := Name{Name: n.Name, Means: n.Means}
		if n.Local != nil {
			if *n.Local < 0 || *n.Local >= len(wb.Sheets) {
				continue
			}
			name.Sheet = wb.Sheets[*n.Local].Name
		}
		r.book.Names = append(r.book.Names, name)
	}
	parts := map[string]rel{}
	for _, l := range r.rels(main) {
		parts[l.ID] = l
		switch {
		case l.is("vbaProject"):
			r.book.Left = append(r.book.Left, Left{What: LeftMacros})
		case l.is("sharedStrings"):
			if err := r.sharedStrings(r.part(l.Target)); err != nil {
				return err
			}
		}
	}
	if len(wb.Sheets) > sheet.MaxSheets {
		return fmt.Errorf("this file has %d sheets, and a spreadsheet here takes %d", len(wb.Sheets), sheet.MaxSheets)
	}
	for _, s := range wb.Sheets {
		var at rel
		for _, a := range s.Attrs {
			if a.Name.Local == "id" {
				at = parts[a.Value]
			}
		}
		if !at.is("worksheet") {
			r.book.Left = append(r.book.Left, Left{What: LeftChartSheet, Sheet: s.Name})
			continue
		}
		if err := r.sheet(s.Name, s.State != "" && s.State != "visible", at.Target); err != nil {
			return err
		}
	}
	if len(r.book.Sheets) == 0 {
		return errors.New("there is no sheet of cells in this file")
	}
	return nil
}

// text is a string of the file: its own, or its runs' together. How a word
// is said (Japanese phonetics) is no part of it.
type text struct {
	T string `xml:"t"`
	R []struct {
		T string `xml:"t"`
	} `xml:"r"`
}

func (t text) String() string {
	s := t.T
	for _, r := range t.R {
		s += r.T
	}
	return unescape(s)
}

var escaped = regexp.MustCompile(`_x[0-9A-Fa-f]{4}_`)

// unescape reads _x000D_, as Excel writes what XML cannot.
func unescape(s string) string {
	if !strings.Contains(s, "_x") {
		return s
	}
	return escaped.ReplaceAllStringFunc(s, func(m string) string {
		n, _ := strconv.ParseUint(m[2:6], 16, 16)
		if n < 0x20 && n != '\t' && n != '\n' {
			return ""
		}
		return string(rune(n))
	})
}

func (r *reader) sharedStrings(raw []byte) error {
	d := xml.NewDecoder(bytes.NewReader(raw))
	for {
		t, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errBroken
		}
		if s, ok := t.(xml.StartElement); ok && s.Name.Local == "si" {
			var v text
			if d.DecodeElement(&v, &s) != nil {
				return errBroken
			}
			r.strings = append(r.strings, v.String())
		}
	}
}

type xmlCell struct {
	R  string `xml:"r,attr"`
	S  int    `xml:"s,attr"`
	T  string `xml:"t,attr"`
	F  *xmlF  `xml:"f"`
	V  string `xml:"v"`
	IS *text  `xml:"is"`
}

type xmlF struct {
	Text string `xml:",chardata"`
	T    string `xml:"t,attr"`
	SI   string `xml:"si,attr"`
	Ref  string `xml:"ref,attr"`
}

type shared struct {
	row, col int
	f        string
}

func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func attrInt(e xml.StartElement, name string) int { n, _ := strconv.Atoi(attr(e, name)); return n }

func attrFloat(e xml.StartElement, name string) float64 {
	n, _ := strconv.ParseFloat(attr(e, name), 64)
	return n
}

func attrOn(e xml.StartElement, name string) bool {
	v := attr(e, name)
	return v == "1" || v == "true"
}

// Pixels of what Excel measures: a column in digits of its usual font, a
// row in points.
func colPixels(w float64) float64 { return float64(int(w*7 + 5.5)) }
func rowPixels(h float64) float64 { return float64(int(h*4/3 + 0.5)) }

func (r *reader) sheet(name string, hidden bool, part string) error {
	s := Sheet{Name: name, Hidden: hidden, Cells: []Cell{}}
	left := map[string]*Left{}
	leave := func(what, where string) {
		l := left[what]
		if l == nil {
			l = &Left{What: what, Sheet: name}
			left[what] = l
		}
		l.Count++
		if where != "" && len(l.Cells) < maxPlaces {
			l.Cells = append(l.Cells, where)
		}
	}
	sharedBy := map[string]shared{}
	row, col := -1, -1
	d := xml.NewDecoder(bytes.NewReader(r.part(part)))
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errBroken
		}
		e, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		switch e.Name.Local {
		case "customSheetViews": // how others looked at it
			_ = d.Skip()
		case "pane":
			if st := attr(e, "state"); st == "frozen" || st == "frozenSplit" {
				s.FreezeRows, s.FreezeCols = max(0, int(attrFloat(e, "ySplit"))), max(0, int(attrFloat(e, "xSplit")))
			}
		case "col":
			from, to := attrInt(e, "min")-1, min(attrInt(e, "max"), sheet.MaxCols)-1
			if from < 0 || to < from {
				continue
			}
			l := Lane{From: from, To: to, Hidden: attrOn(e, "hidden"), Look: r.lane(attrInt(e, "style"))}
			if w := attrFloat(e, "width"); w > 0 && w <= 255 {
				l.Size = colPixels(w)
			}
			s.Cols = append(s.Cols, l)
		case "row":
			if n := attr(e, "r"); n != "" {
				row = attrInt(e, "r") - 1
			} else {
				row++
			}
			col = -1
			if row < 0 || row >= 1<<20 {
				return errBroken
			}
			l := Lane{From: row, To: row, Hidden: attrOn(e, "hidden")}
			if attrOn(e, "customFormat") {
				l.Look = r.lane(attrInt(e, "s"))
			}
			if h := attrFloat(e, "ht"); h > 0 && h <= 409 && attrOn(e, "customHeight") {
				l.Size = rowPixels(h)
			}
			if (l.Hidden || l.Look != nil || l.Size > 0) && row < sheet.MaxRows {
				s.Rows = append(s.Rows, l)
			}
		case "c":
			var x xmlCell
			if d.DecodeElement(&x, &e) != nil {
				return errBroken
			}
			col++
			if x.R != "" {
				c, n, err := excelize.CellNameToCoordinates(x.R)
				if err != nil {
					return errBroken
				}
				row, col = n-1, c-1
			}
			c, ok := r.cell(x, row, col, sharedBy)
			if !ok {
				continue
			}
			if row >= sheet.MaxRows || col >= sheet.MaxCols {
				if c.Value == nil && c.Formula == "" && c.Error == "" {
					continue
				}
				return fmt.Errorf("the sheet “%s” reaches to %s, and a sheet here takes %d rows and %d columns", name, x.R, sheet.MaxRows, sheet.MaxCols)
			}
			if r.cells++; r.cells > sheet.MaxCells {
				return fmt.Errorf("this file has more than the %d cells a spreadsheet here takes", sheet.MaxCells)
			}
			s.Cells = append(s.Cells, c)
		case "mergeCell":
			leave(LeftMerged, attr(e, "ref"))
		case "conditionalFormatting":
			leave(LeftRule, attr(e, "sqref"))
		case "dataValidation":
			leave(LeftChoice, attr(e, "sqref"))
		case "sheetProtection":
			if attrOn(e, "sheet") {
				leave(LeftLocked, "")
			}
		}
	}
	for _, l := range r.rels(part) {
		switch {
		case l.is("drawing"):
			r.drawing(l.Target, leave)
		case l.is("pivotTable"):
			var p struct {
				Location struct {
					Ref string `xml:"ref,attr"`
				} `xml:"location"`
			}
			_ = xml.Unmarshal(r.part(l.Target), &p)
			leave(LeftPivot, p.Location.Ref)
		case l.is("comments"):
			var c struct {
				List []struct {
					Ref string `xml:"ref,attr"`
				} `xml:"commentList>comment"`
			}
			_ = xml.Unmarshal(r.part(l.Target), &c)
			for _, one := range c.List {
				leave(LeftNote, one.Ref)
			}
		}
	}
	for _, what := range sortedKeys(left) {
		r.book.Left = append(r.book.Left, *left[what])
	}
	r.book.Sheets = append(r.book.Sheets, s)
	return nil
}

func sortedKeys(m map[string]*Left) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (r *reader) cell(x xmlCell, row, col int, by map[string]shared) (Cell, bool) {
	c := Cell{Row: row, Col: col, Look: r.look(x.S)}
	switch x.T {
	case "s":
		if i, err := strconv.Atoi(strings.TrimSpace(x.V)); err == nil && i >= 0 && i < len(r.strings) {
			c.Value = r.strings[i]
		}
	case "inlineStr":
		if x.IS != nil {
			c.Value = x.IS.String()
		}
	case "str":
		c.Value = unescape(x.V)
	case "b":
		c.Value = strings.TrimSpace(x.V) == "1"
	case "e":
		c.Error = strings.TrimSpace(x.V)
	case "d":
		c.Value = x.V
	default:
		if v := strings.TrimSpace(x.V); v != "" {
			if n, err := strconv.ParseFloat(v, 64); err == nil && n-n == 0 {
				c.Value = n
			}
		}
	}
	if v, ok := c.Value.(string); ok && v == "" {
		c.Value = nil
	}
	if x.F != nil {
		f := x.F.Text
		if x.F.T == "shared" {
			if f != "" {
				by[x.F.SI] = shared{row, col, f}
			} else if from, ok := by[x.F.SI]; ok {
				f = shift(from.f, row-from.row, col-from.col)
			}
		}
		c.Formula = strings.TrimSpace(f)
	}
	return c, c.Value != nil || c.Error != "" || c.Formula != "" || c.Look >= 0
}

// Names of cells in a formula, past its texts and its sheets' names
var inFormula = regexp.MustCompile(`"(?:[^"]|"")*"|'(?:[^']|'')*'|\[[^\]]*\]|[\p{L}_\\][\p{L}\p{N}_.\\]*[(!]|(\$?)([A-Za-z]{1,3})(\$?)([0-9]+)|(\$?)([A-Za-z]{1,3}):(\$?)([A-Za-z]{1,3})|(\$?)([0-9]+):(\$?)([0-9]+)|[\p{L}_\\][\p{L}\p{N}_.\\]*|[0-9.]+(?:[eE][+-]?[0-9]+)?`)

// shift moves a formula's names of cells, as Excel does for the cells that
// share one.
func shift(f string, rows, cols int) string {
	name := func(fixed, name string) string {
		n, err := excelize.ColumnNameToNumber(name)
		if fixed != "" || err != nil {
			return fixed + name
		}
		if out, err := excelize.ColumnNumberToName(n + cols); err == nil {
			return out
		}
		return "#REF!"
	}
	number := func(fixed, n string) string {
		if fixed != "" {
			return fixed + n
		}
		v, _ := strconv.Atoi(n)
		return strconv.Itoa(max(1, v+rows))
	}
	return replaceSub(inFormula, f, func(g []string) string {
		switch {
		case g[2] != "":
			c := name(g[1], g[2])
			if c == "#REF!" {
				return c
			}
			return c + number(g[3], g[4])
		case g[6] != "":
			return name(g[5], g[6]) + ":" + name(g[7], g[8])
		case g[10] != "":
			return number(g[9], g[10]) + ":" + number(g[11], g[12])
		}
		return g[0]
	})
}

func replaceSub(re *regexp.Regexp, s string, f func([]string) string) string {
	var b strings.Builder
	at := 0
	for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
		g := make([]string, len(m)/2)
		for i := range g {
			if m[2*i] >= 0 {
				g[i] = s[m[2*i]:m[2*i+1]]
			}
		}
		b.WriteString(s[at:m[0]])
		b.WriteString(f(g))
		at = m[1]
	}
	b.WriteString(s[at:])
	return b.String()
}

// drawing tells of the charts and pictures over a sheet.
func (r *reader) drawing(part string, leave func(what, where string)) {
	type anchor struct {
		From struct {
			Col int `xml:"col"`
			Row int `xml:"row"`
		} `xml:"from"`
		Frame *struct{} `xml:"graphicFrame"`
		Pic   *struct{} `xml:"pic"`
	}
	var all struct {
		Two []anchor `xml:"twoCellAnchor"`
		One []anchor `xml:"oneCellAnchor"`
		Abs []anchor `xml:"absoluteAnchor"`
	}
	_ = xml.Unmarshal(r.part(part), &all)
	for _, a := range slices.Concat(all.Two, all.One, all.Abs) {
		at, _ := excelize.CoordinatesToCellName(a.From.Col+1, a.From.Row+1)
		switch {
		case a.Frame != nil:
			leave(LeftChart, at)
		case a.Pic != nil:
			leave(LeftPicture, at)
		}
	}
}

func (r *reader) lane(style int) *int {
	if n := r.look(style); n >= 0 {
		return &n
	}
	return nil
}

// builtIn are the patterns Excel names by number.
var builtIn = map[int]string{
	1: "0", 2: "0.00", 3: "#,##0", 4: "#,##0.00", 5: `"$"#,##0;("$"#,##0)`, 6: `"$"#,##0;[Red]("$"#,##0)`, 7: `"$"#,##0.00;("$"#,##0.00)`, 8: `"$"#,##0.00;[Red]("$"#,##0.00)`,
	9: "0%", 10: "0.00%", 11: "0.00E+00", 12: "# ?/?", 13: "# ??/??", 14: "m/d/yyyy", 15: "d-mmm-yy", 16: "d-mmm", 17: "mmm-yy", 18: "h:mm AM/PM", 19: "h:mm:ss AM/PM", 20: "h:mm", 21: "h:mm:ss", 22: "m/d/yyyy h:mm",
	37: "#,##0;(#,##0)", 38: "#,##0;[Red](#,##0)", 39: "#,##0.00;(#,##0.00)", 40: "#,##0.00;[Red](#,##0.00)",
	41: `#,##0;(#,##0);"-"`, 42: `"$"#,##0;("$"#,##0);"-"`, 43: `#,##0.00;(#,##0.00);"-"`, 44: `"$"#,##0.00;("$"#,##0.00);"-"`,
	45: "mm:ss", 46: "[h]:mm:ss", 47: "mm:ss.0", 48: "##0.0E+0", 49: "@",
}

var hexColour = regexp.MustCompile(`^[0-9A-Fa-f]{6}$`)

// plain is a colour without how much shows through it, which Excel passes
// over.
func plain(c string) string {
	if len(c) == 8 {
		return c[2:]
	}
	return c
}

// colour is one a cell keeps. Black words and white paper are how a cell is
// anyway, and are left to the theme it is read in.
func colour(c, usual string) string {
	c = plain(c)
	if !hexColour.MatchString(c) || strings.EqualFold(c, usual) {
		return ""
	}
	return "#" + strings.ToLower(c)
}

func (r *reader) look(style int) int {
	if n, ok := r.looks[style]; ok {
		return n
	}
	n := -1
	if s, err := safeStyle(r.f, style); err == nil && s != nil {
		if l := r.read(s); l != (sheet.Look{}) {
			known, ok := r.seen[l]
			if !ok {
				known = len(r.book.Looks)
				r.seen[l] = known
				r.book.Looks = append(r.book.Looks, l)
			}
			n = known
		}
	}
	r.looks[style] = n
	return n
}

// safeStyle is a style of the file; one that names a font or a fill that is
// not there would end excelize.
func safeStyle(f *excelize.File, n int) (s *excelize.Style, err error) {
	defer func() {
		if recover() != nil {
			err = errBroken
		}
	}()
	return f.GetStyle(n)
}

func (r *reader) read(s *excelize.Style) sheet.Look {
	var l sheet.Look
	if s.CustomNumFmt != nil {
		if p := *s.CustomNumFmt; len(p) <= 200 && !strings.EqualFold(p, "general") {
			l.Pattern = p
		}
	} else {
		l.Pattern = builtIn[s.NumFmt]
	}
	if t := s.Font; t != nil {
		l.Bold, l.Italic, l.Struck = t.Bold, t.Italic, t.Strike
		l.Under = t.Underline != "" && t.Underline != "none"
		c := plain(r.f.GetBaseColor(t.Color, t.ColorIndexed, t.ColorTheme))
		if len(c) == 6 && t.ColorTint != 0 && hexColour.MatchString(c) {
			c = strings.TrimPrefix(excelize.ThemeColor(c, t.ColorTint), "FF")
		}
		l.Colour = colour(c, "000000")
	}
	if s.Fill.Type == "pattern" && s.Fill.Pattern == 1 && len(s.Fill.Color) > 0 {
		l.Fill = colour(s.Fill.Color[0], "FFFFFF")
	}
	if a := s.Alignment; a != nil {
		switch a.Horizontal {
		case "left", "center", "right":
			l.Align = a.Horizontal
		case "centerContinuous":
			l.Align = "center"
		}
		l.Wrap = a.WrapText
	}
	for _, side := range []struct{ name, letter string }{{"top", "t"}, {"right", "r"}, {"bottom", "b"}, {"left", "l"}} {
		if slices.ContainsFunc(s.Border, func(b excelize.Border) bool { return b.Type == side.name && b.Style > 0 }) {
			l.Line += side.letter
		}
	}
	return l
}
