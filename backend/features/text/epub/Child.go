package epub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"runtime/metrics"
	"time"
)

// Limits on the child.
const (
	// ChildTimeout is how long a book may take to open.
	ChildTimeout = 30 * time.Second
	// ChildMemory is the heap a child may use before it is ended.
	ChildMemory = 768 << 20
	// answerMax caps what it says: the pictures, half as large again, and
	// the text.
	answerMax = maxImages*3/2 + maxDocs
)

const childEnv = "FOUNDATION_EPUB_CHILD"

// Reader opens a book: ChildReader in a server, InProcess in tests.
type Reader func(ctx context.Context, raw []byte) (Opened, error)

var slots = make(chan struct{}, 2)

// ChildRequested tells whether this process was started to open one book:
// a program offering ChildReader calls it first thing in main (and a test
// binary in TestMain), then ServeChild.
func ChildRequested() bool { return os.Getenv(childEnv) == "1" }

type answer struct {
	Book  *Opened `json:"book,omitempty"`
	Error string  `json:"error,omitempty"`
}

// ServeChild opens the book on stdin, writes it to stdout and exits, ending
// itself past its heap or time limit.
func ServeChild() {
	debug.SetMemoryLimit(ChildMemory / 2)
	debug.SetMaxStack(64 << 20)
	go func() {
		sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		start := time.Now()
		for range time.Tick(20 * time.Millisecond) {
			metrics.Read(sample)
			if sample[0].Value.Kind() == metrics.KindUint64 && sample[0].Value.Uint64() > ChildMemory || time.Since(start) > ChildTimeout {
				os.Exit(3)
			}
		}
	}()
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, MaxBytes+1))
	var a answer
	if err == nil {
		var o Opened
		if o, err = Open(raw); err == nil {
			a.Book = &o
		}
	}
	if err != nil {
		a.Error = err.Error()
	}
	_ = json.NewEncoder(os.Stdout).Encode(a)
	os.Exit(0)
}

// ChildReader opens books in child processes of exe (this program, which
// calls ChildRequested and ServeChild first thing).
func ChildReader(exe string) Reader {
	return func(ctx context.Context, raw []byte) (Opened, error) {
		if len(raw) > MaxBytes {
			return Opened{}, ErrTooLarge
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return Opened{}, ctx.Err()
		}
		defer func() { <-slots }()
		run, cancel := context.WithTimeout(ctx, ChildTimeout+2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(run, exe)
		cmd.Env = []string{childEnv + "=1"}
		cmd.Dir = os.TempDir()
		cmd.Stdin = bytes.NewReader(raw)
		out := &capped{max: answerMax}
		cmd.Stdout = out
		cmd.Stderr = io.Discard
		cmd.WaitDelay = time.Second
		_ = cmd.Run()
		if ctx.Err() != nil {
			return Opened{}, ctx.Err()
		}
		var a answer
		if json.Unmarshal(out.b.Bytes(), &a) != nil || a.Book == nil && a.Error == "" {
			// it ended itself, or was ended
			return Opened{}, ErrTooLarge
		}
		for _, known := range []error{ErrNotBook, ErrLocked, ErrFixed, ErrTooLarge} {
			if a.Error == known.Error() {
				return Opened{}, known
			}
		}
		if a.Error != "" || len(a.Book.Pages) == 0 {
			return Opened{}, ErrNotBook
		}
		return *a.Book, nil
	}
}

// InProcess opens in this process: a Reader for tests, never a server's.
func InProcess(_ context.Context, raw []byte) (Opened, error) {
	o, err := Open(raw)
	if err != nil && !errors.Is(err, ErrNotBook) && !errors.Is(err, ErrLocked) && !errors.Is(err, ErrFixed) {
		return Opened{}, ErrTooLarge
	}
	return o, err
}

// capped keeps at most max bytes.
type capped struct {
	b   bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.b.Len(); room > 0 {
		c.b.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
