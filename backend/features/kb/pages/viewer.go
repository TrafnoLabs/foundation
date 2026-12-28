package pages

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

var log = logging.In("volume").Tags("pages")

// Pictures keeps the pictures of pages for a while, so that a page is not
// drawn for each person who looks at it.
type Pictures interface {
	Get(ctx context.Context, tenant uint64, key string) ([]byte, bool)
	Put(ctx context.Context, tenant uint64, key string, picture []byte)
}

// Viewer opens PDFs by their pages. Whoever calls it has checked that the
// caller may read the file.
type Viewer struct {
	Parse    func() parseservice.Service
	Pictures func() Pictures // may give nil: every page is then drawn when asked for

	opened    recent[Opened]
	documents recent[Document]
	once      singleflight.Group
}

// Opened is a PDF's pages.
type Opened struct {
	pdfread.Doc
	Version string
	Unread  []int
	// Scans is what an AI model read on pages that are pictures, by page from
	// 1 (forge 84c-2)
	Scans map[int]string
	// cited is that its text is the one a citation's lines are of
	cited bool
}

// Open is a file's pages: those kept when it was read (kb/reading), or, when
// it has not been yet, read now.
func (v *Viewer) Open(args features.ServiceArgs, file string) (*Opened, *features.ServiceResponse) {
	return opened(v, &v.opened, args, file, v.read)
}

// opened is a file as read gives it, kept a while for whoever asks next.
func opened[T any](v *Viewer, kept *recent[T], args features.ServiceArgs, file string, read func(args features.ServiceArgs, file string, state volumeservice.KeptState) (*T, *features.ServiceResponse)) (*T, *features.ServiceResponse) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, args.Fail(http.StatusNotFound, log.Code("file_not_found").Errorf("the file is no longer there"))
	}
	state := volumeservice.StateOf(file, info)
	key := fmt.Sprintf("%s|%d|%d|%d|%t|%v", file, info.Size(), info.ModTime().UnixNano(), state.Reader, state.HasText(), state.Scans)
	if o := kept.get(key); o != nil {
		return o, nil
	}
	type result struct {
		o      *T
		failed *features.ServiceResponse
	}
	got, _, _ := v.once.Do("open|"+key, func() (any, error) {
		// One who leaves does not stop it for others who wait
		ctx, cancel := context.WithTimeout(context.WithoutCancel(args.Context()), 2*time.Minute)
		defer cancel()
		args.Ctx = ctx
		o, failed := read(args, file, state)
		if o != nil {
			kept.put(key, o)
		}
		return result{o, failed}, nil
	})
	r := got.(result)
	return r.o, r.failed
}

func (v *Viewer) read(args features.ServiceArgs, file string, state volumeservice.KeptState) (*Opened, *features.ServiceResponse) {
	if state.HasText() || state.State == volumeservice.Scan {
		if o := kept(file, state); o != nil {
			return o, nil
		}
	}
	content, err := os.ReadFile(file)
	if err != nil {
		return nil, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	resp := v.Parse().ParsePDF(parseservice.ParsePDFArgs{ServiceArgs: args, Content: content})
	if resp.Common.Code >= 300 {
		return nil, &resp.Common
	}
	doc, err := resp.Doc()
	if err != nil {
		return nil, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	hash, err := volumeservice.HashFile(file)
	if err != nil {
		return nil, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	scans := volumeservice.ReadScans(file, hash).Texts
	_, how := TextOf(doc, scans)
	return &Opened{Doc: doc, Version: hash, Unread: how.Unread, Scans: scans}, nil
}

// kept is what reading the file left beside it, nil when that is not whole.
func kept(file string, state volumeservice.KeptState) *Opened {
	packed, err := os.ReadFile(volumeservice.WordsFile(file))
	if err != nil {
		return nil
	}
	doc, err := pdfread.Unpack(packed)
	if err != nil || len(doc.Pages) == 0 {
		return nil
	}
	o := &Opened{Doc: doc, Version: state.Hash, Unread: state.Unread, Scans: map[int]string{}}
	// Those the kept text has: more may have been read since
	for page, text := range volumeservice.ReadScans(file, state.Hash).Texts {
		if _, ok := slices.BinarySearch(state.Scans, page); ok {
			o.Scans[page] = text
		}
	}
	if state.HasText() {
		// Lines are told by the text they are of, which another version of
		// the reader may have cut otherwise
		if source, err := volumeservice.ReadSource(file); err == nil {
			text, err := volumeservice.TextOf("pdf", source)
			now, _ := TextOf(doc, o.Scans)
			o.cited = err == nil && text == now.Text
		}
	}
	return o
}

// Has tells whether the file has a page, counted from 1, that was read.
func (o *Opened) Has(page int) bool { return page >= 1 && page <= len(o.Pages) }

// Draw is the picture of a page, counted from 1.
func (v *Viewer) Draw(args features.ServiceArgs, file string, o *Opened, page, width int) ([]byte, string, *features.ServiceResponse) {
	wide := volumeservice.PageWidths[len(volumeservice.PageWidths)-1]
	for _, w := range volumeservice.PageWidths {
		if w >= width {
			wide = w
			break
		}
	}
	jpeg := o.Pages[page-1].Kind == pdfread.Scan
	key := fmt.Sprintf("%s-%d-%d", o.Version, page, wide)
	type result struct {
		picture []byte
		failed  *features.ServiceResponse
	}
	got, _, _ := v.once.Do(fmt.Sprintf("draw|%d|%s", args.Principal.TenantID, key), func() (any, error) {
		// One who leaves does not take the picture from others who wait
		ctx, cancel := context.WithTimeout(context.WithoutCancel(args.Context()), time.Minute)
		defer cancel()
		args.Ctx = ctx
		var store Pictures
		if v.Pictures != nil {
			store = v.Pictures()
		}
		if store != nil {
			if b, ok := store.Get(ctx, args.Principal.TenantID, key); ok {
				return result{picture: b}, nil
			}
		}
		content, err := os.ReadFile(file)
		if errors.Is(err, os.ErrNotExist) {
			return result{failed: args.Fail(http.StatusNotFound, log.Code("file_not_found").Errorf("the file is no longer there"))}, nil
		} else if err != nil {
			return result{failed: args.Fail(http.StatusInternalServerError, log.Wrap(err))}, nil
		}
		resp := v.Parse().DrawPDF(parseservice.DrawPDFArgs{ServiceArgs: args, Content: content, Drawing: pdfread.Drawing{Page: page - 1, Width: wide, JPEG: jpeg}})
		if resp.Common.Code >= 300 {
			return result{failed: &resp.Common}, nil
		}
		if store != nil && v.same(file, o) {
			store.Put(ctx, args.Principal.TenantID, key, resp.Picture)
		}
		return result{picture: resp.Picture}, nil
	})
	r := got.(result)
	if r.failed != nil {
		return nil, "", r.failed
	}
	return r.picture, http.DetectContentType(r.picture), nil
}

// same tells whether the file is still the one that was opened, so that a
// new one's page is never kept as the old one's.
func (v *Viewer) same(file string, o *Opened) bool {
	hash, err := volumeservice.HashFile(file)
	return err == nil && hash == o.Version
}

// Find is where query is in the file.
func (o *Opened) Find(query string) ([][]volumeservice.Mark, bool) { return find(o.Doc, query) }

// Passage is where the lines from and to of the file's text are, and the
// sentence of them that says what claim does (volumeservice.MarkPassageArgs).
func (o *Opened) Passage(from, to int, starts, claim string) (page int, passageMarks, sentence []volumeservice.Mark) {
	if !o.cited {
		return 0, nil, nil
	}
	tokens := passage(o.Doc, o.Scans, from, to, starts)
	if len(tokens) == 0 {
		return scanned(o.Doc, o.Scans, from, starts), nil, nil
	}
	passageMarks, page = marksOf(tokens), tokens[0].page+1
	apart := func(t, next token) bool { return next.line == t.line+1 && o.Pages[t.page].Apart(t.line) }
	if said := sentenceFor(tokens, apart, claim); len(said) > 0 {
		sentence, page = marksOf(said), said[0].page+1
	}
	return page, passageMarks, sentence
}
