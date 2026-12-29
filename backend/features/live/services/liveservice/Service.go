package liveservice

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Service serves live connections: one WebSocket per browser window
// carrying commands, subscriptions, presence, calls and the frames of the
// live.extension contributions (UI sessions, collaboration rooms).
type Service interface {
	//svc:local
	Serve(args ServeArgs) ServeResponse

	// The live core for Go callers in other processes (forge 21d-4):
	// what a feature did with the bus, the store and the subscriptions
	// through its own JetStream handle.

	// Execute decides and commits one command as the args' principal,
	// as bus.Execute does (the command id makes a retry a duplicate).
	//svc:idempotent
	Execute(args ExecuteArgs) ExecuteResponse
	// Transact decides ops in turn and commits them as one atomic batch,
	// as bus.Transact does.
	//svc:idempotent
	Transact(args TransactArgs) TransactResponse
	// Read is one projected key, for a service principal.
	//svc:idempotent
	Read(args ReadArgs) ReadResponse
	// Subscribe opens a query as the args' principal and delivers its
	// snapshot and changes until the args' context ends.
	//svc:stream
	Subscribe(args SubscribeArgs) *SubscribeRequest
}

// Command is one command as sent (bus.Request without its ServiceArgs).
type Command struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Target    string          `json:"target,omitempty"`
	RequestID string          `json:"requestId,omitempty"`
	App       string          `json:"app,omitempty"`
	Actor     string          `json:"actor,omitempty"`
	Undoes    string          `json:"undoes,omitempty"`
	Branch    string          `json:"branch,omitempty"`
	Args      json.RawMessage `json:"args,omitempty"`
}

// Committed is a commit, or the problems that refused it (bus.Result).
type Committed struct {
	Stream    string         `json:"stream,omitempty"`
	Target    string         `json:"target,omitempty"`
	Seq       uint64         `json:"seq,omitempty"`
	Duplicate bool           `json:"duplicate,omitempty"`
	RequestID string         `json:"requestId,omitempty"`
	Problems  []live.Problem `json:"problems,omitempty"`
}

type ExecuteArgs struct {
	features.ServiceArgs
	Command Command
}

type ExecuteResponse struct {
	Common features.ServiceResponse
	Committed
}

type TransactArgs struct {
	features.ServiceArgs
	Command Command // the request: ID, RequestID, App, Actor, Undoes, Branch
	Ops     []live.Op
	DryRun  bool
}

// DecidedOp is one op of a transaction as decided (bus.Decided).
type DecidedOp struct {
	Op     live.Op `json:"op"`
	Events int     `json:"events"`
}

type TransactResponse struct {
	Common features.ServiceResponse
	Committed
	Ops []DecidedOp
}

type ReadArgs struct {
	features.ServiceArgs
	Projector string
	Key       string
}

type ReadResponse struct {
	Common features.ServiceResponse
	Found  bool
	Value  live.Projected
}

type SubscribeArgs struct {
	features.ServiceArgs // its context ends the subscription
	Query                string
	Params               json.RawMessage
}

// SubscribeEvent is one result of a subscription: a Snapshot (Data), a
// Change (Delta) or the failure that ended it (Failed).
type SubscribeEvent struct {
	Snapshot bool                      `json:"snapshot,omitempty"`
	Data     json.RawMessage           `json:"data,omitempty"`
	Delta    *live.Delta               `json:"delta,omitempty"`
	Position live.Position             `json:"position,omitempty"`
	Failed   *features.ServiceResponse `json:"failed,omitempty"`
}

// SubscribeRequest delivers the subscription's results in order; Events
// closes when it ends.
type SubscribeRequest struct {
	Events <-chan SubscribeEvent
}

// Socket is one connection's message stream, independent of the transport:
// JSON text frames, and binary frames whose first four bytes are a channel.
type Socket interface {
	Read(ctx context.Context) (binary bool, msg []byte, err error)
	Write(ctx context.Context, binary bool, msg []byte) error
}

// Pinger is a Socket that can ask its other end for a sign of life; the
// connection ends when none comes (forge 099-061).
type Pinger interface {
	Ping(ctx context.Context) error
}

type ServeArgs struct {
	features.ServiceArgs // the connection's principal; Ctx ends it
	Socket               Socket
	// Guests makes it a guest's connection (forge 68d-1): the principal is
	// a guest session's (no tenant), and each frame names the tenant it
	// runs in, allowed only where Guests says the user is a guest.
	Guests Guests
}

// Guests tells whether a user is a guest of a tenant now (forge 68d-1),
// read again for every frame so a removed membership is refused at once.
type Guests interface {
	Guest(ctx context.Context, user, tenant uint64) bool
}

// Global tells how a member reaches the global tenant (forge 68e-1): as
// its guest, after opening one of its spaces, or as a holder of the
// Global spaces administrator role, who acts there without membership.
type Global interface {
	Reach(ctx context.Context, user uint64) (guest, admin bool)
}

var global atomic.Pointer[Global]

// SetGlobal sets who answers for the global tenant (wired by serve); nil
// forgets it, and a member's frame then never reaches it.
func SetGlobal(g Global) {
	if g == nil {
		global.Store(nil)
		return
	}
	global.Store(&g)
}

// GlobalReach is the answer SetGlobal set, or nil.
func GlobalReach() Global {
	if g := global.Load(); g != nil {
		return *g
	}
	return nil
}

// MemberArgs is what a member's request naming tenant runs as (forge
// 68e-1; exported in forge 68f-2 for REST requests such as opening a
// global space's document): its own principal, but for the global tenant,
// where it runs as the member's guest there or as a Global spaces
// administrator, and is refused (not_a_guest) otherwise. Other tenants
// named are ignored.
func MemberArgs(args features.ServiceArgs, tenant string) (features.ServiceArgs, *features.ServiceResponse) {
	p := args.Principal
	id, err := strconv.ParseUint(tenant, 10, 64)
	if err != nil || id != features.GlobalTenantID || p.TenantID == id || p.Kind != features.PrincipalUser {
		return args, nil
	}
	if g := GlobalReach(); g != nil && !p.WithinTenant {
		guest, admin := g.Reach(args.Context(), p.UserID)
		if admin || guest {
			out := args
			out.Principal = features.Principal{Kind: features.PrincipalUser, UserID: p.UserID, TenantID: id, Guest: guest && !admin}
			return out, nil
		}
	}
	return args, args.Fail(http.StatusForbidden, live.Log.Tags("connection").Code("not_a_guest").Public("open one of its spaces first").Errorf("user %d does not reach the global tenant", p.UserID))
}

var barred atomic.Pointer[func(ctx context.Context, p features.Principal) string]

// SetBarred sets who tells why a user may no longer be connected, such as
// that their account is switched off, or "" when they may (forge 77a-2,
// wired by serve); nil forgets it, and everyone may.
func SetBarred(fn func(ctx context.Context, p features.Principal) string) {
	if fn == nil {
		barred.Store(nil)
		return
	}
	barred.Store(&fn)
}

// Barred is why the user p may no longer be connected, "" when they may.
func Barred(ctx context.Context, p features.Principal) string {
	fn := barred.Load()
	if fn == nil || p.Kind != features.PrincipalUser {
		return ""
	}
	return (*fn)(ctx, p)
}

// ServeResponse is returned once the connection ends.
type ServeResponse struct {
	Common features.ServiceResponse
}
