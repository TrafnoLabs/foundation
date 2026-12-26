package nexus_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/nexus/mine"
)

// mineSink keeps one person's nexus.mine.
type mineSink struct {
	t    *testing.T
	mu   sync.Mutex
	last mine.Result
}

func (m *mineSink) set(v any) {
	raw, _ := json.Marshal(v)
	var r mine.Result
	_ = json.Unmarshal(raw, &r)
	m.mu.Lock()
	m.last = r
	m.mu.Unlock()
}
func (m *mineSink) Snapshot(data any, _ live.Position) { m.set(data) }
func (m *mineSink) Change(d live.Delta, _ live.Position) {
	var v any
	_ = json.Unmarshal(d.Value, &v)
	m.set(v)
}
func (m *mineSink) Failed(resp features.ServiceResponse) { m.t.Errorf("nexus.mine: %s", resp.Message) }
func (m *mineSink) get() mine.Result {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.last
}

// lines are the spaces as "<id>[ <tenant>] <section> <role>[ Open][ Manage][ Join][ Leave]".
func (m *mineSink) lines() []string {
	var out []string
	for _, s := range m.get().Spaces {
		l := []string{s.ID}
		if s.Tenant != "" {
			l = append(l, s.Tenant)
		}
		l = append(l, s.Section)
		if s.Role != "" {
			l = append(l, s.Role)
		}
		for _, b := range []struct {
			on bool
			as string
		}{{s.Channel != "" && s.Section == mine.Member, "Open"}, {s.Manage, "Manage"}, {s.Join, "Join"}, {s.Leave, "Leave"}} {
			if b.on {
				l = append(l, b.as)
			}
		}
		out = append(out, strings.Join(l, " "))
	}
	return out
}

func (m *mineSink) has(want ...string) {
	m.t.Helper()
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		got := m.lines()
		missing := ""
		for _, w := range want {
			n := 0
			for _, g := range got {
				if g == w {
					n++
				}
			}
			if n != 1 {
				missing = w
			}
		}
		if missing == "" {
			return
		}
		if time.Now().After(deadline) {
			m.t.Fatalf("no %q in\n%s", missing, strings.Join(got, "\n"))
		}
	}
}

func (m *mineSink) hasNot(id string) {
	m.t.Helper()
	for _, l := range m.lines() {
		if strings.HasPrefix(l, id+" ") {
			m.t.Fatalf("%q is shown: %s", id, l)
		}
	}
}

func (s *stack) contributeMine(member func(features.ServiceArgs, string) (features.ServiceArgs, *features.ServiceResponse)) {
	mine.Contribute(s.reg, func() mine.Deps {
		return mine.Deps{Records: s.data, Subscriptions: s.subs, Member: member, Refresh: 300 * time.Millisecond, Settle: 20 * time.Millisecond}
	})
}

func (s *stack) mine(u uint64) *mineSink {
	s.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s.t.Cleanup(cancel)
	sk := &mineSink{t: s.t}
	if fail := s.subs.Open(subscribe.OpenArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: user(u).Principal}, Query: mine.Query, Sink: sk}); fail != nil {
		s.t.Fatalf("nexus.mine: %s", fail.Message)
	}
	return sk
}

// Forge 26m-1: nexus.mine lists each space once, by how a person stands to
// it, as it changes, and their channels with unread counts.
func TestMine(t *testing.T) {
	s := newStack(t)
	s.contributeMine(nil)
	// Ana owns three; Bo is second owner of one, moderates one, reads one
	for id, private := range map[string]bool{"two": false, "mod": false, "read": false, "open": false, "shut": true} {
		s.ok(ana, "space.create", id, map[string]any{"name": strings.ToUpper(id), "private": private})
	}
	for id, role := range map[string]string{"two": "writer", "mod": "moderator", "read": "viewer"} {
		s.ok(ana, "space.addMember", id, map[string]any{"user": fmt.Sprint(bo), "role": role})
	}
	s.ok(ana, "space.setRole", "two", map[string]any{"user": fmt.Sprint(bo), "role": "owner"})

	b, c := s.mine(bo), s.mine(cy)
	b.has("two own owner Manage Leave", "mod manage moderator Manage Leave", "read member viewer Open Leave", "open join writer Join")
	b.hasNot("shut")
	c.has("two join writer Join", "open join writer Join")
	c.hasNot("shut")

	// The tenant's administrator, who joined nothing, manages the open ones
	// and never sees a private one that still has its owner
	if _, err := s.pol.Grant(t.Context(), nil, authz.GrantArgs{UserID: cy, RoleID: authz.RoleAdmin, Resource: "tenant:1"}); err != nil {
		t.Fatal(err)
	}
	c.has("open manage Manage Join")
	c.hasNot("shut")

	// Joining, reading what is new, and leaving
	s.ok(bo, "space.join", "open", nil)
	b.has("open member writer Open Leave")
	unread := func(channel string) int {
		for _, ch := range b.get().Channels {
			if ch["id"] == channel {
				if ch["spaceName"] == "" {
					t.Errorf("%s does not name its space", channel)
				}
				return int(ch["unread"].(float64))
			}
		}
		return -1
	}
	until(t, "the channel followed", func() bool { return unread("open-general") >= 0 })
	before := unread("open-general")
	s.ok(ana, "message.post", "mm1", map[string]any{"channel": "open-general", "text": "hello"})
	until(t, "one more unread", func() bool { return unread("open-general") == before+1 && b.get().Unread > 0 })
	s.ok(bo, "space.leave", "open", nil)
	b.has("open join writer Join")

	// Ana gives up the space Bo owns too: hers no more, and he is its last
	s.ok(ana, "space.leave", "two", nil)
	b.has("two own owner Manage")

	// Guests have guest.home
	guest := user(bo)
	guest.Principal.Guest = true
	if fail := s.subs.Open(subscribe.OpenArgs{ServiceArgs: guest, Query: mine.Query, Sink: &mineSink{t: t}}); fail == nil || fail.ErrorCode != "not_for_guests" {
		t.Fatalf("a guest opening nexus.mine: %+v", fail)
	}
}
