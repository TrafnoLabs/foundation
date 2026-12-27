package gamefiles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"strconv"
	"time"
)

// A file comes from anyone who may change a game or its repository, so it
// is looked at in a child process of this program: an empty environment but
// for the request, the file as stdin, the answer as stdout, and an end put
// to it after 20 seconds.

const (
	childEnv  = "FOUNDATION_GAMEFILE_CHILD"
	childTime = 20 * time.Second
	// the JSON of a model is what is held, some times its size once read
	childMemory = 512 << 20
	answerMax   = 64 << 10
)

// Looker looks at a file: Child in a server, InProcess in a test.
type Looker func(ctx context.Context, f *os.File, size int64) (About, error)

// ErrWrong is a file that a game cannot use, with the words for whoever put
// it in.
type ErrWrong struct{ Message string }

func (e *ErrWrong) Error() string { return e.Message }

var slots = make(chan struct{}, 2)

type answer struct {
	About About  `json:"about"`
	Wrong string `json:"wrong,omitempty"`
}

// ChildRequested tells whether this process was started to look at a file:
// a program offering Child calls it first thing in main, then ServeChild.
func ChildRequested() bool { return os.Getenv(childEnv) != "" }

// ServeChild looks at the file on stdin, answers on stdout and exits.
func ServeChild() {
	debug.SetMemoryLimit(childMemory / 2)
	debug.SetMaxStack(64 << 20)
	size, _ := strconv.ParseInt(os.Getenv(childEnv), 10, 64)
	a, err := Look(os.Stdin, size)
	out := answer{About: a}
	if err != nil {
		out.Wrong = err.Error()
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
	os.Exit(0)
}

// Child looks at files in child processes of exe (this program).
func Child(exe string) Looker {
	return func(ctx context.Context, f *os.File, size int64) (About, error) {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return About{}, ctx.Err()
		}
		defer func() { <-slots }()
		run, cancel := context.WithTimeout(ctx, childTime)
		defer cancel()
		cmd := exec.CommandContext(run, exe)
		cmd.Env = []string{childEnv + "=" + strconv.FormatInt(size, 10)}
		cmd.Dir = os.TempDir()
		cmd.Stdin = f
		var out bytes.Buffer
		cmd.Stdout = &limited{w: &out, left: answerMax}
		cmd.Stderr = io.Discard
		cmd.WaitDelay = time.Second
		_ = cmd.Run() // what went wrong is told by there being no answer
		if ctx.Err() != nil {
			return About{}, ctx.Err()
		}
		var a answer
		if err := json.Unmarshal(out.Bytes(), &a); err != nil {
			return About{}, &ErrWrong{"the file could not be read safely"}
		}
		if a.Wrong != "" {
			return a.About, &ErrWrong{a.Wrong}
		}
		return a.About, nil
	}
}

// InProcess looks in this process, for tests.
func InProcess(_ context.Context, f *os.File, size int64) (About, error) {
	a, err := Look(f, size)
	if err != nil {
		return a, &ErrWrong{err.Error()}
	}
	return a, nil
}

type limited struct {
	w    io.Writer
	left int
}

func (l *limited) Write(p []byte) (int, error) {
	if len(p) > l.left {
		return 0, errors.New("the answer is too long")
	}
	l.left -= len(p)
	return l.w.Write(p)
}
