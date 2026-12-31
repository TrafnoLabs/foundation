package data

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/samber/oops"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// Among is the values an in condition takes from other records, read as the
// query's principal: the contacts of a group are the crmContact records
// whose _id is in {entity: crmGroupMember, field: contact, filter: {field:
// group, value: g1}}. A query that has one is answered again when what it
// reads changes (forge 099-126).
type Among struct {
	Entity string  `json:"entity"`           // the entity type read
	Field  string  `json:"field,omitempty"`  // whose values they are; _id when left out
	Filter *Filter `json:"filter,omitempty"` // the records read; every one when left out
	// Saved is a record whose own where and filter fields (json) narrow the
	// records read too, such as a saved view, as they are now. With Field it
	// is the record that field of it names: the view a group follows.
	Saved *AmongRecord `json:"saved,omitempty"`
	// About is what the condition is about, such as the group: when it is
	// gone, or its reader may not read it, the query finds nothing and says
	// so (Plan.Problem). Without it nobody would be in it, and not in it
	// would be everybody. The same goes for Saved.
	About *AmongRecord `json:"about,omitempty"`
}

// AmongRecord names a record.
type AmongRecord struct {
	Entity string `json:"entity"`
	ID     string `json:"id"`
	Field  string `json:"field,omitempty"` // for Saved: a relation of it, to the record meant
}

// follow is the record a relation field of r names.
func (a AmongRecord) follow(args features.ServiceArgs, d Deps, r Record) (AmongRecord, error) {
	missing := log.Code("filter_record_missing").Errorf("a condition follows a %s of %s that is not there", a.Field, a.Entity)
	e, problems := Entity(args, d.Projections, a.Entity)
	if problems != nil {
		return AmongRecord{}, log.Code("entity_not_found").Errorf("%s", problems[0].Message)
	}
	f, err := fieldOf(e, a.Field)
	if err != nil {
		return AmongRecord{}, err
	}
	var id string
	if f.Relation == nil || json.Unmarshal(r[a.Field], &id) != nil || id == "" {
		return AmongRecord{}, missing
	}
	return AmongRecord{Entity: f.Relation.Entity, ID: id}, nil
}

// maxAmong is how deep one condition's records may name others: a saved
// view that names a group that follows a saved view. It ends a circle.
const maxAmong = 4

type amongDepth struct{}

// unanswerable are the codes of a condition that cannot be answered as
// things are now: what it is about is gone, or conditions name each other.
var unanswerable = []string{"filter_record_missing", "filter_circle"}

// matchesNothing is the filter of a query that cannot be answered now.
var matchesNothing = Filter{Field: MetaID, Op: "in", Value: json.RawMessage(`[]`)}

// isRemoved tells that a filter names a field people added, or a choice of
// one, that was removed since. It may be put back.
func isRemoved(err error) bool {
	o, ok := oops.AsOops(err)
	return ok && fmt.Sprint(o.Code()) == "filter_field_removed"
}

// answerable is the filter with the values of its among conditions in
// place, or, while one cannot be answered, one that nothing matches, with
// why. A live query goes on, and answers again once it can.
func (f Filter) answerable(args features.ServiceArgs, d Deps) (Filter, string, error) {
	out, err := f.resolve(args, d)
	if o, ok := oops.AsOops(err); ok && slices.Contains(unanswerable, fmt.Sprint(o.Code())) {
		return matchesNothing, err.Error(), nil
	}
	return out, "", err
}

// resolve is the filter with the values of its among conditions in place.
func (f Filter) resolve(args features.ServiceArgs, d Deps) (Filter, error) {
	var err error
	each := func(list []Filter) []Filter {
		out := make([]Filter, 0, len(list))
		for _, g := range list {
			if err == nil {
				g, err = g.resolve(args, d)
			}
			out = append(out, g)
		}
		return out
	}
	if len(f.And) > 0 {
		f.And = each(f.And)
	}
	if len(f.Or) > 0 {
		f.Or = each(f.Or)
	}
	if f.Not != nil {
		not := each([]Filter{*f.Not})
		f.Not = &not[0]
	}
	if f.Among == nil || err != nil {
		return f, err
	}
	if f.Op != "in" || len(f.Value) > 0 {
		return f, log.Code("bad_filter").Errorf("%s %s: among gives the values of an in condition, in place of value", f.Field, cmp.Or(f.Op, "eq"))
	}
	f.Value, err = f.Among.values(args, d)
	f.Among = nil
	return f, err
}

// values reads the values, each once, in order.
func (a Among) values(args features.ServiceArgs, d Deps) (json.RawMessage, error) {
	depth, _ := args.Context().Value(amongDepth{}).(int)
	if depth >= maxAmong {
		return nil, log.Code("filter_circle").Errorf("the conditions name each other in a circle, or more than %d deep", maxAmong)
	}
	args.Ctx = context.WithValue(args.Context(), amongDepth{}, depth+1)
	may := func(entity string) error {
		if !live.ValidToken(entity) {
			return log.Code("bad_filter").Errorf("%q is not an entity type id", entity)
		}
		resource := records.Resource(args.Principal, entity)
		return authz.Check(args.Context(), args.Principal, "record.read", resource).Err("record.read", resource)
	}
	one := func(r *AmongRecord) (Record, error) {
		if err := may(r.Entity); err != nil {
			return nil, err
		}
		id := raw(r.ID)
		res, err := Find(args, d, Query{Entity: r.Entity, Filter: &Filter{Field: MetaID, Op: "eq", Value: id}, Limit: 1})
		if err != nil {
			return nil, err
		}
		if len(res.Records) == 0 {
			return nil, log.Code("filter_record_missing").With("entity", r.Entity, "id", r.ID).Errorf("a condition names something that is gone or that you may not read")
		}
		return res.Records[0], nil
	}
	if a.About != nil {
		if _, err := one(a.About); err != nil {
			return nil, err
		}
	}
	q := Query{Entity: a.Entity, Filter: a.Filter}
	if a.Saved != nil {
		r, err := one(a.Saved)
		if err == nil && a.Saved.Field != "" {
			var next AmongRecord
			if next, err = a.Saved.follow(args, d, r); err == nil {
				r, err = one(&next)
			}
		}
		if err != nil {
			return nil, err
		}
		if v := r["where"]; !records.IsNull(v) && json.Unmarshal(v, &q.Where) != nil {
			return nil, log.Code("bad_filter").Errorf("the saved where is not one")
		}
		if v := r["filter"]; !records.IsNull(v) {
			var saved Filter
			if json.Unmarshal(v, &saved) != nil {
				return nil, log.Code("bad_filter").Errorf("the saved filter is not one")
			}
			if !saved.empty() {
				q.Filter = &saved
				if a.Filter != nil {
					q.Filter = &Filter{And: []Filter{*a.Filter, saved}}
				}
			}
		}
	}
	if err := may(a.Entity); err != nil {
		return nil, err
	}
	field := cmp.Or(a.Field, MetaID)
	q.Fields = []string{field}
	e, problems := Entity(args, d.Projections, a.Entity)
	if problems != nil {
		return nil, log.Code("entity_not_found").Errorf("%s", problems[0].Message)
	}
	of, err := fieldOf(e, field)
	if err != nil {
		return nil, err
	}
	res, err := Find(args, d, q)
	if err != nil {
		return nil, err
	}
	if res.Plan.Problem != "" { // nothing was looked for, which is not that there is nothing
		return nil, log.Code("filter_record_missing").Errorf("%s", res.Plan.Problem)
	}
	if !res.Plan.Complete {
		return nil, log.Code("scan_limit").With("entity", a.Entity).Errorf("a condition reads more than %d records of %s", d.settings(args).ScanLimit, e.Name)
	}
	_, many := records.ItemOf(of)
	seen := map[string]bool{}
	out := []json.RawMessage{}
	for _, r := range res.Records {
		items := []json.RawMessage{r[field]}
		if many {
			items = nil
			_ = json.Unmarshal(r[field], &items)
		}
		for _, v := range items {
			if !records.IsNull(v) && !seen[string(v)] {
				seen[string(v)] = true
				out = append(out, v)
			}
		}
	}
	slices.SortFunc(out, func(a, b json.RawMessage) int { return strings.Compare(string(a), string(b)) })
	return raw(out), nil
}

func (f Filter) empty() bool {
	return f.Field == "" && len(f.And) == 0 && len(f.Or) == 0 && f.Not == nil
}

// amongs are the filter's among conditions.
func (f *Filter) amongs() []*Among {
	if f == nil {
		return nil
	}
	var out []*Among
	for i := range f.And {
		out = append(out, f.And[i].amongs()...)
	}
	for i := range f.Or {
		out = append(out, f.Or[i].amongs()...)
	}
	out = append(out, f.Not.amongs()...)
	if f.Among != nil {
		out = append(out, f.Among)
		out = append(out, f.Among.Filter.amongs()...)
	}
	return out
}

// FilterReads is the entity types a filter's among conditions read, beside
// the query's own, for what must be read again when they change. The
// conditions of a saved filter are followed as they are now.
func FilterReads(args features.ServiceArgs, d Deps, f *Filter) []string {
	var out []string
	add := func(id string) {
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	var follow func(f *Filter, depth int)
	follow = func(f *Filter, depth int) {
		for _, a := range f.amongs() {
			add(a.Entity)
			if a.About != nil {
				add(a.About.Entity)
			}
			if a.Saved == nil {
				continue
			}
			add(a.Saved.Entity)
			if depth >= maxAmong || !live.ValidToken(a.Saved.Entity) || !live.ValidToken(a.Saved.ID) {
				continue
			}
			r, _, err := Get(args, d, a.Saved.Entity, a.Saved.ID)
			if err == nil && r != nil && a.Saved.Field != "" {
				var next AmongRecord
				if next, err = a.Saved.follow(args, d, r); err == nil && live.ValidToken(next.ID) {
					add(next.Entity)
					r, _, err = Get(args, d, next.Entity, next.ID)
				}
			}
			var saved Filter
			if err == nil && r != nil && json.Unmarshal(r["filter"], &saved) == nil {
				follow(&saved, depth+1)
			}
		}
	}
	follow(f, 0)
	return out
}

// amongChanged tells, once, when the values a filter's among conditions
// take are no longer those they were, looking again a moment after changes
// to what they read. reads is FilterReads of the filter.
func amongChanged(args features.ServiceArgs, d Deps, f Filter, reads []string) (<-chan struct{}, error) {
	ctx := args.Context()
	touched := make(chan struct{}, 1)
	for _, id := range reads {
		ch, err := d.Projections.Updates(ctx, args.Principal.TenantID, Projector, id+".*")
		if err != nil {
			return nil, err
		}
		go func() {
			for range ch {
				select {
				case touched <- struct{}{}:
				default: // one is waiting already
				}
			}
		}()
	}
	now := func() string {
		r, err := f.resolve(args, d)
		if err != nil {
			return "error: " + err.Error()
		}
		return string(raw(r))
	}
	was := now()
	out := make(chan struct{})
	go func() {
		wait := time.Duration(d.settings(args).DebounceMs) * time.Millisecond
		if wait <= 0 {
			wait = 100 * time.Millisecond
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-touched:
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			select { // what came meanwhile is seen by this look
			case <-touched:
			default:
			}
			if now() != was && ctx.Err() == nil {
				close(out)
				return
			}
		}
	}()
	return out, nil
}
