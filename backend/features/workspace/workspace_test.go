package workspace_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/live/presence"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	livetools "github.com/SgtFlame/foundation/backend/features/live/tools"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/SgtFlame/foundation/backend/features/workspace"
	"github.com/nats-io/nats.go/jetstream"
)

// process is one runner over the shared JetStream.
type process struct {
	reg  *extensions.Registry
	p    *project.Projections
	bus  *bus.Bus
	subs *subscribe.Subscriptions
}

func newProcess(t *testing.T, js jetstream.JetStream) *process {
	reg := extensions.NewRegistry()
	pr := &process{reg: reg}
	workspace.ContributeAccess(reg)
	workspace.Contribute(reg, func() workspace.Deps { return workspace.Deps{Store: pr.p, Bus: pr.bus, Tenants: tenantsOf} })
	livetools.Contribute(reg, func() livetools.Deps { return livetools.Deps{Bus: pr.bus, Subscriptions: pr.subs} })
	pr.p = project.New(js, reg)
	t.Cleanup(pr.p.Close)
	pr.bus = bus.New(pr.p)
	pr.subs = subscribe.New(pr.p, reg)
	return pr
}

func setup(t *testing.T, processes int) []*process {
	srv := natsd.StartTest(t)
	var out []*process
	for range processes {
		out = append(out, newProcess(t, srv.JS()))
	}
	return out
}

func as(user uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: 1}}
}

var ana, bo = as(7), as(8)

// list is the workspace.list snapshot args' principal reads on pr.
func list(t *testing.T, pr *process, args features.ServiceArgs) []workspace.Workspace {
	t.Helper()
	data, _, fail := pr.subs.Once(args, "workspace.list", nil)
	if fail != nil {
		t.Fatalf("workspace.list: %s", fail.Message)
	}
	raw, _ := json.Marshal(data)
	var v struct{ Workspaces []workspace.Workspace }
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v.Workspaces
}

func names(ws []workspace.Workspace) string {
	var out []string
	for _, w := range ws {
		out = append(out, w.Name)
	}
	return strings.Join(out, ",")
}

func cmd(pr *process, args features.ServiceArgs, typ, target string, a any) bus.Result {
	raw, _ := json.Marshal(a)
	return pr.bus.Execute(bus.Request{ServiceArgs: args, ID: "c" + strings.ReplaceAll(time.Now().Format("150405.000000000"), ".", ""), Type: typ, Target: target, Args: raw})
}

func ok(t *testing.T, res bus.Result) bus.Result {
	t.Helper()
	if res.Common.Code >= 300 {
		t.Fatalf("refused (%d %s): %s %+v", res.Common.Code, res.Common.ErrorCode, res.Common.Message, res.Problems)
	}
	return res
}

func refused(t *testing.T, res bus.Result, code string) {
	t.Helper()
	if res.Common.Code < 300 || res.Common.ErrorCode != code {
		t.Fatalf("want %s, got %d %s: %s", code, res.Common.Code, res.Common.ErrorCode, res.Common.Message)
	}
}

func settle(t *testing.T, pr *process) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := pr.p.Settle(ctx, 1, workspace.Projector); err != nil {
		t.Fatal(err)
	}
}

// Two processes reading a person's workspaces at once for the first time
// make one Default between them.
func TestDefaultIsMadeOnceUnderConcurrentReads(t *testing.T) {
	procs := setup(t, 2)
	var wg sync.WaitGroup
	got := make([][]workspace.Workspace, 4)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i] = list(t, procs[i%2], ana)
		}()
	}
	wg.Wait()
	for i, ws := range got {
		if len(ws) != 1 || ws[0].ID != workspace.DefaultID || ws[0].Name != "Default" || !ws[0].IsDefault {
			t.Fatalf("read %d: %+v", i, ws)
		}
	}
	settle(t, procs[0])
	all, err := workspace.All(context.Background(), procs[0].p, 1, 7)
	if err != nil || len(all) != 1 || all[0].Version != 1 {
		t.Fatalf("stored %+v %v", all, err)
	}
}

// A create sent twice with one id makes one workspace; names are unique
// per person, trimmed and short; positions follow in order.
func TestCreateRenameAndNames(t *testing.T) {
	pr := setup(t, 1)[0]
	list(t, pr, ana)
	ok(t, cmd(pr, ana, "workspace.create", "w1", map[string]any{"name": "  Support  "}))
	ok(t, cmd(pr, ana, "workspace.create", "w1", map[string]any{"name": "Support"}))
	refused(t, cmd(pr, ana, "workspace.create", "w2", map[string]any{"name": "support!"}), "workspace_name_taken")
	refused(t, cmd(pr, ana, "workspace.create", "w2", map[string]any{"name": strings.Repeat("x", 61)}), "command_rejected")
	refused(t, cmd(pr, ana, "workspace.create", "w2", map[string]any{"name": " -- "}), "command_rejected")
	ok(t, cmd(pr, ana, "workspace.create", "w3", map[string]any{"name": "Sales"}))
	settle(t, pr)
	ws := list(t, pr, ana)
	if names(ws) != "Default,Support,Sales" || ws[1].Position != 1 || ws[2].Position != 2 {
		t.Fatalf("workspaces %+v", ws)
	}
	ok(t, cmd(pr, ana, "workspace.rename", "w3", map[string]any{"name": "Leads"}))
	refused(t, cmd(pr, ana, "workspace.rename", "w3", map[string]any{"name": "default"}), "workspace_name_taken")
	refused(t, cmd(pr, ana, "workspace.rename", "nope", map[string]any{"name": "X"}), "workspace_not_found")
	// a create from the chat's tool, with no target, gets a new id
	res := ok(t, cmd(pr, ana, "workspace.create", "", map[string]any{"name": "Billing"}))
	if !strings.HasPrefix(res.Target, "w") {
		t.Fatalf("target %q", res.Target)
	}
	settle(t, pr)
	if got := names(list(t, pr, ana)); got != "Default,Support,Leads,Billing" {
		t.Fatalf("after rename: %s", got)
	}
}

// Duplicate copies the layout and context; update refuses a stale version;
// Default cannot be deleted, others can.
func TestDuplicateUpdateAndDelete(t *testing.T) {
	pr := setup(t, 1)[0]
	list(t, pr, ana)
	ok(t, cmd(pr, ana, "workspace.create", "w1", map[string]any{"name": "Support"}))
	settle(t, pr)
	w1 := list(t, pr, ana)[1]
	ok(t, cmd(pr, ana, "workspace.update", "w1", map[string]any{"version": w1.Version, "layout": map[string]any{"tabs": []string{"chat:main"}}, "context": map[string]any{"volume": map[string]bool{"41": false}}}))
	refused(t, cmd(pr, ana, "workspace.update", "w1", map[string]any{"version": w1.Version, "layout": map[string]any{}}), "stale_workspace")
	refused(t, cmd(pr, ana, "workspace.update", "w1", map[string]any{"version": w1.Version + 1, "layout": map[string]any{"big": strings.Repeat("x", workspace.MaxPart)}}), "workspace_too_large")
	ok(t, cmd(pr, ana, "workspace.create", "w2", map[string]any{"name": "Support copy", "from": "w1"}))
	refused(t, cmd(pr, ana, "workspace.create", "w3", map[string]any{"name": "Other", "from": "nope"}), "workspace_not_found")
	settle(t, pr)
	ws := list(t, pr, ana)
	if len(ws) != 3 || string(ws[2].Layout) != `{"tabs":["chat:main"]}` || string(ws[2].Context) != `{"volume":{"41":false}}` {
		t.Fatalf("copy %+v", ws)
	}
	refused(t, cmd(pr, ana, "workspace.delete", workspace.DefaultID, map[string]any{}), "default_workspace")
	ok(t, cmd(pr, ana, "workspace.delete", "w1", map[string]any{}))
	ok(t, cmd(pr, ana, "workspace.delete", "w1", map[string]any{})) // deleted already
	settle(t, pr)
	if got := names(list(t, pr, ana)); got != "Default,Support copy" {
		t.Fatalf("after delete: %s", got)
	}
}

// Move renumbers the person's workspaces in one commit.
func TestMove(t *testing.T) {
	pr := setup(t, 1)[0]
	list(t, pr, ana)
	for _, n := range []string{"A", "B", "C"} {
		ok(t, cmd(pr, ana, "workspace.create", "w"+n, map[string]any{"name": n}))
	}
	ok(t, cmd(pr, ana, "workspace.move", "wC", map[string]any{"position": 0}))
	settle(t, pr)
	ws := list(t, pr, ana)
	if names(ws) != "C,Default,A,B" {
		t.Fatalf("moved: %s", names(ws))
	}
	for i, w := range ws {
		if w.Position != i {
			t.Fatalf("positions %+v", ws)
		}
	}
	ok(t, cmd(pr, ana, "workspace.move", "wC", map[string]any{"position": 99}))
	settle(t, pr)
	if got := names(list(t, pr, ana)); got != "Default,A,B,C" {
		t.Fatalf("moved to the end: %s", got)
	}
}

// One person's workspaces are theirs alone: Bo cannot list, rename or
// delete Ana's, whatever id he names, and an agent or service has none.
func TestWorkspacesArePrivate(t *testing.T) {
	pr := setup(t, 1)[0]
	list(t, pr, ana)
	ok(t, cmd(pr, ana, "workspace.create", "w1", map[string]any{"name": "Support"}))
	settle(t, pr)
	if got := names(list(t, pr, bo)); got != "Default" {
		t.Fatalf("Bo sees %s", got)
	}
	refused(t, cmd(pr, bo, "workspace.rename", "w1", map[string]any{"name": "Mine"}), "workspace_not_found")
	ok(t, cmd(pr, bo, "workspace.delete", "w1", map[string]any{})) // nothing of his to delete
	// Bo making w1 makes his own
	ok(t, cmd(pr, bo, "workspace.create", "w1", map[string]any{"name": "Bo's"}))
	settle(t, pr)
	if got := names(list(t, pr, ana)); got != "Default,Support" {
		t.Fatalf("Ana's after Bo: %s", got)
	}
	agent := features.ServiceArgs{Ctx: context.Background(), Principal: features.AgentPrincipal(1, 77, 7)}
	if res := cmd(pr, agent, "workspace.create", "w9", map[string]any{"name": "X"}); res.Common.Code < 300 {
		t.Fatal("an agent made a workspace")
	}
	if _, _, fail := pr.subs.Once(agent, "workspace.list", nil); fail == nil {
		t.Fatal("an agent listed workspaces")
	}
}

// The live query follows changes made on another process.
func TestListFollowsAnotherProcess(t *testing.T) {
	procs := setup(t, 2)
	list(t, procs[0], ana)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sink := &changes{got: make(chan string, 8)}
	args := ana
	args.Ctx = ctx
	if fail := procs[0].subs.Open(subscribe.OpenArgs{ServiceArgs: args, Query: "workspace.list", Sink: sink}); fail != nil {
		t.Fatal(fail.Message)
	}
	<-sink.got // the snapshot
	ok(t, cmd(procs[1], ana, "workspace.create", "w1", map[string]any{"name": "Support"}))
	select {
	case v := <-sink.got:
		if !strings.Contains(v, `"Support"`) {
			t.Fatalf("change %s", v)
		}
	case <-ctx.Done():
		t.Fatal("no change")
	}
}

// The command tools and workspace.list are the model's.
func TestTools(t *testing.T) {
	pr := setup(t, 1)[0]
	list(t, pr, ana)
	run := func(name string, a any) tools.Result {
		t.Helper()
		for _, tool := range tools.Available(pr.reg, ana) {
			if tool.ID == name {
				raw, _ := json.Marshal(a)
				res, err := tool.Run(tools.Call{ServiceArgs: ana, Name: name, Args: raw})
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				return res
			}
		}
		t.Fatalf("no tool %s", name)
		return tools.Result{}
	}
	run("workspace.create", map[string]any{"args": map[string]any{"name": "Support"}})
	settle(t, pr)
	if res := run("workspace.list", map[string]any{}); res.Summary != "Workspaces: Default, Support" {
		t.Fatalf("list %+v", res)
	}
	for _, tool := range tools.Available(pr.reg, ana) {
		if tool.ID == "workspace.update" || tool.ID == "workspace.makeDefault" {
			t.Fatalf("%s is a tool", tool.ID)
		}
	}
}

type changes struct{ got chan string }

func (c *changes) Snapshot(data any, _ live.Position)   { c.send(data) }
func (c *changes) Change(d live.Delta, _ live.Position) { c.send(d) }
func (c *changes) Failed(features.ServiceResponse)      {}
func (c *changes) send(v any) {
	raw, _ := json.Marshal(v)
	c.got <- string(raw)
}

// Who has a workspace open is presence only its person may see or join
// (forge 16b).
func TestWindowsPresenceIsPrivate(t *testing.T) {
	setup(t, 1)
	object := workspace.TypeOf(ana.Principal.UserID) + ".default"
	if !presence.Allowed(ana.Principal, object) {
		t.Fatal("ana is refused their own workspace")
	}
	if presence.Allowed(bo.Principal, object) {
		t.Fatal("bo may follow ana's workspace")
	}
	agent := features.Principal{Kind: features.PrincipalAgent, TenantID: 1, AgentID: 9, OnBehalfOf: ana.Principal.UserID}
	if presence.Allowed(agent, object) {
		t.Fatal("an agent may follow ana's workspace")
	}
	if !presence.Allowed(bo.Principal, "app.tasks") || !presence.Allowed(bo.Principal, "rec_1.x") {
		t.Fatal("ordinary objects are refused")
	}
}

// forge 16c: a workspace's context, read for a chat round from the
// caller's own workspaces only, with Volumes checked and entries unchecked
// unless it says otherwise; a duplicate copies the checks.
func TestContextForRounds(t *testing.T) {
	pr := setup(t, 1)[0]
	read := workspace.KnowledgeReader(func() workspace.Deps { return workspace.Deps{Store: pr.p, Bus: pr.bus} })
	if _, found := read(ana, workspace.DefaultID); found {
		t.Fatal("a Default no one read yet was found")
	}
	list(t, pr, ana)
	ok(t, cmd(pr, ana, "workspace.create", "w1", map[string]any{"name": "Support"}))
	settle(t, pr)
	if k, found := read(ana, "w1"); !found || k.Name != "Support" || len(k.ExceptVolumeIDs) != 0 || len(k.CheckedEntries) != 0 {
		t.Fatalf("a new workspace's defaults: %+v %v", k, found)
	}
	w1 := list(t, pr, ana)[1]
	refused(t, cmd(pr, ana, "workspace.update", "w1", map[string]any{"version": w1.Version, "context": map[string]any{"volume": []string{"41"}}}), "bad_context")
	ok(t, cmd(pr, ana, "workspace.update", "w1", map[string]any{"version": w1.Version, "context": map[string]any{
		"volume":    map[string]bool{"41": false, "42": true, "x": false},
		"chronicle": map[string]bool{"7": true, "8": false},
		"channel":   map[string]bool{"c1": true}, // kinds are open
	}}))
	ok(t, cmd(pr, ana, "workspace.create", "w2", map[string]any{"name": "Support copy", "from": "w1"}))
	settle(t, pr)
	for _, id := range []string{"w1", "w2"} {
		k, found := read(ana, id)
		if !found || len(k.ExceptVolumeIDs) != 1 || k.ExceptVolumeIDs[0] != 41 || len(k.CheckedEntries) != 1 || k.CheckedEntries[0] != "7" {
			t.Errorf("%s: %+v %v", id, k, found)
		}
	}
	// Bo naming Ana's workspace reads nothing; so does an agent
	if _, found := read(bo, "w1"); found {
		t.Error("Bo read Ana's workspace")
	}
	agent := features.ServiceArgs{Ctx: context.Background(), Principal: features.AgentPrincipal(1, 7, 7)}
	if _, found := read(agent, "w1"); found {
		t.Error("an agent read a workspace")
	}
	c := workspace.ParseContext(json.RawMessage(`{"volume": {"41": false}, "chronicle": {"7": true}}`))
	if c.Checked("volume", "41") || !c.Checked("volume", "99") || !c.Checked("chronicle", "7") || c.Checked("chronicle", "8") || c.Checked("channel", "c1") {
		t.Errorf("checks %+v", c)
	}
}

// The switches of the memory a workspace's AI may use (forge 16e), on ones
// kept too since a switch covers what is under it; a deleted workspace's are
// Default's.
func TestSwitches(t *testing.T) {
	pr := setup(t, 1)[0]
	list(t, pr, ana)
	ok(t, cmd(pr, ana, "workspace.create", "w1", map[string]any{"name": "Spring"}))
	settle(t, pr)
	for _, w := range list(t, pr, ana) {
		id := "5"
		if w.ID == "w1" {
			id = "41"
		}
		ok(t, cmd(pr, ana, "workspace.update", w.ID, map[string]any{"version": w.Version, "context": map[string]any{
			workspace.KindChronicleActive: map[string]bool{id: false, "42": true, "project:novel": false, "x": false}}}))
	}
	settle(t, pr)
	of := func(user uint64, id string) chronicle.Switches {
		t.Helper()
		s, err := workspace.SwitchesOf(context.Background(), pr.p, ana.Principal.TenantID, features.WorkspaceRef{UserID: user, ID: id})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	has := func(s chronicle.Switches, id uint64) bool {
		on, said := s.Entries[id]
		novel, saidNovel := s.Projects["project:novel"]
		return said && !on && s.Entries[42] && saidNovel && !novel && len(s.Entries) == 2 && len(s.Projects) == 1 && !s.AllOn()
	}
	me := ana.Principal.UserID
	if s := of(me, "w1"); !has(s, 41) {
		t.Errorf("w1: %+v", s)
	}
	if s := of(bo.Principal.UserID, "w1"); !s.AllOn() {
		t.Errorf("Bo's own: %+v", s)
	}
	if s := of(0, ""); !s.AllOn() {
		t.Errorf("no workspace: %+v", s)
	}

	// Whoever shows what AI is given there is told of a change (forge 16e-3),
	// and not of the workspace being saved for something else
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	changed := make(chan struct{}, 8)
	if err := workspace.WatchSwitches(ctx, pr.p, ana.Principal.TenantID, features.WorkspaceRef{UserID: me, ID: "w1"}, func() { changed <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	ok(t, cmd(pr, ana, "workspace.rename", "w1", map[string]any{"name": "Autumn"}))
	settle(t, pr)
	select {
	case <-changed:
		t.Error("a new name was told as new switches")
	case <-time.After(300 * time.Millisecond):
	}
	ok(t, cmd(pr, ana, "workspace.delete", "w1", map[string]any{}))
	settle(t, pr)
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Error("nobody was told that the switches are Default's now")
	}
	if s := of(me, "w1"); !has(s, 5) {
		t.Errorf("once deleted: %+v", s)
	}
}

// Each workspace has its own favorites (forge 89b): changed one at a time
// whatever version the client saw, copied by Duplicate.
func TestFavorites(t *testing.T) {
	pr := setup(t, 1)[0]
	list(t, pr, ana)
	ok(t, cmd(pr, ana, "workspace.create", "w1", map[string]any{"name": "Support"}))
	fav := func(target, action, link string, more map[string]any) {
		t.Helper()
		args := map[string]any{"action": action, "link": link}
		for k, v := range more {
			args[k] = v
		}
		ok(t, cmd(pr, ana, "workspace.favorite", target, args))
	}
	fav("w1", "add", "command:open-chat", map[string]any{"title": "Chat"})
	fav("w1", "add", "workbench:mailFolder/in", map[string]any{"title": "Inbox", "icon": "inbox"})
	fav("w1", "add", "view:spaces/studio", map[string]any{"title": "Studio"})
	fav("w1", "add", "command:open-chat", map[string]any{"title": "Again"}) // there already
	fav("w1", "move", "view:spaces/studio", map[string]any{"position": 0})
	fav("w1", "move", "command:open-chat", map[string]any{"position": 99}) // the end
	fav("w1", "remove", "command:not-there", nil)
	refused(t, cmd(pr, ana, "workspace.favorite", "w1", map[string]any{"action": "add", "link": "https://example.com", "title": "x"}), "bad_favorite")
	refused(t, cmd(pr, ana, "workspace.favorite", "w1", map[string]any{"action": "add", "link": "command:x"}), "bad_favorite")
	refused(t, cmd(pr, bo, "workspace.favorite", "w1", map[string]any{"action": "add", "link": "command:x", "title": "x"}), "workspace_not_found")
	ok(t, cmd(pr, ana, "workspace.create", "w2", map[string]any{"name": "Support copy", "from": "w1"}))
	fav("w2", "remove", "workbench:mailFolder/in", nil)
	settle(t, pr)
	links := func(w workspace.Workspace) string {
		var out []string
		for _, f := range w.Favorites {
			out = append(out, f.Title)
		}
		return strings.Join(out, ",")
	}
	ws := list(t, pr, ana)
	if got := links(ws[0]) + "|" + links(ws[1]) + "|" + links(ws[2]); got != "|Studio,Inbox,Chat|Studio,Chat" {
		t.Fatalf("favorites %s", got)
	}
}

// Each workspace keeps how its menu is shown (forge 89a), a change at a
// time, and neither that nor its favorites makes a layout's save stale.
func TestMenu(t *testing.T) {
	pr := setup(t, 1)[0]
	list(t, pr, ana)
	ok(t, cmd(pr, ana, "workspace.create", "w1", map[string]any{"name": "Support"}))
	settle(t, pr)
	before := list(t, pr, ana)[1]
	if before.Menu != nil {
		t.Fatalf("a new workspace's menu %+v", before.Menu)
	}
	ok(t, cmd(pr, ana, "workspace.menu", "w1", map[string]any{"open": map[string]bool{"Forge": true, "Apps": false}}))
	ok(t, cmd(pr, ana, "workspace.menu", "w1", map[string]any{"collapsed": true}))
	ok(t, cmd(pr, ana, "workspace.menu", "w1", map[string]any{"open": map[string]bool{"Apps": true}}))
	ok(t, cmd(pr, ana, "workspace.favorite", "w1", map[string]any{"action": "add", "link": "command:open-chat", "title": "Chat"}))
	ok(t, cmd(pr, ana, "workspace.update", "w1", map[string]any{"version": before.Version, "layout": map[string]any{"tabs": []string{}}}))
	refused(t, cmd(pr, ana, "workspace.menu", "nope", map[string]any{"collapsed": true}), "workspace_not_found")
	ok(t, cmd(pr, ana, "workspace.create", "w2", map[string]any{"name": "Copy", "from": "w1"}))
	settle(t, pr)
	ws := list(t, pr, ana)
	for _, w := range ws[1:] {
		if w.Menu == nil || !w.Menu.Collapsed || !w.Menu.Open["Forge"] || !w.Menu.Open["Apps"] || len(w.Menu.Open) != 2 {
			t.Fatalf("%s's menu %+v", w.Name, w.Menu)
		}
	}
	if ws[0].Menu != nil {
		t.Fatalf("Default's menu %+v", ws[0].Menu)
	}
}

// Each workspace keeps its own theme (forge 82j), a field at a time, without
// making a layout's save stale, and an empty one is left to the person's default.
func TestTheme(t *testing.T) {
	pr := setup(t, 1)[0]
	list(t, pr, ana)
	ok(t, cmd(pr, ana, "workspace.create", "w1", map[string]any{"name": "Support"}))
	settle(t, pr)
	before := list(t, pr, ana)[1]
	ok(t, cmd(pr, ana, "workspace.theme", "w1", map[string]any{"app": "custom:42", "flow": "dark"}))
	ok(t, cmd(pr, ana, "workspace.theme", "w1", map[string]any{"layout": "match", "flow": ""}))
	ok(t, cmd(pr, ana, "workspace.update", "w1", map[string]any{"version": before.Version, "layout": map[string]any{"tabs": []string{}}}))
	refused(t, cmd(pr, ana, "workspace.theme", "w1", map[string]any{"app": "url(x)"}), "bad_theme")
	refused(t, cmd(pr, ana, "workspace.theme", "nope", map[string]any{"app": "dark"}), "workspace_not_found")
	ok(t, cmd(pr, ana, "workspace.create", "w2", map[string]any{"name": "Copy", "from": "w1"}))
	settle(t, pr)
	ws := list(t, pr, ana)
	for _, w := range ws[1:] {
		if w.Theme == nil || *w.Theme != (workspace.Theme{App: "custom:42", Layout: "match"}) {
			t.Fatalf("%s's theme %+v", w.Name, w.Theme)
		}
	}
	if ws[0].Theme != nil {
		t.Fatalf("Default's theme %+v", ws[0].Theme)
	}
	ok(t, cmd(pr, ana, "workspace.theme", "w1", map[string]any{"app": "", "layout": "", "flow": ""}))
	settle(t, pr)
	if w := list(t, pr, ana)[1]; w.Theme != nil {
		t.Fatalf("a theme given back %+v", w.Theme)
	}
}

// Each workspace remembers the apps last used in it (forge 89h), newest
// first and each once, without making a layout's save stale.
func TestRecentApps(t *testing.T) {
	pr := setup(t, 1)[0]
	list(t, pr, ana)
	ok(t, cmd(pr, ana, "workspace.create", "w1", map[string]any{"name": "Support"}))
	settle(t, pr)
	before := list(t, pr, ana)[1]
	for _, link := range []string{"command:open-app-tasks", "view:spaces", "command:open-app-mail", "command:open-app-tasks", "command:open-app-tasks"} {
		ok(t, cmd(pr, ana, "workspace.used", "w1", map[string]any{"link": link}))
	}
	refused(t, cmd(pr, ana, "workspace.used", "w1", map[string]any{"link": "workbench:page/1"}), "bad_link")
	refused(t, cmd(pr, ana, "workspace.used", "w1", map[string]any{"link": "view:"}), "bad_link")
	refused(t, cmd(pr, ana, "workspace.used", "nope", map[string]any{"link": "view:spaces"}), "workspace_not_found")
	ok(t, cmd(pr, ana, "workspace.update", "w1", map[string]any{"version": before.Version, "layout": map[string]any{"tabs": []string{}}}))
	ok(t, cmd(pr, ana, "workspace.create", "w2", map[string]any{"name": "Copy", "from": "w1"}))
	settle(t, pr)
	ws := list(t, pr, ana)
	want := []string{"command:open-app-tasks", "command:open-app-mail", "view:spaces"}
	for _, w := range ws[1:] {
		if !slices.Equal(w.Recent, want) {
			t.Fatalf("%s's last used apps %v, want %v", w.Name, w.Recent, want)
		}
	}
	if len(ws[0].Recent) != 0 {
		t.Fatalf("Default's last used apps %v", ws[0].Recent)
	}
	for i := range workspace.MaxRecent + 1 {
		ok(t, cmd(pr, ana, "workspace.used", "w1", map[string]any{"link": fmt.Sprintf("command:open-app-a%d", i)}))
	}
	settle(t, pr)
	if got := list(t, pr, ana)[1].Recent; len(got) != workspace.MaxRecent || got[0] != fmt.Sprintf("command:open-app-a%d", workspace.MaxRecent) {
		t.Fatalf("%d remembered, the first %v", len(got), got[0])
	}
}

// Ana belongs to tenants 1 and 2, Bo to 1 alone, Cy to none.
func tenantsOf(_ context.Context, user uint64) ([]identity.Tenant, error) {
	acme, brightside := identity.Tenant{Name: "Acme"}, identity.Tenant{Name: "Brightside"}
	acme.ID, brightside.ID = 2, 1
	switch user {
	case 7:
		return []identity.Tenant{acme, brightside}, nil
	case 8:
		return []identity.Tenant{brightside}, nil
	}
	return nil, nil
}

// everywhere is workspace.everywhere as "tenant: names | ...".
func everywhere(data any) string {
	raw, _ := json.Marshal(data)
	var v workspace.Everywhere
	_ = json.Unmarshal(raw, &v)
	var out []string
	for _, t := range v.Tenants {
		var ns []string
		for _, w := range t.Workspaces {
			ns = append(ns, w.Name)
		}
		out = append(out, t.Name+": "+strings.Join(ns, ","))
	}
	return strings.Join(out, " | ")
}

// A person sees their own workspaces in each of their tenants, and reading
// them makes nothing in a tenant they have not opened (forge 89j).
func TestEverywhere(t *testing.T) {
	pr := setup(t, 1)[0]
	there := ana
	there.Principal.TenantID = 2
	list(t, pr, ana)
	ok(t, cmd(pr, ana, "workspace.create", "w1", map[string]any{"name": "Support"}))
	list(t, pr, bo)
	ok(t, cmd(pr, bo, "workspace.create", "w2", map[string]any{"name": "Bo's"}))
	settle(t, pr)

	once := func(args features.ServiceArgs) string {
		t.Helper()
		data, _, fail := pr.subs.Once(args, workspace.EverywhereQuery, nil)
		if fail != nil {
			t.Fatal(fail.Message)
		}
		if raw, _ := json.Marshal(data); strings.Contains(string(raw), "layout") {
			t.Fatalf("a menu needs no layout: %s", raw)
		}
		return everywhere(data)
	}
	if got := once(ana); got != "Acme: Default | Brightside: Default,Support" {
		t.Fatalf("ana: %s", got)
	}
	if got := once(bo); got != "Brightside: Default,Bo's" {
		t.Fatalf("bo: %s", got)
	}
	if got := once(as(9)); got != "" {
		t.Fatalf("someone in no tenant: %s", got)
	}
	if all, err := workspace.All(context.Background(), pr.p, 2, 7); err != nil || len(all) != 0 {
		t.Fatalf("reading made %v in Acme (%v)", names(all), err)
	}

	// it follows a tenant other than the one the person is in
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	args := ana
	args.Ctx = ctx
	s := &everySink{got: make(chan string, 20)}
	if fail := pr.subs.Open(subscribe.OpenArgs{ServiceArgs: args, Query: workspace.EverywhereQuery, Sink: s}); fail != nil {
		t.Fatal(fail.Message)
	}
	s.wait(t, "Acme: Default | Brightside: Default,Support")
	list(t, pr, there)
	ok(t, cmd(pr, there, "workspace.create", "w3", map[string]any{"name": "Billing"}))
	s.wait(t, "Acme: Default,Billing | Brightside: Default,Support")
	ok(t, cmd(pr, there, "workspace.delete", "w3", map[string]any{}))
	s.wait(t, "Acme: Default | Brightside: Default,Support")
}

type everySink struct{ got chan string }

func (s *everySink) Snapshot(data any, _ live.Position) { s.got <- everywhere(data) }
func (s *everySink) Change(d live.Delta, _ live.Position) {
	if d.Op != "reached" {
		s.got <- everywhere(d.Value)
	}
}
func (s *everySink) Failed(r features.ServiceResponse) { s.got <- "failed: " + r.Message }

func (s *everySink) wait(t *testing.T, want string) {
	t.Helper()
	last := ""
	for deadline := time.After(5 * time.Second); ; {
		select {
		case last = <-s.got:
			if last == want {
				return
			}
		case <-deadline:
			t.Fatalf("want %q, last %q", want, last)
		}
	}
}

// What was opened in the menu is of the release it was opened in, and what
// a person has seen of new apps is kept once, on Default (forge 89k).
func TestMenuAfterAnUpgradeAndSeenApps(t *testing.T) {
	pr := setup(t, 1)[0]
	list(t, pr, ana)
	menu := func(args map[string]any) *workspace.Menu {
		t.Helper()
		ok(t, cmd(pr, ana, "workspace.menu", "default", args))
		settle(t, pr)
		return list(t, pr, ana)[0].Menu
	}
	open := func(name string) map[string]bool { return map[string]bool{name: true} }
	menu(map[string]any{"collapsed": true, "open": open("Apps")}) // a page from before releases were kept
	if m := menu(map[string]any{"open": open("Advanced"), "release": "0.5.3"}); m.Release != "0.5.3" || !m.Collapsed || m.Open["Apps"] || !m.Open["Advanced"] {
		t.Fatalf("after the upgrade %+v", m)
	}
	if m := menu(map[string]any{"open": open("Forge"), "release": "0.5.3"}); len(m.Open) != 2 {
		t.Fatalf("in the same release %+v", m)
	}
	if m := menu(map[string]any{"open": open("Games")}); m.Release != "0.5.3" || len(m.Open) != 3 {
		t.Fatalf("from a page outside a release %+v", m)
	}

	seen := func(apps map[string]int) map[string]any { return map[string]any{"apps": apps} }
	version := list(t, pr, ana)[0].Version
	ok(t, cmd(pr, ana, "workspace.seen", "default", seen(map[string]int{"sales": 4})))
	ok(t, cmd(pr, ana, "workspace.seen", "default", seen(map[string]int{"sales": 3, "mail": 1})))
	ok(t, cmd(pr, ana, "workspace.create", "w1", map[string]any{"name": "Copy", "from": "default"}))
	refused(t, cmd(pr, ana, "workspace.seen", "w1", seen(map[string]int{"sales": 9})), "command_rejected")
	settle(t, pr)
	ws := list(t, pr, ana)
	if s := ws[0].Seen; len(s) != 2 || s["sales"] != 4 || s["mail"] != 1 || ws[0].Version != version {
		t.Fatalf("seen %+v at version %d", s, ws[0].Version)
	}
	if ws[1].Seen != nil {
		t.Fatalf("a copy's seen %+v", ws[1].Seen)
	}
}

// The files a person opened are kept on Default, the last first (forge 89n).
func TestFiles(t *testing.T) {
	pr := setup(t, 1)[0]
	list(t, pr, ana)
	ok(t, cmd(pr, ana, "workspace.create", "w1", map[string]any{"name": "Support"}))
	file := func(args map[string]any) { ok(t, cmd(pr, ana, "workspace.file", "default", args)) }
	is := func(want ...string) {
		t.Helper()
		settle(t, pr)
		if got := list(t, pr, ana)[0].Files; !slices.Equal(got, want) {
			t.Fatalf("files %v, want %v", got, want)
		}
	}
	for _, p := range []string{"a.md", "b.md", "c.md", "a.md", "a.md"} {
		file(map[string]any{"path": p})
	}
	is("a.md", "c.md", "b.md")
	file(map[string]any{"path": "b.md", "was": "c.md"})
	is("a.md", "b.md")
	file(map[string]any{"path": "x.md", "was": "never.md"})
	file(map[string]any{"path": "a.md", "was": "a.md"})
	is("a.md", "b.md")
	file(map[string]any{"path": "a.md", "gone": true})
	is("b.md")
	refused(t, cmd(pr, ana, "workspace.file", "w1", map[string]any{"path": "a.md"}), "command_rejected")
	refused(t, cmd(pr, ana, "workspace.file", "default", map[string]any{"path": ""}), "bad_path")
	for i := range workspace.MaxFiles + 1 {
		file(map[string]any{"path": fmt.Sprintf("n%d.md", i)})
	}
	settle(t, pr)
	if got := list(t, pr, ana)[0].Files; len(got) != workspace.MaxFiles || got[0] != fmt.Sprintf("n%d.md", workspace.MaxFiles) {
		t.Fatalf("%d kept, the first %v", len(got), got[0])
	}
	if got := list(t, pr, bo); len(got[0].Files) != 0 {
		t.Fatalf("Bo is told %v", got[0].Files)
	}
}
