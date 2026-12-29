package wiring

import (
	"encoding/json"
	"slices"
	"strconv"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/knowledge"
	recordsdata "github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/workspace"
)

// person is who asks: their name, their zone in the tenant's People app,
// the tenant's applications with a page of their own, and the Chronicles
// ticked in their Default workspace.
func (e *Env) person(args foundation.ServiceArgs) knowledge.Person {
	ctx, store := args.Context(), e.RecordDeps().Projections
	out := knowledge.Person{Name: e.nameOf(ctx, args.Principal.UserID)}
	id, _ := json.Marshal(strconv.FormatUint(args.Principal.UserID, 10))
	if r, err := recordsdata.Find(args, e.RecordDeps(), recordsdata.Query{Entity: "peopleProfile", Fields: []string{"zone"}, Limit: 1, Filter: &recordsdata.Filter{Field: "_id", Op: "eq", Value: id}}); err == nil {
		for _, raw := range r.Records {
			var p struct {
				Zone string `json:"zone"`
			}
			if into(raw, &p) {
				out.Zone = p.Zone
			}
		}
	}
	if all, err := installs.All(ctx, store, args.Principal.TenantID); err == nil {
		for _, in := range all {
			if in.Installed() && in.Version.Manifest.HomeRoute() != "" {
				out.Apps = append(out.Apps, in.Version.Manifest.Name)
			}
		}
		slices.Sort(out.Apps)
	}
	if w, ok := workspace.Get(args, store, workspace.DefaultID); ok {
		out.Checked = workspace.ParseContext(w.Context).IDs(workspace.KindChronicle)
	}
	return out
}

// What a person knows, searched and read for a program they connected
// (forge 77g-3).
func init() {
	Register(Feature{
		Name: "knowledge",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			knowledge.Contribute(reg, func() knowledge.Deps {
				if env == nil {
					return knowledge.Deps{}
				}
				kb := env.Knowledge()
				return knowledge.Deps{Root: kb.Root, Retrieval: kb.Retrieval, Config: env.Config, Entries: env.Chronicle, Person: env.person, Unchecked: func(args foundation.ServiceArgs) []uint64 {
					w, ok := workspace.Get(args, env.RecordDeps().Projections, workspace.DefaultID)
					if !ok {
						return nil
					}
					return workspace.ParseContext(w.Context).IDs(workspace.KindVolume)
				}}
			})
			return nil
		},
	})
}
