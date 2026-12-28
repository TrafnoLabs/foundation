// Package receipt opens a receipt a person or a stranger sent (forge 55f-2):
// a photo or a PDF becomes text, where there is some, and a few small plain
// pictures a model can look at. The file is decoded only in a limited child
// process (Child); what it gives back was written again from the pixels, so
// nothing else in the file, such as where a photo was taken, comes along.
package receipt

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
	"github.com/SgtFlame/foundation/backend/features/text/picture"
)

// Limits on a receipt.
const (
	MaxBytes = 15 << 20 // the file's
	MaxText  = 12000    // characters given of a PDF's text
	// MaxPictures and MaxPictureBytes keep the pictures within what one
	// model call may show (chatservice.CheckImages).
	MaxPictures     = 3
	MaxPictureBytes = 360 << 10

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
	ErrTooLarge = picture.ErrTooLarge
	ErrPicture  = picture.ErrDamaged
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
func decode(raw []byte) (image.Image, error) { return picture.Decode(raw, maxSide) }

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
		small := picture.Shrink(img, n)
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

// openPDF reads a PDF's text, and draws its pages when that is next to none.
// The file goes through the PDF reader in this process, which is the child.
func openPDF(raw []byte) (Read, error) {
	ctx := context.Background()
	doc, err := pdfread.InProcess{}.Read(ctx, raw, pdfread.Options{Pages: maxPages})
	switch {
	case errors.Is(err, pdfread.ErrLocked):
		return Read{}, ErrLocked
	case errors.Is(err, pdfread.ErrDamaged):
		return Read{}, ErrPDF
	case err != nil:
		return Read{}, err
	}
	r := Read{Kind: "pdf", Pages: doc.Count}
	var b strings.Builder
	draw := false
	for i, p := range doc.Pages {
		draw = draw || i < MaxPictures && (p.Kind == pdfread.Scan || p.Kind == pdfread.Unreadable)
		if rows := p.Rows(); len(rows) > 0 && b.Len() < 4*MaxText {
			b.WriteString(strings.Join(rows, "\n") + "\n\n")
		}
	}
	r.Text = clean(b.String())
	if worth(r.Text) {
		return r, nil
	}
	if !draw {
		// A short text with nothing scanned under it is the receipt
		if r.Text != "" {
			return r, nil
		}
		return Read{}, ErrNothing
	}
	long := side
	if p := doc.Pages[0]; p.Height > tallEnough*p.Width {
		long = side * MaxPictures // a till roll, cut into parts below
	}
	imgs, err := pdfread.Images(ctx, raw, MaxPictures, long)
	if err != nil {
		return Read{}, ErrPDF
	}
	if len(imgs) == 1 {
		imgs = parts(imgs[0])
	}
	r.Pictures = pictures(imgs)
	return r, nil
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
