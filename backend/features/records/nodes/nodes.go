// Package recordsnodes is the records' Cognition node family (forge
// 003i-TaskList, documentation/Records.md › Built in slice 23): command
// graphs create, change and delete records with the write nodes, whose
// events commit with the command's own as one atomic batch; every kind
// reads records with Get record, Query and Aggregate, and a data.query
// graph runs again when the records it read change. On record changed is
// the app.trigger event for records, run by the jobs feature (forge 07a).
// Elsewhere than a command graph, a write is Send command with record.*.
package recordsnodes

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
)

const source = "records"

func node(reg *extensions.Registry, order int, t cognition.NodeType) {
	t.Order, t.Source = order, source
	if t.Category == "" {
		t.Category = "Records"
	}
	cognition.Nodes.Register(reg, t)
}

const entityConfig = `"entity":{"type":"string","title":"Entity type","description":"The entity type's id, e.g. task (entity.list)"}`

// plain turns a value into what graphs pass: maps, slices and scalars.
func plain(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}

// Contribute registers the record nodes; deps returns the records'
// dependencies once made.
func Contribute(reg *extensions.Registry, deps func() data.Deps) {
	contributeWrites(reg, deps)
	contributeWriteMany(reg, deps) // Write records (forge 73c-1)
	contributeReads(reg, deps)
	contributeFiles(reg, deps)
	contributeCopyFiles(reg, deps)
	contributeZipFiles(reg, deps)
	contributeErase(reg, deps)     // Erase deleted records (forge 83b-1)
	contributeDropFiles(reg, deps) // Drop files (forge 63c-5a)
	contributePrepare(reg, deps)   // Prepare rows (forge 40c)
	contributeParseCSV(reg)        // Parse CSV (forge 40c), its deps from SetParse
	contributeFormatCSV(reg)       // Format CSV (forge 45e)
	contributeDefinitions(reg, deps)
	contributeFindPeople(reg, deps) // Find people (forge 26l-3d)
	contributeFollow(reg, deps)     // Follow relation (forge 46a)
	contributeCan(reg, deps)        // May on record (forge 099-017)
	node(reg, 690, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "records.rankBetween"}, Title: "Rank between",
		Description: "A position (rank) between two others, for a record made in place: a new card at the top of a column has after empty and before the top card's rank. Leave after empty for the start and before empty for the end; both empty give a first rank. Moving an existing record is record.move, which computes its rank itself.",
		Example:     "Rank between nothing and the first card's position, set on Create record for a card added at the top of its column",
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.DataPin("after", "After", "string", "The rank it goes after; empty for the start"),
				cognition.DataPin("before", "Before", "string", "The rank it goes before; empty for the end"),
				{ID: "count", Name: "Count", Type: "number", Optional: true, Description: "How many are placed there, one after another, for ranks; one when unconnected, at most 500"}},
			Out: []cognition.Pin{cognition.DataPin("rank", "Rank", "string", "A rank between the two, the first of them"),
				cognition.DataPin("ranks", "Ranks", "json", "As many ranks as count says, in order")},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			after, _ := cognition.Get[string](in, "after")
			before, _ := cognition.Get[string](in, "before")
			n := 1.0
			if in["count"] != nil {
				var err error
				if n, err = cognition.Get[float64](in, "count"); err != nil {
					return nil, "", err
				}
				if n > maxWrites {
					return nil, "", fmt.Errorf("at most %d ranks are made at a time", maxWrites)
				}
			}
			made, err := records.RanksAmong(after, before, int(n))
			if err != nil {
				return nil, "", err
			}
			ranks := make([]any, len(made))
			for i, r := range made {
				ranks[i] = r
			}
			return cognition.Values{"rank": ranks[0], "ranks": ranks}, "", nil
		},
	})
	node(reg, 700, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: OnChanged}, Title: "On record changed", Category: "Events", Event: true, Kinds: []string{livenodes.KindTrigger},
		Description: "Starts a trigger, in the background as the app's own principal, once for each record of an entity type created, changed or deleted, on a type the app may read",
		Example:     "On record changed for task, when done turns true, to email the task's creator",
		Examples:    cognition.ConfigExample(OnChanged, `{"entity":"task","events":["updated"]}`),
		Config:      json.RawMessage(`{"type":"object","properties":{` + entityConfig + `,"events":{"type":"array","title":"Events","items":{"type":"string","enum":["created","updated","deleted"]},"description":"The changes it starts on; every one when empty"},"ownChanges":{"type":"boolean","title":"Own changes too","description":"Also start on changes the app itself made (its triggers, jobs and connector operations); off by default, so a trigger that changes what it watches does not run forever"},"inWorkspace":{"type":"boolean","title":"In the person's workspace","description":"Work in the workspace the person was in when they made the change, so that an agent it runs is given only the Chronicles switched on there; for a trigger that answers a person. Off by default: what is made for everybody follows nobody's workspace"}},"required":["entity"]}`),
		Pins: cognition.Pins{Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("record", "Record", "json", "The record as it is when the run starts; nothing once deleted or hidden from the app"),
			cognition.DataPin("old", "Old", "json", "The values the change replaced"),
			cognition.DataPin("values", "Values", "json", "The values the change itself set, by field id (all of a new record's): Record may hold a later change's by the time the run starts, so what a change says of itself, such as who was assigned, is read here"),
			cognition.DataPin("by", "By", "string", "The id of the user who made the change; empty for an app's or an agent's"),
			cognition.DataPin("event", "Event", "string", "created, updated or deleted"),
			cognition.DataPin("id", "ID", "string", "The record's id"),
			cognition.DataPin("seq", "Change", "string", "The change's place in the records' stream: one per change, whatever the record holds when the run starts, so a key made from it does a piece of work once for each change; Record's _seq is its latest change, which two changes close together share")}},
	})
	contributeTrigger(reg, deps)
}

// write is one write node: the record command it decides, and how its
// inputs make the command's args.
type write struct {
	id, command, title, description, example string
	config                                   string // more config properties
	in                                       []cognition.Pin
	args                                     func(c map[string]any, in cognition.Values) map[string]any
}

func contributeWrites(reg *extensions.Registry, deps func() data.Deps) {
	idPin := func(description string) cognition.Pin { return cognition.DataPin("id", "ID", "string", description) }
	expectPin := cognition.Pin{ID: "expect", Name: "Expect", Type: "number", Optional: true, Description: "The record's _seq as last shown: refused with record_changed if it moved since"}
	fieldConfig := `,"field":{"type":"string","title":"Field","description":"The list-like field's id"}`
	withExpect := func(a map[string]any, in cognition.Values) map[string]any {
		if e, ok := in["expect"]; ok && e != nil {
			a["expect"] = e
		}
		return a
	}
	writes := []write{
		{id: "records.create", command: "record.create", title: "Create record",
			description: "Creates a record of an entity type with its values by field id; fields left out get their default. Its event commits with the command's.",
			example:     "Create record task with values {title, due} from the args",
			in: []cognition.Pin{{ID: "id", Name: "ID", Type: "string", Optional: true, Description: "The new record's id; a new one when unconnected"},
				{ID: "values", Name: "Values", Type: cognition.Any, Optional: true, Description: "Field id → value"}},
			args: func(_ map[string]any, in cognition.Values) map[string]any {
				values := in["values"]
				if values == nil {
					values = map[string]any{}
				}
				return map[string]any{"values": values}
			}},
		{id: "records.update", command: "record.update", title: "Update record",
			description: "Sets some of a record's values by field id (a patch; null clears one). Its event commits with the command's.",
			example:     "Update record task at the target with {done: !state.done}",
			in:          []cognition.Pin{idPin("The record's id"), {ID: "set", Name: "Set", Type: cognition.Any, Description: "Field id → new value"}, expectPin},
			args: func(_ map[string]any, in cognition.Values) map[string]any {
				return withExpect(map[string]any{"set": in["set"]}, in)
			}},
		{id: "records.delete", command: "record.delete", title: "Delete record",
			description: "Deletes a record; its events keep its history. Its event commits with the command's.",
			example:     "Delete record task for each done task the Query found",
			in:          []cognition.Pin{idPin("The record's id"), expectPin},
			args:        func(_ map[string]any, in cognition.Values) map[string]any { return withExpect(map[string]any{}, in) }},
		{id: "records.addTo", command: "record.addTo", title: "Add to",
			description: "Adds items to a list-like field (multiEnum, tags, list or a to-many relation), keeping what is there. Its event commits with the command's.",
			example:     "Add to task's tags the item \"urgent\"", config: fieldConfig,
			in: []cognition.Pin{idPin("The record's id"), {ID: "items", Name: "Items", Type: cognition.Any, Description: "The items to add, a list"}, expectPin},
			args: func(c map[string]any, in cognition.Values) map[string]any {
				return withExpect(map[string]any{"field": c["field"], "items": in["items"]}, in)
			}},
		{id: "records.removeFrom", command: "record.removeFrom", title: "Remove from",
			description: "Removes items from a list-like field, leaving the others. Its event commits with the command's.",
			example:     "Remove from task's tags the item \"urgent\"", config: fieldConfig,
			in: []cognition.Pin{idPin("The record's id"), {ID: "items", Name: "Items", Type: cognition.Any, Description: "The items to remove, a list"}, expectPin},
			args: func(c map[string]any, in cognition.Values) map[string]any {
				return withExpect(map[string]any{"field": c["field"], "items": in["items"]}, in)
			}},
		{id: "records.move", command: "record.move", title: "Move record",
			description: "Moves a record to a new place in an order: sets its rank field between the record it goes after and the one it goes before, with other values in set changed in the same event (a page's new parent, a board column's status). Its event commits with the command's.",
			example:     "Move record docsPage at the target after the page it was dropped below, with set {parent}",
			config:      `,"field":{"type":"string","title":"Field","description":"The rank field's id"}`,
			in: []cognition.Pin{idPin("The record's id"),
				{ID: "after", Name: "After", Type: "string", Optional: true, Description: "The id of the record it goes after; empty for the start"},
				{ID: "before", Name: "Before", Type: "string", Optional: true, Description: "The id of the record it goes before; empty for the end"},
				{ID: "set", Name: "Set", Type: cognition.Any, Optional: true, Description: "Other field id → new value, changed with the move"}, expectPin},
			args: func(c map[string]any, in cognition.Values) map[string]any {
				a := map[string]any{"field": c["field"]}
				for _, k := range []string{"after", "before"} {
					if s, _ := in[k].(string); s != "" {
						a[k] = s
					}
				}
				// As Update record takes it: whatever JSON object it is, never
				// left out in silence because of its Go type
				if set := in["set"]; set != nil {
					a["set"] = set
				}
				return withExpect(a, in)
			}},
	}
	for i, w := range writes {
		w := w
		required, example := `"entity"`, `{"entity":"task"}`
		if w.config != "" {
			required += `,"field"`
			example = `{"entity":"task","field":"tags"}`
			if w.command == "record.move" {
				example = `{"entity":"task","field":"position"}`
			}
		}
		order := 600 + i*10
		if order >= 650 { // Get record is 650
			order = 645
		}
		node(reg, order, cognition.NodeType{
			Descriptor: extensions.Descriptor{ID: w.id}, Title: w.title, Kinds: []string{livenodes.KindCommand},
			Description: w.description + " Checked as " + w.command + " is, and refused with the command's problems.",
			Example:     w.example,
			Examples:    cognition.ConfigExample(w.id, example),
			Config:      json.RawMessage(`{"type":"object","properties":{` + entityConfig + w.config + `},"required":[` + required + `]}`),
			Pins: cognition.Pins{
				In:  append([]cognition.Pin{cognition.ExecPin(cognition.Then, "")}, w.in...),
				Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("id", "ID", "string", "The record's id")},
			},
			Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
				var c map[string]any
				if err := x.Config(&c); err != nil {
					return nil, "", err
				}
				h, d, err := deciding(x, w.title, w.command)
				if err != nil {
					return nil, "", err
				}
				a := w.args(c, in)
				a["entity"] = c["entity"]
				raw, _ := json.Marshal(a)
				id, _ := cognition.Get[string](in, "id")
				events, id, problems := data.Write(d, deps().For(x.ServiceArgs), w.command, id, raw)
				if problems != nil {
					// Refused as Reject is: nothing commits, and the run ends
					h.Problems = append(h.Problems, problems...)
					return nil, "", nil
				}
				h.Events = append(h.Events, events...)
				return cognition.Values{"id": id}, cognition.Then, nil
			},
		})
	}
}

// watch notes what a query graph read, so it runs again when that
// changes: the records of the types it read (a pattern) and their
// published versions, from the position the projector had folded before
// the read.
func watch(x *cognition.Exec, d data.Deps, types ...string) {
	q, ok := x.Host.(*livenodes.QueryHost)
	if !ok {
		return
	}
	if pos, err := d.Projections.Folded(x.Context(), x.Principal.TenantID, data.Projector); err == nil {
		q.Pos = q.Pos.Merge(pos)
	}
	for _, t := range types {
		if t == records.UserEntity {
			continue
		}
		reads := []livenodes.Read{
			{Projector: data.Projector, Key: t + ".*", Pattern: true},
			{Projector: entities.PublishedProjector, Key: entities.TargetType + "." + t},
		}
		for _, r := range reads {
			q.Reads = append(q.Reads, r)
		}
	}
}

// reads is how many reads x's query graph noted so far.
func reads(x *cognition.Exec) int {
	if q, ok := x.Host.(*livenodes.QueryHost); ok {
		return len(q.Reads)
	}
	return 0
}

// watchOnly has the patterns noted since from run the query graph again only
// for a change the answer is concerned by.
func watchOnly(x *cognition.Exec, from int, concerns data.Concerns) {
	q, ok := x.Host.(*livenodes.QueryHost)
	if !ok || concerns == nil {
		return
	}
	for i := from; i < len(q.Reads); i++ {
		if q.Reads[i].Pattern {
			q.Reads[i].Concerns = concerns
		}
	}
}

// related is the entity types a query's expansions read.
func related(x *cognition.Exec, d data.Deps, entity string, expand []string) []string {
	out := []string{entity}
	if len(expand) == 0 {
		return out
	}
	e, problems := data.Entity(x.ServiceArgs, d.Projections, entity)
	if problems != nil {
		return out
	}
	for _, id := range expand {
		if f, _, ok := e.FieldByID(id); ok && f.Relation != nil && !slices.Contains(out, f.Relation.Entity) {
			out = append(out, f.Relation.Entity)
		}
	}
	return out
}

// request is a read node's request: its config, with the request input's
// fields over it.
func request[T any](x *cognition.Exec, in cognition.Values, pin string) (T, error) {
	var c map[string]any
	var out T
	if err := x.Config(&c); err != nil {
		return out, err
	}
	if c == nil {
		c = map[string]any{}
	}
	m, ok := in[pin].(map[string]any)
	if !ok && in[pin] != nil {
		// an expression's fromPairs gives a map of another Go type: read it as
		// JSON, never drop it, since a query without its filter reads every
		// record (forge 7r-3)
		raw, err := json.Marshal(in[pin])
		if err == nil {
			err = json.Unmarshal(raw, &m)
		}
		if err != nil {
			return out, fmt.Errorf("the %s is not an object", pin)
		}
	}
	for k, v := range m {
		c[k] = v
	}
	raw, _ := json.Marshal(c)
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("the %s is not valid: %v", pin, err)
	}
	return out, nil
}

const queryProps = `"where":{"type":"object","title":"Where","description":"Field id → value the records must have"},
  "filter":{"type":"object","title":"Filter","description":"{field, op, value}, or {and: [filters]}, {or: [filters]} or {not: filter}; in takes its values from other records with among {entity, field?, filter?, saved?, about?} in place of value"}`

// mayRead checks record.read on an entity type for the run's principal, as
// the records.get, records.find and records.aggregate queries do when they
// are subscribed: data.Get, Find and Summarize apply the row rules but not
// the type's own grant, so without it a person with no role on an app's
// type (or whose role was revoked) still read its records through a graph.
func mayRead(x *cognition.Exec, entity string) error {
	if entity == "" {
		return nil // the read itself names the missing entity type
	}
	resource := records.Resource(x.Principal, entity)
	return authz.Check(x.Context(), x.Principal, "record.read", resource).Err("record.read", resource)
}

// maxGets is the most records one Get records reads.
const maxGets = 1000

func contributeReads(reg *extensions.Registry, deps func() data.Deps) {
	node(reg, 650, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "records.get"}, Title: "Get record", Volatile: true,
		Description: "Reads one record by id, as records.get gives it (nothing when there is none or a row rule hides it); a query graph runs again when it changes",
		Example:     "Get record task at the event's id, to check it is not done",
		Examples:    cognition.ConfigExample("records.get", `{"entity":"task"}`),
		Config:      json.RawMessage(`{"type":"object","properties":{` + entityConfig + `,"quiet":{"type":"boolean","title":"Quiet","description":"A reader who may not read the type, or a type that is not there (an optional app not installed), gets no record in place of a failure, as Query's Quiet does"}}}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.DataPin("id", "ID", "string", "The record's id"),
				{ID: "entity", Name: "Entity", Type: "string", Optional: true, Description: "The entity type's id, in place of the config's (a library app's graph reading its host app's records)"}},
			Out: []cognition.Pin{cognition.DataPin("record", "Record", "json", "Its values by field id, and _id, _seq and its other own data"),
				cognition.DataPin("exists", "Exists", "bool", "Whether there is such a record")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct {
				Entity string
				Quiet  bool
			}
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			if e, _ := cognition.Get[string](in, "entity"); e != "" {
				c.Entity = e
			}
			if c.Entity == "" {
				return nil, "", fmt.Errorf("Get record names no entity type: set it in the config or join Entity")
			}
			id, _ := cognition.Get[string](in, "id")
			if err := mayRead(x, c.Entity); err != nil {
				if c.Quiet {
					return cognition.Values{"record": nil, "exists": false}, "", nil
				}
				return nil, "", err
			}
			d := deps().For(x.ServiceArgs)
			if q, ok := x.Host.(*livenodes.QueryHost); ok {
				q.Reads = append(q.Reads, livenodes.Read{Projector: data.Projector, Key: data.Key(c.Entity, id)},
					livenodes.Read{Projector: entities.PublishedProjector, Key: entities.TargetType + "." + c.Entity})
			}
			// In a records command, read through the decision: it waits for
			// this process's last commit to the record, and the commit
			// expects the record as read
			if h, ok := x.Host.(*livenodes.CommandHost); ok && h.Decision != nil && h.Decision.Read != nil && h.Decision.Target.Area == live.AreaRecords {
				r, err := data.GetFor(*h.Decision, d, c.Entity, id)
				if err != nil {
					return nil, "", err
				}
				if r == nil {
					return cognition.Values{"record": nil, "exists": false}, "", nil
				}
				return cognition.Values{"record": plain(r), "exists": true}, "", nil
			}
			r, pos, err := data.Get(x.ServiceArgs, d, c.Entity, id)
			if err != nil {
				return nil, "", err
			}
			if q, ok := x.Host.(*livenodes.QueryHost); ok {
				q.Pos = q.Pos.Merge(pos)
			}
			if r == nil {
				return cognition.Values{"record": nil, "exists": false}, "", nil
			}
			data.NoteRead(x.ServiceArgs, d, c.Entity, []data.Record{r})
			return cognition.Values{"record": plain(r), "exists": true}, "", nil
		},
	})
	node(reg, 655, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "records.getMany"}, Title: "Get records", Volatile: true,
		Description: "Reads several records of one entity type by their ids, leaving out those that do not exist or that a row rule hides. In a command that writes records each is read as Get record reads it, waiting for what was just committed, and the command is decided again when one of them, or one that was not there, is changed before it commits: so a command that compares what its sender saw reads what it compares with this, not with Query.",
		Example:     "Get records budgetMonth by the ids of the months somebody typed over, to refuse one another person changed meanwhile",
		Examples:    cognition.ConfigExample("records.getMany", `{"entity":"task"}`),
		Tags:        []string{"bulk", "batch", "many", "read"},
		Config:      json.RawMessage(`{"type":"object","properties":{` + entityConfig + `},"required":["entity"]}`),
		Pins: cognition.Pins{
			In:  []cognition.Pin{cognition.DataPin("ids", "IDs", "json", "The records' ids, at most 1000")},
			Out: []cognition.Pin{cognition.DataPin("records", "Records", "json", "Those there are, in the order asked, each with its values by field id, and _id, _seq and its other own data")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Entity string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			var ids []string
			raw, _ := json.Marshal(in["ids"])
			if err := json.Unmarshal(raw, &ids); err != nil {
				return nil, "", fmt.Errorf("the ids are not a list of texts: %v", err)
			}
			if len(ids) > maxGets {
				return nil, "", fmt.Errorf("at most %d records are read at a time, not %d", maxGets, len(ids))
			}
			if err := mayRead(x, c.Entity); err != nil {
				return nil, "", err
			}
			d := deps().For(x.ServiceArgs)
			q, _ := x.Host.(*livenodes.QueryHost)
			if q != nil {
				q.Reads = append(q.Reads, livenodes.Read{Projector: entities.PublishedProjector, Key: entities.TargetType + "." + c.Entity})
			}
			h, _ := x.Host.(*livenodes.CommandHost)
			deciding := h != nil && h.Decision != nil && h.Decision.Read != nil && h.Decision.Target.Area == live.AreaRecords
			got := []data.Record{}
			for _, id := range ids {
				var r data.Record
				var err error
				if deciding {
					r, err = data.GetFor(*h.Decision, d, c.Entity, id)
				} else {
					var pos live.Position
					r, pos, err = data.Get(x.ServiceArgs, d, c.Entity, id)
					if q != nil {
						q.Reads = append(q.Reads, livenodes.Read{Projector: data.Projector, Key: data.Key(c.Entity, id)})
						q.Pos = q.Pos.Merge(pos)
					}
				}
				if err != nil {
					return nil, "", err
				}
				if r != nil {
					got = append(got, r)
				}
			}
			if !deciding {
				data.NoteRead(x.ServiceArgs, d, c.Entity, got)
			}
			rows := plain(got)
			if rows == nil {
				rows = []any{}
			}
			return cognition.Values{"records": rows}, "", nil
		},
	})
	node(reg, 660, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "records.query"}, Title: "Query", Volatile: true,
		Description: "Reads a sorted page of an entity type's records, as records.find does, configured here or given a query object whose fields win; a query graph runs again, debounced, when the type's records change. For rows a page displays, bind records.find instead: it sends row changes.",
		Example:     "Query task where {done: true}, to delete each in a Clear done command",
		Config: json.RawMessage(`{"type":"object","properties":{` + entityConfig + `,` + queryProps + `,
  "sort":{"type":"array","title":"Sort","items":{"type":"object","properties":{"field":{"type":"string"},"desc":{"type":"boolean"}},"required":["field"]}},
  "limit":{"type":"integer","title":"Limit","description":"The page's size; every match when left out"},
  "expand":{"type":"array","title":"Expand","items":{"type":"string"},"description":"Relation fields to follow one level, under _expanded.<field>"},
  "quiet":{"type":"boolean","title":"Quiet","description":"A reader who may not read the type, or a type that is not there (an optional app not installed), gets no records and readable false in place of a failure"}}}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{{ID: "query", Name: "Query", Type: cognition.Any, Optional: true, Description: "{entity, where, filter, sort, limit, cursor, expand}, over the config"}},
			Out: []cognition.Pin{cognition.DataPin("records", "Records", "json", "The page's records, in order"),
				cognition.DataPin("next", "Next", "string", "The cursor of the page after; empty on the last"),
				cognition.DataPin("complete", "Complete", "bool", "False when there were more records of the type than a query reads, so some that match may be missing"),
				cognition.DataPin("readable", "Readable", "bool", "Whether the reader may read the type and it is there (always true unless quiet)")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Quiet bool }
			_ = x.Config(&c)
			q, err := request[data.Query](x, in, "query")
			if err != nil {
				return nil, "", err
			}
			none := cognition.Values{"records": []any{}, "next": "", "complete": true, "readable": false}
			if err := mayRead(x, q.Entity); err != nil {
				if c.Quiet {
					return none, "", nil
				}
				return nil, "", err
			}
			d := deps().For(x.ServiceArgs)
			watch(x, d, data.FilterReads(x.ServiceArgs, d, q.Filter)...) // of these every change concerns it
			from := reads(x)
			watch(x, d, related(x, d, q.Entity, q.Expand)...)
			res, err := data.Find(x.ServiceArgs, d, q)
			if err != nil {
				if c.Quiet {
					return none, "", nil
				}
				return nil, "", err
			}
			watchOnly(x, from, res.Concerns)
			data.NoteRead(x.ServiceArgs, d, q.Entity, res.Records)
			rows := plain(res.Records)
			if rows == nil {
				rows = []any{}
			}
			return cognition.Values{"records": rows, "next": res.Next, "complete": res.Plan.Complete || res.Plan.Problem != "", "readable": true}, "", nil
		},
	})
	node(reg, 670, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "records.aggregate"}, Title: "Aggregate", Volatile: true,
		Description: "Counts, sums, averages, or finds the least or greatest of an entity type's records, in groups, as records.aggregate does; configured here or given a request whose fields win. A query graph runs again, debounced, when the type's records change.",
		Example:     "Aggregate task where {done: false} with count, for an \"N open\" label",
		Config: json.RawMessage(`{"type":"object","properties":{` + entityConfig + `,` + queryProps + `,
  "groupBy":{"type":"string","title":"Group by","description":"A field id; one group of every record when left out"},
  "bucket":{"type":"object","title":"Periods","description":"Cuts a date or dateTime group by into periods, each keyed by the date it starts on","properties":{"unit":{"type":"string","enum":["day","week","month","quarter","year"]},"zone":{"type":"string","description":"The IANA zone a dateTime is cut in; UTC when left out"}},"required":["unit"]},
  "aggregates":{"type":"array","title":"Aggregates","items":{"type":"object","properties":{"op":{"type":"string","enum":["count","sum","avg","min","max"]},"field":{"type":"string"},"as":{"type":"string"}},"required":["op"]}}}}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{{ID: "request", Name: "Request", Type: cognition.Any, Optional: true, Description: "{entity, where, filter, groupBy, bucket, aggregates}, over the config"}},
			Out: []cognition.Pin{cognition.DataPin("groups", "Groups", "json", "[{key, values}], ordered by key; values are keyed by each aggregate's as (count, sum_<field> …)"),
				cognition.DataPin("values", "Values", "json", "The first group's values: the totals when there is no group by")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			a, err := request[data.Aggregation](x, in, "request")
			if err != nil {
				return nil, "", err
			}
			if len(a.Aggregates) == 0 {
				a.Aggregates = []data.Aggregate{{Op: "count"}}
			}
			if err := mayRead(x, a.Entity); err != nil {
				return nil, "", err
			}
			d := deps().For(x.ServiceArgs)
			watch(x, d, append(data.FilterReads(x.ServiceArgs, d, a.Filter), a.Entity)...)
			s, err := data.Summarize(x.ServiceArgs, d, a)
			if err != nil {
				return nil, "", err
			}
			data.NoteSummed(x.ServiceArgs, d, a)
			groups, _ := plain(s.Groups).([]any)
			if groups == nil {
				groups = []any{}
			}
			var values any = map[string]any{}
			if len(groups) > 0 {
				values = groups[0].(map[string]any)["values"]
			} else if a.GroupBy == "" {
				// No records: the totals of nothing
				empty := map[string]any{}
				for _, g := range a.Aggregates {
					as := g.As
					if as == "" {
						as = g.Op
						if g.Field != "" {
							as += "_" + g.Field
						}
					}
					if g.Op == "count" || g.Op == "sum" {
						empty[as] = 0
					} else {
						empty[as] = nil
					}
				}
				values = empty
			}
			return cognition.Values{"groups": groups, "values": values}, "", nil
		},
	})
}

// Watch notes, in a query graph, that the run read the records of types,
// so the query runs again when one changes; elsewhere it does nothing. For
// other features' nodes that read records (forge 48a-1's Read widget).
func Watch(x *cognition.Exec, d data.Deps, types ...string) { watch(x, d, types...) }

// MayRead is whether the run's principal may read the records of entity
// (record.read on its type), as the record nodes check before a read.
func MayRead(x *cognition.Exec, entity string) error { return mayRead(x, entity) }
