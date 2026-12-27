package nexus_test

import (
	"context"
	"encoding/json"
	"fmt"
	recordsearch "github.com/SgtFlame/foundation/backend/features/records/search"
	"github.com/nats-io/nats.go/jetstream"
	"hash/fnv"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	appimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appservice/impl"
	"github.com/SgtFlame/foundation/backend/features/authz"
	authznodes "github.com/SgtFlame/foundation/backend/features/authz/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	gitconnector "github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/connectors/git/gittest"
	connectorsnodes "github.com/SgtFlame/foundation/backend/features/connectors/nodes"
	oauthproviders "github.com/SgtFlame/foundation/backend/features/connectors/oauth/providers"
	conversationnodes "github.com/SgtFlame/foundation/backend/features/conversation/nodes"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/db/lancetable"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	jobsnodes "github.com/SgtFlame/foundation/backend/features/jobs/nodes"
	kbnodes "github.com/SgtFlame/foundation/backend/features/kb/nodes"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/messaging"
	"github.com/SgtFlame/foundation/backend/features/messaging/msgtest"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	"github.com/SgtFlame/foundation/backend/features/nexus/badges"
	"github.com/SgtFlame/foundation/backend/features/nexus/conversations"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/nexus/invites"
	"github.com/SgtFlame/foundation/backend/features/nexus/library"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	recordsnodes "github.com/SgtFlame/foundation/backend/features/records/nodes"
	textnodes "github.com/SgtFlame/foundation/backend/features/text/nodes"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui"
	uicomponents "github.com/SgtFlame/foundation/backend/features/ui/components"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

type settings struct{ s jobs.Settings }

func (s settings) Resolved(features.ServiceArgs, string) (json.RawMessage, error) {
	return json.Marshal(s.s)
}

type stack struct {
	t    *testing.T
	reg  *extensions.Registry
	bus  *bus.Bus
	subs *subscribe.Subscriptions
	p    *project.Projections
	data data.Deps
	n    atomic.Int64
	// The connector stack, for bridges (forge 26f-2)
	srv        *natsd.Server
	dispatcher *connectors.Dispatcher
	connDeps   func() connections.Deps
	install    installs.Deps
	// The model agents in channels talk to (forge 28m)
	model *scriptedChat
	pol   *authz.Policy
	// gone are the people who left the tenant
	gone *sync.Map
	// more are others in the tenant by id, true for a guest (forge 26m-3)
	more *sync.Map
	// jobs enqueues jobs, such as a schedule trigger's tick (forge 26j-4)
	jobs *jobs.Runner
	// mail holds the invites mailed (forge 68c-1)
	mail *mailbox
	// left are the guests taken out of the tenant (forge 68c-2)
	left *sync.Map
	// kb is the knowledge base's root, tenant 1's under it (forge 68s-2)
	kb string
}

// mailbox is where the invite mail goes in these tests (forge 68c-1).
type mailbox struct {
	mu   sync.Mutex
	sent []sentMail
	fail error
}

type sentMail struct {
	Connection string
	Mail       invites.Mail
}

func (m *mailbox) all() []sentMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]sentMail(nil), m.sent...)
}

// memberEmails are the tenant's members' addresses (forge 68c-1).
var memberEmails = map[string]uint64{"ana@example.com": ana, "bo@example.com": bo, "cy@example.com": cy}

const (
	ana = 7
	bo  = 8
	cy  = 9 // in no channel
)

func user(id uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: features.LocalTenantID}}
}

// newStack is the live core with records, apps, jobs, access control and
// notifications as serve wires them, the Nexus app seeded into tenant 1 and
// its users given the Nexus user role.
func newStack(t *testing.T) *stack {
	reg := extensions.NewRegistry()
	reg.Declare(livenodes.TriggerEvents, connectors.Contracts, connectors.Types)
	cognitionnodes.Contribute(reg)
	textnodes.Contribute(reg) // Plain text, which the notifying graphs use (forge 68w-1)
	uinodes.Contribute(reg)
	authznodes.Contribute(reg)
	kbBase := t.TempDir() // the knowledge base (forge 68s-2)
	kbservice.ContributeAccess(reg)
	kbnodes.ContributeVolumes(reg, func() string { return kbBase })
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
	livenodes.Contribute(reg, func() livenodes.Deps { return nodeDeps })
	drafts.Contribute(reg, func() drafts.Deps { return draftDeps })
	entities.Contribute(reg, func() entities.Deps { return entityDeps })
	data.Contribute(reg, func() data.Deps { return dataDeps })
	recordsnodes.Contribute(reg, func() data.Deps { return dataDeps })
	prefabs.Contribute(reg, func() prefabs.Deps { return prefabDeps })
	manifests.Contribute(reg, func() manifests.Deps { return appDeps })
	installs.Contribute(reg, func() installs.Deps { return installDep })
	branches.Contribute(reg, func() branches.Deps { return branchDeps })
	jobs.Contribute(reg, func() jobs.Deps { return jobDeps })
	jobsnodes.Contribute(reg, func() jobsnodes.Deps { return jobNodes })
	// Agents in channels (forge 28m): the app's tools, the tool nodes over a
	// scripted model, and agent principals from records
	chat := &scriptedChat{}
	installs.ContributeTools(reg, func() installs.Deps { return installDep })
	toolsnodes.Contribute(reg, func() toolsnodes.Deps { return toolsnodes.Deps{Calls: noCalls{}, Chat: chat, Registry: reg} })
	// Bot mentions run a chat mode as a person's agent (forge 26j-3b): Run
	// mode, the chat nodes and a small mode over the same model
	conversationnodes.Contribute(reg)
	conversationnodes.ContributeRunMode(reg, func() toolsnodes.Deps {
		return toolsnodes.Deps{Calls: noCalls{}, Chat: chat, Registry: reg, Config: botSections}
	})
	contributeHelperMode(t, reg)
	authz.ContributeAgents(reg)
	// Invites (forge 68c-1): codes in the server's JetStream, mail in a box
	box := &mailbox{}
	left := &sync.Map{}
	var inviteJS jetstream.JetStream
	invites.Contribute(reg, func() invites.Deps {
		return invites.Deps{JetStream: inviteJS,
			Member: func(_ context.Context, tenant uint64, email string) (uint64, bool) {
				id, ok := memberEmails[strings.ToLower(email)]
				return id, ok && tenant == features.LocalTenantID
			},
			TenantName: func(context.Context, uint64) string { return "Acme" },
			UserName:   func(_ context.Context, id uint64) string { return fmt.Sprint("User ", id) },
			Hosts:      func(context.Context) []string { return []string{"chat.example.com"} },
			LeaveTenant: func(_ context.Context, _ uint64, user uint64) (bool, error) {
				member := false
				for _, id := range memberEmails {
					member = member || id == user
				}
				if member {
					return false, nil
				}
				left.Store(user, true)
				return true, nil
			},
			Send: func(_ context.Context, _ uint64, connection string, m invites.Mail) error {
				box.mu.Lock()
				defer box.mu.Unlock()
				if box.fail != nil {
					return box.fail
				}
				box.sent = append(box.sent, sentMail{connection, m})
				return nil
			}}
	})
	// The Access tab's facts (forge 68f-1): two space guests, three
	// members, the deployment's sender set; user 60 is a guest.
	invites.ContributeAccess(reg, func() invites.AccessDeps {
		return invites.AccessDeps{
			SpaceGuests: func(context.Context, uint64) int { return 2 },
			Members:     func(context.Context, uint64) int { return 3 },
			GuestEmail: func(_ context.Context, _ uint64, user uint64) string {
				if user == 60 {
					return "dee@outside.org"
				}
				return ""
			},
			DeploymentMail: func(context.Context) bool { return true },
			Hosts:          func(context.Context) []string { return []string{"chat.example.com"} },
			IsGuest:        func(_ context.Context, _ uint64, user uint64) bool { return user >= 50 },
		}
	})
	// Connectors, for bridges (forge 26f-2): chat.messaging@1, the
	// Messaging test server, connections and their event sources
	connectors.Contribute(reg, func() connectors.Deps { return cxDeps })
	connectorsnodes.Contribute(reg, func() connectors.Deps { return cxDeps })
	connections.Contribute(reg, func() connections.Deps { return connDeps })
	connections.ContributeTrigger(reg, func() connections.Deps { return connDeps })
	messaging.Contribute(reg)
	msgtest.Contribute(reg)
	gitconnector.Contribute(reg) // git.repo@1 and git.review@1, for changelogs (forge 68p-1)
	gittest.Contribute(reg)
	msgtest.ContributeLive(reg, func() connections.Deps { return connDeps }) // msgtest.state, for the test server page (forge 26f-1)
	oauthproviders.Contribute(reg)                                           // Slack's sign-in, for chat.slack (forge 26g)
	connectors.ContributeAccess(reg)
	connections.ContributeAccess(reg)
	notifications.ContributeAccess(reg)
	notifications.Contribute(reg, func() notifications.Deps { return dataDeps })
	authz.Contribute(reg)
	identity.ContributeAccess(reg)
	records.ContributeAccess(reg)
	cognition.ContributeAccess(reg)
	apps.ContributeAccess(reg)
	jobs.ContributeAccess(reg)

	dir := t.TempDir()
	gdb, err := db.Open(db.WithPath(filepath.Join(dir, "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, slices.Concat(cognition.Models(), records.Models(), ui.Models(), apps.Models())...); err != nil {
		t.Fatal(err)
	}
	appDB, err := db.Open(db.WithPath(filepath.Join(dir, "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(appDB, authz.Models()...); err != nil {
		t.Fatal(err)
	}
	pol := authz.NewPolicy(appDB, reg)
	if _, err := pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: features.LocalUserID, RoleID: authz.RoleOwner, Resource: "tenant:1"}); err != nil {
		t.Fatal(err)
	}
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	authz.SetAgents(data.Agents{Deps: func() data.Deps { return dataDeps }})
	t.Cleanup(func() { authz.SetAgents(nil) })

	srv := natsd.StartTest(t)
	inviteJS = srv.JS()
	p := project.New(srv.JS(), reg)
	t.Cleanup(p.Close)
	eng := engine.New(traces.In(gdb), reg, nil)
	eng.SetSource(drafts.Source{Store: p})
	b := bus.New(p)
	subs := subscribe.New(p, reg)
	nodeDeps = livenodes.Deps{Engine: eng, Bus: b, Subscriptions: subs, Store: p}
	draftDeps = drafts.Deps{Engine: eng, Projections: p}
	// The tenant's people, as identity names them (members and guests);
	// a test removes one with stack.leave
	gone := &sync.Map{}
	more := &sync.Map{} // others in the tenant, by id, true for a guest
	dataDeps = data.Deps{Projections: p, Bus: b, Files: recordsfiles.New(srv.JS()), Users: func(_ uint64, ids []uint64) map[uint64]data.User {
		out := map[uint64]data.User{}
		for _, id := range ids {
			if _, left := gone.Load(id); !left {
				out[id] = data.User{Username: fmt.Sprint("u", id), DisplayName: fmt.Sprint("User ", id)}
			}
		}
		return out
	}, Members: func(uint64) []data.Member {
		out := []data.Member{}
		for _, id := range []uint64{ana, bo, cy} {
			if _, left := gone.Load(id); !left {
				out = append(out, data.Member{ID: id, User: data.User{Username: fmt.Sprint("u", id)}})
			}
		}
		more.Range(func(id, guest any) bool {
			out = append(out, data.Member{ID: id.(uint64), Guest: guest.(bool), User: data.User{Username: fmt.Sprint("u", id)}})
			return true
		})
		return out
	}}
	// Records search, for nexus.search and nexus.similarTopics (forge 26k-4b),
	// with a hashed bag of words for embeddings
	index := recordsearch.New(t.TempDir(), lancetable.Fixed(lancetable.Model{Name: "words", Dimensions: 16}), wordsEmbed, func() data.Deps { return dataDeps })
	t.Cleanup(index.Close)
	dataDeps.Search = index
	// Read-only Volumes in spaces (forge 68s-2), over a knowledge base of
	// the stack's own
	libraryDeps := func() library.Deps {
		return library.Deps{Records: dataDeps, Root: kbBase, Retrieval: libSearch, Guides: libGuides}
	}
	library.Contribute(reg, libraryDeps)
	badges.Contribute(reg, func() data.Deps { return dataDeps })
	conversations.Contribute(reg, func() conversations.Deps {
		return conversations.Deps{Records: dataDeps, CopyFile: func(ctx context.Context, tenant uint64, file, channel string) (records.FileRef, bool, error) {
			d := nexusfiles.Deps{Records: dataDeps, Files: recordsfiles.New(srv.JS()), Now: time.Now, JetStreamFor: func(context.Context, uint64) (jetstream.JetStream, error) { return srv.JS(), nil }}
			return d.Copy(ctx, tenant, file, channel)
		}}
	})
	authz.Vouch("volume.read", "nexus.spaces", library.Vouch(libraryDeps))
	t.Cleanup(func() { authz.Vouch("volume.read", "nexus.spaces", nil) })
	entityDeps = entities.Deps{Projections: p, DB: gdb, OnPublish: func(args features.ServiceArgs) error { return data.Follow(args, dataDeps) }}
	prefabDeps = prefabs.Deps{Projections: p, DB: gdb}
	appDeps = manifests.Deps{Projections: p, DB: gdb}
	installDep = installs.Deps{Projections: p, DB: gdb, Nodes: nodeDeps, Roles: pol}
	branchDeps = branches.Deps{Projections: p}
	b.Resolve = installs.CommandFor(func() installs.Deps { return installDep }, livenodes.CommandFor(func() livenodes.Deps { return nodeDeps }))
	subs.Resolve = installs.QueryFor(func() installs.Deps { return installDep }, livenodes.QueryFor(func() livenodes.Deps { return nodeDeps }))
	p.SetResolver(installs.ProjectorResolver(func() installs.Deps { return installDep }))
	records.SetPlacement(installs.Placement(func() installs.Deps { return installDep }))
	t.Cleanup(func() { records.SetPlacement(nil) })
	jobDeps = jobs.Deps{Projections: p, Bus: b, Engine: eng, Config: settings{jobs.Settings{MaxConcurrent: 4, MaxAttempts: 3, BackoffSeconds: 1, MaxBackoffSeconds: 1, DoneHours: 24}}}
	registry := connectors.NewRegistry(reg, srv.JS())
	registry.SetCheckEvery(50 * time.Millisecond)
	t.Cleanup(registry.Close)
	cx := connections.Connections{Deps: func() connections.Deps { return connDeps }}
	dispatcher := &connectors.Dispatcher{NC: srv.Conn(), Registry: registry, Connections: cx, Failed: cx.Failed, Timeout: 10 * time.Second}
	cxDeps = connectors.Deps{Registry: registry, Dispatcher: dispatcher}
	connDeps = connections.Deps{Projections: p, Bus: b, Registry: registry, Secrets: memSecrets{}, Dispatcher: dispatcher}
	nodesRunner := jobs.New(jobDeps, jobs.Options{Name: "nodes"})
	t.Cleanup(nodesRunner.Close)
	jobNodes = jobsnodes.Deps{Runner: nodesRunner, Store: p}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	svc := appimpl.New(appimpl.WithDeps(func() appimpl.Deps {
		return appimpl.Deps{Projections: p, DB: gdb, Bus: b, Subscriptions: subs, Registry: reg}
	}))
	tenant := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(features.LocalTenantID)}
	if err := nexus.Seed(tenant, p, svc, b); err != nil {
		t.Fatal(err)
	}
	if err := nexus.Seed(tenant, p, svc, b); err != nil {
		t.Fatalf("a second seed: %v", err)
	}
	// The app's roles are synced by a follower; then everyone is a Nexus user
	var userRole uint64
	until(t, "the app's roles", func() bool {
		roles, _ := pol.Roles()
		for id, r := range roles {
			if r.App == nexus.AppID && r.AppRole == "user" {
				userRole = id
			}
		}
		return userRole != 0
	})
	for _, u := range []uint64{ana, bo, cy} {
		if _, err := pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: u, RoleID: userRole, Resource: "tenant:1"}); err != nil {
			t.Fatal(err)
		}
	}
	runner := jobs.New(jobDeps, jobs.Options{Name: "a", Discover: 200 * time.Millisecond})
	t.Cleanup(runner.Close)
	if err := runner.Serve(features.LocalTenantID); err != nil {
		t.Fatal(err)
	}
	return &stack{t: t, reg: reg, bus: b, subs: subs, p: p, data: dataDeps, jobs: nodesRunner,
		srv: srv, dispatcher: dispatcher, connDeps: func() connections.Deps { return connDeps }, install: installDep, model: chat, pol: pol, gone: gone, more: more, mail: box, left: left, kb: kbBase}
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// asApp sends a Nexus command as the Nexus app (forge 68c-2: joins).
func (s *stack) asApp(command, target string, args any) bus.Result {
	raw, _ := json.Marshal(args)
	return s.bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: features.AppPrincipal(features.LocalTenantID, nexus.AppID)},
		ID: fmt.Sprintf("c%d", s.n.Add(1)), Type: "nexus." + command, Target: target, Args: raw})
}

// do sends a Nexus command as a user.
func (s *stack) do(as uint64, command, target string, args any) bus.Result {
	if args == nil {
		args = map[string]any{}
	}
	raw, _ := json.Marshal(args)
	return s.bus.Execute(bus.Request{ServiceArgs: user(as), ID: fmt.Sprintf("c%d", s.n.Add(1)), Type: "nexus." + command, Target: target, Args: raw})
}

func (s *stack) ok(as uint64, command, target string, args any) {
	s.t.Helper()
	if res := s.do(as, command, target, args); res.Common.Code >= 300 {
		s.t.Fatalf("%d %s %s: %s %+v", as, command, target, res.Common.Message, res.Problems)
	}
}

func (s *stack) refused(as uint64, command, target string, args any, want string) {
	s.t.Helper()
	res := s.do(as, command, target, args)
	if res.Common.Code < 300 {
		s.t.Fatalf("%d %s %s was not refused", as, command, target)
	}
	got := res.Common.Message
	for _, p := range res.Problems {
		got += " " + p.Message
	}
	if !strings.Contains(got, want) {
		s.t.Fatalf("%d %s %s: refused with %q, not %q", as, command, target, got, want)
	}
}

// query runs a Nexus query once as a user.
func (s *stack) query(as uint64, name string, params any) map[string]any {
	s.t.Helper()
	raw, _ := json.Marshal(params)
	v, _, fail := s.subs.Once(user(as), "nexus."+name, raw)
	if fail != nil {
		s.t.Fatalf("%s: %s", name, fail.Message)
	}
	b, _ := json.Marshal(v)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

func (s *stack) settle() {
	_ = s.p.Settle(context.Background(), features.LocalTenantID, "records.record")
}

func (s *stack) get(as uint64, entity, id string) data.Record {
	s.settle()
	r, _, err := data.Get(user(as), s.data, entity, id)
	if err != nil || len(r) == 0 {
		return nil
	}
	return r
}

func (s *stack) find(as uint64, entity string, where map[string]any) []data.Record {
	s.settle()
	w := map[string]json.RawMessage{}
	for k, v := range where {
		w[k], _ = json.Marshal(v)
	}
	res, err := data.Find(user(as), s.data, data.Query{Entity: entity, Where: w, Limit: 100})
	if err != nil {
		s.t.Fatal(err)
	}
	return res.Records
}

func str(r data.Record, field string) string {
	var v any
	_ = json.Unmarshal(r[field], &v)
	return fmt.Sprint(v)
}

func TestChannels(t *testing.T) {
	s := newStack(t)

	// Ana makes #design; Bo must join before posting
	s.ok(ana, "channel.create", "c1", map[string]any{"name": " Design ", "topic": "Mockups"})
	if r := s.get(bo, nexus.EntityChannel, "c1"); str(r, "name") != "design" {
		t.Fatalf("the channel as Bo sees it: %v", r)
	}
	s.refused(bo, "message.post", "m1", map[string]any{"channel": "c1", "text": "hi"}, "join the channel")
	s.ok(bo, "channel.join", "c1", nil)
	s.ok(bo, "channel.join", "c1", nil) // again: nothing changes
	s.ok(bo, "message.post", "m1", map[string]any{"channel": "c1", "text": "hi @ana", "mentions": []string{"7"}})
	s.ok(bo, "message.post", "m1", map[string]any{"channel": "c1", "text": "hi @ana", "mentions": []string{"7"}}) // a retry with a new command id
	if got := s.find(ana, nexus.EntityMessage, map[string]any{"channel": "c1"}); len(got) != 1 {
		t.Fatalf("one message posted twice made %d", len(got))
	}
	// A live subscription to the counts follows the next message
	counts := &sink{}
	{
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		args := user(ana)
		args.Ctx = ctx
		if fail := s.subs.Open(subscribe.OpenArgs{ServiceArgs: args, Query: "nexus.unread", Params: json.RawMessage(`{"channel":"c1"}`), Sink: counts}); fail != nil {
			t.Fatal(fail.Message)
		}
		until(t, "the counts' snapshot", func() bool { return counts.count() == 1 })
	}
	s.ok(ana, "message.post", "m2", map[string]any{"channel": "c1", "text": "welcome"})
	until(t, "the live counts", func() bool { return counts.count() == 2 })

	// The unread projector counts them; marking read follows
	until(t, "the channel's count", func() bool {
		c, _ := s.query(ana, "unread", map[string]any{"channel": "c1"})["count"].(float64)
		return c == 2
	})
	chans, _ := s.query(ana, "channels", map[string]any{})["channels"].([]any)
	if len(chans) != 1 || chans[0].(map[string]any)["name"] != "design" || chans[0].(map[string]any)["role"] != "admin" {
		t.Fatalf("Ana's channels: %v", chans)
	}
	s.ok(ana, "channel.markRead", "c1", map[string]any{"count": 2})
	if r := s.get(ana, nexus.EntityMember, "c1-7"); str(r, "seen") != "2" {
		t.Fatalf("Ana's membership after mark read: %v", r)
	}

	// Only the author edits or deletes
	s.refused(ana, "message.edit", "m1", map[string]any{"text": "changed"}, "only its author")
	s.ok(bo, "message.edit", "m1", map[string]any{"text": "hello @ana"})
	if r := s.get(ana, nexus.EntityMessage, "m1"); str(r, "text") != "hello @ana" || str(r, "edited") != "true" {
		t.Fatalf("edited: %v", r)
	} else if at, err := time.Parse(time.RFC3339, str(r, "editedAt")); err != nil || time.Since(at) > time.Minute {
		t.Fatalf("editedAt (forge 26l-1): %v %v", r["editedAt"], err)
	}
	s.ok(ana, "message.delete", "m2", nil)
	if r := s.get(bo, nexus.EntityMessage, "m2"); str(r, "deleted") != "true" || str(r, "text") != "" {
		t.Fatalf("deleted: %v", r)
	}

	// Reactions toggle
	s.ok(ana, "reaction.toggle", "m1", map[string]any{"emoji": "👍"})
	s.ok(ana, "reaction.toggle", "m1", map[string]any{"emoji": "🎉"})
	if r := s.get(bo, nexus.EntityReaction, "m1-7"); !strings.Contains(string(r["emoji"]), "🎉") || !strings.Contains(string(r["emoji"]), "👍") {
		t.Fatalf("reactions: %v", r)
	}
	s.ok(ana, "reaction.toggle", "m1", map[string]any{"emoji": "👍"})
	s.ok(ana, "reaction.toggle", "m1", map[string]any{"emoji": "🎉"})
	if r := s.get(bo, nexus.EntityReaction, "m1-7"); r != nil {
		t.Fatalf("reactions all taken back: %v", r)
	}

	// Ana was mentioned once
	until(t, "Ana's mention", func() bool {
		raw, _ := json.Marshal(map[string]any{})
		v, _, fail := s.subs.Once(user(ana), notifications.MineQuery, raw)
		if fail != nil {
			t.Fatal(fail.Message)
		}
		b, _ := json.Marshal(v)
		return strings.Contains(string(b), "You were mentioned in #design")
	})

	// Archived: no more posts or joins, and only the owner archives
	s.refused(bo, "channel.archive", "c1", nil, "owner")
	s.ok(ana, "channel.archive", "c1", nil)
	s.refused(bo, "message.post", "m3", map[string]any{"channel": "c1", "text": "late"}, "archived")
	s.refused(cy, "channel.join", "c1", nil, "archived")
}

func TestPrivateChannels(t *testing.T) {
	s := newStack(t)
	s.ok(ana, "channel.create", "p1", map[string]any{"name": "secret", "private": true})
	if r := s.get(ana, nexus.EntityChannel, "p1"); r == nil {
		t.Fatal("its owner cannot see the private channel")
	}
	if r := s.get(cy, nexus.EntityChannel, "p1"); r != nil {
		t.Fatalf("someone else sees a private channel: %v", r)
	}
	s.refused(cy, "channel.join", "p1", nil, "no channel")
	s.refused(cy, "channel.addMember", "p1", map[string]any{"user": "9"}, "no channel")

	// Ana adds Bo; the app gives Bo access
	s.ok(ana, "channel.addMember", "p1", map[string]any{"user": "8"})
	until(t, "Bo's access", func() bool { return s.get(bo, nexus.EntityChannel, "p1") != nil })
	s.ok(bo, "message.post", "pm1", map[string]any{"channel": "p1", "text": "only us, not @cy", "mentions": []string{"7", "9"}})
	if got := s.find(cy, nexus.EntityMessage, map[string]any{"channel": "p1"}); len(got) != 0 {
		t.Fatalf("an outsider reads a private channel: %v", got)
	}
	if c, _ := s.query(cy, "unread", map[string]any{"channel": "p1"})["count"].(float64); c != 0 {
		t.Fatalf("an outsider reads a private channel's count: %v", c)
	}
	until(t, "Ana's mention", func() bool {
		raw, _ := json.Marshal(map[string]any{})
		v, _, _ := s.subs.Once(user(ana), notifications.MineQuery, raw)
		b, _ := json.Marshal(v)
		return strings.Contains(string(b), "#secret")
	})
	time.Sleep(300 * time.Millisecond)
	raw, _ := json.Marshal(map[string]any{})
	v, _, _ := s.subs.Once(user(cy), notifications.MineQuery, raw)
	if b, _ := json.Marshal(v); strings.Contains(string(b), "secret") || strings.Contains(string(b), "only us") {
		t.Fatalf("an outsider was notified of a private message: %s", b)
	}

	// A membership an outsider makes for themselves gives no access
	raw, _ = json.Marshal(map[string]any{"entity": nexus.EntityMember, "values": map[string]any{"channel": "p1", "user": "9", "private": true}})
	_ = s.bus.Execute(bus.Request{ServiceArgs: user(cy), ID: "forged", Type: "record.create", Target: "p1-9", Args: raw})
	time.Sleep(500 * time.Millisecond)
	if r := s.get(cy, nexus.EntityChannel, "p1"); r != nil {
		t.Fatal("a forged membership gave access to a private channel")
	}

	// Leaving takes access away
	s.ok(bo, "channel.leave", "p1", nil)
	until(t, "Bo's access taken", func() bool { return s.get(bo, nexus.EntityChannel, "p1") == nil })

	// Direct conversations: one per pair, both members, private
	s.refused(ana, "dm.open", "dm-x", map[string]any{"user": "8"}, "dm-7-8")
	s.ok(ana, "dm.open", "dm-7-8", map[string]any{"user": "8"})
	s.ok(bo, "dm.open", "dm-7-8", map[string]any{"user": "7"})
	until(t, "Bo's direct conversation", func() bool { return s.get(bo, nexus.EntityChannel, "dm-7-8") != nil })
	s.ok(bo, "message.post", "d1", map[string]any{"channel": "dm-7-8", "text": "psst"})
	if r := s.get(cy, nexus.EntityMessage, "d1"); r != nil {
		t.Fatal("someone else reads a direct conversation")
	}
	s.refused(ana, "channel.addMember", "dm-7-8", map[string]any{"user": "9"}, "two people")
}

// The app as its document passes the blueprints-only check.
func TestDocument(t *testing.T) {
	s := newStack(t)
	d, err := nexus.Document()
	if err != nil {
		t.Fatal(err)
	}
	if problems := apps.CheckDocument(d, apps.DocumentEnvOf(s.reg)); len(problems) > 0 {
		t.Fatalf("%+v", problems)
	}
}

// sink keeps a live query's value.
type sink struct {
	mu    sync.Mutex
	value any
}

func (k *sink) Snapshot(v any, _ live.Position) { k.mu.Lock(); k.value = v; k.mu.Unlock() }
func (k *sink) Change(d live.Delta, _ live.Position) {
	k.mu.Lock()
	k.value = live.Apply(k.value, d)
	k.mu.Unlock()
}
func (k *sink) Failed(features.ServiceResponse) {}
func (k *sink) count() float64 {
	k.mu.Lock()
	defer k.mu.Unlock()
	raw, _ := json.Marshal(k.value)
	var v struct{ Count float64 }
	_ = json.Unmarshal(raw, &v)
	return v.Count
}

// tick runs an installed Nexus schedule trigger now, as its tick would.
func (s *stack) tick(trigger string) {
	s.t.Helper()
	ctx := context.Background()
	in, ok := installs.Running(ctx, s.p, features.LocalTenantID, nexus.AppID)
	if !ok {
		s.t.Fatal("nexus is not installed")
	}
	_, g, ok := in.Version.Trigger(trigger)
	if !ok {
		s.t.Fatalf("no trigger %s", trigger)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	inputs, _ := json.Marshal(map[string]any{"event": map[string]any{"time": now}, "time": now})
	if _, err := s.jobs.Enqueue(features.BackgroundArgs(ctx), jobs.Request{Graph: g.ID, Event: livenodes.OnSchedule, Trigger: trigger, App: nexus.AppID,
		Inputs: inputs, As: features.AppPrincipal(features.LocalTenantID, nexus.AppID).Ref()}); err != nil {
		s.t.Fatal(err)
	}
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
