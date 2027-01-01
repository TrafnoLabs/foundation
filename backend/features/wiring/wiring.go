// Package wiring is where a feature wires itself into the server, so that a
// new feature adds its own file here instead of editing a shared list in
// serve.go, the metadata test's registry or the forge tools' catalog (the
// user, 2026-11-27: parallel pull requests kept conflicting at the end of
// those lists).
//
// A feature's file (wiring/<feature>.go) registers it from init:
//
//	func init() {
//		Register(Feature{
//			Name: "calendar",
//			Contribute: func(reg *extensions.Registry, env *Env) error {
//				calendar.Contribute(reg)
//				return nil
//			},
//			Adapter: func(o *adapter.Options) { ... },
//		})
//	}
//
// Foundation's and forge's serve call ContributeAll after the built-in
// contributions and Adapters in connectorImpls; registries without a server
// (apps/tools' TestMetadata, forge's devtools catalog) call ContributeAll with
// an empty Env. A forge feature registers the same way from a forge package
// that forge's serve imports.
//
// Only contributions that do not depend on their order among other features
// belong here: a contribution that must come before or after a particular
// built-in one (conversationsettings, livetools) stays in serve.go.
package wiring

import (
	"context"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/connectors/oauth"
	"github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/hold"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/infra"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	kbtools "github.com/SgtFlame/foundation/backend/features/kb/tools"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/presence"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/logs/services/logsservice"
	"github.com/SgtFlame/foundation/backend/features/mailfront/wire"
	"github.com/SgtFlame/foundation/backend/features/mailservice"
	"github.com/SgtFlame/foundation/backend/features/mailstore"
	"github.com/SgtFlame/foundation/backend/features/monitoring/figures"
	"github.com/SgtFlame/foundation/backend/features/reader"
	recordsdata "github.com/SgtFlame/foundation/backend/features/records/data"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/services"
	"github.com/SgtFlame/foundation/backend/features/usage"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Feature is one feature's wiring.
type Feature struct {
	// Name identifies the feature; features are contributed in name order.
	Name string
	// Contribute registers the feature's contributions. Read env only inside
	// the functions handed to contributions (late-bound): serve fills it in
	// after the registry is built, and registries without a server leave it
	// empty.
	Contribute func(reg *extensions.Registry, env *Env) error
	// Adapter adds the connector types, contracts and implementations that
	// the server's in-process adapter serves for the feature (optional).
	Adapter func(o *adapter.Options)
	// Services creates the feature's services through env.Services() once
	// serve has made the services they call (optional), so a process whose
	// set runs one serves it from the start (forge 40c: parse).
	Services func(env *Env)
	// Start starts the feature's background work once the server's
	// services are made (optional; forge 35a-2): serve calls StartAll. It
	// must not block, and stops when ctx ends.
	Start func(ctx context.Context, env *Env) error
	// Seed runs once the server's live core and services are up, before
	// it serves requests (optional): seeding a library app, for one. It
	// must be idempotent, since every process runs it at every start
	// (forge 30c; serve calls SeedAll).
	Seed func(ctx context.Context, s Started) error
	// SeedTenant seeds one tenant (optional), such as with a library app
	// every tenant has: at each start for every tenant but the global one,
	// before Seed, and for a tenant created later when it is created. It
	// must be idempotent, as Seed. One tenant's failure is logged and
	// leaves the others and the server running.
	SeedTenant func(ctx context.Context, s Started, tenant uint64) error
	// Routes adds the feature's public routes, outside /api/v1 and its
	// session (optional; forge 45b: the public forms at /f/). serve calls
	// RoutesAll on the root router once the services are made.
	Routes func(router gin.IRouter, env *Env)
}

// Started is what a feature's Seed may use.
type Started struct {
	Store   live.Store
	Apps    appservice.Service
	Bus     *bus.Bus
	Tenants func() ([]uint64, error)
	// Changed tells, until ctx ends, that the tenants may have changed; nil
	// where tenants created later are not followed.
	Changed func(ctx context.Context) (<-chan struct{}, error)
}

// Env is what a feature's contributions may read from the server. Its fields
// point at serve's own variables, so they hold their values once serve has
// set them; every accessor is safe on an empty Env.
type Env struct {
	// reader is the EPUB reader the features with books share (books).
	reader struct {
		once  sync.Once
		books *reader.Server
	}
	ConnectorDeps  *connectors.Deps
	ConnectionDeps *connections.Deps
	// Files is the record files store, set once it is made (files a node
	// reads, such as an uploaded .ics or transcript).
	Files *recordsfiles.Files
	// Locator hands out services as the process's set has them (forge 40c:
	// a feature's own service, parseproxy.Use)
	Locator *services.Locator
	// Records is the records' deps, set once the projections and bus are
	// made (features that read or write records as the service principal).
	Records *recordsdata.Deps
	// Images is the AI image provider, usage-recorded (forge 35f-7), set
	// once the AI provider is made.
	Images *providers.Images
	// Sounds is the AI provider that listens to sound, usage-recorded (forge
	// 63c-5b), set once the AI provider is made.
	Sounds *providers.Listener
	// Embeddings tells what texts mean (forge 81a-8), once it is made.
	Embeddings func() embedservice.Service
	// Usage is the usage recorder, set once it is made (forge 62k-2:
	// enrichment providers count their lookups).
	Usage **usage.Recorder
	// KB is the knowledge base's root and services (forge 35a-2), set once
	// they are made.
	KB *kbtools.Deps
	// FileEvents is the Volumes' file events (forge 35a-2), set once made.
	FileEvents *volumeservice.FileEvents
	// Mirrors writes the mirrored Volumes (forge 24e), set once the file
	// events exist; nil without a knowledge base.
	Mirrors *volumeservice.Mirrors
	// JetStreamFor is a tenant's JetStream (the projections'), set once
	// the projections are made (forge 45b: public forms' rate limits).
	JetStreamFor func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	// Chronicle gives the Chronicle service (forge 81b-1: the writing app
	// reads story bibles), and ChronicleChanges tells that one changed.
	Chronicle        func() chronicleservice.Service
	ChronicleChanges *chronicle.Changes
	// Config reads settings as a principal sees them (config.Read), set
	// once the config service is made (forge 45b-2b: public forms' branding
	// and Turnstile key).
	Config config.Reader
	// ConfigChanges tells that settings changed (forge 250b-1: a tenant
	// given AI credits is treated as one that set a key).
	ConfigChanges *config.Changes
	// OAuth is OAuth sign-in's deps (forge 66d-4a: a hand-off sign-in from
	// a review page), set once the connections' deps are.
	OAuth *oauth.Deps
	// Identity is the application database, token signer and services
	// JetStream (forge 68b-1: guests' sign-in), set once they are made.
	Identity *Identity
	// Storage is where the server keeps what tenants have (forge 88k-10:
	// removing a deleted tenant), set once the projections are made.
	Storage *removal.Stores
	// Forget lets go of a removed tenant's streams and followers in this
	// process (project.Projections.Forget), set with Storage.
	Forget func(tenant uint64)
	// Subscriptions opens queries (forge 68d-2: guest.home runs each
	// tenant's queries as the guest), set once they are made.
	Subscriptions *subscribe.Subscriptions
	// FireTrigger runs an app's scheduled trigger soon (jobs.Runner.Fire;
	// forge 88e), set once the job runner is made.
	FireTrigger func(args foundation.ServiceArgs, app, trigger string) error
	// Outbox makes sure an area's outbox is followed before a Go command
	// there enqueues a job (jobs.Runner.Outbox; forge 170k-5), set once
	// the job runner is made.
	Outbox func(args foundation.ServiceArgs, area live.Area) error
	// Here tells whether anybody is present in an object (forge 393g-2: a
	// game's page), set once presence is made.
	Here func(ctx context.Context, tenant uint64, object string) bool
	// Presence shows who is in an object (forge 393i: the Game Builder in a
	// game), set once it is made.
	Presence *presence.Presence
	// Work tells whether a restored server's work is held (forge 23d-7d);
	// nil holds nothing. A feature whose Start does work of its own, not
	// through a job, waits for it (Work.Wait) or skips while Work.Held.
	Work *hold.Hold
	// Control is the control account's JetStream (forge 72b-1), set where
	// the process has a part in the control plane.
	Control jetstream.JetStream
	// Infra is what the infrastructure configuration is changed and planned
	// with (forge 23g-2: opening a forwarded port), filled once its parts
	// are made.
	Infra *infra.Deps
	// MailIMAP is a session with a mailbox on Axiom's servers that needs no
	// password, and MailSubmit sends what its person's mail program handed
	// over (forge 23h), both of Forge's mail types; nil where there are none.
	MailIMAP   func(ctx context.Context, tenant uint64, account string) (net.Conn, error)
	MailSubmit func(ctx context.Context, tenant uint64, mailbox string, e wire.Envelope, raw []byte) error
	mailFront  *mailservice.Front
	mailStore  *mailstore.Store
	mailOnce   sync.Once
	// Figures reads the store of figures (forge 72c-1), set where the
	// process knows one.
	Figures *figures.Store
	// Engine runs graphs (forge 82g-2: proposing a theme), set once it is
	// made.
	Engine *engine.Engine
	// Conversations gives the chat's service (forge 74e-2: the shop helper
	// holds a listing against what the person said), set once it is made.
	Conversations func() conversationservice.Service
	// Logs is where the deployment's logs are read (forge 72d-1); nil, or
	// one that names nothing, where they are not stored.
	Logs func() logging.Target
	// LogReader searches the logs as whoever asks may (forge 72c-2).
	LogReader func() logsservice.Service
}

// OAuthDeps is OAuth sign-in's deps, or empty ones.
func (e *Env) OAuthDeps() oauth.Deps {
	if e == nil || e.OAuth == nil {
		return oauth.Deps{}
	}
	return *e.OAuth
}

// Knowledge is the knowledge base's root and services, or empty ones.
func (e *Env) Knowledge() kbtools.Deps {
	if e == nil || e.KB == nil {
		return kbtools.Deps{}
	}
	return *e.KB
}

// VolumeFiles is the Volumes' file events, or nil before they are made.
func (e *Env) VolumeFiles() volumeservice.FileEvents {
	if e == nil || e.FileEvents == nil {
		return nil
	}
	return *e.FileEvents
}

// VolumeMirrors is the mirrored Volumes' writer, or nil before it is made.
func (e *Env) VolumeMirrors() *volumeservice.Mirrors {
	if e == nil || e.Mirrors == nil || e.Mirrors.Root == "" {
		return nil
	}
	return e.Mirrors
}

// Services is the locator, or nil (every service real, in process).
func (e *Env) Services() *services.Locator {
	if e == nil {
		return nil
	}
	return e.Locator
}

// RecordDeps is the records' deps, or empty ones.
func (e *Env) RecordDeps() recordsdata.Deps {
	if e == nil || e.Records == nil {
		return recordsdata.Deps{}
	}
	return *e.Records
}

// Connectors is the connectors' deps, or empty ones.
func (e *Env) Connectors() connectors.Deps {
	if e == nil || e.ConnectorDeps == nil {
		return connectors.Deps{}
	}
	return *e.ConnectorDeps
}

// Connections is the connections' deps, or empty ones.
func (e *Env) Connections() connections.Deps {
	if e == nil || e.ConnectionDeps == nil {
		return connections.Deps{}
	}
	return *e.ConnectionDeps
}

// RecordFiles is the record files store, or nil before it is made.
func (e *Env) RecordFiles() recordsfiles.Files {
	if e == nil || e.Files == nil {
		return nil
	}
	return *e.Files
}

// ImageProvider is the AI image provider, or nil before it is made.
func (e *Env) ImageProvider() providers.Images {
	if e == nil || e.Images == nil {
		return nil
	}
	return *e.Images
}

// SoundListener is the AI provider that listens to sound, or nil before it is
// made.
func (e *Env) SoundListener() providers.Listener {
	if e == nil || e.Sounds == nil {
		return nil
	}
	return *e.Sounds
}

// Recorder is the usage recorder, or nil before it is made.
func (e *Env) Recorder() *usage.Recorder {
	if e == nil || e.Usage == nil {
		return nil
	}
	return *e.Usage
}

// Executable is this binary's path, for features that parse in a child
// process of it; "" when it cannot be found.
func (e *Env) Executable() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return exe
}

var (
	mu       sync.Mutex
	features []Feature
)

// Register adds a feature; call it from init in the feature's own file. A
// second feature with the same name panics.
func Register(f Feature) {
	mu.Lock()
	defer mu.Unlock()
	if f.Name == "" {
		panic("wiring: a feature needs a name")
	}
	for _, g := range features {
		if g.Name == f.Name {
			panic("wiring: feature " + f.Name + " registered twice")
		}
	}
	features = append(features, f)
}

// Features is every registered feature, in name order.
func Features() []Feature {
	mu.Lock()
	defer mu.Unlock()
	out := slices.Clone(features)
	slices.SortFunc(out, func(a, b Feature) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// ContributeAll contributes every registered feature, in name order.
func ContributeAll(reg *extensions.Registry, env *Env) error {
	if env == nil {
		env = &Env{}
	}
	for _, f := range Features() {
		if f.Contribute == nil {
			continue
		}
		if err := f.Contribute(reg, env); err != nil {
			return err
		}
	}
	return nil
}

// ServicesAll creates every registered feature's services, in name order.
func ServicesAll(env *Env) {
	for _, f := range Features() {
		if f.Services != nil {
			f.Services(env)
		}
	}
}

// StartAll starts every registered feature's background work, in name
// order, once serve has made its services.
func StartAll(ctx context.Context, env *Env) error {
	if env == nil {
		env = &Env{}
	}
	for _, f := range Features() {
		if f.Start == nil {
			continue
		}
		if err := f.Start(ctx, env); err != nil {
			return err
		}
	}
	return nil
}

// Adapters adds every registered feature's in-process adapter types to o.
func Adapters(o *adapter.Options) {
	for _, f := range Features() {
		if f.Adapter != nil {
			f.Adapter(o)
		}
	}
}

// SeedAll runs every registered feature's SeedTenant for each tenant and
// its Seed, in name order, then seeds the tenants created later as they
// are, until ctx ends.
func SeedAll(ctx context.Context, s Started) error {
	var changed <-chan struct{}
	if s.Changed != nil {
		c, err := s.Changed(ctx) // before the tenants are read, so none is missed
		if err != nil {
			return err
		}
		changed = c
	}
	ids, err := s.Tenants()
	if err != nil {
		return err
	}
	seeded := map[uint64]bool{foundation.GlobalTenantID: true}
	failed := map[uint64]bool{}
	for _, f := range Features() {
		if f.SeedTenant != nil {
			for _, t := range ids {
				if !seeded[t] && !seedTenant(ctx, f, s, t) {
					failed[t] = true
				}
			}
		}
		if f.Seed != nil {
			if err := f.Seed(ctx, s); err != nil {
				return err
			}
		}
	}
	if changed == nil {
		return nil
	}
	for _, t := range ids {
		seeded[t] = !failed[t]
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-changed:
				if !ok {
					return
				}
			}
			ids, err := s.Tenants()
			if err != nil {
				logging.In("wiring").Error(ctx, err, "cannot read the tenants to seed the new ones")
				continue
			}
			for _, t := range ids {
				if seeded[t] {
					continue
				}
				done := true
				for _, f := range Features() {
					if f.SeedTenant != nil && !seedTenant(ctx, f, s, t) {
						done = false // tried again at the next change
					}
				}
				seeded[t] = done
			}
		}
	}()
	return nil
}

func seedTenant(ctx context.Context, f Feature, s Started, tenant uint64) bool {
	if err := f.SeedTenant(ctx, s, tenant); err != nil {
		if ctx.Err() == nil {
			logging.In(f.Name).Error(ctx, err, "cannot seed tenant %d", tenant)
		}
		return false
	}
	return true
}

// GrantChanges is Started.Changed over the announcement authz makes of
// every change of grants, which creating a tenant is (its creator becomes
// its Owner; identity.Changed).
func GrantChanges(nc *nats.Conn) func(ctx context.Context) (<-chan struct{}, error) {
	return func(ctx context.Context) (<-chan struct{}, error) {
		out := make(chan struct{}, 1)
		sub, err := nc.Subscribe(authz.ChangedSubject, func(*nats.Msg) {
			select {
			case out <- struct{}{}:
			default:
			}
		})
		if err != nil {
			return nil, logging.In("wiring").Wrap(err)
		}
		context.AfterFunc(ctx, func() { _ = sub.Unsubscribe() })
		return out, nil
	}
}

// RoutesAll adds every feature's public routes to router, in name order.
// None of them answers for a deleted tenant (notClosed), and those of a trial
// say so (onTrial).
func RoutesAll(router gin.IRouter, env *Env) {
	router = public(router)
	for _, f := range Features() {
		if f.Routes != nil {
			f.Routes(router, env)
		}
	}
}

// public is router with what every public route goes through. It is still the
// whole server to a feature that asks for it as an http.Handler, as /mcp does
// to work within the process: a gin group alone is not (forge 099-166).
func public(router gin.IRouter) gin.IRouter {
	group := router.Group("", notClosed, onTrial)
	if h, ok := router.(http.Handler); ok {
		return struct {
			gin.IRouter
			http.Handler
		}{group, h}
	}
	return group
}
