package impl

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/presence"
	"github.com/SgtFlame/foundation/backend/features/live/services/liveservice"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/metrics"
)

// queueSize is how many frames may wait for a slow client before the
// connection is dropped; the client reconnects and resumes.
const queueSize = 4096

// barredEvery is how often a connection asks whether its user's account
// was switched off, or taken out of the tenant (forge 77a-2). An access token stays good for up to 15
// minutes after that, and a connection for as long as it is open.
var barredEvery = 10 * time.Second

// Serve runs one live connection until the socket or args.Ctx ends, or the
// user's access does.
func (s *service) Serve(args liveservice.ServeArgs) liveservice.ServeResponse {
	ctx, cancel := context.WithCancel(args.Context())
	defer cancel()
	args.Ctx = ctx
	if why := liveservice.Barred(ctx, args.Principal); why != "" {
		return liveservice.ServeResponse{Common: *args.Fail(http.StatusForbidden, log.Code("access_ended").Public(why).Errorf("user %d is refused a connection: %s", args.Principal.UserID, why))}
	}
	c := &conn{
		svc: s, id: strconv.FormatUint(features.NewTSID(), 10), args: args.ServiceArgs, cancel: cancel, socket: args.Socket,
		out: make(chan out, queueSize), commands: make(chan liveservice.CommandFrame, 256),
		subs: map[string]context.CancelFunc{}, calls: map[string]context.CancelFunc{}, presence: map[string]held{},
		binary: map[uint32]func([]byte){}, handlers: map[string]live.ConnHandler{}, guests: args.Guests,
	}
	defer c.measured()()
	go c.writeLoop(ctx)
	go c.commandLoop(ctx)
	go c.presenceLoop(ctx)
	go c.barredLoop(ctx)
	go c.aliveLoop(ctx)
	c.attach()
	defer c.close()
	c.Send(liveservice.HelloFrame{Type: "hello", Connection: c.id, UserID: c.args.Principal.UserID, Color: presence.ColorOf(c.args.Principal.UserID), Guest: c.guests != nil})

	for {
		isBinary, msg, err := args.Socket.Read(ctx)
		if err != nil {
			return liveservice.ServeResponse{Common: features.OK()}
		}
		passed("in", len(msg))
		if isBinary {
			c.handleBinary(msg)
			continue
		}
		c.handle(msg)
	}
}

type out struct {
	binary bool
	msg    []byte
}

type conn struct {
	svc    *service
	id     string
	args   features.ServiceArgs
	cancel context.CancelFunc
	socket liveservice.Socket
	out    chan out

	commands chan liveservice.CommandFrame

	// presenceMu is held over each write of the connection's presence, so
	// a refresh under way cannot put back what was just cleared (forge
	// 099-061)
	presenceMu sync.Mutex

	mu       sync.Mutex
	subs     map[string]context.CancelFunc
	calls    map[string]context.CancelFunc
	presence map[string]held // objects this connection is in (by tenant and object), with its state
	binary   map[uint32]func([]byte)
	handlers map[string]live.ConnHandler // by frame type
	attached []live.ConnHandler
	// guests is set on a guest's connection (forge 68d-1)
	guests liveservice.Guests
}

// held is the connection's presence in one object.
type held struct {
	args   features.ServiceArgs
	object string
	state  json.RawMessage
}

// ArgsFor is what a frame naming tenant runs as (forge 68d-1): on a
// member's connection its own principal; on a guest's, the guest in that
// tenant, only while they are a guest there.
func (c *conn) ArgsFor(tenant string) (features.ServiceArgs, *features.ServiceResponse) {
	if c.guests == nil {
		return c.memberArgsFor(tenant)
	}
	id, err := strconv.ParseUint(tenant, 10, 64)
	if err != nil || id == 0 || !c.guests.Guest(c.args.Context(), c.args.Principal.UserID, id) {
		return c.args, c.args.Fail(http.StatusForbidden, log.Code("not_a_guest").Public("you are not a guest there").Errorf("user %d is no guest of tenant %q", c.args.Principal.UserID, tenant))
	}
	args := c.args
	args.Principal = features.Principal{Kind: features.PrincipalUser, UserID: c.args.Principal.UserID, TenantID: id, Guest: true}
	return args, nil
}

// memberArgsFor is what a member's frame naming tenant runs as: its own
// principal, but for a frame naming the global tenant (forge 68e-1), which
// runs as the member's guest there, or as a Global spaces administrator
// acting there, and is refused (not_a_guest) otherwise. Other tenants
// named are ignored, as before.
func (c *conn) memberArgsFor(tenant string) (features.ServiceArgs, *features.ServiceResponse) {
	return liveservice.MemberArgs(c.args, tenant)
}

// live.Conn, for the connection extensions

func (c *conn) ID() string                 { return c.id }
func (c *conn) Args() features.ServiceArgs { return c.args }

func (c *conn) Send(frame any) {
	msg, err := json.Marshal(frame)
	if err != nil {
		log.Error(c.args.Context(), err, "cannot encode a frame")
		return
	}
	c.queue(out{msg: msg})
}

func (c *conn) SendBinary(channel uint32, payload []byte) {
	msg := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(msg, channel)
	copy(msg[4:], payload)
	c.queue(out{binary: true, msg: msg})
}

func (c *conn) OnBinary(channel uint32, fn func([]byte)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.binary[channel] = fn
}

func (c *conn) CloseChannel(channel uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.binary, channel)
}

func (c *conn) queue(o out) {
	if c.args.Context().Err() != nil {
		return
	}
	select {
	case c.out <- o:
	default:
		log.Warn(c.args.Context(), "live connection %s is too slow; dropped", c.id)
		droppedConns.Inc()
		c.cancel()
	}
}

func (c *conn) writeLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case o := <-c.out:
			if err := c.socket.Write(ctx, o.binary, o.msg); err != nil {
				c.cancel()
				return
			}
			passed("out", len(o.msg))
		}
	}
}

// barredLoop ends the connection once its user may no longer have it.
func (c *conn) barredLoop(ctx context.Context) {
	t := time.NewTicker(barredEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if why := liveservice.Barred(ctx, c.args.Principal); why != "" {
				log.Info(ctx, "live connection %s ended: %s", c.id, why)
				c.cancel()
				return
			}
		}
	}
}

// aliveLoop ends the connection once its other end no longer answers.
func (c *conn) aliveLoop(ctx context.Context) {
	p, ok := c.socket.(liveservice.Pinger)
	if !ok {
		return
	}
	t := time.NewTicker(c.svc.aliveEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			asked, cancel := context.WithTimeout(ctx, c.svc.aliveWithin)
			err := p.Ping(asked)
			cancel()
			if err != nil {
				if ctx.Err() == nil {
					log.Info(ctx, "live connection %s ended: no answer from the browser", c.id)
				}
				c.cancel()
				return
			}
		}
	}
}

// forModel tells whether the connection's answers go to a model outside
// Axiom (forge 77g-1): it reads queries and makes calls marked for models,
// and nothing else. What it changes goes through change.apply.
func (c *conn) forModel() bool { return dataclass.IsForModel(c.args.Context()) }

func (c *conn) attach() {
	if c.svc.reg == nil || c.forModel() {
		return // a model has no use for what draws pages and edits texts
	}
	for _, ext := range live.Extensions.All(c.svc.reg) {
		if c.guests != nil && !ext.Guests {
			continue // guests reach only what is marked for them (forge 68d-1)
		}
		h := ext.Attach(c)
		if h == nil {
			continue
		}
		c.attached = append(c.attached, h)
		for _, f := range ext.Frames {
			c.handlers[f] = h
		}
	}
}

func (c *conn) close() {
	c.mu.Lock()
	for _, cancel := range c.subs {
		cancel()
	}
	for _, cancel := range c.calls {
		cancel()
	}
	objects := c.presence
	c.presence = map[string]held{}
	c.mu.Unlock()
	// Presence goes first: the page that replaces this one may already be
	// asking who is there, while an extension saves what it holds
	if c.svc.presence != nil {
		bg := context.WithoutCancel(c.args.Context())
		c.presenceMu.Lock()
		for _, h := range objects {
			c.svc.presence.Clear(bg, h.args.Principal.TenantID, h.object, c.id)
		}
		c.presenceMu.Unlock()
	}
	for _, h := range c.attached {
		h.Close()
	}
}

// traced is the connection's args with the frame's trace, so the work a
// frame causes logs together.
func (c *conn) traced(ctx context.Context, trace string) features.ServiceArgs {
	return withTrace(c.args, ctx, trace)
}

// withTrace is args on ctx with the frame's trace.
func withTrace(args features.ServiceArgs, ctx context.Context, trace string) features.ServiceArgs {
	if trace == "" {
		trace = logging.NewTraceID()
	}
	args.Ctx = logging.WithContext(ctx, logging.FromContext(ctx).Trace(trace))
	return args
}

func (c *conn) handleBinary(msg []byte) {
	if len(msg) < 4 {
		return
	}
	channel := binary.BigEndian.Uint32(msg)
	c.mu.Lock()
	fn := c.binary[channel]
	c.mu.Unlock()
	if fn != nil {
		fn(msg[4:])
	}
}

func (c *conn) handle(msg []byte) {
	var head liveservice.Head
	if err := json.Unmarshal(msg, &head); err != nil {
		return
	}
	switch head.Type {
	case "ping":
		c.Send(liveservice.Head{Type: "pong"})
	case "command":
		var f liveservice.CommandFrame
		if json.Unmarshal(msg, &f) == nil {
			select {
			case c.commands <- f:
			default:
				c.Send(liveservice.RejectedFrame{Type: "rejected", ID: f.ID, Code: http.StatusTooManyRequests, Message: "too many commands at once", ErrorCode: "busy"})
			}
		}
	case "subscribe":
		var f liveservice.SubscribeFrame
		if json.Unmarshal(msg, &f) == nil {
			c.subscribe(f)
		}
	case "unsubscribe":
		var f liveservice.UnsubscribeFrame
		if json.Unmarshal(msg, &f) == nil {
			c.unsubscribe(f.Sub)
		}
	case "presence":
		var f liveservice.PresenceFrame
		if json.Unmarshal(msg, &f) == nil {
			c.setPresence(f)
		}
	case "call":
		var f liveservice.CallFrame
		if json.Unmarshal(msg, &f) == nil {
			c.call(f)
		}
	case "cancel":
		var f liveservice.CancelFrame
		if json.Unmarshal(msg, &f) == nil {
			c.mu.Lock()
			if cancel := c.calls[f.ID]; cancel != nil {
				cancel()
			}
			c.mu.Unlock()
		}
	default:
		if h := c.handlers[head.Type]; h != nil {
			h.Handle(head.Type, msg)
		}
	}
}

// commandLoop decides the connection's commands one at a time, in the
// order they were sent.
func (c *conn) commandLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case f := <-c.commands:
			c.Send(c.execute(ctx, f))
		}
	}
}

func (c *conn) execute(ctx context.Context, f liveservice.CommandFrame) any {
	if c.svc.bus == nil {
		return liveservice.RejectedFrame{Type: "rejected", ID: f.ID, Code: http.StatusServiceUnavailable, Message: "commands are not available"}
	}
	if c.forModel() {
		no := live.NotForModels(c.args, "commands but through a preview")
		return liveservice.RejectedFrame{Type: "rejected", ID: f.ID, Code: no.Code, Message: no.Message, ErrorCode: no.ErrorCode}
	}
	base, refused := c.ArgsFor(f.Tenant)
	if refused != nil {
		return liveservice.RejectedFrame{Type: "rejected", ID: f.ID, Code: refused.Code, Message: refused.Message, ErrorCode: refused.ErrorCode}
	}
	res := c.svc.bus.Execute(bus.Request{ServiceArgs: withTrace(base, ctx, f.Trace), ID: f.ID, Type: f.Command, Target: f.Target, RequestID: f.Request, App: f.App, Actor: f.Actor, Branch: f.Branch, Args: f.Args})
	if res.Common.Code >= 300 {
		return liveservice.RejectedFrame{Type: "rejected", ID: f.ID, Code: res.Common.Code, Message: res.Common.Message, ErrorCode: res.Common.ErrorCode, Problems: res.Problems}
	}
	return liveservice.AckFrame{Type: "ack", ID: f.ID, Stream: res.Stream, Target: targetIfMade(f.Target, res.Target), Seq: res.Seq, Duplicate: res.Duplicate, Request: res.RequestID}
}

// targetIfMade is the target's id when the command made it.
func targetIfMade(sent, target string) string {
	if sent == "" {
		return target
	}
	return ""
}

type subSink struct {
	c   *conn
	sub string
}

func (s subSink) Snapshot(data any, pos live.Position) {
	s.c.Send(liveservice.SnapshotFrame{Type: "snapshot", Sub: s.sub, Pos: pos, Data: data})
}
func (s subSink) Change(delta live.Delta, pos live.Position) {
	s.c.Send(liveservice.ChangeFrame{Type: "change", Sub: s.sub, Pos: pos, Delta: delta})
}
func (s subSink) Failed(resp features.ServiceResponse) {
	s.c.unsubscribe(s.sub)
	s.c.Send(liveservice.SubErrorFrame{Type: "subError", Sub: s.sub, Code: resp.Code, Message: resp.Message, ErrorCode: resp.ErrorCode})
}

func (c *conn) subscribe(f liveservice.SubscribeFrame) {
	fail := func(code uint16, message, errorCode string) {
		c.Send(liveservice.SubErrorFrame{Type: "subError", Sub: f.Sub, Code: code, Message: message, ErrorCode: errorCode})
	}
	if c.svc.subs == nil {
		fail(http.StatusServiceUnavailable, "queries are not available", "")
		return
	}
	base, refused := c.ArgsFor(f.Tenant)
	if c.guests != nil && f.Tenant == "" {
		// a guest's tenantless query (forge 68d-2, guest.home) runs as
		// their session, which subscribe.Open lets only such a query use
		base, refused = c.args, nil
	}
	if refused != nil {
		fail(refused.Code, refused.Message, refused.ErrorCode)
		return
	}
	c.mu.Lock()
	if old := c.subs[f.Sub]; old != nil {
		old() // a resubscribe replaces the subscription
	}
	if len(c.subs) >= c.svc.maxSubscriptions() {
		c.mu.Unlock()
		fail(http.StatusTooManyRequests, "this connection holds too many subscriptions", "too_many_subscriptions")
		return
	}
	ctx, cancel := context.WithCancel(c.args.Context())
	c.subs[f.Sub] = cancel
	c.mu.Unlock()
	args := withTrace(base, ctx, f.Trace)
	if resp := c.svc.subs.Open(subscribe.OpenArgs{ServiceArgs: args, Query: f.Query, Params: f.Params, After: f.After, Sink: subSink{c, f.Sub}, Direct: true}); resp != nil {
		c.unsubscribe(f.Sub)
		fail(resp.Code, resp.Message, resp.ErrorCode)
	}
}

func (c *conn) unsubscribe(sub string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if cancel := c.subs[sub]; cancel != nil {
		cancel()
		delete(c.subs, sub)
	}
}

func (c *conn) setPresence(f liveservice.PresenceFrame) {
	if c.svc.presence == nil || !presence.ValidObject(f.Object) || c.forModel() {
		return
	}
	args, refused := c.ArgsFor(f.Tenant)
	if refused != nil || (c.guests != nil && !presence.GuestObject(args, f.Object)) {
		return
	}
	ctx := c.args.Context()
	key := strconv.FormatUint(args.Principal.TenantID, 10) + "|" + f.Object
	c.presenceMu.Lock()
	defer c.presenceMu.Unlock()
	if f.Leave {
		c.mu.Lock()
		delete(c.presence, key)
		c.mu.Unlock()
		c.svc.presence.Clear(ctx, args.Principal.TenantID, f.Object, c.id)
		return
	}
	c.mu.Lock()
	c.presence[key] = held{args: args, object: f.Object, state: f.State}
	c.mu.Unlock()
	if err := c.svc.presence.Set(ctx, args.Principal, f.Object, c.id, f.State); err != nil {
		log.Error(ctx, err, "cannot set presence in %s", f.Object)
	}
}

// presenceLoop refreshes the connection's presence before it expires.
func (c *conn) presenceLoop(ctx context.Context) {
	if c.svc.presence == nil {
		return
	}
	tick := time.NewTicker(c.svc.presenceEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			c.mu.Lock()
			keys := make([]string, 0, len(c.presence))
			for key := range c.presence {
				keys = append(keys, key)
			}
			c.mu.Unlock()
			for _, key := range keys {
				c.refreshPresence(ctx, key)
			}
		}
	}
}

// refreshPresence writes the presence held under key again, if the
// connection still holds it.
func (c *conn) refreshPresence(ctx context.Context, key string) {
	c.presenceMu.Lock()
	defer c.presenceMu.Unlock()
	c.mu.Lock()
	h, ok := c.presence[key]
	c.mu.Unlock()
	if ok {
		_ = c.svc.presence.Set(ctx, h.args.Principal, h.object, c.id, h.state)
	}
}

func (c *conn) call(f liveservice.CallFrame) {
	end := func(code uint16, message, errorCode string) {
		c.Send(liveservice.EndFrame{Type: "end", ID: f.ID, Code: code, Message: message, ErrorCode: errorCode})
	}
	var call *live.Call
	if c.svc.reg != nil {
		for _, k := range live.Calls.All(c.svc.reg) {
			if k.ID == f.Call {
				call = &k
				break
			}
		}
	}
	if call == nil {
		end(http.StatusNotFound, "there is no call "+f.Call, "unknown_call")
		return
	}
	base, refused := c.ArgsFor(f.Tenant)
	if refused != nil {
		end(refused.Code, refused.Message, refused.ErrorCode)
		return
	}
	if base.Principal.Guest && !call.Guests {
		f := live.NotForGuests(base, "the call "+call.ID)
		end(f.Code, f.Message, f.ErrorCode)
		return
	}
	if c.forModel() && call.Model != live.ModelMay {
		f := live.NotForModels(base, "the call "+call.ID)
		end(f.Code, f.Message, f.ErrorCode)
		return
	}
	c.mu.Lock()
	if len(c.calls) >= c.svc.maxCalls {
		c.mu.Unlock()
		end(http.StatusTooManyRequests, "too many calls at once", "busy")
		return
	}
	ctx, cancel := context.WithCancel(c.args.Context())
	c.calls[f.ID] = cancel
	c.mu.Unlock()
	go func() {
		defer func() {
			c.mu.Lock()
			delete(c.calls, f.ID)
			c.mu.Unlock()
			cancel()
		}()
		args := withTrace(base, ctx, f.Trace)
		var step *metrics.Timing
		args.Ctx, step = metrics.Begin(args.Ctx, metrics.KindCall, f.Call)
		var held *dataclass.Holder
		if c.forModel() {
			args.Ctx, held = dataclass.With(args.Ctx)
		}
		closed := func() bool { return held.Set().Has(dataclass.Closed) }
		resp := call.Run(live.CallRun{ServiceArgs: args, Args: f.Args, Connection: c.id, Emit: func(event string, data any) {
			if closed() {
				return // refused as a whole at its end
			}
			c.Send(liveservice.EventFrame{Type: "event", ID: f.ID, Event: event, Data: data})
		}})
		if closed() {
			resp = live.ClosedToAI(args)
		}
		if resp != nil && resp.Code >= 300 {
			outcome := "refused"
			if resp.Code >= 500 {
				outcome = "failed"
			}
			step.End(outcome)
			end(resp.Code, resp.Message, resp.ErrorCode)
			return
		}
		step.End("ok")
		end(http.StatusOK, "", "")
	}()
}
