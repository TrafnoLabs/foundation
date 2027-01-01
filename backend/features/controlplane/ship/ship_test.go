package ship

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// store is a gate that can be away.
type store struct {
	mu   sync.Mutex
	away int // the status it answers instead, 0 to accept
	got  []map[string]any
	hits int
}

func (s *store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hits++
	if s.away != 0 {
		w.WriteHeader(s.away)
		return
	}
	z, err := gzip.NewReader(r.Body)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	for d := json.NewDecoder(z); ; {
		var rec map[string]any
		if d.Decode(&rec) != nil {
			return
		}
		s.got = append(s.got, rec)
	}
}

func (s *store) set(status int) { s.mu.Lock(); s.away = status; s.mu.Unlock() }
func (s *store) records() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]any(nil), s.got...)
}
func (s *store) tries() int { s.mu.Lock(); defer s.mu.Unlock(); return s.hits }

// journal is a fake journal: entries numbered from 1, their cursor the number.
type journal struct {
	mu    sync.Mutex
	lines []string
	froms []string
}

func (j *journal) add(fields map[string]any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	n := len(j.lines) + 1
	fields["__CURSOR"], fields["__REALTIME_TIMESTAMP"] = strconv.Itoa(n), fmt.Sprint(1766400000000000+n)
	raw, _ := json.Marshal(fields)
	j.lines = append(j.lines, string(raw)+"\n")
}

func (j *journal) follow(ctx context.Context, cursor string) (io.ReadCloser, error) {
	j.mu.Lock()
	j.froms = append(j.froms, cursor)
	j.mu.Unlock()
	r, w := io.Pipe()
	next, _ := strconv.Atoi(cursor)
	go func() {
		for ctx.Err() == nil {
			j.mu.Lock()
			lines := j.lines[next:]
			j.mu.Unlock()
			for _, l := range lines {
				if _, err := io.WriteString(w, l); err != nil {
					return
				}
			}
			next += len(lines)
			time.Sleep(5 * time.Millisecond)
		}
		_ = w.Close()
	}()
	return r, nil
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("waited in vain for %s", what)
}

func (s *store) send(_ context.Context, zipped []byte) (int, string, error) {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("POST", "/", bytes.NewReader(zipped)))
	return w.Code, w.Body.String(), nil
}

func shipper(st *store, state string, j *journal) *Shipper {
	return &Shipper{Send: st.send, State: state, Journal: j.follow, Every: 10 * time.Millisecond, Retry: 10 * time.Millisecond, Batch: 7, Host: "vault"}
}

func unit(u, msg string) map[string]any {
	return map[string]any{"_SYSTEMD_UNIT": u, "MESSAGE": msg, "PRIORITY": "6", "SYSLOG_IDENTIFIER": strings.TrimSuffix(u, ".service")}
}

// While the gate is away nothing is lost, and a daemon stopped then goes on
// where the gate last accepted.
func TestEveryEntryArrivesOnce(t *testing.T) {
	st := &store{}
	state, j := t.TempDir(), &journal{}
	run := func() func() {
		ctx, stop := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { shipper(st, state, j).Run(ctx); close(done) }()
		return func() { stop(); <-done }
	}
	for i := range 20 {
		j.add(unit("vault.service", fmt.Sprint("m", i)))
	}
	stop := run()
	until(t, "the first 20", func() bool { return len(st.records()) == 20 })
	st.set(http.StatusBadGateway)
	was := st.tries()
	for i := 20; i < 50; i++ {
		j.add(unit("vault.service", fmt.Sprint("m", i)))
	}
	until(t, "tries", func() bool { return st.tries() > was+2 })
	stop() // stopped mid-batch, the gate still away
	stop = run()
	st.set(http.StatusTooManyRequests)
	time.Sleep(50 * time.Millisecond)
	st.set(0)
	until(t, "all 50", func() bool { return len(st.records()) >= 50 })
	stop()
	got := st.records()
	if len(got) != 50 {
		t.Fatalf("%d records arrived, want 50", len(got))
	}
	for i, r := range got {
		if r["_msg"] != fmt.Sprint("m", i) {
			t.Fatalf("record %d is %v", i, r["_msg"])
		}
	}
	if raw, _ := os.ReadFile(state + "/journal.cursor"); strings.TrimSpace(string(raw)) != "50" {
		t.Errorf("the cursor is %q", raw)
	}
	if j.froms[0] != "" || j.froms[1] == "" {
		t.Errorf("followed from %q", j.froms)
	}
}

func TestRecords(t *testing.T) {
	s := &Shipper{Host: "axiom"}
	read := func(f map[string]any) map[string]any {
		f["__CURSOR"], f["__REALTIME_TIMESTAMP"] = "c", "1766400000123456"
		raw, _ := json.Marshal(f)
		e, ok := s.read(raw)
		if !ok || e.cursor != "c" {
			t.Fatalf("%v was not read", f)
		}
		if e.record == nil {
			return nil
		}
		var rec map[string]any
		_ = json.Unmarshal(e.record, &rec)
		return rec
	}
	serve := "axiom-serve.service"
	for _, own := range []string{
		`time=2026-12-22T10:00:00.000Z level=INFO msg="request" status=200`,
		`{"_time":"2026-12-22T10:00:00Z","level":"info","_msg":"request"}`,
	} {
		if r := read(unit(serve, own)); r != nil {
			t.Errorf("the server's own record was shipped: %v", r)
		}
	}
	r := read(unit(serve, "panic: runtime error: index out of range"))
	if r["level"] != "error" || r["app"] != "axiom-serve" || r["instance"] != "axiom" || r["source"] != "machine" || r["_time"] != "2025-12-22T10:40:00.123456Z" {
		t.Errorf("a panic is %v", r)
	}
	if r := read(unit("axiomd-agent.service", `time=x level=ERROR msg="reconcile failed"`)); r["level"] != "error" {
		t.Errorf("axiomd's error is %v", r)
	}
	if r := read(unit("other.service", `{"level":"warn","_msg":"careful","disk":"sda"}`)); r["_msg"] != "careful" || r["disk"] != "sda" || r["level"] != "warn" {
		t.Errorf("a record in our format is %v", r)
	}
	if r := read(unit("postgresql@16-main.service", "[3-1] 2026 [12] axiom@axiom ERROR:  relation does not exist")); r["level"] != "error" {
		t.Errorf("PostgreSQL's error is %v", r)
	}
	bytes := unit("x.service", "")
	bytes["MESSAGE"] = []int{104, 105, 255}
	bytes["PRIORITY"] = "3"
	if r := read(bytes); r["_msg"] != "hi\uFFFD" || r["level"] != "error" {
		t.Errorf("a message in bytes is %v", r)
	}
	if r := read(unit("x.service", "")); r != nil {
		t.Errorf("an empty message is %v", r)
	}
	if _, ok := s.read([]byte("half a li")); ok {
		t.Error("half a line was read")
	}
}

func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		`1.2.3.4 app.example.com "GET /r/tok-123 HTTP/1.1" 200`:              `1.2.3.4 app.example.com "GET /r/… HTTP/1.1" 200`,
		`"GET /r/tok-123/image/4?x=1 HTTP/2.0" 200`:                          `"GET /r/… HTTP/2.0" 200`,
		`"GET /b/b1_tok/read/p/3 HTTP/1.1"`:                                  `"GET /b/… HTTP/1.1"`,
		`"POST /f/abc HTTP/1.1"`:                                             `"POST /f/… HTTP/1.1"`,
		`"GET /join/abc?next=/x HTTP/1.1"`:                                   `"GET /join/… HTTP/1.1"`,
		`"GET /start/offer/1.tok HTTP/1.1"`:                                  `"GET /start/offer/… HTTP/1.1"`,
		`"GET /start/code HTTP/1.1"`:                                         `"GET /start/code HTTP/1.1"`,
		`"GET /join HTTP/1.1"`:                                               `"GET /join HTTP/1.1"`,
		`"POST /hooks/cx/abc HTTP/1.1"`:                                      `"POST /hooks/cx/… HTTP/1.1"`,
		`"PUT /mcp/pictures/abc HTTP/1.1"`:                                   `"PUT /mcp/pictures/… HTTP/1.1"`,
		`"GET /digest/tok-123 HTTP/1.1"`:                                     `"GET /digest/… HTTP/1.1"`,
		`"GET /p/7/launch/i/99 HTTP/1.1"`:                                    `"GET /p/7/launch/i/… HTTP/1.1"`,
		`"GET /p/7/launch?utm_source=x HTTP/1.1"`:                            `"GET /p/7/launch?… HTTP/1.1"`,
		`"GET /api/v1/connectors/oauth/callback?code=SECRET&state=s HTTP/1"`: `"GET /api/v1/connectors/oauth/callback?… HTTP/1"`,
		`referrer: "https://axiom.example.com/r/tok"`:                        `referrer: "https://axiom.example.com/r/…"`,
		`open /var/lib/f/x: no such file`:                                    `open /var/lib/f/x: no such file`,
		`is it up? yes`:                                                      `is it up? yes`,
	} {
		if got := Redact(in); got != want {
			t.Errorf("Redact(%s)\n got %s\nwant %s", in, got, want)
		}
	}
}
