// Package picture opens a picture somebody sent and writes a plain JPEG of it
// no larger than asked (forge 74a-2, from 55f-2's receipts). What it writes
// comes from the pixels alone, so nothing else in the file, such as where a
// photo was taken, comes along.
package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif" // a decoder, of the first frame
	"image/jpeg"
	_ "image/png" // a decoder

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // a decoder
)

// MaxBytes is the largest file resized.
const MaxBytes = 15 << 20

// MaxPixels is the largest picture read; a phone's largest are 50 million.
const MaxPixels = 64 << 20

// Errors a person reads.
var (
	ErrTooLarge = errors.New("this picture is too large to read")
	ErrDamaged  = errors.New("this picture is damaged and could not be read")
)

// Resize is a picture as a JPEG whose longest side is at most side.
func Resize(raw []byte, side int) (out []byte, err error) {
	defer func() {
		if recover() != nil {
			out, err = nil, ErrDamaged
		}
	}()
	if len(raw) > MaxBytes {
		return nil, ErrTooLarge
	}
	img, err := Decode(raw, func(image.Image) int { return side })
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Decode is a picture's pixels, turned the way it was held and drawn on
// white, its longest side at most what longest says of it. It runs in the
// calling process, so a server decodes a stranger's file only in a child.
func Decode(raw []byte, longest func(image.Image) int) (image.Image, error) {
	c, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrDamaged
	}
	most := MaxPixels
	if format != "jpeg" {
		most /= 2 // four bytes a pixel, where a JPEG is decoded into one or two
	}
	if c.Width <= 0 || c.Height <= 0 || c.Width > most/c.Height {
		return nil, ErrTooLarge
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrDamaged
	}
	img = Shrink(img, longest(img))
	if format == "jpeg" {
		img = turn(img, orientation(raw))
	}
	return img, nil
}

// Shrink draws img on white with its longest side at most n; a smaller
// picture keeps its size.
func Shrink(img image.Image, n int) *image.RGBA {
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
