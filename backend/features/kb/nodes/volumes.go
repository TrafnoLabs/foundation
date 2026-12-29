package kbnodes

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	kblive "github.com/SgtFlame/foundation/backend/features/kb/live"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// ReadableID is Readable Volumes' node type id (forge 68s-2).
const ReadableID = "kb.readableVolumes"

// ContributeVolumes registers Readable Volumes over the knowledge base at
// root(), each tenant's own root under it (forge 68s-1).
func ContributeVolumes(reg *extensions.Registry, root func() string) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ReadableID, Source: source, Order: 476}, Title: "Readable Libraries", Category: "Files and Notes",
		Description: "The Libraries of the run's tenant that its principal may read by their own grants, never by what a space vouches for: for a command to let a person attach only Libraries they read themselves. Given Ids, only those, with the ids that are not such a Library in Missing; without, every one.",
		Example:     "Readable Libraries with the Libraries a space's owner asks to attach, refusing the command when Missing is not empty",
		Tags:        []string{"knowledge", "volume", "access", "kb"},
		Kinds:       []string{livenodes.KindCommand, livenodes.KindAction, livenodes.KindTrigger, livenodes.KindQuery, uinodes.KindHandler, cognition.KindFunction, cognition.KindAgent, cognition.KindMode},
		Pins: cognition.Pins{
			In: []cognition.Pin{{ID: "ids", Name: "Ids", Type: "json", Optional: true, Description: "Library ids (text) to look for; every readable Library when empty"}},
			Out: []cognition.Pin{
				cognition.DataPin("volumes", "Libraries", "json", "[{id, name, path}] of the Libraries found, by name"),
				cognition.DataPin("missing", "Missing", "json", "The ids asked for that are no Library the principal reads"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var ids []string
			if raw, ok := in["ids"]; ok && raw != nil {
				b, _ := json.Marshal(raw)
				var list []any
				_ = json.Unmarshal(b, &list)
				for _, v := range list {
					if s := strings.TrimSpace(fmt.Sprint(v)); s != "" && v != nil {
						ids = append(ids, s)
					}
				}
			}
			base := root()
			all := []kblive.Volume{}
			if base != "" {
				all = kblive.Readable(authz.WithoutVouchers(x.Context()), x.Principal, kbservice.RootFor(base, x.Principal))
			}
			if len(ids) == 0 {
				return cognition.Values{"volumes": plainList(all), "missing": []any{}}, "", nil
			}
			byID := map[string]kblive.Volume{}
			for _, v := range all {
				byID[v.ID] = v
			}
			found, missing := []kblive.Volume{}, []string{}
			seen := map[string]bool{}
			for _, id := range ids {
				if seen[id] {
					continue
				}
				seen[id] = true
				if v, ok := byID[id]; ok {
					found = append(found, v)
				} else {
					missing = append(missing, id)
				}
			}
			return cognition.Values{"volumes": plainList(found), "missing": plainList(missing)}, "", nil
		},
	})
}

// plainList is v as JSON values, so expressions read its fields by their
// JSON names.
func plainList(v any) []any {
	b, _ := json.Marshal(v)
	out := []any{}
	_ = json.Unmarshal(b, &out)
	return out
}
