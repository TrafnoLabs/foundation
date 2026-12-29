// Package subscribe opens queries as subscriptions (documentation/Live.md ›
// Queries are subscriptions): it checks access, runs the query's feed and
// hands its snapshot and changes to a sink until the subscription closes.
package subscribe

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

var log = live.Log.Tags("subscribe")

// Sink receives one subscription's results, in order.
type Sink interface {
	Snapshot(data any, pos live.Position)
	Change(delta live.Delta, pos live.Position)
	// Failed ends the subscription with a failure.
	Failed(resp features.ServiceResponse)
}

// Subscriptions opens queries over a store.
type Subscriptions struct {
	store live.Store
	reg   *extensions.Registry
	// Resolve finds a query no feature registered, such as one a tenant's
	// published query graph defines (live/nodes).
	Resolve func(args features.ServiceArgs, typ string) (live.Query, bool)
}

func New(store live.Store, reg *extensions.Registry) *Subscriptions {
	return &Subscriptions{store: store, reg: reg}
}

// Query finds a query type.
func (s *Subscriptions) Query(typ string) (live.Query, bool) {
	for _, q := range live.Queries.All(s.reg) {
		if q.ID == typ {
			return q, true
		}
	}
	return live.Query{}, false
}

// OpenArgs opens one subscription.
type OpenArgs struct {
	features.ServiceArgs // its context ends the subscription
	Query                string
	Params               json.RawMessage
	After                live.Position // where the client resumes; it gets a fresh snapshot
	Sink                 Sink
	// Direct tells that a person's own connection asked, in a frame of
	// theirs: what a query marked Direct needs. Only the live service sets it.
	Direct bool
	once   bool // a one-time read, which follows nothing
}

// Open checks access and starts the query's feed; it returns at once, with
// a failure when the subscription could not open. The feed runs until
// args.Ctx ends.
func (s *Subscriptions) Open(args OpenArgs) *features.ServiceResponse {
	m := measuring(&args)
	fail := s.open(args, m)
	if fail != nil {
		m.refused(*fail)
	}
	return fail
}

func (s *Subscriptions) open(args OpenArgs, m *measured) *features.ServiceResponse {
	q, ok := s.Query(args.Query)
	if args.Principal.Guest && args.Principal.TenantID == 0 && (!ok || !q.Tenantless) {
		// a guest's session names no tenant: only a tenantless query
		// (forge 68d-2), never an app's, which lives in a tenant
		return live.NeedsTenant(args.ServiceArgs, "the query "+args.Query)
	}
	if !ok && s.Resolve != nil {
		q, ok = s.Resolve(args.ServiceArgs, args.Query)
	}
	if !ok {
		return args.Fail(http.StatusNotFound, log.Code("unknown_query").Errorf("there is no query %q", args.Query))
	}
	if args.Principal.Guest && !q.Guests {
		return live.NotForGuests(args.ServiceArgs, "the query "+args.Query)
	}
	if q.Direct && !args.Direct {
		return args.Fail(http.StatusForbidden, log.Code("direct_only").Errorf("the query %s is read only by a person's own window, never by a page, graph or tool", args.Query))
	}
	if dataclass.IsForModel(args.Context()) {
		if q.Model != live.ModelMay {
			return live.NotForModels(args.ServiceArgs, "the query "+args.Query)
		}
		// One answer and no changes after: each would have to be held to
		// the same
		args.once = true
		var held *dataclass.Holder
		args.Ctx, held = dataclass.With(args.Context())
		args.Sink = modelSink{Sink: args.Sink, args: args.ServiceArgs, held: held}
	}
	resource := authz.Tenant(args.Principal)
	if q.Resource != nil {
		resource = q.Resource(args.Principal, args.Params)
	}
	if q.Action != "" {
		if err := authz.Check(args.Context(), args.Principal, q.Action, resource).Err(q.Action, resource); err != nil {
			return args.Fail(authz.Status, err)
		}
	}
	if err := tools.CheckArgs(q.Params, args.Params); err != nil {
		return args.Fail(http.StatusBadRequest, log.Code("invalid_params").New(err.Error()))
	}
	m.open()
	go func() {
		defer m.closed()
		// What a query shows depends on what its reader may do, and no
		// record changes when only that does (being added to a group): it
		// runs again, with a fresh snapshot, whenever their access changes,
		// and ends if they may no longer read it (forge 88f)
		var access <-chan struct{}
		if !args.once {
			access = authz.WatchAccess(args.Context(), args.Principal)
		}
		for {
			again, err := s.run(q, args, access)
			if args.Context().Err() != nil {
				return
			}
			if err != nil {
				args.Sink.Failed(*args.Fail(live.StatusOf(err), log.Wrapf(err, "query %s failed", args.Query)))
				return
			}
			if !again {
				return
			}
			if q.Action != "" {
				if err := authz.Check(args.Context(), args.Principal, q.Action, resource).Err(q.Action, resource); err != nil {
					args.Sink.Failed(*args.Fail(authz.Status, err))
					return
				}
			}
		}
	}()
	return nil
}

// run runs q's feed until it ends or access is signalled, which again
// tells. The feed has ended when run returns, so none of its results
// follows the next one's.
func (s *Subscriptions) run(q live.Query, args OpenArgs, access <-chan struct{}) (again bool, err error) {
	ctx, cancel := context.WithCancel(args.Context())
	defer cancel()
	args.Ctx = ctx
	ended := make(chan error, 1)
	go func() { ended <- q.Run(&feed{args: args, store: s.storeFor(args.Params)}) }()
	select {
	case err = <-ended:
		return false, err
	case <-access:
		cancel()
		<-ended
		return true, nil
	}
}

// Once is a one-time read: the query's snapshot, after which the
// subscription closes.
func (s *Subscriptions) Once(args features.ServiceArgs, query string, params json.RawMessage) (any, live.Position, *features.ServiceResponse) {
	ctx, cancel := context.WithCancel(args.Context())
	defer cancel()
	args.Ctx = ctx
	got := make(chan once, 1)
	if f := s.Open(OpenArgs{ServiceArgs: args, Query: query, Params: params, Sink: &onceSink{got: got}, once: true}); f != nil {
		return nil, nil, f
	}
	select {
	case r := <-got:
		return r.data, r.pos, r.fail
	case <-ctx.Done():
		return nil, nil, args.Fail(http.StatusRequestTimeout, log.Code("cancelled").New("the read was cancelled"))
	}
}

type once struct {
	data any
	pos  live.Position
	fail *features.ServiceResponse
}

type onceSink struct{ got chan once }

func (o *onceSink) Snapshot(data any, pos live.Position) {
	select {
	case o.got <- once{data: data, pos: pos}:
	default:
	}
}
func (o *onceSink) Change(live.Delta, live.Position) {}
func (o *onceSink) Failed(resp features.ServiceResponse) {
	select {
	case o.got <- once{fail: &resp}:
	default:
	}
}

// storeFor is the store a subscription reads (forge 19a): with a branch
// parameter, "<app>:<name>", the app's parts as that branch has them;
// else main's (whose listings never show a branch's drafts).
func (s *Subscriptions) storeFor(params json.RawMessage) live.Store {
	var p struct {
		Branch string `json:"branch"`
	}
	_ = json.Unmarshal(params, &p)
	if b, ok := live.ParseBranch(p.Branch); ok && !b.IsMain() {
		return live.OnBranch(s.store, s.reg, b)
	}
	return s.store
}

// modelSink gives a model outside Axiom (forge 77g-1) a query's answer,
// refused when what was read for it is closed to AI.
type modelSink struct {
	Sink
	args features.ServiceArgs
	held *dataclass.Holder
}

func (s modelSink) Snapshot(data any, pos live.Position) {
	if s.held.Set().Has(dataclass.Closed) {
		s.Sink.Failed(*live.ClosedToAI(s.args))
		return
	}
	s.Sink.Snapshot(data, pos)
}

func (modelSink) Change(live.Delta, live.Position) {}

func (s modelSink) Failed(resp features.ServiceResponse) {
	if s.held.Set().Has(dataclass.Closed) {
		resp = *live.ClosedToAI(s.args) // an error may say what was read
	}
	s.Sink.Failed(resp)
}

type feed struct {
	args  OpenArgs
	store live.Store
}

func (f *feed) Args() features.ServiceArgs { return f.args.ServiceArgs }
func (f *feed) Context() context.Context   { return f.args.Context() }
func (f *feed) Params() json.RawMessage    { return f.args.Params }
func (f *feed) Store() live.Store          { return f.store }
func (f *feed) Snapshot(data any, pos live.Position) {
	if f.Context().Err() == nil {
		f.args.Sink.Snapshot(data, pos)
	}
}
func (f *feed) Change(delta live.Delta, pos live.Position) {
	if f.Context().Err() == nil {
		f.args.Sink.Change(delta, pos)
	}
}
