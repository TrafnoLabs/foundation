// Package ideasapp_test runs the Ideas app as it is installed in a tenant
// (forge 73a-1), over the live core with records, apps, jobs and search.
package ideasapp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	authznodes "github.com/SgtFlame/foundation/backend/features/authz/nodes"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	jobsnodes "github.com/SgtFlame/foundation/backend/features/jobs/nodes"
	"github.com/SgtFlame/foundation/backend/features/notifications"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appservice"
	appimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appservice/impl"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/db/lancetable"
	"github.com/SgtFlame/foundation/backend/features/docs"
	docsnodes "github.com/SgtFlame/foundation/backend/features/docs/nodes"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	ideasapp "github.com/SgtFlame/foundation/backend/features/ideas/app"
	"github.com/SgtFlame/foundation/backend/features/ideas/imports"
	ideasnodes "github.com/SgtFlame/foundation/backend/features/ideas/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	recordsnodes "github.com/SgtFlame/foundation/backend/features/records/nodes"
	recordsearch "github.com/SgtFlame/foundation/backend/features/records/search"
	"github.com/SgtFlame/foundation/backend/features/records/services/filesservice"
	filesimpl "github.com/SgtFlame/foundation/backend/features/records/services/filesservice/impl"
	"github.com/SgtFlame/foundation/backend/features/text/archive"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
	parseimpl "github.com/SgtFlame/foundation/backend/features/text/services/parseservice/impl"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui"
	uicomponents "github.com/SgtFlame/foundation/backend/features/ui/components"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
	"github.com/SgtFlame/foundation/backend/features/web"
	"gorm.io/gorm"
)

// stack is the live core with records, search and apps, as serve wires them,
// and the Ideas app imported and installed in the local tenant.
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
	files  *recordsfiles.Store
	parse  parseservice.Service
	runs   *gorm.DB // what the engine kept of each run
	model  *model
	n      atomic.Int64

	pagesMu sync.Mutex
	pages   map[string]page // the stand-in web, by address
	readBy  []uint64        // who read a page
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
	)
	s := &stack{t: t, reg: reg, model: &model{}}
	toolsnodes.Contribute(reg, func() toolsnodes.Deps { return toolsnodes.Deps{Chat: s.model, Registry: reg} })
	livenodes.Contribute(reg, func() livenodes.Deps { return nodeDeps })
	drafts.Contribute(reg, func() drafts.Deps { return draftDeps })
	entities.Contribute(reg, func() entities.Deps { return entityDeps })
	data.Contribute(reg, func() data.Deps { return dataDeps })
	recordsnodes.Contribute(reg, func() data.Deps { return dataDeps })
	notifications.Contribute(reg, func() notifications.Deps { return dataDeps })
	jobs.Contribute(reg, func() jobs.Deps { return jobDeps })
	jobsnodes.Contribute(reg, func() jobsnodes.Deps { return jobNodes })
	prefabs.Contribute(reg, func() prefabs.Deps { return prefabDeps })
	manifests.Contribute(reg, func() manifests.Deps { return appDeps })
	installs.Contribute(reg, func() installs.Deps { return installDep })
	branches.Contribute(reg, func() branches.Deps { return branchDeps })
	authznodes.Contribute(reg)
	docsnodes.Contribute(reg, func() docs.Deps { return docs.Deps{} }) // Create page file, for a page made of an idea (forge 73d-1)
	ideasnodes.Contribute(reg, func() imports.Deps { return imports.Deps{Parse: s.parse, Files: s.files} })
	s.standInWeb()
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
	s.files = recordsfiles.New(srv.JS())
	uploads := filesimpl.New(filesimpl.WithStore(s.files))
	s.parse = parseimpl.New(parseimpl.WithFiles(func() filesservice.Service { return uploads }), parseimpl.WithZip(archive.InProcess))
	dataDeps = data.Deps{Projections: p, Bus: b, Tables: tables, Files: s.files}
	index := recordsearch.New(t.TempDir(), lancetable.Fixed(lancetable.Model{Name: "words", Dimensions: 16}), wordsEmbed, func() data.Deps { return dataDeps })
	t.Cleanup(index.Close)
	dataDeps.Search = index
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
	notifications.ContributeAccess(reg)
	jobs.ContributeAccess(reg)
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
	for _, read := range []func() (apps.Document, error){ideasapp.Document} {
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
			return authz.Check(context.Background(), person(ana).Principal, "record.create", "tenant:1/app:"+d.App+"/entity:idea").Allowed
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
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: features.LocalTenantID}}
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

// wordsEmbed embeds a text as a hashed bag of its words, for records
// search in tests.
func wordsEmbed(_ features.ServiceArgs, text, _ string, _ bool) ([]float32, error) {
	v := make([]float32, 16)
	for _, w := range strings.Fields(strings.ToLower(text)) {
		h := fnv.New32a()
		_, _ = h.Write([]byte(w))
		v[h.Sum32()%16]++
	}
	var n float64
	for _, x := range v {
		n += float64(x * x)
	}
	if n == 0 {
		v[0], n = 1, 1
	}
	for i := range v {
		v[i] /= float32(math.Sqrt(n))
	}
	return v, nil
}

// page is what a stand-in web page says, or how it fails.
type page struct {
	Title, About, Picture string
	Fails, Later          bool // refused; and whether it may answer later
}

// standInWeb gives Read web page its own pins over pages this test wrote:
// features/web tests the real one, private addresses among them.
func (s *stack) standInWeb() {
	s.pages = map[string]page{}
	from := extensions.NewRegistry()
	web.ContributeNodes(from, nil)
	for _, n := range cognition.Nodes.All(from) {
		if n.ID != web.ReadNodeID {
			continue
		}
		n.Run = func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			url, _ := cognition.Get[string](in, "url")
			s.pagesMu.Lock()
			defer s.pagesMu.Unlock()
			s.readBy = append(s.readBy, x.Principal.UserID)
			p, ok := s.pages[url]
			if !ok || p.Fails {
				return cognition.Values{"failure": map[string]any{"code": "refused", "message": url + " is not read", "retryable": p.Later}}, "error", nil
			}
			return cognition.Values{"title": p.Title, "description": p.About, "url": url,
				"page": map[string]any{"meta": map[string]any{"og": map[string]any{"image": p.Picture}}}}, cognition.Then, nil
		}
		cognition.Nodes.Register(s.reg, n)
	}
}

func (s *stack) setPage(url string, p page) {
	s.pagesMu.Lock()
	defer s.pagesMu.Unlock()
	s.pages[url] = p
}

// allJobs are every job the tenant ran.
func (s *stack) allJobs() []jobs.Job {
	s.t.Helper()
	if err := s.p.Settle(context.Background(), features.LocalTenantID, jobs.Projector); err != nil {
		s.t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	all, err := s.p.Watch(ctx, features.LocalTenantID, jobs.Projector, jobs.TargetType+".>")
	if err != nil {
		s.t.Fatal(err)
	}
	var out []jobs.Job
	for e := range all {
		if e == nil { // as they are now
			break
		}
		var j jobs.Job
		if err := json.Unmarshal(e.Value.Value, &j); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, j)
	}
	return out
}

// traces are what an administrator may read of the jobs' runs: every
// step's values.
func (s *stack) traces() []string {
	s.t.Helper()
	var runs []cognition.Run
	if err := s.runs.Where("trigger LIKE ?", "job:%").Find(&runs).Error; err != nil || len(runs) == 0 {
		s.t.Fatalf("%d job runs are kept (%v)", len(runs), err)
	}
	var out []string
	for _, r := range runs {
		var steps []cognition.Step
		if err := s.runs.Where("run_id = ?", r.ID).Find(&steps).Error; err != nil {
			s.t.Fatal(err)
		}
		raw, _ := json.Marshal([]any{r, steps})
		out = append(out, string(raw))
	}
	return out
}

// night runs what happens every night, as the app does, at a time.
func (s *stack) night(at time.Time) {
	s.t.Helper()
	g := s.graphs["ideas-onNight"]
	as := features.ServiceArgs{Ctx: context.Background(), Principal: features.AppPrincipal(features.LocalTenantID, ideasapp.AppID)}
	if _, err := s.eng.Run(engine.RunArgs{ServiceArgs: as, Graph: &g, Event: "live.onSchedule", Inputs: cognition.Values{"time": at.UTC().Format(time.RFC3339)}}); err != nil {
		s.t.Fatal(err)
	}
}
