package xlsx

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/SgtFlame/foundation/backend/features/text/sheet"
)

// Write writes a Book as an .xlsx file. The browser gives only formulas that
// Excel can read; each keeps the value it came to, and Excel works them all
// out anew when it opens the file.
func Write(b *Book) ([]byte, error) {
	if len(b.Sheets) == 0 || len(b.Sheets) > sheet.MaxSheets {
		return nil, errors.New("there is nothing to write")
	}
	f := excelize.NewFile()
	defer f.Close()
	styles := make([]int, len(b.Looks))
	for i, l := range b.Looks {
		n, err := f.NewStyle(style(l))
		if err != nil {
			return nil, fmt.Errorf("a cell looks as Excel cannot show it: %w", err)
		}
		styles[i] = n
	}
	// one more, that says a cell is plain
	n, err := f.NewStyle(&excelize.Style{Alignment: &excelize.Alignment{Horizontal: "general"}})
	if err != nil {
		return nil, err
	}
	styles = append(styles, n)
	styleOf := func(look int) int {
		if look >= 0 && look < len(styles) {
			return styles[look]
		}
		return 0
	}
	cells := 0
	for i, s := range b.Sheets {
		if i == 0 {
			if err := f.SetSheetName("Sheet1", s.Name); err != nil {
				return nil, fmt.Errorf("Excel takes no sheet named “%s”", s.Name)
			}
		} else if _, err := f.NewSheet(s.Name); err != nil {
			return nil, fmt.Errorf("Excel takes no sheet named “%s”", s.Name)
		}
		if cells += len(s.Cells); cells > sheet.MaxCells {
			return nil, errors.New("this spreadsheet has too many cells to write")
		}
		if err := write(f, b, s, styleOf); err != nil {
			return nil, err
		}
	}
	yes := true
	if err := f.SetCalcProps(&excelize.CalcPropsOptions{FullCalcOnLoad: &yes}); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := f.Write(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func write(f *excelize.File, b *Book, s Sheet, styleOf func(int) int) error {
	usual := 104.0 // the grid's usual column, in pixels
	width := chars(usual)
	if err := f.SetSheetProps(s.Name, &excelize.SheetPropsOptions{DefaultColWidth: &width}); err != nil {
		return err
	}
	w, err := f.NewStreamWriter(s.Name)
	if err != nil {
		return err
	}
	if s.FreezeRows > 0 || s.FreezeCols > 0 {
		at, err := excelize.CoordinatesToCellName(s.FreezeCols+1, s.FreezeRows+1)
		if err != nil {
			return err
		}
		pane := "bottomRight"
		if s.FreezeCols == 0 {
			pane = "bottomLeft"
		} else if s.FreezeRows == 0 {
			pane = "topRight"
		}
		if err := w.SetPanes(&excelize.Panes{Freeze: true, XSplit: s.FreezeCols, YSplit: s.FreezeRows, TopLeftCell: at, ActivePane: pane}); err != nil {
			return err
		}
	}
	// from the last, since the writer puts what it is given before what it
	// has, and Excel wants them in order
	looks := map[int]bool{} // columns that have one
	for _, c := range slices.Backward(s.Cols) {
		if c.From < 0 || c.To < c.From || c.To >= sheet.MaxCols {
			return errors.New("a column is out of place")
		}
		size := c.Size
		if size <= 0 {
			size = usual
		}
		if err := w.SetColWidth(c.From+1, c.To+1, min(255, chars(size))); err != nil {
			return err
		}
		if c.Hidden {
			if err := w.SetColVisible(c.From+1, c.To+1, false); err != nil {
				return err
			}
		}
		if c.Look != nil {
			for col := c.From; col <= c.To; col++ {
				looks[col] = true
			}
			if err := w.SetColStyle(c.From+1, c.To+1, styleOf(*c.Look)); err != nil {
				return err
			}
		}
	}
	// cells and rows of their own, both in the sheet's order
	lanes, row, i := s.Rows, 0, 0
	for i < len(s.Cells) || len(lanes) > 0 {
		next := sheet.MaxRows
		if i < len(s.Cells) {
			next = s.Cells[i].Row
		}
		if len(lanes) > 0 {
			next = min(next, lanes[0].From)
		}
		if next < row || next >= sheet.MaxRows {
			return errors.New("a row is out of place")
		}
		row = next + 1
		opts := excelize.RowOpts{}
		if len(lanes) > 0 && lanes[0].From == next {
			l := lanes[0]
			opts.Hidden, opts.Height = l.Hidden, min(409, l.Size*3/4)
			if l.Look != nil {
				opts.StyleID = styleOf(*l.Look)
			}
			if lanes[0].From++; lanes[0].From > lanes[0].To {
				lanes = lanes[1:]
			}
		}
		var values []any
		for ; i < len(s.Cells) && s.Cells[i].Row == next; i++ {
			c := s.Cells[i]
			if c.Col < len(values) || c.Col >= sheet.MaxCols {
				return errors.New("a column is out of place")
			}
			for len(values) < c.Col {
				values = append(values, nil)
			}
			// a cell without a look would take its row's or column's
			if c.Look < 0 && (opts.StyleID > 0 || looks[c.Col]) {
				c.Look = len(b.Looks)
			}
			v := excelize.Cell{StyleID: styleOf(c.Look), Formula: c.Formula, Value: c.Value}
			if c.Error != "" && c.Formula == "" {
				v.Formula = c.Error
			}
			values = append(values, v)
		}
		at, err := excelize.CoordinatesToCellName(1, next+1)
		if err != nil {
			return err
		}
		if err := w.SetRow(at, values, opts); err != nil {
			return err
		}
	}
	return w.Flush()
}

// chars are a column's pixels as Excel counts them, in digits.
func chars(px float64) float64 { return max(0, float64(int((px-5)/7*100+0.5))/100) }

func style(l sheet.Look) *excelize.Style {
	var s excelize.Style
	if l.Pattern != "" {
		s.CustomNumFmt = &l.Pattern
	}
	if l.Bold || l.Italic || l.Under || l.Struck || l.Colour != "" {
		s.Font = &excelize.Font{Bold: l.Bold, Italic: l.Italic, Strike: l.Struck, Color: strings.TrimPrefix(l.Colour, "#"), Family: "Calibri", Size: 11}
		if l.Under {
			s.Font.Underline = "single"
		}
	}
	if l.Fill != "" {
		s.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{strings.TrimPrefix(l.Fill, "#")}}
	}
	if l.Align != "" || l.Wrap {
		s.Alignment = &excelize.Alignment{Horizontal: l.Align, WrapText: l.Wrap}
	}
	for _, side := range []struct{ name, letter string }{{"left", "l"}, {"right", "r"}, {"top", "t"}, {"bottom", "b"}} {
		if strings.Contains(l.Line, side.letter) {
			s.Border = append(s.Border, excelize.Border{Type: side.name, Color: "808080", Style: 1})
		}
	}
	return &s
}
