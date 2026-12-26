package archive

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
	"strings"
	"time"
)

// Limits on the child.
const (
	// ChildTimeout is how long a zip's child may take.
	ChildTimeout = 60 * time.Second
	// ChildMemory is the heap a child may use before it is ended.
	ChildMemory = 384 << 20
)

const (
	childEnv = "FOUNDATION_ZIP_CHILD"
	kindsEnv = "FOUNDATION_ZIP_KINDS"
)

// Reader reads a zip: ChildReader in a server, InProcess in tests.
type Reader func(ctx context.Context, raw []byte, extensions []string, emit func(Entry, []byte) error) error

var slots = make(chan struct{}, 2)

// ChildRequested tells whether this process was started to read one zip: a
// program offering ChildReader calls it first thing in main (and a test
// binary in TestMain), then ServeChild.
func ChildRequested() bool { return os.Getenv(childEnv) == "1" }

// line is what the child writes before an entry's bytes, or at the end.
type line struct {
	*Entry
	Done  bool   `json:"done,omitempty"`
	Error string `json:"error,omitempty"`
}

// ServeChild reads one zip from stdin, writes its files to stdout and
// exits, ending itself when it passes its heap or time limit.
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
	out := bufio.NewWriterSize(os.Stdout, 1<<16)
	write := func(l line, body []byte) error {
		b, err := json.Marshal(l)
		if err != nil {
			return err
		}
		if _, err = out.Write(append(b, '\n')); err == nil {
			_, err = out.Write(body)
		}
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, MaxBytes+1))
	if err == nil {
		var kinds []string
		if k := os.Getenv(kindsEnv); k != "" {
			kinds = strings.Split(k, ",")
		}
		err = Read(raw, kinds, func(e Entry, body []byte) error { return write(line{Entry: &e}, body) })
	}
	last := line{Done: true}
	if err != nil {
		last.Error = err.Error()
	}
	_ = write(last, nil)
	_ = out.Flush()
	os.Exit(0)
}

// errUnsafe is a child that ended before it was done.
var errUnsafe = errors.New("the zip could not be read safely")

// ChildReader reads zips in child processes of exe (this program, which
// calls ChildRequested and ServeChild first thing). What the child says is
// checked again here: its paths, its sizes and how many there are.
func ChildReader(exe string) Reader {
	return func(ctx context.Context, raw []byte, extensions []string, emit func(Entry, []byte) error) error {
		if len(raw) > MaxBytes {
			return ErrTooLarge
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		defer func() { <-slots }()
		run, cancel := context.WithCancel(ctx)
		defer cancel()
		cmd := exec.CommandContext(run, exe)
		cmd.Env = []string{childEnv + "=1", kindsEnv + "=" + strings.Join(extensions, ",")}
		cmd.Dir = os.TempDir()
		cmd.Stdin = bytes.NewReader(raw)
		cmd.Stderr = io.Discard
		cmd.WaitDelay = time.Second
		pipe, err := cmd.StdoutPipe()
		if err != nil {
			return errUnsafe
		}
		if err := cmd.Start(); err != nil {
			return errUnsafe
		}
		err = follow(bufio.NewReaderSize(pipe, 1<<16), emit)
		cancel()
		_ = cmd.Wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
}

// follow reads what a child writes.
func follow(r *bufio.Reader, emit func(Entry, []byte) error) error {
	total := int64(0)
	for n := 0; n <= MaxListed; n++ {
		head, err := r.ReadSlice('\n')
		if err != nil {
			return errUnsafe
		}
		var l line
		if json.Unmarshal(head, &l) != nil {
			return errUnsafe
		}
		if l.Done {
			switch l.Error {
			case "":
				return nil
			case ErrNotZip.Error():
				return ErrNotZip
			case ErrTooLarge.Error():
				return ErrTooLarge
			}
			return errUnsafe
		}
		if l.Entry == nil || l.Size < 0 || l.Size > MaxFile {
			return errUnsafe
		}
		if p, ok := cleanPath(l.Path); !ok || p != l.Path {
			return errUnsafe
		}
		if total += l.Size; total > MaxTotal {
			return errUnsafe
		}
		body := make([]byte, l.Size)
		if _, err := io.ReadFull(r, body); err != nil {
			return errUnsafe
		}
		if err := emit(*l.Entry, body); err != nil {
			return err
		}
	}
	return errUnsafe
}

// InProcess reads in this process: a Reader for tests, never a server's.
func InProcess(_ context.Context, raw []byte, extensions []string, emit func(Entry, []byte) error) error {
	return Read(raw, extensions, emit)
}
