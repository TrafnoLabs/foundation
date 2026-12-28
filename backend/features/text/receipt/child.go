package receipt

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

	"github.com/SgtFlame/foundation/backend/features/text/pdfread"
)

// The child process that opens one receipt: a file from a stranger, whose
// decoders are where a crafted one would hurt, so a server opens it in a
// child process of the same binary, as pdfdoc.Child draws documents: an empty
// environment but the request and the PDF engine's cache, stdin the file, stdout the answer, 15
// seconds, 512 MB of heap (a phone's largest photo) and two at a time.

// Limits on the child.
const (
	ChildTimeout = 15 * time.Second
	ChildMemory  = 512 << 20
	answerMax    = 2 << 20
)

const childEnv = "FOUNDATION_RECEIPT_CHILD"

// Reader opens a receipt: Child in a server, InProcess in a test.
type Reader func(ctx context.Context, raw []byte) (Read, error)

var slots = make(chan struct{}, 2)

var childWait = ChildTimeout + 2*time.Second

// Unreadable is a receipt that cannot be read however often it is tried; its
// words are for the person who sent it. Any other error may pass.
type Unreadable struct{ error }

// ChildRequested tells whether this process was started to open one receipt:
// a program offering Child calls it first thing in main, then ServeChild.
func ChildRequested() bool { return os.Getenv(childEnv) == "1" }

type answer struct {
	Read  *Read  `json:"read,omitempty"`
	Error string `json:"error,omitempty"`
}

// ServeChild opens one receipt from stdin, writes what it holds to stdout
// and exits.
func ServeChild() {
	debug.SetMemoryLimit(ChildMemory / 2)
	debug.SetMaxStack(64 << 20)
	done := func(a answer, code int) {
		_ = json.NewEncoder(os.Stdout).Encode(a)
		os.Exit(code)
	}
	go func() {
		sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		begun := time.Now()
		for range time.Tick(20 * time.Millisecond) {
			metrics.Read(sample)
			if sample[0].Value.Kind() == metrics.KindUint64 && sample[0].Value.Uint64() > ChildMemory {
				done(answer{Error: "this file needs too much memory to read"}, 3)
			}
			if time.Since(begun) > ChildTimeout {
				done(answer{Error: "this file takes too long to read"}, 3)
			}
		}
	}()
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, MaxBytes+1))
	if err != nil {
		done(answer{Error: "this file could not be read"}, 2)
	}
	r, err := Open(raw)
	if err != nil {
		done(answer{Error: err.Error()}, 2)
	}
	done(answer{Read: &r}, 0)
}

// Child opens receipts in child processes of exe (this program, which calls
// ChildRequested and ServeChild first thing, and pdfread's).
func Child(exe string) Reader {
	return func(ctx context.Context, raw []byte) (Read, error) {
		switch kind := Kind(raw); {
		case len(raw) > MaxBytes:
			return Read{}, Unreadable{ErrTooLarge}
		case kind == "heic":
			return Read{}, Unreadable{ErrHEIC}
		case kind == "":
			return Read{}, Unreadable{ErrKind}
		}
		if Kind(raw) == "pdf" {
			// The PDF engine's first start is not the receipt's time
			if err := pdfread.Prepare(ctx, exe); err != nil {
				return Read{}, err
			}
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return Read{}, ctx.Err()
		}
		defer func() { <-slots }()
		run, cancel := context.WithTimeout(ctx, childWait)
		defer cancel()
		cmd := exec.CommandContext(run, exe)
		cmd.Env = append(pdfread.Env(), childEnv+"=1")
		cmd.Dir = os.TempDir()
		cmd.Stdin = bytes.NewReader(raw)
		var out capped
		out.max = answerMax
		cmd.Stdout = &out
		cmd.Stderr = io.Discard
		cmd.WaitDelay = time.Second
		err := cmd.Run()
		var a answer
		if jerr := json.Unmarshal(out.b.Bytes(), &a); jerr != nil || a.Read == nil && a.Error == "" {
			switch {
			case ctx.Err() != nil:
				return Read{}, ctx.Err()
			case run.Err() != nil:
				return Read{}, Unreadable{errors.New("this file takes too long to read")}
			case err != nil && cmd.ProcessState == nil:
				return Read{}, err // it never started: the machine's trouble, not the file's
			}
			return Read{}, Unreadable{errors.New("this file could not be read safely")}
		}
		if a.Error != "" {
			return Read{}, Unreadable{errors.New(a.Error)}
		}
		return *a.Read, nil
	}
}

// InProcess opens in this process, for tests and programs without a child.
func InProcess(_ context.Context, raw []byte) (Read, error) {
	r, err := Open(raw)
	if err != nil {
		return Read{}, Unreadable{err}
	}
	return r, nil
}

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
