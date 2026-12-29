// Package reading reads the PDF and Word files of Volumes in the background
// (forge 84b-3): each once, in a child process, keeping its text beside it
// (volumeservice/Kept.go), from which it is indexed, searched and cited as
// any other file. It works in the process that holds the Volumes' folders,
// two files at a time, apart from the index's own queue, so that a long book
// never holds up a note somebody just wrote. Two processes over one folder
// may read a file twice and keep the same thing.
package reading

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/pages"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/metrics"
	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

// Version goes up when files should be read again: the reader got better, or
// more is kept. The text of the old version serves until then.
const Version = 1

// workers is how many files are read at once.
const workers = 2

var (
	log     = logging.In("reading")
	waiting = metrics.Gauge("axiom_reading_waiting", "PDF and Word files in Libraries waiting to be read for search.")
)

// Reader reads files.
type Reader struct {
	root   string // the knowledge base root, holding each tenant's
	events volumeservice.FileEvents
	parse  func() parseservice.Service
	queue  *queue
	again  time.Duration // before the first retry
}

// New makes the reader of the Volumes under root.
func New(root string, events volumeservice.FileEvents, parse func() parseservice.Service) *Reader {
	return &Reader{root: root, events: events, parse: parse, queue: newQueue(), again: time.Minute}
}

// Start reads what is written from now on, and what is not read yet, until
// ctx ends. The wait it gives returns once ctx has ended and nothing is being
// read any more, for a test that then removes the files.
func (r *Reader) Start(ctx context.Context) (wait func()) {
	stop := r.events.Subscribe(func(e volumeservice.FileEvent) {
		switch e.Op {
		case volumeservice.FileCreated, volumeservice.FileChanged, volumeservice.FileMoved, volumeservice.FileAgain:
			if added(e.File) {
				r.queue.push(e.File)
			}
		}
	})
	context.AfterFunc(ctx, stop)
	var working sync.WaitGroup
	for range workers {
		working.Go(func() { r.queue.run(ctx, func(file string) { r.read(ctx, file) }) })
	}
	working.Go(func() { r.scan(ctx) })
	return working.Wait
}

// scan queues every file that needs reading, and removes what is kept of
// files that are gone.
func (r *Reader) scan(ctx context.Context) {
	tenants, err := kbservice.Tenants(r.root)
	if err != nil {
		log.Error(ctx, err, "the files of Libraries cannot be looked through")
		return
	}
	for _, tenant := range tenants {
		root := kbservice.TenantRoot(r.root, tenant)
		_ = filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil || d.IsDir() || volumeservice.DropOrphan(file) || !added(file) {
				return nil
			}
			if info, err := d.Info(); err == nil && !settled(file, info) && volumeservice.InsideVolume(root, filepath.Dir(file)) {
				r.queue.push(file)
			}
			return nil
		})
	}
}

// settled tells whether a file needs no reading: this version did, or found
// that it cannot.
func settled(file string, info fs.FileInfo) bool {
	s, ok := volumeservice.ReadKept(file)
	return ok && s.Fits(info) && s.Reader >= Version && s.State != volumeservice.Reading && taken(file, s)
}

// taken tells whether the text holds every page an AI model has read of the
// file (volumeservice/ScanLog.go, forge 84c-2).
func taken(file string, s volumeservice.KeptState) bool {
	read := volumeservice.ReadScans(file, s.Hash).Read()
	return slices.Equal(slices.DeleteFunc(read, func(p int) bool { return p > s.Pages }), s.Scans)
}

func added(file string) bool {
	_, typ, _ := kbservice.SplitFile(filepath.Base(file))
	t, _ := volumeservice.FileTypeOf(typ)
	return t.Upload
}

// read reads one file and keeps what it says.
func (r *Reader) read(ctx context.Context, file string) {
	tenant, root, ok := kbservice.TenantOfFile(r.root, file)
	if !ok || !volumeservice.InsideVolume(root, filepath.Dir(file)) {
		return
	}
	info, err := os.Stat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	at := log.With("path", volumeservice.Rel(root, file))
	if err != nil {
		at.Error(ctx, err, "a file of a Library cannot be read")
		return
	}
	if settled(file, info) {
		r.tell(file) // moved here with what was kept, or asked about again
		return
	}
	content, err := os.ReadFile(file)
	if err != nil {
		at.Error(ctx, err, "a file of a Library cannot be read")
		return
	}
	state := volumeservice.KeptState{Hash: hash(content), Size: info.Size(), Modified: info.ModTime(), Reader: Version}
	old, had := volumeservice.ReadKept(file)
	if had && old.Hash != state.Hash {
		_ = volumeservice.DropScans(file) // another file's
	}
	current := had && old.Hash == state.Hash && old.Reader >= Version && old.State != volumeservice.Reading
	if current && taken(file, old) {
		// The same file under another time, such as one restored
		old.Size, old.Modified = state.Size, state.Modified
		if err := volumeservice.KeepState(file, old); err != nil {
			at.Error(ctx, err, "how reading a file stands cannot be kept")
		}
		r.tell(file)
		return
	}
	if !current && (!had || old.Hash != state.Hash || !old.HasText()) {
		now := state
		now.State = volumeservice.Reading
		if err := volumeservice.KeepState(file, now); err != nil {
			at.Error(ctx, err, "how reading a file stands cannot be kept")
			return
		}
	}

	defer func() {
		// A file from a stranger must not take the server with it
		if p := recover(); p != nil {
			metrics.Panicked(ctx, "reading", volumeservice.Rel(root, file), p)
			state.State, state.Message = volumeservice.Failed, "something went wrong on the server"
			_ = volumeservice.Keep(file, state, nil, nil)
			r.tell(file)
		}
	}()
	began := time.Now()
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenant, "kb-reader")}
	text, words, retry := r.parsed(args, file, content, current, &state)
	if ctx.Err() != nil {
		return // it is read when the server starts again
	}
	if retry {
		if r.queue.retry(file, r.again) {
			return
		}
		state.State, state.Message = volumeservice.Failed, "what reads files is out of reach"
	}
	// Written over, renamed or deleted meanwhile: an event says so and it is
	// read again under its name, and nothing is left here
	if now, err := os.Stat(file); err != nil || !state.Fits(now) {
		if errors.Is(err, fs.ErrNotExist) {
			_ = volumeservice.DropKept(file)
		}
		return
	}
	if err := volumeservice.Keep(file, state, text, words); err != nil {
		at.Error(ctx, err, "what a file says cannot be kept")
		return
	}
	if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) {
		_ = volumeservice.DropKept(file)
		return
	}
	r.queue.settled(file)
	at.With("state", state.State, "pages", state.Pages, "ms", time.Since(began).Milliseconds()).Info(ctx, "a file of a Library was read")
	r.tell(file)
}

func (r *Reader) tell(file string) {
	r.events.Publish(volumeservice.FileEvent{Op: volumeservice.FileRead, File: file})
}

// parsed is what a file says, nil when it has no text, with how reading it
// went in state. current is that this version of the reader read this very file
// before, so its words are beside it; retry is that what reads files is out of reach.
func (r *Reader) parsed(args features.ServiceArgs, file string, content []byte, current bool, state *volumeservice.KeptState) (text *volumeservice.KeptText, words []byte, retry bool) {
	failed := func(resp features.ServiceResponse) bool {
		if resp.Code < 300 {
			return false
		}
		state.State = volumeservice.Failed
		switch {
		case resp.ErrorCode == "pdf_locked":
			state.State = volumeservice.Locked
		case resp.Code < 500:
			state.Message = resp.Message
		default:
			retry = resp.Code == http.StatusServiceUnavailable || resp.Code == http.StatusGatewayTimeout
			state.Message = "something went wrong on the server"
		}
		return true
	}
	if _, typ, _ := kbservice.SplitFile(filepath.Base(file)); typ == "word" {
		resp := r.parse().ParseDocx(parseservice.ParseDocxArgs{ServiceArgs: args, Content: content})
		if failed(resp.Common) {
			return nil, nil, retry
		}
		doc, err := prosemirror.Parse(resp.File)
		if err != nil {
			state.State, state.Message = volumeservice.Failed, "what it holds makes no document"
			return nil, nil, false
		}
		md := prosemirror.BriefPictures(prosemirror.Markdown(doc))
		if len(md) > pages.MaxText {
			state.State, state.Message = volumeservice.Failed, "it holds too much text"
			return nil, nil, false
		}
		if prosemirror.PlainText(doc) == "" {
			state.State = volumeservice.Empty
			return nil, nil, false
		}
		state.State = volumeservice.Ready
		return &volumeservice.KeptText{Text: md}, nil, false
	}
	// With what a model read of its pages the file itself need not be opened
	// again
	if current {
		if packed, err := os.ReadFile(volumeservice.WordsFile(file)); err == nil {
			if doc, err := pdfread.Unpack(packed); err == nil && len(doc.Pages) > 0 {
				return r.pdf(file, doc, packed, state)
			}
		}
	}
	resp := r.parse().ParsePDF(parseservice.ParsePDFArgs{ServiceArgs: args, Content: content})
	if failed(resp.Common) {
		return nil, nil, retry
	}
	doc, err := resp.Doc()
	if err != nil {
		state.State, state.Message = volumeservice.Failed, "what it holds makes no document"
		return nil, nil, false
	}
	return r.pdf(file, doc, resp.Packed, state)
}

// pdf is what a PDF's pages say, those a model read among them.
func (r *Reader) pdf(file string, doc pdfread.Doc, packed []byte, state *volumeservice.KeptState) (text *volumeservice.KeptText, words []byte, retry bool) {
	kept, how := pages.TextOf(doc, volumeservice.ReadScans(file, state.Hash).Texts)
	state.State, state.Message, state.Pages, state.Unread, state.Scans = how.State, how.Message, how.Pages, how.Unread, how.Scans
	switch {
	case state.State == volumeservice.Scan:
		return nil, packed, false // its pages are shown (forge 84c-1)
	case !state.HasText():
		return nil, nil, false
	}
	return &kept, packed, false
}
