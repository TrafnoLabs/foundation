package pdfdoc

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	if ChildRequested() {
		ServeChild()
	}
	os.Exit(m.Run())
}

func invoice(rows int) Doc {
	d := Doc{Size: "letter", Title: "Invoice INV-0001", Author: "Acme", Accent: "#1f6feb", Footer: "Thank you",
		Blocks: []Block{
			{Type: "columns", Columns: [][]Block{
				{{Type: "heading", Text: "Acme Inc.", Level: 1}, {Type: "text", Text: "1 Main St\nSpringfield", Muted: true}},
				{{Type: "heading", Text: "INVOICE", Level: 2, Align: "right"}, {Type: "text", Text: "INV-0001 · due 2026-12-31 — café", Align: "right"}},
			}},
			{Type: "rule"},
		}}
	t := Block{Type: "table", Head: []string{"Item", "Qty", "Price", "Amount"}, Widths: []float64{4, 1, 1.5, 1.5}, Aligns: []string{"left", "right", "right", "right"}}
	for i := 0; i < rows; i++ {
		t.Rows = append(t.Rows, []string{fmt.Sprintf("Consulting hours, week %d, with a long description that wraps onto the next line", i+1), "10", "150.00", "1500.00"})
	}
	d.Blocks = append(d.Blocks, t,
		Block{Type: "totals", Items: []Total{{Label: "Subtotal", Value: "1500.00"}, {Label: "Total", Value: "USD 1500.00", Bold: true}}},
		Block{Type: "space", Height: 12},
		Block{Type: "link", Text: "Pay now", URL: "https://pay.example.com/x"})
	return d
}

func TestPDF(t *testing.T) {
	b, err := PDF(invoice(3))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("%PDF-")) {
		t.Fatalf("not a PDF: %q", b[:min(len(b), 16)])
	}
	if bytes.Count(b, []byte("/Type /Page\n")) != 1 {
		t.Errorf("want one page")
	}
}

func TestPages(t *testing.T) {
	b, err := PDF(invoice(120))
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(b, []byte("/Type /Page\n")); n < 3 {
		t.Errorf("120 rows on %d pages, want several", n)
	}
}

func TestCheck(t *testing.T) {
	for name, d := range map[string]Doc{
		"size":            {Size: "legal"},
		"accent":          {Accent: "blue"},
		"type":            {Blocks: []Block{{Type: "image"}}},
		"link":            {Blocks: []Block{{Type: "link", Text: "x", URL: "javascript:alert(1)"}}},
		"nest":            {Blocks: []Block{{Type: "columns", Columns: [][]Block{{{Type: "columns"}}}}}},
		"table in column": {Blocks: []Block{{Type: "columns", Columns: [][]Block{{{Type: "table", Head: []string{"a"}}}}}}},
		"cols":            {Blocks: []Block{{Type: "table", Head: make([]string, 13)}}},
		"text":            {Blocks: []Block{{Type: "text", Text: strings.Repeat("x", MaxText+1)}}},
	} {
		if err := Check(d); err == nil {
			t.Errorf("%s: want refused", name)
		}
		if _, err := PDF(d); err == nil {
			t.Errorf("%s: PDF drew it", name)
		}
	}
}

func TestFromJSON(t *testing.T) {
	d, err := FromJSON(map[string]any{"title": "Q", "blocks": []any{map[string]any{"type": "text", "text": "hi"}}})
	if err != nil || d.Title != "Q" || len(d.Blocks) != 1 {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := FromJSON(map[string]any{"blocks": "no"}); err == nil {
		t.Error("want refused")
	}
}

func TestChild(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := Child(exe)(context.Background(), invoice(5))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("%PDF-")) {
		t.Fatal("child answered no PDF")
	}
	if _, err := Child(exe)(context.Background(), Doc{Size: "legal"}); err == nil {
		t.Fatal("child drew a bad document")
	}
}

// Address labels are 4 by 6 inches, one to a page; a new page does not
// start inside a column.
func TestLabels(t *testing.T) {
	d := Doc{Size: "label", Title: "Labels", Blocks: []Block{{Type: "text", Text: "Pat Doe\n1 Main St"}, {Type: "page"}, {Type: "text", Text: "Sam Roe\n2 Main St"}}}
	b, err := PDF(d)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(b, []byte("/Type /Page\n")); n != 2 || !bytes.Contains(b, []byte("288.00 432.00")) {
		t.Errorf("%d pages, or not 4 by 6 inches", n)
	}
	in := Doc{Blocks: []Block{{Type: "columns", Columns: [][]Block{{{Type: "page"}}}}}}
	if err := Check(in); err == nil || !strings.Contains(err.Error(), "inside a column") {
		t.Errorf("a page inside a column: %v", err)
	}
}
