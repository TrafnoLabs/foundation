package nexus_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/nexus"
)

// Forge 26k-1: channel styles. A channel made before styles reads as chat;
// its owner may turn a chat into posts, and nothing else (code style).
func TestChannelStyles(t *testing.T) {
	s := newStack(t)
	s.ok(ana, "channel.create", "c1", map[string]any{"name": "design"})
	until(t, "a channel without a style reads as chat", func() bool {
		rows, _ := s.query(ana, "channels", map[string]any{})["channels"].([]any)
		return len(rows) == 1 && rows[0].(map[string]any)["style"] == "chat"
	})
	s.refused(ana, "channel.create", "c2", map[string]any{"name": "x", "style": "wiki"}, "chat, posts, forum or lessons")
	s.ok(ana, "channel.create", "f1", map[string]any{"name": "help", "style": "forum"})
	if r := s.get(ana, nexus.EntityChannel, "f1"); str(r, "style") != "forum" {
		t.Fatalf("f1: %s", r)
	}

	styleRefused := func(as uint64, target, style, want string) {
		t.Helper()
		res := s.do(as, "channel.setStyle", target, map[string]any{"style": style})
		if res.Common.Code < 300 || len(res.Problems) == 0 || res.Problems[0].Code != "style" {
			t.Fatalf("%s to %s: %d %+v", target, style, res.Common.Code, res.Problems)
		}
		if got := res.Problems[0].Message; want != "" && !strings.Contains(got, want) {
			t.Fatalf("%s to %s: %q", target, style, got)
		}
	}
	styleRefused(ana, "f1", "posts", "only from chat to posts")
	styleRefused(bo, "c1", "posts", "only the channel's owner")
	s.ok(ana, "channel.setStyle", "c1", map[string]any{"style": "posts"})
	if r := s.get(ana, nexus.EntityChannel, "c1"); str(r, "style") != "posts" {
		t.Fatalf("c1: %s", r)
	}
	styleRefused(ana, "c1", "chat", "only from chat to posts")
}

// Forge 26k-1: spaces. The Class template makes three channels in one batch;
// a member of a space that is not private joins its shared channels, never
// one private to itself; leaving takes them out again, and a retry changes
// nothing. A private space is seen only by its members.
func TestSpaces(t *testing.T) {
	s := newStack(t)
	s.refused(ana, "space.create", "s0", map[string]any{"name": "Nothing", "template": "nope"}, "no template")
	if got := s.find(ana, nexus.EntityChannel, map[string]any{"space": "s0"}); len(got) != 0 {
		t.Fatalf("a refused space made channels: %v", got)
	}
	s.ok(ana, "space.create", "bio", map[string]any{"name": "Biology 101", "template": "class"})
	chans := s.find(ana, nexus.EntityChannel, map[string]any{"space": "bio"})
	if len(chans) != 3 {
		t.Fatalf("the Class template makes 3 channels, not %d", len(chans))
	}
	styles, tags := map[string]string{}, map[string]string{}
	for _, c := range chans {
		styles[str(c, "name")] = str(c, "style")
		tags[str(c, "name")] = str(c, "tags")
	}
	if tags["questions"] != "[homework exams labs]" || tags["discussion"] != "<nil>" {
		t.Fatalf("a Class forum's tags: %v", tags)
	}
	if styles["discussion"] != "chat" || styles["questions"] != "forum" || styles["announcements"] != "posts" {
		t.Fatalf("styles: %v", styles)
	}
	sp := s.query(ana, "channels", map[string]any{})["spaces"].([]any)
	if len(sp) != 1 || sp[0].(map[string]any)["role"] != "owner" {
		t.Fatalf("Ana's spaces: %v", sp)
	}

	// A channel of its own, private, inside the space
	s.ok(ana, "channel.create", "bio-staff", map[string]any{"name": "staff", "space": "bio", "private": true})
	s.refused(bo, "channel.create", "bio-x", map[string]any{"name": "x", "space": "bio"}, "your role in this space")

	// Bo sees it among the spaces to join, and joins
	others := s.query(bo, "channels", map[string]any{})["others"].([]any)
	if len(others) != 1 || others[0].(map[string]any)["id"] != "bio" {
		t.Fatalf("Bo's spaces to join: %v", others)
	}
	s.ok(bo, "space.join", "bio", nil)
	s.ok(bo, "space.join", "bio", nil)
	until(t, "Bo in the space's channels", func() bool {
		return len(s.find(bo, nexus.EntityMember, map[string]any{"user": fmt.Sprint(bo)})) == 3
	})
	if s.get(bo, nexus.EntityMember, "bio-staff-8") != nil || s.get(bo, nexus.EntityChannel, "bio-staff") != nil {
		t.Fatal("a space member joined a channel private to itself")
	}
	if s.get(bo, nexus.EntityMember, "bio-discussion-8") == nil {
		t.Fatal("Bo is not a member of discussion")
	}

	// A channel made later takes the space's members too
	s.ok(ana, "channel.create", "bio-lab", map[string]any{"name": "lab", "space": "bio"})
	until(t, "Bo in lab", func() bool { return s.get(bo, nexus.EntityMember, "bio-lab-8") != nil })

	// Leaving takes him out; leaving again is refused and changes nothing
	s.refused(ana, "space.leave", "bio", nil, "a space keeps at least one owner")
	s.ok(bo, "space.leave", "bio", nil)
	until(t, "Bo out of the channels", func() bool {
		return len(s.find(bo, nexus.EntityMember, map[string]any{"user": fmt.Sprint(bo)})) == 0
	})
	s.refused(bo, "space.leave", "bio", nil, "not a member")
}

func TestPrivateSpaces(t *testing.T) {
	s := newStack(t)
	s.ok(ana, "space.create", "team", map[string]any{"name": "Core team", "private": true})
	if s.get(cy, nexus.EntitySpace, "team") != nil || s.get(cy, nexus.EntityChannel, "team-general") != nil {
		t.Fatal("someone outside sees a private space")
	}
	s.refused(cy, "space.join", "team", nil, "no space")
	s.refused(cy, "space.addMember", "team", map[string]any{"user": fmt.Sprint(cy)}, "no space")

	// Ana adds Bo, who sees the space and its channels and posts there
	s.ok(ana, "space.addMember", "team", map[string]any{"user": fmt.Sprint(bo)})
	until(t, "Bo sees the team's channels", func() bool {
		return s.get(bo, nexus.EntitySpace, "team") != nil && s.get(bo, nexus.EntityChannel, "team-general") != nil
	})
	s.ok(bo, "message.post", "m1", map[string]any{"channel": "team-general", "text": "hi"})
	s.refused(bo, "space.addMember", "team", map[string]any{"user": fmt.Sprint(cy)}, "your role in this space")

	// Ana makes Cy a moderator; Cy removes Bo, who loses the channels
	s.ok(ana, "space.addMember", "team", map[string]any{"user": fmt.Sprint(cy), "role": "moderator"})
	until(t, "Cy sees the team", func() bool { return s.get(cy, nexus.EntitySpace, "team") != nil })
	s.refused(cy, "space.removeMember", "team", map[string]any{"user": fmt.Sprint(ana)}, "only an owner removes an owner")
	until(t, "Cy moderates", func() bool {
		return s.do(cy, "space.removeMember", "team", map[string]any{"user": fmt.Sprint(bo)}).Common.Code < 300
	})
	until(t, "Bo's membership gone", func() bool { return s.get(ana, nexus.EntitySpaceMember, "team-8") == nil })
	until(t, "Bo out of general", func() bool { return s.get(ana, nexus.EntityMember, "team-general-8") == nil })
	until(t, "Bo loses the space", func() bool { return s.get(bo, nexus.EntitySpace, "team") == nil })
	until(t, "Bo loses the team", func() bool {
		return s.get(bo, nexus.EntitySpace, "team") == nil && s.get(bo, nexus.EntityChannel, "team-general") == nil
	})
}
