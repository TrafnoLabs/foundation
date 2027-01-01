package entries_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/entries"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// told is a subscription that keeps what it is told.
type told struct {
	args features.ServiceArgs
	got  chan string
}

func (t told) Args() features.ServiceArgs       { return t.args }
func (t told) Context() context.Context         { return t.args.Ctx }
func (t told) Params() json.RawMessage          { return nil }
func (t told) Store() live.Store                { return nil }
func (t told) Change(live.Delta, live.Position) {}
func (t told) Snapshot(data any, _ live.Position) {
	raw, _ := json.Marshal(data)
	t.got <- string(raw)
}

// Somebody who has their Chronicles open is told of every change to them,
// wherever it was made, and not of what others keep for themselves (forge
// 099-181).
func testRevision(t *testing.T, f *stack) {
	s, ch, gdb := f.s, f.changes, f.gdb
	reg := f.deps.Reg
	var q live.Query
	for _, one := range live.Queries.All(reg) {
		if one.ID == entries.Revision {
			q = one
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	open := user(7)
	open.Ctx = ctx
	who := told{open, make(chan string, 20)}
	go func() { _ = q.Run(who) }()
	last := ""
	changes := func(what string, want bool) {
		t.Helper()
		select {
		case now := <-who.got:
			if !want || now == last {
				t.Errorf("%s: told %s after %s", what, now, last)
			}
			last = now
		case <-time.After(map[bool]time.Duration{true: 5 * time.Second, false: time.Second}[want]):
			if want {
				t.Errorf("%s: not told", what)
			}
		}
	}
	changes("at first", true)
	make := func(who uint64, title string, parent uint64) chronicle.Entry {
		t.Helper()
		r := s.Create(chronicleservice.CreateArgs{ServiceArgs: user(who), EntryInput: chronicleservice.EntryInput{Type: "note", Title: title, ParentID: parent}})
		if r.Common.Code >= 300 {
			t.Fatal(r.Common.Message)
		}
		return r.Entry
	}
	notes := make(7, "Notes", 0)
	changes("made", true)
	under := make(7, "One", notes.ID)
	changes("made beneath it", true)
	theirs := make(8, "Another's", 0)
	changes("another's own", false)
	s.Share(chronicleservice.ShareArgs{ServiceArgs: user(8), ID: theirs.ID, Target: chronicle.SharedTenant})
	changes("another's, now shared", true)
	if _, _, err := chronicle.MemoryIn(gdb, ch).Apply(user(7), chronicle.MemoryUpdate{RoundID: 1, Updates: []chronicle.SummaryUpdate{{ID: under.ID, ShortSummary: "New."}}}); err != nil {
		t.Fatal(err)
	}
	changes("by a chat", true)
	s.Delete(chronicleservice.DeleteArgs{ServiceArgs: user(7), ID: under.ID})
	changes("deleted", true)
}
