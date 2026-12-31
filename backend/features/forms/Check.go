package forms

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"

	"github.com/SgtFlame/foundation/backend/features/records"
)

// Problem is one thing wrong with a definition or a submission, at a path
// such as fields.<id>.target.field.
type Problem struct {
	Path    string `json:"path"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Types finds an entity type's published version by id.
type Types func(id string) (records.EntityType, bool)

// Order returns d's fields in the order a person meets them: by page, in
// the order of Pages (fields of an unknown or empty page last), then as
// listed (rank order, as formDefinition gives them).
func (d Definition) Order() []Field {
	pageAt := map[string]int{}
	for i, p := range d.Pages {
		pageAt[p.ID] = i
	}
	at := func(f Field) int {
		if i, ok := pageAt[f.Page]; ok {
			return i
		}
		return len(d.Pages)
	}
	out := slices.Clone(d.Fields)
	slices.SortStableFunc(out, func(a, b Field) int { return at(a) - at(b) })
	return out
}

// Check checks a definition against the published entity types (forge 45a):
// targets exist and are writable fields of their types, the targets'
// required fields are covered, conditions read earlier fields only and use
// known operators, hidden fields are filled from the link or a default, and
// ids are unique. form.publish refuses a definition with problems.
func Check(d Definition, types Types) []Problem {
	var out []Problem
	add := func(path, code, format string, a ...any) {
		out = append(out, Problem{Path: path, Code: code, Message: fmt.Sprintf(format, a...)})
	}
	entities := map[string]records.EntityType{}
	primary, ok := types(d.Entity)
	if d.Entity == "" || !ok {
		add("entity", "unknown_entity", "the form's record type %q is not a published entity type", d.Entity)
	} else {
		entities[Primary] = primary
	}
	for _, t := range d.Targets {
		p := "targets." + t.ID
		if t.ID == "" || t.ID == Primary || entities[t.ID].ID != "" {
			add(p+".id", "bad_target_id", "a target needs its own id, other than %q", Primary)
			continue
		}
		e, ok := types(t.Entity)
		if !ok {
			add(p+".entity", "unknown_entity", "%q is not a published entity type", t.Entity)
			continue
		}
		entities[t.ID] = e
		if t.Match != "" {
			if _, _, ok := e.FieldByID(t.Match); !ok {
				add(p+".match", "unknown_field", "%s has no field %q to match on", e.Name, t.Match)
			}
		}
		if t.Link != "" {
			f, _, ok := e.FieldByID(t.Link)
			if !ok || f.Type != "relation" || f.Relation == nil || f.Relation.Entity != d.Entity {
				add(p+".link", "bad_link", "%s's field %q is not a relation to the form's record type", e.Name, t.Link)
			}
		}
	}
	checkIntake(d, primary, add)
	seen := map[string]bool{}
	covered := map[string]map[string]bool{}
	for _, f := range d.Order() {
		p := "fields." + f.ID
		if f.ID == "" || seen[f.ID] {
			add(p, "bad_field_id", "every field needs its own id")
			continue
		}
		for _, cl := range append(append([]Clause{}, condOf(f).All...), condOf(f).Any...) {
			switch {
			case !slices.Contains(Ops, cl.Op):
				add(p+".condition", "bad_condition", "unknown operator %q", cl.Op)
			case !seen[cl.Field]:
				add(p+".condition", "bad_condition", "a condition may only read an earlier field, not %q", cl.Field)
			}
		}
		seen[f.ID] = true
		if f.Kind == KindHidden && f.FromQuery == "" && len(f.Default) == 0 {
			add(p+".fromQuery", "hidden_unfilled", "a hidden field is filled from the link (fromQuery) or a default")
		}
		if f.Validation != nil && f.Validation.Pattern != "" {
			if _, err := regexp.Compile(f.Validation.Pattern); err != nil {
				add(p+".validation.pattern", "bad_pattern", "the pattern does not compile")
			}
		}
		if !Holds(f.Kind) || f.Target == nil {
			continue
		}
		e, ok := entities[f.Target.Record]
		if !ok {
			add(p+".target.record", "unknown_target", "no target %q", f.Target.Record)
			continue
		}
		tf, _, ok := e.FieldByID(f.Target.Field)
		switch {
		case !ok || tf.Hidden:
			add(p+".target.field", "unknown_field", "%s has no field %q", e.Name, f.Target.Field)
		case records.IsComputed(tf):
			add(p+".target.field", "computed_field", "%s's field %q is computed and cannot be set", e.Name, f.Target.Field)
		case f.Kind != KindHidden && f.Kind != tf.Type:
			add(p+".kind", "kind_mismatch", "a %s field cannot fill %s's %s field %q", f.Kind, e.Name, tf.Type, tf.ID)
		default:
			if covered[f.Target.Record] == nil {
				covered[f.Target.Record] = map[string]bool{}
			}
			covered[f.Target.Record][tf.ID] = true
		}
	}
	for id, e := range entities {
		// Its app's command fills what an intake leaves out
		if id == Primary && intakeOf(e) != nil {
			continue
		}
		for _, tf := range e.Visible() {
			if tf.Required && len(tf.Default) == 0 && !records.IsComputed(tf) && !covered[id][tf.ID] && !linked(d, id, tf.ID) {
				add("targets."+id, "required_uncovered", "%s's required field %q has no form field", e.Name, tf.Name)
			}
		}
	}
	return out
}

func condOf(f Field) Condition {
	if f.Condition == nil {
		return Condition{}
	}
	return *f.Condition
}

// linked tells whether field of target id is its link to the primary
// record, which the submission fills itself.
func linked(d Definition, id, field string) bool {
	for _, t := range d.Targets {
		if t.ID == id && t.Link == field {
			return true
		}
	}
	return false
}

// Values is what a submission writes: per target id (Primary or an extra
// target's), the values by field.
type Values map[string]map[string]json.RawMessage
