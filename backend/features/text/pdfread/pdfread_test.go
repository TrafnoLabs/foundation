package pdfread

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-pdf/fpdf"
)

// TestMain is a program offering Child; with crashEnv it is one whose engine
// a page crashes, or hangs.
func TestMain(m *testing.M) {
	if ChildRequested() {
		if how := os.Getenv(crashEnv); how != "" {
			serveCrash(how)
		}
		ServeChild()
	}
	os.Exit(m.Run())
}

const crashEnv = "PDFREAD_TEST_CRASH"

// serveCrash reads until page 2, where the process ends.
func serveCrash(how string) {
	var req request
	_ = json.Unmarshal([]byte(os.Getenv(childEnv)), &req)
	out := json.NewEncoder(os.Stdout)
	if req.Only {
		_ = out.Encode(answer{End: true})
		os.Exit(0)
	}
	if how == "open" {
		os.Exit(2)
	}
	_ = out.Encode(answer{Doc: &Doc{Count: 5}})
	for i := req.From; i < 5; i++ {
		if i == 2 || how == "every" {
			os.Exit(2)
		}
		_ = out.Encode(answer{Page: &Page{Kind: Text, Lines: []Line{{Text: fmt.Sprint("page ", i)}}}})
	}
	_ = out.Encode(answer{End: true})
	os.Exit(0)
}

func self(t *testing.T) string {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

func made(t *testing.T, doc *fpdf.Fpdf) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := doc.Output(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func read(t *testing.T, raw []byte) Doc {
	t.Helper()
	d, err := InProcess{}.Read(context.Background(), raw, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

const filler = "The lease begins on the first day of May and runs for twelve months from then on."

// report is six pages with a running title, page numbers, headings larger
// than the text and, when listed, its own contents.
func report(t *testing.T, listed bool) []byte {
	doc := fpdf.New("P", "pt", "A4", "")
	doc.SetTitle("A report", true)
	for i := 1; i <= 6; i++ {
		doc.AddPage()
		doc.SetFont("Helvetica", "", 9)
		doc.Text(72, 30, "Annual report of the club")
		doc.Text(290, 820, fmt.Sprintf("%d of 20", i+7))
		doc.SetFont("Times", "B", 18)
		doc.Text(72, 90, fmt.Sprintf("Chapter %s", []string{"One", "Two", "Three", "Four", "Five", "Six"}[i-1]))
		if listed {
			doc.Bookmark(fmt.Sprintf("Chapter %s", []string{"One", "Two", "Three", "Four", "Five", "Six"}[i-1]), 0, 60)
		}
		doc.SetFont("Times", "", 11)
		for j := range 12 {
			doc.Text(72, 120+float64(j)*14, fmt.Sprintf("%s Line %c%d.", filler, 'a'+j, i*i))
		}
	}
	return made(t, doc)
}

func TestText(t *testing.T) {
	for _, listed := range []bool{false, true} {
		d := read(t, report(t, listed))
		if d.Title != "A report" || d.Count != 6 || len(d.Pages) != 6 {
			t.Fatalf("read %q, %d pages of %d", d.Title, len(d.Pages), d.Count)
		}
		if listed && (len(d.Outline) != 6 || d.Outline[2] != Entry{Title: "Chapter Three", Level: 1, Page: 2}) {
			t.Errorf("contents: %+v", d.Outline)
		}
		for i, p := range d.Pages {
			if p.Kind != Text || p.Width != 595.3 || p.Height != 841.9 {
				t.Errorf("page %d is %s, %v by %v", i, p.Kind, p.Width, p.Height)
			}
			if len(p.Lines) != 13 || !strings.HasPrefix(p.Lines[0].Text, "Chapter ") || p.Lines[0].Heading != 1 {
				t.Fatalf("page %d (listed %v), %d lines:\n%s", i, listed, len(p.Lines), strings.Join(p.Rows(), "\n"))
			}
			if l := p.Lines[1]; l.Heading != 0 || l.Text != fmt.Sprintf("%s Line a%d.", filler, (i+1)*(i+1)) || l.Size != 11 {
				t.Errorf("line: %+v", l)
			}
		}
		if got := d.Text(); strings.Contains(got, "Annual report") || !strings.Contains(got, "Chapter Two\n\nThe lease begins") {
			t.Errorf("text:\n%s", got)
		}
	}
}

func TestWhereWordsAre(t *testing.T) {
	near := func(what string, got Box, l, top, r, b float64) {
		t.Helper()
		for i, want := range []float64{l, top, r, b} {
			if d := float64(got[i]) - want*Scale; d < -60 || d > 60 {
				t.Errorf("%s: %v, want %.4f %.4f %.4f %.4f", what, got, l, top, r, b)
				return
			}
		}
	}
	doc := fpdf.New("P", "pt", "A4", "")
	doc.SetCompression(false)
	doc.AddPage()
	doc.SetFont("Helvetica", "", 20)
	doc.Text(100, 200, "HE LIH")
	raw := made(t, doc)
	word := func(raw []byte) Word {
		t.Helper()
		p := read(t, raw).Pages[0]
		if len(p.Lines) != 1 || p.Lines[0].Text != "HE LIH" || len(p.Lines[0].Words) != 2 || p.Lines[0].Words[1][0] != 3 {
			t.Fatalf("%+v", p)
		}
		return p.Lines[0].Words[0]
	}
	// H is 14.44 pt wide at 20 pt, E 13.34, and capitals 14.36 tall
	w, h := 595.28, 841.89
	near("upright", word(raw).Box(), 101/w, (200-14.36)/h, 127/w, 200/h)

	// A page turned a quarter clockwise: what was the bottom is on the left
	turned := bytes.Replace(raw, []byte("/Type /Page\n"), []byte("/Type /Page /Rotate 90\n"), 1)
	near("turned", word(turned).Box(), (h-200)/h, 101/w, (h-200+14.36)/h, 127/w)

	// A page of which only a part is shown, here from 50, 150 for 200 by 100
	cut := bytes.Replace(raw, []byte("/Type /Page\n"), fmt.Appendf(nil, "/Type /Page /CropBox [50 %.2f 250 %.2f]\n", h-250, h-150), 1)
	near("cropped", word(cut).Box(), 51.0/200, (50-14.36)/100, 77.0/200, 50.0/100)
}

func TestBrokenWord(t *testing.T) {
	doc := fpdf.New("P", "pt", "A4", "")
	doc.AddPage()
	doc.SetFont("Helvetica", "", 11)
	doc.Text(72, 100, "The rent is due on the first of the month and is pay-")
	doc.Text(72, 114, "able by bank transfer.")
	doc.Text(72, 128, "It is a well-known street.")
	d := read(t, made(t, doc))
	l := d.Pages[0].Lines
	if len(l) != 3 || !l[0].Joins || l[1].Joins {
		t.Fatalf("%+v", l)
	}
	if a, b := l[0].Words[len(l[0].Words)-1].Box(), l[1].Words[0].Box(); a[0] < 3000 || b[0] > 1500 || b[1] < a[3] {
		t.Errorf("the word's two parts are at %v and %v", a, b)
	}
	if got := d.Text(); got != "The rent is due on the first of the month and is payable by bank transfer.\nIt is a well-known street." {
		t.Errorf("text %q", got)
	}
}

func TestRows(t *testing.T) {
	doc := fpdf.New("P", "pt", "A4", "")
	doc.AddPage()
	doc.SetFont("Helvetica", "", 11)
	for i, what := range []string{"Tax", "Total"} {
		doc.Text(72, 100+20*float64(i), what)
	}
	for i, much := range []string{"1.90", "24.90"} {
		doc.Text(400, 100+20*float64(i), much)
	}
	if got := read(t, made(t, doc)).Pages[0].Rows(); strings.Join(got, "|") != "Tax 1.90|Total 24.90" {
		t.Errorf("rows %q", got)
	}
}

// handmade is a PDF of one page from its objects 4 onwards: its content,
// then its font.
func handmade(content string, objs ...string) []byte {
	objs = append([]string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content)+1, content)}, objs...)
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	at := make([]int, len(objs))
	for i, o := range objs {
		at[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

func TestKinds(t *testing.T) {
	photo := image.NewGray(image.Rect(0, 0, 600, 800))
	for i := range photo.Pix {
		photo.Pix[i] = uint8(i / 7 % 200)
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, photo, nil); err != nil {
		t.Fatal(err)
	}
	doc := fpdf.New("P", "pt", "A4", "")
	doc.RegisterImageOptionsReader("scan", fpdf.ImageOptions{ImageType: "JPG"}, &jpg)
	doc.AddPage() // empty
	doc.AddPage()
	doc.ImageOptions("scan", 0, 0, 595, 842, false, fpdf.ImageOptions{ImageType: "JPG"}, 0, "")
	doc.SetFont("Helvetica", "", 9)
	doc.Text(20, 20, "Scanned by a phone") // a stamp does not make it text
	doc.AddPage()
	doc.ImageOptions("scan", 72, 72, 100, 130, false, fpdf.ImageOptions{ImageType: "JPG"}, 0, "")
	doc.Text(72, 300, "A photo of the shed")
	var kinds []string
	for _, p := range read(t, made(t, doc)).Pages {
		kinds = append(kinds, p.Kind)
	}
	if got := strings.Join(kinds, " "); got != "empty scan text" {
		t.Errorf("kinds: %s", got)
	}

	// A font whose map gives letters of a private area, as some writers'
	// do: the page looks right, and what a reader takes from it is nonsense
	cmap := "/CIDInit /ProcSet findresource begin 12 dict begin begincmap /CMapName /X def 1 begincodespacerange <00> <FF> endcodespacerange " +
		"1 beginbfrange <20> <7E> <E020> endbfrange endcmap end end"
	content := "BT /F1 12 Tf 72 720 Td 14 TL (" + filler + ") ' (" + filler + ") ' ET"
	bad := handmade(content, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /ToUnicode 6 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(cmap)+1, cmap))
	if p := read(t, bad).Pages[0]; p.Kind != Unreadable || p.Lines != nil {
		t.Errorf("a page of nonsense is %+v", p)
	}
	good := handmade(content, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	if p := read(t, good).Pages[0]; p.Kind != Text || len(p.Lines) != 2 {
		t.Errorf("the same page with letters is %+v", p)
	}
}

func TestDraw(t *testing.T) {
	doc := fpdf.New("P", "pt", fpdf.PageSizeA4, "")
	doc.AddPage()
	doc.SetFillColor(200, 0, 0)
	doc.Rect(0, 0, 595.28, 420.9, "F")
	raw := made(t, doc)
	ctx := context.Background()
	for _, d := range []Drawing{{Width: 500}, {Width: 500, JPEG: true}, {Side: 700}, {Width: 9000}} {
		b, err := Child(self(t)).Draw(ctx, raw, d)
		if err != nil {
			t.Fatal(err)
		}
		img, kind, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		switch {
		case d.JPEG != (kind == "jpeg"), d.Side > 0 && (h != 700 || w > 500), d.Width == 500 && w != 500, w > MaxWidth:
			t.Errorf("%+v is a %s of %d by %d", d, kind, w, h)
		}
		if r, g, _, _ := img.At(w/2, h/4).RGBA(); r>>8 < 180 || g>>8 > 30 {
			t.Errorf("the top half is %v", img.At(w/2, h/4))
		}
		if c := color.GrayModel.Convert(img.At(w/2, h*3/4)).(color.Gray); c.Y < 250 {
			t.Errorf("the bottom half is %v", c)
		}
	}
	if _, err := Child(self(t)).Draw(ctx, raw, Drawing{Page: 1, Width: 100}); err != ErrNoPage {
		t.Errorf("page 2 of 1: %v", err)
	}
	for _, d := range []Drawing{{Width: 500, JPEG: true, Parts: 2}, {Width: 500, JPEG: true, Parts: 2, Part: 1}, {Width: 1600, JPEG: true, Most: 12_000}} {
		b, err := InProcess{}.Draw(ctx, raw, d)
		if err != nil {
			t.Fatal(err)
		}
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		if d.Parts == 2 && (w != 500 || h < 360 || h > 390) || d.Most > 0 && len(b) > d.Most {
			t.Errorf("%+v is %d by %d in %d bytes", d, w, h, len(b))
		}
		// The second part begins with the end of the first one's red
		if r, g, _, _ := img.At(w/2, 8).RGBA(); d.Most == 0 && (r>>8 < 180 || g>>8 > 40) {
			t.Errorf("%+v begins with %v", d, img.At(w/2, 8))
		}
	}
	if _, err := (InProcess{}).Draw(ctx, raw, Drawing{Width: 100, Parts: 2, Part: 2}); err == nil {
		t.Error("a third half was drawn")
	}
	if imgs, err := Images(ctx, raw, 3, 300); err != nil || len(imgs) != 1 || imgs[0].Bounds().Dy() != 300 {
		t.Errorf("%d pictures, %v", len(imgs), err)
	}
}

func TestRefused(t *testing.T) {
	doc := fpdf.New("P", "pt", "A4", "")
	doc.SetProtection(0, "secret", "owner")
	doc.AddPage()
	open := fpdf.New("P", "pt", "A4", "")
	open.SetProtection(0, "", "owner") // anyone may read it, not change it
	open.AddPage()
	open.SetFont("Helvetica", "", 11)
	open.Text(72, 72, "Open to read")
	locked, opened := made(t, doc), made(t, open)
	for _, r := range []Reader{InProcess{}, Child(self(t))} {
		for want, raw := range map[error][]byte{
			ErrLocked: locked, ErrNotPDF: []byte("<html>"), ErrDamaged: []byte("%PDF-1.7\nnothing more"),
		} {
			if _, err := r.Read(context.Background(), raw, Options{}); err != want {
				t.Errorf("%T: %v, want %v", r, err, want)
			}
		}
		if d, err := r.Read(context.Background(), opened, Options{}); err != nil || d.Text() != "Open to read" {
			t.Errorf("%T: %q, %v", r, d.Text(), err)
		}
	}
}

func TestChild(t *testing.T) {
	raw := report(t, true)
	here := read(t, raw)
	there, err := Child(self(t)).Read(context.Background(), raw, Options{})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(here)
	b, _ := json.Marshal(there)
	if !bytes.Equal(a, b) {
		t.Errorf("a child reads it otherwise:\n%.300s\n%.300s", a, b)
	}
	some, err := Child(self(t)).Read(context.Background(), raw, Options{Pages: 2})
	if err != nil || some.Count != 6 || len(some.Pages) != 2 {
		t.Errorf("the first two pages: %d of %d, %v", len(some.Pages), some.Count, err)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := Child(self(t)).Read(ctx, raw, Options{}); !errors.Is(err, context.Canceled) {
		t.Errorf("called off: %v", err)
	}
}

// A page that ends the child is noted, and those after it are read.
func TestPageThatCrashes(t *testing.T) {
	crashing := func(how string) Reader {
		exe := filepath.Join(t.TempDir(), "reader")
		script := fmt.Sprintf("#!/bin/sh\n%s=%s exec '%s'\n", crashEnv, how, self(t))
		if err := os.WriteFile(exe, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		return Child(exe)
	}
	kinds := func(d Doc) (out string) {
		for _, p := range d.Pages {
			out += p.Kind + " "
		}
		return out
	}
	raw := []byte("%PDF-1.4")
	if d, err := crashing("page").Read(context.Background(), raw, Options{}); err != nil || kinds(d) != "text text failed text text " {
		t.Errorf("%s, %v", kinds(d), err)
	}
	for _, how := range []string{"every", "open"} {
		if _, err := crashing(how).Read(context.Background(), raw, Options{}); err != ErrDamaged {
			t.Errorf("one that crashes on %s: %v", how, err)
		}
	}
}

// A page that claims to be a mile wide is read, and drawn no larger than any.
func TestHugePage(t *testing.T) {
	raw := bytes.Replace(handmade("BT /F1 12 Tf 72 720 Td (Far away) Tj ET", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"),
		[]byte("[0 0 612 792]"), []byte("[0 0 4561920 9]"), 1)
	r := Child(self(t))
	if _, err := r.Read(context.Background(), raw, Options{}); err != nil {
		t.Error(err)
	}
	b, err := r.Draw(context.Background(), raw, Drawing{Width: MaxWidth})
	if err != nil {
		return // refused, which is as well
	}
	if img, _, err := image.Decode(bytes.NewReader(b)); err != nil || img.Bounds().Dx() > MaxWidth || img.Bounds().Dy() > maxHeight {
		t.Errorf("%v, %v", img.Bounds(), err)
	}
}

// BenchmarkChild is one small file, a child's start with it.
func BenchmarkChild(b *testing.B) {
	exe, err := os.Executable()
	if err != nil {
		b.Fatal(err)
	}
	raw := handmade("BT /F1 12 Tf 72 720 Td (Hello) Tj ET", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	if err := Prepare(context.Background(), exe); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := Child(exe).Read(context.Background(), raw, Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

// Files with bytes changed end in text or an error, never in a crash.
func TestDamaged(t *testing.T) {
	raw, r := report(t, true), rand.New(rand.NewSource(1))
	began, n := time.Now(), 0
	for ; n < 300 && time.Since(began) < 10*time.Second; n++ {
		bad := bytes.Clone(raw)
		for range 1 + r.Intn(20) {
			bad[8+r.Intn(len(bad)-8)] = byte(r.Intn(256))
		}
		if r.Intn(4) == 0 {
			bad = bad[:r.Intn(len(bad))]
		}
		_, _ = InProcess{}.Read(context.Background(), bad, Options{})
	}
	if got := read(t, raw); len(got.Pages) != 6 {
		t.Errorf("after %d damaged files a good one has %d pages", n, len(got.Pages))
	}
}

// TestCorpus reads the files testdata/corpus.txt names, where they are.
func TestCorpus(t *testing.T) {
	dir := os.Getenv("FOUNDATION_TEST_PDFS")
	if dir == "" {
		t.Skip("FOUNDATION_TEST_PDFS names no directory (testdata/corpus.txt)")
	}
	list, err := os.ReadFile("testdata/corpus.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(list)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(strings.TrimSpace(line), "\t")
		raw, err := os.ReadFile(filepath.Join(dir, f[1]))
		if err != nil {
			t.Error(err)
			continue
		}
		if sum := fmt.Sprintf("%x", sha256.Sum256(raw)); sum != f[0] {
			t.Errorf("%s is another file: %s", f[1], sum)
			continue
		}
		d, err := Child(self(t)).Read(context.Background(), raw, Options{})
		if err != nil {
			t.Errorf("%s: %v", f[1], err)
			continue
		}
		kinds, found := map[string]int{}, f[3] == "-"
		for _, p := range d.Pages {
			kinds[p.Kind]++
			for _, l := range p.Lines {
				found = found || l.Text == f[3]
			}
		}
		if got := strings.TrimSuffix(strings.TrimPrefix(fmt.Sprint(kinds), "map["), "]"); got != f[2] {
			t.Errorf("%s: %s, want %s", f[1], got, f[2])
		}
		if !found {
			t.Errorf("%s has no line %q", f[1], f[3])
		}
	}
}
