// Package receipt opens a receipt a person or a stranger sent (forge 55f-2):
// a photo or a PDF becomes text, where there is some, and a few small plain
// pictures a model can look at. The file is decoded only in a limited child
// process (Child); what it gives back was written again from the pixels, so
// nothing else in the file, such as where a photo was taken, comes along.
package receipt

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // a decoder
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // a decoder
)

// Limits on a receipt.
const (
	MaxBytes = 15 << 20 // the file's
	MaxText  = 12000    // characters given of a PDF's text
	// MaxPictures and MaxPictureBytes keep the pictures within what one
	// model call may show (chatservice.CheckImages).
	MaxPictures     = 3
	MaxPictureBytes = 360 << 10

	maxPixels  = 64 << 20 // of a photo; a phone's largest are 50 million
	maxPages   = 20
	side       = 1600 // a picture's longest side
	tallEnough = 2.2  // taller than this many widths, a picture is cut in parts
	leastText  = 40   // letters and digits that make a PDF's text worth reading
)

// Picture is one plain JPEG.
type Picture struct {
	MIME string `json:"mime"`
	Data []byte `json:"data"`
}

// Read is what a receipt's file holds.
type Read struct {
	Kind     string    `json:"kind"` // image or pdf
	Text     string    `json:"text,omitempty"`
	Pictures []Picture `json:"pictures,omitempty"`
	Pages    int       `json:"pages,omitempty"` // a PDF's
}

// Kind is what a file is by its own bytes: "image", "pdf", "heic" (which is
// not read) or "". Its name and its declared type are never believed.
func Kind(b []byte) string {
	head := b[:min(len(b), 1024)]
	switch {
	case bytes.HasPrefix(head, []byte{0xff, 0xd8, 0xff}), bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")),
		len(head) > 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		return "image"
	case bytes.HasPrefix(bytes.TrimLeft(head, "\x00\t\r\n \ufeff"), []byte("%PDF-")):
		return "pdf"
	case len(head) > 12 && string(head[4:8]) == "ftyp":
		switch string(head[8:12]) {
		case "heic", "heix", "hevc", "heim", "heis", "mif1", "msf1", "avif":
			return "heic"
		}
	}
	return ""
}

// Errors a person reads, on the receipt.
var (
	ErrKind     = errors.New("this file is not a photo (JPEG, PNG or WebP) or a PDF")
	ErrHEIC     = errors.New("this photo is in Apple's HEIC format, which cannot be read here: send it as a JPEG, or take a screenshot of it")
	ErrTooLarge = errors.New("this picture is too large to read")
	ErrPicture  = errors.New("this picture is damaged and could not be read")
	ErrPDF      = errors.New("this PDF is damaged and could not be read")
	ErrLocked   = errors.New("this PDF is locked with a password")
	ErrNothing  = errors.New("this PDF holds no text and no picture that can be read: take a photo of the receipt instead")
)

// Open reads one receipt. It runs in the calling process, so a server calls
// it only through Child.
func Open(raw []byte) (r Read, err error) {
	defer func() {
		if p := recover(); p != nil {
			r, err = Read{}, ErrPicture
			if Kind(raw) == "pdf" {
				err = ErrPDF
			}
		}
	}()
	if len(raw) > MaxBytes {
		return Read{}, ErrTooLarge
	}
	switch Kind(raw) {
	case "image":
		img, err := decode(raw)
		if err != nil {
			return Read{}, err
		}
		return Read{Kind: "image", Pictures: pictures(parts(img))}, nil
	case "pdf":
		return openPDF(raw)
	case "heic":
		return Read{}, ErrHEIC
	}
	return Read{}, ErrKind
}

// decode is a photo's pixels, turned the way it was held.
func decode(raw []byte) (image.Image, error) {
	c, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrPicture
	}
	most := maxPixels
	if format != "jpeg" {
		most /= 2 // four bytes a pixel, where a JPEG is decoded into one or two
	}
	if c.Width <= 0 || c.Height <= 0 || c.Width > most/c.Height {
		return nil, ErrTooLarge
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrPicture
	}
	img = shrink(img, maxSide(img))
	if format == "jpeg" {
		img = turn(img, orientation(raw))
	}
	return img, nil
}

// maxSide is how long the longest side may stay: a till roll is kept longer,
// since it is cut into parts that are each made side long.
func maxSide(img image.Image) int {
	b := img.Bounds()
	long, short := max(b.Dx(), b.Dy()), max(min(b.Dx(), b.Dy()), 1)
	if float64(long) > tallEnough*float64(short) {
		return side * MaxPictures
	}
	return side
}

// shrink draws img on white with its longest side at most n; a smaller
// picture keeps its size.
func shrink(img image.Image, n int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if long := max(w, h); long > n {
		w, h = max(1, w*n/long), max(1, h*n/long)
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	// Text stays legible only when every pixel counts, as CatmullRom does
	draw.CatmullRom.Scale(out, out.Bounds(), img, b, draw.Over, nil)
	return out
}

// parts cuts a picture much taller than wide, such as a long till roll, into
// at most MaxPictures from top to bottom, overlapping a little so that no
// line is lost at a cut.
func parts(img image.Image) []image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if float64(h) <= tallEnough*float64(w) {
		return []image.Image{img}
	}
	n := MaxPictures
	if float64(h) < 2*tallEnough*float64(w) {
		n = 2
	}
	over := h / n / 12
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return []image.Image{img}
	}
	out := make([]image.Image, 0, n)
	for i := range n {
		top, end := b.Min.Y+max(0, i*h/n-over), b.Min.Y+min(h, (i+1)*h/n+over)
		out = append(out, sub.SubImage(image.Rect(b.Min.X, top, b.Max.X, end)))
	}
	return out
}

// pictures writes each as a JPEG, all of them within MaxPictureBytes.
func pictures(imgs []image.Image) []Picture {
	imgs = imgs[:min(len(imgs), MaxPictures)]
	out := make([]Picture, 0, len(imgs))
	for _, img := range imgs {
		out = append(out, Picture{MIME: "image/jpeg", Data: encode(img, MaxPictureBytes/len(imgs))})
	}
	return out
}

func encode(img image.Image, most int) []byte {
	for n := side; ; n = n * 3 / 4 {
		small := shrink(img, n)
		for _, q := range []int{82, 70, 55} {
			var b bytes.Buffer
			if err := jpeg.Encode(&b, small, &jpeg.Options{Quality: q}); err != nil {
				panic(err) // a buffer never fails
			}
			if b.Len() <= most || n < 200 {
				return b.Bytes()
			}
		}
	}
}

// orientation is how a JPEG's EXIF says it was held, 1 to 8; 1 without one.
func orientation(b []byte) int {
	for i := 2; i+4 <= len(b) && b[i] == 0xff; {
		marker, n := b[i+1], int(binary.BigEndian.Uint16(b[i+2:]))
		if marker == 0xda || n < 2 || i+2+n > len(b) {
			break
		}
		seg := b[i+4 : i+2+n]
		i += 2 + n
		if marker != 0xe1 || len(seg) < 14 || string(seg[:6]) != "Exif\x00\x00" {
			continue
		}
		t := seg[6:]
		var o binary.ByteOrder = binary.LittleEndian
		if string(t[:2]) == "MM" {
			o = binary.BigEndian
		}
		at := int(o.Uint32(t[4:]))
		if at < 8 || at+2 > len(t) {
			break
		}
		for k, count := at+2, int(o.Uint16(t[at:])); count > 0 && k+12 <= len(t); k, count = k+12, count-1 {
			if o.Uint16(t[k:]) == 0x0112 {
				if v := int(o.Uint16(t[k+8:])); v >= 1 && v <= 8 {
					return v
				}
				return 1
			}
		}
		break
	}
	return 1
}

// turn is img as it was seen, from an EXIF orientation.
func turn(img image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	ow, oh := w, h
	if o >= 5 {
		ow, oh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := range h {
		for x := range w {
			var tx, ty int
			switch o {
			case 2:
				tx, ty = w-1-x, y
			case 3:
				tx, ty = w-1-x, h-1-y
			case 4:
				tx, ty = x, h-1-y
			case 5:
				tx, ty = y, x
			case 6:
				tx, ty = h-1-y, x
			case 7:
				tx, ty = h-1-y, w-1-x
			case 8:
				tx, ty = y, w-1-x
			}
			out.Set(tx, ty, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out
}

// openPDF reads a PDF's text, and its scanned pages when it has next to none.
func openPDF(raw []byte) (Read, error) {
	doc, err := pdf.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		if s := strings.ToLower(err.Error()); strings.Contains(s, "encrypt") || strings.Contains(s, "password") {
			return Read{}, ErrLocked
		}
		return Read{}, ErrPDF
	}
	r := Read{Kind: "pdf", Pages: doc.NumPage()}
	var b strings.Builder
	for i := 1; i <= min(r.Pages, maxPages) && b.Len() < 4*MaxText; i++ {
		if t := pageText(doc.Page(i)); t != "" {
			b.WriteString(t + "\n\n")
		}
	}
	r.Text = clean(b.String())
	if worth(r.Text) {
		return r, nil
	}
	imgs := scans(raw)
	if len(imgs) == 0 {
		// A short text with nothing scanned under it is the receipt
		if r.Text != "" {
			return r, nil
		}
		return Read{}, ErrNothing
	}
	if len(imgs) == 1 {
		imgs = parts(imgs[0])
	}
	r.Pictures = pictures(imgs)
	return r, nil
}

// pageText is a page's text by its lines, so that a total stands beside its
// amount as it does on the page: its letters where they are drawn, or, where
// that finds fewer, its text in the order the file holds it.
func pageText(p pdf.Page) string {
	if p.V.IsNull() {
		return ""
	}
	drawn := guarded(func() string { return lines(p.Content().Text) })
	held := guarded(func() string {
		rows, err := p.GetTextByRow()
		if err != nil {
			return ""
		}
		var b strings.Builder
		for _, row := range rows {
			for _, t := range row.Content {
				if s := strings.TrimSpace(t.S); s != "" {
					b.WriteString(s + " ")
				}
			}
			b.WriteString("\n")
		}
		return b.String()
	})
	if letters(held) > letters(drawn)+letters(drawn)/10 {
		return held
	}
	return drawn
}

// guarded is what read gives, or nothing: the reader panics on some files.
func guarded(read func() string) (out string) {
	defer func() {
		if recover() != nil {
			out = ""
		}
	}()
	return read()
}

// lines puts a page's letters in lines from the top, each from the left, with
// a space where there is a gap.
func lines(ts []pdf.Text) string {
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].Y > ts[j].Y })
	var b strings.Builder
	for i := 0; i < len(ts); {
		j := i + 1
		for j < len(ts) && ts[i].Y-ts[j].Y <= max(ts[i].FontSize, 4)/3 {
			j++
		}
		row := ts[i:j]
		sort.SliceStable(row, func(a, b int) bool { return row[a].X < row[b].X })
		end := row[0].X
		for _, t := range row {
			if t.X-end > max(t.FontSize, 4)/5 {
				b.WriteByte(' ')
			}
			b.WriteString(t.S)
			end = t.X + t.W
		}
		b.WriteByte('\n')
		i = j
	}
	return b.String()
}

// worth is whether a PDF's text is more than a stamp on a scan.
func worth(s string) bool { return letters(s) >= leastText }

func letters(s string) (n int) {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
		}
	}
	return n
}

var (
	imageObject = regexp.MustCompile(`/Subtype\s*/Image\b`)
	dictNumber  = regexp.MustCompile(`/(Width|Height|BitsPerComponent|Predictor)\s+(\d{1,6})\b`)
)

// scans are the page-sized pictures a PDF holds, in the file's order: most
// scanners write one a page. A picture's stream is never inside another, so
// each is found by its own dictionary without following the file's table,
// which a scanner's app may have written wrong. JPEGs and pictures packed
// without loss are read; fax and JBIG2 scans are not.
func scans(raw []byte) []image.Image {
	var out []image.Image
	for _, at := range imageObject.FindAllIndex(raw, 200) {
		if len(out) == MaxPictures {
			break
		}
		start := bytes.LastIndex(raw[max(0, at[0]-4096):at[0]], []byte("obj"))
		length := bytes.Index(raw[at[1]:min(len(raw), at[1]+4096)], []byte("stream"))
		if start < 0 || length < 0 {
			continue
		}
		dict := raw[max(0, at[0]-4096)+start : at[1]+length]
		body := raw[at[1]+length+len("stream"):]
		body = bytes.TrimPrefix(bytes.TrimPrefix(body, []byte("\r")), []byte("\n"))
		n := map[string]int{}
		for _, m := range dictNumber.FindAllSubmatch(dict, -1) {
			n[string(m[1])], _ = strconv.Atoi(string(m[2]))
		}
		w, h := n["Width"], n["Height"]
		if w < 300 || h < 300 || w > maxPixels/h {
			continue
		}
		var img image.Image
		switch {
		case bytes.HasPrefix(body, []byte{0xff, 0xd8, 0xff}):
			img, _ = decode(body)
		case bytes.Contains(dict, []byte("FlateDecode")) && !bytes.Contains(dict, []byte("/Indexed")) && w <= maxPixels/2/h:
			img = unpacked(body, w, h, n["BitsPerComponent"], n["Predictor"] >= 10)
		}
		if img != nil {
			out = append(out, shrink(img, maxSide(img)))
		}
	}
	return out
}

// unpacked is a picture kept without loss: black and white, grey or colour,
// which its size tells; nil for any other.
func unpacked(body []byte, w, h, bits int, filtered bool) image.Image {
	z, err := zlib.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	pix, _ := io.ReadAll(io.LimitReader(z, int64(w*h*3+h+1)))
	row := len(pix) / h
	if row*h != len(pix) {
		return nil
	}
	if filtered {
		row--
	}
	deep := 0
	switch {
	case bits == 8 && row == w:
		deep = 1
	case bits == 8 && row == 3*w:
		deep = 3
	case bits == 1 && row == (w+7)/8:
	default:
		return nil
	}
	if filtered && !unfilter(pix, row, h, max(deep, 1)) {
		return nil
	}
	if deep == 1 {
		return &image.Gray{Pix: pix, Stride: w, Rect: image.Rect(0, 0, w, h)}
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			o := 4 * (y*w + x)
			if deep == 3 {
				copy(out.Pix[o:o+3], pix[y*row+3*x:])
			} else {
				v := -(pix[y*row+x/8] >> (7 - x%8) & 1) // 0 is black, 1 white
				out.Pix[o], out.Pix[o+1], out.Pix[o+2] = v, v, v
			}
			out.Pix[o+3] = 0xff
		}
	}
	return out
}

// unfilter undoes PNG's row filters in place, leaving the rows one after
// the other.
func unfilter(pix []byte, row, h, deep int) bool {
	prev := make([]byte, row)
	for y := range h {
		kind, cur := pix[y*(row+1)], pix[y*(row+1)+1:(y+1)*(row+1)]
		for x := range cur {
			var a, b, c int
			if b = int(prev[x]); x >= deep {
				a, c = int(cur[x-deep]), int(prev[x-deep])
			}
			switch kind {
			case 0:
			case 1:
				cur[x] += byte(a)
			case 2:
				cur[x] += byte(b)
			case 3:
				cur[x] += byte((a + b) / 2)
			case 4:
				cur[x] += byte(paeth(a, b, c))
			default:
				return false
			}
		}
		copy(prev, cur)
		copy(pix[y*row:], cur)
	}
	return true
}

func paeth(a, b, c int) int {
	p := a + b - c
	pa, pb, pc := max(p-a, a-p), max(p-b, b-p), max(p-c, c-p)
	switch {
	case pa <= pb && pa <= pc:
		return a
	case pb <= pc:
		return b
	}
	return c
}

// clean is text a model and a person can read, cut to MaxText.
func clean(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > MaxText {
		s = string([]rune(s)[:MaxText])
	}
	return s
}
