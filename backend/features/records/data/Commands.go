package data

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	recordssettings "github.com/SgtFlame/foundation/backend/features/records/settings"
	"github.com/nats-io/nats.go/jetstream"
)

// Projections are what the records read: the projections, following the
// def stream for the converter and indexer, and the side bucket the
// indexes are kept in (live/project.Projections).
type Projections interface {
	live.Store
	Follow(ctx context.Context, tenant uint64, area live.Area, name, about string, subjects []string, fn func(live.Event) error) error
	Updates(ctx context.Context, tenant uint64, projector, pattern string) (<-chan *live.Entry, error)
	Side(ctx context.Context, tenant uint64, name string) (jetstream.KeyValue, error)
	Rekeep(ctx context.Context, tenant uint64, projector, key string, fn func(value json.RawMessage, kept []string) ([]string, error)) error
	Settle(ctx context.Context, tenant uint64, projector string) error
	EraseDeleted(ctx context.Context, tenant uint64, projector, typ, deleted string) (int, error)
	EraseTargets(ctx context.Context, tenant uint64, projector, typ string, ids []string, living bool) error
	Known(ctx context.Context, tenant uint64, area live.Area, typ, event string, fn func(id string, last live.Event) error) error
	Passed(ctx context.Context, tenant uint64, area live.Area) error
	EraseDeletedIf(ctx context.Context, tenant uint64, projector, typ, deleted string, pick func(live.Event) (bool, error)) (int, error)
	EraseTarget(ctx context.Context, tenant uint64, projector string, t live.Target) error
	Lagging(ctx context.Context, tenant uint64, area live.Area, typ string) ([]string, error)
	Folded(ctx context.Context, tenant uint64, projector string) (live.Position, error)
	WaitFor(ctx context.Context, tenant uint64, projector, key string, seq uint64, timeout time.Duration) (live.Projected, error)
	CatchUp(ctx context.Context, tenant uint64, projector, pattern string) (live.Projected, bool)
	History(ctx context.Context, tenant uint64, t live.Target, fn func(live.Event) bool) error
	Context() context.Context
}

// Files are the tenant's uploaded files, as the record commands check them:
// a file set on a record must exist and have been uploaded by whoever sets
// it (records/files).
type Files interface {
	// Uploader is who uploaded a file; ok is false when there is none.
	Uploader(ctx context.Context, tenant uint64, id string) (user uint64, ok bool, err error)
	// Put keeps a file a user uploads, refusing one over max bytes with
	// ErrTooLarge.
	Put(ctx context.Context, tenant, user uint64, name, contentType string, r io.Reader, max int64) (records.FileRef, error)
}

// Deps are what the commands, queries and converter need, made after the
// registry.
type Deps struct {
	Files Files // without it, no file can be set on a record
	// Search keeps the searchable records' search index; without it,
	// records are not searched (records/search)
	Search Searcher
	// Tables keeps the relational projection of the types whose storage is
	// {projection: "sql"}; without it, their queries read the KV projection
	// (Records.md › Built in slice 52)
	Tables      *Tables
	Projections Projections
	Bus         *bus.Bus // the converter's record.convert commands
	// Settings reads the records section as the principal sees it.
	Settings func(args features.ServiceArgs) recordssettings.Records
	// Users reads the tenant's users an expansion of a relation to user
	// names, by id; those not found, or not in the tenant, are left out.
	// Without it, such a relation expands to nothing.
	Users func(tenant uint64, ids []uint64) map[uint64]User
	// Members lists the tenant's members, guests marked (forge 26l-3d: the
	// Find people node). Without it, nobody is found.
	Members func(tenant uint64) []Member
	// UseConnection checks that the principal may use a connection a
	// record command sets on a connection field (forge 07n question 4: an
	// app may then use the connections its own records hold). Without it,
	// connection fields are not checked.
	UseConnection func(args features.ServiceArgs, id string) error
}

// User is a tenant user as an expansion gives them.
type User struct {
	Username    string
	DisplayName string
}

// Member is one of a tenant's people, as Members lists them.
type Member struct {
	ID uint64
	User
	Guest bool
}

// SettingsFor is the records section as the principal sees it.
func (d Deps) SettingsFor(args features.ServiceArgs) recordssettings.Records { return d.settings(args) }

func (d Deps) settings(args features.ServiceArgs) recordssettings.Records {
	if d.Settings == nil {
		return recordssettings.Defaults
	}
	return d.Settings(args)
}

// Entity is an entity type's published version, which records follow; ok
// is false when it has none. A type with only a draft gets a problem
// telling to publish it.
func Entity(args features.ServiceArgs, store live.Store, id string) (records.EntityType, []live.Problem) {
	var e records.EntityType
	if !live.ValidToken(id) {
		return e, problem("args.entity", fmt.Sprintf("%q is not an entity type id", id), "list the entity types with entity.list")
	}
	v, ok, err := store.Get(args.Context(), args.Principal.TenantID, entities.PublishedProjector, entities.TargetType+"."+id)
	if err != nil {
		return e, problem("", "the entity type cannot be read: "+err.Error(), "")
	}
	if !ok {
		if _, draft, _ := store.Get(args.Context(), args.Principal.TenantID, entities.DraftProjector, entities.TargetType+"."+id); draft {
			return e, problem("args.entity", fmt.Sprintf("entity type %s has not been published", id), "publish it with entity.publish; records follow its published version")
		}
		return e, problem("args.entity", fmt.Sprintf("there is no entity type %q", id), "list the entity types with entity.list")
	}
	if err := json.Unmarshal(v.Value, &e); err != nil {
		return e, problem("", "the entity type cannot be read: "+err.Error(), "")
	}
	if e.Hidden {
		return e, problem("args.entity", fmt.Sprintf("entity type %s is deleted", id), "restore it with entity.restore first")
	}
	return e, nil
}

func problem(path, message, fix string) []live.Problem {
	return []live.Problem{{Path: path, Message: message, Fix: fix}}
}

// decision is one record command's view of its record and entity type.
type decision struct {
	live.Decision
	deps   Deps
	entity records.EntityType
	record Record // nil when there is none
}

// field is a visible field of the entity type, for a value at path.
func (c *decision) field(id, path string) (records.Field, []live.Problem) {
	f, _, ok := c.entity.FieldByID(id)
	if !ok || f.Hidden {
		return f, problem(path, fmt.Sprintf("%s has no field %q", c.entity.Name, id), "describe it with entity.describe {id: \""+c.entity.ID+"\", published: true} for its fields' ids")
	}
	return f, nil
}

// value checks one value for a field.
func (c *decision) value(id string, v json.RawMessage, path string) (json.RawMessage, []live.Problem) {
	f, problems := c.field(id, path)
	if problems != nil {
		return nil, problems
	}
	out, err := records.CheckValue(f, v)
	if err != nil {
		return nil, problem(path, f.Name+": "+err.Error(), "")
	}
	if out == nil && f.Required {
		return nil, problem(path, f.Name+" is required", "give it a value")
	}
	return out, nil
}

func (c *decision) expect(a struct{ Expect uint64 }) []live.Problem {
	if a.Expect != 0 && a.Expect != c.record.Seq() {
		return []live.Problem{{Code: "record_changed", Path: "args.expect", Message: fmt.Sprintf("the record changed since %d: it is at %d", a.Expect, c.record.Seq()),
			Fix: "reload it and decide again, or send without expect to overwrite"}}
	}
	return nil
}

// rules checks the row rule of the command's action (record.create,
// update or delete): create's on the new record, update's on the record
// before and after the change, and delete's on the record before.
func (c *decision) rules(action string, events []live.NewEvent) []live.Problem {
	verb := strings.TrimPrefix(action, "record.")
	rule, src := c.entity.RuleFor(c.Context(), c.Principal, verb)
	if rule == nil || c.Principal.Kind == features.PrincipalService {
		return nil
	}
	// The message is for whoever pressed the button; the rule itself, which
	// is code, is in the fix, for a model or an application's builder
	refused := func(what string) []live.Problem {
		return []live.Problem{{Code: "row_rule", Path: "target", Message: "you may not " + what,
			Fix: fmt.Sprintf("ask someone who may; %s's %s rule is %s", c.entity.Name, verb, src)}}
	}
	doing := map[string]string{"create": "make", "update": "change", "delete": "delete"}[verb] + " this " + c.entity.Name
	if c.record != nil && !records.Allows(rule, c.record, c.Principal) {
		return refused(doing)
	}
	if verb == "delete" {
		return nil
	}
	after := maps.Clone(c.record)
	for _, ev := range events {
		data, _ := json.Marshal(ev.Data)
		next, err := Apply(after, live.Event{Type: ev.Type, Target: c.Target, Data: data, UserID: c.Principal.UserID, TenantID: c.Principal.TenantID, Time: time.Now()})
		if err != nil {
			return problem("", err.Error(), "")
		}
		after = next
	}
	if after == nil {
		return nil
	}
	fields := c.changed(after)
	// The rule holds for the change on the record as it was and as it will
	// be: a value that would give someone more rights cannot bring along
	// what they may not change now
	may := func(fields ...string) bool {
		return records.Allows(rule, after, c.Principal, fields...) && (c.record == nil || records.Allows(rule, c.record, c.Principal, fields...))
	}
	if may(fieldIDs(fields)...) {
		return nil
	}
	if c.record != nil && may() {
		// The record is theirs to change, but not these fields of it
		var not []string
		for _, f := range fields {
			if !may(f.ID) {
				not = append(not, f.Name)
			}
		}
		if len(not) > 0 {
			return []live.Problem{{Code: "row_rule", Path: "args.set", Message: fmt.Sprintf("you may not change the %s of this %s", strings.Join(not, ", "), c.entity.Name),
				Fix: "leave those fields out, or ask someone who may change them"}}
		}
	}
	if verb == "update" {
		// Theirs as it is, but not as it would be: given to somebody else, say
		doing += " in that way"
	}
	return refused(doing)
}

// changed is the fields whose values differ in after, computed ones left
// out: what a rule sees as changed (forge 099-094).
func (c *decision) changed(after Record) []records.Field {
	null := func(v json.RawMessage) string {
		if len(v) == 0 {
			return "null"
		}
		return string(v)
	}
	var out []records.Field
	for _, f := range c.entity.Fields {
		if !records.IsComputed(f) && null(c.record[f.ID]) != null(after[f.ID]) {
			out = append(out, f)
		}
	}
	return out
}

func fieldIDs(fields []records.Field) []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = f.ID
	}
	return out
}

func decode[T any](raw json.RawMessage) (T, []live.Problem) {
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, problem("args", err.Error(), "")
	}
	return v, nil
}

type spec struct {
	id, title, description, args, example, action string
	events                                        []string
	create, internal                              bool
	// back is record.putBack: the server alone sends it, but it is held to
	// what its principal may do, as the other commands are
	back   bool
	decide func(c *decision) ([]live.NewEvent, []live.Problem)
}

const entityArg = `"entity":{"type":"string","description":"The entity type's id"}`
const expectArg = `"expect":{"type":"integer","description":"The record's _seq as last shown; refused with record_changed if it moved since"}`

// Contribute registers the records' projector, commands and queries; deps
// returns their dependencies once made.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: Projector, Source: "records"}, Title: "Records",
		Description: "Every record of every entity type, keyed <entityId>.<recordId>: its values by field id, and _id, _entity, _seq, _createdAt, _updatedAt, _createdBy, _updatedBy and _problems",
		Area:        live.AreaRecords, Fold: fold,
		Keep: func(k live.Keep) ([]string, error) { return keep(deps(), k) },
	})
	for _, s := range commandSpecs() {
		s := s
		cmd := live.Command{
			Descriptor: extensions.Descriptor{ID: s.id, Source: "records"}, Title: s.title, Description: s.description,
			Args: json.RawMessage(s.args), Examples: []json.RawMessage{json.RawMessage(s.example)}, Events: s.events,
			Area: live.AreaRecords, TargetType: "record", Projection: Projector, Action: s.action, Internal: s.internal,
			TypeOf: func(args json.RawMessage) (string, *live.Problem) {
				var a struct{ Entity string }
				_ = json.Unmarshal(args, &a)
				if !live.ValidToken(a.Entity) {
					return "", &live.Problem{Path: "args.entity", Message: fmt.Sprintf("%q is not an entity type id", a.Entity), Fix: "list the entity types with entity.list"}
				}
				return a.Entity, nil
			},
			Resource: func(p features.Principal, t live.Target) string { return records.Resource(p, t.Type) },
			Decide:   func(d live.Decision) ([]live.NewEvent, []live.Problem) { return decideRecord(s, d, deps()) },
		}
		if s.create {
			cmd.NewTarget = func() string { return strconv.FormatUint(features.NewTSID(), 10) }
			cmd.Holds = func(d live.Decision) []live.Target { return counterOf(d, deps()) }
		}
		live.Commands.Register(reg, cmd)
	}
	contributeUpsert(reg, deps) // record.upsert (forge 40c)
	contributeQueries(reg, deps)
	contributeSearch(reg, deps)
}

// decideRecord decides one record command on d's target.
func decideRecord(s spec, d live.Decision, deps Deps) ([]live.NewEvent, []live.Problem) {
	c := &decision{Decision: d, deps: deps}
	if err := Follow(d.ServiceArgs, c.deps); err != nil {
		log.Error(d.Context(), err, "the converter cannot start")
	}
	if d.State != nil {
		if err := json.Unmarshal(d.State, &c.record); err != nil {
			return nil, problem("", "the record cannot be read: "+err.Error(), "")
		}
	}
	if c.record == nil && !s.create && !s.back {
		return nil, problem("target", fmt.Sprintf("there is no %s record %q", d.Target.Type, d.Target.ID), "list them with records.query")
	}
	// An internal command decides without a published type too: it then
	// computes nothing
	e, problems := Entity(d.ServiceArgs, c.deps.Projections, d.Target.Type)
	trusted := s.internal && !s.back
	if problems != nil && !trusted {
		return nil, problems
	}
	c.entity = e
	// A record the read rule hides is not there for the principal
	if !trusted && c.record != nil && !records.Allows(first(e.RuleFor(d.Context(), d.Principal, "read")), c.record, d.Principal) {
		return nil, problem("target", fmt.Sprintf("there is no %s record %q", d.Target.Type, d.Target.ID), "list them with records.query")
	}
	if k := d.Principal.Kind; !trusted && k != features.PrincipalApp && k != features.PrincipalService && !e.Access.WrittenBy(d.Command) {
		fix := "send " + e.Access.Commands[0] + " rather than " + s.id
		if s.back {
			fix = "put it right with " + strings.Join(e.Access.Commands, " or ")
		}
		return nil, []live.Problem{{Code: "written_by", Path: "entity", Message: fmt.Sprintf("%s records are written only by %s", e.Name, strings.Join(e.Access.Commands, ", ")), Fix: fix}}
	}
	events, problems := s.decide(c)
	if problems != nil || len(events) == 0 {
		return events, problems
	}
	if events, problems = c.compute(events, s.create); problems != nil || len(events) == 0 {
		return events, problems
	}
	if s.back {
		return events, c.backRules(events)
	}
	if s.internal {
		return events, nil
	}
	if problems := c.checkFiles(events); problems != nil {
		return nil, problems
	}
	if problems := c.checkConnections(events); problems != nil {
		return nil, problems
	}
	return events, c.rules(s.action, events)
}

func commandSpecs() []spec {
	return []spec{
		{
			id: "record.create", title: "Create a record", action: "record.create", create: true, events: []string{EventCreated},
			description: "Creates a record of an entity type with its values by field id. Fields left out get their default; required fields need a value. The target is the new record's id: leave it out to get one.",
			args:        `{"type":"object","properties":{` + entityArg + `,"values":{"type":"object","description":"Field id → value"}},"required":["entity"]}`,
			example:     `{"entity":"task","values":{"title":"Write the plan","done":false,"due":"2026-11-15"}}`,
			decide: func(c *decision) ([]live.NewEvent, []live.Problem) {
				if c.record != nil {
					return nil, problem("target", fmt.Sprintf("there is already a record %q", c.Target.ID), "leave the target out to get a new id")
				}
				a, problems := decode[struct {
					Values map[string]json.RawMessage
				}](c.Args)
				if problems != nil {
					return nil, problems
				}
				values := map[string]json.RawMessage{}
				for id, v := range a.Values {
					out, ps := c.value(id, v, "args.values."+id)
					problems = append(problems, ps...)
					if out != nil {
						values[id] = out
					}
				}
				for _, f := range c.entity.Visible() {
					if _, set := values[f.ID]; set {
						continue
					}
					if t, _ := records.FieldTypeOf(f.Type); t.Computed {
						continue
					}
					if !records.IsNull(f.Default) {
						if out, err := records.CheckValue(f, f.Default); err == nil && out != nil {
							values[f.ID] = out
							continue
						}
					}
					if f.Required {
						if _, sent := a.Values[f.ID]; !sent {
							problems = append(problems, live.Problem{Path: "args.values." + f.ID, Message: f.Name + " is required", Fix: "give it a value"})
						}
					}
				}
				if problems != nil {
					return nil, problems
				}
				return []live.NewEvent{{Type: EventCreated, Data: Change{Values: values}}}, nil
			},
		},
		{
			id: "record.update", title: "Change a record", action: "record.update", events: []string{EventUpdated},
			description: "Sets some of a record's values by field id; null clears one. Only the fields that change are recorded, so two people changing different fields both keep their change. expect insists on the version shown (its _seq).",
			args:        `{"type":"object","properties":{` + entityArg + `,"set":{"type":"object","description":"Field id → new value, null to clear"},` + expectArg + `},"required":["entity","set"]}`,
			example:     `{"entity":"task","set":{"done":true}}`,
			decide:      updated(false),
		},
		{
			id: "record.delete", title: "Delete a record", action: "record.delete", events: []string{EventDeleted},
			description: "Deletes a record. Its events keep its history.",
			args:        `{"type":"object","properties":{` + entityArg + `,` + expectArg + `},"required":["entity"]}`,
			example:     `{"entity":"task"}`,
			decide: func(c *decision) ([]live.NewEvent, []live.Problem) {
				a, problems := decode[struct{ Expect uint64 }](c.Args)
				if problems == nil {
					problems = c.expect(a)
				}
				if problems != nil {
					return nil, problems
				}
				return []live.NewEvent{{Type: EventDeleted, Data: Change{Old: c.record.Values()}}}, nil
			},
		},
		{
			id: "record.setRichText", title: "Save rich text", action: "record.update", events: []string{EventUpdated},
			description: "Saves a rich text field's whole document, a ProseMirror doc {type: \"doc\", content: [nodes]} as TipTap or Milkdown hold it; null clears it. A collaboration room's writer saves this way, so each save is an event that search and other subscribers see.",
			args:        `{"type":"object","properties":{` + entityArg + `,"field":{"type":"string","description":"The richText field's id"},"content":{"description":"The document, or null"},` + expectArg + `},"required":["entity","field","content"]}`,
			example:     `{"entity":"page","field":"content","content":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello"}]}]}}`,
			decide: func(c *decision) ([]live.NewEvent, []live.Problem) {
				a, problems := decode[struct {
					Field   string
					Content json.RawMessage
					Expect  uint64
				}](c.Args)
				if problems == nil {
					problems = c.expect(struct{ Expect uint64 }{a.Expect})
				}
				if problems != nil {
					return nil, problems
				}
				f, problems := c.field(a.Field, "args.field")
				if problems != nil {
					return nil, problems
				}
				if f.Type != "richText" {
					return nil, problem("args.field", fmt.Sprintf("%s is a %s field, not rich text", f.Name, f.Type), "set it with record.update")
				}
				out, problems := c.value(f.ID, a.Content, "args.content")
				if problems != nil || same(out, c.record[f.ID]) {
					return nil, problems
				}
				return []live.NewEvent{{Type: EventUpdated, Data: Change{Values: map[string]json.RawMessage{f.ID: orNull(out)}, Old: map[string]json.RawMessage{f.ID: orNull(c.record[f.ID])}}}}, nil
			},
		},
		putBackSpec(),
		forgetSpec(),
		moveSpec(),
		rebalanceSpec(),
		listSpec("record.addTo", "Add to a list", EventAdded,
			"Adds items to a multiEnum, tags, list or to-many relation field, keeping what is there: two people adding at once both keep theirs. Items already there are left."),
		listSpec("record.removeFrom", "Remove from a list", EventRemoved,
			"Removes items from a multiEnum, tags, list or to-many relation field, leaving the others."),
		{
			id: "record.convert", title: "Convert a record's value", action: "record.update", internal: true, events: []string{EventConverted},
			description: "Converts one field's value when its type changes; sent by the converter.",
			args:        `{"type":"object","properties":{` + entityArg + `,"field":{"type":"string"},"from":{"type":"object"},"to":{"type":"object"}},"required":["entity","field","from","to"]}`,
			example:     `{"entity":"task","field":"size","from":{"id":"size","name":"size","type":"text"},"to":{"id":"size","name":"size","type":"number"}}`,
			decide: func(c *decision) ([]live.NewEvent, []live.Problem) {
				a, problems := decode[struct {
					Field    string
					From, To records.Field
				}](c.Args)
				if problems != nil {
					return nil, problems
				}
				v := c.record[a.Field]
				if records.IsNull(v) {
					return nil, nil
				}
				out, err := records.Convert(a.From, a.To, v)
				if err == nil && same(out, v) {
					return nil, nil
				}
				change := Change{Values: map[string]json.RawMessage{a.Field: orNull(out)}, Old: map[string]json.RawMessage{a.Field: v}}
				if err != nil {
					change.Problems = map[string]string{a.Field: fmt.Sprintf("%s could not become a %s (%v), so it was cleared; its old value is in the record's history", v, a.To.Type, err)}
				}
				return []live.NewEvent{{Type: EventConverted, Data: change}}, nil
			},
		},
		{
			id: "record.recompute", title: "Recompute a record", action: "record.update", internal: true, events: []string{EventRecomputed},
			description: "Writes a record's computed values again; sent when a formula or rollup is published anew, or when records a rollup reads change.",
			args:        `{"type":"object","properties":{` + entityArg + `},"required":["entity"]}`,
			example:     `{"entity":"project"}`,
			decide: func(c *decision) ([]live.NewEvent, []live.Problem) {
				return []live.NewEvent{{Type: EventRecomputed, Data: Change{}}}, nil
			},
		},
	}
}

func listSpec(id, title, event, description string) spec {
	return spec{
		id: id, title: title, action: "record.update", events: []string{event}, description: description,
		args:    `{"type":"object","properties":{` + entityArg + `,"field":{"type":"string","description":"The field's id"},"items":{"type":"array","description":"The items, as the field holds them"},` + expectArg + `},"required":["entity","field","items"]}`,
		example: `{"entity":"task","field":"tags","items":["urgent"]}`,
		decide: func(c *decision) ([]live.NewEvent, []live.Problem) {
			a, problems := decode[struct {
				Field  string
				Items  json.RawMessage
				Expect uint64
			}](c.Args)
			if problems == nil {
				problems = c.expect(struct{ Expect uint64 }{a.Expect})
			}
			if problems != nil {
				return nil, problems
			}
			f, problems := c.field(a.Field, "args.field")
			if problems != nil {
				return nil, problems
			}
			if _, many := records.ItemOf(f); !many {
				return nil, problem("args.field", fmt.Sprintf("%s is a %s, not a list", f.Name, f.Type), "set it with record.update")
			}
			out, err := records.CheckValue(f, a.Items)
			if err != nil {
				return nil, problem("args.items", f.Name+": "+err.Error(), "")
			}
			var items, have []json.RawMessage
			_ = json.Unmarshal(out, &items)
			_ = json.Unmarshal(c.record[f.ID], &have)
			var changed []json.RawMessage
			for _, it := range items {
				there := false
				for _, h := range have {
					there = there || same(h, it)
				}
				if there == (event == EventRemoved) {
					changed = append(changed, it)
				}
			}
			if len(changed) == 0 {
				return nil, nil
			}
			return []live.NewEvent{{Type: event, Data: Change{Field: f.ID, Items: changed}}}, nil
		},
	}
}

func orNull(v json.RawMessage) json.RawMessage {
	if v == nil {
		return json.RawMessage("null")
	}
	return v
}

// waitTimeout is how long a caller waits for its own commit to be
// projected.
const waitTimeout = 2 * time.Second

// updated decides record.update; placed lets set hold positions too.
func updated(placed bool) func(c *decision) ([]live.NewEvent, []live.Problem) {
	return func(c *decision) ([]live.NewEvent, []live.Problem) {
		a, problems := decode[struct {
			Set    map[string]json.RawMessage
			Expect uint64
		}](c.Args)
		if problems != nil {
			return nil, problems
		}
		if problems := c.expect(struct{ Expect uint64 }{a.Expect}); problems != nil {
			return nil, problems
		}
		change := Change{Values: map[string]json.RawMessage{}, Old: map[string]json.RawMessage{}}
		for id, v := range a.Set {
			out, ps := c.value(id, v, "args.set."+id)
			if ps == nil && !placed {
				ps = c.notRank(id, "args.set."+id)
			}
			problems = append(problems, ps...)
			if ps == nil && !same(out, c.record[id]) {
				change.Values[id] = orNull(out)
				change.Old[id] = orNull(c.record[id])
			}
		}
		if problems != nil || len(change.Values) == 0 {
			return nil, problems
		}
		return []live.NewEvent{{Type: EventUpdated, Data: change}}, nil
	}
}

// Place is record.update that may also set positions (ranks from
// records.RankAmong): how a command graph's Write records puts many records
// in another column at once, where record.move puts one. It is no command,
// so nobody sends it.
const Place = "record.place"

// written is the command a graph's write is decided by.
func written(typ string) (spec, bool) {
	place := typ == Place
	if place {
		typ = "record.update"
	}
	for _, s := range commandSpecs() {
		if s.id == typ && !s.internal {
			if place {
				s.decide = updated(true)
			}
			return s, true
		}
	}
	return spec{}, false
}
