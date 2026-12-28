package pdfread

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"runtime/metrics"
	"sync"
	"sync/atomic"
	"time"
)

// The child process that reads one PDF, as docx's reads one Word document:
// the same binary, an environment of the request and the engine's cache,
// stdin the file, two at a time. It writes each page as soon as it is read, so
// when a page hangs it or crashes it the parent keeps those before it, starts
// another child after that page, and the rest is read.

// Limits on the children.
const (
	Timeout     = 60 * time.Second // for a file
	PageTimeout = 10 * time.Second
	ChildMemory = 768 << 20 // the file, the engine's memory and a drawn page

	prepareTimeout = 2 * time.Minute // compiling the engine, some 4 s of one core
	startTime      = 5 * time.Second // starting it once it is
	restarts       = 5
	answerMax      = 64 << 20 // a page's line, or a picture
)

const childEnv = "FOUNDATION_PDF_READ_CHILD"

var slots = make(chan struct{}, 2)

type request struct {
	From int      `json:"from,omitempty"`
	To   int      `json:"to,omitempty"`
	Draw *Drawing `json:"draw,omitempty"`
	Only bool     `json:"only,omitempty"` // start the engine, and no more
}

type answer struct {
	Doc     *Doc   `json:"doc,omitempty"` // without its pages
	Page    *Page  `json:"page,omitempty"`
	Picture []byte `json:"picture,omitempty"`
	Error   string `json:"error,omitempty"`
	End     bool   `json:"end,omitempty"`
}

// ChildRequested tells whether this process was started to read one PDF: a
// program offering Child calls it first thing in main, then ServeChild.
func ChildRequested() bool { return os.Getenv(childEnv) != "" }

// ServeChild reads one PDF from stdin and exits.
func ServeChild() {
	debug.SetMemoryLimit(ChildMemory * 3 / 4)
	debug.SetMaxStack(64 << 20)
	var req request
	if json.Unmarshal([]byte(os.Getenv(childEnv)), &req) != nil {
		os.Exit(2)
	}
	out := json.NewEncoder(os.Stdout)
	var since atomic.Int64 // when the page being read was begun; 0 before
	go func() {
		sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		for range time.Tick(20 * time.Millisecond) {
			metrics.Read(sample)
			if sample[0].Value.Kind() == metrics.KindUint64 && sample[0].Value.Uint64() > ChildMemory {
				os.Exit(3)
			}
			if at := since.Load(); at != 0 && time.Since(time.Unix(0, at)) > PageTimeout {
				os.Exit(3)
			}
		}
	}()
	begin := func() { since.Store(time.Now().UnixNano()) }
	fail := func(err error) {
		_ = out.Encode(answer{Error: err.Error()})
		os.Exit(0)
	}
	if in, err := process.start(); err != nil {
		os.Exit(4)
	} else {
		_ = in.Close()
	}
	if req.Only {
		_ = out.Encode(answer{End: true})
		os.Exit(0)
	}
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, MaxBytes+1))
	if err != nil {
		os.Exit(4)
	}
	begin()
	if req.Draw != nil {
		b, err := InProcess{}.Draw(context.Background(), raw, *req.Draw)
		if err != nil {
			fail(err)
		}
		_ = out.Encode(answer{Picture: b, End: true})
		os.Exit(0)
	}
	err = process.with(raw, func(f *file) error {
		d := Doc{Count: f.count}
		if req.From == 0 {
			d = f.about()
		}
		_ = out.Encode(answer{Doc: &d})
		for i := req.From; i < min(f.count, req.To); i++ {
			begin()
			p := f.page(i)
			_ = out.Encode(answer{Page: &p})
		}
		return nil
	})
	if err != nil {
		fail(err)
	}
	_ = out.Encode(answer{End: true})
	os.Exit(0)
}

// Child reads PDFs in child processes of exe (this program, which calls
// ChildRequested and ServeChild first thing).
func Child(exe string) Reader { return children{exe} }

type children struct{ exe string }

func (c children) Read(ctx context.Context, raw []byte, o Options) (Doc, error) {
	if err := check(raw); err != nil {
		return Doc{}, err
	}
	if err := Prepare(ctx, c.exe); err != nil {
		return Doc{}, err
	}
	ends, to := time.Now().Add(Timeout), o.most()
	var d Doc
	told := false
	for try := 0; ; try++ {
		ended, err := c.run(ctx, raw, request{From: len(d.Pages), To: to}, ends, func(a answer) {
			switch {
			case a.Doc != nil && !told:
				d, told = *a.Doc, true
			case a.Page != nil && len(d.Pages) < to:
				d.Pages = append(d.Pages, *a.Page)
			}
		})
		if err != nil {
			return Doc{}, err
		}
		late, most := !time.Now().Before(ends), min(d.Count, to)
		switch {
		case !told && late, late && !someRead(d):
			return Doc{}, ErrTooLong
		case !told:
			return Doc{}, ErrDamaged // it could not even be opened safely
		}
		if !ended && len(d.Pages) < most {
			d.Pages = append(d.Pages, Page{Kind: Failed}) // the one that ended the child
		}
		if late || try == restarts {
			for len(d.Pages) < most {
				d.Pages = append(d.Pages, Page{Kind: Failed})
			}
		}
		if len(d.Pages) >= most {
			break
		}
	}
	if !someRead(d) {
		return Doc{}, ErrDamaged
	}
	finish(&d)
	return d, nil
}

// someRead is whether any page could be read.
func someRead(d Doc) bool {
	for _, p := range d.Pages {
		if p.Kind != Failed {
			return true
		}
	}
	return false
}

func (c children) Draw(ctx context.Context, raw []byte, d Drawing) ([]byte, error) {
	if err := check(raw); err != nil {
		return nil, err
	}
	if err := Prepare(ctx, c.exe); err != nil {
		return nil, err
	}
	var out []byte
	_, err := c.run(ctx, raw, request{Draw: &d}, time.Now().Add(PageTimeout+startTime), func(a answer) {
		if a.Picture != nil {
			out = a.Picture
		}
	})
	if err == nil && out == nil {
		err = ErrDamaged
	}
	return out, err
}

// run starts one child and gives each of its answers to take. ended is
// whether it did all it was asked; an error is the file's, or the machine's
// when the child could not run.
func (c children) run(ctx context.Context, raw []byte, req request, until time.Time, take func(answer)) (ended bool, err error) {
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	defer func() { <-slots }()
	asked, err := json.Marshal(req)
	if err != nil {
		return false, err
	}
	run, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	cmd := exec.CommandContext(run, c.exe)
	cmd.Env = append([]string{childEnv + "=" + string(asked)}, Env()...)
	cmd.Dir = os.TempDir()
	cmd.Stdin = bytes.NewReader(raw)
	cmd.WaitDelay = time.Second
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return false, err
	}
	if err := cmd.Start(); err != nil {
		return false, err // the machine's trouble, not the file's
	}
	lines := bufio.NewScanner(pipe)
	lines.Buffer(make([]byte, 64<<10), answerMax)
	var refused error
	for lines.Scan() {
		var a answer
		if json.Unmarshal(lines.Bytes(), &a) != nil {
			break
		}
		if a.Error != "" {
			refused = known(a.Error)
			break
		}
		take(a)
		if a.End {
			ended = true
			break
		}
	}
	if !ended && refused == nil {
		cancel() // an answer too long to be one, or none
	}
	_, _ = io.Copy(io.Discard, pipe)
	_ = cmd.Wait()
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	return ended, refused
}

// prepared is whether this process has seen the engine compiled.
var prepared struct {
	sync.Mutex
	done bool
}

// Prepare sees to it that the engine is compiled in its cache, so that no
// file's time is spent on that: once a process, in a child of exe. Whatever
// reads PDFs in a child of its own calls it first.
func Prepare(ctx context.Context, exe string) error {
	prepared.Lock()
	defer prepared.Unlock()
	if prepared.done {
		return nil
	}
	ended, err := children{exe}.run(ctx, nil, request{Only: true}, time.Now().Add(prepareTimeout), func(answer) {})
	if err == nil && !ended {
		err = errors.New("the PDF engine could not be started")
	}
	prepared.done = err == nil
	return err
}

// known is the error of this package an answer names, so that a caller can
// tell them apart.
func known(s string) error {
	for _, err := range []error{ErrNotPDF, ErrDamaged, ErrLocked, ErrTooLarge, ErrTooLong, ErrNoPage} {
		if err.Error() == s {
			return err
		}
	}
	return ErrDamaged
}

// Env is what a child of this program that reads PDFs itself needs in its
// environment, to start the engine quickly.
func Env() []string {
	if dir := cacheDir(); dir != "" {
		return []string{cacheEnv + "=" + dir}
	}
	return nil
}
