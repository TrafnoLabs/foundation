package timetrack_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appservice"
	appimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appservice/impl"
	"github.com/SgtFlame/foundation/backend/features/authz"
	authznodes "github.com/SgtFlame/foundation/backend/features/authz/nodes"
	calendarnodes "github.com/SgtFlame/foundation/backend/features/calendar/nodes"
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
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	jobsnodes "github.com/SgtFlame/foundation/backend/features/jobs/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/people"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	recordsnodes "github.com/SgtFlame/foundation/backend/features/records/nodes"
	"github.com/SgtFlame/foundation/backend/features/tasks"
	"github.com/SgtFlame/foundation/backend/features/tasks/tracker"
	textnodes "github.com/SgtFlame/foundation/backend/features/text/nodes"
	"github.com/SgtFlame/foundation/backend/features/timetrack"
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
)

type fixture struct {
	t      *testing.T
	reg    *extensions.Registry
	p      *project.Projections
	bus    *bus.Bus
	eng    *engine.Engine
	subs   *subscribe.Subscriptions
	data   *data.Deps
	pol    *authz.Policy
	runner *jobs.Runner
	svc    appservice.Service
	cfg    configservice.Service
	n      atomic.Int64
}

type jobSettings struct{}

// settings answers no section.
type settings struct{}

func (settings) Resolved(_ features.ServiceArgs, section string) (json.RawMessage, error) {
	return nil, fmt.Errorf("no section %s", section)
}

func (jobSettings) Resolved(features.ServiceArgs, string) (json.RawMessage, error) {
	return json.Marshal(jobs.Settings{MaxConcurrent: 4, MaxAttempts: 5, BackoffSeconds: 1, MaxBackoffSeconds: 1, DoneHours: 24})
}

// setup is the stack the Time tracking app runs on in a server process: the live
// core, records with access (app roles, row rules, record grants, agent
// principals) and large tables, apps with their tools, the job runner and
// triggers; and the Time tracking app seeded into tenant 1, twice.
func setup(t *testing.T) *fixture {
	reg := extensions.NewRegistry()
	reg.Declare(livenodes.TriggerEvents, tools.Tools, tools.Sources, connectors.Contracts, connectors.Types)
	cognitionnodes.Contribute(reg)
	textnodes.Contribute(reg) // Plain text, which the notifying graphs use (forge 68w-1)
	// the node types the Tasks app's graphs use, so it imports (the time
	// spent trigger needs it in the tenant)
	calendarnodes.Contribute(reg)
	toolsnodes.Contribute(reg, func() toolsnodes.Deps { return toolsnodes.Deps{Registry: reg} })
	connectors.Contribute(reg, func() connectors.Deps { return connectors.Deps{} })
	connectorsnodes.Contribute(reg, func() connectors.Deps { return connectors.Deps{} })
	connections.Contribute(reg, func() connections.Deps { return connections.Deps{} })
	connections.ContributeTrigger(reg, func() connections.Deps { return connections.Deps{} })
	tracker.Contribute(reg)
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
	f := &fixture{t: t, reg: reg, p: p, bus: bus.New(p), eng: eng, data: &dataDeps}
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
	pol := authz.NewPolicy(appDB, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	if _, err := pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: owner, RoleID: authz.RoleOwner, Resource: "tenant:1", By: owner}); err != nil {
		t.Fatal(err)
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
	// Tasks first, as the wiring seeds features in name order: the time
	// spent trigger names its taskItem
	// People before it, as the wiring seeds features in name order: it keeps
	// each person's zone
	if err := people.SeedApp(features.ServiceArgs{Ctx: ctx}, features.LocalTenantID, p, svc, f.bus); err != nil {
		t.Fatalf("seed People: %v", err)
	}
	if err := tasks.SeedApp(features.ServiceArgs{Ctx: ctx}, features.LocalTenantID, p, svc, f.bus); err != nil {
		t.Fatalf("seed Tasks: %v", err)
	}
	for i := range 2 {
		if err := timetrack.SeedApp(features.ServiceArgs{Ctx: ctx}, features.LocalTenantID, p, svc, f.bus); err != nil {
			t.Fatalf("seed %d: %v", i+1, err)
		}
	}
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
			if r.App == timetrack.AppID && r.AppRole == role {
				id = r.ID
				return true
			}
		}
		return false
	})
	return id
}

// grantApp gives a person an app role in the tenant (Tasks user).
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
	res := f.cfg.Set(configservice.SetArgs{ServiceArgs: user(owner), Section: "app." + timetrack.AppID, Scope: configservice.ScopeTenant, Patch: json.RawMessage(patch)})
	if res.Common.Code >= 300 {
		f.t.Fatalf("setting %s: %s %v", patch, res.Common.Message, res.Errors)
	}
}

// query reads an app query once as someone.
func (f *fixture) query(as features.ServiceArgs, name string, params map[string]any) map[string]any {
	f.t.Helper()
	raw, _ := json.Marshal(params)
	v, _, res := f.subs.Once(as, name, raw)
	if res != nil && res.Code >= 300 {
		f.t.Fatalf("%s: %s", name, res.Message)
	}
	b, _ := json.Marshal(v)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}
