// Package personal is which records are one person's own, and removes them
// when that person's account is removed (forge 88k-9b,
// documentation/MultiTenant.md › Deleting an account). What somebody wrote
// for others stays with the tenant: each shipped entity type that points at
// a person says here whether its records go with them or stay, and a type
// that says neither fails a test.
package personal

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"gorm.io/gorm"
)

// Kind is an entity type (its ID) that points at people. Exactly one of
// Goes, Under and Stays is set.
type Kind struct {
	extensions.Descriptor
	// Goes tells whether a record is the person's own.
	Goes func(r Record) bool
	// Under is a type whose records' going takes this one's with them, and
	// By the field that names the one it is under. A type that also has Goes
	// goes for either reason.
	Under, By string
	// Stays says why its records stay though they name a person.
	Stays string
}

// Kinds are contributed by whatever ships entity types.
var Kinds = extensions.NewPoint[Kind]("records.personal", "Entity types that point at people: whether a record goes when the person deletes their account, or stays and why")

// Record is a record held against one person.
type Record struct {
	ID     string
	Values data.Record
	Person removal.Person
	// Shared tells whether somebody else holds a role on the record; an agent
	// at work on it is not somebody.
	Shared func() bool
}

func (r Record) me() string { return strconv.FormatUint(r.Person.ID, 10) }

// people are the ids in a field, whatever it keeps them as.
func (r Record) people(field string) []string {
	raw := r.Values[field]
	if records.IsNull(raw) {
		return nil
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		list = []json.RawMessage{raw}
	}
	var out []string
	for _, v := range list {
		if s := strings.Trim(string(v), `"`); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Is tells whether a field names the person.
func (r Record) Is(field string) bool { return slices.Contains(r.people(field), r.me()) }

// Others tells whether a field names somebody else.
func (r Record) Others(field string) bool {
	return slices.ContainsFunc(r.people(field), func(id string) bool { return id != r.me() })
}

// True tells whether a field is yes.
func (r Record) True(field string) bool { return string(r.Values[field]) == "true" }

// Text is a field's text.
func (r Record) Text(field string) (s string) {
	_ = json.Unmarshal(r.Values[field], &s)
	return s
}

// Of goes with the person a field names.
func Of(field string) func(Record) bool { return func(r Record) bool { return r.Is(field) } }

// Alone goes with the person a field names, unless one of the other fields
// names somebody else.
func Alone(field string, others ...string) func(Record) bool {
	return func(r Record) bool { return r.Is(field) && !slices.ContainsFunc(others, r.Others) }
}

// Deps are what removing records needs.
type Deps struct {
	Data func() data.Deps
	// Grants is the application database.
	Grants func() *gorm.DB
	// Files are the files records hold.
	Files func() Files
}

// Files removes files.
type Files interface {
	Delete(ctx context.Context, tenant uint64, id string) error
}

// filesOf are the files a record holds, wherever in its values: a file
// belongs to the one record it was put in.
func filesOf(r data.Record) (out []string) {
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				walk(x)
			}
		case map[string]any:
			id, _ := v["id"].(string)
			_, name := v["name"].(string)
			if _, size := v["size"].(float64); id != "" && name && size {
				out = append(out, id)
				return
			}
			for _, x := range v {
				walk(x)
			}
		}
	}
	for field, raw := range r {
		var v any
		if !strings.HasPrefix(field, "_") && json.Unmarshal(raw, &v) == nil {
			walk(v)
		}
	}
	return out
}

// ContributePart contributes the records to what is removed of a person.
func ContributePart(reg *extensions.Registry, deps Deps) {
	e := &eraser{reg: reg, deps: deps}
	removal.People.Register(reg, removal.PersonPart{
		Descriptor: extensions.Descriptor{ID: "records", Order: 200, Source: "records"}, Title: "Their own records",
		Remove: e.remove, Left: e.left,
	})
}

type eraser struct {
	reg  *extensions.Registry
	deps Deps
}

// found are the ids of a tenant's records that go, by type, in the order the
// types are to be deleted: what is under another first, so that one stopped
// midway is found again.
type found struct {
	order []string
	ids   map[string][]string
	files []string
}

func (e *eraser) find(ctx context.Context, d data.Deps, p removal.Person, tenant uint64) (found, error) {
	f := found{ids: map[string][]string{}}
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
	shared := func(entity, id string) bool {
		var n int64
		on := authz.RecordResource(records.Resource(args.Principal, entity), id)
		err := e.deps.Grants().WithContext(ctx).Model(&authz.RoleGrant{}).
			Where("resource = ? AND user_id NOT IN ?", on, []uint64{0, p.ID}).Count(&n).Error
		return err != nil || n > 0
	}
	kinds := Kinds.All(e.reg)
	todo := []Kind{}
	for _, k := range kinds {
		if k.Stays == "" {
			todo = append(todo, k)
		}
	}
	done := map[string]bool{}
	for len(todo) > 0 {
		var later []Kind
		for _, k := range todo {
			if k.Under != "" && !done[k.Under] {
				later = append(later, k)
				continue
			}
			done[k.ID] = true
			if k.Goes == nil && len(f.ids[k.Under]) == 0 {
				continue
			}
			if _, problems := data.Entity(args, d.Projections, k.ID); problems != nil {
				continue // the tenant never had the app
			}
			parents := map[string]bool{}
			for _, id := range f.ids[k.Under] {
				parents[id] = true
			}
			err := data.EveryRecord(ctx, d, tenant, k.ID, func(id string, values data.Record) error {
				r := Record{ID: id, Values: values, Person: p, Shared: func() bool { return shared(k.ID, id) }}
				if k.Under != "" && parents[r.Text(k.By)] || k.Goes != nil && k.Goes(r) {
					f.ids[k.ID] = append(f.ids[k.ID], id)
					f.files = append(f.files, filesOf(values)...)
				}
				return nil
			})
			if err != nil {
				return f, err
			}
			if len(f.ids[k.ID]) > 0 {
				f.order = append([]string{k.ID}, f.order...)
			}
		}
		if len(later) == len(todo) {
			return f, fmt.Errorf("the entity types under others go round in a circle: %s", later[0].ID)
		}
		todo = later
	}
	return f, nil
}

func (e *eraser) remove(ctx context.Context, p removal.Person) error {
	d := e.deps.Data()
	for _, tenant := range p.Tenants {
		f, err := e.find(ctx, d, p, tenant)
		if err != nil {
			return err
		}
		// First, while the records still say which they are
		for _, id := range f.files {
			if files := e.deps.Files(); files != nil {
				if err := files.Delete(ctx, tenant, id); err != nil {
					return err
				}
			}
		}
		for _, entity := range f.order {
			if err := data.Forget(ctx, d, tenant, entity, f.ids[entity]); err != nil {
				return err
			}
			if err := e.unshare(ctx, tenant, entity, f.ids[entity]); err != nil {
				return err
			}
		}
	}
	return nil
}

// unshare takes back the roles held on records that are gone, and those of
// an agent that was one of them.
func (e *eraser) unshare(ctx context.Context, tenant uint64, entity string, ids []string) error {
	p := features.ServicePrincipal(tenant)
	gone := int64(0)
	for _, id := range ids {
		q := e.deps.Grants().WithContext(ctx).Where("resource = ?", authz.RecordResource(records.Resource(p, entity), id))
		if agent, err := strconv.ParseUint(id, 10, 64); err == nil && agent != 0 {
			q = q.Or("agent_id = ? AND user_id = 0", agent)
		}
		res := q.Delete(&authz.RoleGrant{})
		if res.Error != nil {
			return res.Error
		}
		gone += res.RowsAffected
	}
	if gone > 0 {
		identity.Changed()
	}
	return nil
}

func (e *eraser) left(ctx context.Context, p removal.Person) (left []string, err error) {
	d := e.deps.Data()
	for _, tenant := range p.Tenants {
		f, err := e.find(ctx, d, p, tenant)
		if err != nil {
			return left, err
		}
		left = append(left, f.order...)
	}
	return left, nil
}
