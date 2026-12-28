package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/text/sheet"
)

func TestMain(m *testing.M) {
	if ChildRequested() {
		ServeChild()
	}
	os.Exit(m.Run())
}

func file(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func read(t *testing.T, raw []byte) *Book {
	t.Helper()
	b, err := Read(raw)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func at(t *testing.T, s Sheet, row, col int) Cell {
	t.Helper()
	for _, c := range s.Cells {
		if c.Row == row && c.Col == col {
			return c
		}
	}
	t.Fatalf("%s has nothing at row %d, column %d", s.Name, row, col)
	return Cell{}
}

// The same budget as openpyxl wrote it, with formulas nobody has worked out,
// and as LibreOffice saved it again, with their values.
func TestReadOthersFiles(t *testing.T) {
	for _, name := range []string{"budget.xlsx", "libre.xlsx"} {
		t.Run(name, func(t *testing.T) {
			b := read(t, file(t, name))
			if len(b.Sheets) != 3 || !b.Sheets[2].Hidden || b.Sheets[2].Name != "It's hidden" {
				t.Fatalf("sheets: %+v", b.Sheets)
			}
			s := b.Sheets[0]
			if s.FreezeRows != 1 || s.FreezeCols != 1 {
				t.Errorf("frozen %d, %d", s.FreezeRows, s.FreezeCols)
			}
			if len(s.Cols) != 2 || s.Cols[0].Size != 173 || !s.Cols[1].Hidden || s.Cols[1].From != 3 || len(s.Rows) != 1 || s.Rows[0].Size != 40 {
				t.Errorf("columns %+v, rows %+v", s.Cols, s.Rows)
			}
			head := sheet.Look{Bold: true, Colour: "#ffffff", Fill: "#1f4e79", Align: "center", Wrap: true}
			if got := b.Looks[at(t, s, 0, 0).Look]; got != head {
				t.Errorf("the heading looks %+v", got)
			}
			if got := b.Looks[at(t, s, 4, 1).Look]; got.Line != "t" || !strings.Contains(got.Pattern, "#,##0.00") {
				t.Errorf("the total looks %+v", got)
			}
			if c := at(t, s, 6, 1); c.Value != 46391.0 || b.Looks[c.Look].Pattern != "m/d/yyyy" {
				t.Errorf("the date is %+v", c)
			}
			for row, f := range map[int]string{7: "Rate*Assumptions!$B$2", 4: "SUM(B2:B4)", 12: "1/0"} {
				col := 1
				if row == 12 {
					col = 0
				}
				if c := at(t, s, row, col); c.Formula != f {
					t.Errorf("row %d has %q, not %q", row, c.Formula, f)
				}
			}
			if c := at(t, s, 10, 0); c.Value != "  spaces & <marks> \"kept\"\nover two lines  " {
				t.Errorf("the text is %q", c.Value)
			}
			if name == "libre.xlsx" {
				if c := at(t, s, 4, 4); c.Value != 6090.05 {
					t.Errorf("the total is %v", c.Value)
				}
				if c := at(t, s, 12, 0); c.Error != "#DIV/0!" {
					t.Errorf("1/0 is %+v", c)
				}
			}
			if !reflect.DeepEqual(b.Names, []Name{{Name: "Rate", Means: "Assumptions!$B$1"}}) {
				t.Errorf("names %+v", b.Names)
			}
			left := map[string]string{}
			for _, l := range b.Left {
				left[l.What] = l.Sheet + "!" + strings.Join(l.Cells, " ")
			}
			want := map[string]string{LeftChart: "Budget!H2", LeftChoice: "Budget!G2:G4", LeftMerged: "Budget!A15:C15", LeftNote: "Budget!B2", LeftRule: "Budget!B2:D4"}
			if !reflect.DeepEqual(left, want) {
				t.Errorf("left behind: %v", left)
			}
		})
	}
}

// What is written is read again as it was.
func TestWriteAndReadAgain(t *testing.T) {
	look := func(n int) *int { return &n }
	b := &Book{
		Looks: []sheet.Look{
			{Bold: true, Italic: true, Under: true, Struck: true, Colour: "#aa0011", Fill: "#fff2cc", Align: "right", Wrap: true, Line: "trbl"},
			{Pattern: `"$"#,##0.00;[Red]-"$"#,##0.00`}, {Pattern: "@"}, {Pattern: "m/d/yyyy"},
		},
		Sheets: []Sheet{
			{
				Name: "It's a plan", FreezeRows: 2,
				Cols: []Lane{{From: 0, To: 1, Size: 180}, {From: 3, To: 3, Hidden: true, Size: 104, Look: look(1)}},
				Rows: []Lane{{From: 1, To: 2, Size: 48}, {From: 9, To: 9, Hidden: true}},
				Cells: []Cell{
					{Row: 0, Col: 0, Look: 0, Value: "Heading"}, {Row: 0, Col: 5, Look: 0},
					{Row: 1, Col: 0, Look: -1, Value: 0.1}, {Row: 1, Col: 1, Look: 1, Value: -1234.5},
					{Row: 2, Col: 0, Look: -1, Value: true}, {Row: 2, Col: 1, Look: 2, Value: "007"}, {Row: 2, Col: 2, Look: -1, Value: "=not a formula"},
					{Row: 3, Col: 0, Look: -1, Value: " <a> & \"b\"\nc "}, {Row: 3, Col: 1, Look: 3, Value: 46391.0},
					{Row: 4, Col: 0, Look: -1, Value: 0.2, Formula: "A2*2"}, {Row: 4, Col: 1, Look: -1, Value: "x<y", Formula: `"x<y"`}, {Row: 4, Col: 2, Look: -1, Value: false, Formula: "A2>1"},
					{Row: 5, Col: 0, Look: -1, Value: 1.0, Formula: `_xlfn.IFS(A2=0.1,1,TRUE,2)`}, {Row: 5, Col: 1, Look: -1, Formula: "1/0"},
					{Row: 6, Col: 3, Look: -1, Value: 5.0},
					{Row: 200, Col: 30, Look: -1, Value: "far"},
				},
			},
			{Name: "Second", FreezeCols: 1, Cells: []Cell{{Row: 0, Col: 0, Look: -1, Value: 0.2, Formula: "'It''s a plan'!A5"}}},
			{Name: "Empty", Cells: []Cell{}},
		},
	}
	raw, err := Write(b)
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, raw)
	if len(got.Left) != 0 {
		t.Errorf("left behind: %+v", got.Left)
	}
	for i, s := range b.Sheets {
		g := got.Sheets[i]
		if g.Name != s.Name || g.FreezeRows != s.FreezeRows || g.FreezeCols != s.FreezeCols || len(g.Cells) != len(s.Cells) {
			t.Fatalf("%s came back as %q with %d cells", s.Name, g.Name, len(g.Cells))
		}
		for j, c := range s.Cells {
			x := g.Cells[j]
			if (c.Look < 0) != (x.Look < 0) || c.Look >= 0 && b.Looks[c.Look] != got.Looks[x.Look] {
				t.Errorf("%s %d,%d looks %+v", s.Name, c.Row, c.Col, x)
			}
			c.Look, x.Look = 0, 0
			if c != x {
				t.Errorf("%s: %+v came back as %+v", s.Name, c, x)
			}
		}
	}
	s := got.Sheets[0]
	if len(s.Cols) != 3 || s.Cols[0].From != 0 || s.Cols[1].From != 1 || s.Cols[1].Size != 180 || s.Cols[2].From != 3 || !s.Cols[2].Hidden || s.Cols[2].Look == nil || got.Looks[*s.Cols[2].Look] != b.Looks[1] {
		t.Errorf("columns %+v", s.Cols)
	}
	if len(s.Rows) != 3 || s.Rows[0].From != 1 || s.Rows[1].From != 2 || s.Rows[1].Size != 48 || !s.Rows[2].Hidden || s.Rows[2].From != 9 {
		t.Errorf("rows %+v", s.Rows)
	}
}

// rezip gives a file with some of its parts replaced (nil takes one out).
func rezip(t *testing.T, raw []byte, parts map[string]func([]byte) []byte) []byte {
	t.Helper()
	in, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, f := range in.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if change := parts[f.Name]; change != nil {
			if body = change(body); body == nil {
				continue
			}
		}
		p, err := w.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

const budgetSheet = "xl/worksheets/sheet1.xml"

func cellsOf(xml string) func([]byte) []byte {
	return func([]byte) []byte {
		return []byte(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` + xml + `</sheetData></worksheet>`)
	}
}

// Formulas Excel writes once for a block are each cell's own here.
func TestSharedFormulas(t *testing.T) {
	raw := rezip(t, file(t, "budget.xlsx"), map[string]func([]byte) []byte{budgetSheet: cellsOf(
		`<row r="1"><c r="C1"><f t="shared" ref="C1:D2" si="0">A1*$B$1+SUM(A:A)+LOG10(Assumptions!A1)&amp;"A1"</f><v>1</v></c><c r="D1"><f t="shared" si="0"/><v>2</v></c></row>` +
			`<row r="2"><c r="D2"><f t="shared" si="0"/><v>3</v></c><c r="E2" t="e"><f>A9</f><v>#N/A</v></c></row>`)})
	s := read(t, raw).Sheets[0]
	for _, x := range []struct {
		row, col int
		f        string
	}{{0, 3, `B1*$B$1+SUM(B:B)+LOG10(Assumptions!B1)&"A1"`}, {1, 3, `B2*$B$1+SUM(B:B)+LOG10(Assumptions!B2)&"A1"`}} {
		if c := at(t, s, x.row, x.col); c.Formula != x.f {
			t.Errorf("row %d has %s", x.row, c.Formula)
		}
	}
	if c := at(t, s, 1, 4); c.Error != "#N/A" {
		t.Errorf("an error is %+v", c)
	}
}

// Files that are not what they say are refused in words, never a panic.
func TestBadFiles(t *testing.T) {
	budget := file(t, "budget.xlsx")
	for name, raw := range map[string][]byte{
		"empty":     nil,
		"text":      []byte("Line,Jan\nRent,1300\n"),
		"old Excel": append([]byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}, make([]byte, 600)...),
		"cut off":   budget[:len(budget)/2],
		"no sheets": rezip(t, budget, map[string]func([]byte) []byte{"xl/workbook.xml": func([]byte) []byte { return nil }}),
		"not XML":   rezip(t, budget, map[string]func([]byte) []byte{"xl/workbook.xml": func([]byte) []byte { return []byte("<<<") }}),
	} {
		b, err := Read(raw)
		if err == nil || strings.Contains(err.Error(), "xl/") || strings.Contains(err.Error(), "zip:") {
			t.Errorf("%s: %+v, %v", name, b, err)
		}
	}
	// damage inside is no reason to end
	for name, change := range map[string]func([]byte) []byte{
		"styles gone":    nil,
		"a cell nowhere": cellsOf(`<row r="99999999"><c r="ZZZZ99999999"><v>1</v></c></row><row r="-1"><c><v>x</v></c></row><row r="2"><c r="A2" s="9999" t="s"><v>9999</v></c></row>`),
		"half a sheet":   func(b []byte) []byte { return b[:len(b)/2] },
	} {
		parts := map[string]func([]byte) []byte{budgetSheet: change}
		if change == nil {
			parts = map[string]func([]byte) []byte{"xl/styles.xml": func([]byte) []byte { return nil }}
		}
		if _, err := Read(rezip(t, budget, parts)); err != nil {
			t.Logf("%s: %v", name, err)
		}
	}
}

func child1(t *testing.T) Converter {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Child(exe)
}

// The child does as this process would, and what is made to end a server
// ends the child alone.
func TestChild(t *testing.T) {
	c := child1(t)
	raw := file(t, "libre.xlsx")
	here, err := InProcess{}.Read(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	there, err := c.Read(t.Context(), raw)
	if err != nil || !bytes.Equal(here, there) {
		t.Fatalf("the child reads another book: %v", err)
	}
	var b Book
	if err := json.Unmarshal(there, &b); err != nil {
		t.Fatal(err)
	}
	made, err := c.Write(t.Context(), there)
	if err != nil {
		t.Fatal(err)
	}
	again := read(t, made)
	if len(again.Sheets) != 3 || at(t, again.Sheets[0], 4, 4) != at(t, b.Sheets[0], 4, 4) {
		t.Errorf("what it wrote is %+v", again.Sheets[0].Cells)
	}
	for name, raw := range map[string][]byte{
		"text": []byte("no file"),
		"bomb": rezip(t, file(t, "budget.xlsx"), map[string]func([]byte) []byte{budgetSheet: func([]byte) []byte { return make([]byte, MaxUnzipped+1) }}),
	} {
		_, err := c.Read(t.Context(), raw)
		var wrong *ErrFile
		if err == nil || !asFile(err, &wrong) {
			t.Errorf("%s: %v", name, err)
		}
		t.Logf("%s: %v", name, err)
	}
	if _, err := c.Write(t.Context(), []byte(`{"sheets":[{"name":"a/b","cells":[]}]}`)); err == nil {
		t.Error("a sheet named a/b was written")
	}
}

func asFile(err error, to **ErrFile) bool {
	e, ok := err.(*ErrFile)
	*to = e
	return ok
}

// A sheet of the most cells there may be, there and back in the child.
func TestLargest(t *testing.T) {
	if testing.Short() {
		t.Skip("takes seconds")
	}
	b := &Book{Sheets: []Sheet{{Name: "Big"}}}
	for row := range 50_000 {
		for col := range 10 {
			b.Sheets[0].Cells = append(b.Sheets[0].Cells, Cell{Row: row, Col: col, Look: -1, Value: float64(row*col) / 7})
		}
	}
	in, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	c := child1(t)
	raw, err := c.Write(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d bytes of JSON, %d of Excel", len(in), len(raw))
	if len(raw) > MaxBytes {
		t.Skipf("too large to read again")
	}
	if _, err := c.Read(t.Context(), raw); err != nil {
		t.Fatal(err)
	}
}

// LibreOffice, where it is installed, opens what is written and comes to
// the same figures.
func TestLibreOfficeReads(t *testing.T) {
	soffice, err := exec.LookPath("soffice")
	if err != nil {
		t.Skip("soffice is not installed")
	}
	b := read(t, file(t, "libre.xlsx"))
	raw, err := Write(b)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/made.xlsx", raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(soffice, "--headless", "-env:UserInstallation=file://"+dir+"/profile", "--convert-to", `csv:Text - txt - csv (StarCalc):44,34,76,1,,0,false,true`, "--outdir", dir, dir+"/made.xlsx")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got, err := os.ReadFile(dir + "/made.csv")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`Total,"$2,032.40","$2,019.65","$2,038.00","$6,090.05"`, "Hourly,13600", "Best month,Mar", "Paid on,1/4/2027"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
}
