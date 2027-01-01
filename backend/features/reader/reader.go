// Package reader is the EPUB reader (forge 81n-1, documentation/Reader.md):
// light pages of its own, drawn by the server, that an old phone shows and
// that read with no script at all. It knows nothing of where a book is kept
// or who may read it: a feature that has books mounts it on routes of its
// own with a Find, which answers that for every request, so no address of a
// page, a picture or a search gives a book to somebody who may not read it.
// A book is opened only by the Reader it is given, a child process in a
// server (epub.ChildReader).
package reader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
)

var log = logging.In("reader")

// Visit is one request for a book by somebody who may read it.
type Visit struct {
	// Base is the address of the book, without a slash at its end.
	Base string
	// Reader is whose settings and place these are, one token of a key;
	// empty keeps neither.
	Reader string
	// Browser keeps settings and place in the reader's own browser instead,
	// for a book anybody with its address may read; Reader is then unused.
	Browser *Browser
	// Tenant is whose the book is.
	Tenant uint64
	// File names the bytes, which never change under one name.
	File string
	Open func(ctx context.Context) (io.ReadCloser, error)
	// Refresh is where the browser renews its session, which is shorter
	// than a chapter may take to read; empty when it needs none.
	Refresh string
	// Book names a book whose file may be replaced by a new text of it, one
	// token of a key: its reader is then at the same paragraph in the new
	// one. Empty for a file that never changes.
	Book string
	// Moved is told how far its reader is, in percent, each time their place
	// is kept; Note then says so to them, beside the contents.
	Moved func(ctx context.Context, percent int)
	Note  string
	// Last is said under the last page, such as that more may come.
	Last string
	// Adult is that its author marked it as for adults, which a card says
	// before it opens the book (forge 81n-3).
	Adult bool
	// Download is where the file itself is given, when it may be.
	Download string
	// Opened is told which file of the book, from 0 in reading order, each
	// page drawn for its reader is of (epub.Page.Part).
	Opened func(ctx context.Context, part int)
	// Quote takes a passage to where the book is talked about; nil where
	// there is no such place.
	Quote func(ctx context.Context, q Quoted) error
}

// Quoted is a passage of a page, as the page has it, and what its reader
// says of it.
type Quoted struct {
	Part, Page, Block int
	Text, Words       string
}

// Refusal is an answer for the person, not a failure.
type Refusal struct {
	Status  int
	Message string
	// Refresh, when set, lets the page renew the session and try again.
	Refresh string
}

func (r Refusal) Error() string { return r.Message }

// Find answers whether a request may read, and which book: asked again for
// every page, picture and search.
type Find func(c *gin.Context) (Visit, error)

// Deps are what the reader needs.
type Deps struct {
	Read epub.Reader
	// JetStreamFor is where settings and places are kept; without it they
	// are not.
	JetStreamFor func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	Now          func() time.Time // the clock; time.Now when nil
}

// Server draws the pages.
type Server struct {
	deps  func() Deps
	shelf shelf
}

// New is a server of books; one per process is enough for every feature.
func New(deps func() Deps) *Server { return &Server{deps: deps} }

func (s *Server) now() time.Time {
	if n := s.deps().Now; n != nil {
		return n().UTC()
	}
	return time.Now().UTC()
}

// Mount adds a book's pages to a group whose address names the book.
func (s *Server) Mount(g gin.IRoutes, find Find) {
	with := func(h func(*gin.Context, Visit, *opened)) gin.HandlerFunc {
		return func(c *gin.Context) {
			v, err := find(c)
			if err != nil {
				s.refuse(c, err)
				return
			}
			b, err := s.shelf.open(c.Request.Context(), s.deps().Read, v)
			if err != nil {
				s.refuse(c, err)
				return
			}
			h(c, v, b)
		}
	}
	g.GET("", with(s.start))
	g.GET("/p/:page", with(s.page))
	g.GET("/i/:image", with(s.image))
	g.GET("/cover", with(s.cover))
	g.GET("/about", with(s.about))
	g.GET("/book.css", with(s.styles))
	g.GET("/contents", with(s.contents))
	g.GET("/search", with(s.search))
	g.POST("/look", with(s.saveLook))
	g.POST("/place", with(s.savePlace))
	g.GET("/at", with(s.passage))
	g.GET("/quote", with(s.quote))
	g.POST("/quote", with(s.quote))
}

// opened is a book on the shelf.
type opened struct {
	epub.Opened
	Key    string // the same for the same file, wherever it is kept
	before []int  // the words before each page
	words  int
	size   int64
}

func newOpened(o epub.Opened, key string) *opened {
	b := &opened{Opened: o, Key: key, before: make([]int, len(o.Pages))}
	b.size = int64(len(o.Styles))
	for i, p := range o.Pages {
		b.before[i] = b.words
		b.words += p.Words
		b.size += 2 * int64(len(p.HTML))
	}
	for _, i := range o.Images {
		b.size += int64(len(i.Data))
	}
	return b
}

// percent is how much of the book is before a point in a page.
func (b *opened) percent(page int, within float64) int {
	if b.words == 0 {
		return 100 * (page + 1) / len(b.Pages)
	}
	p := int(100 * (float64(b.before[page]) + within*float64(b.Pages[page].Words)) / float64(b.words))
	return min(max(p, 0), 100)
}

// at is how far into its page a block is.
func (b *opened) at(page, block int) float64 {
	if n := len(b.Pages[page].Blocks); n > 0 {
		return float64(min(max(block, 0), n)) / float64(n)
	}
	return 0
}

// shelfBytes is how much of books read lately a process keeps, so that a
// page does not open its book again. It is a cache alone: whether somebody
// may read is asked every time, before the shelf is.
const shelfBytes = 192 << 20

type shelf struct {
	mu    sync.Mutex
	books map[string]*held
	size  int64
	turn  int64
}

type held struct {
	ready chan struct{}
	book  *opened
	err   error
	used  int64
}

func (s *shelf) open(ctx context.Context, read epub.Reader, v Visit) (*opened, error) {
	name := strconv.FormatUint(v.Tenant, 10) + "/" + v.File
	for {
		s.mu.Lock()
		if s.books == nil {
			s.books = map[string]*held{}
		}
		s.turn++
		h, ok := s.books[name]
		if !ok {
			h = &held{ready: make(chan struct{}), used: s.turn}
			s.books[name] = h
			s.mu.Unlock()
			h.book, h.err = fetch(ctx, read, v)
			s.keep(name, h)
			close(h.ready)
			return h.book, h.err
		}
		h.used = s.turn
		s.mu.Unlock()
		select {
		case <-h.ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if errors.Is(h.err, context.Canceled) && ctx.Err() == nil {
			continue // whoever asked first went away
		}
		return h.book, h.err
	}
}

// keep keeps an opened book, letting those read longest ago go; one that
// did not open is not kept.
func (s *shelf) keep(name string, h *held) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if h.err != nil {
		delete(s.books, name)
		return
	}
	s.size += h.book.size
	for s.size > shelfBytes {
		oldest := ""
		for n, x := range s.books {
			if n != name && x.book != nil && (oldest == "" || x.used < s.books[oldest].used) {
				oldest = n
			}
		}
		if oldest == "" {
			return
		}
		s.size -= s.books[oldest].book.size
		delete(s.books, oldest)
	}
}

func fetch(ctx context.Context, read epub.Reader, v Visit) (*opened, error) {
	in, err := v.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	raw, err := io.ReadAll(io.LimitReader(in, epub.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	o, err := read(ctx, raw)
	for _, known := range []error{epub.ErrNotBook, epub.ErrLocked, epub.ErrFixed, epub.ErrTooLarge} {
		if errors.Is(err, known) {
			return nil, Refusal{Status: http.StatusUnprocessableEntity, Message: known.Error()}
		}
	}
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return newOpened(o, hex.EncodeToString(sum[:12])), nil
}
