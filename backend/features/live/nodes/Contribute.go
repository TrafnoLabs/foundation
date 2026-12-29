package livenodes

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// recordsProjector keeps applications' records (records/data.Projector).
const recordsProjector = "records.record"

const source = "live"

func node(reg *extensions.Registry, order int, t cognition.NodeType) {
	t.Order, t.Source = order, source
	if t.Category == "" {
		t.Category = "Commands"
	}
	cognition.Nodes.Register(reg, t)
}

func declared(config json.RawMessage, first ...cognition.Pin) (cognition.Pins, error) {
	fields, err := cognition.DeclaredPins(config)
	if err != nil {
		return cognition.Pins{}, err
	}
	return cognition.Pins{Out: append(first, fields...)}, nil
}

const fieldsSchema = `{"type":"object","properties":{"outputs":{"type":"array","title":"Fields","description":"Fields read from it as their own pins","items":{"type":"object","properties":{
  "id":{"type":"string","title":"ID"},"name":{"type":"string","title":"Name"},"type":{"type":"string","title":"Type"},"description":{"type":"string","title":"Description"}}}}}}`

// Contribute registers the kinds and nodes; deps returns their
// dependencies once made.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	idFor := func(field string, id func(string) string) func(json.RawMessage, string) ([]string, error) {
		return func(spec json.RawMessage, owner string) ([]string, error) {
			var s map[string]any
			_ = json.Unmarshal(spec, &s)
			name, _ := s[field].(string)
			if name == "" {
				return nil, fmt.Errorf("the spec names no %s", field)
			}
			if app, ok := strings.CutPrefix(owner, "app:"); ok {
				return []string{id(app + "." + name), id(name)}, nil
			}
			return []string{id(name)}, nil
		}
	}
	for i, k := range []cognition.Kind{
		{Descriptor: extensions.Descriptor{ID: KindCommand}, Title: "Command", Events: []string{OnCommand}, Pure: true,
			Description: "Decides a command: from its args and its target's state, the events to commit (Emit event), or problems (Reject). It may read but has no other side effects, and is registered as the command its spec names when published.",
			Returns:     "the events to commit, or problems", Spec: json.RawMessage(commandSpecSchema), IDFor: idFor("command", CommandGraphID),
			Host: func(features.ServiceArgs, cognition.Graph, cognition.Values) (any, func() any) {
				h := &CommandHost{}
				return h, func() any { return h }
			}},
		{Descriptor: extensions.Descriptor{ID: KindAction}, Title: "Server action", Events: []string{cognition.EventCall},
			Description: "Server logic with typed inputs and outputs, called from handlers and other graphs with Call graph; it changes data only by sending commands, and may call outside services.",
			Returns:     "its declared outputs",
			Host: func(features.ServiceArgs, cognition.Graph, cognition.Values) (any, func() any) {
				h := &TestSender{}
				return h, func() any { return h }
			}},
		{Descriptor: extensions.Descriptor{ID: KindQuery}, Title: "Query", Events: []string{OnQuery}, Pure: true,
			Description: "A live query: from its params, a result read from projections, with no side effects. It is registered as the query its spec names when published, and every subscription to it runs it again when what it read changes.",
			Returns:     "the result (Return's output result)", Spec: json.RawMessage(querySpecSchema), IDFor: idFor("query", QueryGraphID),
			Host: func(features.ServiceArgs, cognition.Graph, cognition.Values) (any, func() any) {
				h := &QueryHost{Pos: live.Position{}}
				return h, func() any { return h }
			}},
		{Descriptor: extensions.Descriptor{ID: KindProjector}, Title: "Projector", Events: []string{OnFold}, Pure: true,
			Description: "Folds one event of an app's records into a projection's value: from the key's current state and the event, its new state, with no side effects. Named by the app's manifest as a projector, the live core keeps the projection current while the app is installed, and the app's queries read it with Read projection as app.<appId>.<name>.",
			Returns:     "the key's new state (Return's output value); nothing deletes the key"},
		{Descriptor: extensions.Descriptor{ID: KindTrigger}, Title: "Trigger", Events: []string{OnEvent, OnSchedule, OnWebhook, "records.onChanged", "connector.on", "apps.onBranchMerged"},
			Description: "Runs in the background, as its app's own principal, when an event is committed or on a schedule. Named by the app's manifest as a trigger, it runs only while the app is installed, each event or tick once, as a durable job.", Returns: "nothing"},
	} {
		k.Order, k.Source = 100+i*10, source
		cognition.Kinds.Register(reg, k)
	}

	node(reg, 500, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: OnCommand}, Title: "On command", Category: "Events", Event: true, Kinds: []string{KindCommand},
		Description: "Starts a command graph when its command is sent: its args, its target's id and the target's projected state",
		Example:     "On command counter.increment, reading args.by and state.value",
		Config:      json.RawMessage(fieldsSchema),
		PinsFor: func(config json.RawMessage) (cognition.Pins, error) {
			return declared(config, cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("args", "Args", "json", "The command's args"),
				cognition.DataPin("state", "State", "json", "The target's projected state; nothing before its first event"),
				cognition.DataPin("target", "Target", "string", "The target's id"))
		},
	})
	node(reg, 510, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "live.emit"}, Title: "Emit event", Kinds: []string{KindCommand},
		Description: "Decides one event for the command to commit; the target's projector folds it into the new state. Given another target's id (of the same type, in the same area) and its projection, the event goes to that target instead, committed with the command's own events or not at all (game V36: a ship's hold filled from a storage building)",
		Example:     "Emit event incremented with data {by: 1}",
		Examples:    cognition.ConfigExample("live.emit", `{"event":"incremented"}`),
		Config:      json.RawMessage(`{"type":"object","properties":{"event":{"type":"string","title":"Event","description":"The event's type, one of the spec's events"},"projection":{"type":"string","title":"Projection","description":"The projection another target's state is read from, so the commit expects it unchanged; needed with a target"}},"required":["event"]}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), {ID: "data", Name: "Data", Type: cognition.Any, Optional: true, Description: "The event's data"},
				{ID: "target", Name: "Target", Type: "string", Optional: true, Description: "Another target's id, of the command target's type and area; the command's own target when empty"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Event, Projection string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			h, ok := x.Host.(*CommandHost)
			if !ok {
				return nil, "", fmt.Errorf("Emit event runs only in a command graph")
			}
			if !live.ValidToken(c.Event) {
				return nil, "", fmt.Errorf("%q is not an event type", c.Event)
			}
			ev := live.NewEvent{Type: c.Event, Data: in["data"]}
			if id, _ := cognition.Get[string](in, "target"); id != "" && h.Decision != nil && id != h.Decision.Target.ID {
				if !live.ValidToken(id) {
					return nil, "", fmt.Errorf("%q is not a target id", id)
				}
				t := live.Target{Area: h.Decision.Target.Area, Type: h.Decision.Target.Type, ID: id}
				if c.Projection == "" {
					return nil, "", fmt.Errorf("an event for another target needs the projection its state is read from")
				}
				if h.Decision.Read != nil {
					if _, err := h.Decision.Read(c.Projection, t); err != nil {
						return nil, "", err
					}
				}
				ev.Target = &t
			}
			h.Events = append(h.Events, ev)
			return nil, cognition.Then, nil
		},
	})
	node(reg, 520, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "live.reject"}, Title: "Reject", Kinds: []string{KindCommand},
		Description: "Refuses the command with a problem, in words a model can act on, and ends the run; nothing is committed",
		Example:     "Reject \"a node cannot be joined to itself\" when source == target",
		Config:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","title":"Path","description":"What is wrong, e.g. args.target"},"fix":{"type":"string","title":"Fix","description":"How to fix it"},"code":{"type":"string","title":"Code","description":"An error code a caller can test, such as head_moved; command_rejected when left out"}}}`),
		Pins: cognition.Pins{In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("message", "Message", "string", "Why the command is refused"),
			{ID: "problems", Name: "Problems", Type: "json", Optional: true, Description: "Several problems instead, each at what it is about: [{path, message, fix, code}]; with none, Message is the problem"}}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Path, Fix, Code string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			h, ok := x.Host.(*CommandHost)
			if !ok {
				return nil, "", fmt.Errorf("Reject runs only in a command graph")
			}
			var many []live.Problem
			if raw, err := json.Marshal(in["problems"]); err == nil {
				_ = json.Unmarshal(raw, &many)
			}
			if len(many) > 0 {
				h.Problems = append(h.Problems, many...)
				return nil, "", nil
			}
			msg, _ := cognition.Get[string](in, "message")
			h.Problems = append(h.Problems, live.Problem{Code: c.Code, Path: c.Path, Message: msg, Fix: c.Fix})
			return nil, "", nil
		},
	})
	node(reg, 530, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "live.sendCommand"}, Title: "Send command", Effects: true,
		Description: "Sends a command to change data, as the user (in a handler) or the run's principal, and continues by OK or Rejected. Everyone's queries over the target change once its events are projected.",
		Example:     "Send command counter.increment to target main with args {by: 1}, and Toast its message when Rejected",
		Examples:    cognition.ConfigExample("live.sendCommand", `{"command":"counter.increment","target":"main"}`),
		Config: json.RawMessage(`{"type":"object","properties":{"command":{"type":"string","title":"Command","description":"The command type, e.g. counter.increment (live.listCommands)"},
			"target":{"type":"string","title":"Target","description":"The object's id when the Target input is unconnected"}},"required":["command"]}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), {ID: "target", Name: "Target", Type: "string", Optional: true, Description: "The id of the object to change; the config's when unconnected"},
				{ID: "args", Name: "Args", Type: cognition.Any, Optional: true, Description: "The command's args, an object"},
				{ID: "command", Name: "Command", Type: "string", Optional: true, Description: "The command type when it is known only at run time (a generic view's prop naming an app's command); the config's when unconnected or empty"}},
			Out: []cognition.Pin{cognition.ExecPin("ok", "OK"), cognition.ExecPin("rejected", "Rejected"),
				cognition.DataPin("problems", "Problems", "json", "Why it was refused: [{path, message, fix}]"),
				cognition.DataPin("message", "Message", "string", "The refusal's first message")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Command, Target string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			target, _ := cognition.Get[string](in, "target")
			if target == "" {
				target = c.Target
			}
			if cmd, _ := cognition.Get[string](in, "command"); cmd != "" {
				c.Command = cmd
			}
			sender, ok := x.Host.(Sender)
			if !ok {
				d := deps()
				if d.Bus == nil && bus.DryOf(x.Context()) == nil {
					return nil, "", fmt.Errorf("there is no command bus")
				}
				sender = busSender{args: x.ServiceArgs, bus: d.Bus}
			}
			args := in["args"]
			if args == nil {
				args = map[string]any{}
			}
			problems, fail := sender.Command(c.Command, target, args)
			if fail != nil {
				msg := fail.Message
				if len(problems) > 0 {
					msg = problems[0].Message
				}
				if problems == nil {
					problems = []live.Problem{{Message: msg}}
				}
				return cognition.Values{"problems": problems, "message": msg}, "rejected", nil
			}
			return cognition.Values{"problems": []live.Problem{}, "message": ""}, "ok", nil
		},
	})
	node(reg, 535, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "live.sendCommands"}, Title: "Send commands together", Effects: true, Kinds: []string{KindAction},
		Description: "Sends several commands as one commit, as the run's principal: all of them, or none when any is refused. Each is decided on what the ones before it leave, and they may belong to different apps, such as a shop's order marked paid and its entry in the books. Continues by OK or Rejected; all of them must change records (one area).",
		Example:     "Send together store.order.paid to the order and billing.entry.post with the sale's entry, so that neither happens without the other",
		Tags:        []string{"batch", "transaction", "atomic"},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("commands", "Commands", "json", "What to send, in order: [{command, target, args}]")},
			Out: []cognition.Pin{cognition.ExecPin("ok", "OK"), cognition.ExecPin("rejected", "Rejected"),
				cognition.DataPin("problems", "Problems", "json", "Why it was refused: [{path, message, fix}], a path starting ops.<number of the command, from 0>"),
				cognition.DataPin("message", "Message", "string", "The refusal's first message"),
				cognition.DataPin("refused", "Refused", "string", "The command that refused, empty when none did")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			raw, err := json.Marshal(in["commands"])
			if err != nil {
				return nil, "", err
			}
			var ops []live.Op
			if err := json.Unmarshal(raw, &ops); err != nil || len(ops) == 0 {
				return nil, "", fmt.Errorf("commands is a list of {command, target, args}, with at least one")
			}
			problems, fail := SendTogether(x, deps().Bus, ops)
			if fail == nil {
				return cognition.Values{"problems": []live.Problem{}, "message": "", "refused": ""}, "ok", nil
			}
			msg, refused := fail.Message, ""
			if len(problems) == 0 {
				problems = []live.Problem{{Message: msg}}
			} else {
				msg = problems[0].Message
				var i int
				if n, _ := fmt.Sscanf(problems[0].Path, "ops.%d", &i); n == 1 && i < len(ops) {
					refused = ops[i].Command
				}
			}
			return cognition.Values{"problems": problems, "message": msg, "refused": refused}, "rejected", nil
		},
	})
	node(reg, 540, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "live.readProjection"}, Title: "Read projection", Category: "Data",
		Description: "Reads one value of a projection by its key (\"<type>.<id>\"), or several at once by a list of keys; a query graph runs again when one changes",
		Example:     "Read projection counter.value at counter.main, giving {value}",
		Examples:    cognition.ConfigExample("live.readProjection", `{"projector":"counter.value"}`),
		Config:      json.RawMessage(`{"type":"object","properties":{"projector":{"type":"string","title":"Projector","description":"e.g. counter.value"}},"required":["projector"]}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{{ID: "key", Name: "Key", Type: "string", Optional: true, Description: "The key, \"<type>.<id>\""},
				{ID: "keys", Name: "Keys", Type: "json", Optional: true, Description: "Several keys to read in one go, a list; Values then holds what was found"}},
			Out: []cognition.Pin{cognition.DataPin("value", "Value", "json", "The value; nothing when absent"), cognition.DataPin("exists", "Exists", "bool", "Whether the key has a value"),
				cognition.DataPin("values", "Values", "json", "Of Keys, an object of the values by their keys, without the absent ones")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Projector string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			if c.Projector == recordsProjector && dataclass.IsForModel(x.Context()) {
				// raw records, which only the record nodes tell the closed of
				return nil, "", fmt.Errorf("a connected program cannot read %s; use Get record", c.Projector)
			}
			key, _ := cognition.Get[string](in, "key")
			keys := []string{}
			if list, ok := in["keys"].([]any); ok {
				for _, k := range list {
					if k, ok := k.(string); ok && k != "" {
						keys = append(keys, k)
					}
				}
			}
			if in["key"] == nil && in["keys"] == nil {
				return nil, "", fmt.Errorf("give the key to read, or keys")
			}
			d := deps()
			if d.Store == nil {
				return nil, "", fmt.Errorf("there is no projection store")
			}
			get := d.Store.Get
			if dry := bus.DryOf(x.Context()); dry != nil {
				get = dry.Get // a sandboxed run's own events over the projection (forge 06f)
			} else if st, ok := d.Store.(settlesOnce); ok {
				// A projector's first read in this process waits for it to
				// fold its stream (forge 26d-4)
				st.SettleOnce(x.Context(), x.Principal.TenantID, c.Projector, 5*time.Second)
			}
			read := func(key string) (any, bool, error) {
				v, ok, err := get(x.Context(), x.Principal.TenantID, c.Projector, key)
				if err != nil {
					return nil, false, err
				}
				if q, isQ := x.Host.(*QueryHost); isQ {
					read := Read{Projector: c.Projector, Key: key, Checked: true}
					if ok && v.Value != nil {
						read.Seq = v.Seq
					}
					q.Reads = append(q.Reads, read)
					if ok {
						q.Pos = q.Pos.Merge(v.Position())
					}
				}
				var value any
				if ok && v.Value != nil {
					_ = json.Unmarshal(v.Value, &value)
				}
				return value, ok && v.Value != nil, nil
			}
			out := cognition.Values{"value": nil, "exists": false, "values": map[string]any{}}
			if key != "" {
				value, ok, err := read(key)
				if err != nil {
					return nil, "", err
				}
				out["value"], out["exists"] = value, ok
			}
			values := map[string]any{}
			for _, k := range keys {
				value, ok, err := read(k)
				if err != nil {
					return nil, "", err
				}
				if ok {
					values[k] = value
				}
			}
			out["values"] = values
			return out, "", nil
		},
	})
	node(reg, 545, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "live.rerunAt"}, Title: "Rerun at", Category: "Data", Kinds: []string{KindQuery},
		Description: "Passes a query's answer through and runs the query again at a moment, for an answer that changes with the clock though nothing it read changes: available turning busy when a meeting starts, a status ending, a task falling due. Given several moments, the earliest counts; a moment already past runs it again within a second. Wire the answer through it to the Return node.",
		Example:     "Rerun at the earliest until of the people's states, so Available turns In a meeting at 3 PM",
		Tags:        []string{"time", "clock", "query", "live", "rerun"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "value", Name: "Value", Type: cognition.Any, Description: "The query's answer, passed through"},
				{ID: "at", Name: "At", Type: cognition.Any, Optional: true, Description: "When to run again: an instant (RFC 3339) or a list of them; empty ones are skipped"},
			},
			Out: []cognition.Pin{{ID: "value", Name: "Value", Type: cognition.Any, Description: "The answer, unchanged"}},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var ats []any
			switch v := in["at"].(type) {
			case []any:
				ats = v
			case nil:
			default:
				ats = []any{v}
			}
			var earliest time.Time
			for _, a := range ats {
				s, _ := a.(string)
				if s == "" {
					continue
				}
				t, err := time.Parse(time.RFC3339Nano, s)
				if err != nil {
					return nil, "", fmt.Errorf("at: %q is not an instant like 2026-12-05T15:00:00Z", s)
				}
				if earliest.IsZero() || t.Before(earliest) {
					earliest = t
				}
			}
			if q, isQ := x.Host.(*QueryHost); isQ && !earliest.IsZero() && (q.RerunAt.IsZero() || earliest.Before(q.RerunAt)) {
				q.RerunAt = earliest
			}
			return cognition.Values{"value": in["value"]}, "", nil
		},
	})
	node(reg, 550, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "live.runQuery"}, Title: "Run query", Category: "Data", Volatile: true,
		Description: "Reads a query's result once, now (live.listQueries). For data a page displays, bind the query instead: bindings stay live. Quiet gives no data and ok false, rather than failing, when the query does not exist or refuses the run's principal: for another app's query used only when it is installed.",
		Example:     "Run query board.graph with {id: main} to check a node exists before connecting",
		Examples:    cognition.ConfigExample("live.runQuery", `{"query":"board.graph"}`),
		Config:      json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","title":"Query"},"quiet":{"type":"boolean","title":"Quiet","description":"Give no data and ok false when the query is missing or refused, instead of failing"}},"required":["query"]}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{{ID: "params", Name: "Params", Type: cognition.Any, Optional: true, Description: "The query's params, an object"}},
			Out: []cognition.Pin{cognition.DataPin("data", "Data", "json", "The query's result"),
				cognition.DataPin("ok", "OK", "bool", "Whether the query answered; false only when quiet and it did not")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct {
				Query string
				Quiet bool
			}
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			d := deps()
			if d.Subscriptions == nil {
				return nil, "", fmt.Errorf("there are no queries")
			}
			params := in["params"]
			if params == nil {
				params = map[string]any{}
			}
			raw, _ := json.Marshal(params)
			data, _, fail := d.Subscriptions.Once(x.ServiceArgs, c.Query, raw)
			if fail != nil {
				if c.Quiet {
					return cognition.Values{"data": nil, "ok": false}, "", nil
				}
				return nil, "", fmt.Errorf("%s", fail.Message)
			}
			return cognition.Values{"data": data, "ok": true}, "", nil
		},
	})
	node(reg, 555, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "live.currentUser"}, Title: "Current user", Category: "Data",
		Description: "Who the run is for: the user who sent the event, command or query (ids as text, as a relation to user holds them); no user for background work. Also what kind of principal it is, the agent's id when an agent runs it, that agent's own record (an agent may always read its own definition, such as its autonomy), and that agent run's reach: the subjects it was started on, which a host's tools confine its writes to; whose memory an agent's run may search, and whether the user is the tenant's Owner",
		Example:     "Current user's id as a new task's assignee",
		Pins: cognition.Pins{Out: []cognition.Pin{
			cognition.DataPin("user", "User", "string", "The user's id; empty for background work"),
			cognition.DataPin("tenant", "Tenant", "string", "The tenant's id"),
			cognition.DataPin("kind", "Kind", "string", "user, app, agent, service or anonymous"),
			cognition.DataPin("agent", "Agent", "string", "The agent's id (its record's) when an agent runs it; else empty"),
			cognition.DataPin("agentRecord", "Agent record", "json", "The record defining the agent when an agent runs it (its fields by id, with _id and _entity), read whatever the agent's own grants; else null"),
			cognition.DataPin("reach", "Reach", "json", "An agent run's subjects, [{entity, id}], when its run is confined to them; else an empty list (not confined)"),
			cognition.DataPin("memoryOf", "Memory of", "string", "The user id whose Chronicle memory an agent's run may search; empty when none, and for every other principal"),
			cognition.DataPin("owner", "Owner", "bool", "Whether the user holds the tenant's Owner role (or is the Super Administrator), as row rules' principal.owner says"),
			cognition.DataPin("guest", "Guest", "bool", "Whether the user is a guest of the tenant, as row rules' principal.guest says (a guest's messages carry standing guest)"),
			cognition.DataPin("byChat", "By the chat", "bool", "Whether a chat round is doing this for the person, through a tool, rather than the person themselves: for a step only a person's own press may take"),
			cognition.DataPin("secondStep", "Second step", "bool", "Whether the user signs in with a second step, as row rules' principal.secondStep() says, so that a page can say why something is not shown; true for every principal that is no person"),
			cognition.DataPin("workspace", "Workspace", "string", "The workspace this was asked for in, for a record to keep when the work goes on later and to give to Call graph then; empty when it was asked for in none")}},
		Run: func(x *cognition.Exec, _ cognition.Values) (cognition.Values, string, error) {
			p := x.Principal
			user, agent := "", ""
			if p.Kind == features.PrincipalUser {
				user = strconv.FormatUint(p.UserID, 10)
			}
			var record any
			if p.Kind == features.PrincipalAgent {
				agent = strconv.FormatUint(p.AgentID, 10)
				info, ok, err := authz.FindAgent(x.Context(), p.TenantID, p.AgentID)
				if err != nil {
					return nil, "", err
				}
				if ok {
					r := make(map[string]any, len(info.Record)+1)
					for k, v := range info.Record {
						r[k] = v
					}
					r["_entity"] = info.Entity
					record = r
				}
			}
			reach := []any{}
			for _, k := range p.ReachKeys() {
				if e, id, ok := strings.Cut(k, ":"); ok {
					reach = append(reach, map[string]any{"entity": e, "id": id})
				}
			}
			memoryOf := ""
			if p.Kind == features.PrincipalAgent && p.MemoryOf != 0 {
				memoryOf = strconv.FormatUint(p.MemoryOf, 10)
			}
			return cognition.Values{"user": user, "tenant": strconv.FormatUint(p.TenantID, 10), "kind": string(p.Kind), "agent": agent, "agentRecord": record, "reach": reach,
				"memoryOf": memoryOf, "owner": authz.IsOwner(x.Context(), p), "guest": p.Guest, "byChat": x.Meta.RoundID != 0,
				"secondStep": authz.HasSecondStep(x.Context(), p), "workspace": x.Meta.Workspace.String()}, "", nil
		},
	})
	node(reg, 560, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: OnQuery}, Title: "On query", Category: "Events", Event: true, Kinds: []string{KindQuery},
		Description: "Starts a query graph when the query is read: its params. Return its result as the output result.",
		Example:     "On query with param id, feeding \"counter.\" + id to Read projection",
		Config:      json.RawMessage(fieldsSchema),
		PinsFor: func(config json.RawMessage) (cognition.Pins, error) {
			return declared(config, cognition.ExecPin(cognition.Then, ""), cognition.DataPin("params", "Params", "json", "The query's params"))
		},
	})
	node(reg, 570, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: OnFold}, Title: "On fold", Category: "Events", Event: true, Kinds: []string{KindProjector},
		Description: "Starts a projector graph for one record event: the key's current state, the event and the record. Return the new state as the output value; nothing deletes the key.",
		Example:     "On fold of message created: Return {count: (state.count ?? 0) + 1, last: event.id}",
		Pins: cognition.Pins{Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("state", "State", "json", "The key's current state; nothing before its first event"),
			cognition.DataPin("event", "Event", "json", "The event: {type (created, updated, deleted…), entity, id (the record's), data, user, time, seq}"),
			cognition.DataPin("record", "Record", "json", "The record as projected at or after the event, with its fields by id; nothing once deleted"),
			cognition.DataPin("key", "Key", "string", "The key the event folds into")}},
	})
	node(reg, 600, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: OnEvent}, Title: "On event", Category: "Events", Event: true, Kinds: []string{KindTrigger},
		Description: "Starts a trigger, in the background as the app's own principal, once for each event of a type the app's own command graphs commit (area app_<appId>); for records' changes use On record changed",
		Example:     "On event counter.incremented to post the new value to a log",
		Examples:    cognition.ConfigExample(OnEvent, `{"type":"counter","events":["incremented"]}`),
		Config:      json.RawMessage(onEventSchema),
		Pins: cognition.Pins{Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("event", "Event", "json", "The committed event: {type, target, data, userId, time, …}"),
			cognition.DataPin("data", "Data", "json", "The event's data"),
			cognition.DataPin("type", "Type", "string", "The event's type"),
			cognition.DataPin("target", "Target", "string", "The id of the event's target")}},
	})
	node(reg, 601, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: OnSchedule}, Title: "On schedule", Category: "Events", Event: true, Kinds: []string{KindTrigger},
		Description: "Starts a trigger, in the background as the app's own principal, on a schedule: every interval (every: 5m) or at a time of day (at: 08:00, in a time zone); one run per tick across every server",
		Example:     "On schedule at 08:00 Europe/Paris to send a digest",
		Examples:    cognition.ConfigExample(OnSchedule, `{"every":"15m"}`),
		Config:      json.RawMessage(OnScheduleSchema),
		Pins: cognition.Pins{Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("event", "Event", "json", "The tick: {time}"),
			cognition.DataPin("time", "Time", "string", "When the tick was due, RFC 3339 in UTC")}},
	})
	node(reg, 602, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: OnWebhook}, Title: "On webhook", Category: "Events", Event: true, Kinds: []string{KindTrigger},
		Description: "Starts a trigger when its webhook is called", Example: "On webhook from the payment provider",
		Pins: cognition.Pins{Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("event", "Event", "json", "What started it")}},
	})
	contributeTriggers(reg)
}

// settlesOnce is a projection store that can wait for a projector's first
// fold (project.Projections).
type settlesOnce interface {
	SettleOnce(ctx context.Context, tenant uint64, projector string, wait time.Duration)
}
