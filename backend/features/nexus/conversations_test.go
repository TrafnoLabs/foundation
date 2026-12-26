package nexus_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"gorm.io/gorm"
)

// texts are what a person reads in a channel, oldest or not, the app's
// notices among them.
func (s *stack) texts(as uint64, channel string) string {
	var out []string
	for _, m := range s.find(as, nexus.EntityMessage, map[string]any{"channel": channel}) {
		out = append(out, str(m, "text"))
	}
	return strings.Join(out, " | ")
}

// people is how many a conversation says are in it: 0 while it is made.
func (s *stack) people(as uint64, channel string) float64 {
	n, _ := strconv.ParseFloat(str(s.get(as, nexus.EntityChannel, channel), "people"), 64)
	return n
}

// also puts one more person in the tenant: a member, who holds the app's
// user role, or a guest, who does not.
func (s *stack) also(id uint64, guest bool) {
	s.t.Helper()
	s.more.Store(id, guest)
	if guest {
		return
	}
	roles, _ := s.pol.Roles()
	for role, r := range roles {
		if r.App == nexus.AppID && r.AppRole == "user" {
			if _, err := s.pol.Grant(s.t.Context(), nil, authz.GrantArgs{UserID: id, RoleID: role, Resource: "tenant:1"}); err != nil {
				s.t.Fatal(err)
			}
		}
	}
}

// Forge 26m-3: a private conversation of several people grows from a
// direct one, which stays as it was. Whoever adds someone chooses what
// they see: only what is written from then on, which every way of
// reading holds to, or everything whoever adds them sees, and no more.
func TestConversationsOfSeveralPeople(t *testing.T) {
	const dee, eli = uint64(41), uint64(42)
	s := newStack(t)
	s.also(dee, false)
	s.also(eli, false)
	id := func(u uint64) string { return fmt.Sprint(u) }
	dm := dmID(ana, bo)
	s.ok(ana, "dm.open", dm, map[string]any{"user": id(bo)})
	until(t, "Bo in the direct conversation", func() bool { return s.get(bo, nexus.EntityChannel, dm) != nil })
	// The direct conversation has a file, which its copy keeps for itself
	server := s.fileServer(nexusfiles.Settings{}, time.Now)
	data.GuardFiles("nexus", nexusfiles.Guard{Deps: func() nexusfiles.Deps { return server.d }})
	t.Cleanup(func() { data.GuardFiles("nexus", nil) })
	plan := server.must(ana, dm, "plan.png", pngHead+"plan")
	s.ok(ana, "message.post", "old1", map[string]any{"channel": dm, "text": "the budget is tight", "files": []any{plan}})
	s.ok(bo, "message.post", "old2", map[string]any{"channel": dm, "text": "very tight", "parent": "old1"})

	// Who may, and with whom
	all := map[string]any{"people": []string{id(cy)}, "from": dm, "history": "all"}
	s.refused(cy, "group.start", "dm-g-aaaa", map[string]any{"people": []string{id(dee)}, "from": dm, "history": "all"}, "you are not in that conversation")
	s.refused(ana, "group.start", "elsewhere", all, "a conversation's id is dm-g-")
	s.refused(ana, "group.start", "dm-g-aaaa", map[string]any{"people": []string{id(cy)}}, "with one person, write to them directly")
	s.refused(ana, "group.start", "dm-g-aaaa", map[string]any{"people": []string{id(cy), "999"}}, "not in this tenant")
	s.ok(cy, "user.block", fmt.Sprint(cy, "-", bo), map[string]any{"user": id(bo)})
	s.refused(ana, "group.start", "dm-g-aaaa", all, "do not take messages from each other")
	s.ok(cy, "user.unblock", fmt.Sprint(cy, "-", bo), map[string]any{"user": id(bo)})

	// The whole earlier conversation comes along, and the direct one stays
	s.ok(ana, "group.start", "dm-g-aaaa", all)
	until(t, "the three in it", func() bool { return s.people(cy, "dm-g-aaaa") == 3 && s.people(bo, "dm-g-aaaa") == 3 })
	if got := s.texts(cy, "dm-g-aaaa"); !strings.Contains(got, "the budget is tight") || !strings.Contains(got, "very tight") || !strings.Contains(got, "Everyone here sees what was written before") {
		t.Fatalf("Cy reads %q", got)
	}
	if reply := s.get(cy, nexus.EntityMessage, "dm-g-aaaa-old2"); str(reply, "parent") != "dm-g-aaaa-old1" || str(reply, "author") != id(bo) {
		t.Fatalf("the copied reply is %v", reply)
	}
	var kept []records.FileRef
	if _ = json.Unmarshal(s.get(cy, nexus.EntityMessage, "dm-g-aaaa-old1")["files"], &kept); len(kept) != 1 || kept[0].ID == plan.ID {
		t.Fatalf("the copy's files are %+v", kept)
	}
	if w := server.open(cy, "dm-g-aaaa-old1", kept[0].ID); w.Code != 200 || w.Body.String() != pngHead+"plan" {
		t.Fatalf("Cy opens the copied file: %d", w.Code)
	}
	if got := s.texts(cy, dm); got != "" {
		t.Fatalf("Cy reads the direct conversation: %q", got)
	}

	// Only new messages: nothing from before is read, however it is asked
	s.ok(bo, "message.post", "mid1", map[string]any{"channel": "dm-g-aaaa", "text": "Dee must not see this"})
	s.ok(ana, "reaction.toggle", "mid1", map[string]any{"emoji": "👍"})
	s.ok(ana, "message.pin", "mid1", map[string]any{"pinned": true})
	s.refused(dee, "group.add", "ask1", map[string]any{"channel": "dm-g-aaaa", "people": []string{id(dee)}}, "you are not in that conversation")
	s.ok(cy, "group.add", "ask1", map[string]any{"channel": "dm-g-aaaa", "people": []string{id(dee)}})
	until(t, "Dee in it", func() bool { return s.people(dee, "dm-g-aaaa") == 4 })
	s.ok(ana, "message.post", "new1", map[string]any{"channel": "dm-g-aaaa", "text": "welcome Dee"})
	until(t, "Dee reads what is new", func() bool { return strings.Contains(s.texts(dee, "dm-g-aaaa"), "welcome Dee") })
	if got := s.texts(dee, "dm-g-aaaa"); strings.Contains(got, "budget") || strings.Contains(got, "tight") || strings.Contains(got, "must not see") || !strings.Contains(got, "They see only messages from here on") {
		t.Fatalf("Dee reads %q", got)
	}
	if s.get(dee, nexus.EntityMessage, "mid1") != nil || len(s.find(dee, nexus.EntityReaction, map[string]any{"message": "mid1"})) > 0 || len(s.find(dee, nexus.EntityPin, map[string]any{"channel": "dm-g-aaaa"})) > 0 {
		t.Fatal("Dee reads a message, reaction or pin from before")
	}
	if w := server.open(dee, "dm-g-aaaa-old1", kept[0].ID); w.Code != 404 {
		t.Fatalf("Dee opens a file from before: %d", w.Code)
	}
	read, _ := json.Marshal(s.readChannel(dee, map[string]any{"channel": "dm-g-aaaa"}))
	if got := string(read); strings.Contains(got, "budget") || strings.Contains(got, "must not see") || !strings.Contains(got, "welcome Dee") {
		t.Fatalf("an assistant reads Dee %s", got)
	}
	search := func(as uint64) string {
		found, err := data.SearchRecords(user(as), s.data, data.SearchQuery{Entity: nexus.EntityMessage, Text: "must not see this", Limit: 20})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(found)
		return string(b)
	}
	until(t, "Bo finds it by its words", func() bool { return strings.Contains(search(bo), "must not see") })
	if got := search(dee); strings.Contains(got, "must not see") {
		t.Fatalf("Dee finds a message from before: %s", got)
	}
	if s.get(bo, nexus.EntityMessage, "mid1") == nil || len(s.find(cy, nexus.EntityPin, map[string]any{"channel": "dm-g-aaaa"})) != 1 {
		t.Fatal("those there before no longer read what they did")
	}
	if res := s.do(dee, "reaction.toggle", "mid1", map[string]any{"emoji": "👀"}); res.Common.Code < 300 {
		t.Fatal("Dee reacts to a message from before")
	}

	// Everything is what whoever adds them sees, never more
	s.ok(dee, "group.add", "ask2", map[string]any{"channel": "dm-g-aaaa", "people": []string{id(eli)}, "history": "all"})
	until(t, "Eli in it", func() bool { return s.people(eli, "dm-g-aaaa") == 5 })
	if got := s.texts(eli, "dm-g-aaaa"); strings.Contains(got, "must not see") || strings.Contains(got, "budget") || !strings.Contains(got, "welcome Dee") {
		t.Fatalf("Eli, added by Dee, reads %q", got)
	}

	// A membership made by hand lets nobody in
	raw, _ := json.Marshal(map[string]any{"entity": nexus.EntityMember, "values": map[string]any{"channel": "dm-g-aaaa", "user": "77", "role": "member"}})
	if res := s.bus.Execute(bus.Request{ServiceArgs: user(ana), ID: "raw1", Type: "record.create", Target: "dm-g-aaaa-77", Args: raw}); res.Common.Code < 300 {
		t.Fatal("a membership is made by hand")
	}
	s.refused(ana, "channel.addMember", "dm-g-aaaa", map[string]any{"user": id(77)}, "use Add people")

	// Its name: its people's until someone in it names it
	label := func(as uint64) string {
		b, _ := json.Marshal(s.query(as, "channels", map[string]any{}))
		return string(b)
	}
	if got := label(ana); !strings.Contains(got, `"group":true`) || !strings.Contains(got, "others") {
		t.Fatalf("Ana's conversations: %s", got)
	}
	s.refused(ana, "channel.rename", dm, map[string]any{"name": "Us"}, "called by the other person's name")
	s.ok(eli, "channel.rename", "dm-g-aaaa", map[string]any{"name": "Budget"})
	until(t, "the name", func() bool {
		return strings.Contains(label(bo), `"peerName":"Budget"`) && strings.Contains(s.texts(bo, "dm-g-aaaa"), "named the conversation Budget")
	})
	// Someone who left and is added again sees only what is new
	s.ok(eli, "channel.leave", "dm-g-aaaa", map[string]any{})
	until(t, "Eli out", func() bool { return s.get(eli, nexus.EntityChannel, "dm-g-aaaa") == nil })
	s.ok(ana, "group.add", "ask4", map[string]any{"channel": "dm-g-aaaa", "people": []string{id(eli)}, "history": "new"})
	until(t, "Eli back", func() bool { return strings.Contains(s.texts(eli, "dm-g-aaaa"), "added") })
	if got := s.texts(eli, "dm-g-aaaa"); strings.Contains(got, "welcome Dee") {
		t.Fatalf("Eli, added again, reads %q", got)
	}
	// Added again with everything, by someone who sees it all: all of it
	s.ok(eli, "channel.leave", "dm-g-aaaa", map[string]any{})
	until(t, "Eli out again", func() bool { return s.get(eli, nexus.EntityChannel, "dm-g-aaaa") == nil })
	s.ok(bo, "group.add", "ask5", map[string]any{"channel": "dm-g-aaaa", "people": []string{id(eli)}, "history": "all"})
	until(t, "Eli sees it all", func() bool {
		got := s.texts(eli, "dm-g-aaaa")
		return strings.Contains(got, "budget") && strings.Contains(got, "must not see") && strings.Contains(got, "They see the whole conversation")
	})
	if heardAs(s, cy, "the budget is tight") {
		t.Fatal("Cy is told of a message carried over")
	}
}

func heardAs(s *stack, who uint64, what string) bool {
	v, _, _ := s.subs.Once(user(who), notifications.MineQuery, json.RawMessage(`{}`))
	b, _ := json.Marshal(v)
	return strings.Contains(string(b), what)
}

// Forge 26m-3: a guest starts one and is in one only through a space
// they all share that lets people write to each other.
func TestConversationsWithGuests(t *testing.T) {
	const gil = uint64(31)
	authz.SetGuests(func(_ context.Context, _ *gorm.DB, tenant, user uint64) (bool, error) {
		return tenant == 1 && user == gil, nil
	})
	t.Cleanup(func() { authz.SetGuests(nil) })
	s := newStack(t)
	s.also(gil, true)
	guest := user(gil)
	guest.Principal.Guest = true
	g := func(u uint64) string { return fmt.Sprint(u) }
	s.ok(ana, "space.create", "beta", map[string]any{"name": "Beta"})
	for _, u := range []uint64{gil, bo} {
		s.ok(ana, "space.addMember", "beta", map[string]any{"user": g(u), "role": "writer"})
	}
	until(t, "Gil in Beta", func() bool { return authz.HasRole(t.Context(), guest.Principal, "spaceMember", "beta") })
	do := func(command, target string, args any) (int, string) {
		raw, _ := json.Marshal(args)
		res := s.bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: guest.Principal}, ID: fmt.Sprintf("g%d", s.n.Add(1)), Type: "nexus." + command, Target: target, Args: raw})
		return int(res.Common.Code), fmt.Sprint(res.Common.Message, res.Problems)
	}
	s.refused(ana, "group.start", "dm-g-bbbb", map[string]any{"people": []string{g(gil), g(cy)}}, "you must all be in one space")
	s.ok(ana, "space.setDMs", "beta", map[string]any{"dms": "members"})
	s.refused(ana, "group.start", "dm-g-bbbb", map[string]any{"people": []string{g(gil), g(bo)}}, "you must all be in one space")
	s.ok(ana, "space.setDMs", "beta", map[string]any{"dms": "everyone"})
	if code, why := do("group.start", "dm-g-bbbb", map[string]any{"people": []string{g(ana), g(bo)}, "name": "Testers"}); code >= 300 {
		t.Fatal("a guest starts one: ", why)
	}
	until(t, "the guest in it", func() bool {
		c := s.get(bo, nexus.EntityChannel, "dm-g-bbbb")
		return str(c, "dmSpace") == "beta" && s.people(bo, "dm-g-bbbb") == 3 && authz.HasRole(t.Context(), guest.Principal, "channelGuest", "dm-g-bbbb")
	})
	until(t, "the guest writes there", func() bool {
		code, _ := do("message.post", "gm1", map[string]any{"channel": "dm-g-bbbb", "text": "hello both"})
		return code < 300
	})
	s.refused(ana, "group.add", "ask3", map[string]any{"channel": "dm-g-bbbb", "people": []string{g(cy)}}, "they must be in the space")
	if code, why := do("channel.rename", "dm-g-bbbb", map[string]any{"name": "First testers"}); code >= 300 {
		t.Fatal("a guest renames it: ", why)
	}
	until(t, "the new name", func() bool { return str(s.get(ana, nexus.EntityChannel, "dm-g-bbbb"), "name") == "First testers" })
}
