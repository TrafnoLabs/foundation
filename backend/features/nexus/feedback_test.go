package nexus_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	appimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appservice/impl"
	"github.com/SgtFlame/foundation/backend/features/authz"
	calendarnodes "github.com/SgtFlame/foundation/backend/features/calendar/nodes"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/services/liveservice"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	"github.com/SgtFlame/foundation/backend/features/nexus/feedback"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/nexus/global"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/tasks"
	"github.com/SgtFlame/foundation/backend/features/tasks/tracker"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"
)

const (
	gina uint64 = 61 // a guest of the global tenant, moderating its space there
	dan  uint64 = 12 // a member of tenant 1 with no role in the space
)

// attach keeps a file attached in a channel, as the wiring has it.
func (s *stack) attach(d data.Deps) func(context.Context, features.Principal, string, string, int64, io.Reader) (records.FileRef, error) {
	return nexusfiles.Deps{Records: d, Files: recordsfiles.New(s.srv.JS()),
		JetStreamFor: func(context.Context, uint64) (jetstream.JetStream, error) { return s.srv.JS(), nil }}.Upload
}

// feedbackStack is the Nexus stack with Tasks in tenant 1 and Nexus in the
// global tenant too: Ana runs its spaces from tenant 1, Bo joined Town
// square there as a guest, and Gina moderates it as one. The follower runs
// as two processes.
type feedbackStack struct {
	*stack
	fb feedback.Deps
}

func inGlobal(u uint64, guest bool) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: u, TenantID: features.GlobalTenantID, Guest: guest}}
}

func newFeedbackStack(t *testing.T) *feedbackStack {
	const g = features.GlobalTenantID
	guests := map[uint64]bool{bo: true, gina: true}
	authz.SetGuests(func(_ context.Context, _ *gorm.DB, tenant, user uint64) (bool, error) {
		return tenant == g && guests[user], nil
	})
	t.Cleanup(func() { authz.SetGuests(nil) })
	authz.SetMembersAnywhere(func(_ context.Context, user uint64) bool { return user < 50 })
	t.Cleanup(func() { authz.SetMembersAnywhere(nil) })
	liveservice.SetGlobal(global.Reach{Guest: func(_ context.Context, tenant, u uint64) bool { return tenant == g && guests[u] }})
	t.Cleanup(func() { liveservice.SetGlobal(nil) })

	s := newStack(t)
	calendarnodes.Contribute(s.reg)
	tracker.Contribute(s.reg)
	authz.ContributedRoles.Register(s.reg, authz.ContributedRole{Descriptor: extensions.Descriptor{ID: "nexus.globalAdmin", Source: "nexus"}, Role: authz.GlobalSpacesAdmin()})
	svc := appimpl.New(appimpl.WithDeps(func() appimpl.Deps {
		return appimpl.Deps{Projections: s.p, DB: s.install.DB, Bus: s.bus, Subscriptions: s.subs, Registry: s.reg}
	}))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := nexus.Seed(features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(g)}, s.p, svc, s.bus); err != nil {
		t.Fatal(err)
	}
	if err := tasks.SeedApp(features.ServiceArgs{Ctx: ctx}, features.LocalTenantID, s.p, svc, s.bus); err != nil {
		t.Fatal(err)
	}
	if err := s.jobs.Serve(g); err != nil {
		t.Fatal(err)
	}
	until(t, "the apps running", func() bool {
		_, a := installs.Running(ctx, s.p, g, nexus.AppID)
		_, b := installs.Running(ctx, s.p, 1, tasks.AppID)
		return a && b
	})
	f := &feedbackStack{stack: s, fb: feedback.Deps{Records: s.data, Member: liveservice.MemberArgs, Attach: s.attach(s.data)}}
	if _, err := s.pol.Grant(ctx, nil, authz.GrantArgs{UserID: ana, RoleID: authz.RoleGlobalSpacesAdmin, Resource: "tenant:2"}); err != nil {
		t.Fatal(err)
	}
	for _, u := range []uint64{ana, bo, cy} {
		f.tasksUser(u)
	}
	for range 2 { // two processes share the follower
		p := project.New(s.srv.JS(), s.reg)
		t.Cleanup(p.Close)
		p.SetResolver(installs.ProjectorResolver(func() installs.Deps { return s.install }))
		d := s.data
		d.Projections = p
		feedback.Start(ctx, p, func() feedback.Deps {
			return feedback.Deps{Records: d, Member: liveservice.MemberArgs, Attach: s.attach(d)}
		}, func() ([]uint64, error) { return []uint64{1, g}, nil }, 0)
	}
	f.there(inGlobal(ana, false), "space.create", "town", map[string]any{"name": "Town square", "private": true})
	f.there(inGlobal(ana, false), "space.setAudiences", "town", map[string]any{"audiences": []any{map[string]any{"who": "members", "role": "writer"}}})
	app := features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(g, nexus.AppID)}
	f.there(app, "space.joinEveryone", "town", map[string]any{"user": fmt.Sprint(bo)})
	f.there(inGlobal(ana, false), "space.addMember", "town", map[string]any{"user": fmt.Sprint(gina), "role": "moderator"})
	until(t, "Bo and Gina in general", func() bool {
		return f.in2(nexus.EntityMember, fmt.Sprint("town-general-", bo)) != nil && f.in2(nexus.EntityMember, fmt.Sprint("town-general-", gina)) != nil
	})
	for _, u := range []uint64{bo, gina} { // a job gives the role after the membership
		until(t, "a guest's role in general", func() bool {
			return authz.HasRole(ctx, inGlobal(u, true).Principal, "channelGuest", "town-general")
		})
	}
	return f
}

func (f *feedbackStack) tasksUser(u uint64) {
	f.t.Helper()
	until(f.t, "the Tasks roles", func() bool {
		roles, _ := f.pol.Roles()
		for id, r := range roles {
			if r.App == tasks.AppID && r.AppRole == "user" && r.TenantID == 1 {
				_, err := f.pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: u, RoleID: id, Resource: "tenant:1"})
				return err == nil
			}
		}
		return false
	})
}

// there sends a Nexus command in the global tenant.
func (f *feedbackStack) there(as features.ServiceArgs, command, target string, a any) {
	f.t.Helper()
	raw, _ := json.Marshal(a)
	if res := f.bus.Execute(bus.Request{ServiceArgs: as, ID: fmt.Sprintf("g%d", f.n.Add(1)), Type: "nexus." + command, Target: target, Args: raw}); res.Common.Code >= 300 {
		f.t.Fatalf("%s %s: %s %+v", command, target, res.Common.Message, res.Problems)
	}
	_ = f.p.Settle(context.Background(), features.GlobalTenantID, data.Projector)
}

// post posts as Bo in Town square's general.
func (f *feedbackStack) post(id, text string) {
	f.t.Helper()
	f.there(inGlobal(bo, true), "message.post", id, map[string]any{"channel": "town-general", "text": text})
}

func (f *feedbackStack) in2(entity, id string) data.Record {
	_ = f.p.Settle(context.Background(), features.GlobalTenantID, data.Projector)
	r, _, _ := data.Get(features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(features.GlobalTenantID)}, f.data, entity, id)
	if len(r) == 0 {
		return nil
	}
	return r
}

func (f *feedbackStack) chip(id string) string {
	var v struct{ Status string }
	_ = json.Unmarshal(f.in2(nexus.EntityMessage, id)["feedback"], &v)
	return v.Status
}

// tasks sends a Tasks command as a person of tenant 1.
func (f *feedbackStack) tasks(as uint64, typ, target string, a any) {
	f.t.Helper()
	raw, _ := json.Marshal(a)
	if res := f.bus.Execute(bus.Request{ServiceArgs: user(as), ID: fmt.Sprintf("t%d", f.n.Add(1)), Type: typ, Target: target, Args: raw}); res.Common.Code >= 300 {
		f.t.Fatalf("%s %s: %s %+v", typ, target, res.Common.Message, res.Problems)
	}
	f.settle()
}

func (f *feedbackStack) service(entity, id string) data.Record {
	f.settle()
	r, _, _ := data.Get(features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(1)}, f.data, entity, id)
	if len(r) == 0 {
		return nil
	}
	return r
}

func (f *feedbackStack) statusOf(project, category string) string {
	for _, r := range f.find(ana, tasks.EntityStatus, map[string]any{"project": project}) {
		if str(r, "category") == category {
			return str(r, "_id")
		}
	}
	f.t.Fatalf("%s has no %s status", project, category)
	return ""
}

func (f *feedbackStack) board() feedback.Board {
	f.t.Helper()
	f.post("first", "The first post")
	b, fail := f.fb.SetBoard(user(ana), "2", "first", "")
	if fail != nil {
		f.t.Fatalf("the board: %s", fail.Message)
	}
	return b
}

func refusedWith(t *testing.T, what string, fail *features.ServiceResponse, code string) {
	t.Helper()
	if fail == nil || fail.ErrorCode != code {
		t.Fatalf("%s: %+v, not %s", what, fail, code)
	}
}

// Forge 68n-1: a post in a global space becomes a task in the moderator's
// own tenant, linked both ways; a second press is refused, another post
// links to the same task, and unlinking takes both sides back.
func TestFeedbackTask(t *testing.T) {
	f := newFeedbackStack(t)
	b := f.board()
	if b.Project != "fb-2-town" || b.Name != "Town square feedback" || !b.MayAdd {
		t.Fatalf("the board: %+v", b)
	}
	if pr := f.get(ana, tasks.EntityProject, b.Project); str(pr, "purpose") != "feedback" {
		t.Fatalf("the project: %s", pr)
	}
	f.post("p1", "Export **crashes** on Safari\n\nEvery time.")
	v, fail := f.fb.Look(user(ana), "2", "p1", "")
	if fail != nil || !v.Tasks || v.Board == nil || v.Board.Project != b.Project || v.Title != "Export crashes on Safari" || v.SpaceName != "Town square" || len(v.Projects) != 1 || len(v.Links) != 0 {
		t.Fatalf("look: %+v %+v", v, fail)
	}
	task, fail := f.fb.MakeTask(user(ana), "2", "p1", feedback.Make{Kind: "bug", Priority: "high"})
	if fail != nil {
		t.Fatal(fail.Message)
	}
	if task.ID != "fb2-p1" || task.Status != "open" || !strings.HasPrefix(task.Ref, "TOW-") || task.Reports != 1 {
		t.Fatalf("the task: %+v", task)
	}
	r := f.get(ana, tasks.EntityTask, task.ID)
	const link = "workbench:nexusChannel/town-general?message=p1&tenant=2"
	if str(r, "sourceLink") != link || str(r, "kind") != "bug" || str(r, "priority") != "high" || !strings.Contains(string(r["posts"]), `message=p1`) || str(r, "project") != b.Project || str(r, "_createdBy") == "0" {
		t.Fatalf("the task's record: %s", r)
	}
	l := f.in2(nexus.EntityFeedback, "p1-1-fb2-p1")
	if str(l, "title") != "Export crashes on Safari" || str(l, "ref") != task.Ref || str(l, "space") != "town" || str(l, "by") != fmt.Sprint(ana) || f.chip("p1") != "open" {
		t.Fatalf("the link: %s, the chip %q", l, f.chip("p1"))
	}
	_, fail = f.fb.MakeTask(user(ana), "2", "p1", feedback.Make{})
	refusedWith(t, "a second task from one post", fail, "already_linked")

	// Another post about the same finds the task and links to it, once
	f.post("p2", "Safari export crashes too")
	until(t, "the task looking alike", func() bool {
		v, _ = f.fb.Look(user(ana), "2", "p2", "")
		return len(v.Similar) > 0 && v.Similar[0].ID == task.ID && v.Similar[0].Reports == 1
	})
	for range 2 {
		if task, fail = f.fb.LinkTask(user(ana), "2", "p2", task.ID); fail != nil || task.Reports != 2 {
			t.Fatalf("linking: %+v %+v", task, fail)
		}
	}
	if v, _ = f.fb.Look(user(ana), "2", "p2", ""); len(v.Links) != 1 || !v.Links[0].Mine || len(v.Similar) != 0 {
		t.Fatalf("p2 linked: %+v", v)
	}

	// Unlinked, the post it came from shows nothing and may become another
	if fail := f.fb.Unlink(user(ana), "2", "p1", task.ID); fail != nil {
		t.Fatal(fail.Message)
	}
	if r := f.get(ana, tasks.EntityTask, task.ID); str(r, "reports") != "1" || str(r, "sourceLink") != "<nil>" || f.chip("p1") != "" || f.in2(nexus.EntityFeedback, "p1-1-fb2-p1") != nil {
		t.Fatalf("unlinked: %s, the chip %q", r, f.chip("p1"))
	}
	if again, fail := f.fb.MakeTask(user(ana), "2", "p1", feedback.Make{Title: "Something else"}); fail != nil || again.ID != "fb2-p1-2" || again.Title != "Something else" {
		t.Fatalf("made again: %+v %+v", again, fail)
	}

	// A space of one's own tenant takes the same path
	f.ok(ana, "space.create", "team", map[string]any{"name": "Team"})
	until(t, "team's general", func() bool { return f.get(ana, nexus.EntityMember, fmt.Sprint("team-general-", ana)) != nil })
	f.ok(ana, "message.post", "own1", map[string]any{"channel": "team-general", "text": "Add dark mode"})
	f.settle()
	own, fail := f.fb.MakeTask(user(ana), "", "own1", feedback.Make{Project: b.Project})
	if fail != nil || own.ID != "fb1-own1" || str(f.get(ana, tasks.EntityTask, own.ID), "sourceLink") != "workbench:nexusChannel/team-general?message=own1" {
		t.Fatalf("a post of tenant 1: %+v %+v", own, fail)
	}
}

// Who may: the space's moderators who are members of a tenant, for tasks
// Tasks lets them make; a reader sees the status and nothing else.
func TestFeedbackAccess(t *testing.T) {
	f := newFeedbackStack(t)
	f.board()
	f.post("p1", "It broke")
	look := func(as features.ServiceArgs, tenant, msg string) *features.ServiceResponse {
		_, fail := f.fb.Look(as, tenant, msg, "")
		return fail
	}
	refusedWith(t, "a writer", look(user(bo), "2", "p1"), "access_denied")
	refusedWith(t, "a guest moderator, in the global tenant", look(inGlobal(gina, true), "2", "p1"), "members_only")
	refusedWith(t, "a member not in the space", look(user(dan), "2", "p1"), "not_a_guest")
	refusedWith(t, "another tenant named", look(user(ana), "9", "p1"), "no_post")
	refusedWith(t, "no such post", look(user(ana), "2", "nope"), "no_post")
	refusedWith(t, "a post of the other tenant", look(user(ana), "", "p1"), "no_post")

	// Bo, made a moderator there, may press but not add to Ana's board
	f.there(inGlobal(ana, false), "space.setRole", "town", map[string]any{"user": fmt.Sprint(bo), "role": "moderator"})
	v, fail := f.fb.Look(user(bo), "2", "p1", "")
	if fail != nil || v.Board == nil || v.Board.MayAdd || v.Board.MayChange || len(v.Projects) != 0 {
		t.Fatalf("Bo's look: %+v %+v", v, fail)
	}
	_, fail = f.fb.MakeTask(user(bo), "2", "p1", feedback.Make{})
	refusedWith(t, "Bo on Ana's board", fail, "access_denied")
	task, fail := f.fb.MakeTask(user(ana), "2", "p1", feedback.Make{Title: "Secret plan"})
	if fail != nil {
		t.Fatal(fail.Message)
	}
	_, fail = f.fb.LinkTask(user(bo), "2", "first", task.ID)
	refusedWith(t, "Bo linking a task he cannot see", fail, "no_task")
	refusedWith(t, "Bo unlinking it", f.fb.Unlink(user(bo), "2", "p1", task.ID), "access_denied")
	_, fail = f.fb.SetBoard(user(bo), "2", "p1", "other")
	refusedWith(t, "Bo choosing another board", fail, "access_denied")

	// A guest who only writes reads the status, not the link, the board or
	// its tasks; the commands are the app's alone
	f.there(inGlobal(ana, false), "space.setRole", "town", map[string]any{"user": fmt.Sprint(bo), "role": "writer"})
	guest := inGlobal(bo, true)
	if m, _, _ := data.Get(guest, f.data, nexus.EntityMessage, "p1"); !strings.Contains(string(m["feedback"]), `"open"`) || strings.Contains(fmt.Sprintf("%s", m), "Secret") {
		t.Fatalf("the post as Bo reads it: %s", m)
	}
	sees := func(as features.ServiceArgs, entity string) int {
		raw, _ := json.Marshal(map[string]any{"entity": entity})
		v, _, fail := f.subs.Once(as, "records.find", raw)
		if fail != nil {
			return 0
		}
		b, _ := json.Marshal(v)
		var out struct{ Records []any }
		_ = json.Unmarshal(b, &out)
		return len(out.Records)
	}
	until(t, "the task kept for the triage", func() bool { return f.in2(nexus.EntityFeedbackItem, "town-1-"+task.ID) != nil })
	until(t, "Bo's moderating withdrawn", func() bool { return sees(guest, nexus.EntityFeedbackBoard) == 0 }) // by a job
	for _, e := range []string{nexus.EntityFeedback, nexus.EntityFeedbackBoard, nexus.EntityFeedbackItem} {
		if n := sees(guest, e); n != 0 {
			t.Fatalf("a writer reads %d %s", n, e)
		}
		if sees(inGlobal(ana, false), e) != 1 {
			t.Fatalf("the space's administrator does not read %s", e)
		}
	}
	raw, _ := json.Marshal(map[string]any{"itemTenant": "1", "itemEntity": "taskItem", "item": task.ID, "status": "done", "rev": 1 << 40})
	for _, c := range []string{"feedback.link", "feedback.setStatus", "feedback.unlink"} {
		if res := f.bus.Execute(bus.Request{ServiceArgs: inGlobal(ana, false), ID: "x-" + c, Type: "nexus." + c, Target: "p1", Args: raw}); res.Common.Code < 300 {
			t.Fatalf("%s was taken from a person", c)
		}
	}
	forged := f.bus.Execute(bus.Request{ServiceArgs: guest, ID: "forged", Type: "record.create", Target: "forged", Args: json.RawMessage(
		`{"entity":"nexusMessage","values":{"channel":"town-general","author":"` + fmt.Sprint(bo) + `","text":"hi","feedback":{"status":"done"}}}`)})
	if forged.Common.Code < 300 {
		t.Fatal("a person posted a message with a status of its own")
	}
}

// The post follows its tasks: each category, the least finished of several,
// reopened and gone; its author is told once.
func TestFeedbackStatus(t *testing.T) {
	f := newFeedbackStack(t)
	b := f.board()
	f.post("p1", "Export crashes")
	f.post("p2", "Export is broken")
	task, fail := f.fb.MakeTask(user(ana), "2", "p1", feedback.Make{})
	if fail != nil {
		t.Fatal(fail.Message)
	}
	other, fail := f.fb.MakeTask(user(ana), "2", "p2", feedback.Make{Title: "Its docs"})
	if fail != nil {
		t.Fatal(fail.Message)
	}
	if _, fail = f.fb.LinkTask(user(ana), "2", "p2", task.ID); fail != nil {
		t.Fatal(fail.Message)
	}
	told := func() int {
		v, _, fail := f.subs.Once(inGlobal(bo, true), notifications.MineQuery, []byte("{}"))
		if fail != nil {
			t.Fatal(fail.Message)
		}
		out, _ := json.Marshal(v)
		return strings.Count(string(out), `"Done: `)
	}
	move := func(item, category string) {
		t.Helper()
		f.tasks(ana, "tasks.task.move", item, map[string]any{"status": f.statusOf(b.Project, category)})
	}
	chips := func(p1, p2 string) {
		t.Helper()
		until(t, "the chips "+p1+" and "+p2, func() bool { return f.chip("p1") == p1 && f.chip("p2") == p2 })
	}
	chips("open", "open")
	move(task.ID, "doing")
	chips("doing", "open")
	move(task.ID, "done")
	chips("done", "open") // p2's other task is still open
	until(t, "Bo told of p1", func() bool { return told() == 1 })
	move(other.ID, "done")
	chips("done", "done")
	until(t, "Bo told of p2", func() bool { return told() == 2 })

	// Reopened and finished again, it tells nobody twice
	move(task.ID, "doing")
	chips("doing", "doing")
	move(task.ID, "done")
	chips("done", "done")
	f.tasks(ana, "tasks.task.update", task.ID, map[string]any{"title": "Export works in Safari", "kind": "bug"})
	until(t, "the new title", func() bool {
		l := f.in2(nexus.EntityFeedback, "p1-1-"+task.ID)
		return str(l, "title") == "Export works in Safari" && str(l, "kind") == "bug"
	})
	// An older reading arriving late changes nothing
	late, _ := json.Marshal(map[string]any{"itemTenant": "1", "itemEntity": "taskItem", "item": task.ID, "status": "open", "rev": 1})
	if res := f.bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: t.Context(), Principal: features.AppPrincipal(2, nexus.AppID)}, ID: "late", Type: "nexus.feedback.setStatus", Target: "p1", Args: late}); res.Common.Code >= 300 || f.chip("p1") != "done" {
		t.Fatalf("a late reading: %+v, the chip %s", res, f.chip("p1"))
	}
	f.tasks(ana, "record.delete", task.ID, map[string]any{"entity": tasks.EntityTask})
	chips("closed", "done")
	if l := f.in2(nexus.EntityFeedback, "p1-1-"+task.ID); str(l, "title") != "Export works in Safari" {
		t.Fatalf("a deleted task's link: %s", l)
	}
	time.Sleep(500 * time.Millisecond)
	if n := told(); n != 2 {
		t.Fatalf("Bo was told %d times", n)
	}
	// Its link can still be taken off
	if fail := f.fb.Unlink(user(ana), "2", "p1", task.ID); fail != nil || f.chip("p1") != "" {
		t.Fatalf("unlinking a deleted task: %+v", fail)
	}
}

// Stopped between its commits, or pressed by two at once, a post is one
// task.
func TestFeedbackRetry(t *testing.T) {
	f := newFeedbackStack(t)
	b := f.board()
	f.post("p1", "It broke")
	// Stopped after the task was made
	f.tasks(ana, "tasks.task.create", "fb2-p1", map[string]any{"title": "It broke", "project": b.Project,
		"source": map[string]any{"link": "workbench:nexusChannel/town-general?message=p1&tenant=2", "title": "It broke", "kind": "nexus"}})
	task, fail := f.fb.MakeTask(user(ana), "2", "p1", feedback.Make{Title: "Again"})
	if fail != nil || task.ID != "fb2-p1" || task.Title != "It broke" || f.chip("p1") != "open" || task.Reports != 1 {
		t.Fatalf("taken up: %+v %+v", task, fail)
	}
	if n := len(f.find(ana, tasks.EntityTask, map[string]any{"project": b.Project})); n != 1 {
		t.Fatalf("%d tasks", n)
	}
	// Pressed twice at the same moment
	f.post("p2", "It broke again")
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, fail := f.fb.MakeTask(user(ana), "2", "p2", feedback.Make{}); fail != nil && fail.ErrorCode != "already_linked" {
				t.Errorf("at once: %+v", fail)
			}
		})
	}
	wg.Wait()
	if n := len(f.find(ana, tasks.EntityTask, map[string]any{"project": b.Project})); n != 2 || str(f.get(ana, tasks.EntityTask, "fb2-p2"), "reports") != "1" {
		t.Fatalf("%d tasks, the second %s", n, f.get(ana, tasks.EntityTask, "fb2-p2"))
	}
}

// A space's board: made once, its tasks kept for the space's moderators,
// those added by hand too, and gone once they leave it.
func TestFeedbackBoard(t *testing.T) {
	f := newFeedbackStack(t)
	f.post("p1", "It broke")
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if b, fail := f.fb.SetBoard(user(ana), "2", "p1", ""); fail != nil || b.Project != "fb-2-town" {
				t.Errorf("at once: %+v %+v", b, fail)
			}
		})
	}
	wg.Wait()
	if n := len(f.find(ana, tasks.EntityProject, map[string]any{"purpose": "feedback"})); n != 1 {
		t.Fatalf("%d boards", n)
	}
	item := func(id string) data.Record { return f.in2(nexus.EntityFeedbackItem, "town-1-"+id) }
	f.tasks(ana, "tasks.task.create", "byhand", map[string]any{"title": "Added by hand", "project": "fb-2-town", "kind": "idea"})
	until(t, "the task added by hand", func() bool {
		return str(item("byhand"), "title") == "Added by hand" && str(item("byhand"), "kind") == "idea"
	})
	f.tasks(ana, "tasks.task.move", "byhand", map[string]any{"status": f.statusOf("fb-2-town", "doing")})
	until(t, "its status", func() bool { return str(item("byhand"), "status") == "doing" })
	f.tasks(ana, "record.delete", "byhand", map[string]any{"entity": tasks.EntityTask})
	until(t, "it gone", func() bool { return item("byhand") == nil })

	// Another project of hers becomes the board, with the tasks it has
	f.tasks(ana, "tasks.task.create", "old", map[string]any{"title": "On the old board", "project": "fb-2-town"})
	until(t, "the old board's", func() bool { return item("old") != nil })
	f.tasks(ana, "tasks.project.create", "web", map[string]any{"name": "Website"})
	until(t, "the project's statuses", func() bool { return len(f.find(ana, tasks.EntityStatus, map[string]any{"project": "web"})) > 0 })
	f.tasks(ana, "tasks.task.create", "w1", map[string]any{"title": "Earlier", "project": "web"})
	if b, fail := f.fb.SetBoard(user(ana), "2", "p1", "web"); fail != nil || b.Name != "Website" {
		t.Fatalf("another board: %+v %+v", b, fail)
	}
	if str(f.get(ana, tasks.EntityProject, "web"), "purpose") != "feedback" {
		t.Fatal("the chosen project is not a feedback board")
	}
	until(t, "the new board's tasks alone", func() bool { return item("w1") != nil && item("old") == nil })
}
