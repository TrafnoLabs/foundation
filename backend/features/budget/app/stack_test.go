// Package budgetapp_test runs the Budget app as it is installed in a tenant
// (forge 83a-1), over the live core with records, apps and jobs.
package budgetapp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	authznodes "github.com/SgtFlame/foundation/backend/features/authz/nodes"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	jobsnodes "github.com/SgtFlame/foundation/backend/features/jobs/nodes"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appservice"
	appimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appservice/impl"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/bank"
	"github.com/SgtFlame/foundation/backend/features/bank/banktest"
	"github.com/SgtFlame/foundation/backend/features/billing/statement"
	budgetapp "github.com/SgtFlame/foundation/backend/features/budget/app"
	budgetnodes "github.com/SgtFlame/foundation/backend/features/budget/nodes"
	budgetshare "github.com/SgtFlame/foundation/backend/features/budget/share"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	connectorsnodes "github.com/SgtFlame/foundation/backend/features/connectors/nodes"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	"github.com/SgtFlame/foundation/backend/features/records/files"
	recordsnodes "github.com/SgtFlame/foundation/backend/features/records/nodes"
	"github.com/SgtFlame/foundation/backend/features/records/services/filesservice"
	filesimpl "github.com/SgtFlame/foundation/backend/features/records/services/filesservice/impl"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
	parseimpl "github.com/SgtFlame/foundation/backend/features/text/services/parseservice/impl"
	"github.com/SgtFlame/foundation/backend/features/ui"
	uicomponents "github.com/SgtFlame/foundation/backend/features/ui/components"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
	"gorm.io/gorm"
)

// stack is the live core with records and apps, as serve wires them,
// and the Budget app imported and installed in the local tenant.
type stack struct {
	t      *testing.T
	reg    *extensions.Registry
	bus    *bus.Bus
	p      *project.Projections
	subs   *subscribe.Subscriptions
	eng    *engine.Engine
	data   data.Deps
	graphs map[string]cognition.Graph
	pol    *authz.Policy
	jobs   jobs.Deps
	nats   *natsd.Server
	conns  func() connections.Deps
	files  *files.Store
	runs   *gorm.DB // what the engine kept of each run
	n      atomic.Int64
	guests sync.Map // who is a guest of the tenant, by user id
	mails  chan budgetshare.Mail
}

type jobSettings struct{ s jobs.Settings }

func (s jobSettings) Resolved(features.ServiceArgs, string) (json.RawMessage, error) {
	return json.Marshal(s.s)
}

// runTriggers starts a jobs runner, so the app's triggers run (35b-3).
func (s *stack) runTriggers() { s.t.Helper(); s.runTriggersAs("a") }

// runTriggersAs is one more process that runs them.
func (s *stack) runTriggersAs(name string) {
	s.t.Helper()
	runner := jobs.New(s.jobs, jobs.Options{Name: name, Discover: 200 * time.Millisecond})
	s.t.Cleanup(runner.Close)
	if err := runner.Serve(features.LocalTenantID); err != nil {
		s.t.Fatal(err)
	}
}

// owner is the local user, the tenant's Owner.
const owner = 1

func newStack(t *testing.T) *stack {
	reg := extensions.NewRegistry()
	reg.Declare(connectors.Contracts, connectors.Types, livenodes.TriggerEvents)
	cognitionnodes.Contribute(reg)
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
		branchDeps branches.Deps
		jobDeps    jobs.Deps
		jobNodes   jobsnodes.Deps
		cxDeps     connectors.Deps
		connDeps   connections.Deps
	)
	s := &stack{t: t, reg: reg, mails: make(chan budgetshare.Mail, 10)}
	livenodes.Contribute(reg, func() livenodes.Deps { return nodeDeps })
	drafts.Contribute(reg, func() drafts.Deps { return draftDeps })
	entities.Contribute(reg, func() entities.Deps { return entityDeps })
	data.Contribute(reg, func() data.Deps { return dataDeps })
	recordsnodes.Contribute(reg, func() data.Deps { return dataDeps })
	jobs.Contribute(reg, func() jobs.Deps { return jobDeps })
	jobsnodes.Contribute(reg, func() jobsnodes.Deps { return jobNodes })
	prefabs.Contribute(reg, func() prefabs.Deps { return prefabDeps })
	manifests.Contribute(reg, func() manifests.Deps { return appDeps })
	installs.Contribute(reg, func() installs.Deps { return installDep })
	branches.Contribute(reg, func() branches.Deps { return branchDeps })
	authznodes.Contribute(reg)
	budgetnodes.Contribute(reg)
	budgetshare.Contribute(reg, func() budgetshare.Deps { return s.shareDeps() })
	authz.SetGuests(func(_ context.Context, _ *gorm.DB, tenant, user uint64) (bool, error) {
		_, is := s.guests.Load(user)
		return is && tenant == features.LocalTenantID, nil
	})
	t.Cleanup(func() { authz.SetGuests(nil) })
	statement.Contribute(reg) // the reader of banks' files, which Billing has too
	bank.Contribute(reg)
	banktest.Contribute(reg)
	connectors.Contribute(reg, func() connectors.Deps { return cxDeps })
	connectorsnodes.Contribute(reg, func() connectors.Deps { return cxDeps })
	connections.Contribute(reg, func() connections.Deps { return connDeps })
	connections.ContributeTrigger(reg, func() connections.Deps { return connDeps })
	notifications.Contribute(reg, func() notifications.Deps { return dataDeps })
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, slices.Concat(cognition.Models(), records.Models(), ui.Models(), apps.Models())...); err != nil {
		t.Fatal(err)
	}
	s.runs = gdb
	srv := natsd.StartTest(t)
	p := project.New(srv.JS(), reg)
	t.Cleanup(p.Close)
	eng := engine.New(traces.In(gdb), reg, nil)
	eng.SetSource(drafts.Source{Store: p})
	b := bus.New(p)
	subs := subscribe.New(p, reg)
	tdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "tenant.db")))
	if err != nil {
		t.Fatal(err)
	}
	tables, err := data.NewTables(tdb, p)
	if err != nil {
		t.Fatal(err)
	}
	nodeDeps = livenodes.Deps{Engine: eng, Bus: b, Subscriptions: subs, Store: p}
	draftDeps = drafts.Deps{Engine: eng, Projections: p}
	s.files = files.New(srv.JS())
	fs := filesimpl.New(filesimpl.WithStore(s.files))
	parse := parseimpl.New(parseimpl.WithFiles(func() filesservice.Service { return fs }))
	recordsnodes.SetParse(func() recordsnodes.ParseDeps { return recordsnodes.ParseDeps{Parse: parse} })
	dataDeps = data.Deps{Projections: p, Bus: b, Tables: tables, Files: s.files, UseConnection: connections.UseConnection(func() connections.Deps { return connDeps })}
	entityDeps = entities.Deps{Projections: p, DB: gdb, OnPublish: func(args features.ServiceArgs) error { return data.Follow(args, dataDeps) }}
	prefabDeps = prefabs.Deps{Projections: p, DB: gdb}
	appDeps = manifests.Deps{Projections: p, DB: gdb}
	installDep = installs.Deps{Projections: p, DB: gdb, Nodes: nodeDeps}
	branchDeps = branches.Deps{Projections: p}
	jobDeps = jobs.Deps{Projections: p, Bus: b, Engine: eng, Config: jobSettings{jobs.Settings{MaxConcurrent: 4, MaxAttempts: 3, BackoffSeconds: 1, MaxBackoffSeconds: 1, DoneHours: 24}}}
	nodesRunner := jobs.New(jobDeps, jobs.Options{Name: "nodes"})
	t.Cleanup(nodesRunner.Close)
	jobNodes = jobsnodes.Deps{Runner: nodesRunner, Store: p}
	s.jobs = jobDeps
	registry := connectors.NewRegistry(reg, srv.JS())
	registry.SetCheckEvery(50 * time.Millisecond)
	t.Cleanup(registry.Close)
	held := connections.Connections{Deps: func() connections.Deps { return connDeps }}
	dispatcher := &connectors.Dispatcher{NC: srv.Conn(), Registry: registry, Connections: held, Failed: held.Failed, Timeout: 3 * time.Second}
	cxDeps = connectors.Deps{Registry: registry, Dispatcher: dispatcher}
	connDeps = connections.Deps{Projections: p, Bus: b, Registry: registry, Secrets: &memSecrets{values: map[string]string{}}, Dispatcher: dispatcher, Extensions: reg}
	s.nats, s.conns = srv, func() connections.Deps { return connDeps }

	// Access (forge 35a-3), before the app installs, so its roles are made:
	// the local user is the tenant's Owner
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
	connectors.ContributeAccess(reg)
	connections.ContributeAccess(reg)
	notifications.ContributeAccess(reg)
	parseservice.ContributeAccess(reg)
	pol := authz.NewPolicy(appDB, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	if _, err := pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: owner, RoleID: authz.RoleOwner, Resource: "tenant:1", By: owner}); err != nil {
		t.Fatal(err)
	}
	s.pol = pol
	installDep.Roles = pol
	records.SetPlacement(installs.Placement(func() installs.Deps { return installDep }))
	t.Cleanup(func() { records.SetPlacement(nil) })
	b.Resolve = installs.CommandFor(func() installs.Deps { return installDep }, livenodes.CommandFor(func() livenodes.Deps { return nodeDeps }))
	subs.Resolve = installs.QueryFor(func() installs.Deps { return installDep }, livenodes.QueryFor(func() livenodes.Deps { return nodeDeps }))
	s.bus, s.p, s.subs, s.eng, s.data = b, p, subs, eng, dataDeps

	svc := appimpl.New(appimpl.WithDeps(func() appimpl.Deps {
		return appimpl.Deps{Projections: p, DB: gdb, Bus: b, Subscriptions: subs, Registry: reg}
	}))
	s.graphs = map[string]cognition.Graph{}
	for _, read := range []func() (apps.Document, error){budgetapp.Document} {
		d, err := read()
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range d.Parts.Graphs {
			s.graphs[g.ID] = g.Graph
		}
		if resp := svc.Import(appservice.ImportArgs{ServiceArgs: s.args(), Document: d}); resp.Common.Code >= 300 {
			raw, _ := json.Marshal(resp)
			t.Fatalf("import %s: %s %s", d.App, resp.Common.Message, raw)
		}
		s.do("app.install", d.App, map[string]any{"version": 1})
		if err := p.Settle(context.Background(), features.LocalTenantID, installs.Projector); err != nil {
			t.Fatal(err)
		}
		until(t, d.App+" is installed", func() bool {
			_, ok := installs.Get(context.Background(), p, features.LocalTenantID, d.App)
			return ok
		})
		// The members' role follows the install a moment later.
		until(t, d.App+"'s roles are given", func() bool {
			return authz.Check(context.Background(), person(ana).Principal, "record.create", "tenant:1/app:"+d.App+"/entity:budgetPlan").Allowed
		})
	}
	return s
}

func (s *stack) args() features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}
}

// try sends a command as the local user.
func (s *stack) try(typ, target string, args any) bus.Result {
	raw, _ := json.Marshal(args)
	return s.bus.Execute(bus.Request{ServiceArgs: s.args(), ID: fmt.Sprintf("c%d", s.n.Add(1)), Type: typ, Target: target, Args: raw})
}

// do sends a command and fails the test when it is refused.
func (s *stack) do(typ, target string, args any) string {
	s.t.Helper()
	res := s.try(typ, target, args)
	if res.Common.Code >= 300 {
		s.t.Fatalf("%s %s: %s %+v", typ, target, res.Common.Message, res.Problems)
	}
	return res.Target
}

// call runs one of the apps's function graphs (its tools) as the local
// user.
func (s *stack) call(graph string, inputs cognition.Values) cognition.Values {
	s.t.Helper()
	g := s.graphs[graph]
	res, err := s.eng.Run(engine.RunArgs{ServiceArgs: s.args(), Graph: &g, Event: "event.call", Inputs: inputs})
	if err != nil {
		s.t.Fatalf("%s: %v", graph, err)
	}
	return res.Outputs
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting until %s", what)
}

func person(id uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: features.LocalTenantID, Guest: id == lee}}
}

func (s *stack) tryAs(as features.ServiceArgs, typ, target string, args any) bus.Result {
	raw, _ := json.Marshal(args)
	return s.bus.Execute(bus.Request{ServiceArgs: as, ID: fmt.Sprintf("c%d", s.n.Add(1)), Type: typ, Target: target, Args: raw})
}

func (s *stack) callAs(as features.ServiceArgs, graph string, inputs cognition.Values) cognition.Values {
	s.t.Helper()
	g := s.graphs[graph]
	res, err := s.eng.Run(engine.RunArgs{ServiceArgs: as, Graph: &g, Event: "event.call", Inputs: inputs})
	if err != nil {
		return cognition.Values{"error": err.Error()}
	}
	return res.Outputs
}

// kept is everything the engine's traces keep of the app's runs.
func (s *stack) kept() string {
	s.t.Helper()
	var runs []map[string]any
	var steps []map[string]any
	if err := s.runs.Table("cognition_runs").Find(&runs).Error; err != nil {
		s.t.Fatal(err)
	}
	if err := s.runs.Table("cognition_run_steps").Find(&steps).Error; err != nil {
		s.t.Fatal(err)
	}
	raw, _ := json.Marshal([]any{runs, steps})
	return string(raw)
}

// night runs what happens every night, as the app does, at a time.
func (s *stack) night(at time.Time) {
	s.t.Helper()
	g := s.graphs["budget-onNight"]
	as := features.ServiceArgs{Ctx: context.Background(), Principal: features.AppPrincipal(features.LocalTenantID, budgetapp.AppID)}
	if _, err := s.eng.Run(engine.RunArgs{ServiceArgs: as, Graph: &g, Event: "live.onSchedule", Inputs: cognition.Values{"time": at.UTC().Format(time.RFC3339)}}); err != nil {
		s.t.Fatal(err)
	}
}
