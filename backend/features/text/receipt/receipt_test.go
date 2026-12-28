package receipt

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"os"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/text/pdfdoc"
	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
	"github.com/go-pdf/fpdf"
)

func TestMain(m *testing.M) {
	if pdfread.ChildRequested() {
		pdfread.ServeChild()
	}
	if ChildRequested() {
		ServeChild()
		return
	}
	os.Exit(m.Run())
}

func child(t *testing.T, raw []byte) (Read, error) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Child(exe)(context.Background(), raw)
}

// photo is a picture whose top left quarter is red and whose noise makes a
// JPEG of it large.
func photo(w, h int) image.Image {
	r := rand.New(rand.NewSource(1))
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			n := uint8(r.Intn(60))
			c := color.RGBA{190 + n, 190 + n, 190 + n, 255}
			if x < w/2 && y < h/2 {
				c = color.RGBA{200 + n/2, n / 2, n / 2, 255}
			}
			m.SetRGBA(x, y, c)
		}
	}
	return m
}

func jpg(t *testing.T, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// held is a JPEG with the EXIF orientation o, as a phone writes it.
func held(raw []byte, o uint16) []byte {
	tiff := []byte("II*\x00\x08\x00\x00\x00\x01\x00")
	e := binary.LittleEndian
	tiff = e.AppendUint16(tiff, 0x0112)
	tiff = e.AppendUint16(tiff, 3)
	tiff = e.AppendUint32(tiff, 1)
	tiff = e.AppendUint32(tiff, uint32(o))
	tiff = append(tiff, 0, 0, 0, 0)
	seg := append([]byte("Exif\x00\x00"), tiff...)
	out := append([]byte{}, raw[:2]...)
	out = append(out, 0xff, 0xe1)
	out = binary.BigEndian.AppendUint16(out, uint16(len(seg)+2))
	return append(append(out, seg...), raw[2:]...)
}

func pictureOf(t *testing.T, p Picture) image.Image {
	t.Helper()
	m, err := jpeg.Decode(bytes.NewReader(p.Data))
	if err != nil || p.MIME != "image/jpeg" {
		t.Fatalf("%s: %v", p.MIME, err)
	}
	return m
}

func red(m image.Image, x, y int) bool {
	r, g, _, _ := m.At(x, y).RGBA()
	return r > 0x9000 && g < 0x6000
}

func TestPhotos(t *testing.T) {
	raw := jpg(t, photo(2400, 1800))
	r, err := child(t, raw)
	if err != nil || r.Kind != "image" || len(r.Pictures) != 1 || r.Text != "" {
		t.Fatalf("%v %d", err, len(r.Pictures))
	}
	m := pictureOf(t, r.Pictures[0])
	if b := m.Bounds(); b.Dx() < b.Dy() || b.Dx() > side || len(r.Pictures[0].Data) > MaxPictureBytes || !red(m, 20, 20) {
		t.Fatalf("%v, %d bytes", b, len(r.Pictures[0].Data))
	}
	// Held upright, a phone writes the picture on its side and says so; and
	// what it says of where it was taken does not come along
	r, err = child(t, held(raw, 6))
	if err != nil {
		t.Fatal(err)
	}
	m = pictureOf(t, r.Pictures[0])
	b := m.Bounds()
	if b.Dx() > b.Dy() || !red(m, b.Dx()-20, 20) || red(m, 20, 20) || bytes.Contains(r.Pictures[0].Data, []byte("Exif")) {
		t.Fatalf("not turned: %v", b)
	}
	// A long till roll is cut in parts, top to bottom, each still legible
	r, err = child(t, jpg(t, photo(900, 5400)))
	if err != nil || len(r.Pictures) != MaxPictures {
		t.Fatalf("%v, %d pictures", err, len(r.Pictures))
	}
	total := 0
	for i, p := range r.Pictures {
		m, total = pictureOf(t, p), total+len(p.Data)
		if b := m.Bounds(); b.Dx() < 400 || red(m, 10, 10) != (i < 2) {
			t.Fatalf("part %d is %v", i, b)
		}
	}
	if total > MaxPictureBytes {
		t.Fatalf("%d bytes together", total)
	}
	// A small one is not made larger, and one with see-through parts is on white
	var small bytes.Buffer
	_ = png.Encode(&small, image.NewNRGBA(image.Rect(0, 0, 320, 400)))
	r, err = child(t, small.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	m = pictureOf(t, r.Pictures[0])
	if v, _, _, _ := m.At(5, 5).RGBA(); m.Bounds().Dx() != 320 || v < 0xf000 {
		t.Fatalf("%v %x", m.Bounds(), v)
	}
}

func TestPDFs(t *testing.T) {
	raw, err := pdfdoc.PDF(pdfdoc.Doc{Title: "Receipt", Blocks: []pdfdoc.Block{
		{Type: "heading", Text: "Paper & Ink", Level: 1},
		{Type: "text", Text: "3 December 2026"},
		{Type: "totals", Items: []pdfdoc.Total{{Label: "Tax", Value: "1.90"}, {Label: "Total", Value: "$24.90", Bold: true}}},
		{Type: "text", Text: "Thank you for shopping with us, come again soon."},
	}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := child(t, raw)
	if err != nil || r.Kind != "pdf" || r.Pages != 1 || len(r.Pictures) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	for _, want := range []string{"Paper & Ink", "3 December 2026", "Total $24.90"} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("no %q in %q", want, r.Text)
		}
	}
	// A scan has pictures in place of text, whichever way it keeps them
	for _, kind := range []string{"JPG", "PNG"} {
		var img bytes.Buffer
		if kind == "JPG" {
			img.Write(jpg(t, photo(1000, 1400)))
		} else {
			// Without an alpha channel, as a scanner writes it
			flat := image.NewGray(image.Rect(0, 0, 1000, 1400))
			for i := range flat.Pix {
				flat.Pix[i] = 0xd0
				if i%1000 < 500 && i/1000 < 700 {
					flat.Pix[i] = byte(i % 50)
				}
			}
			if err := png.Encode(&img, flat); err != nil {
				t.Fatal(err)
			}
		}
		doc := fpdf.New("P", "pt", "A4", "")
		for i := range 2 {
			doc.AddPage()
			name := kind + string(rune('0'+i))
			doc.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: kind}, bytes.NewReader(img.Bytes()))
			doc.ImageOptions(name, 0, 0, 595, 842, false, fpdf.ImageOptions{ImageType: kind}, 0, "")
		}
		var b bytes.Buffer
		if err := doc.Output(&b); err != nil {
			t.Fatal(err)
		}
		r, err := child(t, b.Bytes())
		if err != nil || len(r.Pictures) == 0 {
			t.Fatalf("%s: %v, %d pictures", kind, err, len(r.Pictures))
		}
		m := pictureOf(t, r.Pictures[0])
		dark, _, _, _ := m.At(20, 20).RGBA()
		light, _, _, _ := m.At(m.Bounds().Dx()-20, 20).RGBA()
		if m.Bounds().Dx() < 500 || (kind == "JPG") != red(m, 20, 20) || kind == "PNG" && (dark > 0x6000 || light < 0xb000) {
			t.Fatalf("%s: %v", kind, m.Bounds())
		}
	}
	// A page with neither is said to be so
	doc := fpdf.New("P", "pt", "A4", "")
	doc.AddPage()
	var b bytes.Buffer
	_ = doc.Output(&b)
	refused(t, b.Bytes(), ErrNothing)
}

func refused(t *testing.T, raw []byte, want error) {
	t.Helper()
	_, err := child(t, raw)
	var u Unreadable
	if !errors.As(err, &u) || want != nil && err.Error() != want.Error() {
		t.Fatalf("got %v, want %v", err, want)
	}
}

func TestDamagedAndHostileFiles(t *testing.T) {
	// One whose pages lead back to themselves is taken for an empty page
	refused(t, []byte("%PDF-1.7\n1 0 obj\n<< /Type /Catalog /Pages 1 0 R >>\nendobj\ntrailer\n<< /Root 1 0 R >>\nstartxref\n9\n%%EOF"), ErrNothing)
	refused(t, append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("(((<<[["), 50_000)...), ErrPDF)
	refused(t, jpg(t, photo(300, 300))[:900], ErrPicture)
	refused(t, []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"), ErrHEIC)
	refused(t, []byte("<html>Total 24.90</html>"), ErrKind)
	refused(t, nil, ErrKind)
	refused(t, append(jpg(t, photo(50, 50)), make([]byte, MaxBytes)...), ErrTooLarge)
	// A PNG that says it is 60000 by 60000 is refused before it is unpacked
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, 4, 4)))
	bomb := b.Bytes()
	binary.BigEndian.PutUint32(bomb[16:], 60000)
	binary.BigEndian.PutUint32(bomb[20:], 60000)
	binary.BigEndian.PutUint32(bomb[29:], crc32.ChecksumIEEE(bomb[12:29]))
	refused(t, bomb, ErrTooLarge)
	// A child that dies says nothing about the server, and the next one works
	exe := "/bin/false"
	if _, err := Child(exe)(context.Background(), jpg(t, photo(50, 50))); err == nil {
		t.Fatal("a child that died gave a receipt")
	}
	if _, err := child(t, jpg(t, photo(400, 400))); err != nil {
		t.Fatal(err)
	}
}

// A total stands beside its amount whatever order the file draws them in,
// and a short receipt with no scan under it is read as it is.
func TestLinesOfAPDF(t *testing.T) {
	doc := fpdf.New("P", "pt", "A4", "")
	doc.AddPage()
	doc.SetFont("Helvetica", "", 10)
	doc.Text(300, 100, "$24.90")
	doc.Text(50, 100, "Total")
	doc.Text(50, 80, "Paper Shop")
	var b bytes.Buffer
	if err := doc.Output(&b); err != nil {
		t.Fatal(err)
	}
	r, err := openPDF(b.Bytes())
	if err != nil || r.Text != "Paper Shop\nTotal $24.90" || len(r.Pictures) > 0 {
		t.Fatalf("%q, %d pictures, %v", r.Text, len(r.Pictures), err)
	}
}
