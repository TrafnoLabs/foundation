package nexus_test

import (
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/nexus"
)

// Forge 099-152: what a person posts is never unread to them. A channel's
// number leaves out their own messages and keeps the others'; their own
// topic or reply makes neither the topic nor its board new to them, unless
// somebody else's post they have not seen already does.
func TestOwnPostsAreRead(t *testing.T) {
	s := newStack(t)
	unread := func(who uint64, channel string) int {
		t.Helper()
		n, _ := s.query(who, "unread", map[string]any{"channel": channel})["count"].(float64)
		rows, _ := s.query(who, "channels", map[string]any{})["channels"].([]any)
		for _, r := range rows {
			if m := r.(map[string]any); m["id"] == channel {
				seen, _ := m["seen"].(float64)
				return int(n - seen)
			}
		}
		t.Fatalf("%d is not in %s", who, channel)
		return 0
	}
	count := func(channel string, want float64) {
		t.Helper()
		until(t, "the count", func() bool {
			n, _ := s.query(ana, "unread", map[string]any{"channel": channel})["count"].(float64)
			return n == want
		})
	}

	// A channel: two of Bo's, one of Ana's
	s.ok(ana, "channel.create", "c1", map[string]any{"name": "chat"})
	s.ok(bo, "channel.join", "c1", nil)
	s.ok(bo, "message.post", "m1", map[string]any{"channel": "c1", "text": "one"})
	s.ok(ana, "message.post", "m2", map[string]any{"channel": "c1", "text": "two"})
	s.ok(ana, "message.post", "m2", map[string]any{"channel": "c1", "text": "two"}) // a retry counts once
	s.ok(bo, "message.post", "m3", map[string]any{"channel": "c1", "text": "three"})
	s.ok(ana, "message.post", "m4", map[string]any{"channel": "c1", "parent": "m1", "text": "a thread's reply, in no number"})
	count("c1", 3)
	if a, b := unread(ana, "c1"), unread(bo, "c1"); a != 2 || b != 1 {
		t.Fatalf("unread to Ana %d (want 2), to Bo %d (want 1)", a, b)
	}

	// A forum, as its pages say what is new
	s.ok(ana, "channel.create", "help", map[string]any{"name": "help", "style": "forum"})
	s.ok(bo, "channel.join", "help", nil)
	s.ok(ana, "board.create", "hw", map[string]any{"channel": "help", "name": "Homework"})
	at := func(v string) time.Time { x, _ := time.Parse(time.RFC3339Nano, v); return x }
	boardNew := func(who uint64, mark string) bool {
		act, r := str(s.get(who, nexus.EntityBoard, "hw"), "activityAt"), s.get(who, nexus.EntityTopicRead, mark)
		return at(act).Year() > 1 && (r == nil || at(act).After(at(str(r, "at"))))
	}
	posts := func(n string) {
		t.Helper()
		until(t, "the board's "+n+" posts", func() bool { return str(s.get(ana, nexus.EntityBoard, "hw"), "posts") == n })
	}
	s.ok(ana, "forum.markRead", "help", map[string]any{"board": "hw"})
	s.ok(ana, "message.post", "t1", map[string]any{"channel": "help", "board": "hw", "subject": "Mine"})
	posts("1")
	if boardNew(ana, "hw-7") || !boardNew(bo, "hw-8") {
		t.Fatal("Ana's topic makes the board new to Bo, not to her")
	}
	if r := s.get(ana, nexus.EntityTopicRead, "t1-7"); str(r, "read") != "0" || str(r, "board") != "hw" || str(r, "kind") != "topic" {
		t.Fatalf("Ana's mark on her own topic: %s", r)
	}
	count("help", 1)
	if a, b := unread(ana, "help"), unread(bo, "help"); a != 0 || b != 1 {
		t.Fatalf("the forum: unread to Ana %d (want 0), to Bo %d (want 1)", a, b)
	}

	s.ok(ana, "message.post", "r1", map[string]any{"channel": "help", "parent": "t1", "text": "and another thing"})
	posts("2")
	if r := s.get(ana, nexus.EntityTopicRead, "t1-7"); str(r, "read") != "1" || boardNew(ana, "hw-7") {
		t.Fatalf("Ana's own reply is new to her: %s", r)
	}

	// Bo's reply is new to Ana, and stays so when she posts after it
	s.ok(bo, "message.post", "r2", map[string]any{"channel": "help", "parent": "t1", "text": "an answer"})
	posts("3")
	if !boardNew(ana, "hw-7") {
		t.Fatal("Bo's reply is not new to Ana")
	}
	s.ok(ana, "message.post", "r3", map[string]any{"channel": "help", "parent": "t1", "text": "not looking"})
	posts("4")
	if r := s.get(ana, nexus.EntityTopicRead, "t1-7"); str(r, "read") != "1" || !boardNew(ana, "hw-7") {
		t.Fatalf("Ana's reply hid Bo's: %s", r)
	}

	// Bo never opened the board: his own topic does not hide Ana's
	s.ok(bo, "message.post", "t2", map[string]any{"channel": "help", "board": "hw", "subject": "Bo's"})
	posts("5")
	if !boardNew(bo, "hw-8") {
		t.Fatal("Bo's topic hid Ana's")
	}
}
