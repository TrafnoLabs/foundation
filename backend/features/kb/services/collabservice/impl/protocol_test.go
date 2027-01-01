package impl

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"github.com/SgtFlame/foundation/backend/features"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

func TestEncodingRoundTrip(t *testing.T) {
	for _, n := range []uint64{0, 1, 127, 128, 300, 1 << 40} {
		d := &decoder{buf: (&encoder{}).uint(n).buf}
		if got := d.uint(); got != n || d.err != nil {
			t.Errorf("uint %d: got %d, %v", n, got, d.err)
		}
	}

	entries := []awarenessEntry{{ClientID: 1 << 31, Clock: 7, State: `{"user":{"name":"a"}}`}, {ClientID: 2, Clock: 1, State: "null"}}
	got, err := decodeAwareness(encodeAwareness(entries))
	if err != nil || len(got) != 2 || got[0] != entries[0] || got[1] != entries[1] {
		t.Errorf("awareness: got %v, %v", got, err)
	}

	if _, err := decodeAwareness([]byte{1, 5}); err == nil {
		t.Error("truncated awareness decoded")
	}
}

// fakeConn feeds messages to the service and collects what it writes.
type fakeConn struct {
	in  chan []byte
	out chan []byte
}

func newFakeConn() *fakeConn {
	return &fakeConn{in: make(chan []byte, 16), out: make(chan []byte, 64)}
}

func (f *fakeConn) Read(ctx context.Context) ([]byte, error) {
	select {
	case msg, ok := <-f.in:
		if !ok {
			return nil, errors.New("closed")
		}
		return msg, nil
	case <-ctx.Done():
		// As the live channel: what had arrived comes first
		select {
		case b, ok := <-f.in:
			if ok {
				return b, nil
			}
		default:
		}
		return nil, ctx.Err()
	}
}

func (f *fakeConn) Write(_ context.Context, msg []byte) error {
	f.out <- msg
	return nil
}

// expect reads messages until one matches, failing after a timeout.
func (f *fakeConn) expect(t *testing.T, what string, match func(msgType uint64, d *decoder) bool) {
	t.Helper()
	timeout := time.After(time.Second)
	for {
		select {
		case msg := <-f.out:
			d := &decoder{buf: msg}
			if match(d.uint(), d) {
				return
			}
		case <-timeout:
			t.Fatalf("no %s", what)
		}
	}
}

func (f *fakeConn) expectControl(t *testing.T, what string, match func(control) bool) {
	t.Helper()
	f.expect(t, what, func(msgType uint64, d *decoder) bool {
		var ctl control
		return msgType == msgControl && json.Unmarshal([]byte(d.string()), &ctl) == nil && match(ctl)
	})
}

func (f *fakeConn) expectSync(t *testing.T, what string, subtype uint64, payload []byte) {
	t.Helper()
	f.expect(t, what, func(msgType uint64, d *decoder) bool {
		return msgType == msgSync && d.uint() == subtype && bytes.Equal(d.bytes(), payload)
	})
}

func TestRoomSeedRelaySaveHandover(t *testing.T) {
	base := t.TempDir()
	root := kbservice.TenantRoot(base, 1)
	_ = os.MkdirAll(root, 0o755)
	volume := filepath.Join(root, "vol")
	file := filepath.Join(volume, "note.md")
	if err := os.MkdirAll(volume, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(volume, volumeservice.MarkerFile), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	events := volumeservice.NewFileEvents()
	saved := make(chan volumeservice.FileEvent, 1)
	events.Subscribe(func(e volumeservice.FileEvent) { saved <- e })
	s := newService(WithRoot(base), WithGracePeriod(time.Hour), WithFileEvents(events))
	open := func() uint64 {
		path := kbservice.NewVolumePath().Folder("vol", "note")
		resp := s.OpenFile(collabservice.OpenFileArgs{Path: *path, Type: "markdown"})
		if resp.Common.Code != 200 {
			t.Fatalf("OpenFile: %d %s", resp.Common.Code, resp.Common.Message)
		}
		return resp.FileID
	}
	id := open()
	if again := open(); again != id {
		t.Fatalf("second OpenFile gave room %d, want %d", again, id)
	}

	connect := func() *fakeConn {
		conn := newFakeConn()
		go s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: features.LocalTenantID}}, FileID: id, Conn: conn})
		return conn
	}

	// The first client is the writer and seeds the document
	a := connect()
	// Its role is sent as it joins, before it asks for anything: a role and an
	// answer that wait together may be written in either order
	a.expectControl(t, "writer role with seed", func(c control) bool {
		return c.Op == "role" && c.Writer && c.Seed != nil && *c.Seed == "hello"
	})
	a.in <- syncMessage(syncStep1, emptyStateVector)
	a.expectSync(t, "step 2 for a", syncStep2, emptyUpdate)
	a.expectSync(t, "step 1 for a", syncStep1, emptyStateVector)
	a.in <- syncMessage(syncUpdate, []byte{1, 2, 3})
	a.in <- controlMessage(control{Op: "seeded"})
	a.expectControl(t, "ready", func(c control) bool { return c.Op == "ready" })

	// A later client gets the log and later updates
	b := connect()
	b.expectControl(t, "reader role", func(c control) bool { return c.Op == "role" && !c.Writer && c.Ready })
	b.in <- syncMessage(syncStep1, emptyStateVector)
	b.expectSync(t, "step 2 with the seed", syncStep2, []byte{1, 2, 3})
	b.expectSync(t, "step 1 for b, after the log", syncStep1, emptyStateVector)
	a.in <- syncMessage(syncUpdate, []byte{4, 5})
	b.expectSync(t, "relayed update", syncUpdate, []byte{4, 5})

	// Saving writes the file and tells everyone
	a.in <- controlMessage(control{Op: "save", Markdown: "hello world"})
	b.expectControl(t, "saved", func(c control) bool { return c.Op == "saved" && c.Code == 200 })
	if content, _ := os.ReadFile(file); string(content) != "hello world" {
		t.Fatalf("file holds %q", content)
	}
	select {
	case e := <-saved:
		if e.Op != volumeservice.FileChanged || e.File != file {
			t.Fatalf("save published %+v", e)
		}
	default:
		t.Fatal("save published no file event")
	}

	// Only the writer may save
	b.in <- controlMessage(control{Op: "save", Markdown: "nope"})
	// b's connection reads on its own goroutine: let it handle the save
	// while it is not the writer, before a leaves
	time.Sleep(50 * time.Millisecond)
	if content, _ := os.ReadFile(file); string(content) != "hello world" {
		t.Fatalf("a reader saved: file holds %q", content)
	}

	// When the writer leaves, the next client takes over
	close(a.in)
	b.expectControl(t, "handover", func(c control) bool { return c.Op == "role" && c.Writer && c.Ready && c.Seed == nil })
	if content, _ := os.ReadFile(file); string(content) != "hello world" {
		t.Fatalf("a reader saved: file holds %q", content)
	}
}

// A writer that only seeded leaves nothing to save: the next writer is
// not told the room is dirty, so it never saves before it has synced (a
// save then would store an empty document).
func TestASeedLeavesTheRoomClean(t *testing.T) {
	base := t.TempDir()
	root := kbservice.TenantRoot(base, 1)
	_ = os.MkdirAll(root, 0o755)
	volume := filepath.Join(root, "vol")
	if err := os.MkdirAll(volume, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(volume, volumeservice.MarkerFile), []byte("{}"), 0o644)
	_ = os.WriteFile(filepath.Join(volume, "note.md"), []byte("hello"), 0o644)
	s := newService(WithRoot(base), WithGracePeriod(time.Hour), WithFileEvents(volumeservice.NewFileEvents()))
	path := kbservice.NewVolumePath().Folder("vol", "note")
	id := s.OpenFile(collabservice.OpenFileArgs{Path: *path, Type: "markdown"}).FileID
	args := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: features.LocalTenantID}}
	a := newFakeConn()
	go s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: args, FileID: id, Conn: a})
	a.expectControl(t, "writer role with seed", func(c control) bool { return c.Op == "role" && c.Writer && c.Seed != nil })
	a.in <- syncMessage(syncUpdate, []byte{1, 2, 3})
	a.in <- controlMessage(control{Op: "seeded"})
	a.expectControl(t, "ready", func(c control) bool { return c.Op == "ready" })
	close(a.in)
	time.Sleep(50 * time.Millisecond)
	b := newFakeConn()
	go s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: args, FileID: id, Conn: b})
	b.expectControl(t, "a clean, ready writer role", func(c control) bool { return c.Op == "role" && c.Writer && c.Ready && !c.Dirty && c.Seed == nil })
}

// A client joining a room whose log is longer than its send queue gets the
// whole log and stays (forge 18a: a log of 257 to 500 updates, before the
// writer compacts it, dropped every client that joined)
func TestALongLogReachesAJoiner(t *testing.T) {
	base := t.TempDir()
	root := kbservice.TenantRoot(base, 1)
	_ = os.MkdirAll(root, 0o755)
	volume := filepath.Join(root, "vol")
	if err := os.MkdirAll(volume, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(volume, volumeservice.MarkerFile), []byte("{}"), 0o644)
	_ = os.WriteFile(filepath.Join(volume, "note.md"), []byte("hello"), 0o644)
	s := newService(WithRoot(base), WithGracePeriod(time.Hour), WithFileEvents(volumeservice.NewFileEvents()))
	id := s.OpenFile(collabservice.OpenFileArgs{Path: *kbservice.NewVolumePath().Folder("vol", "note"), Type: "markdown"}).FileID
	sa := features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: features.LocalTenantID}}
	a := newFakeConn()
	go s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: sa, FileID: id, Conn: a})
	a.expectControl(t, "writer role", func(c control) bool { return c.Op == "role" && c.Writer })
	a.in <- controlMessage(control{Op: "seeded"})
	a.expectControl(t, "ready", func(c control) bool { return c.Op == "ready" })
	const n = 400 // above send's 256, below compactEntries
	for i := 0; i < n; i++ {
		a.in <- syncMessage(syncUpdate, []byte{byte(i >> 8), byte(i), 1})
	}

	b := &fakeConn{in: make(chan []byte, 16), out: make(chan []byte, 1024)}
	done := make(chan collabservice.CollaborateResponse, 1)
	go func() { done <- s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: sa, FileID: id, Conn: b}) }()
	b.expectControl(t, "reader role", func(c control) bool { return c.Op == "role" && !c.Writer })
	b.in <- syncMessage(syncStep1, emptyStateVector)
	got := 0
	timeout := time.After(3 * time.Second)
	for got < n {
		select {
		case msg := <-b.out:
			if d := (&decoder{buf: msg}); d.uint() == msgSync {
				if sub := d.uint(); sub == syncStep2 || sub == syncUpdate {
					got++
				}
			}
		case resp := <-done:
			t.Fatalf("the joiner was dropped after %d of %d updates: %+v", got, n, resp.Common)
		case <-timeout:
			t.Fatalf("the joiner got %d of %d updates", got, n)
		}
	}
	a.in <- syncMessage(syncUpdate, []byte{9, 9})
	b.expectSync(t, "a later update", syncUpdate, []byte{9, 9})
}

// A document larger than the threshold is compacted when it has doubled, not
// at every change (forge 80a-3: each cell typed in a large spreadsheet had
// the writer encode the whole of it)
func TestALargeDocumentIsNotCompactedAtEveryChange(t *testing.T) {
	r := newRoom(newService(WithRoot(t.TempDir()), WithFileEvents(volumeservice.NewFileEvents())), 1, nil, nil)
	w := &client{send: make(chan []byte, 1000)}
	r.writer, r.clients = w, []*client{w}
	asked := func() int {
		n := 0
		for {
			select {
			case msg := <-w.send:
				if d := (&decoder{buf: msg}); d.uint() == msgControl {
					n++
				}
			default:
				return n
			}
		}
	}
	large := bytes.Repeat([]byte{7}, compactBytes+1)
	r.addUpdate(w, large)
	if n := asked(); n != 1 {
		t.Fatalf("asked %d times for the first compaction", n)
	}
	r.handle(w, append(binary.AppendUvarint([]byte{msgCompacted}, uint64(len(large))), large...))
	for i := range 100 {
		r.addUpdate(w, []byte{byte(i), 1, 1})
	}
	if n := asked(); n != 0 {
		t.Fatalf("asked %d times to compact after small changes", n)
	}
	r.addUpdate(w, large)
	if n := asked(); n != 1 {
		t.Fatalf("asked %d times once it had doubled", n)
	}
}

// An update that came while the writer was compacting is kept: the writer's
// answer may have been made without it (forge 099-175)
func TestCompactionKeepsWhatCameMeanwhile(t *testing.T) {
	r := newRoom(newService(WithRoot(t.TempDir()), WithFileEvents(volumeservice.NewFileEvents())), 1, nil, nil)
	w, other := &client{send: make(chan []byte, 2000)}, &client{send: make(chan []byte, 2000)}
	r.writer, r.clients = w, []*client{w, other}
	for i := range compactEntries + 1 {
		r.addUpdate(w, []byte{byte(i >> 8), byte(i), 1})
	}
	if !r.compacting {
		t.Fatal("the writer was not asked to compact")
	}
	late := []byte{7, 7, 7}
	r.addUpdate(other, late)
	whole := []byte{5, 5, 5, 5}
	r.handle(w, append(binary.AppendUvarint([]byte{msgCompacted}, uint64(len(whole))), whole...))
	if len(r.log) != 2 || !bytes.Equal(r.log[0], whole) || !bytes.Equal(r.log[1], late) || r.logBytes != len(whole)+len(late) {
		t.Fatalf("the log is %v of %d bytes", r.log, r.logBytes)
	}
}

// A writer replaced while it was asked to compact leaves the asking to the
// next: the room's log does not grow for good (forge 099-175)
func TestANewWriterIsAskedToCompact(t *testing.T) {
	r := newRoom(newService(WithRoot(t.TempDir()), WithFileEvents(volumeservice.NewFileEvents())), 1, nil, nil)
	first, next := &client{send: make(chan []byte, 2000), readOnly: true}, &client{send: make(chan []byte, 2000)}
	r.seeded = true
	r.writer, r.clients = first, []*client{first}
	for i := range compactEntries + 1 {
		r.addUpdate(first, []byte{byte(i >> 8), byte(i), 1})
	}
	if err := r.join(next); err != nil || r.writer != next {
		t.Fatalf("the writable connection did not take over: %v", err)
	}
	r.addUpdate(next, []byte{9, 9, 9})
	if !r.compacting || r.compactUpTo != compactEntries+2 {
		t.Fatalf("the new writer was not asked to compact: %v, %d", r.compacting, r.compactUpTo)
	}
}
