// Package groupspaces is the live query nexus.groupSpaces (forge 88e): the
// Nexus spaces whose audiences name one of a tenant's groups, for whoever
// manages the tenant's groups, who need not be in the spaces. The spaces
// are changed on their own Access pages.
package groupspaces

import (
	"cmp"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Every is how often the query looks again.
var Every = 5 * time.Second

// MaxSpaces bounds the spaces one answer reads.
const MaxSpaces = 2000

// Space is a space that names one of the ids asked for.
type Space struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Who  string `json:"who"`  // the group's or group role's id
	Role string `json:"role"` // viewer, writer or moderator
}

type params struct {
	Tenant string   `json:"tenant"`
	Who    []string `json:"who"`
}

func paramsOf(p features.Principal, raw json.RawMessage) (uint64, []string) {
	var in params
	_ = json.Unmarshal(raw, &in)
	tenant, _ := strconv.ParseUint(in.Tenant, 10, 64)
	if tenant == 0 {
		tenant = p.TenantID
	}
	return tenant, in.Who
}

// Contribute registers nexus.groupSpaces.
func Contribute(reg *extensions.Registry, deps func() data.Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "nexus.groupSpaces", Source: "nexus"}, Title: "Spaces that name a group",
		Description: "The Nexus spaces of a tenant whose audiences name one of some groups or group roles, by name: {spaces: [{id, name, who (the group's or group role's id), role (viewer, writer or moderator)}]}. Empty where the Nexus app is not installed.",
		Params:      json.RawMessage(`{"type":"object","properties":{"tenant":{"type":"string","description":"The tenant's id; your own when left out"},"who":{"type":"array","items":{"type":"string"},"description":"The ids of groups and group roles"}},"required":["who"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"tenant":"1","who":["1797000000000000001"]}`)}, Action: "tenant.manageGroups",
		Resource: func(p features.Principal, raw json.RawMessage) string {
			tenant, _ := paramsOf(p, raw)
			return authz.Resource("tenant", tenant)
		},
		Model: live.ModelMay,
		Run: func(f live.Feed) error {
			tenant, who := paramsOf(f.Args().Principal, f.Params())
			last := Read(f.Context(), deps(), tenant, who)
			f.Snapshot(map[string]any{"spaces": last}, live.Position{})
			tick := time.NewTicker(Every)
			defer tick.Stop()
			for {
				select {
				case <-f.Context().Done():
					return nil
				case <-tick.C:
					if v := Read(f.Context(), deps(), tenant, who); !reflect.DeepEqual(v, last) {
						last = v
						raw, _ := json.Marshal(map[string]any{"spaces": v})
						f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
					}
				}
			}
		},
	})
}

// Read answers nexus.groupSpaces, as the tenant's Nexus service.
func Read(ctx context.Context, d data.Deps, tenant uint64, who []string) []Space {
	out := []Space{}
	if d.Bus == nil || len(who) == 0 {
		return out
	}
	res, err := data.Find(features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenant, "nexus")}, d, data.Query{Entity: "nexusSpace", Limit: MaxSpaces})
	if err != nil {
		return out // the app is not installed
	}
	for _, r := range res.Records {
		var space struct {
			ID        string `json:"_id"`
			Name      string `json:"name"`
			Archived  bool   `json:"archived"`
			Audiences []struct{ Who, Role string }
		}
		raw, _ := json.Marshal(r)
		if json.Unmarshal(raw, &space) != nil || space.Archived {
			continue
		}
		for _, a := range space.Audiences {
			if id, ok := strings.CutPrefix(a.Who, "role:"); ok && slices.Contains(who, id) {
				out = append(out, Space{ID: space.ID, Name: space.Name, Who: id, Role: a.Role})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Space) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out
}
