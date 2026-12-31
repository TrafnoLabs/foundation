// Package manuscriptapp_test runs the writing app over Docs and People as
// they are installed in a tenant (forge 81a-1); its stack is docs/app's.
package manuscriptapp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	authznodes "github.com/SgtFlame/foundation/backend/features/authz/nodes"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	gitnodes "github.com/SgtFlame/foundation/backend/features/connectors/git/nodes"
	connectorsnodes "github.com/SgtFlame/foundation/backend/features/connectors/nodes"
	"github.com/SgtFlame/foundation/backend/features/docs/drive"
	"github.com/SgtFlame/foundation/backend/features/docs/drive/drivetest"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	jobsnodes "github.com/SgtFlame/foundation/backend/features/jobs/nodes"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appservice"
	appimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appservice/impl"
	"github.com/SgtFlame/foundation/backend/features/authz"
	calendarnodes "github.com/SgtFlame/foundation/backend/features/calendar/nodes"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	chroniclenodes "github.com/SgtFlame/foundation/backend/features/chronicle/nodes"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	chronicleimpl "github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice/impl"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	dashboardnodes "github.com/SgtFlame/foundation/backend/features/dashboards/nodes"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/docs"
	docsapp "github.com/SgtFlame/foundation/backend/features/docs/app"
	docsnodes "github.com/SgtFlame/foundation/backend/features/docs/nodes"
	docstools "github.com/SgtFlame/foundation/backend/features/docs/tools"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	kbnodes "github.com/SgtFlame/foundation/backend/features/kb/nodes"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	collabimpl "github.com/SgtFlame/foundation/backend/features/kb/services/collabservice/impl"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	volumeimpl "github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice/impl"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	manuscriptapp "github.com/SgtFlame/foundation/backend/features/manuscript/app"
	"github.com/SgtFlame/foundation/backend/features/manuscript/companion"
	"github.com/SgtFlame/foundation/backend/features/manuscript/imports"
	manuscriptnodes "github.com/SgtFlame/foundation/backend/features/manuscript/nodes"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/people"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	recordsnodes "github.com/SgtFlame/foundation/backend/features/records/nodes"
	"github.com/SgtFlame/foundation/backend/features/records/services/filesservice"
	filesimpl "github.com/SgtFlame/foundation/backend/features/records/services/filesservice/impl"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	"github.com/SgtFlame/foundation/backend/features/text/archive"
	"github.com/SgtFlame/foundation/backend/features/text/docx"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
	textnodes "github.com/SgtFlame/foundation/backend/features/text/nodes"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
	parseimpl "github.com/SgtFlame/foundation/backend/features/text/services/parseservice/impl"
	"github.com/SgtFlame/foundation/backend/features/ui"
	uicomponents "github.com/SgtFlame/foundation/backend/features/ui/components"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
	"github.com/SgtFlame/foundation/backend/features/web/search"
)

const volumeID = "7340032000"

// stack is the live core with records and apps, as serve wires them, a
// knowledge base with one Volume, and the docs app imported and installed
// in the local tenant.
type stack struct {
	t       *testing.T
	reg     *extensions.Registry
	bus     *bus.Bus
	p       *project.Projections
	subs    *subscribe.Subscriptions
	eng     *engine.Engine
	data    data.Deps
	root    string // the knowledge base root
	volume  string // the Volume's folder
	events  volumeservice.FileEvents
	graphs  map[string]cognition.Graph
	pol     *authz.Policy
	jobs    jobs.Deps
	js      jetstream.JetStream
	files   *recordsfiles.Store // versions' documents (35b-4)
	volumes volumeservice.Service
	collab  collabservice.Service // the page rooms, once rooms() made them
	parse   parseservice.Service  // Word imports (35d-1), when a test sets it
	// the story bible Check continuity reads (35f-3), when a test sets it
	retrieval retrievalservice.Service
	// connectors (35d-2): the dispatcher, connections and NATS, for the
	// Google Docs import against the drive test server
	nats       *natsd.Server
	dispatcher *connectors.Dispatcher
	connDeps   func() connections.Deps
	n          atomic.Int64
	chat       *model // what the model answers (forge 81a-5)
	// the story bible beside the scenes (forge 81b-1)
	entries chronicleservice.Service
	changes *chronicle.Changes
	// where books are shared (forge 81n-2), nil but in its test
	channels func() nexusfiles.Deps
	member   func(features.ServiceArgs, string) (features.ServiceArgs, *features.ServiceResponse)
	lapsed   atomic.Bool // the author's tenant has the writing app no more
	apps     appservice.Service
	db       *gorm.DB
	story    func() story.Deps
	// finding a passage by meaning (forge 81a-8), when a test sets it
	near    func(project string) ([]story.Near, bool)
	closest func(features.ServiceArgs, string, []string) ([]int, bool)
}

type jobSettings struct{ s jobs.Settings }

func (s jobSettings) Resolved(features.ServiceArgs, string) (json.RawMessage, error) {
	return json.Marshal(s.s)
}

// runTriggers starts a jobs runner, so the app's triggers run (35b-3).
func (s *stack) runTriggers() {
	s.t.Helper()
	runner := jobs.New(s.jobs, jobs.Options{Name: "a", Discover: 200 * time.Millisecond})
	s.t.Cleanup(runner.Close)
	if err := runner.Serve(features.LocalTenantID); err != nil {
		s.t.Fatal(err)
	}
}

// owner is the local user, the tenant's Owner.
const owner = 1

// More gives the server what an app beside these needs, before it starts.
func newStack(t *testing.T, more ...func(s *stack, reg *extensions.Registry)) *stack {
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
		cxDeps     connectors.Deps
		connDeps   connections.Deps
	)
	s := &stack{t: t, reg: reg, root: t.TempDir(), events: volumeservice.NewFileEvents()}
	s.volume = filepath.Join(kbservice.TenantRoot(s.root, 1), "handbook") // s.root is the base (forge 68s-1)
	if err := os.MkdirAll(s.volume, 0o755); err != nil {
		t.Fatal(err)
	}
	marker, _ := json.Marshal(map[string]any{"id": volumeID, "created": time.Now()})
	if err := os.WriteFile(filepath.Join(s.volume, volumeservice.MarkerFile), marker, 0o644); err != nil {
		t.Fatal(err)
	}
	volumes := volumeimpl.New(volumeimpl.WithRoot(s.root), volumeimpl.WithFileEvents(s.events))
	s.volumes = volumes
	for _, f := range more {
		f(s, reg)
	}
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
	installs.ContributeTools(reg, func() installs.Deps { return installDep }) // the import helper's (forge 81a-5)
	branches.Contribute(reg, func() branches.Deps { return branchDeps })
	docsnodes.Contribute(reg, func() docs.Deps {
		d := docs.Deps{Root: s.root, Volumes: volumes, Records: s.data, Collab: s.collab, Parse: s.parse}
		if s.files != nil {
			d.Files = s.files
		}
		return d
	})
	connectors.Contribute(reg, func() connectors.Deps { return cxDeps })
	connectorsnodes.Contribute(reg, func() connectors.Deps { return cxDeps })
	connections.Contribute(reg, func() connections.Deps { return connDeps })
	drive.Contribute(reg)
	connectors.ContributeBuiltins(reg, "docs-test", nil, []connectors.Type{drivetest.Type()})
	gitnodes.Contribute(reg, func() gitnodes.Deps { return gitnodes.Deps{} })
	authznodes.Contribute(reg) // the onKeeper trigger (forge 62m-2a)
	// The Agent node, for the page keeper's agent graph (forge 62m-2b) and
	// the import helper's (forge 81a-5)
	s.chat = &model{}
	toolsnodes.Contribute(reg, func() toolsnodes.Deps { return toolsnodes.Deps{Calls: noCalls{}, Chat: s.chat, Registry: reg} })
	calendarnodes.Contribute(reg)
	dashboardnodes.Contribute(reg, func() data.Deps { return dataDeps }) // Next report time, for a book shared by itself (forge 81n-2)
	s.changes = chronicle.NewChanges()
	chroniclenodes.Contribute(reg, func() chroniclenodes.Deps { return chroniclenodes.Deps{Entries: s.entries} })
	story.Settle = 50 * time.Millisecond
	storyDeps := func() story.Deps {
		return story.Deps{Docs: docs.Deps{Root: s.root, Volumes: volumes, Records: s.data, Collab: s.collab, Files: s.files}, Chronicle: func() chronicleservice.Service { return s.entries }, Changes: s.changes, Epub: epub.InProcess,
			Base: func(context.Context, uint64) string { return "https://axiom.example.com" }, Channels: s.channels, Member: s.member, Engine: func() *engine.Engine { return s.eng },
			Offered: func(context.Context, uint64) (bool, error) { return !s.lapsed.Load(), nil },
			Closest: s.closest,
			Near: func(args features.ServiceArgs, project, words string, except []string) ([]story.Near, bool) {
				if s.near != nil {
					return s.near(project)
				}
				return companion.Near(docstools.Deps{Root: s.root, Retrieval: s.retrieval}, args, project, words, except)
			}}
	}
	s.story = storyDeps
	story.Contribute(reg, storyDeps)
	kbnodes.ContributeMakeVolume(reg, func() volumeservice.Service { return volumes })
	manuscriptnodes.Contribute(reg, func() imports.Deps {
		return imports.Deps{Parse: s.parse, Files: s.files, Docs: docs.Deps{Root: s.root, Volumes: volumes, Records: s.data, Collab: s.collab}}
	})
	// Web search, on no connection: looking a name up says so (forge 81b-4)
	search.ContributeNodes(reg, func() search.Deps {
		return search.Deps{Connectors: cxDeps, Default: func(features.ServiceArgs) string { return "" }}
	})
	textnodes.Contribute(reg) // Plausibility, for the sci-fi checks (forge 35f-4)
	// The docs tools and Check continuity (35f-3), which the app's tools use
	writing := func() docstools.Deps {
		return docstools.Deps{Root: s.root, Records: s.data, Collab: s.collab, Retrieval: s.retrieval, Bus: func() *bus.Bus { return s.bus }}
	}
	docstools.Contribute(reg, writing)
	companion.Contribute(reg, func() companion.Deps { return companion.Deps{Story: storyDeps(), Writing: writing()} })
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, slices.Concat(cognition.Models(), records.Models(), ui.Models(), apps.Models(), chronicle.Models())...); err != nil {
		t.Fatal(err)
	}
	s.db = gdb
	s.entries = chronicleimpl.New(chronicleimpl.WithDB(gdb), chronicleimpl.WithChanges(s.changes))
	chronicle.SetProjectAccess(func(ctx context.Context, p features.Principal) []chronicle.ProjectGrant {
		return docs.ProjectAccess(ctx, s.data, p)
	})
	t.Cleanup(func() { chronicle.SetProjectAccess(nil) })
	// What is closed to AI (forge 81c-1), as wiring/docs.go tells them
	chronicle.SetProjectClosed(func(ctx context.Context, tenant uint64, scope string) (bool, error) {
		return docs.Deps{Root: s.root, Records: s.data}.Closed(ctx, tenant, strings.TrimPrefix(scope, chronicle.ScopeProject))
	})
	t.Cleanup(func() { chronicle.SetProjectClosed(nil) })
	data.SetClosedVolumes(func(p features.Principal) []string {
		var ids []string
		for id := range volumeservice.ClosedVolumes(kbservice.TenantRoot(s.root, p.TenantID)) {
			ids = append(ids, strconv.FormatUint(id, 10))
		}
		return ids
	})
	t.Cleanup(func() { data.SetClosedVolumes(nil) })
	srv := natsd.StartTest(t)
	p := project.New(srv.JS(), reg)
	p.SetResolver(installs.ProjectorResolver(func() installs.Deps { return installDep }))
	s.js = srv.JS()
	s.files = recordsfiles.New(srv.JS())
	uploads := filesimpl.New(filesimpl.WithStore(s.files))
	s.parse = parseimpl.New(parseimpl.WithFiles(func() filesservice.Service { return uploads }), parseimpl.WithDocx(docx.InProcess), parseimpl.WithZip(archive.InProcess))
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
	dataDeps = data.Deps{Projections: p, Bus: b, Tables: tables, Files: s.files}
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
	cx := connections.Connections{Deps: func() connections.Deps { return connDeps }}
	s.dispatcher = &connectors.Dispatcher{NC: srv.Conn(), Registry: registry, Connections: cx, Failed: cx.Failed, Timeout: 10 * time.Second}
	cxDeps = connectors.Deps{Registry: registry, Dispatcher: s.dispatcher}
	connDeps = connections.Deps{Projections: p, Bus: b, Registry: registry, Dispatcher: s.dispatcher}
	s.nats, s.connDeps = srv, func() connections.Deps { return connDeps }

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
	kbservice.ContributeAccess(reg)
	chronicle.ContributeAccess(reg)
	notifications.ContributeAccess(reg)
	parseservice.ContributeAccess(reg)
	jobs.ContributeAccess(reg)
	connectors.ContributeAccess(reg)
	connections.ContributeAccess(reg)
	conversation.ContributeAccess(reg)
	retrieval.ContributeAccess(reg)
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
	s.apps = svc
	s.graphs = map[string]cognition.Graph{}
	for _, read := range []func() (apps.Document, error){docsapp.Document, people.Document, manuscriptapp.Document} {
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
	}
	s.rooms()
	stop := docs.FollowSaves(context.Background(), s.root, s.events, func() *bus.Bus { return b })
	t.Cleanup(stop)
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

// rooms are the page rooms, for documents replaced through them.
func (s *stack) rooms() collabservice.Service {
	if s.collab != nil {
		return s.collab
	}
	docs.ContributeCollab(s.reg, func() docs.CollabDeps { return docs.CollabDeps{Root: s.root, Records: s.data} })
	s.collab = collabimpl.New(collabimpl.WithRoot(s.root), collabimpl.WithFileEvents(s.events), collabimpl.WithGracePeriod(time.Hour),
		collabimpl.WithDocumentKinds(func(kind string) (collabservice.DocumentKind, bool) {
			for _, k := range collabservice.DocumentKinds.All(s.reg) {
				if k.ID == kind {
					return k, true
				}
			}
			return collabservice.DocumentKind{}, false
		}))
	return s.collab
}

func person(id uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: features.LocalTenantID}}
}

func (s *stack) appRole(role string) uint64 {
	s.t.Helper()
	var id uint64
	until(s.t, "the app role "+role, func() bool {
		all, _ := s.pol.Roles()
		for _, r := range all {
			if r.App == docsapp.AppID && r.AppRole == role {
				id = r.ID
				return true
			}
		}
		return false
	})
	return id
}

func (s *stack) share(who uint64, role, page string) {
	s.t.Helper()
	resource := authz.RecordResource(records.Resource(s.args().Principal, docs.EntityPage), page)
	if _, err := s.pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: who, RoleID: s.appRole(role), Resource: resource, By: owner}); err != nil {
		s.t.Fatal(err)
	}
	s.pol.Changed()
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
