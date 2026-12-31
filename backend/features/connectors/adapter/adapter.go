// Package adapter is the connector adapter runtime (forge 07b,
// documentation/Connectors.md): a process component that serves connector
// types on the connector bus. It answers their call requests in a queue
// group per type, opens and keeps their sessions, and announces what it
// serves in KV cx_adapters. The same code runs in the server's process,
// on its own NATS connection, and in an external binary connected to the
// same NATS cluster, so a type moves between them without change.
package adapter

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/metrics"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nuid"
)

var log = logging.In("connectors").Tags("adapter")

// Connection is what a session is opened with: the connection, its type
// and its settings, secrets included (07c resolves them; an adapter never
// logs or sends them). A type that needs no connection gets an empty one.
type Connection struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Tenant   uint64          `json:"tenant,string"`
	Settings json.RawMessage `json:"-"` // never marshalled
	revision string          // what the settings and secrets were when they were read
}

// Context is what a type's code sees of a call or a session: the
// caller's ServiceArgs (principal, Meta, trace) and a logger that never
// logs settings. Everything it gives reaches JetStream over the adapter's
// own NATS connection, so it works the same in an external process.
type Context struct {
	context.Context
	Args       features.ServiceArgs
	CallID     string
	Contract   string // id@version
	Operation  string
	Key        string // the call's idempotency key
	Connection string // the call's connection, "" for none
	// Since is the event source's initial window, for a Watch with no
	// cursor yet (07c); zero for none.
	Since time.Time
	// Files are file ids the dispatcher vouches the caller may use though
	// it did not upload them (forge 07n question 3); see Vouched.
	Files    []string
	Log      logging.Builder
	books    connectors.Books
	accepted *bool
	revision string // the connection's, as the caller saw it
}

// Accepted writes the call's result to the ledger the moment the outside
// service accepted the request, for an operation with an idempotency key
// (07c): a retry, in any process, then returns it without a request. The
// runtime writes it after a successful call if the type did not.
func (c Context) Accepted(result json.RawMessage) error {
	if c.Key == "" || c.books == nil {
		return nil
	}
	if c.accepted != nil {
		*c.accepted = true
	}
	return c.books.LedgerPut(c, c.Tenant(), c.Connection, c.Operation, c.Key, connectors.LedgerEntry{Result: result, CallID: c.CallID})
}

// Began notes that work with the call's key begins and gives when it
// first did: now for a first try, the first try's time for a retry, in
// any process (forge 393e). Call it before asking the service to make
// something that cannot be found by the key again; a call without a key
// begins now.
func (c Context) Began() (time.Time, error) {
	if c.Key == "" || c.books == nil {
		return time.Now().UTC(), nil
	}
	return c.books.LedgerBegin(c, c.Tenant(), c.Connection, c.Operation, c.Key)
}

// WithBooks is c keeping its books in b, for a type's own tests.
func (c Context) WithBooks(b connectors.Books) Context {
	c.books = b
	return c
}

// Vouched reports whether the dispatcher vouched that the caller may use
// the file: one held by a record the caller may read, named by the
// reference's heldBy (forge 07n question 3).
func (c Context) Vouched(file string) bool { return file != "" && slices.Contains(c.Files, file) }

// Tenant is the call's tenant.
func (c Context) Tenant() uint64 { return c.Args.Principal.TenantID }

// PutDiscovered stores the contract a connection discovered (75c).
func (c Context) PutDiscovered(connection string, contract connectors.Contract) (connectors.Discovered, error) {
	if c.books == nil {
		return connectors.Discovered{}, connectors.Errorf(connectors.CodeUnavailable, "discovery is not kept here")
	}
	return c.books.PutDiscovered(c, c.Tenant(), connection, contract)
}

// Impl is a type's implementation.
type Impl struct {
	Type string
	// Open opens a session on a connection; the runtime keeps it until the
	// connection changes or the adapter stops.
	Open func(ctx Context, conn Connection) (Session, error)
	// Receive, for a type with Receives, verifies a callback and turns it
	// into events: the runtime answers cx.receive with it (26b-1).
	Receive Receiver
	// Challenge, for a service that checks a hook's URL before it pushes
	// to it (Microsoft Graph's validationToken), answers that check
	// (forge 28k); nil when the type has none.
	Challenge Challenger
	// Register registers the hook URL with the service (26b-2): the
	// runtime answers cx.register with it.
	Register Registrar
	// Link, for a type with a Link, signs a person in on a page the service
	// makes (forge 83b-1): the runtime answers cx.link with it.
	Link Linker
	// Claim, for a type whose link has a Code (forge 83b-3), trades the
	// code its person brought for the token that is kept: the token, and
	// the account in words a person knows. A code may work only once, so
	// whatever fails after the trade must still give the token.
	Claim func(ctx Context, conn Connection, code string) (token, account string, err error)
}

// Session is an open connection to the outside service.
type Session interface {
	// Call runs one operation. A *connectors.Error is replied as it is;
	// any other error is unavailable.
	Call(ctx Context, op string, args json.RawMessage) (json.RawMessage, error)
	Close() error
}

// Event is a connector event, as Watch emits it and Receive returns it.
type Event struct {
	Contract string          `json:"contract"` // id@version
	Name     string          `json:"name"`
	ID       string          `json:"id"` // from the event's id fields
	Payload  json.RawMessage `json:"payload"`
	At       time.Time       `json:"at"`
	// Cursor is where the source resumes after this event, opaque to
	// Foundation; stored once the event is in CX_<tenant> (07c).
	Cursor json.RawMessage `json:"cursor,omitempty"`
}

// Watcher is optional, for a session whose contracts declare watched
// events (07c runs it under a lease, with a cursor).
type Watcher interface {
	Watch(ctx Context, cursor json.RawMessage, emit func(Event) error) error
}

// Describer is optional, for a type that discovers its contract (75c,
// 75e): called when the connection opens and when the service says its
// list changed.
type Describer interface {
	Describe(ctx Context) (connectors.Contract, error)
}

// Receiver verifies a callback with the connection's secret and turns it
// into events (26b). An error refuses it (4xx); the runtime publishes the
// events, then replies 2xx.
type Receiver interface {
	Receive(ctx Context, conn Connection, cb Callback) ([]Event, error)
}

// Replier is optional, for a Receiver whose service acts on what its
// callback is answered with, such as a phone carrier asking what to do with
// a call (forge 63c-6a). It is asked once Receive has accepted the callback
// and its events are published; nil answers a plain "ok".
type Replier interface {
	Reply(ctx Context, conn Connection, cb Callback) *Answer
}

// Registrar registers the hook URL with the service itself (26b-2), for
// the events triggers listen to (their subscription names). Register and
// Update give the registration and the signing secret the service chose
// ("" when the connection's settings hold one); Foundation keeps both as
// the connection's hook secret and gives the secret back in the resolved
// settings as hookSecret. Register may be asked again for a connection
// whose registration was lost, so it should find and reuse one for the
// same URL.
type Registrar interface {
	Register(ctx Context, conn Connection, url string, events []string) (Registration, string, error)
	Update(ctx Context, conn Connection, reg Registration, url string, events []string) (Registration, string, error)
	Unregister(ctx Context, conn Connection, reg Registration) error
}

// Registration is what a Registrar keeps of a registered hook.
type Registration = connectors.HookRegistration

// Challenger answers a service's check that a hook URL is meant for it
// (forge 28k), such as Microsoft Graph's POST with ?validationToken=,
// which must be echoed as text/plain before the subscription is made. It
// is asked first, before the connection is resolved, and ok false passes
// the callback on to Receive. A check carries no signature, so the answer
// must give nothing away but what the caller sent.
type Challenger interface {
	Challenge(cb Callback) (Answer, bool)
}

// Answer is the body a hook replies with in place of its plain "ok".
type Answer struct {
	ContentType string `json:"contentType"` // text/plain, or text/xml from a Replier
	Body        string `json:"body"`
}

// MaxAnswer caps an answer's body.
const MaxAnswer = 4096

// Callback is one HTTP request a service pushed to a hook.
type Callback struct {
	Method     string      `json:"method"`
	Path       string      `json:"path"`
	Query      string      `json:"query,omitempty"` // the raw query string
	Header     http.Header `json:"header"`
	Body       []byte      `json:"body"`
	ReceivedAt time.Time   `json:"receivedAt"`
}

// Surface is an inbound surface (75a): it listens on an outside endpoint
// and calls the gateway on the bus, never Axiom's code in memory.
type Surface struct {
	ID     string // mcp.server, http.tools
	Meta   connectors.Meta
	Listen func(ctx context.Context, gw Gateway) error // returns when ctx ends
}

// Credential is who a surface's caller is (a client key, 75a).
type Credential struct {
	Kind  string `json:"kind"`
	Token string `json:"-"`
}

// Gateway is the bus client a surface uses, implemented over cx.in (75a).
type Gateway interface {
	Request(ctx context.Context, cred Credential, exposure, method string, body json.RawMessage) (json.RawMessage, error)
	Notify(ctx context.Context, session string, fn func(json.RawMessage)) (stop func(), err error)
}

// noGateway is the gateway until 75a: every request is not supported, and
// nothing is sent on cx.in.
type noGateway struct{}

func (noGateway) Request(context.Context, Credential, string, string, json.RawMessage) (json.RawMessage, error) {
	return nil, connectors.Errorf(connectors.CodeNotSupported, "the gateway is not built yet")
}

func (noGateway) Notify(context.Context, string, func(json.RawMessage)) (func(), error) {
	return nil, connectors.Errorf(connectors.CodeNotSupported, "the gateway is not built yet")
}

// Options are what an adapter serves.
type Options struct {
	// Name names the adapter in its announcements (forge, mail-adapter).
	Name string
	// Types are the metadata of the types it serves, and Contracts the
	// contracts they name (announced with them).
	Types     []connectors.Type
	Contracts []connectors.Contract
	Impls     []Impl
	Surfaces  []Surface
	// Tenants it serves; every tenant when empty.
	Tenants []uint64
	// Resolve gives a connection's settings to open a session; without it
	// the adapter asks Foundation on cx.resolve (07c), which answers only
	// for a connection of a type it serves.
	Resolve func(ctx context.Context, tenant uint64, typ, connection string) (Connection, error)
	// Books keep the announcements, ledger, locks, leases, cursors and
	// events (forge 21e-1): connectorsservice.Remote for an adapter
	// without a JetStream handle; without it, the cx_* buckets through
	// nc's JetStream.
	Books connectors.Books
	// IdleTimeout is how long an unused session stays open (5m).
	IdleTimeout time.Duration
	// LeaseEvery is how often an instance refreshes its leases and looks
	// for sources to take (5s, a third of the lease's life); tests shorten
	// it with connectors.LeaseTTL.
	LeaseEvery time.Duration
	// Host names this process in its leases (the host name when empty).
	Host string
	// AnnounceEvery is how often this instance's heartbeat is written (5s),
	// and TTL how long its types stay online without one (three times that).
	AnnounceEvery time.Duration
	TTL           time.Duration
	// MaxConcurrent is how many calls run at once (64).
	MaxConcurrent int
}

// Serve serves opts on nc until ctx ends, then stops taking calls, drops
// its announcements and closes its sessions. It returns at once when the
// options are wrong.
func Serve(ctx context.Context, nc *nats.Conn, opts Options) error {
	s, err := newServer(nc, opts)
	if err != nil {
		return err
	}
	return s.run(ctx)
}

type server struct {
	nc       *nats.Conn
	books    connectors.Books
	o        Options
	instance string
	impls    map[string]Impl
	types    map[string]connectors.Type
	refs     map[string]connectors.Contract
	sem      chan struct{}
	wg       sync.WaitGroup

	mu       sync.Mutex
	sessions map[string]*entry // tenant/type/connection
	sources  *sourcesRun       // nil when no type has watched events
}

type entry struct {
	mu   sync.Mutex
	sess Session
	used atomic.Int64 // unix nanoseconds of the last call
	busy atomic.Int32 // calls running
	// expires is when the access token the session was opened with
	// expires (unix nanoseconds, 0 for none; forge 28j).
	expires atomic.Int64
	// revision is what the connection's settings and secrets were when the
	// session was opened (forge 099-101).
	revision atomic.Value
}

// outdated tells whether the connection was changed since the session was
// opened, by the revision a call carries.
func (e *entry) outdated(now string) bool {
	was, _ := e.revision.Load().(string)
	return now != "" && was != "" && was != now
}

// TokenMargin is how long before its access token expires a session is
// opened again, so resolving refreshes the token (forge 28j): within the
// five minutes before expiry in which Foundation refreshes it.
var TokenMargin = 4 * time.Minute

// expiring tells whether the session's access token is about to expire.
func (e *entry) expiring() bool {
	at := e.expires.Load()
	return at != 0 && time.Until(time.Unix(0, at)) < TokenMargin
}

// retire closes a replaced entry's session once its calls are done.
func retire(e *entry) {
	go func() {
		time.Sleep(time.Second) // a call that took the entry just before
		for e.busy.Load() > 0 {
			time.Sleep(100 * time.Millisecond)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.sess != nil {
			_ = e.sess.Close()
		}
	}()
}

// tokenExpiry is the expiresAt an OAuth connection's settings carry.
func tokenExpiry(settings json.RawMessage) time.Time {
	var st struct {
		ExpiresAt string `json:"expiresAt"`
	}
	_ = json.Unmarshal(settings, &st)
	t, _ := time.Parse(time.RFC3339, st.ExpiresAt)
	return t
}

func newServer(nc *nats.Conn, o Options) (*server, error) {
	if o.Name == "" {
		o.Name = "adapter"
	}
	if o.AnnounceEvery <= 0 {
		o.AnnounceEvery = 5 * time.Second
	}
	if o.TTL <= 0 {
		o.TTL = 3 * o.AnnounceEvery
	}
	if o.MaxConcurrent <= 0 {
		o.MaxConcurrent = 64
	}
	if o.IdleTimeout <= 0 {
		o.IdleTimeout = 5 * time.Minute
	}
	if o.LeaseEvery <= 0 {
		o.LeaseEvery = connectors.LeaseTTL / 3
	}
	if o.Host == "" {
		o.Host, _ = os.Hostname()
	}
	books := o.Books
	if books == nil {
		var err error
		if books, err = connectors.BooksOn(nc); err != nil {
			return nil, err
		}
	}
	s := &server{nc: nc, books: books, o: o, instance: nuid.Next(), impls: map[string]Impl{}, types: map[string]connectors.Type{},
		refs: map[string]connectors.Contract{}, sem: make(chan struct{}, o.MaxConcurrent), sessions: map[string]*entry{}}
	for _, c := range o.Contracts {
		s.refs[c.Ref()] = c
	}
	for _, t := range o.Types {
		if t.Source == "" {
			t.Source = connectors.SourceBuiltin
		}
		s.types[t.ID] = t
	}
	for _, im := range o.Impls {
		if _, ok := s.types[im.Type]; !ok {
			return nil, fmt.Errorf("adapter %s implements %s, which its options do not describe", o.Name, im.Type)
		}
		if im.Open == nil {
			return nil, fmt.Errorf("adapter %s: %s has no Open", o.Name, im.Type)
		}
		s.impls[im.Type] = im
	}
	for id := range s.types {
		if _, ok := s.impls[id]; !ok {
			return nil, fmt.Errorf("adapter %s describes %s but does not implement it", o.Name, id)
		}
	}
	return s, nil
}

func (s *server) run(ctx context.Context) error {
	var subs []*nats.Subscription
	for id := range s.impls {
		subjects := []string{connectors.CallSubjects(id)}
		if len(s.o.Tenants) > 0 {
			subjects = nil
			for _, t := range s.o.Tenants {
				subjects = append(subjects, connectors.TenantCallSubjects(t, id))
			}
		}
		for _, subj := range subjects {
			sub, err := s.nc.QueueSubscribe(subj, connectors.CallQueue(id), s.receive)
			if err != nil {
				s.unsubscribe(subs)
				return err
			}
			subs = append(subs, sub)
		}
	}
	// Callbacks hooks received (26b-1), in the type's queue group too
	for id, subjects := range s.receiveSubjects() {
		for _, subj := range subjects {
			sub, err := s.nc.QueueSubscribe(subj, connectors.CallQueue(id), s.receiveCallback)
			if err != nil {
				s.unsubscribe(subs)
				return err
			}
			subs = append(subs, sub)
		}
	}
	// Registering hooks with services (26b-2)
	for id, subjects := range s.registerSubjects() {
		for _, subj := range subjects {
			sub, err := s.nc.QueueSubscribe(subj, connectors.CallQueue(id), s.registerHook)
			if err != nil {
				s.unsubscribe(subs)
				return err
			}
			subs = append(subs, sub)
		}
	}
	// Signing in on a page of the service (forge 83b-1)
	for id, subjects := range s.linkSubjects() {
		for _, subj := range subjects {
			sub, err := s.nc.QueueSubscribe(subj, connectors.CallQueue(id), s.link)
			if err != nil {
				s.unsubscribe(subs)
				return err
			}
			subs = append(subs, sub)
		}
	}
	changed, err := s.nc.Subscribe(connectors.ChangedSubjects, func(m *nats.Msg) {
		parts := strings.Split(m.Subject, ".")
		if len(parts) == 4 {
			s.drop(parts[2], parts[3])
		}
	})
	if err != nil {
		s.unsubscribe(subs)
		return err
	}
	subs = append(subs, changed)
	if s.watches() {
		s.sources = newSources(s)
		fetch, err := s.nc.Subscribe(connectors.FetchSubjects, s.sources.fetch)
		if err != nil {
			s.unsubscribe(subs)
			return err
		}
		subs = append(subs, fetch)
	}
	if err := s.nc.Flush(); err != nil {
		s.unsubscribe(subs)
		return err
	}
	// Surfaces listen with a gateway that refuses every request until 75a
	surfaces, stopSurfaces := context.WithCancel(ctx)
	for _, sf := range s.o.Surfaces {
		if sf.Listen == nil {
			continue
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			if err := sf.Listen(surfaces, noGateway{}); err != nil && surfaces.Err() == nil {
				log.Error(ctx, err, "surface %s stopped", sf.ID)
			}
		}()
	}
	// Every type once, then only a heartbeat for them all; the types again
	// before the bucket drops them, or when one could not be written
	announced := time.Now()
	written := s.announce(ctx, s.announcements())
	// Event sources: this instance contends for the leases of its types'
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.runSources(surfaces)
	}()
	tick := time.NewTicker(s.o.AnnounceEvery)
	defer tick.Stop()
	idle := time.NewTicker(min(s.o.IdleTimeout/2, time.Minute))
	defer idle.Stop()
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case <-tick.C:
			if !written || time.Since(announced) >= connectors.ReannounceEvery {
				announced, written = time.Now(), s.announce(ctx, s.announcements())
			}
			s.announce(ctx, []connectors.Announcement{s.heartbeat()})
		case <-idle.C:
			s.closeIdle()
		}
	}
	stopSurfaces()
	s.unsubscribe(subs)
	s.wg.Wait()
	// Gone at once rather than when the announcements expire
	bg, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, a := range append(s.announcements(), s.heartbeat()) {
		_ = s.books.Withdraw(bg, a.Key())
	}
	s.mu.Lock()
	for k, e := range s.sessions {
		if e.sess != nil {
			_ = e.sess.Close()
		}
		delete(s.sessions, k)
	}
	s.mu.Unlock()
	return nil
}

func (s *server) unsubscribe(subs []*nats.Subscription) {
	for _, sub := range subs {
		_ = sub.Unsubscribe()
	}
}

// announcements are this instance's: one per type, one per surface.
func (s *server) announcements() []connectors.Announcement {
	now := time.Now().UTC()
	var out []connectors.Announcement
	for _, t := range s.types {
		var contracts []connectors.Contract
		for _, ref := range t.Contracts {
			if c, ok := s.refs[ref]; ok {
				contracts = append(contracts, c)
			}
		}
		out = append(out, connectors.Announcement{Adapter: s.o.Name, Instance: s.instance, Type: &t, Contracts: contracts,
			Tenants: s.o.Tenants, At: now, ExpiresAt: now.Add(s.o.TTL)})
	}
	for _, sf := range s.o.Surfaces {
		out = append(out, connectors.Announcement{Adapter: s.o.Name, Instance: s.instance, Surface: &connectors.SurfaceInfo{ID: sf.ID, Meta: sf.Meta},
			Tenants: s.o.Tenants, At: now, ExpiresAt: now.Add(s.o.TTL)})
	}
	return out
}

// heartbeat keeps this instance's announcements from expiring.
func (s *server) heartbeat() connectors.Announcement {
	now := time.Now().UTC()
	return connectors.Announcement{Adapter: s.o.Name, Instance: s.instance, Tenants: s.o.Tenants, At: now, ExpiresAt: now.Add(s.o.TTL)}
}

// announce reports whether every announcement was written.
func (s *server) announce(ctx context.Context, all []connectors.Announcement) bool {
	ok := true
	for _, a := range all {
		if err := s.books.Announce(ctx, a); err != nil && ctx.Err() == nil {
			log.Warn(ctx, "announcing %s failed: %v", a.Key(), err)
			ok = false
		}
	}
	return ok
}

// receive takes a call from the bus; it runs beside the others, at most
// MaxConcurrent at once.
func (s *server) receive(m *nats.Msg) {
	s.wg.Add(1)
	s.sem <- struct{}{}
	go func() {
		defer func() { <-s.sem; s.wg.Done() }()
		s.handle(m)
	}()
}

func (s *server) reply(m *nats.Msg, result json.RawMessage, e *connectors.Error) {
	raw, _ := json.Marshal(connectors.Reply{Result: result, Error: e})
	_ = m.Respond(raw)
}

func (s *server) handle(m *nats.Msg) {
	call, err := connectors.ParseCallSubject(m.Subject)
	if err != nil {
		s.reply(m, nil, connectors.Errorf(connectors.CodeInvalid, "%v", err))
		return
	}
	h, err := connectors.ReadCallHeaders(m.Header)
	if err != nil {
		s.reply(m, nil, connectors.Errorf(connectors.CodeInvalid, "%v", err))
		return
	}
	im, ok := s.impls[call.Type]
	if !ok {
		s.reply(m, nil, connectors.Errorf(connectors.CodeNotSupported, "this adapter does not serve %s", call.Type))
		return
	}
	t := s.types[call.Type]
	discovered := strings.HasPrefix(h.Contract, connectors.DiscoveredPrefix)
	if !discovered && !slices.Contains(t.Contracts, h.Contract) {
		s.reply(m, nil, connectors.Errorf(connectors.CodeNotSupported, "%s does not implement %s", call.Type, h.Contract))
		return
	}
	if !h.Deadline.IsZero() && time.Now().After(h.Deadline) {
		return // the caller stopped waiting
	}
	ctx := context.Background()
	var cancel context.CancelFunc
	if !h.Deadline.IsZero() {
		ctx, cancel = context.WithDeadline(ctx, h.Deadline)
	} else {
		ctx, cancel = context.WithTimeout(ctx, connectors.DefaultTimeout)
	}
	defer cancel()
	b := log.With("type", call.Type, "operation", call.Operation, "callId", h.CallID)
	if h.Trace != "" {
		b = b.Trace(h.Trace)
	}
	ctx = logging.WithContext(ctx, b)
	args := features.ServiceArgs{Ctx: ctx, Principal: h.Principal.In(call.Tenant), Meta: h.Meta}
	accepted := false
	x := Context{Context: ctx, Args: args, CallID: h.CallID, Contract: h.Contract, Operation: call.Operation, Key: h.Key, Connection: call.Connection, Files: h.Files, Log: b, revision: h.Revision, books: s.books, accepted: &accepted}
	result, e := s.call(x, im, call, m.Data)
	if e == nil && h.Key != "" && !accepted {
		if err := x.Accepted(result); err != nil {
			b.Warn(ctx, "%s %s: the ledger could not be written: %v", call.Type, call.Operation, err)
		}
	}
	if e != nil {
		b.Debug(ctx, "%s %s failed: %s", call.Type, call.Operation, e.Code)
	}
	s.reply(m, result, e)
}

// call runs a call on its connection's session, opening one first.
func (s *server) call(x Context, im Impl, call connectors.ParsedCall, data []byte) (result json.RawMessage, e *connectors.Error) {
	defer func() {
		if r := recover(); r != nil {
			metrics.Panicked(x, "connector", call.Type+" "+call.Operation, r)
			result, e = nil, connectors.Errorf(connectors.CodeUnavailable, "%s failed", call.Type)
		}
	}()
	if len(data) == 0 {
		data = []byte("{}")
	}
	var out json.RawMessage
	var err error
	if s.types[call.Type].Exclusive && call.Connection != "" {
		out, err = s.exclusive(x, im, call, data)
	} else {
		var e *entry
		e, err = s.session(x, im, call)
		if err != nil {
			return nil, connectors.AsError(err)
		}
		e.busy.Add(1)
		out, err = e.sess.Call(x, call.Operation, data)
		e.used.Store(time.Now().UnixNano())
		e.busy.Add(-1)
	}
	if err != nil {
		return nil, connectors.AsError(err)
	}
	if len(out) == 0 {
		out = json.RawMessage(`{}`)
	}
	return out, nil
}

func key(tenant uint64, typ, connection string) string {
	return fmt.Sprintf("%d/%s/%s", tenant, typ, connection)
}

// exclusive runs a call of an exclusive type: under the connection's lock,
// on a session opened for it and closed after, so no two instances in any
// process hold a session on the connection at once.
func (s *server) exclusive(x Context, im Impl, call connectors.ParsedCall, data []byte) (json.RawMessage, error) {
	release, err := s.books.Lock(x, call.Tenant, call.Connection, s.instance)
	if err != nil {
		return nil, err
	}
	defer release()
	conn, err := s.resolve(x, call.Tenant, call.Type, call.Connection)
	if err != nil {
		return nil, err
	}
	sess, err := im.Open(x, conn)
	if err != nil {
		return nil, err
	}
	defer func() { _ = sess.Close() }()
	return sess.Call(x, call.Operation, data)
}

// resolve is a connection's settings: Options.Resolve, else Foundation's
// answer on cx.resolve.
func (s *server) resolve(ctx context.Context, tenant uint64, typ, connection string) (Connection, error) {
	if connection == "" {
		return Connection{Type: typ, Tenant: tenant}, nil
	}
	if s.o.Resolve != nil {
		return s.o.Resolve(ctx, tenant, typ, connection)
	}
	return ResolveOverBus(ctx, s.nc, tenant, typ, connection)
}

// ResolveOverBus asks Foundation for a connection's settings on cx.resolve.
func ResolveOverBus(ctx context.Context, nc *nats.Conn, tenant uint64, typ, connection string) (Connection, error) {
	body, _ := json.Marshal(connectors.ResolveRequest{Type: typ})
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	reply, err := nc.RequestWithContext(ctx, connectors.ResolveSubject(tenant, connection), body)
	if err != nil {
		return Connection{}, connectors.Errorf(connectors.CodeUnavailable, "the settings of connection %s cannot be read now", connection)
	}
	var r connectors.ResolveReply
	if err := json.Unmarshal(reply.Data, &r); err != nil {
		return Connection{}, connectors.Errorf(connectors.CodeUnavailable, "the settings of connection %s cannot be read", connection)
	}
	if r.Error != nil {
		return Connection{}, r.Error
	}
	return Connection{ID: connection, Type: typ, Tenant: tenant, Settings: r.Settings, revision: r.Revision}, nil
}

// closeIdle closes the sessions no call used for IdleTimeout.
func (s *server) closeIdle() {
	cutoff := time.Now().Add(-s.o.IdleTimeout).UnixNano()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, e := range s.sessions {
		if e.busy.Load() > 0 || e.used.Load() > cutoff || !e.mu.TryLock() {
			continue
		}
		delete(s.sessions, k)
		if e.sess != nil {
			_ = e.sess.Close()
		}
		e.mu.Unlock()
	}
}

// session is the connection's open session, opened once per process.
func (s *server) session(x Context, im Impl, call connectors.ParsedCall) (*entry, error) {
	k := key(call.Tenant, call.Type, call.Connection)
	s.mu.Lock()
	e, ok := s.sessions[k]
	if ok && e.expiring() {
		// Opened with an access token about to expire: open it again,
		// which refreshes the token (forge 28j).
		retire(e)
		ok = false
	}
	if ok && e.outdated(x.revision) {
		retire(e)
		ok = false
	}
	if !ok {
		e = &entry{}
		s.sessions[k] = e
	}
	s.mu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sess != nil {
		return e, nil
	}
	conn, err := s.resolve(x, call.Tenant, call.Type, call.Connection)
	if err != nil {
		return nil, err
	}
	sess, err := im.Open(x, conn)
	if err != nil {
		return nil, err
	}
	e.sess = sess
	e.revision.Store(cmp.Or(conn.revision, x.revision))
	e.used.Store(time.Now().UnixNano())
	if at := tokenExpiry(conn.Settings); !at.IsZero() {
		e.expires.Store(at.UnixNano())
	}
	return e, nil
}

// drop closes the sessions opened on a connection, which changed.
func (s *server) drop(tenant, connection string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, e := range s.sessions {
		parts := strings.SplitN(k, "/", 3)
		if len(parts) == 3 && parts[0] == tenant && parts[2] == connection {
			delete(s.sessions, k)
			go func() {
				e.mu.Lock()
				defer e.mu.Unlock()
				if e.sess != nil {
					_ = e.sess.Close()
				}
			}()
		}
	}
}
