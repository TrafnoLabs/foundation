package data

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// VolumeField is the text field by which a record says which Volume it
// belongs to: a Docs page's, its comments', a book's sections'. A record of
// a user-defined type (a Docs database's row) belongs to its parent
// record's.
const VolumeField = "volume"

// ClosedField is the yes or no field by which a record says itself that it
// is closed to AI, whatever Volume it belongs to: a book's import, before
// the book has a Volume.
const ClosedField = "closedToAi"

// closedVolumes are the ids of a tenant's Volumes that are closed to AI.
var closedVolumes func(p features.Principal) []string

// SetClosedVolumes tells this package which Volumes are closed to AI
// (forge 81c-1), whose records no model is given.
func SetClosedVolumes(fn func(p features.Principal) []string) { closedVolumes = fn }

func closedFor(p features.Principal) []string {
	if closedVolumes == nil {
		return nil
	}
	return closedVolumes(p)
}

// unmarked is args for telling what is closed, which must see it.
func unmarked(args features.ServiceArgs) features.ServiceArgs {
	args.Ctx = dataclass.Unmarked(args.Context())
	return args
}

// leaveOut keeps a query run for a model outside Axiom (forge 77g-1) to
// what is open to AI, whoever runs it; some tells whether any it would have
// matched is not.
func leaveOut(args features.ServiceArgs, d Deps, q Query) (kept Query, some bool) {
	if !dataclass.LeavesOut(args.Context()) {
		return q, false
	}
	args = unmarked(args)
	open, ok := OpenToAI(args, d, q.Entity, q.Filter)
	if ok && open == q.Filter {
		return q, false
	}
	some = anyClosed(args, d, Aggregation{Entity: q.Entity, Where: q.Where, Filter: q.Filter})
	if !ok {
		open = &Filter{Field: MetaID, Op: "in", Value: json.RawMessage("[]")}
	}
	q.Filter = open
	return q, some
}

// leaveOutRelated is leaveOut for what a query expanded; when a command is
// being decided, which sees all, it notes what it saw.
func leaveOutRelated(args features.ServiceArgs, d Deps, p *planned, rows []Record) []Record {
	switch ctx := args.Context(); {
	case dataclass.LeavesOut(ctx):
		if len(p.expand) > 0 {
			return KeepOpen(args, d, p.e.ID, rows)
		}
	case dataclass.IsForModel(ctx):
		NoteRead(args, d, p.e.ID, rows)
	}
	return rows
}

// closing is how an entity type's records are told to be closed to AI:
// each by its own fields, or all of them by their type's parent.
func closing(args features.ServiceArgs, d Deps, closed []string, entity string) (byField, all bool) {
	args = unmarked(args)
	e, problems := Entity(args, d.Projections, entity)
	if problems != nil {
		return false, false // it has no records to read either
	}
	if hasClosed(e) || hasVolume(e) && len(closed) > 0 {
		return true, false
	}
	if !e.UserDefined || e.Parent == nil || len(closed) == 0 {
		return false, false
	}
	svc := features.ServiceArgs{Ctx: args.Ctx, Principal: features.ServicePrincipalFor(args.Principal.TenantID, "records")}
	r, _, err := Get(svc, d, e.Parent.Entity, e.Parent.ID)
	return false, err != nil || shut(r, closed)
}

func hasClosed(e records.EntityType) bool {
	return slices.ContainsFunc(e.Fields, func(f records.Field) bool { return f.ID == ClosedField && f.Type == "bool" })
}

func hasVolume(e records.EntityType) bool {
	return slices.ContainsFunc(e.Fields, func(f records.Field) bool { return f.ID == VolumeField && f.Type == "text" })
}

// InVolume tells whether an entity type's records may belong to a Volume.
func InVolume(e records.EntityType) bool { return hasVolume(e) || e.UserDefined && e.Parent != nil }

// shut tells whether a record read whole is closed to AI.
func shut(r Record, closed []string) bool {
	return string(r[ClosedField]) == "true" || slices.Contains(closed, volumeOf(r))
}

func volumeOf(r Record) string {
	var v string
	_ = json.Unmarshal(r[VolumeField], &v)
	return v
}

// OpenToAI is filter kept to the records of an entity type that a model may
// be given: those of no Volume that is closed to AI. ok is false when none
// may.
func OpenToAI(args features.ServiceArgs, d Deps, entity string, filter *Filter) (open *Filter, ok bool) {
	closed := closedFor(args.Principal)
	byField, all := closing(args, d, closed, entity)
	if all {
		return nil, false
	}
	if !byField {
		return filter, true
	}
	var and []Filter
	if filter != nil {
		and = append(and, *filter)
	}
	e, _ := Entity(args, d.Projections, entity)
	if hasVolume(e) {
		for _, id := range closed {
			and = append(and, Filter{Field: VolumeField, Op: "ne", Value: raw(id)})
		}
	}
	if hasClosed(e) {
		and = append(and, Filter{Field: ClosedField, Op: "ne", Value: raw(true)})
	}
	return &Filter{And: and}, true
}

// KeepOpen leaves out the records, and what is expanded from them, that a
// model may not be given.
func KeepOpen(args features.ServiceArgs, d Deps, entity string, rows []Record) []Record {
	closed := closedFor(args.Principal)
	out := make([]Record, 0, len(rows))
	for i, no := range closedRows(args, d, closed, entity, rows) {
		if no {
			continue
		}
		r := rows[i]
		if x := expandedClosed(r, closed); len(x) > 0 {
			open := map[string]json.RawMessage{}
			_ = json.Unmarshal(r[MetaExpanded], &open)
			for _, f := range x {
				delete(open, f)
			}
			kept := Record{}
			for k, v := range r {
				kept[k] = v
			}
			kept[MetaExpanded], _ = json.Marshal(open)
			r = kept
		}
		out = append(out, r)
	}
	return out
}

// NoteRead notes on the run that read them, when a model may be called
// after, that records closed to AI are among rows, so that no model is
// given them. entity is empty when each says its own.
func NoteRead(args features.ServiceArgs, d Deps, entity string, rows []Record) {
	if len(rows) == 0 || dataclass.From(args.Context()) == nil {
		return
	}
	closed := closedFor(args.Principal)
	if slices.Contains(closedRows(args, d, closed, entity, rows), true) ||
		slices.ContainsFunc(rows, func(r Record) bool { return len(expandedClosed(r, closed)) > 0 }) {
		dataclass.Note(args.Context(), dataclass.Closed)
	}
}

// NoteSummed is NoteRead for what was counted or summed over the records
// matching where and filter. A read for a model outside Axiom counted none
// that is closed, so there is nothing to note.
func NoteSummed(args features.ServiceArgs, d Deps, a Aggregation) {
	if dataclass.From(args.Context()) == nil || dataclass.LeavesOut(args.Context()) {
		return
	}
	if anyClosed(args, d, a) {
		dataclass.Note(args.Context(), dataclass.Closed)
	}
}

// anyClosed tells whether any record matching where and filter is closed to
// AI.
func anyClosed(args features.ServiceArgs, d Deps, a Aggregation) bool {
	args = unmarked(args)
	closed := closedFor(args.Principal)
	byField, all := closing(args, d, closed, a.Entity)
	if byField {
		e, _ := Entity(args, d.Projections, a.Entity)
		var or []Filter
		if value, _ := json.Marshal(closed); hasVolume(e) && len(closed) > 0 {
			or = append(or, Filter{Field: VolumeField, Op: "in", Value: value})
		}
		if hasClosed(e) {
			or = append(or, Filter{Field: ClosedField, Op: "eq", Value: raw(true)})
		}
		in := Filter{Or: or}
		if a.Filter != nil {
			in = Filter{And: []Filter{*a.Filter, in}}
		}
		res, err := Find(args, d, Query{Entity: a.Entity, Where: a.Where, Filter: &in, Limit: 1, Fields: []string{MetaID}})
		all = err != nil || len(res.Records) > 0
	}
	return all
}

// noteShown is NoteRead for the answer of one of the records' live queries.
func noteShown(args features.ServiceArgs, d Deps, params json.RawMessage, answer any) {
	var q Aggregation
	_ = json.Unmarshal(params, &q)
	switch a := answer.(type) {
	case Result:
		NoteRead(args, d, q.Entity, a.Records)
	case SearchResult:
		NoteRead(args, d, "", a.Records)
	case Summary:
		NoteSummed(args, d, q)
	case map[string]json.RawMessage:
		rows := make([]Record, 0, len(a))
		for _, v := range a {
			var r Record
			if json.Unmarshal(v, &r) == nil {
				rows = append(rows, r)
			}
		}
		NoteRead(args, d, q.Entity, rows)
	case json.RawMessage:
		var r Record
		if json.Unmarshal(a, &r) == nil && r != nil {
			NoteRead(args, d, q.Entity, []Record{r})
		}
	}
}

// Ref names a record by its entity type and id.
type Ref struct{ Entity, ID string }

// ClosedRefs tells of each record named whether it is closed to AI, as one
// that cannot be read now is; one that does not exist is not.
func ClosedRefs(args features.ServiceArgs, d Deps, refs []Ref) []bool {
	rows := make([]Record, len(refs))
	for i, r := range refs {
		rows[i] = Record{MetaEntity: raw(r.Entity), MetaID: raw(r.ID)}
	}
	return closedRows(args, d, closedFor(args.Principal), "", rows)
}

// closedRows tells of each row whether it is closed to AI. A row read
// without its Volume is looked up.
func closedRows(args features.ServiceArgs, d Deps, closed []string, entity string, rows []Record) []bool {
	args = unmarked(args)
	type how struct{ byField, all bool }
	types := map[string]how{}
	out := make([]bool, len(rows))
	unsaid := map[string][]int{}
	for i, r := range rows {
		e := entity
		if e == "" {
			_ = json.Unmarshal(r[MetaEntity], &e)
		}
		h, seen := types[e]
		if !seen {
			h.byField, h.all = closing(args, d, closed, e)
			types[e] = h
		}
		out[i] = h.all
		if !h.byField {
			continue
		}
		_, said := r[VolumeField]
		if out[i] = shut(r, closed); !out[i] && !said {
			unsaid[e] = append(unsaid[e], i)
		}
	}
	for e, at := range unsaid {
		ids := make([]json.RawMessage, len(at))
		for i, n := range at {
			ids[i] = rows[n][MetaID]
		}
		value, _ := json.Marshal(ids)
		svc := features.ServiceArgs{Ctx: args.Ctx, Principal: features.ServicePrincipalFor(args.Principal.TenantID, "records")}
		res, err := Find(svc, d, Query{Entity: e, Filter: &Filter{Field: MetaID, Op: "in", Value: value}, Limit: len(at)})
		closedIDs := map[string]bool{}
		for _, r := range res.Records {
			closedIDs[string(r[MetaID])] = shut(r, closed)
		}
		for _, n := range at {
			out[n] = err != nil || closedIDs[string(rows[n][MetaID])]
		}
	}
	return out
}

// expandedClosed are the relation fields whose related records are closed
// to AI.
func expandedClosed(r Record, closed []string) []string {
	x, ok := r[MetaExpanded]
	if !ok || !strings.Contains(string(x), `"`+VolumeField+`"`) && !strings.Contains(string(x), `"`+ClosedField+`"`) {
		return nil
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(x, &fields)
	var out []string
	for f, v := range fields {
		var many []Record
		if json.Unmarshal(v, &many) != nil {
			var one Record
			_ = json.Unmarshal(v, &one)
			many = []Record{one}
		}
		if slices.ContainsFunc(many, func(r Record) bool { return shut(r, closed) }) {
			out = append(out, f)
		}
	}
	return out
}
