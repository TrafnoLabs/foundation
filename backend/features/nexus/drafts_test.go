package nexus_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// member gives a person the Nexus role every member of the tenant holds.
func (s *stack) member(u uint64) { s.t.Helper(); s.holds(u, "user") }

// holds gives a person one of the Nexus app's roles in the tenant.
func (s *stack) holds(u uint64, role string) {
	s.t.Helper()
	roles, _ := s.pol.Roles()
	for id, r := range roles {
		if r.App == nexus.AppID && r.AppRole == role {
			if _, err := s.pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: u, RoleID: id, Resource: "tenant:1"}); err != nil {
				s.t.Fatal(err)
			}
			return
		}
	}
	s.t.Fatal("no role ", role)
}

// Forge 68z-3: a post is written as a draft, published, edited, and taken
// back to a draft. A draft is read by its author, the space's owner and its
// moderators and by nobody else, and nothing that starts when a message is
// posted starts before it is published.
func TestDraftPosts(t *testing.T) {
	const wes, rae, gus, out = 41, 42, 60, 43 // a writer, a reader who writes too, a guest and a member outside the space
	authz.SetGuests(func(_ context.Context, _ *gorm.DB, _, u uint64) (bool, error) { return u == gus, nil })
	t.Cleanup(func() { authz.SetGuests(nil) })
	s := newStack(t)
	for _, u := range []uint64{wes, rae, out} {
		s.member(u)
	}
	s.ok(ana, "space.create", "sp", map[string]any{"name": "News", "private": true})
	s.ok(ana, "channel.create", "sp-posts", map[string]any{"name": "posts", "space": "sp", "style": "posts"})
	for u, role := range map[uint64]string{wes: "writer", rae: "writer", bo: "moderator", gus: "writer"} {
		s.ok(ana, "space.addMember", "sp", map[string]any{"user": fmt.Sprint(u), "role": role})
		until(t, "in the channel", func() bool { return s.get(ana, nexus.EntityMember, fmt.Sprint("sp-posts-", u)) != nil })
	}
	readers := func(what, entity, id string, want ...uint64) {
		t.Helper()
		for _, u := range []uint64{ana, bo, wes, rae, gus, out} {
			may := false
			for _, w := range want {
				may = may || w == u
			}
			if got := s.get(u, entity, id) != nil; got != may {
				t.Errorf("%s: %d reads it: %v, want %v", what, u, got, may)
			}
		}
	}
	told := func(u uint64, of string) bool {
		v, _, _ := s.subs.Once(user(u), notifications.MineQuery, json.RawMessage(`{}`))
		b, _ := json.Marshal(v)
		return strings.Contains(string(b), of)
	}
	in := func(m map[string]any) map[string]any { m["channel"] = "sp-posts"; return m }

	// Written as a draft: no message, and nobody hears of it
	s.refused(wes, "draft.save", "p1", in(map[string]any{}), "write something")
	s.ok(wes, "draft.save", "p1", in(map[string]any{"body": doc("First thoughts."), "mentions": []any{fmt.Sprint(rae)}}))
	s.ok(wes, "draft.save", "p1", in(map[string]any{"subject": "Spring plans"}))
	if d := s.get(wes, nexus.EntityPostDraft, "p1"); str(d, "subject") != "Spring plans" || str(d, "bodyText") != "First thoughts." {
		t.Fatalf("the draft: %s", d)
	}
	readers("a draft", nexus.EntityPostDraft, "p1", ana, bo, wes)
	readers("its post", nexus.EntityMessage, "p1")
	s.refused(bo, "draft.save", "p1", in(map[string]any{"subject": "Mine"}), "only its author")
	s.refused(bo, "draft.discard", "p1", nil, "only its author")
	s.refused(bo, "message.post", "p1", in(map[string]any{"fromDraft": true}), "only its author")
	s.refused(rae, "message.post", "p1", in(map[string]any{"fromDraft": true}), "there is no draft")
	s.refused(rae, "draft.discard", "p1", nil, "only its author")

	// Published: a post like any other, its draft gone, the mentioned told
	s.ok(wes, "message.post", "p1", in(map[string]any{"fromDraft": true}))
	s.ok(wes, "message.post", "p1", in(map[string]any{"fromDraft": true})) // sent twice
	readers("the draft once published", nexus.EntityPostDraft, "p1")
	readers("the post", nexus.EntityMessage, "p1", ana, bo, wes, rae, gus)
	if m := s.get(rae, nexus.EntityMessage, "p1"); str(m, "subject") != "Spring plans" || str(m, "bodyText") != "First thoughts." || str(m, "versions") != "<nil>" {
		t.Fatalf("the post: %s", m)
	}
	until(t, "Rae told of the mention", func() bool { return told(rae, "You were mentioned") })

	// Unpublished changes to it: readers keep the published one
	s.ok(rae, "message.post", "r1", in(map[string]any{"parent": "p1", "text": "Nice"}))
	s.ok(wes, "draft.save", "p1", in(map[string]any{"body": doc("Second thoughts.")}))
	readers("changes", nexus.EntityPostDraft, "p1", ana, bo, wes)
	if m := s.get(rae, nexus.EntityMessage, "p1"); str(m, "bodyText") != "First thoughts." {
		t.Fatalf("a draft changed the post: %s", m)
	}
	s.ok(wes, "message.post", "p1", in(map[string]any{"fromDraft": true}))
	if m := s.get(rae, nexus.EntityMessage, "p1"); str(m, "bodyText") != "Second thoughts." || str(m, "versions") != "1" || str(m, "edited") != "true" {
		t.Fatalf("the published changes: %s", m)
	}
	readers("its first version", nexus.EntityPostVersion, "p1-v1", ana, bo, wes, rae, gus)
	s.ok(wes, "draft.save", "p1", in(map[string]any{"subject": "Never mind"}))
	s.ok(wes, "draft.discard", "p1", nil)
	readers("the post after its changes were thrown away", nexus.EntityMessage, "p1", ana, bo, wes, rae, gus)

	// Edited at once, which replaces any unpublished changes
	s.ok(wes, "draft.save", "p1", in(map[string]any{"subject": "Older"}))
	s.ok(wes, "message.edit", "p1", map[string]any{"subject": "Spring plans, dated"})
	readers("changes after an edit", nexus.EntityPostDraft, "p1")

	// Taken back: the post, its versions and its replies go from the readers
	s.refused(bo, "message.unpublish", "p1", nil, "only its author")
	s.refused(rae, "message.unpublish", "r1", nil, "only a post")
	s.ok(wes, "message.unpublish", "p1", nil)
	s.ok(wes, "message.unpublish", "p1", nil)
	readers("the draft of a post taken back", nexus.EntityPostDraft, "p1", ana, bo, wes)
	readers("a post taken back", nexus.EntityMessage, "p1", wes)
	until(t, "its reply and versions hidden", func() bool {
		return s.get(gus, nexus.EntityMessage, "r1") == nil && s.get(bo, nexus.EntityMessage, "r1") == nil && s.get(rae, nexus.EntityPostVersion, "p1-v1") == nil && s.get(rae, nexus.EntityPostVersion, "p1-v2") == nil
	})
	s.refused(rae, "message.post", "r2", in(map[string]any{"parent": "p1", "text": "Where did it go?"}), "not there any more")
	s.refused(wes, "message.edit", "p1", map[string]any{"subject": "X"}, "the post is a draft")
	before := str(s.get(wes, nexus.EntityMessage, "p1"), "activityAt")
	s.ok(wes, "draft.save", "p1", in(map[string]any{"subject": "Summer plans"}))
	s.ok(wes, "message.post", "p1", in(map[string]any{"fromDraft": true}))
	readers("published again", nexus.EntityMessage, "p1", ana, bo, wes, rae, gus)
	if m := s.get(rae, nexus.EntityMessage, "p1"); str(m, "subject") != "Summer plans" || str(m, "activityAt") <= before {
		t.Fatalf("published again: %s", m)
	}
	until(t, "its reply and versions back", func() bool {
		return s.get(gus, nexus.EntityMessage, "r1") != nil && s.get(rae, nexus.EntityPostVersion, "p1-v1") != nil
	})

	// Taken back and thrown away: gone for good, its replies stay hidden
	s.ok(wes, "message.unpublish", "p1", nil)
	s.ok(wes, "draft.discard", "p1", nil)
	readers("a post thrown away", nexus.EntityMessage, "p1", wes)
	if m := s.get(wes, nexus.EntityMessage, "p1"); str(m, "deleted") != "true" || str(m, "bodyText") != "" && str(m, "bodyText") != "<nil>" {
		t.Fatalf("thrown away: %s", m)
	}
	until(t, "its reply hidden", func() bool { return s.get(gus, nexus.EntityMessage, "r1") == nil })
	s.refused(wes, "draft.save", "p1", in(map[string]any{"subject": "Back"}), "removed")

	// The space's owner decides who else reads drafts
	s.ok(wes, "draft.save", "p2", in(map[string]any{"subject": "Quiet"}))
	s.ok(ana, "space.setPermissions", "sp", map[string]any{"role": "moderator", "permissions": map[string]any{"readDrafts": false}})
	readers("without the permission", nexus.EntityPostDraft, "p2", ana, wes)

	// A guest writes, publishes and takes back too
	asGus := func(command, target string, args any) {
		t.Helper()
		raw, _ := json.Marshal(args)
		p := user(gus)
		p.Principal.Guest = true
		if res := s.bus.Execute(bus.Request{ServiceArgs: p, ID: fmt.Sprintf("c%d", s.n.Add(1)), Type: "nexus." + command, Target: target, Args: raw}); res.Common.Code >= 300 {
			t.Fatalf("a guest's %s: %s %+v", command, res.Common.Message, res.Problems)
		}
		s.settle()
	}
	asGus("draft.save", "g1", in(map[string]any{"subject": "From outside"}))
	asGus("message.post", "g1", in(map[string]any{"fromDraft": true}))
	asGus("draft.save", "g1", in(map[string]any{"body": doc("More.")}))
	asGus("message.post", "g1", in(map[string]any{"fromDraft": true}))
	asGus("message.unpublish", "g1", map[string]any{})
	readers("a guest's draft", nexus.EntityPostDraft, "g1", ana, gus)
	asGus("draft.discard", "g1", map[string]any{})

	// Where nobody may start a post, nobody drafts one
	s.ok(ana, "channel.create", "chat", map[string]any{"name": "chat"})
	s.refused(ana, "draft.save", "c1", map[string]any{"channel": "chat", "subject": "x"}, "only a posts channel")
	s.refused(out, "draft.save", "c2", in(map[string]any{"subject": "x"}), "there is no channel")
	// Not even who administers Nexus in the tenant, outside the space
	s.holds(out, "admin")
	readers("a draft beside an administrator", nexus.EntityPostDraft, "p2", ana, wes)

	s.ok(ana, "message.post", "m1", map[string]any{"channel": "chat", "text": "hi"})
	s.refused(ana, "message.unpublish", "m1", nil, "only a post")
}

// Forge 68z-3: a file attached to a draft waits for it, however long it is
// written, and is posted with it.
func TestDraftFiles(t *testing.T) {
	s := newStack(t)
	var ahead atomic.Int64
	f := s.fileServer(nexusfiles.Settings{}, func() time.Time { return time.Now().Add(time.Duration(ahead.Load())) })
	data.GuardFiles("nexus", nexusfiles.Guard{Deps: func() nexusfiles.Deps { return f.d }})
	t.Cleanup(func() { data.GuardFiles("nexus", nil) })
	s.ok(ana, "channel.create", "news", map[string]any{"name": "news", "style": "posts"})
	kept := f.must(ana, "news", "plan.txt", "the plan")
	later := f.must(ana, "news", "later.txt", "more of it")
	s.ok(ana, "draft.save", "p1", map[string]any{"channel": "news", "subject": "Plan", "files": []any{kept}})
	s.settle()
	ahead.Store(int64(25 * time.Hour))
	if n, err := f.d.Sweep(t.Context(), 1); err != nil || n != 1 {
		t.Fatalf("swept %d %v, want the file no draft holds", n, err)
	}
	_ = later
	s.ok(ana, "message.post", "p1", map[string]any{"channel": "news", "fromDraft": true})
	s.settle()
	if w := f.open(ana, "p1", kept.ID); w.Code != 200 {
		t.Fatalf("the draft's file once posted: %d", w.Code)
	}
	more := f.must(ana, "news", "more.txt", "added")
	s.ok(ana, "message.edit", "p1", map[string]any{"files": []any{kept, more}})
	s.settle()
	if w := f.open(ana, "p1", more.ID); w.Code != 200 {
		t.Fatalf("a file added in an edit: %d", w.Code)
	}
}
