// Package pdfread reads PDFs (forge 84b-1): each page's text in reading
// order with where every word is, what kind of page it is, the headings, and
// a picture of a page. It is the one reader of the program, for receipts,
// mail attachments and files in Volumes. The engine is PDFium, the one
// inside Chrome, compiled to WebAssembly (github.com/klippa-app/go-pdfium):
// it sees no file, no network and no more memory than it is given. A server
// still runs it only in a child process (Child), so that a crafted file which
// loops or crashes it ends the child and one page, never the server.
package pdfread

import (
	"bytes"
	"context"
	"errors"
	"image"
	"strings"
)

// Limits on a file and on what is made of it.
const (
	MaxBytes = 200 << 20 // the file's; callers have lower ones of their own
	MaxPages = 2000
	MaxWidth = 2000 // a drawn page's, in pixels

	maxHeight    = 3 * MaxWidth
	maxPageChars = 200000
	maxOutline   = 5000
)

// Kinds of page.
const (
	Text       = "text"
	Scan       = "scan"       // a picture, with little or no text
	Unreadable = "unreadable" // text whose letters are not letters, which is dropped
	Empty      = "empty"
	Failed     = "failed" // it could not be read; the others were
)

// Scale is what a page's width and height each count as in a Box, so that a
// word is marked at the same place whatever size the page is drawn in.
const Scale = 10000

// Box is a place on a page as it is shown, turned as it says: left, top,
// right and bottom from its top left corner, each of Scale.
type Box [4]int

// Word is where a word stands: its first character's index in its line, in
// characters, then its Box. The word ends at the next space.
type Word [5]int

// Box is where the word is on its page.
func (w Word) Box() Box { return Box{w[1], w[2], w[3], w[4]} }

// Line is one line of a page.
type Line struct {
	Text  string `json:"t"`
	Words []Word `json:"w,omitempty"`
	// Joins is that its last word goes on in the next line, the hyphen that
	// broke it left out.
	Joins bool `json:"j,omitempty"`
	// Heading is a heading's level, 1 the highest, 0 for other lines.
	Heading int `json:"h,omitempty"`
	// Size is its letters', in points, and Bold whether most are bold.
	Size float64 `json:"s,omitempty"`
	Bold bool    `json:"b,omitempty"`
}

// Box is all of the line.
func (l Line) Box() (b Box) {
	for i, w := range l.Words {
		if i == 0 {
			b = w.Box()
			continue
		}
		b = Box{min(b[0], w[1]), min(b[1], w[2]), max(b[2], w[3]), max(b[3], w[4])}
	}
	return b
}

// Page is one page.
type Page struct {
	Kind   string  `json:"kind"`
	Width  float64 `json:"width"` // in points, as it is shown
	Height float64 `json:"height"`
	Lines  []Line  `json:"lines,omitempty"`
}

// Entry is one of the file's own list of contents.
type Entry struct {
	Title string `json:"title"`
	Level int    `json:"level"` // 1 the highest
	Page  int    `json:"page"`  // from 0
}

// Doc is what a file holds.
type Doc struct {
	Title   string  `json:"title,omitempty"`
	Count   int     `json:"count"` // the file's pages, of which Pages may be the first few
	Outline []Entry `json:"outline,omitempty"`
	Pages   []Page  `json:"pages"`
}

// Text is the pages' text, a line for each line, an empty one between
// paragraphs, and words that were broken over two lines whole again.
func (d Doc) Text() string {
	var b strings.Builder
	for _, p := range d.Pages {
		for i, l := range p.Lines {
			b.WriteString(l.Text)
			if l.Joins && i+1 < len(p.Lines) {
				continue
			}
			b.WriteByte('\n')
			if i+1 < len(p.Lines) && p.Apart(i) {
				b.WriteByte('\n')
			}
		}
		if len(p.Lines) > 0 {
			b.WriteByte('\n')
		}
	}
	return strings.TrimSpace(b.String())
}

// Apart is whether a paragraph ends with line i: the next one is a heading,
// or further below it than lines of a paragraph are, or somewhere else.
func (p Page) Apart(i int) bool {
	a, b := p.Lines[i], p.Lines[i+1]
	if a.Heading != b.Heading {
		return true
	}
	at, next := a.Box(), b.Box()
	tall := max(at[3]-at[1], next[3]-next[1])
	return next[1]-at[3] > tall || next[3] < at[1]
}

// Rows is the page's text by the rows a reader sees, so that a total stands
// beside its amount though the file holds the two apart.
func (p Page) Rows() []string {
	type part struct {
		box  Box
		text string
	}
	var parts []part
	for _, l := range p.Lines {
		if len(l.Words) > 0 {
			parts = append(parts, part{l.Box(), l.Text})
		}
	}
	var rows [][]part
	for _, x := range parts {
		mid, at := (x.box[1]+x.box[3])/2, -1
		for i := range rows {
			if f := rows[i][0].box; mid > f[1] && mid < f[3] {
				at = i
				break
			}
		}
		if at < 0 {
			rows = append(rows, []part{x})
			continue
		}
		rows[at] = append(rows[at], x)
	}
	sortBy(rows, func(r []part) int { return r[0].box[1] })
	out := make([]string, len(rows))
	for i, r := range rows {
		sortBy(r, func(x part) int { return x.box[0] })
		texts := make([]string, len(r))
		for j, x := range r {
			texts[j] = x.text
		}
		out[i] = strings.Join(texts, " ")
	}
	return out
}

// Errors a person reads.
var (
	ErrNotPDF   = errors.New("this file is not a PDF")
	ErrDamaged  = errors.New("this PDF is damaged and could not be read")
	ErrLocked   = errors.New("this PDF is locked with a password")
	ErrTooLarge = errors.New("this PDF is too large to read")
	ErrTooLong  = errors.New("this PDF takes too long to read")
	ErrNoPage   = errors.New("this PDF has no such page")
)

// Options are what to read.
type Options struct {
	Pages int // at most, from the first; MaxPages when 0 or more than it
}

// Drawing is the picture of a page to make.
type Drawing struct {
	Page  int `json:"page"`  // from 0
	Width int `json:"width"` // in pixels, at most MaxWidth
	// JPEG is for a page of photos or scans, and what a model is shown; a
	// PNG otherwise, whose letters are sharp.
	JPEG bool `json:"jpeg,omitempty"`
	// Side, in place of Width, is how long the longer side is; a page much
	// taller than wide may be 6000 long.
	Side int `json:"side,omitempty"`
	// Part, from 0, of Parts is what to show of a page that is cut along its
	// longer side, for a model that must read small print (forge 84c-2);
	// neighbours overlap a little, so that no line is lost between them.
	Part  int `json:"part,omitempty"`
	Parts int `json:"parts,omitempty"`
	// Most is how many bytes a JPEG may take: it is made plainer, then grey,
	// then smaller, until it does. 0 is without a limit.
	Most int `json:"most,omitempty"`
}

// MaxParts is the most parts a page is cut into.
const MaxParts = 3

// Reader reads PDFs: Child in a server, InProcess in a test and in a child
// that a server started for something else.
type Reader interface {
	Read(ctx context.Context, raw []byte, o Options) (Doc, error)
	// Draw makes the picture of one page, a PNG or a JPEG.
	Draw(ctx context.Context, raw []byte, d Drawing) ([]byte, error)
}

// Is tells whether a file is a PDF by its own bytes; its name and declared
// type are never believed.
func Is(raw []byte) bool {
	return bytes.HasPrefix(bytes.TrimLeft(raw[:min(len(raw), 1024)], "\x00\t\r\n \ufeff"), []byte("%PDF-"))
}

func check(raw []byte) error {
	switch {
	case !Is(raw):
		return ErrNotPDF
	case len(raw) > MaxBytes:
		return ErrTooLarge
	}
	return nil
}

// Images draws the first pages, longest side long, as pictures.
func Images(ctx context.Context, raw []byte, pages, side int) ([]image.Image, error) {
	return process.images(ctx, raw, pages, side)
}
