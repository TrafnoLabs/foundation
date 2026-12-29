package searchtest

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
	"github.com/SgtFlame/foundation/backend/features/web/search"
)

var log = logging.In("web").Tags("searchtest")

// CallID is the live call that drives a test server connection.
const CallID = "searchtest.call"

// CallArgs are searchtest.call's arguments.
type CallArgs struct {
	Connection string          `json:"connection"`
	Control    bool            `json:"control"` // searchtest.control@1, else web.search@1
	Operation  string          `json:"operation"`
	Args       json.RawMessage `json:"args"`
}

// Drive runs one operation on a Web search test server connection through the
// connector bus, as the caller, who must be allowed to use it.
func Drive(args features.ServiceArgs, d connections.Deps, a CallArgs) (json.RawMessage, error) {
	c, ok, err := connections.Get(args.Context(), d.Projections, args.Principal.TenantID, a.Connection)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, log.Code("connection_not_found").Errorf("there is no connection %s", a.Connection)
	}
	if c.Type != TypeID {
		return nil, log.Code("not_searchtest").Errorf("connection %s is not a Web search test server", a.Connection)
	}
	if err := d.CheckUse(args, c); err != nil {
		return nil, err
	}
	contract := search.ContractRef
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

// StateQuery is the live query of a test server index's state.
const StateQuery = "searchtest.state"

// ContributeLive registers searchtest.call, for `forge searchtest`: one
// operation on a test server connection, ending with one result event (the
// operation's result) or the connector's error; and searchtest.state, the
// index's state kept current (forge 67a).
func ContributeLive(reg *extensions.Registry, deps func() connections.Deps) {
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: CallID, Source: TypeID}, Title: "Drive the Community test server",
		Description: "Runs one operation on a Web search test server connection: {connection, control, operation, args}, control choosing searchtest.control@1 (seed, add, fail, slow, clear, state) over web.search@1 (search, similar). Ends with one result event, the operation's result.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a CallArgs
			if err := json.Unmarshal(c.Args, &a); err != nil || a.Connection == "" || a.Operation == "" {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("searchtest.call needs a connection and an operation"))
			}
			out, err := Drive(c.ServiceArgs, deps(), a)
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
		Descriptor: extensions.Descriptor{ID: StateQuery, Source: TypeID}, Title: "Web search test server index",
		Description: "A Web search test server connection's index as searchtest.control's state gives it, kept current: {pages, added, seeds, calls, faults, slowMs}.",
		Params: json.RawMessage(`{"type":"object","properties":{
  "connection":{"type":"string","description":"The searchtest.web connection's id"}},"required":["connection"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"connection":"120500000000000001"}`)},
		Action:   "connection.read",
		Model:    live.ModelNever,
		Run: func(f live.Feed) error {
			var p struct {
				Connection string `json:"connection"`
			}
			_ = json.Unmarshal(f.Params(), &p)
			read := func() (json.RawMessage, error) {
				return Drive(f.Args(), deps(), CallArgs{Connection: p.Connection, Control: true, Operation: "state"})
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
