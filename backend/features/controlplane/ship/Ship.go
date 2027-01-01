// Package ship sends a machine's journal to the monitoring gate (forge
// 72a-1, documentation/Monitoring.md), run by axiomd on the host and in
// every container. The journal is the queue: the cursor moves only once
// the gate has accepted a batch, so a gate that is away delays records and
// loses none the journal still holds, and a daemon killed in between
// repeats at most one batch.
package ship

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/controlplane/gate"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

var log = logging.In("axiomd").Tags("ship")

// Shipper follows one machine's journal.
type Shipper struct {
	// Send gives the gate a gzipped batch and says what the database
	// answered (gate.Put); an error is that nothing did.
	Send  func(ctx context.Context, zipped []byte) (status int, text string, err error)
	State string // the directory journal.cursor is kept in

	// Journal starts following after a cursor ("" for the last hour) and
	// gives journalctl's JSON lines; journalctl when nil.
	Journal func(ctx context.Context, cursor string) (io.ReadCloser, error)
	// Batch is the most records of a post (500), Every the longest a
	// record waits (1 s), Retry the first wait after a failure (1 s).
	Batch        int
	Every, Retry time.Duration
	Host         string // this machine's name; os.Hostname
}

type entry struct {
	cursor string
	record []byte // nil: nothing to send, only the cursor moves
}

// Run ships until ctx ends, following again when journalctl stops.
func (s *Shipper) Run(ctx context.Context) {
	if s.Journal == nil {
		s.Journal = journalctl
	}
	if s.Batch == 0 {
		s.Batch = 500
	}
	if s.Every == 0 {
		s.Every = time.Second
	}
	if s.Retry == 0 {
		s.Retry = time.Second
	}
	if s.Host == "" {
		s.Host, _ = os.Hostname()
	}
	for ctx.Err() == nil {
		if err := s.follow(ctx); err != nil && ctx.Err() == nil {
			log.Error(ctx, err, "axiomd: following the journal stopped; trying again")
		}
		sleep(ctx, 5*s.Retry)
	}
}

func (s *Shipper) cursorFile() string { return filepath.Join(s.State, "journal.cursor") }

func (s *Shipper) follow(ctx context.Context) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	raw, _ := os.ReadFile(s.cursorFile())
	r, err := s.Journal(ctx, strings.TrimSpace(string(raw)))
	if err != nil {
		return err
	}
	defer r.Close()

	entries := make(chan entry, s.Batch)
	done := make(chan error, 1)
	go func() {
		defer close(entries)
		br := bufio.NewReaderSize(r, 64<<10)
		for {
			line, err := br.ReadBytes('\n')
			if len(line) > 0 {
				if e, ok := s.read(line); ok {
					select {
					case entries <- e:
					case <-ctx.Done():
						done <- nil
						return
					}
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					err = nil
				}
				done <- err
				return
			}
		}
	}()

	var batch [][]byte
	size, cursor := 0, ""
	flush := func() {
		if cursor == "" {
			return
		}
		if s.post(ctx, batch) {
			if err := s.keep(cursor); err != nil {
				log.Error(ctx, err, "axiomd: cannot keep the journal's cursor")
			}
		}
		batch, size, cursor = nil, 0, ""
	}
	tick := time.NewTicker(s.Every)
	defer tick.Stop()
	for {
		select {
		case e, ok := <-entries:
			if !ok {
				flush()
				return log.Wrap(<-done)
			}
			if size+len(e.record) > gate.MaxBody/2 {
				flush()
			}
			cursor = e.cursor
			if e.record != nil {
				batch = append(batch, e.record)
				size += len(e.record)
			}
			if len(batch) >= s.Batch {
				flush()
			}
		case <-tick.C:
			flush()
		case <-ctx.Done():
			return nil
		}
	}
}

func (s *Shipper) keep(cursor string) error {
	tmp := s.cursorFile() + ".new"
	if err := os.WriteFile(tmp, []byte(cursor+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.cursorFile())
}

// post sends a batch, again and again until the gate takes it; false only
// when ctx ended. The first failure and the recovery are logged, not each
// try: those records would be shipped too.
func (s *Shipper) post(ctx context.Context, batch [][]byte) bool {
	if len(batch) == 0 {
		return true
	}
	var body bytes.Buffer
	z := gzip.NewWriter(&body)
	_, _ = z.Write(bytes.Join(batch, nil))
	_ = z.Close()
	wait, failing := s.Retry, false
	for ctx.Err() == nil {
		err := s.try(ctx, body.Bytes())
		if err == nil {
			if failing {
				log.Info(ctx, "axiomd: the monitoring gate takes logs again")
			}
			return true
		}
		if errors.Is(err, errDropped) {
			log.Error(ctx, err, "axiomd: the monitoring gate refused a batch of %d records, which is dropped", len(batch))
			return true
		}
		if !failing && ctx.Err() == nil {
			failing = true
			log.Warn(ctx, "axiomd: the monitoring gate does not take logs, trying until it does: %v", err)
		}
		sleep(ctx, wait)
		wait = min(2*wait, 30*s.Retry)
	}
	return false
}

// errDropped is an answer that trying again cannot change.
var errDropped = errors.New("not accepted")

func (s *Shipper) try(ctx context.Context, body []byte) error {
	status, text, err := s.Send(ctx, body)
	switch {
	case err != nil:
		return err
	case status < 300:
		return nil
	case status == http.StatusRequestEntityTooLarge, status == http.StatusBadRequest:
		return fmt.Errorf("%w: %d %s", errDropped, status, strings.TrimSpace(text))
	}
	return fmt.Errorf("%d %s", status, strings.TrimSpace(text))
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}

// levels are syslog's priorities as our levels.
var levels = map[string]string{"0": "error", "1": "error", "2": "error", "3": "error", "4": "warn", "5": "info", "6": "info", "7": "debug"}

var (
	// slogText is a line of our own text log format, whose level counts
	// more than the journal's (everything a unit prints is info there).
	slogText  = regexp.MustCompile(`^time=\S+ level=(DEBUG|INFO|WARN|ERROR)\S* msg=`)
	pgLevel   = regexp.MustCompile(`(?:^|\s)(WARNING|ERROR|FATAL|PANIC):  `)
	goCrash   = regexp.MustCompile(`^(panic:|fatal error:|runtime:|SIG[A-Z]+: )`)
	serveUnit = regexp.MustCompile(`^axiom-serve(@.*)?\.service$`)
)

// read makes a journal entry one of our records.
func (s *Shipper) read(line []byte) (entry, bool) {
	var j map[string]any
	if json.Unmarshal(line, &j) != nil {
		return entry{}, false
	}
	e := entry{cursor: text(j["__CURSOR"])}
	if e.cursor == "" {
		return entry{}, false
	}
	msg := strings.TrimRight(text(j["MESSAGE"]), "\n")
	unit := first(text(j["_SYSTEMD_UNIT"]), text(j["UNIT"]))
	app := first(strings.TrimSuffix(unit, ".service"), text(j["SYSLOG_IDENTIFIER"]), text(j["_COMM"]), "system")
	micros, _ := strconv.ParseInt(text(j["__REALTIME_TIMESTAMP"]), 10, 64)
	if msg == "" || micros == 0 {
		return e, true
	}
	rec := map[string]any{}
	level := first(levels[text(j["PRIORITY"])], "info")
	own := false
	if strings.HasPrefix(msg, "{") {
		var fields map[string]any
		dec := json.NewDecoder(strings.NewReader(msg))
		dec.UseNumber()
		if dec.Decode(&fields) == nil && text(fields["_msg"]) != "" && text(fields["level"]) != "" {
			own, rec, level, msg = true, fields, text(fields["level"]), text(fields["_msg"])
		}
	}
	if m := slogText.FindStringSubmatch(msg); m != nil && !own {
		own, level = true, strings.ToLower(m[1])
	} else if m := pgLevel.FindStringSubmatch(msg); m != nil && strings.HasPrefix(app, "postgres") {
		level = "error"
		if m[1] == "WARNING" {
			level = "warn"
		}
	} else if goCrash.MatchString(msg) {
		level = "error"
	}
	// serve stores its own records itself; what else it prints, a crash
	// above all, reaches the databases only from here
	if own && serveUnit.MatchString(unit) {
		return e, true
	}
	rec["_time"] = time.UnixMicro(micros).UTC().Format(time.RFC3339Nano)
	rec["_msg"], rec["level"] = Redact(msg), level
	rec["app"], rec["instance"], rec["source"] = app, s.Host, "machine"
	if id := text(j["SYSLOG_IDENTIFIER"]); id != "" && id != app {
		rec["process"] = id
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return e, true
	}
	e.record = append(raw, '\n')
	return e, true
}

var (
	// secretPath is a public page's address whose next part is a token or
	// belongs to one person.
	secretPath = regexp.MustCompile(`((?:^|[\s"'=(]|https?://[^/\s"']+)/(?:r|f|start/offer|join|prefs|t|book|b|digest|hooks/cx|mcp/pictures|p/[^/\s"'?]+/[^/\s"'?]+/i)/)[^\s"')]+`)
	// webQuery is an address's query string, after a path.
	webQuery = regexp.MustCompile(`((?:^|[\s"'=(]|https?://[^/\s"']+)/[^\s"'?]*)\?[^\s"')]+`)
)

// Redact cuts what a link keeps private out of a message: the token of a
// public page's address, and every address's query string.
func Redact(msg string) string {
	msg = secretPath.ReplaceAllString(msg, "$1…")
	return webQuery.ReplaceAllString(msg, "$1?…")
}

// text is a journal field as text: a string, or the bytes of one that is
// not plain text as a list of numbers.
func text(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case []any:
		b := make([]byte, 0, len(v))
		for _, x := range v {
			n, ok := x.(float64)
			if !ok {
				return text(v[0]) // a field given more than once
			}
			b = append(b, byte(n))
		}
		return strings.ToValidUTF8(string(b), "\uFFFD")
	}
	return ""
}

func first(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// journalctl follows the journal after cursor. When that entry is gone
// journalctl goes on from the closest one it has.
func journalctl(ctx context.Context, cursor string) (io.ReadCloser, error) {
	args := []string{"--output=json", "--follow", "--no-pager", "--quiet", "--lines=all"}
	if cursor == "" {
		args = append(args, "--since=-1h")
	} else {
		args = append(args, "--after-cursor="+cursor)
	}
	cmd := exec.CommandContext(ctx, "journalctl", args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, log.Wrap(err)
	}
	if err := cmd.Start(); err != nil {
		return nil, log.Wrapf(err, "start journalctl")
	}
	return &process{ReadCloser: out, cmd: cmd}, nil
}

type process struct {
	io.ReadCloser
	cmd *exec.Cmd
}

func (p *process) Close() error {
	_ = p.ReadCloser.Close()
	_ = p.cmd.Process.Kill()
	_ = p.cmd.Wait()
	return nil
}
