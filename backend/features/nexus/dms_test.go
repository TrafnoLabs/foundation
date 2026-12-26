package nexus_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"gorm.io/gorm"
)

// dmID is the direct conversation's id between two people, as
// nexus.dm.open and nexus.dm.start make it.
func dmID(a, b uint64) string {
	x, y := fmt.Sprint(a), fmt.Sprint(b)
	if y < x {
		x, y = y, x
	}
	return "dm-" + x + "-" + y
}

// Forge 68k-1: direct messages between people who share a space. A
// guest starts one where the space lets guests (the default, Tony
// 2026-12-15); a moderator narrows it to members or turns it off, and a
// community narrows its spaces. Blocking stops direct messages, writing
// in a shared one and mentions; a direct message started in a space is
// reported to that space's moderators, who resolve it without reading
// the conversation. The conversation stays in the space's tenant.
func TestSpaceDirectMessages(t *testing.T) {
	const gil = uint64(31) // a guest of tenant 1
	authz.SetGuests(func(_ context.Context, _ *gorm.DB, tenant, user uint64) (bool, error) {
		return tenant == 1 && user == gil, nil
	})
	t.Cleanup(func() { authz.SetGuests(nil) })
	s := newStack(t)
	heard := func(who uint64, what string) bool {
		raw, _ := json.Marshal(map[string]any{})
		v, _, _ := s.subs.Once(user(who), notifications.MineQuery, raw)
		b, _ := json.Marshal(v)
		return strings.Contains(string(b), what)
	}
	guest := user(gil).Principal
	guest.Guest = true
	asGuest := func(command, target string, args any) bus.Result {
		raw, _ := json.Marshal(args)
		return s.bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: guest},
			ID: fmt.Sprintf("c%d", s.n.Add(1)), Type: "nexus." + command, Target: target, Args: raw})
	}
	guestOK := func(command, target string, args any) {
		t.Helper()
		if res := asGuest(command, target, args); res.Common.Code >= 300 {
			t.Fatalf("guest %s %s: %s %+v", command, target, res.Common.Message, res.Problems)
		}
	}
	guestRefused := func(command, target string, args any, want string) {
		t.Helper()
		res := asGuest(command, target, args)
		got := res.Common.Message
		for _, p := range res.Problems {
			got += " " + p.Message
		}
		if res.Common.Code < 300 || !strings.Contains(got, want) {
			t.Fatalf("guest %s %s: %d %q, want refused with %q", command, target, res.Common.Code, got, want)
		}
	}

	s.ok(ana, "space.create", "beta", map[string]any{"name": "Beta"})
	s.ok(ana, "space.addMember", "beta", map[string]any{"user": fmt.Sprint(gil), "role": "writer"})
	s.ok(ana, "space.addMember", "beta", map[string]any{"user": fmt.Sprint(bo), "role": "writer"})
	until(t, "Gil in Beta", func() bool { return authz.HasRole(t.Context(), guest, "spaceMember", "beta") })
	gb := dmID(gil, bo)

	// Who may start one, and with whom
	guestRefused("dm.start", gb, map[string]any{"user": fmt.Sprint(cy), "space": "beta"}, "a direct conversation's id is")
	guestRefused("dm.start", dmID(gil, cy), map[string]any{"user": fmt.Sprint(cy), "space": "beta"}, "they are not in that space")
	s.refused(cy, "dm.start", dmID(cy, bo), map[string]any{"user": fmt.Sprint(bo), "space": "beta"}, "you are not in that space")
	s.refused(bo, "space.setDMs", "beta", map[string]any{"dms": "off"}, "does not let you set who may start")
	s.refused(ana, "space.setDMs", "beta", map[string]any{"dms": "sometimes"}, "dms must be one of")

	// A moderator narrows it to members: the guest is refused, a member is not
	s.ok(ana, "space.setDMs", "beta", map[string]any{"dms": "members"})
	guestRefused("dm.start", gb, map[string]any{"user": fmt.Sprint(bo), "space": "beta"}, "does not let guests start direct messages")
	until(t, "the channels say members", func() bool {
		b, _ := json.Marshal(s.query(ana, "channels", map[string]any{})["spaces"])
		return strings.Contains(string(b), `"dms":"members"`)
	})

	// By default guests start them too
	s.ok(ana, "space.setDMs", "beta", map[string]any{"dms": "everyone"})
	guestOK("dm.start", gb, map[string]any{"user": fmt.Sprint(bo), "space": "beta"})
	until(t, "the conversation made in the space's tenant", func() bool {
		c := s.get(bo, nexus.EntityChannel, gb)
		return str(c, "kind") == "direct" && str(c, "dmSpace") == "beta" && authz.HasRole(t.Context(), guest, "channelGuest", gb)
	})
	guestOK("dm.start", gb, map[string]any{"user": fmt.Sprint(bo), "space": "beta"}) // again: nothing new
	// Without a space (a person's card, forge 099-069) one both are in is
	// found, that lets them; people sharing none are refused
	s.ok(ana, "space.create", "aside", map[string]any{"name": "Aside"})
	s.ok(ana, "space.addMember", "aside", map[string]any{"user": fmt.Sprint(gil), "role": "writer"})
	s.ok(ana, "space.setDMs", "aside", map[string]any{"dms": "off"})
	s.ok(ana, "dm.start", dmID(ana, gil), map[string]any{"user": fmt.Sprint(gil)})
	until(t, "the conversation in the space that allows it", func() bool {
		return str(s.get(ana, nexus.EntityChannel, dmID(ana, gil)), "dmSpace") == "beta" && authz.HasRole(t.Context(), guest, "channelGuest", dmID(ana, gil))
	})
	// A guest of the tenant sees one a member opens from their card too
	s.ok(cy, "dm.open", dmID(cy, gil), map[string]any{"user": fmt.Sprint(gil)})
	until(t, "Gil sees Cy's conversation", func() bool { return authz.HasRole(t.Context(), guest, "channelGuest", dmID(cy, gil)) })
	s.refused(ana, "dm.start", dmID(ana, cy), map[string]any{"user": fmt.Sprint(cy)}, "you share no space with them")
	until(t, "Gil can write there", func() bool {
		return asGuest("message.post", "g1", map[string]any{"channel": gb, "text": "hi Bo"}).Common.Code < 300
	})
	s.ok(bo, "message.post", "b1", map[string]any{"channel": gb, "text": "hi Gil"})

	// Blocking: no more messages, new conversations or mentions from them
	s.refused(bo, "user.block", fmt.Sprint(bo, "-", bo), map[string]any{"user": fmt.Sprint(bo)}, "name someone else")
	s.ok(bo, "user.block", fmt.Sprint(bo, "-", gil), map[string]any{"user": fmt.Sprint(gil)})
	s.ok(bo, "user.block", fmt.Sprint(bo, "-", gil), map[string]any{"user": fmt.Sprint(gil)}) // already: nothing new
	guestRefused("message.post", "g2", map[string]any{"channel": gb, "text": "still there?"}, "they do not take direct messages from you")
	s.refused(bo, "message.post", "b2", map[string]any{"channel": gb, "text": "bye"}, "you blocked them")
	guestRefused("dm.start", gb, map[string]any{"user": fmt.Sprint(bo), "space": "beta"}, "they do not take direct messages from you")
	guestOK("message.post", "g3", map[string]any{"channel": "beta-general", "text": "@Bo look", "mentions": []string{fmt.Sprint(bo)}})
	s.ok(ana, "message.post", "a3", map[string]any{"channel": "beta-general", "text": "@Bo and you", "mentions": []string{fmt.Sprint(bo)}})
	until(t, "Bo hears Ana", func() bool { return heard(bo, "@Bo and you") })
	time.Sleep(300 * time.Millisecond)
	if heard(bo, "@Bo look") {
		t.Fatal("Bo was told of a mention by someone he blocked")
	}
	s.refused(cy, "user.unblock", fmt.Sprint(cy, "-", gil), map[string]any{"user": fmt.Sprint(gil)}, "you have not blocked them")
	s.ok(bo, "user.unblock", fmt.Sprint(bo, "-", gil), map[string]any{"user": fmt.Sprint(gil)})
	guestOK("message.post", "g4", map[string]any{"channel": gb, "text": "thanks for unblocking"})
	// A guest blocks too, in the space's tenant
	guestOK("user.block", fmt.Sprint(gil, "-", bo), map[string]any{"user": fmt.Sprint(bo)})
	s.refused(bo, "message.post", "b3", map[string]any{"channel": gb, "text": "sorry"}, "they do not take direct messages from you")
	guestOK("user.unblock", fmt.Sprint(gil, "-", bo), map[string]any{"user": fmt.Sprint(bo)})

	// Reporting a direct message reaches the space's moderators, not the other person
	s.ok(bo, "message.report", "g4", map[string]any{"reason": "Unwanted"})
	rep := s.get(ana, nexus.EntityReport, "g4-r-8")
	if str(rep, "space") != "beta" || strings.Contains(string(rep["mods"]), fmt.Sprint(gil)) {
		t.Fatalf("the report: %v", rep)
	}
	until(t, "Ana told of the report", func() bool { return heard(ana, "Direct message reported: Unwanted") })
	if s.get(ana, nexus.EntityMessage, "g4") != nil {
		t.Fatal("a moderator reads a direct conversation she is not in")
	}
	s.refused(bo, "report.resolve", "g4-r-8", map[string]any{"action": "remove"}, "or the space's, resolve reports")
	s.ok(ana, "report.resolve", "g4-r-8", map[string]any{"action": "remove"})
	until(t, "the message removed", func() bool {
		m := s.get(bo, nexus.EntityMessage, "g4")
		return str(m, "deleted") == "true" && str(m, "removedReason") == "Unwanted"
	})

	// Off, by the space or by its community
	s.ok(ana, "space.create", "early", map[string]any{"name": "Early"})
	s.ok(ana, "space.addMember", "early", map[string]any{"user": fmt.Sprint(gil), "role": "writer"})
	s.ok(ana, "space.addMember", "early", map[string]any{"user": fmt.Sprint(cy), "role": "writer"})
	until(t, "Gil in Early", func() bool { return authz.HasRole(t.Context(), guest, "spaceMember", "early") })
	if _, err := s.pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: ana, RoleID: authz.RoleAdmin, Resource: "tenant:1"}); err != nil {
		t.Fatal(err)
	}
	s.pol.Changed()
	s.ok(ana, "community.create", "ax", map[string]any{"name": "Axiom"})
	s.ok(ana, "community.setSpaces", "ax", map[string]any{"spaces": []string{"early"}})
	until(t, "Early in the community", func() bool { return str(s.get(ana, nexus.EntitySpace, "early"), "community") == "ax" })
	s.refused(ana, "community.update", "ax", map[string]any{"dms": "sometimes"}, "dms is members, off or empty")
	s.ok(ana, "community.update", "ax", map[string]any{"dms": "members"})
	guestRefused("dm.start", dmID(gil, cy), map[string]any{"user": fmt.Sprint(cy), "space": "early"}, "does not let guests start direct messages")
	s.ok(cy, "dm.start", dmID(gil, cy), map[string]any{"user": fmt.Sprint(gil), "space": "early"})
	s.ok(ana, "community.update", "ax", map[string]any{"dms": "off"})
	s.refused(cy, "dm.start", dmID(ana, cy), map[string]any{"user": fmt.Sprint(ana), "space": "early"}, "does not allow direct messages")
}
