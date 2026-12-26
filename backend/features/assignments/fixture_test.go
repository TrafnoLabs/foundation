package assignments_test

import (
	"context"
	"encoding/json"
	"fmt"
	calendarnodes "github.com/SgtFlame/foundation/backend/features/calendar/nodes"
	"github.com/SgtFlame/foundation/backend/features/nexus/badges"
	"github.com/SgtFlame/foundation/backend/features/nexus/conversations"
	"github.com/SgtFlame/foundation/backend/features/nexus/invites"
	"github.com/SgtFlame/foundation/backend/features/tasks"
	"github.com/SgtFlame/foundation/backend/features/tasks/tracker"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appservice"
	appimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appservice/impl"
	"github.com/SgtFlame/foundation/backend/features/assignments"
	"github.com/SgtFlame/foundation/backend/features/authz"
	authznodes "github.com/SgtFlame/foundation/backend/features/authz/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/config/services/configservice"
	configimpl "github.com/SgtFlame/foundation/backend/features/config/services/configservice/impl"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	connectorsnodes "github.com/SgtFlame/foundation/backend/features/connectors/nodes"
	conversationnodes "github.com/SgtFlame/foundation/backend/features/conversation/nodes"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	jobsnodes "github.com/SgtFlame/foundation/backend/features/jobs/nodes"
	kbnodes "github.com/SgtFlame/foundation/backend/features/kb/nodes"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	collabimpl "github.com/SgtFlame/foundation/backend/features/kb/services/collabservice/impl"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/messaging"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	recordsnodes "github.com/SgtFlame/foundation/backend/features/records/nodes"
	textnodes "github.com/SgtFlame/foundation/backend/features/text/nodes"
	"github.com/SgtFlame/foundation/backend/features/tools"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui"
	uicomponents "github.com/SgtFlame/foundation/backend/features/ui/components"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

const (
	owner uint64 = 1
	ana   uint64 = 2
	bo    uint64 = 3
	gus   uint64 = 4 // a guest
	cy    uint64 = 5 // a member who follows
)

type fixture struct {
	t       *testing.T
	cfgRev  int64 // the app settings' revision, for the next setting
	reg     *extensions.Registry
	p       *project.Projections
	srv     *natsd.Server
	bus     *bus.Bus
	eng     *engine.Engine
	subs    *subscribe.Subscriptions
	data    *data.Deps
	pol     *authz.Policy
	runner  *jobs.Runner
	svc     appservice.Service
	cfg     configservice.Service
	n       atomic.Int64
	botOnce sync.Once
	chat    *scriptedChat
}

type jobSettings struct{}

// settings answers no section.
type settings struct{}

func (settings) Resolved(_ features.ServiceArgs, section string) (json.RawMessage, error) {
	return nil, fmt.Errorf("no section %s", section)
}

func (jobSettings) Resolved(features.ServiceArgs, string) (json.RawMessage, error) {
	return json.Marshal(jobs.Settings{MaxConcurrent: 4, MaxAttempts: 30, BackoffSeconds: 1, MaxBackoffSeconds: 1, DoneHours: 24})
}

// setup is the stack the Assignments app runs on in a server process: the
// live core, records with access (app roles, row rules, record grants,
// agent principals), apps with their tools, the job runner and triggers;
// and the Assignments app seeded into tenant 1, twice.
func setup(t *testing.T) *fixture { return setupWith(t, false) }

// setupWith seeds the Tasks app first when withTasks (forge 49c-2: a
// person's step made a task).
func setupWith(t *testing.T, withTasks bool) *fixture {
	reg := extensions.NewRegistry()
	chat := &scriptedChat{release: make(chan struct{}), held: true} // 49a-1's tests keep turn 1 running
	reg.Declare(livenodes.TriggerEvents, tools.Tools, tools.Sources, connectors.Contracts, connectors.Types, collabservice.DocumentKinds)
	cognitionnodes.Contribute(reg)
	calendarnodes.Contribute(reg) // the Tasks app's recurrence (forge 49c-2)
	tracker.Contribute(reg)
	registerTestSend(reg) // a write tool a held turn plans (49b-2)
	toolsnodes.Contribute(reg, func() toolsnodes.Deps { return toolsnodes.Deps{Registry: reg, Chat: chat, Calls: noCalls{}} })
	// Nexus, for homes in threads (forge 49b-1): Run mode and the chat
	// nodes its bot graphs use, and the chat contract its bridges name
	conversationnodes.Contribute(reg)
	conversationnodes.ContributeRunMode(reg, func() toolsnodes.Deps { return toolsnodes.Deps{Registry: reg, Chat: chat, Calls: noCalls{}} })
	messaging.Contribute(reg)
	invites.Contribute(reg, func() invites.Deps { return invites.Deps{} })                   // the Nexus app's invite nodes (68c)
	invites.ContributeAccess(reg, func() invites.AccessDeps { return invites.AccessDeps{} }) // its access facts and guest email nodes (68f-1)
	connectors.Contribute(reg, func() connectors.Deps { return connectors.Deps{} })
	connectorsnodes.Contribute(reg, func() connectors.Deps { return connectors.Deps{} })
	connections.Contribute(reg, func() connections.Deps { return connections.Deps{} })
	connections.ContributeTrigger(reg, func() connections.Deps { return connections.Deps{} })
	uinodes.Contribute(reg)
	if err := uicomponents.Contribute(reg); err != nil {
		t.Fatal(err)
	}
	var (
		nodeDeps   livenodes.Deps
		draftDeps  drafts.Deps
		entityDeps entities.Deps
		dataDeps   data.Deps
		prefabDeps prefabs.Deps
		appDeps    manifests.Deps
		installDep installs.Deps
		jobDeps    jobs.Deps
		jobNodes   jobsnodes.Deps
	)
	badges.Contribute(reg, func() data.Deps { return dataDeps })                                              // its space permissions and badges (68j-2, 68x)
	conversations.Contribute(reg, func() conversations.Deps { return conversations.Deps{Records: dataDeps} }) // its private conversations (26m-3)
	livenodes.Contribute(reg, func() livenodes.Deps { return nodeDeps })
	drafts.Contribute(reg, func() drafts.Deps { return draftDeps })
	entities.Contribute(reg, func() entities.Deps { return entityDeps })
	data.Contribute(reg, func() data.Deps { return dataDeps })
	recordsnodes.Contribute(reg, func() data.Deps { return dataDeps })
	notifications.Contribute(reg, func() notifications.Deps { return dataDeps })
	prefabs.Contribute(reg, func() prefabs.Deps { return prefabDeps })
	manifests.Contribute(reg, func() manifests.Deps { return appDeps })
	installs.Contribute(reg, func() installs.Deps { return installDep })
	installs.ContributeTools(reg, func() installs.Deps { return installDep })
	jobs.Contribute(reg, func() jobs.Deps { return jobDeps })
	jobsnodes.Contribute(reg, func() jobsnodes.Deps { return jobNodes })
	authznodes.Contribute(reg)
	authz.ContributeAgents(reg)
	// Boards (forge 49e-1): Text diff and Anchor resolve for a version's
	// changes, and Edit text together over a real collaboration service,
	// which edits a board's draft through its room or saves it
	textnodes.Contribute(reg)
	data.ContributeCollab(reg, func() data.Deps { return dataDeps })
	collab := collabimpl.New(collabimpl.WithGracePeriod(time.Second), collabimpl.WithDocumentKinds(func(kind string) (collabservice.DocumentKind, bool) {
		for _, k := range collabservice.DocumentKinds.All(reg) {
			if k.ID == kind {
				return k, true
			}
		}
		return collabservice.DocumentKind{}, false
	}))
	kbnodes.Contribute(reg, func() collabservice.Service { return collab })
	kbnodes.ContributeVolumes(reg, t.TempDir) // the Nexus app's Readable Volumes (68s-2)

	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, slices.Concat(cognition.Models(), records.Models(), ui.Models(), apps.Models(), tools.Models(), config.Models())...); err != nil {
		t.Fatal(err)
	}
	srv := natsd.StartTest(t)
	p := project.New(srv.JS(), reg)
	t.Cleanup(p.Close)
	eng := engine.New(traces.In(gdb), reg, settings{})
	eng.SetSource(drafts.Source{Store: p})
	f := &fixture{t: t, reg: reg, p: p, srv: srv, bus: bus.New(p), eng: eng, data: &dataDeps, chat: chat}
	f.subs = subscribe.New(p, reg)
	nodeDeps = livenodes.Deps{Engine: eng, Bus: f.bus, Subscriptions: f.subs, Store: p}
	draftDeps = drafts.Deps{Engine: eng, Projections: p}
	tenantDB, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "tenant.db")))
	if err != nil {
		t.Fatal(err)
	}
	tables, err := data.NewTables(tenantDB, p)
	if err != nil {
		t.Fatal(err)
	}
	dataDeps = data.Deps{Projections: p, Bus: f.bus, Tables: tables, Members: func(tenant uint64) []data.Member {
		if tenant != features.LocalTenantID {
			return nil
		}
		return []data.Member{
			{ID: owner, User: data.User{Username: "owner", DisplayName: "Olu Owner"}},
			{ID: ana, User: data.User{Username: "ana.lima", DisplayName: "Ana Lima"}},
			{ID: bo, User: data.User{Username: "bo", DisplayName: "Bo Chen"}},
			{ID: gus, User: data.User{Username: "gus", DisplayName: "Gus Anand"}, Guest: true},
			{ID: cy, User: data.User{Username: "cy", DisplayName: "Cy Park"}},
		}
	}}
	entityDeps = entities.Deps{Projections: p, DB: gdb, OnPublish: func(args features.ServiceArgs) error { return data.Follow(args, dataDeps) }}
	prefabDeps = prefabs.Deps{Projections: p, DB: gdb}
	appDeps = manifests.Deps{Projections: p, DB: gdb}
	installDep = installs.Deps{Projections: p, DB: gdb, Nodes: nodeDeps}
	f.bus.Resolve = installs.CommandFor(func() installs.Deps { return installDep }, livenodes.CommandFor(func() livenodes.Deps { return nodeDeps }))
	f.subs.Resolve = installs.QueryFor(func() installs.Deps { return installDep }, livenodes.QueryFor(func() livenodes.Deps { return nodeDeps }))
	jobDeps = jobs.Deps{Projections: p, Bus: f.bus, Engine: eng, Config: jobSettings{}}
	// Access, before the app installs, so its roles are made
	appDB, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(appDB, authz.Models()...); err != nil {
		t.Fatal(err)
	}
	authz.Contribute(reg)
	records.ContributeAccess(reg)
	apps.ContributeAccess(reg)
	cognition.ContributeAccess(reg)
	ui.ContributeAccess(reg)
	ui.ContributePrefabAccess(reg)
	jobs.ContributeAccess(reg)
	config.ContributeAccess(reg)
	notifications.ContributeAccess(reg)
	connections.ContributeAccess(reg) // a standing assignment's connector wakes (49f-1)
	pol := authz.NewPolicy(appDB, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	if _, err := pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: owner, RoleID: authz.RoleOwner, Resource: "tenant:1", By: owner}); err != nil {
		t.Fatal(err)
	}
	for _, who := range []uint64{ana, bo, cy} {
		if _, err := pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: who, RoleID: authz.RoleEditor, Resource: "tenant:1", By: owner}); err != nil {
			t.Fatal(err)
		}
	}
	f.pol = pol
	installDep.Roles = pol
	f.cfg = configimpl.New(configimpl.WithDB(gdb), configimpl.WithRegistry(reg), configimpl.WithChanges(config.NewChanges()))
	installDep.Config = f.cfg
	records.SetPlacement(installs.Placement(func() installs.Deps { return installDep }))
	t.Cleanup(func() { records.SetPlacement(nil) })
	authz.SetAgents(data.Agents{Deps: func() data.Deps { return dataDeps }})
	t.Cleanup(func() { authz.SetAgents(nil) })

	f.runner = jobs.New(jobDeps, jobs.Options{Name: "runner", AckWait: 5 * time.Second, Discover: 200 * time.Millisecond})
	t.Cleanup(f.runner.Close)
	jobNodes = jobsnodes.Deps{Runner: f.runner, Store: p}
	if err := f.runner.Serve(features.LocalTenantID); err != nil {
		t.Fatal(err)
	}

	svc := appimpl.New(appimpl.WithDeps(func() appimpl.Deps {
		return appimpl.Deps{Projections: p, DB: gdb, Bus: f.bus, Subscriptions: f.subs, Registry: reg}
	}))
	f.svc = svc
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if withTasks {
		if err := tasks.SeedApp(features.ServiceArgs{Ctx: ctx}, features.LocalTenantID, p, svc, f.bus); err != nil {
			t.Fatalf("seed tasks: %v", err)
		}
	}
	for i := range 2 {
		if err := assignments.SeedApp(features.ServiceArgs{Ctx: ctx}, features.LocalTenantID, p, svc, f.bus); err != nil {
			t.Fatalf("seed %d: %v", i+1, err)
		}
	}
	// runs first: a held turn lets go before the runner closes
	t.Cleanup(func() { close(chat.release) })
	return f
}

func user(id uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: features.LocalTenantID}}
}

func (f *fixture) doAs(as features.ServiceArgs, typ, target string, a any) bus.Result {
	raw, _ := json.Marshal(a)
	return f.bus.Execute(bus.Request{ServiceArgs: as, ID: fmt.Sprintf("c%d-%d", time.Now().UnixNano(), f.n.Add(1)), Type: typ, Target: target, Args: raw})
}

// okOn sends a command as a person and waits until its target is projected.
func (f *fixture) okOn(as uint64, typ, entity, target string, a any) bus.Result {
	f.t.Helper()
	res := f.doAs(user(as), typ, target, a)
	if res.Common.Code >= 300 {
		f.t.Fatalf("%s as %d: %s %+v", typ, as, res.Common.Message, res.Problems)
	}
	f.settle()
	return res
}

// settle waits until the records projection has folded every event, so
// every record a command's batch wrote reads as written.
func (f *fixture) settle() {
	f.t.Helper()
	if err := f.p.Settle(context.Background(), features.LocalTenantID, data.Projector); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) wait(key string, seq uint64) {
	f.t.Helper()
	v, err := f.p.WaitFor(context.Background(), features.LocalTenantID, data.Projector, key, seq, 5*time.Second)
	if err != nil || v.Seq < seq {
		f.t.Fatalf("%s did not reach %d: %v", key, seq, err)
	}
}

// find reads an entity type's records with where, as someone, checked as
// the records.find query checks a reader (record.read on the type).
func (f *fixture) find(as features.ServiceArgs, entity string, where map[string]any) []map[string]any {
	f.t.Helper()
	if !authz.Check(as.Context(), as.Principal, "record.read", records.Resource(as.Principal, entity)).Allowed {
		return nil
	}
	w := map[string]json.RawMessage{}
	for k, v := range where {
		w[k], _ = json.Marshal(v)
	}
	res, err := data.Find(as, *f.data, data.Query{Entity: entity, Where: w, Limit: 20000})
	if err != nil {
		f.t.Fatal(err)
	}
	raw, _ := json.Marshal(res.Records)
	var out []map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func (f *fixture) get(entity, id string) map[string]any {
	f.t.Helper()
	rows := f.find(user(owner), entity, map[string]any{"_id": id})
	for _, r := range rows {
		if fmt.Sprint(r["_id"]) == id {
			return r
		}
	}
	v, _, _ := f.p.Get(context.Background(), features.LocalTenantID, data.Projector, data.Key(entity, id))
	var r map[string]any
	_ = json.Unmarshal(v.Value, &r)
	return r
}

func (f *fixture) appRole(role string) uint64 {
	f.t.Helper()
	var id uint64
	eventually(f.t, "the app role "+role, 5*time.Second, func() bool {
		all, _ := f.pol.Roles()
		for _, r := range all {
			if r.App == assignments.AppID && r.AppRole == role {
				id = r.ID
				return true
			}
		}
		return false
	})
	return id
}

// grantApp gives a person an app role in the tenant.
func (f *fixture) grantApp(who uint64, role string) {
	f.t.Helper()
	if _, err := f.pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: who, RoleID: f.appRole(role), Resource: "tenant:1", By: owner}); err != nil {
		f.t.Fatal(err)
	}
	f.pol.Changed()
}

func has(who uint64, role, record string) bool {
	return authz.HasRole(context.Background(), user(who).Principal, role, record)
}

func eventually(t *testing.T, what string, within time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen in %s", what, within)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// tool calls one of the installed app's tools as someone and gives its
// content.
func (f *fixture) tool(as features.ServiceArgs, name string, args map[string]any) map[string]any {
	f.t.Helper()
	for _, tl := range tools.Available(f.reg, as) {
		if tl.ID != name {
			continue
		}
		raw, _ := json.Marshal(args)
		res, err := tl.Run(tools.Call{ServiceArgs: as, ID: fmt.Sprintf("call-%d", f.n.Add(1)), Name: name, Args: raw})
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		return res.Content
	}
	f.t.Fatalf("no tool %s", name)
	return nil
}

func guest(id uint64) features.ServiceArgs {
	a := user(id)
	a.Principal.Guest = true
	return a
}

func (f *fixture) refused(as features.ServiceArgs, typ, target string, a any, want string) {
	f.t.Helper()
	res := f.doAs(as, typ, target, a)
	if res.Common.Code < 300 {
		f.t.Fatalf("%s on %s was accepted, want refused (%s)", typ, target, want)
	}
	raw, _ := json.Marshal(res)
	if !strings.Contains(string(raw), want) {
		f.t.Fatalf("%s on %s: %s, want %q", typ, target, raw, want)
	}
}

// setting sets one of the app's settings for the tenant, as its Owner.
func (f *fixture) setting(patch string) {
	f.t.Helper()
	set := configservice.SetArgs{ServiceArgs: user(owner), Section: "app." + assignments.AppID, Scope: configservice.ScopeTenant, Patch: json.RawMessage(patch), Revision: f.cfgRev}
	res := f.cfg.Set(set)
	// The app's section is there a moment after the app is installed
	for end := time.Now().Add(3 * time.Second); res.Common.Code == http.StatusNotFound && time.Now().Before(end); res = f.cfg.Set(set) {
		time.Sleep(20 * time.Millisecond)
	}
	if res.Common.Code >= 300 {
		f.t.Fatalf("setting %s: %s %v", patch, res.Common.Message, res.Errors)
	}
	f.cfgRev = res.Revision
}

// agent makes an agent record of the bot type and gives its id.
func (f *fixture) agent(name, autonomy string) string {
	f.t.Helper()
	f.botOnce.Do(func() {
		res := f.doAs(user(owner), "entity.create", "bot", map[string]any{"name": "Bot", "titleField": "name", "fields": []map[string]any{
			{"name": "name", "type": "text"}, {"name": "autonomy", "type": "text"}, {"name": "description", "type": "text"}, {"name": "principal", "type": "principal", "kind": "agent"}}})
		if res.Common.Code >= 300 {
			f.t.Fatalf("the agent type: %s %+v", res.Common.Message, res.Problems)
		}
		res = f.doAs(user(owner), "entity.publish", "bot", map[string]any{"rev": 1})
		if _, err := f.p.WaitFor(context.Background(), features.LocalTenantID, entities.PublishedProjector, "entity.bot", res.Seq, 5*time.Second); err != nil {
			f.t.Fatal(err)
		}
	})
	res := f.doAs(user(owner), "record.create", "", map[string]any{"entity": "bot", "values": map[string]any{"name": name, "autonomy": autonomy}})
	if res.Common.Code >= 300 {
		f.t.Fatalf("the agent: %s %+v", res.Common.Message, res.Problems)
	}
	f.wait(data.Key("bot", res.Target), res.Seq)
	return res.Target
}

// asAgent is a run as an agent its maker (the owner) starts.
func (f *fixture) asAgent(agent string) features.ServiceArgs {
	f.t.Helper()
	id, _ := strconv.ParseUint(agent, 10, 64)
	p, err := authz.AsAgent(context.Background(), user(owner).Principal, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return features.ServiceArgs{Ctx: context.Background(), Principal: p}
}

// dumpJobs logs every job with its status, error and run traces, to see
// why a turn did not get where a test expected.
func (f *fixture) dumpJobs() {
	f.t.Helper()
	args := features.BackgroundArgs(context.Background())
	args.Principal.TenantID = features.LocalTenantID
	raw, _ := json.Marshal(map[string]any{})
	v, _, failed := f.subs.Once(args, "jobs.list", raw)
	if failed != nil {
		f.t.Logf("jobs.list: %s", failed.Message)
		return
	}
	b, _ := json.Marshal(v)
	f.t.Logf("jobs: %s", b)
	var list map[string]struct {
		ID    string `json:"id"`
		Graph string `json:"graph"`
		Runs  []struct {
			RunID string `json:"runId"`
		} `json:"runs"`
	}
	_ = json.Unmarshal(b, &list)
	for _, j := range list {
		for _, r := range j.Runs {
			raw, _ := json.Marshal(map[string]any{"id": j.ID, "runId": r.RunID})
			tr, _, failed := f.subs.Once(args, "jobs.trace", raw)
			out, _ := json.Marshal(tr)
			if failed != nil {
				out = []byte(failed.Message)
			}
			if len(out) > 60000 {
				out = out[:60000]
			}
			f.t.Logf("%s %s: %s", j.Graph, r.RunID, out)
		}
	}
}
