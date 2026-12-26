package nexus_test

import (
	"fmt"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/nexus"
)

const dee = 10

// Forge 68a-1: space roles. A viewer reads, reacts and replies in threads
// but never starts a message (Tony, 2026-12-12); a
// writer posts; a moderator adds and changes viewers and writers; only
// an owner makes and unmakes moderators and owners (forge 68x-3). A channel
// whose postRole is moderator takes posts only from its leads.
func TestSpaceRoles(t *testing.T) {
	s := newStack(t)
	s.ok(ana, "space.create", "sp", map[string]any{"name": "Training"})
	s.refused(ana, "space.addMember", "sp", map[string]any{"user": fmt.Sprint(bo), "role": "owner"}, "viewer, a writer, a moderator")
	s.ok(ana, "space.addMember", "sp", map[string]any{"user": fmt.Sprint(bo), "role": "viewer"})
	s.ok(ana, "space.addMember", "sp", map[string]any{"user": fmt.Sprint(cy), "role": "member"}) // read as writer
	if r := s.get(ana, nexus.EntitySpaceMember, "sp-9"); str(r, "role") != "writer" {
		t.Fatalf("member is stored as writer: %s", r)
	}
	until(t, "Bo and Cy in general", func() bool {
		return s.get(ana, nexus.EntityMember, "sp-general-8") != nil && s.get(ana, nexus.EntityMember, "sp-general-9") != nil
	})

	// A viewer reads and reacts, never posts; a writer posts
	s.refused(bo, "message.post", "m-bo-1", map[string]any{"channel": "sp-general", "text": "hi"}, "does not let you start messages")
	s.ok(cy, "message.post", "m-cy-1", map[string]any{"channel": "sp-general", "text": "hello"})
	s.ok(bo, "message.post", "m-bo-r", map[string]any{"channel": "sp-general", "text": "a reply in the thread", "parent": "m-cy-1"})
	s.ok(bo, "reaction.toggle", "m-cy-1", map[string]any{"emoji": "👍"})
	sp := s.query(bo, "channels", map[string]any{})["spaces"].([]any)
	if len(sp) != 1 || sp[0].(map[string]any)["role"] != "viewer" {
		t.Fatalf("Bo's spaces: %v", sp)
	}

	// Writers do not manage people; roles change only with space.setRole
	s.refused(cy, "space.addMember", "sp", map[string]any{"user": fmt.Sprint(dee)}, "your role in this space")
	s.refused(cy, "space.setRole", "sp", map[string]any{"user": fmt.Sprint(bo), "role": "writer"}, "your role in this space")
	s.refused(ana, "space.setRole", "sp", map[string]any{"user": fmt.Sprint(dee), "role": "writer"}, "add them first")
	s.refused(ana, "space.setRole", "sp", map[string]any{"user": fmt.Sprint(bo), "role": "boss"}, "viewer, writer, moderator or owner")
	s.refused(ana, "space.setRole", "sp", map[string]any{"user": fmt.Sprint(ana), "role": "writer"}, "keeps at least one owner")
	s.ok(ana, "space.setRole", "sp", map[string]any{"user": fmt.Sprint(bo), "role": "writer"})
	s.ok(bo, "message.post", "m-bo-2", map[string]any{"channel": "sp-general", "text": "now I can"})

	// Raw record writes are refused: only the space's commands write roles
	if res := s.do(cy, "record.update", "sp-9", map[string]any{"entity": nexus.EntitySpaceMember, "set": map[string]any{"role": "moderator"}}); res.Common.Code < 300 {
		t.Fatal("a writer raised themselves with record.update")
	}

	// Ana makes Cy a moderator: Cy moves viewers and writers, not moderators
	s.ok(ana, "space.setRole", "sp", map[string]any{"user": fmt.Sprint(cy), "role": "moderator"})
	until(t, "Cy moderates", func() bool {
		return s.do(cy, "space.setRole", "sp", map[string]any{"user": fmt.Sprint(bo), "role": "viewer"}).Common.Code < 300
	})
	s.refused(cy, "space.setRole", "sp", map[string]any{"user": fmt.Sprint(bo), "role": "moderator"}, "may not give the role moderator")
	s.ok(cy, "space.addMember", "sp", map[string]any{"user": fmt.Sprint(dee), "role": "viewer"})
	s.refused(cy, "space.addMember", "sp", map[string]any{"user": fmt.Sprint(dee), "role": "moderator"}, "may not give the role moderator")

	// A channel only its leads post in
	s.ok(cy, "channel.create", "sp-news", map[string]any{"name": "news", "space": "sp", "postRole": "moderator"})
	s.refused(ana, "channel.create", "sp-x", map[string]any{"name": "x", "space": "sp", "postRole": "owner"}, "writer or moderator")
	s.ok(ana, "space.setRole", "sp", map[string]any{"user": fmt.Sprint(bo), "role": "writer"})
	until(t, "Bo in news", func() bool { return s.get(ana, nexus.EntityMember, "sp-news-8") != nil })
	s.refused(bo, "message.post", "m-bo-3", map[string]any{"channel": "sp-news", "text": "may I?"}, "only the channel's admins, and those the space lets announce, post here")
	s.ok(ana, "message.post", "m-ana-1", map[string]any{"channel": "sp-news", "text": "Welcome"})

	// Ana makes Cy a writer again: Cy no longer moderates
	s.ok(ana, "space.setRole", "sp", map[string]any{"user": fmt.Sprint(cy), "role": "writer"})
	s.refused(cy, "space.setRole", "sp", map[string]any{"user": fmt.Sprint(dee), "role": "writer"}, "your role in this space")
	s.ok(cy, "message.post", "m-cy-2", map[string]any{"channel": "sp-news", "text": "I made this channel, so I still post"})
}
