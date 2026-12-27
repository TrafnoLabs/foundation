// Package bookcover draws a plain cover from a book's title and author, for
// a book whose author has none yet (forge 81d-2).
package bookcover

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Width and Height are the size shops ask of a cover.
const (
	Width  = 1600
	Height = 2560
)

// Colors are the grounds a cover may have, by name; its letters are light.
var Colors = map[string]color.RGBA{
	"navy":    {0x1d, 0x2b, 0x45, 0xff},
	"wine":    {0x55, 0x1c, 0x2a, 0xff},
	"forest":  {0x1f, 0x3d, 0x31, 0xff},
	"slate":   {0x3a, 0x42, 0x4b, 0xff},
	"plum":    {0x42, 0x2a, 0x4f, 0xff},
	"umber":   {0x5a, 0x3a, 0x22, 0xff},
	"petrol":  {0x14, 0x45, 0x50, 0xff},
	"black":   {0x16, 0x16, 0x18, 0xff},
	"default": {0x1d, 0x2b, 0x45, 0xff},
}

// ErrLetters says that the letters of a title cannot be drawn.
var ErrLetters = errors.New("a cover cannot be drawn in the letters of this title: add a picture of your own")

var fonts = sync.OnceValues(func() (*opentype.Font, *opentype.Font) {
	bold, _ := opentype.Parse(gobold.TTF)
	regular, _ := opentype.Parse(goregular.TTF)
	return bold, regular
})

func has(f *opentype.Font, s string) bool {
	for _, r := range s {
		if r == ' ' {
			continue
		}
		if i, err := f.GlyphIndex(nil, r); err != nil || i == 0 {
			return false
		}
	}
	return true
}

// lines sets words in lines no wider than width, or nil when one word alone
// is wider.
func lines(face font.Face, words []string, width int) []string {
	var out []string
	line := ""
	for _, w := range words {
		if font.MeasureString(face, w).Ceil() > width {
			return nil
		}
		next := strings.TrimSpace(line + " " + w)
		if line != "" && font.MeasureString(face, next).Ceil() > width {
			out = append(out, line)
			next = w
		}
		line = next
	}
	return append(out, line)
}

// set finds the largest size at which text stands in the room it has.
func set(f *opentype.Font, s string, sizes []float64, width, most, tall int) (font.Face, []string, float64) {
	var face font.Face
	var at []string
	size := 0.0
	for _, size = range sizes {
		face, _ = opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		if at = lines(face, strings.Fields(s), width); at != nil && len(at) <= most && int(float64(len(at))*size*1.18) <= tall {
			return face, at, size
		}
	}
	// a word longer than a line, or a title longer than the page: cut it
	var cut []string
	for _, w := range strings.Fields(s) {
		for r := []rune(w); len(r) > 0; r = r[min(len(r), 14):] {
			cut = append(cut, string(r[:min(len(r), 14)]))
		}
	}
	at = lines(face, cut, width)
	return face, at[:min(len(at), most)], size
}

// Draw draws a cover as a JPEG.
func Draw(title, subtitle, author, ground string) ([]byte, error) {
	bold, regular := fonts()
	title, subtitle, author = strings.Join(strings.Fields(title), " "), strings.Join(strings.Fields(subtitle), " "), strings.Join(strings.Fields(author), " ")
	if title == "" {
		title = "Untitled"
	}
	if !has(bold, title) || !has(regular, subtitle+author) {
		return nil, ErrLetters
	}
	back, ok := Colors[ground]
	if !ok {
		back = Colors["default"]
	}
	img := image.NewRGBA(image.Rect(0, 0, Width, Height))
	fill := func(r image.Rectangle, c color.Color) { draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src) }
	fill(img.Bounds(), back)
	light, gold := color.RGBA{0xf6, 0xf1, 0xe6, 0xff}, color.RGBA{0xc9, 0xa9, 0x6a, 0xff}
	const edge, thin = 90, 6
	fill(image.Rect(edge, edge, Width-edge, edge+thin), gold)
	fill(image.Rect(edge, Height-edge-thin, Width-edge, Height-edge), gold)
	fill(image.Rect(edge, edge, edge+thin, Height-edge), gold)
	fill(image.Rect(Width-edge-thin, edge, Width-edge, Height-edge), gold)

	put := func(f *opentype.Font, s string, sizes []float64, most, tall, y int, c color.Color) int {
		if s == "" {
			return y
		}
		face, at, size := set(f, s, sizes, Width-2*edge-220, most, tall)
		for _, line := range at {
			y += int(size * 1.18)
			w := font.MeasureString(face, line).Ceil()
			(&font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face, Dot: fixed.P((Width-w)/2, y)}).DrawString(line)
		}
		return y
	}
	y := put(bold, title, []float64{230, 200, 170, 145, 120, 100}, 9, 1000, 480, light)
	fill(image.Rect(Width/2-110, y+110, Width/2+110, y+110+thin), gold)
	put(regular, subtitle, []float64{84, 70, 58}, 3, 210, y+150, light)
	put(regular, author, []float64{110, 95, 80, 66}, 3, 240, Height-440, light)

	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 88}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
