package entities

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// The fields people add to an application's entity type (forge 57a,
// documentation/Records.md › Fields people add): an aggregate of their own
// beside the type, so the application's draft never has them and an update
// of it never touches them. Every publication of the type joins them after
// its own fields, and each change to them publishes the type again, since
// records, indexes, tables and pages all follow published versions.

// OwnType is the target type of the fields people added to an entity
// type, by the type's id, and OwnProjector its projection.
const (
	OwnType      = "ownFields"
	OwnProjector = "records.ownFields"
	EventOwnSet  = "ownFieldsSet" // Own: every field as it now is
)

// Own is the records.ownFields projection's value: every field people
// added to one entity type, in order, the removed ones hidden.
type Own struct {
	Fields []records.Field `json:"fields"`
}

func foldOwn(f live.Fold) (json.RawMessage, error) {
	if f.Event.Type != EventOwnSet {
		return f.State, nil
	}
	o, err := decode[Own](f.Event.Data)
	if err != nil {
		return nil, err
	}
	return json.Marshal(o)
}

// OwnFieldType is one kind of field people may add.
type OwnFieldType struct {
	Type   string `json:"type"`
	Format string `json:"format,omitempty"`
	Title  string `json:"title"`
}

// OwnFieldTypes are the kinds people may add, as a spreadsheet's columns
// have them: none that needs an expression, another type or an upload.
var OwnFieldTypes = []OwnFieldType{
	{Type: "text", Title: "Text"},
	{Type: "longText", Title: "Long text"},
	{Type: "number", Title: "Number"},
	{Type: "money", Title: "Money"},
	{Type: "date", Title: "Date"},
	{Type: "bool", Title: "Yes or no"},
	{Type: "enum", Title: "One of a list"},
	{Type: "multiEnum", Title: "Several of a list"},
	{Type: "text", Format: records.FormatURL, Title: "Link"},
	{Type: "user", Title: "Person"},
}

// join is e with the fields people added after its own.
func join(e records.EntityType, own []records.Field) records.EntityType {
	e = e.Shipped()
	for _, f := range own {
		if _, _, taken := e.FieldByID(f.ID); !taken {
			e.Fields = append(e.Fields, f)
		}
	}
	return e
}

// read is a projected value of the command's own entity type, through the
// decision when it can, so that it is as the last commit left it.
func (c *decision) read(projector, typ string) (json.RawMessage, error) {
	t := live.Target{Area: live.AreaDefinitions, Type: typ, ID: c.Target.ID}
	if c.Read != nil {
		return c.Read(projector, t)
	}
	v, _, err := c.deps.Projections.Get(c.Context(), c.Principal.TenantID, projector, t.Key())
	return v.Value, err
}

// ownFields are the fields people added to the command's entity type.
func (c *decision) ownFields() ([]records.Field, error) {
	raw, err := c.read(OwnProjector, OwnType)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	o, err := decode[Own](raw)
	return o.Fields, err
}

// ownDecision is one entity.own.* command's view: the published type and
// the fields people added to it.
type ownDecision struct {
	*decision
	last   records.EntityType // the last published version
	fields []records.Field
	args   ownArgs
}

type ownArgs struct {
	Field string  `json:"field"`
	In    string  `json:"in"`
	After *string `json:"after"`
	// Fields are those entity.own.useFields leaves in use
	Fields []string `json:"fields"`
}

// scoped reports whether a field is used where the command is: in the
// record it names, or anywhere when it names none.
func scoped(f records.Field, in string) bool {
	return in == "" || f.Own != nil && slices.Contains(f.Own.In, in)
}

// usedIn is where f is used once it is in one more record, and notIn once
// it is in one less. The records are kept in order of their ids, so that an
// undo gives back the same.
func usedIn(f records.Field, in string) *records.OwnField {
	out := &records.OwnField{In: append(slices.Clone(f.Own.In), in), Made: f.Own.Made}
	slices.Sort(out.In)
	return out
}

func notIn(f records.Field, in string) *records.OwnField {
	return &records.OwnField{In: slices.DeleteFunc(slices.Clone(f.Own.In), func(id string) bool { return id == in }), Made: f.Own.Made}
}

// at finds the field the command names, where the command is.
func (c *ownDecision) at() (int, []live.Problem) {
	i := slices.IndexFunc(c.fields, func(f records.Field) bool { return f.ID == c.args.Field })
	if i < 0 || !scoped(c.fields[i], c.args.In) {
		return -1, problem("args.field", fmt.Sprintf("there is no field %q that people added here", c.args.Field), "see the fields with the entity.own query; a field the application came with is not changed this way")
	}
	if c.args.In == "" {
		// Named nowhere, it is changed wherever it is used. The bus asked
		// about the type, which somebody with a role on one project passes
		return i, c.everywhere(c.fields[i])
	}
	return i, nil
}

// defines reports whether the principal may define the fields of the
// record in.
func (c *ownDecision) defines(in string) bool {
	res := ownResource(c.Principal, c.last, in)
	return authz.Check(c.Context(), c.Principal, "record.define", res).Err("record.define", res) == nil
}

// loses reports whether changing old into f may clear or misread what
// records hold: another type or currency, or a choice taken away.
func loses(old, f records.Field) bool {
	return f.Type != old.Type || f.Format != old.Format || f.Currency != old.Currency || slices.ContainsFunc(old.Options, func(o records.Option) bool {
		return !slices.ContainsFunc(f.Options, func(x records.Option) bool { return x.ID == o.ID })
	})
}

// visibleAt is a field by index, which must not be removed.
func (c *ownDecision) visibleAt() (int, []live.Problem) {
	i, problems := c.at()
	if problems == nil && c.fields[i].Hidden {
		return i, problem("args.field", fmt.Sprintf("%s is removed", c.fields[i].Name), "put it back first with entity.own.restoreField")
	}
	return i, problems
}

// needsPlace refuses a command that must name the record a field is kept
// to and does not.
func (c *ownDecision) needsPlace() []live.Problem {
	if by := c.last.Own.By; by != "" && c.args.In == "" {
		return problem("args.in", fmt.Sprintf("the fields of %s belong to a %s", c.last.Name, c.byName()), "give in, the id of its "+by)
	}
	return nil
}

// byName is what people call what a field is kept to: "project".
func (c *ownDecision) byName() string {
	f, _, _ := c.last.FieldByID(c.last.Own.By)
	return strings.ToLower(f.Name)
}

// fits checks a field as it would be where it is used: its definition, its
// name among the others there, and how many there are.
func (c *ownDecision) fits(f records.Field) []live.Problem {
	ok := slices.ContainsFunc(OwnFieldTypes, func(t OwnFieldType) bool { return t.Type == f.Type })
	if !ok {
		return problem("args.type", fmt.Sprintf("a field of type %q cannot be added here", f.Type), "use one of "+ownTypeList())
	}
	alone := records.EntityType{ID: c.last.ID, Name: c.last.Name, Fields: []records.Field{f}}
	if problems := records.Check(alone, nil); len(problems) > 0 {
		for i := range problems {
			problems[i].Path = "args." + strings.TrimPrefix(problems[i].Path, "fields."+f.ID+".")
		}
		return problems
	}
	limit := c.last.Own.Max
	if limit == 0 {
		limit = records.MaxOwnFields
	}
	places := f.Own.In
	if len(places) == 0 {
		places = []string{""}
	}
	same := func(o records.Field) bool {
		return !o.Hidden && o.ID != f.ID && strings.EqualFold(strings.TrimSpace(o.Name), strings.TrimSpace(f.Name))
	}
	if slices.ContainsFunc(c.last.Shipped().Fields, same) {
		return problem("args.name", fmt.Sprintf("there is already a field named %q", f.Name), "choose another name")
	}
	for _, in := range places {
		n := 1
		for _, o := range c.fields {
			if o.ID == f.ID || o.Hidden || !scoped(o, in) {
				continue
			}
			n++
			if same(o) {
				return problem("args.name", fmt.Sprintf("there is already a field named %q", o.Name), "choose another name")
			}
		}
		if n > limit {
			return problem("args", fmt.Sprintf("there can be at most %d fields of your own here", limit), "remove one first")
		}
	}
	return nil
}

func ownTypeList() string {
	var out []string
	for _, t := range OwnFieldTypes {
		if t.Format == "" {
			out = append(out, t.Type)
		}
	}
	return strings.Join(out, ", ")
}

// everywhere refuses a change to a field that is also used in other
// records than the one named, to those who may not define them all.
func (c *ownDecision) everywhere(f records.Field) []live.Problem {
	for _, in := range f.Own.In {
		if in != c.args.In && !c.defines(in) {
			return []live.Problem{{Code: "forbidden", Path: "args.field", Message: fmt.Sprintf("%s is also used in another %s, which you may not change", f.Name, c.byName()), Fix: "ask somebody who may change both, or add a field of your own with another name"}}
		}
	}
	return nil
}

// ownResource is where record.define is checked for the fields people add
// to e: on e itself, or on the record of e.Own.By they are kept to. With
// none named it is their type, which a role on one record passes as well,
// so everywhere then asks about each.
func ownResource(p features.Principal, e records.EntityType, in string) string {
	if e.Own == nil || e.Own.By == "" {
		return records.Resource(p, e.ID)
	}
	f, _, _ := e.FieldByID(e.Own.By)
	if f.Relation == nil {
		return records.Resource(p, e.ID)
	}
	if !live.ValidToken(in) {
		return records.Resource(p, f.Relation.Entity)
	}
	return records.ParentResource(p, records.Parent{Entity: f.Relation.Entity, ID: in})
}

// giveOptions completes the options of a choice field: an option given
// without an id keeps that of the old one with its name, or gets one made
// from it.
func giveOptions(options, old []records.Option) {
	for i := range options {
		o := &options[i]
		if o.ID != "" {
			continue
		}
		if j := slices.IndexFunc(old, func(x records.Option) bool { return strings.EqualFold(x.Name, o.Name) }); j >= 0 {
			o.ID = old[j].ID
			continue
		}
		o.ID = newID(slug(o.Name), func(id string) bool {
			has := func(x records.Option) bool { return x.ID == id }
			return slices.ContainsFunc(options, has) || slices.ContainsFunc(old, has)
		})
	}
}

const (
	ownFieldArg = `"field":{"type":"string","description":"The field's id, as the entity.own query gives it"}`
	ownInArg    = `"in":{"type":"string","description":"The record it is for, when the type's fields are kept to one: a project's id for tasks"}`
	ownProps    = `"description":{"type":"string","description":"What it holds, shown as help and read by a model"},` +
		`"options":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string","description":"Made from the name when left out"},"name":{"type":"string"},"color":{"type":"string"}},"required":["name"]},"description":"enum, multiEnum: what can be chosen, in order"},` +
		`"currency":{"type":"string","description":"money: the currency, such as USD; any when left out"},` +
		`"format":{"type":"string","description":"text: \"url\" for the address of a web page"}`
)

type ownSpec struct {
	id, title, description, args, example string
	decide                                func(c *ownDecision) ([]records.Field, live.Op, []live.Problem)
}

func ownSpecs() []ownSpec {
	op := func(c *ownDecision, command string, args map[string]any) live.Op {
		if c.args.In != "" {
			args["in"] = c.args.In
		}
		return live.OpOf(command, c.Target.ID, args)
	}
	typeEnum := func() string {
		raw, _ := json.Marshal(strings.Split(ownTypeList(), ", "))
		return string(raw)
	}()
	return []ownSpec{
		{
			id: "entity.own.addField", title: "Add a field of your own",
			description: "Adds a field people need to an application's records, such as Region on a contact or Budget on one project's tasks, without changing the application: an update of it leaves the field and its values alone. The target is the entity type, which says whether it takes such fields. It is never required and has no default. Its id begins with own_ and is made from the name. For a type whose fields are kept to a record, such as a project, give in.",
			args:        `{"type":"object","properties":{"name":{"type":"string","description":"What people call it"},"type":{"type":"string","enum":` + typeEnum + `,"description":"What it holds"},` + ownProps + `,` + ownInArg + `},"required":["name","type"]}`,
			example:     `{"name":"Region","type":"enum","options":[{"name":"North"},{"name":"South"}]}`,
			decide: func(c *ownDecision) ([]records.Field, live.Op, []live.Problem) {
				if problems := c.needsPlace(); problems != nil {
					return nil, live.Op{}, problems
				}
				if len(c.fields) >= records.MaxOwnFieldsKept {
					return nil, live.Op{}, problem("args", fmt.Sprintf("%s has %d fields of your own, removed ones included, which is the most it can keep", c.last.Name, len(c.fields)), "put back a removed field and change it instead")
				}
				in, problems := args[records.Field](c.decision)
				if problems != nil {
					return nil, live.Op{}, problems
				}
				f := records.Field{Name: strings.TrimSpace(in.Name), Type: in.Type, Description: in.Description, Options: in.Options, Currency: in.Currency, Format: in.Format, Own: &records.OwnField{}}
				if c.args.In != "" {
					f.Own.In, f.Own.Made = []string{c.args.In}, c.args.In
				}
				f.ID = newID(records.OwnPrefix+slug(f.Name), func(id string) bool {
					_, _, ok := join(c.last, c.fields).FieldByID(id)
					return ok
				})
				giveOptions(f.Options, nil)
				records.Normalize(&f)
				if problems := c.fits(f); problems != nil {
					return nil, live.Op{}, problems
				}
				return append(c.fields, f), op(c, "entity.own.removeField", map[string]any{"field": f.ID}), nil
			},
		},
		{
			id: "entity.own.updateField", title: "Change a field of your own",
			description: "Changes a field people added: its name, description, type, options or currency. A property left out stays; an empty one clears it. Values are kept by the field's id, so a rename keeps them; another type converts them, and one that cannot be converted is cleared and listed as a problem on its record. A field used in several projects changes in all of them: those who may change the project it was made in may rename it and add choices, and anything that may lose values asks for the right in each.",
			args:        `{"type":"object","properties":{` + ownFieldArg + `,"name":{"type":"string","description":"What people call it"},"type":{"type":"string","enum":` + typeEnum + `,"description":"What it holds"},` + ownProps + `,` + ownInArg + `},"required":["field"]}`,
			example:     `{"field":"own_region","name":"Sales region"}`,
			decide: func(c *ownDecision) ([]records.Field, live.Op, []live.Problem) {
				i, problems := c.visibleAt()
				if problems != nil {
					return nil, live.Op{}, problems
				}
				old := c.fields[i]
				var patch map[string]json.RawMessage
				_ = json.Unmarshal(c.Args, &patch)
				f := old
				if t, ok := patch["type"]; ok {
					if _ = json.Unmarshal(t, &f.Type); f.Type != old.Type {
						f.Options, f.Currency, f.Format, f.Scale = nil, "", "", nil
					}
				}
				for k, to := range map[string]*string{"name": &f.Name, "description": &f.Description, "currency": &f.Currency, "format": &f.Format} {
					v, ok := patch[k]
					if !ok {
						continue
					}
					if err := json.Unmarshal(v, to); err != nil {
						return nil, live.Op{}, problem("args."+k, err.Error(), "")
					}
				}
				if v, ok := patch["options"]; ok {
					f.Options = nil
					if err := json.Unmarshal(v, &f.Options); err != nil {
						return nil, live.Op{}, problem("args.options", err.Error(), "")
					}
					if len(f.Options) == 0 {
						f.Options = nil
					}
					giveOptions(f.Options, old.Options)
				}
				f.Name = strings.TrimSpace(f.Name)
				records.Normalize(&f)
				if equalJSON(f, old) {
					return nil, live.Op{}, nil
				}
				// Where it was made first it may be renamed and given choices,
				// wherever else it is used: somebody who copied a project does
				// not take its column from its administrators. A change that may
				// lose what records hold asks for all of them
				if loses(old, f) || !slices.Contains(old.Own.In, old.Own.Made) || !c.defines(old.Own.Made) {
					if problems := c.everywhere(old); problems != nil {
						return nil, live.Op{}, problems
					}
				}
				if problems := c.fits(f); problems != nil {
					return nil, live.Op{}, problems
				}
				fields := slices.Clone(c.fields)
				fields[i] = f
				back := map[string]any{"field": old.ID, "name": old.Name, "type": old.Type, "description": old.Description, "currency": old.Currency, "format": old.Format, "options": append([]records.Option{}, old.Options...)}
				return fields, op(c, "entity.own.updateField", back), nil
			},
		},
		{
			id: "entity.own.moveField", title: "Move a field of your own",
			description: "Puts a field people added after another of them, or first when after is left out: the order forms and lists show them in.",
			args:        `{"type":"object","properties":{` + ownFieldArg + `,"after":{"type":"string","description":"The field it comes after, by id; left out, it is the first"},` + ownInArg + `},"required":["field"]}`,
			example:     `{"field":"own_region","after":"own_tier"}`,
			decide: func(c *ownDecision) ([]records.Field, live.Op, []live.Problem) {
				i, problems := c.visibleAt()
				if problems != nil {
					return nil, live.Op{}, problems
				}
				f := c.fields[i]
				rest := slices.Delete(slices.Clone(c.fields), i, i+1)
				to := 0
				if c.args.After != nil && *c.args.After != "" {
					j := slices.IndexFunc(rest, func(o records.Field) bool { return o.ID == *c.args.After })
					if j < 0 || !scoped(rest[j], c.args.In) {
						return nil, live.Op{}, problem("args.after", fmt.Sprintf("there is no other field %q that people added here", *c.args.After), "see the fields with the entity.own query")
					}
					to = j + 1
				}
				if to == i {
					return nil, live.Op{}, nil
				}
				back := map[string]any{"field": f.ID}
				for j := i - 1; j >= 0; j-- {
					if scoped(c.fields[j], c.args.In) {
						back["after"] = c.fields[j].ID
						break
					}
				}
				return slices.Insert(rest, to, f), op(c, "entity.own.moveField", back), nil
			},
		},
		{
			id: "entity.own.useField", title: "Use a field of your own in another project",
			description: "Uses a field people added in one more record, such as a project whose tasks need the same column: it is the same field with the same choices, so a report over both counts it once. in is the record to use it in.",
			args:        `{"type":"object","properties":{` + ownFieldArg + `,` + ownInArg + `},"required":["field","in"]}`,
			example:     `{"field":"own_budget","in":"0N1P7Z2K9QF3S"}`,
			decide: func(c *ownDecision) ([]records.Field, live.Op, []live.Problem) {
				if c.last.Own.By == "" {
					return nil, live.Op{}, problem("target", fmt.Sprintf("the fields of %s are of every record already", c.last.Name), "")
				}
				if problems := c.needsPlace(); problems != nil {
					return nil, live.Op{}, problems
				}
				i := slices.IndexFunc(c.fields, func(f records.Field) bool { return f.ID == c.args.Field })
				if i < 0 || c.fields[i].Hidden || !c.shown(c.fields[i]) {
					return nil, live.Op{}, problem("args.field", fmt.Sprintf("there is no field %q to use", c.args.Field), "see those of other projects in the entity.own query's others")
				}
				if scoped(c.fields[i], c.args.In) {
					return nil, live.Op{}, nil
				}
				f := c.fields[i]
				f.Own = usedIn(f, c.args.In)
				if problems := c.fits(f); problems != nil {
					return nil, live.Op{}, problems
				}
				fields := slices.Clone(c.fields)
				fields[i] = f
				return fields, op(c, "entity.own.removeField", map[string]any{"field": f.ID}), nil
			},
		},
		{
			id: "entity.own.useFields", title: "Choose which fields of your own a project uses",
			description: "Makes the fields people added that one record uses, such as a project whose tasks have them, exactly those named: one it lacks is used there as well, the same field with the same choices, and one that is left out is taken out of it, as entity.own.removeField does. For a project made from another, which keeps its columns, and for one that is deleted, with none.",
			args:        `{"type":"object","properties":{"fields":{"type":"array","items":{"type":"string"},"description":"The ids of the fields it uses, as the entity.own query gives them"},` + ownInArg + `},"required":["fields","in"]}`,
			example:     `{"fields":["own_budget","own_region"],"in":"0N1P7Z2K9QF3S"}`,
			decide: func(c *ownDecision) ([]records.Field, live.Op, []live.Problem) {
				if c.last.Own.By == "" {
					return nil, live.Op{}, problem("target", fmt.Sprintf("the fields of %s are of every record already", c.last.Name), "")
				}
				if problems := c.needsPlace(); problems != nil {
					return nil, live.Op{}, problems
				}
				for _, id := range c.args.Fields {
					i := slices.IndexFunc(c.fields, func(f records.Field) bool { return f.ID == id })
					if i < 0 || !scoped(c.fields[i], c.args.In) && (c.fields[i].Hidden || !c.shown(c.fields[i])) {
						return nil, live.Op{}, problem("args.fields", fmt.Sprintf("there is no field %q to use", id), "see this project's fields and those of others in the entity.own query")
					}
				}
				before := c.fields
				was, changed := []string{}, false
				c.fields = slices.Clone(before)
				var added []int
				for i, f := range before {
					here, want := scoped(f, c.args.In) && !f.Hidden, slices.Contains(c.args.Fields, f.ID)
					if here {
						was = append(was, f.ID)
					}
					switch {
					case here == want:
						continue
					case want && f.Hidden:
						f.Hidden, f.Own = false, &records.OwnField{In: []string{c.args.In}, Made: f.Own.Made}
						added = append(added, i)
					case want:
						f.Own = usedIn(f, c.args.In)
						added = append(added, i)
					case len(f.Own.In) > 1:
						f.Own = notIn(f, c.args.In)
					default:
						f.Hidden = true
					}
					c.fields[i], changed = f, true
				}
				if !changed {
					return nil, live.Op{}, nil
				}
				for _, i := range added {
					if problems := c.fits(c.fields[i]); problems != nil {
						return nil, live.Op{}, problems
					}
				}
				return c.fields, op(c, "entity.own.useFields", map[string]any{"fields": was}), nil
			},
		},
		{
			id: "entity.own.removeField", title: "Remove a field of your own",
			description: "Removes a field people added. With in, it is taken out of that project alone, and stays in the others that use it; without, or from the last one, it is removed everywhere. Its values are kept, and entity.own.restoreField puts it back with them.",
			args:        `{"type":"object","properties":{` + ownFieldArg + `,` + ownInArg + `},"required":["field"]}`,
			example:     `{"field":"own_region"}`,
			decide: func(c *ownDecision) ([]records.Field, live.Op, []live.Problem) {
				i, problems := c.at()
				if problems != nil || c.fields[i].Hidden {
					return nil, live.Op{}, problems
				}
				f := c.fields[i]
				inverse := op(c, "entity.own.restoreField", map[string]any{"field": f.ID})
				if c.args.In != "" && len(f.Own.In) > 1 {
					f.Own = notIn(f, c.args.In)
					inverse = op(c, "entity.own.useField", map[string]any{"field": f.ID})
				} else {
					f.Hidden = true
				}
				fields := slices.Clone(c.fields)
				fields[i] = f
				return fields, inverse, nil
			},
		},
		{
			id: "entity.own.restoreField", title: "Put back a field of your own",
			description: "Puts back a removed field people added, with the values its records kept. With in, it is put back in that project alone.",
			args:        `{"type":"object","properties":{` + ownFieldArg + `,` + ownInArg + `},"required":["field"]}`,
			example:     `{"field":"own_region"}`,
			decide: func(c *ownDecision) ([]records.Field, live.Op, []live.Problem) {
				i, problems := c.at()
				if problems != nil || !c.fields[i].Hidden {
					return nil, live.Op{}, problems
				}
				f := c.fields[i]
				f.Hidden = false
				if c.args.In != "" {
					f.Own = &records.OwnField{In: []string{c.args.In}, Made: f.Own.Made}
				}
				if problems := c.fits(f); problems != nil {
					return nil, live.Op{}, problems
				}
				fields := slices.Clone(c.fields)
				fields[i] = f
				return fields, op(c, "entity.own.removeField", map[string]any{"field": f.ID}), nil
			},
		},
	}
}

// shown reports whether the principal may know of a field: one of every
// record, or used in a record they may read.
func (c *ownDecision) shown(f records.Field) bool {
	_, ok := seenField(c.ServiceArgs, c.deps, c.last, f, map[string]bool{})
	return ok
}

// run decides an entity.own.* command: the change to the fields, and the
// type published again with them.
func (c *ownDecision) run(s ownSpec) ([]live.NewEvent, []live.Problem) {
	fields, inverse, problems := s.decide(c)
	if problems != nil || fields == nil {
		return nil, problems
	}
	if err := Follow(c.ServiceArgs, c.deps); err != nil {
		return nil, problem("", "the published versions cannot be kept: "+err.Error(), "")
	}
	if c.deps.OnPublish != nil {
		if err := c.deps.OnPublish(c.ServiceArgs); err != nil {
			return nil, problem("", "the records cannot follow the new version: "+err.Error(), "")
		}
	}
	e := join(c.last, fields)
	e.Version = max(c.draft.Published, c.last.Version) + 1
	p := publication(&c.last, e)
	p.Own = true
	// The application is not changed by it, so the op is logged under none
	c.Undo("", inverse)
	own := live.Target{Area: live.AreaDefinitions, Type: OwnType, ID: c.Target.ID}
	// The type's event is last, so the command's sequence is the one the
	// published version is waited for at
	return []live.NewEvent{{Type: EventOwnSet, Data: Own{Fields: fields}, Target: &own}, {Type: EventPublished, Data: p}}, nil
}

func contributeOwn(reg *extensions.Registry, deps func() Deps) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: OwnProjector, Source: "records"}, Title: "Fields people added",
		Description: "The fields people added to each application's entity type, the removed ones hidden: {fields}. They are kept apart from the type's draft and joined to it when it is published",
		Area:        live.AreaDefinitions, Types: []string{OwnType}, Fold: foldOwn,
	})
	for _, s := range ownSpecs() {
		live.Commands.Register(reg, live.Command{
			Descriptor: extensions.Descriptor{ID: s.id, Source: "records"}, Title: s.title, Description: s.description,
			Args: json.RawMessage(s.args), Examples: []json.RawMessage{json.RawMessage(s.example)}, Events: []string{EventPublished, EventOwnSet},
			Area: live.AreaDefinitions, TargetType: TargetType, Projection: DraftProjector, NoBranch: true,
			Action: "record.define",
			ResourceOf: func(args features.ServiceArgs, t live.Target, raw json.RawMessage) string {
				a, _ := decode[ownArgs](raw)
				return ownResource(args.Principal, lastOf(args, deps(), t.ID), a.In)
			},
			Decide: func(d live.Decision) ([]live.NewEvent, []live.Problem) {
				c := &ownDecision{decision: &decision{Decision: d, deps: deps()}}
				if d.State != nil {
					if err := json.Unmarshal(d.State, &c.draft); err != nil {
						return nil, problem("", "the entity type cannot be read: "+err.Error(), "")
					}
					c.exists = true
				}
				raw, err := c.read(PublishedProjector, TargetType)
				if err == nil && len(raw) > 0 {
					err = json.Unmarshal(raw, &c.last)
				}
				if err == nil {
					c.fields, err = c.ownFields()
				}
				if err != nil {
					return nil, problem("", "the entity type cannot be read: "+err.Error(), "")
				}
				if !c.exists || c.last.Version == 0 || c.last.Hidden {
					return nil, problem("target", fmt.Sprintf("there is no published entity type %q", d.Target.ID), "list the entity types with entity.list")
				}
				if c.last.Own == nil {
					return nil, problem("target", fmt.Sprintf("%s does not take fields of your own", c.last.Name), "")
				}
				if c.args, err = decode[ownArgs](d.Args); err != nil {
					return nil, problem("args", err.Error(), "")
				}
				if c.args.In != "" && (c.last.Own.By == "" || !live.ValidToken(c.args.In)) {
					return nil, problem("args.in", fmt.Sprintf("the fields of %s are not kept to %q", c.last.Name, c.args.In), "leave in out")
				}
				return c.run(s)
			},
			Report: func(args features.ServiceArgs, t live.Target, seq uint64) any {
				v, err := deps().Projections.WaitFor(args.Context(), args.Principal.TenantID, PublishedProjector, TargetType+"."+t.ID, seq, 2*time.Second)
				var e records.EntityType
				if err != nil || json.Unmarshal(v.Value, &e) != nil {
					return nil
				}
				return map[string]any{"fields": seen(args, deps(), e).OwnFields()}
			},
		})
	}
	contributeOwnQuery(reg, deps)
}

// lastOf is an entity type's last published version, empty for none.
func lastOf(args features.ServiceArgs, deps Deps, id string) records.EntityType {
	e := records.EntityType{ID: id}
	if !live.ValidToken(id) || deps.Projections == nil {
		return e
	}
	if v, ok, err := deps.Projections.Get(args.Context(), args.Principal.TenantID, PublishedProjector, TargetType+"."+id); err == nil && ok {
		_ = json.Unmarshal(v.Value, &e)
	}
	return e
}

// seenField is a field as the principal may know it: naming only the
// records it is used in that they may read, and not at all when there is
// none of those. A column's name in a project may tell what the project is
// about. known keeps what was found out about each record.
func seenField(args features.ServiceArgs, deps Deps, e records.EntityType, f records.Field, known map[string]bool) (records.Field, bool) {
	if f.Own == nil || len(f.Own.In) == 0 || deps.Sees == nil || e.Own == nil {
		return f, true
	}
	by, _, _ := e.FieldByID(e.Own.By)
	if by.Relation == nil {
		return f, false
	}
	var in []string
	for _, id := range f.Own.In {
		ok, asked := known[id]
		if !asked {
			ok = deps.Sees(args, by.Relation.Entity, id)
			known[id] = ok
		}
		if ok {
			in = append(in, id)
		}
	}
	own := &records.OwnField{In: in}
	if slices.Contains(in, f.Own.Made) {
		own.Made = f.Own.Made
	}
	f.Own = own
	return f, len(in) > 0
}

// seen is e without the fields people added to records the principal may
// not read.
func seen(args features.ServiceArgs, deps Deps, e records.EntityType) records.EntityType {
	known := map[string]bool{}
	fields := make([]records.Field, 0, len(e.Fields))
	for _, f := range e.Fields {
		if f, ok := seenField(args, deps, e, f, known); ok {
			fields = append(fields, f)
		}
	}
	e.Fields = fields
	return e
}

// OwnView is the entity.own query's result.
type OwnView struct {
	Entity string `json:"entity"`
	// Takes is whether the type takes fields of people's own; By the
	// relation field they are kept to, and Max the most shown at once.
	Takes     bool            `json:"takes"`
	By        string          `json:"by,omitempty"`
	Max       int             `json:"max"`
	Fields    []records.Field `json:"fields"`  // where in says, in order
	Removed   []records.Field `json:"removed"` // which can be put back there
	Others    []records.Field `json:"others"`  // used in other records only, which can be used there too
	Types     []OwnFieldType  `json:"types"`   // what can be added
	MayChange bool            `json:"mayChange"`
	Version   int             `json:"version"`
}

func ownView(args features.ServiceArgs, deps Deps, e records.EntityType, in string) OwnView {
	v := OwnView{Entity: e.ID, Fields: []records.Field{}, Removed: []records.Field{}, Others: []records.Field{}, Types: OwnFieldTypes, Version: e.Version}
	if e.Own == nil {
		return v
	}
	v.Takes, v.By, v.Max = true, e.Own.By, e.Own.Max
	if v.Max == 0 {
		v.Max = records.MaxOwnFields
	}
	for _, f := range seen(args, deps, e).OwnFields() {
		switch {
		case !scoped(f, in):
			if !f.Hidden {
				v.Others = append(v.Others, f)
			}
		case f.Hidden:
			v.Removed = append(v.Removed, f)
		default:
			v.Fields = append(v.Fields, f)
		}
	}
	res := ownResource(args.Principal, e, in)
	// Without the record they are kept to, the right is each field's own
	v.MayChange = (v.By == "" || in != "") && authz.Check(args.Context(), args.Principal, "record.define", res).Allowed
	return v
}

func contributeOwnQuery(reg *extensions.Registry, deps func() Deps) {
	type params struct{ Entity, In string }
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "entity.own", Source: "records"}, Title: "Fields people added",
		Description: "The fields people added to an application's entity type, with entity.own.addField: {takes (whether it takes any), by (the relation field they are kept to, such as a task's project), max, fields, removed (which can be put back), others (used in other projects, which can be used here too), types (what can be added), mayChange (whether the reader may), version}. in is the record to answer for, such as a project; without it, every field the reader may see.",
		Params:      json.RawMessage(`{"type":"object","properties":{"entity":{"type":"string","description":"The entity type's id"},"in":{"type":"string","description":"The record they are kept to, such as a project's id"}},"required":["entity"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"entity":"crmContact"}`)},
		Action:      "records.read",
		Resource: func(p features.Principal, raw json.RawMessage) string {
			q, _ := decode[params](raw)
			return records.Resource(p, q.Entity)
		},
		Model: live.ModelMay,
		Run: func(f live.Feed) error {
			q, _ := decode[params](f.Params())
			if !live.ValidToken(q.Entity) || q.In != "" && !live.ValidToken(q.In) {
				return log.Code("entity_not_found").Errorf("%q is not an entity type, or %q not a record", q.Entity, q.In)
			}
			entries, err := f.Store().Watch(f.Context(), f.Args().Principal.TenantID, PublishedProjector, TargetType+"."+q.Entity)
			if err != nil {
				return err
			}
			e := records.EntityType{ID: q.Entity}
			started, pos := false, live.Position{}
			for x := range entries {
				if x == nil {
					started = true
					f.Snapshot(ownView(f.Args(), deps(), e, q.In), pos)
					continue
				}
				pos = pos.Merge(x.Value.Position())
				var next records.EntityType
				if json.Unmarshal(x.Value.Value, &next) != nil {
					continue
				}
				e = next
				if started {
					raw, _ := json.Marshal(ownView(f.Args(), deps(), e, q.In))
					f.Change(live.Delta{Op: "replace", Value: raw}, pos)
				}
			}
			return nil
		},
	})
}
