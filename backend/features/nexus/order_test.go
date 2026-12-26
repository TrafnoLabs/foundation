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
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	"gorm.io/gorm"
)

// orderOf is the channels of a space as a person's nexus.channels lists them.
func orderOf(r map[string]any, space string) string {
	var out []string
	list, _ := r["channels"].([]any)
	for _, c := range list {
		if m := c.(map[string]any); m["space"] == space {
			out = append(out, strings.TrimPrefix(m["id"].(string), space+"-"))
		}
	}
	return strings.Join(out, " ")
}

func actionsOf(r map[string]any, list, id string) []string {
	rows, _ := r[list].([]any)
	for _, c := range rows {
		if m := c.(map[string]any); m["id"] == id {
			var out []string
			for _, a := range m["actions"].([]any) {
				out = append(out, a.(string))
			}
			return append(out, "")[:max(len(out), 1)]
		}
	}
	return []string{"not listed"}
}

// Forge 26m-4: a space's channels are in the order somebody who may manage
// them put them in, for everyone; until then by name, and a new one last.
func TestChannelOrder(t *testing.T) {
	s := newStack(t)
	s.contributeMine(nil)
	s.ok(ana, "space.create", "o", map[string]any{"name": "Ordered"})
	for _, c := range []string{"alpha", "delta", "beta"} {
		s.ok(ana, "channel.create", "o-"+c, map[string]any{"name": c, "space": "o"})
	}
	s.ok(ana, "space.create", "o2", map[string]any{"name": "Elsewhere"})
	s.ok(ana, "space.addMember", "o", map[string]any{"user": fmt.Sprint(bo), "role": "moderator"})
	s.ok(ana, "space.addMember", "o", map[string]any{"user": fmt.Sprint(cy), "role": "writer"})
	sees := func(who uint64, want string) {
		t.Helper()
		got := ""
		for range 100 {
			s.settle()
			if got = orderOf(s.query(who, "channels", map[string]any{}), "o"); got == want {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%d sees %q, want %q", who, got, want)
	}
	sees(ana, "alpha announcements beta delta general")
	sees(cy, "alpha announcements beta delta general")

	// A private channel Ana is not in: never moved, nor told of
	s.ok(bo, "channel.create", "o-cave", map[string]any{"name": "cave", "space": "o", "private": true})
	sees(bo, "alpha announcements beta cave delta general")

	// The first move keeps every other channel's place
	s.ok(ana, "channel.move", "o-general", map[string]any{"before": "o-alpha"})
	sees(ana, "general alpha announcements beta delta")
	sees(cy, "general alpha announcements beta delta")
	sees(bo, "general alpha announcements beta delta cave")
	if s.get(bo, nexus.EntityChannel, "o-cave")["rank"] != nil {
		t.Error("a hidden channel was given a place")
	}
	s.ok(ana, "channel.move", "o-delta", map[string]any{"after": "o-general", "before": "o-alpha"})
	sees(cy, "general delta alpha announcements beta")
	s.ok(ana, "channel.move", "o-general", map[string]any{"after": "o-beta"})
	sees(cy, "delta alpha announcements beta general")

	// A new channel comes last, and moves in with the rest
	s.ok(ana, "channel.create", "o-aa", map[string]any{"name": "aa", "space": "o"})
	sees(ana, "delta alpha announcements beta general aa")
	s.ok(ana, "channel.move", "o-beta", map[string]any{"after": "o-aa"})
	sees(ana, "delta alpha announcements general aa beta")

	// Refused
	s.refused(cy, "channel.move", "o-aa", map[string]any{"before": "o-delta"}, "does not let you order")
	s.refused(bo, "channel.move", "o-aa", map[string]any{"before": "o-delta"}, "does not let you order")
	s.refused(ana, "channel.move", "o-aa", map[string]any{}, "after or before")
	s.refused(ana, "channel.move", "o-aa", map[string]any{"after": "o-aa"}, "next to itself")
	s.refused(ana, "channel.move", "o-aa", map[string]any{"after": "o2-general"}, "no channel o2-general in its space")
	s.refused(ana, "channel.move", "o-aa", map[string]any{"after": "o-cave"}, "no channel o-cave in its space")
	s.ok(ana, "channel.create", "loose", map[string]any{"name": "loose"})
	s.refused(ana, "channel.move", "loose", map[string]any{"after": "o-aa"}, "only a space's channels")
	s.ok(ana, "channel.archive", "o-aa", nil)
	s.refused(ana, "channel.move", "o-aa", map[string]any{"after": "o-delta"}, "archived")

	// A moderator the space lets manage channels moves them too, and two
	// people moving at once are both heard
	s.ok(ana, "space.setPermissions", "o", map[string]any{"role": "moderator", "permissions": map[string]any{"manageChannels": true}})
	s.settle()
	var wg sync.WaitGroup
	for who, args := range map[uint64][2]string{ana: {"o-delta", "o-general"}, bo: {"o-beta", "o-alpha"}} {
		wg.Go(func() {
			if res := s.do(who, "channel.move", args[0], map[string]any{"before": args[1]}); res.Common.Code >= 300 {
				t.Errorf("%d moving %s: %s %+v", who, args[0], res.Common.Message, res.Problems)
			}
		})
	}
	wg.Wait()
	until(t, "one order for everyone", func() bool {
		s.settle()
		a := orderOf(s.query(ana, "channels", map[string]any{}), "o")
		return a != "delta alpha announcements general aa beta" && a == orderOf(s.query(cy, "channels", map[string]any{}), "o")
	})
	s.ok(ana, "channel.move", "o-beta", map[string]any{"before": "o-alpha"})
	s.ok(ana, "channel.move", "o-delta", map[string]any{"before": "o-general"})
	sees(cy, "beta alpha announcements delta general aa")

	// The side panel keeps the order, with what each may do
	m := s.mine(ana)
	until(t, "Ana's side panel", func() bool {
		var got []string
		menu := ""
		for _, c := range m.get().Channels {
			if c["space"] == "o" {
				got = append(got, c["name"].(string))
				if c["name"] == "beta" {
					raw, _ := json.Marshal(c["menu"])
					menu = string(raw)
				}
			}
		}
		return strings.Join(got, " ") == "beta alpha announcements delta general" && strings.Contains(menu, `"down"`) && !strings.Contains(menu, `"up"`)
	})
}

// Forge 26m-4: every action a row names is a command its reader may send,
// and every one it leaves out is refused.
func TestRowActions(t *testing.T) {
	const gil = uint64(31)
	authz.SetGuests(func(_ context.Context, _ *gorm.DB, tenant, user uint64) (bool, error) {
		return tenant == 1 && user == gil, nil
	})
	t.Cleanup(func() { authz.SetGuests(nil) })
	s := newStack(t)
	roles, _ := s.pol.Roles()
	for id, r := range roles {
		if r.App == nexus.AppID && r.AppRole == "user" { // Dee is a member as the others are
			if _, err := s.pol.Grant(t.Context(), nil, authz.GrantArgs{UserID: dee, RoleID: id, Resource: "tenant:1"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.ok(ana, "space.create", "r", map[string]any{"name": "Rows"})
	s.ok(ana, "channel.create", "r-news", map[string]any{"name": "news", "space": "r"})
	people := map[uint64]string{bo: "moderator", cy: "writer", dee: "viewer", gil: "moderator"}
	for who, role := range people {
		s.ok(ana, "space.addMember", "r", map[string]any{"user": fmt.Sprint(who), "role": role})
	}
	s.ok(ana, "space.setPermissions", "r", map[string]any{"role": "moderator", "permissions": map[string]any{"manageChannels": true}})
	principal := func(who uint64) features.Principal {
		p := user(who).Principal
		p.Guest = who == gil
		return p
	}
	until(t, "Gil's role", func() bool { return authz.HasRole(t.Context(), principal(gil), "channelGuest", "r-news") })
	for _, who := range []uint64{bo, cy, dee} {
		until(t, "everyone in", func() bool { return s.get(who, nexus.EntityMember, fmt.Sprint("r-news-", who)) != nil })
	}
	send := func(who uint64, command, target string, args any) bus.Result {
		raw, _ := json.Marshal(args)
		return s.bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: principal(who)},
			ID: fmt.Sprintf("r%d", s.n.Add(1)), Type: "nexus." + command, Target: target, Args: raw})
	}
	asks := func(who uint64) map[string]any {
		t.Helper()
		data, _, fail := s.subs.Once(features.ServiceArgs{Ctx: context.Background(), Principal: principal(who)}, "nexus.channels", json.RawMessage(`{}`))
		if fail != nil {
			t.Fatalf("%d: %s", who, fail.Message)
		}
		raw, _ := json.Marshal(data)
		var r map[string]any
		_ = json.Unmarshal(raw, &r)
		return r
	}
	try := func(who uint64, action, id string) bus.Result {
		switch action {
		case "addPeople":
			return send(who, "channel.addMember", id, map[string]any{"user": fmt.Sprint(700 + s.n.Add(1))})
		case "rename":
			return send(who, "channel.rename", id, map[string]any{"name": fmt.Sprint("named", s.n.Add(1))})
		case "move":
			return send(who, "channel.move", id, map[string]any{"after": "r-general"})
		case "newChannel":
			return send(who, "channel.create", fmt.Sprint(id, "-new", who), map[string]any{"name": "new", "space": id})
		case "archive":
			return send(who, "channel.archive", id, map[string]any{})
		case "leaveSpace":
			return send(who, "space.leave", id, map[string]any{})
		}
		return send(who, "channel.leave", id, map[string]any{})
	}
	// Conversations: two people, then one of several
	dm := dmID(ana, bo)
	s.ok(ana, "dm.start", dm, map[string]any{"user": fmt.Sprint(bo)})
	until(t, "Bo in it", func() bool { return actionsOf(asks(bo), "channels", dm)[0] != "not listed" })
	if got := strings.Join(actionsOf(asks(bo), "channels", dm), " "); got != "addPeople block" {
		t.Errorf("a direct conversation offers %q", got)
	}
	s.ok(ana, "group.start", "dm-g-rows", map[string]any{"people": []string{fmt.Sprint(cy), fmt.Sprint(bo)}})
	until(t, "Cy in it", func() bool { return actionsOf(asks(cy), "channels", "dm-g-rows")[0] != "not listed" })
	if got := strings.Join(actionsOf(asks(cy), "channels", "dm-g-rows"), " "); got != "addPeople rename leave" {
		t.Errorf("a conversation of several offers %q", got)
	}
	s.ok(bo, "user.block", fmt.Sprint(bo, "-", ana), map[string]any{"user": fmt.Sprint(ana)})
	s.settle()
	if got := strings.Join(actionsOf(asks(bo), "channels", dm), " "); got != "addPeople unblock" {
		t.Errorf("a direct conversation with someone blocked offers %q", got)
	}

	want := map[uint64]string{
		ana: "addPeople rename move leave archive", bo: "addPeople rename move leave archive",
		cy: "addPeople leave", dee: "addPeople leave", gil: "", // a guest manages no channels, whatever the role gives
	}
	for who, w := range want {
		s.settle()
		listed := actionsOf(asks(who), "channels", "r-news")
		if strings.Join(listed, " ") != w {
			t.Errorf("%d may %q, want %q", who, listed, w)
		}
		for _, a := range []string{"addPeople", "rename", "move", "leave"} {
			res := try(who, a, "r-news")
			if ok := strings.Contains(" "+w+" ", " "+a+" "); ok != (res.Common.Code < 300) {
				t.Errorf("%d: %s listed %v but answered %d %s %+v", who, a, ok, res.Common.Code, res.Common.Message, res.Problems)
			}
		}
		// each archives a channel of its own, since none comes back
		own := fmt.Sprint("r-arch", who)
		s.ok(ana, "channel.create", own, map[string]any{"name": own, "space": "r"})
		until(t, "in "+own, func() bool { return actionsOf(asks(who), "channels", own)[0] != "not listed" })
		if res := try(who, "archive", own); strings.Contains(w, "archive") != (res.Common.Code < 300) {
			t.Errorf("%d: archive answered %d %s %+v", who, res.Common.Code, res.Common.Message, res.Problems)
		}
	}
	for who, w := range map[uint64]string{ana: "newChannel", bo: "newChannel leave", cy: "leave", gil: "leave"} {
		if got := strings.Join(actionsOf(asks(who), "spaces", "r"), " "); got != w {
			t.Errorf("%d may %q with the space, want %q", who, got, w)
		}
		if res := try(who, "newChannel", "r"); strings.Contains(w, "newChannel") != (res.Common.Code < 300) {
			t.Errorf("%d: a new channel answered %d %s", who, res.Common.Code, res.Common.Message)
		}
		if res := try(who, "leaveSpace", "r"); strings.Contains(w, "leave") != (res.Common.Code < 300) {
			t.Errorf("%d: leaving answered %d %s", who, res.Common.Code, res.Common.Message)
		}
	}
}
