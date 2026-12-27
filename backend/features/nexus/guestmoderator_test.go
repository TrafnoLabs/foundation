package nexus_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"gorm.io/gorm"
)

// Forge 68w-3: a guest who moderates a space does what its moderators do in
// its channels: pins, makes boards, marks topics, removes posts and answers
// reports. As a writer they are refused each of them, and in a direct
// conversation either person pins.
func TestGuestModerates(t *testing.T) {
	const gil = uint64(31)
	authz.SetGuests(func(_ context.Context, _ *gorm.DB, tenant, user uint64) (bool, error) {
		return tenant == 1 && user == gil, nil
	})
	t.Cleanup(func() { authz.SetGuests(nil) })
	s := newStack(t)
	guest := user(gil).Principal
	guest.Guest = true
	asGil := func(command, target string, args any) bus.Result {
		raw, _ := json.Marshal(args)
		return s.bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: guest},
			ID: fmt.Sprintf("c%d", s.n.Add(1)), Type: "nexus." + command, Target: target, Args: raw})
	}
	s.ok(ana, "space.create", "gm", map[string]any{"name": "Beta"})
	s.ok(ana, "channel.create", "gm-forum", map[string]any{"name": "forum", "space": "gm", "style": "forum"})
	s.ok(ana, "board.create", "gm-b", map[string]any{"channel": "gm-forum", "name": "Ideas"})
	s.ok(ana, "space.addMember", "gm", map[string]any{"user": fmt.Sprint(gil), "role": "writer"})
	s.ok(ana, "space.addMember", "gm", map[string]any{"user": fmt.Sprint(bo), "role": "writer"})
	for _, ch := range []string{"gm-general", "gm-forum"} {
		until(t, "Gil's role on "+ch, func() bool { return authz.HasRole(t.Context(), guest, "channelGuest", ch) })
	}
	until(t, "Bo in the forum", func() bool { return s.get(ana, nexus.EntityMember, fmt.Sprint("gm-forum-", bo)) != nil })
	s.ok(ana, "message.post", "gm-m", map[string]any{"channel": "gm-general", "text": "Read me first"})
	s.ok(bo, "message.post", "gm-t", map[string]any{"channel": "gm-forum", "board": "gm-b", "subject": "Dark mode", "text": "Please"})
	s.ok(bo, "message.post", "gm-r", map[string]any{"channel": "gm-forum", "parent": "gm-t", "text": "Spam"})
	s.ok(ana, "message.report", "gm-r", map[string]any{"reason": "spam"})
	s.settle()

	doings := []struct {
		command, target string
		args            map[string]any
	}{
		{"message.pin", "gm-m", map[string]any{}},
		{"message.pin", "gm-m", map[string]any{"pinned": false}},
		{"board.create", "gm-b2", map[string]any{"channel": "gm-forum", "name": "Bugs"}},
		{"board.update", "gm-b", map[string]any{"description": "What you would like"}},
		{"topic.setFlags", "gm-t", map[string]any{"sticky": true}},
		{"topic.note", "gm-t", map[string]any{"text": "asked before"}},
	}
	for _, d := range doings[:1] {
		if res := asGil(d.command, d.target, d.args); res.Common.Code < 300 {
			t.Errorf("a guest writer may %s", d.command)
		} else if len(res.Problems) == 0 || !strings.Contains(res.Problems[0].Message, "lets pin") {
			t.Errorf("%s refused with %+v", d.command, res.Problems)
		}
	}
	for _, d := range doings[2:] {
		if res := asGil(d.command, d.target, d.args); res.Common.Code < 300 {
			t.Errorf("a guest writer may %s", d.command)
		}
	}

	s.ok(ana, "space.setRole", "gm", map[string]any{"user": fmt.Sprint(gil), "role": "moderator"})
	s.settle()
	for _, d := range doings {
		if res := asGil(d.command, d.target, d.args); res.Common.Code >= 300 {
			t.Errorf("a guest moderator's %s %v: %s %+v", d.command, d.args, res.Common.Message, res.Problems)
		}
	}
	until(t, "the topic sticky", func() bool { return str(s.get(ana, nexus.EntityMessage, "gm-t"), "sticky") == "true" })

	// A report made while they moderate names them, and they answer it
	s.ok(bo, "message.post", "gm-r2", map[string]any{"channel": "gm-forum", "parent": "gm-t", "text": "More spam"})
	s.ok(ana, "message.report", "gm-r2", map[string]any{"reason": "spam"})
	if res := asGil("report.resolve", fmt.Sprint("gm-r2-r-", ana), map[string]any{"action": "remove"}); res.Common.Code >= 300 {
		t.Errorf("a guest moderator answering a report: %s %+v", res.Common.Message, res.Problems)
	}
	until(t, "the reported reply removed", func() bool { return str(s.get(ana, nexus.EntityMessage, "gm-r2"), "deleted") == "true" })
	if res := asGil("message.remove", "gm-r", map[string]any{"reason": "spam"}); res.Common.Code >= 300 {
		t.Errorf("a guest moderator removing a post: %s %+v", res.Common.Message, res.Problems)
	}

	// Nothing else of theirs grew: they still change no record themselves
	raw, _ := json.Marshal(map[string]any{"entity": nexus.EntityPin, "values": map[string]any{"channel": "gm-general", "message": "gm-m", "by": fmt.Sprint(gil)}})
	if res := s.bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: guest}, ID: "raw-pin", Type: "record.create", Target: "pin-gm-m", Args: raw}); res.Common.Code < 300 {
		t.Error("a guest made a pin with a raw record command")
	}

	// A direct conversation has no moderators: both pin
	dm := dmID(bo, gil)
	s.ok(bo, "dm.start", dm, map[string]any{"user": fmt.Sprint(gil), "space": "gm"})
	until(t, "Gil in the conversation", func() bool { return authz.HasRole(t.Context(), guest, "channelGuest", dm) })
	until(t, "Bo in the conversation", func() bool { return s.get(bo, nexus.EntityMember, fmt.Sprint(dm, "-", bo)) != nil })
	s.ok(bo, "message.post", "gm-d", map[string]any{"channel": dm, "text": "Lunch at noon"})
	if res := asGil("message.pin", "gm-d", map[string]any{}); res.Common.Code >= 300 {
		t.Errorf("a guest pinning in a direct conversation: %s %+v", res.Common.Message, res.Problems)
	}
	s.ok(bo, "message.pin", "gm-d", map[string]any{"pinned": false})
}

// Forge 099-076: a guest who moderates a space runs it from its Access page
// as its other moderators do, with every command that page sends that their
// role allows, and as a writer with none of them.
func TestGuestRunsAccessPage(t *testing.T) {
	const gil = uint64(31)
	authz.SetGuests(func(_ context.Context, _ *gorm.DB, tenant, user uint64) (bool, error) {
		return tenant == 1 && user == gil, nil
	})
	t.Cleanup(func() { authz.SetGuests(nil) })
	s := newStack(t)
	guest := user(gil).Principal
	guest.Guest = true
	asGil := func(command, target string, args any) bus.Result {
		raw, _ := json.Marshal(args)
		return s.bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: guest},
			ID: fmt.Sprintf("a%d", s.n.Add(1)), Type: "nexus." + command, Target: target, Args: raw})
	}
	s.ok(ana, "space.create", "ga", map[string]any{"name": "Beta", "private": true})
	s.ok(ana, "space.addMember", "ga", map[string]any{"user": fmt.Sprint(gil), "role": "writer"})
	s.ok(ana, "space.addMember", "ga", map[string]any{"user": fmt.Sprint(bo), "role": "writer"})
	s.settle()

	doings := []struct {
		command, target string
		args            map[string]any
	}{
		{"space.setRole", "ga", map[string]any{"user": fmt.Sprint(bo), "role": "viewer"}},
		{"space.setDMs", "ga", map[string]any{"dms": "off"}},
		{"invite.create", "ga", map[string]any{"kind": "open", "role": "writer", "days": 7, "maxUses": 5}},
		{"badge.save", "ga-badge", map[string]any{"space": "ga", "name": "Early"}},
		{"badge.give", "ga-badge", map[string]any{"user": fmt.Sprint(bo)}},
		{"badge.take", "ga-badge", map[string]any{"user": fmt.Sprint(bo)}},
		{"badge.delete", "ga-badge", map[string]any{}},
		{"space.approve", "ga", map[string]any{"user": fmt.Sprint(bo)}},
		{"block.create", "ga", map[string]any{"email": "spam@example.com"}},
		{"space.removeMember", "ga", map[string]any{"user": fmt.Sprint(bo)}},
	}
	for _, d := range doings {
		if res := asGil(d.command, d.target, d.args); res.Common.Code < 300 {
			t.Errorf("a guest writer may %s", d.command)
		}
	}
	s.ok(ana, "space.setRole", "ga", map[string]any{"user": fmt.Sprint(gil), "role": "moderator"})
	until(t, "Gil a moderator", func() bool { return authz.HasRole(t.Context(), guest, "spaceModerator", "ga") })
	for _, d := range doings {
		if res := asGil(d.command, d.target, d.args); res.Common.Code >= 300 {
			t.Errorf("a guest moderator's %s %v: %s %+v", d.command, d.args, res.Common.Message, res.Problems)
		}
		s.settle()
	}
	// The page lists the invite they made, and they take it back
	var invite string
	until(t, "the invite listed for its maker", func() bool {
		res, err := data.Find(features.ServiceArgs{Ctx: t.Context(), Principal: guest}, s.data, data.Query{Entity: nexus.EntityInvite, Where: map[string]json.RawMessage{"space": json.RawMessage(`"ga"`)}, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Records) == 1 {
			invite = str(res.Records[0], "_id")
		}
		return invite != ""
	})
	if res := asGil("invite.revoke", invite, map[string]any{}); res.Common.Code >= 300 {
		t.Errorf("a guest moderator revoking an invite: %s %+v", res.Common.Message, res.Problems)
	}
	// Only through the commands: no raw record command is theirs
	raw, _ := json.Marshal(map[string]any{"entity": nexus.EntitySpaceMember, "set": map[string]any{"role": "owner"}})
	if res := s.bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: guest}, ID: "raw-role", Type: "record.update", Target: fmt.Sprint("ga-", gil), Args: raw}); res.Common.Code < 300 {
		t.Error("a guest changed their own role with a raw record command")
	}
	// What only an owner does stays an owner's
	if res := asGil("space.setRole", "ga", map[string]any{"user": fmt.Sprint(gil), "role": "owner"}); res.Common.Code < 300 {
		t.Error("a guest made themselves an owner")
	}
	if res := asGil("space.setAudiences", "ga", map[string]any{"audiences": []any{map[string]any{"who": "members", "role": "writer"}}}); res.Common.Code < 300 {
		t.Error("a guest moderator changed the audiences")
	}
}
