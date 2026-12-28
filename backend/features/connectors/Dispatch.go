package connectors

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/metrics"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Connections resolves a connection's type for a call as the caller: the
// connections feature (07c) checks use on it as the run's principal and
// refuses a disabled, errored or deleted one.
type Connections interface {
	TypeOf(args features.ServiceArgs, connection string) (string, error)
}

// ConnectionsFunc is a Connections from a function.
type ConnectionsFunc func(args features.ServiceArgs, connection string) (string, error)

// TypeOf calls f.
func (f ConnectionsFunc) TypeOf(args features.ServiceArgs, connection string) (string, error) {
	return f(args, connection)
}

// Revisions tells what a connection's settings and secrets are now, as a
// text that changes with them ("" when it cannot be read). Connections
// that implement it have their calls reopen a session opened before a
// change (forge 099-101).
type Revisions interface {
	Revision(args features.ServiceArgs, connection string) string
}

// DefaultTimeout is how long a call waits for its reply when its context
// has no earlier deadline.
const DefaultTimeout = 30 * time.Second

// Dispatcher is the caller's side of the connector bus: it resolves the
// connection's type, sends the request on the bus and reads the reply.
// It holds no state, so any process may call any connector; it never
// retries a call itself (a job does, 07a).
type Dispatcher struct {
	NC          *nats.Conn
	Registry    *Registry
	Connections Connections
	Timeout     time.Duration
	// Failed, when set, is told of a typed error a call on a connection
	// returned: an auth error commits the connection's error status, an
	// unavailable one is recorded as its last error (07c).
	Failed func(args features.ServiceArgs, connection string, e *Error)
	// Files, when set, gives the file ids in a call's args that the caller
	// may use though it did not upload them (records' HeldFiles: held by a
	// record it may read, forge 07n question 3); the call carries them in
	// its headers and the adapter lets the caller read them.
	Files func(args features.ServiceArgs, callArgs json.RawMessage) ([]string, error)

	// Held, when set, tells that a restored server's work is held (forge
	// 23d-7d): calls that change something outside are refused meanwhile.
	Held func() bool

	once sync.Once
	js   jetstream.JetStream
}

func (d *Dispatcher) jetStream() jetstream.JetStream {
	d.once.Do(func() { d.js, _ = jetstream.New(d.NC) })
	return d.js
}

type secretKey struct{}

// WithSecretCall marks ctx as connection.secretCall's, the one sender of
// a Secret operation.
func WithSecretCall(ctx context.Context) context.Context {
	return context.WithValue(ctx, secretKey{}, true)
}

func secretCall(ctx context.Context) bool { v, _ := ctx.Value(secretKey{}).(bool); return v }

type unattendedKey struct{}

// Unattended is ctx for work nobody is doing at the moment, whoever it
// runs as: a job's (forge 393f). An operation for a person to do
// themselves (Operation.Person) is refused in it.
func Unattended(ctx context.Context) context.Context {
	return context.WithValue(ctx, unattendedKey{}, true)
}

// byPerson reports whether a member does the work themselves: not an
// agent, app or service, nor a chat round or a job on their behalf (forge
// 393f).
func byPerson(args features.ServiceArgs) bool {
	if v, _ := args.Context().Value(unattendedKey{}).(bool); v {
		return false
	}
	return args.Principal.Kind == features.PrincipalUser && !args.Principal.Guest && args.Meta.RoundID == 0 && args.Meta.ConversationID == 0
}

// Calls that went out to an adapter (forge 72b-1).
var (
	connectorCalls   = metrics.Counter("axiom_connector_calls_total", "Calls to outside services through connectors, by how they ended (outcome: ok, or the error's kind).", "type", "operation", "outcome")
	connectorSeconds = metrics.Histogram("axiom_connector_call_seconds", "How long calls to outside services through connectors took.", "type")
)

// Call is one call through the dispatcher.
type Call struct {
	Contract   string          // id@version, an id (its latest), or conn.<connection>
	Operation  string          // the operation's id
	Connection string          // the connection; empty for a contract whose types need none
	Args       json.RawMessage // the operation's args, an object
	Timeout    time.Duration   // how long to wait, for a call that moves large files; the dispatcher's own when 0
}

// Call sends a call and returns its result or a typed error. A call no
// adapter serves is unavailable at once, and so is one past its deadline;
// both are retryable.
func (d *Dispatcher) Call(args features.ServiceArgs, c Call) (result json.RawMessage, failed *Error) {
	ctx := args.Context()
	tenant := args.Principal.TenantID
	info, ok, err := d.Registry.Contract(ctx, tenant, c.Contract)
	if err != nil {
		return nil, &Error{Code: CodeInvalid, Message: err.Error()}
	}
	if !ok {
		return nil, Errorf(CodeNotSupported, "there is no contract %s", c.Contract)
	}
	op, ok := info.Contract.Operation(c.Operation)
	if !ok {
		return nil, Errorf(CodeNotSupported, "contract %s has no operation %q", info.Ref, c.Operation)
	}
	if op.Secret && !secretCall(ctx) {
		return nil, Errorf(CodeInvalid, "%s %s takes a secret: only its own form sends it (connection.secretCall)", info.Ref, op.ID)
	}
	if op.Person && !byPerson(args) {
		return nil, Errorf(CodeInvalid, "%s is for a person to do themselves: an agent, an app or the chat may not", op.Title)
	}
	if op.Effect != EffectRead && d.Held != nil && d.Held() {
		return nil, Errorf(CodeUnavailable, "this server was restored from a backup and its work is held: nothing is sent or changed outside until an administrator releases it")
	}
	if op.Effect != EffectRead {
		// what an app that is held would send or change outside (forge 88j-3)
		app := args.Principal.App
		if app == "" {
			app = authz.AppIn(ctx)
		}
		if why := authz.HeldFor(ctx, args.Principal, app); why != "" {
			return nil, &Error{Code: CodeNotSupported, Message: why}
		}
	}
	if len(c.Args) == 0 {
		c.Args = json.RawMessage(`{}`)
	}
	if err := tools.CheckArgs(op.Args, c.Args); err != nil {
		if op.Secret {
			return nil, Errorf(CodeInvalid, "%s %s: the args do not fit", info.Ref, op.ID)
		}
		return nil, Errorf(CodeInvalid, "%s %s: %v", info.Ref, op.ID, err)
	}
	typ, conn, e := d.typeFor(args, info, c.Connection)
	if e != nil {
		return nil, e
	}
	h := CallHeaders{CallID: strconv.FormatUint(features.NewTSID(), 10), Contract: info.Ref, Principal: args.Principal.Ref(),
		Meta: args.Meta, Trace: logging.TraceFrom(ctx)}
	if op.Key != "" {
		h.Key = KeyOf(op.Key, c.Args)
	}
	if r, ok := d.Connections.(Revisions); ok && conn != NoConnection {
		h.Revision = r.Revision(args, conn)
	}
	if d.Files != nil {
		files, err := d.Files(args, c.Args)
		if err != nil {
			return nil, Errorf(CodeUnavailable, "the files of the call cannot be checked: %v", err)
		}
		h.Files = files
	}
	// The ledger: a key the outside service accepted already returns what
	// it gave, with no request, whichever process sent it first (07c)
	if h.Key != "" {
		if le, ok, err := LedgerGet(ctx, d.jetStream(), tenant, conn, op.ID, h.Key); err == nil && ok {
			return le.Result, nil
		}
	}
	timeout := cmp.Or(c.Timeout, d.Timeout)
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	h.Deadline, _ = ctx.Deadline()
	// A discovered operation goes by its id; the adapter sends its remote name
	msg := nats.NewMsg(CallSubject(tenant, typ, conn, op.ID))
	h.Set(msg.Header)
	msg.Data = c.Args
	start := time.Now()
	defer func() {
		outcome := "ok"
		if failed != nil {
			outcome = string(failed.Code)
		}
		connectorCalls.Inc(typ, op.ID, outcome)
		connectorSeconds.Since(start, typ)
		metrics.Note(ctx, metrics.KindConnector, typ+" "+op.ID, start, outcome)
	}()
	reply, err := d.NC.RequestMsgWithContext(ctx, msg)
	switch {
	case errors.Is(err, nats.ErrNoResponders):
		return nil, Errorf(CodeUnavailable, "no adapter serves %s right now", typ)
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, nats.ErrTimeout):
		return nil, Errorf(CodeUnavailable, "%s did not answer %s in time", typ, op.ID)
	case err != nil:
		return nil, Errorf(CodeUnavailable, "the call to %s failed: %v", typ, err)
	}
	var r Reply
	if err := json.Unmarshal(reply.Data, &r); err != nil {
		return nil, Errorf(CodeUnavailable, "%s answered %s with a reply that cannot be read", typ, op.ID)
	}
	if r.Error != nil {
		if !ValidCode(r.Error.Code) {
			r.Error.Code = CodeUnavailable
		}
		if d.Failed != nil && conn != NoConnection && conn != "" {
			d.Failed(args, conn, r.Error)
		}
		return nil, r.Error
	}
	if len(r.Result) == 0 {
		r.Result = json.RawMessage(`{}`)
	}
	return r.Result, nil
}

// typeFor is the type a call goes to and its connection token: the
// connection's type, or the type implementing the contract that needs no
// connection (an online one first).
func (d *Dispatcher) typeFor(args features.ServiceArgs, info ContractInfo, connection string) (string, string, *Error) {
	if info.Source == FromDiscovered {
		connection = strings.TrimPrefix(info.Contract.ID, DiscoveredPrefix)
	}
	if connection != "" {
		if d.Connections == nil {
			return "", "", Errorf(CodeNotSupported, "connection %s cannot be resolved: connections are not available here", connection)
		}
		typ, err := d.Connections.TypeOf(args, connection)
		if err != nil {
			if e := (*Error)(nil); errors.As(err, &e) {
				return "", "", e
			}
			return "", "", Errorf(CodeNotFound, "%v", err)
		}
		if info.Source != FromDiscovered {
			t, ok, _ := d.Registry.Type(args.Context(), args.Principal.TenantID, typ)
			if ok && !implements(t.Type, info.Ref) {
				return "", "", Errorf(CodeInvalid, "connection %s is a %s, which does not implement %s", connection, typ, info.Ref)
			}
		}
		return typ, connection, nil
	}
	cat, err := d.Registry.Catalog(args.Context(), args.Principal.TenantID)
	if err != nil {
		return "", "", Errorf(CodeUnavailable, "%v", err)
	}
	var pick *TypeInfo
	needs := false
	for i, t := range cat.Types {
		if !implements(t.Type, info.Ref) {
			continue
		}
		if !t.Type.NoConnection {
			needs = true
			continue
		}
		if pick == nil || (t.Online && !pick.Online) {
			pick = &cat.Types[i]
		}
	}
	switch {
	case pick != nil:
		return pick.Type.ID, NoConnection, nil
	case needs:
		return "", "", Errorf(CodeInvalid, "%s needs a connection", info.Ref)
	}
	return "", "", Errorf(CodeNotSupported, "no connector type implements %s", info.Ref)
}

func implements(t Type, ref string) bool {
	for _, c := range t.Contracts {
		if c == ref {
			return true
		}
	}
	return false
}

// KeyOf is the idempotency key an operation's key names in args: a
// top-level field or a dotted path to a nested one (message.messageId);
// "" when it is missing or empty.
func KeyOf(key string, args json.RawMessage) string {
	var v any
	if json.Unmarshal(args, &v) != nil {
		return ""
	}
	for _, part := range strings.Split(key, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return ""
		}
		v = m[part]
	}
	if v == nil || v == "" {
		return ""
	}
	return fmt.Sprint(v)
}
