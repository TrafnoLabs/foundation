package xlsx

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

// The child process that reads or writes one Excel file, as docx.ChildReader
// reads a Word document: an empty environment but the request, stdin what is
// read, stdout the answer (capped), a time limit, a heap limit and two
// children at a time. A crash, a loop or a bomb ends the child, not the
// server.

// Limits on the child.
const (
	ChildTimeout = 45 * time.Second
	ChildMemory  = 768 << 20
	answerMax    = 128 << 20
)

const childEnv = "FOUNDATION_XLSX_CHILD"

// Converter reads and writes Excel files: Child in a server, InProcess in
// tests.
type Converter interface {
	// Read gives the Book as JSON, as Read's.
	Read(ctx context.Context, raw []byte) ([]byte, error)
	// Write takes a Book as JSON.
	Write(ctx context.Context, book []byte) ([]byte, error)
}

// ErrFile is what is wrong with the file, told to the person.
type ErrFile struct{ Message string }

func (e *ErrFile) Error() string { return e.Message }

// ChildRequested tells whether this process was started to read or write one
// Excel file: a program offering Child calls it first thing in main (and a
// test binary in TestMain), then ServeChild.
func ChildRequested() bool { return os.Getenv(childEnv) != "" }

// The answer's first byte: what follows is what was asked for, or why not.
const (
	good  = '+'
	wrong = '-'
)

// ServeChild does the one thing asked and exits, ending itself when it
// passes its heap or time limit.
func ServeChild() {
	debug.SetMemoryLimit(ChildMemory / 2)
	debug.SetMaxStack(64 << 20)
	done := func(kind byte, body []byte) {
		_, _ = os.Stdout.Write([]byte{kind})
		_, _ = os.Stdout.Write(body)
		os.Exit(0)
	}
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
	in, err := io.ReadAll(io.LimitReader(os.Stdin, MaxBook+1))
	if err != nil {
		os.Exit(2)
	}
	out, err := do(os.Getenv(childEnv), in)
	if err != nil {
		done(wrong, []byte(err.Error()))
	}
	done(good, out)
}

func do(what string, in []byte) ([]byte, error) {
	if what == "write" {
		var b Book
		if err := json.Unmarshal(in, &b); err != nil {
			return nil, errors.New("this is no spreadsheet")
		}
		return Write(&b)
	}
	b, err := Read(in)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	err = e.Encode(b)
	return out.Bytes(), err
}

// Child converts in child processes of exe (this program, which calls
// ChildRequested and ServeChild first thing).
func Child(exe string) Converter { return child(exe) }

type child string

var slots = make(chan struct{}, 2)

// childWait is how long the parent waits before it kills the child; a
// variable so tests can shorten it.
var childWait = ChildTimeout + 2*time.Second

func (c child) Read(ctx context.Context, raw []byte) ([]byte, error) {
	if len(raw) > MaxBytes {
		return nil, &ErrFile{ErrTooLarge.Error()}
	}
	return c.run(ctx, "read", raw)
}

func (c child) Write(ctx context.Context, book []byte) ([]byte, error) {
	if len(book) > MaxBook {
		return nil, &ErrFile{"this spreadsheet is too large to write as an Excel file"}
	}
	return c.run(ctx, "write", book)
}

func (c child) run(ctx context.Context, what string, in []byte) ([]byte, error) {
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-slots }()
	run, cancel := context.WithTimeout(ctx, childWait)
	defer cancel()
	cmd := exec.CommandContext(run, string(c))
	cmd.Env = []string{childEnv + "=" + what}
	cmd.Dir = os.TempDir()
	cmd.Stdin = bytes.NewReader(in)
	out := &capped{max: answerMax}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	answer := out.b.Bytes()
	switch {
	case err != nil || len(answer) == 0 || out.over:
		return nil, &ErrFile{"this file is too large or too tangled to " + what}
	case answer[0] == wrong:
		return nil, &ErrFile{string(answer[1:])}
	}
	return answer[1:], nil
}

// capped keeps at most max bytes.
type capped struct {
	b    bytes.Buffer
	max  int
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	room := min(len(p), c.max-c.b.Len())
	c.b.Write(p[:room])
	c.over = c.over || room < len(p)
	return len(p), nil
}

// InProcess converts in this process: for tests, never a server's.
type InProcess struct{}

func (InProcess) Read(_ context.Context, raw []byte) ([]byte, error) { return tell(do("read", raw)) }
func (InProcess) Write(_ context.Context, book []byte) ([]byte, error) {
	return tell(do("write", book))
}

func tell(out []byte, err error) ([]byte, error) {
	if err != nil {
		return nil, &ErrFile{err.Error()}
	}
	return out, nil
}
