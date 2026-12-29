// Package badges is the live query nexus.badges (forge 68j-2): the badges a
// Nexus space shows (its own and its community's) and who holds them, for
// whoever reads the space, guests included. Badges carry no access; the
// query only draws them. Holders are read as the tenant's Nexus service,
// since a guest reads no holder records of their own.
package badges

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/nexus/spaceaccess"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Every is how often the query looks again.
var Every = 5 * time.Second

// MaxHolders bounds the holdings one answer reads.
const MaxHolders = 5000

// Badge is one badge a space shows.
type Badge struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Icon  string `json:"icon,omitempty"`
	Color string `json:"color"`
	// Scope is space or community
	Scope   string `json:"scope"`
	Holders int    `json:"holders"`
}

// Shown is nexus.badges' value.
type Shown struct {
	Space     string  `json:"space"`
	Community string  `json:"community,omitempty"`
	Badges    []Badge `json:"badges"`
	// Holders maps a user id to the ids of the badges they hold here, in
	// the order of Badges
	Holders map[string][]string `json:"holders"`
	// Manage tells whether the caller may make, give and take badges here
	Manage  bool   `json:"manage,omitempty"`
	Refused string `json:"refused,omitempty"`
}

// Contribute registers nexus.badges, and who may do what in a space
// (spaceaccess, forge 68x-1), which every host of the Nexus app needs.
func Contribute(reg *extensions.Registry, deps func() data.Deps) {
	spaceaccess.Contribute(reg, deps)
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "nexus.badges", Source: "nexus"}, Title: "A space's badges",
		Description: "The badges a Nexus space shows (forge 68j-2), its own and its community's, with who holds them, for whoever reads the space, guests included, given the space or one of its channels: {space, community, badges: [{id, name, icon, color, scope, holders}], holders: {<user id>: [badge ids]}, manage, refused}. manage tells whether the caller may make, give and take them (a tenant administrator, the space's owner or moderators). Badges carry no access; draw them beside names with people.name's badges.",
		Params:      json.RawMessage(`{"type":"object","properties":{"space":{"type":"string","description":"The space's id"},"channel":{"type":"string","description":"A channel's id, in place of space: its space's badges"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"space":"1797000000000000001"}`)},
		Guests:      true,
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Space, Channel string }
			_ = json.Unmarshal(f.Params(), &p)
			read := func(ctx context.Context) any {
				space := p.Space
				if space == "" && p.Channel != "" {
					space = SpaceOf(ctx, deps(), f.Args().Principal, p.Channel)
					if space == "" {
						return Shown{Badges: []Badge{}, Holders: map[string][]string{}}
					}
				}
				return Read(ctx, deps(), f.Args().Principal, space)
			}
			last := read(f.Context())
			f.Snapshot(last, live.Position{})
			tick := time.NewTicker(Every)
			defer tick.Stop()
			for {
				select {
				case <-f.Context().Done():
					return nil
				case <-tick.C:
					if v := read(f.Context()); !reflect.DeepEqual(v, last) {
						last = v
						raw, _ := json.Marshal(v)
						f.Change(live.Delta{Op: "replace", Value: raw}, live.Position{})
					}
				}
			}
		},
	})
}

// SpaceOf is the space of a channel p reads, empty for none.
func SpaceOf(ctx context.Context, d data.Deps, p features.Principal, channel string) string {
	if !live.ValidToken(channel) || d.Bus == nil {
		return ""
	}
	c, _, err := data.Get(features.ServiceArgs{Ctx: ctx, Principal: p}, d, "nexusChannel", channel)
	if err != nil || c == nil {
		return ""
	}
	return str(c["space"])
}

func str(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return ""
}

// Read answers nexus.badges for p.
func Read(ctx context.Context, d data.Deps, p features.Principal, space string) Shown {
	out := Shown{Space: space, Badges: []Badge{}, Holders: map[string][]string{}}
	if !live.ValidToken(space) || d.Bus == nil {
		out.Refused = "there is no such space"
		return out
	}
	sp, _, err := data.Get(features.ServiceArgs{Ctx: ctx, Principal: p}, d, "nexusSpace", space)
	if err != nil || sp == nil {
		out.Refused = "there is no such space, or you may not read it"
		return out
	}
	out.Community = str(sp["community"])
	out.Manage = manages(ctx, p, space)
	svc := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(p.TenantID, "nexus")}
	find := func(field, value string) []data.Record {
		v, _ := json.Marshal(value)
		res, err := data.Find(svc, d, data.Query{Entity: "nexusBadge", Where: map[string]json.RawMessage{field: v}, Limit: 200})
		if err != nil {
			return nil
		}
		return res.Records
	}
	recs := find("space", space)
	if out.Community != "" {
		recs = append(recs, find("community", out.Community)...)
	}
	ids := []string{}
	index := map[string]int{}
	for _, r := range recs {
		b := Badge{ID: str(r["_id"]), Name: str(r["name"]), Icon: str(r["icon"]), Color: str(r["color"]), Scope: "space"}
		if str(r["community"]) != "" {
			b.Scope = "community"
		}
		if b.Color == "" {
			b.Color = "primary"
		}
		index[b.ID] = len(out.Badges)
		out.Badges = append(out.Badges, b)
		ids = append(ids, b.ID)
	}
	if len(ids) == 0 {
		return out
	}
	value, _ := json.Marshal(ids)
	res, err := data.Find(svc, d, data.Query{Entity: "nexusBadgeHolder", Filter: &data.Filter{Field: "badge", Op: "in", Value: value}, Limit: MaxHolders})
	if err != nil {
		return out
	}
	for _, h := range res.Records {
		b, u := str(h["badge"]), str(h["user"])
		i, ok := index[b]
		if !ok || u == "" {
			continue
		}
		out.Badges[i].Holders++
		out.Holders[u] = append(out.Holders[u], b)
	}
	for u, held := range out.Holders {
		sort.Slice(held, func(a, b int) bool { return index[held[a]] < index[held[b]] })
		out.Holders[u] = held
	}
	return out
}

// manages tells whether p may make, give and take the space's badges: a
// tenant administrator (not a guest), or someone its space lets.
func manages(ctx context.Context, p features.Principal, space string) bool {
	if p.Kind != features.PrincipalUser || p.UserID == 0 {
		return false
	}
	if !p.Guest && (authz.IsOwner(ctx, p) || authz.HoldsRole(ctx, p, "5") || authz.HoldsRole(ctx, p, "6")) {
		return true
	}
	return authz.May(ctx, p, "space.manageBadges", space)
}
