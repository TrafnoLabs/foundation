package picture

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"time"
)

// The child process that resizes one picture, as receipt.Child opens a
// receipt: the same binary, an empty environment but the size asked for,
// stdin the file, stdout the JPEG, 15 seconds, 512 MB of heap, two at a time.

const (
	childTimeout = 15 * time.Second
	childMemory  = 512 << 20
	answerMax    = 4 << 20
	childEnv     = "FOUNDATION_PICTURE_CHILD"
)

// Exit codes of the child besides 0.
const (
	exitDamaged  = 2
	exitTooLarge = 3
)

// Resizer resizes a picture: Child in a server, InProcess in a test.
type Resizer func(ctx context.Context, raw []byte, side int) ([]byte, error)

var slots = make(chan struct{}, 2)

// ChildRequested tells whether this process was started to resize one
// picture: a program offering Child calls it first thing in main, then
// ServeChild.
func ChildRequested() bool { return os.Getenv(childEnv) != "" }

// ServeChild resizes the picture on stdin, writes it to stdout and exits.
func ServeChild() {
	debug.SetMemoryLimit(childMemory / 2)
	go func() {
		sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		begun := time.Now()
		for range time.Tick(20 * time.Millisecond) {
			metrics.Read(sample)
			if sample[0].Value.Kind() == metrics.KindUint64 && sample[0].Value.Uint64() > childMemory || time.Since(begun) > childTimeout {
				os.Exit(exitTooLarge)
			}
		}
	}()
	side, err := strconv.Atoi(os.Getenv(childEnv))
	if err != nil || side < 1 {
		os.Exit(1)
	}
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, MaxBytes+1))
	if err != nil {
		os.Exit(1)
	}
	out, err := Resize(raw, side)
	switch {
	case errors.Is(err, ErrTooLarge):
		os.Exit(exitTooLarge)
	case err != nil:
		os.Exit(exitDamaged)
	}
	if _, err := os.Stdout.Write(out); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

// Child resizes in child processes of exe (this program, which calls
// ChildRequested and ServeChild first thing). ErrTooLarge and ErrDamaged are
// the file's fault; any other error may pass.
func Child(exe string) Resizer {
	return func(ctx context.Context, raw []byte, side int) ([]byte, error) {
		if len(raw) > MaxBytes {
			return nil, ErrTooLarge
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		defer func() { <-slots }()
		run, cancel := context.WithTimeout(ctx, childTimeout+2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(run, exe)
		cmd.Env = []string{childEnv + "=" + strconv.Itoa(side)}
		cmd.Dir = os.TempDir()
		cmd.Stdin = bytes.NewReader(raw)
		out, err := cmd.StdoutPipe()
		if err != nil {
			return nil, err
		}
		cmd.Stderr = io.Discard
		cmd.WaitDelay = time.Second
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		b, rerr := io.ReadAll(io.LimitReader(out, answerMax+1))
		_, _ = io.Copy(io.Discard, out)
		err = cmd.Wait()
		var ex *exec.ExitError
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case errors.As(err, &ex) && ex.ExitCode() == exitDamaged:
			return nil, ErrDamaged
		case errors.As(err, &ex) && ex.ExitCode() == exitTooLarge, len(b) > answerMax:
			return nil, ErrTooLarge
		case err != nil:
			return nil, err
		case rerr != nil:
			return nil, rerr
		}
		return b, nil
	}
}

// InProcess resizes in this process, for tests.
func InProcess(_ context.Context, raw []byte, side int) ([]byte, error) { return Resize(raw, side) }
