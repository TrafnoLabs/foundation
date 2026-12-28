package pdfread

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	pdfiumerrors "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	scale "golang.org/x/image/draw"
)

// cacheEnv names the directory the compiled engine is kept in, for a child
// that has no other environment.
const cacheEnv = "FOUNDATION_PDF_ENGINE_CACHE"

// engineMemory is the most the engine may use: 512 MB, in pages of 64 KB.
const engineMemory = 512 << 20 / (64 << 10)

// cacheDir is where the engine is kept compiled: that takes some 4 s, and
// starting it from there a tenth of one. It holds machine code this program
// runs, so it is a directory of its own that nobody else may write; one that
// lasts as long as this process when there is no better place, and "" when
// there is none at all.
var cacheDir = sync.OnceValue(func() string {
	own := func(dir string) bool {
		if os.MkdirAll(dir, 0o700) != nil {
			return false
		}
		st, err := os.Lstat(dir)
		return err == nil && st.IsDir() && st.Mode().Perm()&0o022 == 0
	}
	if dir := os.Getenv(cacheEnv); dir != "" {
		if own(dir) {
			return dir
		}
		return ""
	}
	// The serve units name a cache directory of theirs for LanceDB
	base := os.Getenv("LANCEDB_C_CACHE_DIR")
	if base == "" {
		if dir, err := os.UserCacheDir(); err == nil {
			base = filepath.Join(dir, "axiom")
		}
	}
	if base != "" {
		if dir := filepath.Join(base, "pdfium"); own(dir) {
			return dir
		}
	}
	dir, err := os.MkdirTemp("", "pdfium-")
	if err != nil {
		return ""
	}
	return dir
})

// engine is PDFium in this process, started when it is first used.
type engine struct {
	mu   sync.Mutex
	pool pdfium.Pool
}

var process engine

func (e *engine) start() (pdfium.Pdfium, error) {
	if e.pool == nil {
		conf := wazero.NewRuntimeConfig().
			WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
			WithMemoryLimitPages(engineMemory)
		if dir := cacheDir(); dir != "" {
			if cache, err := wazero.NewCompilationCacheWithDir(dir); err == nil {
				conf = conf.WithCompilationCache(cache)
			}
		}
		// Without an FSConfig the library shows the engine every file there is
		pool, err := webassembly.Init(webassembly.Config{MaxIdle: 1, MaxTotal: 1, RuntimeConfig: conf,
			FSConfig: wazero.NewFSConfig(), Stdout: io.Discard, Stderr: io.Discard})
		if err != nil {
			return nil, fmt.Errorf("starting the PDF engine: %w", err)
		}
		e.pool = pool
	}
	return e.pool.GetInstance(30 * time.Second)
}

// with opens a file and gives it to use. Each file has an engine of its own,
// so nothing one leaves behind reaches the next.
func (e *engine) with(raw []byte, use func(f *file) error) (err error) {
	if err := check(raw); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	in, err := e.start()
	if err != nil {
		return err
	}
	defer func() {
		if recover() != nil {
			err = ErrDamaged
		}
		if in.Close() != nil {
			e.pool = nil // broken by the file: a new one next time
		}
	}()
	doc, err := in.OpenDocument(&requests.OpenDocument{File: &raw})
	switch {
	case errors.Is(err, pdfiumerrors.ErrPassword), errors.Is(err, pdfiumerrors.ErrSecurity):
		return ErrLocked
	case err != nil:
		return ErrDamaged
	}
	n, err := in.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil || n.PageCount < 1 {
		return ErrDamaged
	}
	return use(&file{in: in, doc: doc.Document, count: n.PageCount})
}

type file struct {
	in    pdfium.Pdfium
	doc   references.FPDF_DOCUMENT
	count int
}

func (f *file) at(i int) requests.Page {
	return requests.Page{ByIndex: &requests.PageByIndex{Document: f.doc, Index: i}}
}

// about is the file without its pages.
func (f *file) about() Doc {
	d := Doc{Count: f.count}
	tags := []string{"Title"}
	if m, err := f.in.GetMetaData(&requests.GetMetaData{Document: f.doc, Tags: &tags}); err == nil && len(m.Tags) == 1 {
		d.Title = tidy(m.Tags[0].Value, 300)
	}
	if b, err := f.in.GetBookmarks(&requests.GetBookmarks{Document: f.doc}); err == nil {
		var add func(of []responses.GetBookmarksBookmark, level int)
		add = func(of []responses.GetBookmarksBookmark, level int) {
			for _, x := range of {
				if len(d.Outline) == maxOutline {
					return
				}
				to := x.DestInfo
				if to == nil && x.ActionInfo != nil {
					to = x.ActionInfo.DestInfo
				}
				if title := tidy(x.Title, 300); title != "" && to != nil && to.PageIndex >= 0 && to.PageIndex < f.count {
					d.Outline = append(d.Outline, Entry{Title: title, Level: level, Page: to.PageIndex})
				}
				add(x.Children, level+1)
			}
		}
		add(b.Bookmarks, 1)
	}
	return d
}

// page reads one page; one that cannot be is Failed.
func (f *file) page(i int) (p Page) {
	defer func() {
		if recover() != nil {
			p = Page{Kind: Failed}
		}
	}()
	size, err := f.in.GetPageSize(&requests.GetPageSize{Page: f.at(i)})
	if err != nil {
		return Page{Kind: Failed}
	}
	p = Page{Width: round(size.Width), Height: round(size.Height)}
	text, err := f.in.GetPageTextStructured(&requests.GetPageTextStructured{Page: f.at(i), Mode: requests.GetPageTextStructuredModeChars,
		CollectFontInformation: true})
	if err != nil {
		p.Kind = Failed
		return p
	}
	place, err := f.placer(i)
	if err != nil {
		p.Kind = Failed
		return p
	}
	p.Lines = linesOf(text.Chars[:min(len(text.Chars), maxPageChars)], place)
	n := count(p.Lines)
	switch {
	case n.nonsense():
		p.Kind, p.Lines = Unreadable, nil
	case n.letters >= 100:
		p.Kind = Text
	default:
		covered, drawn := f.drawn(i, size.Width*size.Height)
		switch {
		case covered && n.letters < 100, drawn && n.letters == 0:
			p.Kind = Scan
		case n.letters == 0:
			p.Kind = Empty
		default:
			p.Kind = Text
		}
	}
	return p
}

// placer turns a point of a page as the file holds it into its place on the
// page as it is shown, whatever way that is turned and cropped; one
// cut off is outside 0 to Scale.
func (f *file) placer(i int) (func(x, y float64) (int, int), error) {
	const big = 1_000_000
	to := func(x, y float64) (float64, float64, error) {
		d, err := f.in.FPDF_PageToDevice(&requests.FPDF_PageToDevice{Page: f.at(i), SizeX: big, SizeY: big, PageX: x, PageY: y})
		if err != nil {
			return 0, 0, err
		}
		return float64(d.DeviceX) / big * Scale, float64(d.DeviceY) / big * Scale, nil
	}
	const step = 1000.0
	x0, y0, err := to(0, 0)
	if err != nil {
		return nil, err
	}
	x1, y1, _ := to(step, 0)
	x2, y2, _ := to(0, step)
	return func(x, y float64) (int, int) {
		return int(math.Round(x0 + (x1-x0)*x/step + (x2-x0)*y/step)), int(math.Round(y0 + (y1-y0)*x/step + (y2-y0)*y/step))
	}, nil
}

// drawn is whether pictures cover much of a page, and whether it holds a
// picture or enough drawn shapes to be writing.
func (f *file) drawn(i int, area float64) (covered, some bool) {
	n, err := f.in.FPDFPage_CountObjects(&requests.FPDFPage_CountObjects{Page: f.at(i)})
	if err != nil {
		return false, false
	}
	shapes, pictures, size := 0, 0, 0.0
	for j := range min(n.Count, 2000) {
		o, err := f.in.FPDFPage_GetObject(&requests.FPDFPage_GetObject{Page: f.at(i), Index: j})
		if err != nil {
			continue
		}
		t, err := f.in.FPDFPageObj_GetType(&requests.FPDFPageObj_GetType{PageObject: o.PageObject})
		if err != nil {
			continue
		}
		switch t.Type {
		case enums.FPDF_PAGEOBJ_IMAGE:
			if b, err := f.in.FPDFPageObj_GetBounds(&requests.FPDFPageObj_GetBounds{PageObject: o.PageObject}); err == nil {
				size += float64(b.Right-b.Left) * float64(b.Top-b.Bottom)
			}
			pictures++
		case enums.FPDF_PAGEOBJ_PATH, enums.FPDF_PAGEOBJ_FORM:
			shapes++
		}
	}
	return size > area*0.4, pictures > 0 || shapes > 20
}

// draw is a page as a picture of the engine's memory: use it before anything
// else is asked of the file.
func (f *file) draw(d Drawing, use func(image.Image) error) error {
	if d.Page < 0 || d.Page >= f.count {
		return ErrNoPage
	}
	w, h := min(max(d.Width, 16), MaxWidth), maxHeight
	if d.Side > 0 {
		w, h = min(max(d.Side, 16), MaxWidth), min(max(d.Side, 16), maxHeight)
	}
	r, err := f.in.RenderPageInPixels(&requests.RenderPageInPixels{Page: f.at(d.Page), Width: w, Height: h,
		RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT})
	if err != nil {
		return ErrDamaged
	}
	defer r.Cleanup()
	return use(r.Result.RenderedImage)
}

// InProcess reads in this process, for tests and inside a child that was
// started for something else.
type InProcess struct{}

// Read reads a file's pages.
func (InProcess) Read(_ context.Context, raw []byte, o Options) (d Doc, err error) {
	err = process.with(raw, func(f *file) error {
		d = f.about()
		for i := range min(f.count, o.most()) {
			d.Pages = append(d.Pages, f.page(i))
		}
		return nil
	})
	if err != nil {
		return Doc{}, err
	}
	if !someRead(d) {
		return Doc{}, ErrDamaged
	}
	finish(&d)
	return d, nil
}

// Draw makes the picture of one page.
func (InProcess) Draw(_ context.Context, raw []byte, d Drawing) (out []byte, err error) {
	err = process.with(raw, func(f *file) error {
		return f.draw(d, func(img image.Image) error {
			if img, err = d.cut(img); err != nil {
				return err
			}
			if d.JPEG {
				out, err = d.jpeg(img)
				return err
			}
			var b bytes.Buffer
			err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img)
			out = b.Bytes()
			return err
		})
	})
	return out, err
}

// overlap is how much of a part's length its neighbour shows too.
const overlap = 0.06

// cut is the part of the page to show.
func (d Drawing) cut(img image.Image) (image.Image, error) {
	if d.Parts <= 1 {
		return img, nil
	}
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok || d.Parts > MaxParts || d.Part < 0 || d.Part >= d.Parts {
		return nil, ErrNoPage
	}
	r := img.Bounds()
	span := func(from, length int) (int, int) {
		one := float64(length) / float64(d.Parts)
		over := one * overlap
		return from + max(0, int(one*float64(d.Part)-over)), from + min(length, int(math.Ceil(one*float64(d.Part+1)+over)))
	}
	if r.Dy() >= r.Dx() {
		r.Min.Y, r.Max.Y = span(r.Min.Y, r.Dy())
	} else {
		r.Min.X, r.Max.X = span(r.Min.X, r.Dx())
	}
	return sub.SubImage(r), nil
}

// jpeg is the picture within Most: letters stay sharper in a grey picture
// than in a colored one of the same size, so grey comes before smaller.
func (d Drawing) jpeg(img image.Image) ([]byte, error) {
	encode := func(img image.Image, quality int) ([]byte, error) {
		var b bytes.Buffer
		err := jpeg.Encode(&b, img, &jpeg.Options{Quality: quality})
		return b.Bytes(), err
	}
	out, err := encode(img, 82)
	if err != nil || d.Most <= 0 || len(out) <= d.Most {
		return out, err
	}
	if out, err = encode(img, 65); err != nil || len(out) <= d.Most {
		return out, err
	}
	grey := image.NewGray(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
	draw.Draw(grey, grey.Bounds(), img, img.Bounds().Min, draw.Src)
	for {
		for _, quality := range []int{75, 60, 45} {
			if out, err = encode(grey, quality); err != nil || len(out) <= d.Most {
				return out, err
			}
		}
		b := grey.Bounds()
		w, h := b.Dx()*4/5, b.Dy()*4/5
		if w < 16 || h < 16 {
			return nil, fmt.Errorf("pdfread: no picture of the page fits %d bytes", d.Most)
		}
		small := image.NewGray(image.Rect(0, 0, w, h))
		scale.ApproxBiLinear.Scale(small, small.Bounds(), grey, b, scale.Src, nil)
		grey = small
	}
}

func (e *engine) images(_ context.Context, raw []byte, pages, side int) (out []image.Image, err error) {
	err = e.with(raw, func(f *file) error {
		for i := range min(f.count, pages) {
			if err := f.draw(Drawing{Page: i, Side: side}, func(img image.Image) error {
				own := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
				draw.Draw(own, own.Bounds(), img, img.Bounds().Min, draw.Src)
				out = append(out, own)
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

func (o Options) most() int {
	if o.Pages <= 0 || o.Pages > MaxPages {
		return MaxPages
	}
	return o.Pages
}

// tidy is a title on one line.
func tidy(s string, most int) string {
	s = strings.Join(strings.Fields(plain(s)), " ")
	if r := []rune(s); len(r) > most {
		s = strings.TrimSpace(string(r[:most]))
	}
	return s
}
