package stripetest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/payments"
)

var log = logging.In("payments").Tags("stripetest")

// CallID is the live call that drives a test server connection.
const CallID = "stripetest.call"

// CallArgs are stripetest.call's arguments.
type CallArgs struct {
	Connection string          `json:"connection"`
	Control    bool            `json:"control"` // stripetest.control@1, else payments.stripe@1
	Operation  string          `json:"operation"`
	Args       json.RawMessage `json:"args"`
}

// Call runs one operation on a Stripe test server connection through the
// connector bus, as the caller, who must be allowed to use it.
func Call(args features.ServiceArgs, d connections.Deps, a CallArgs) (json.RawMessage, error) {
	c, ok, err := connections.Get(args.Context(), d.Projections, args.Principal.TenantID, a.Connection)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, log.Code("connection_not_found").Errorf("there is no connection %s", a.Connection)
	}
	if c.Type != TypeID {
		return nil, log.Code("not_stripetest").Errorf("connection %s is not a Stripe test server", a.Connection)
	}
	if err := d.CheckUse(args, c); err != nil {
		return nil, err
	}
	contract := payments.ContractRef
	if a.Control {
		contract = ControlRef
	}
	if len(a.Args) == 0 {
		a.Args = json.RawMessage(`{}`)
	}
	out, e := d.Dispatcher.Call(args, connectors.Call{Contract: contract, Operation: a.Operation, Connection: a.Connection, Args: a.Args})
	if e != nil {
		return nil, e
	}
	return out, nil
}

// StateQuery is the live query of a test server account's state.
const StateQuery = "stripetest.state"

// ContributeLive registers stripetest.call, for `forge stripetest`: one
// operation on a test server connection, ending with one result event (the
// operation's result) or the connector's error; and stripetest.state, the
// account's state kept current (forge 55b).
func ContributeLive(reg *extensions.Registry, deps func() connections.Deps) {
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: CallID, Source: TypeID}, Title: "Drive the Stripe test server",
		Description: "Runs one operation on a Stripe test server connection: {connection, control, operation, args}, control choosing stripetest.control@1 (pay, failPayment, expire, renew, failRenewal, trialLeft, portalCancel, portalCard, payout, adjust, fail, state) over payments.stripe@1. Ends with one result event, the operation's result.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a CallArgs
			if err := json.Unmarshal(c.Args, &a); err != nil || a.Connection == "" || a.Operation == "" {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("stripetest.call needs a connection and an operation"))
			}
			out, err := Call(c.ServiceArgs, deps(), a)
			if err != nil {
				if ce, ok := err.(*connectors.Error); ok {
					return c.Fail(http.StatusBadGateway, log.Code(ce.Code).Errorf("%s", ce.Message))
				}
				return c.Fail(http.StatusForbidden, err)
			}
			c.Emit("result", out)
			return nil
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: StateQuery, Source: TypeID}, Title: "Stripe test server account",
		Description: "A Stripe test server connection's account as stripetest.control's state gives it, kept current: {events, objects, balance, faults}.",
		Params: json.RawMessage(`{"type":"object","properties":{
  "connection":{"type":"string","description":"The stripe.test connection's id"}},"required":["connection"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"connection":"120500000000000001"}`)},
		Action:   "connection.read",
		Model:    live.ModelNever,
		Run: func(f live.Feed) error {
			var p struct {
				Connection string `json:"connection"`
			}
			_ = json.Unmarshal(f.Params(), &p)
			read := func() (json.RawMessage, error) {
				return Call(f.Args(), deps(), CallArgs{Connection: p.Connection, Control: true, Operation: "state"})
			}
			last, err := read()
			if err != nil {
				return err
			}
			f.Snapshot(last, live.Position{})
			tick := time.NewTicker(time.Second)
			defer tick.Stop()
			for {
				select {
				case <-f.Context().Done():
					return nil
				case <-tick.C:
				}
				raw, err := read()
				if err != nil || bytes.Equal(raw, last) {
					continue
				}
				last = raw
				f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
			}
		},
	})
}
