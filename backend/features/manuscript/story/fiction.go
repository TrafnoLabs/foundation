package story

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"github.com/samber/oops"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// invented are the kinds of writing project that are fiction unless their
// person says otherwise; so is every book and series of the writing app.
var invented = []string{"fiction", "fantasy", "scifi"}

// Teller tells which works of a tenant are fiction (forge 77g-8): Docs'
// writing projects, and the writing app's series and books in them.
func Teller(deps func() Deps) *fiction.Teller {
	return &fiction.Teller{
		PageAt: docs.PageOfPath,
		Works: func(ctx context.Context, tenant uint64) ([]fiction.Work, error) {
			return works(ctx, deps(), tenant)
		},
		Above: func(ctx context.Context, tenant uint64, page string) ([]string, bool) {
			if page == "" {
				return nil, false
			}
			got, err := kept(ctx, deps(), tenant, data.Query{Entity: docs.EntityPage, Filter: oneOf("_id", []string{page}), Fields: []string{"ancestors"}})
			if err != nil || len(got) == 0 {
				return nil, false
			}
			return strs(got[0]["ancestors"]), true
		},
		May: func(ctx context.Context, p features.Principal, works []fiction.Work) []fiction.Work {
			d := deps()
			pages := make([]string, len(works))
			for i, w := range works {
				pages[i] = w.Page
			}
			got, err := kept(ctx, d, p.TenantID, data.Query{Entity: docs.EntityPage, Filter: oneOf("_id", pages), Fields: []string{"volume", "ancestors", "trashedAt"}})
			if err != nil {
				return nil
			}
			may, closed := map[string]bool{}, map[string]bool{}
			for _, page := range got {
				volume := str(page["volume"])
				if _, asked := closed[volume]; !asked {
					closed[volume] = d.Docs.VolumeClosed(p, volume)
				}
				may[str(page["_id"])] = page["trashedAt"] == nil && !closed[volume] && docs.MayPage(ctx, p, volume, page, "read")
			}
			var out []fiction.Work
			for _, w := range works {
				if may[w.Page] {
					out = append(out, w)
				}
			}
			return out
		},
	}
}

// kept are the records a query gives, read as the server; none of a type the
// tenant has not got, such as books where the writing app is not installed.
func kept(ctx context.Context, d Deps, tenant uint64, q data.Query) ([]map[string]any, error) {
	if d.Docs.Records.Projections == nil {
		return nil, nil
	}
	svc := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenant, manuscript.AppID)}
	got, err := find(svc, d.Docs.Records, q)
	if o, ok := oops.AsOops(err); ok && o.Code() == "entity_not_found" {
		return nil, nil
	}
	return got, err
}

func works(ctx context.Context, d Deps, tenant uint64) ([]fiction.Work, error) {
	projects, err := kept(ctx, d, tenant, data.Query{Entity: docs.EntityProject, Fields: []string{"page", "kind", "factual"}})
	if err != nil {
		return nil, err
	}
	project, book := map[string]map[string]any{}, map[string]bool{}
	var pages []string
	for _, p := range projects {
		project[str(p["page"])] = p
		pages = append(pages, str(p["page"]))
	}
	for _, entity := range []string{manuscript.EntitySeries, manuscript.EntityBook} {
		got, err := kept(ctx, d, tenant, data.Query{Entity: entity, Fields: []string{"_id"}})
		if err != nil {
			return nil, err
		}
		for _, id := range ids(got) {
			book[id] = true
			if project[id] == nil {
				pages = append(pages, id)
			}
		}
	}
	if len(pages) == 0 {
		return nil, nil
	}
	got, err := kept(ctx, d, tenant, data.Query{Entity: docs.EntityPage, Filter: oneOf("_id", pages), Fields: []string{"title", "volume", "ancestors"}})
	if err != nil {
		return nil, err
	}
	var out []fiction.Work
	for _, page := range got {
		id := str(page["_id"])
		w := fiction.Work{Page: id, Title: titled(str(page["title"])), Project: id, Fiction: book[id]}
		w.Volume, _ = strconv.ParseUint(str(page["volume"]), 10, 64)
		for _, at := range slices.Backward(append(strs(page["ancestors"]), id)) {
			w.Fiction = w.Fiction || book[at]
			if p := project[at]; p != nil { // the nearest project says
				w.Project = at
				w.Fiction = p["factual"] != true && (w.Fiction || slices.Contains(invented, str(p["kind"])))
				break
			}
		}
		out = append(out, w)
	}
	return out, alone(ctx, d, tenant, out)
}

// alone marks the fiction whose Volume has no page at its top but fiction's.
func alone(ctx context.Context, d Deps, tenant uint64, works []fiction.Work) error {
	at := map[string]int{} // a work by its page
	var volumes []string
	for i, w := range works {
		at[w.Page] = i
		if v := strconv.FormatUint(w.Volume, 10); w.Fiction && !slices.Contains(volumes, v) {
			volumes = append(volumes, v)
		}
	}
	if len(volumes) == 0 {
		return nil
	}
	tops, err := kept(ctx, d, tenant, data.Query{Entity: docs.EntityPage, Fields: []string{"volume"},
		Filter: &data.Filter{And: []data.Filter{*oneOf("volume", volumes), {Field: "parent", Op: "eq", Value: json.RawMessage("null")}, {Field: "trashedAt", Op: "eq", Value: json.RawMessage("null")}}}})
	if err != nil {
		return err
	}
	mixed := map[string]bool{}
	for _, p := range tops {
		i, ok := at[str(p["_id"])]
		mixed[str(p["volume"])] = mixed[str(p["volume"])] || !ok || !works[i].Fiction
	}
	for _, p := range tops {
		if !mixed[str(p["volume"])] {
			works[at[str(p["_id"])]].Alone = true
		}
	}
	return nil
}
