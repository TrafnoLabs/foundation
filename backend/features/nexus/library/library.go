// Package library is the Volumes a Nexus space attaches, read only (forge
// 68s-2). A space's owner or a tenant administrator attaches Volumes of the
// space's tenant they read themselves (nexus.space.setVolumes); whoever
// reads the space then reads those Volumes' saved files, guests included:
// the space vouches volume.read on them (authz.Vouch), and the live queries
// nexus.space.library and nexus.space.file list and show them. Detaching a
// Volume, or leaving the space, ends it at the next request.
package library

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/nexus/spaceaccess"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
)

var log = logging.In("nexus").Tags("library")

const (
	entitySpace = "nexusSpace"
	// MaxVolumes bounds what one space attaches
	MaxVolumes = 20
)

// Deps are what the library reads through: the records, and the knowledge
// base's configured root (each tenant's under it, forge 68s-1).
type Deps struct {
	Records data.Deps
	Root    string
	// Retrieval searches the attached Volumes (nexus.space.search); nil
	// where there is none
	Retrieval retrievalservice.Service
	// Guides says which guides of the documentation a reader is shown
	// (forge 170j-12); nil shows every one
	Guides *volumeservice.Guides
}

// Vouch is the volume.read voucher: p reads a Volume of its own tenant
// when it reads a space that attaches it. It reads the spaces as the
// service, and each candidate space as p, so the space's read rule (its
// roles and audiences) decides.
func Vouch(deps func() Deps) authz.Voucher {
	return func(ctx context.Context, p features.Principal, resource string) (string, bool) {
		tenant, volume, ok := parseVolume(resource)
		if !ok || tenant != p.TenantID || p.TenantID == 0 {
			return "", false
		}
		d := deps()
		if d.Records.Bus == nil {
			return "", false
		}
		for _, space := range SpacesWith(ctx, d, tenant, volume) {
			if mayRead(ctx, d, p, space) {
				return "attached to the space " + space, true
			}
		}
		return "", false
	}
}

// parseVolume reads tenant:<t>/volume:<id>.
func parseVolume(resource string) (uint64, string, bool) {
	parts := strings.Split(resource, "/")
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "tenant:") || !strings.HasPrefix(parts[1], "volume:") {
		return 0, "", false
	}
	t, err := strconv.ParseUint(strings.TrimPrefix(parts[0], "tenant:"), 10, 64)
	id := strings.TrimPrefix(parts[1], "volume:")
	if err != nil || id == "" {
		return 0, "", false
	}
	return t, id, true
}

// SpacesWith are the ids of the tenant's spaces attaching the Volume.
func SpacesWith(ctx context.Context, d Deps, tenant uint64, volume string) []string {
	value, _ := json.Marshal(volume)
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenant, "nexus")}
	res, err := data.Find(args, d.Records, data.Query{Entity: entitySpace, Filter: &data.Filter{Field: "volumes", Op: "contains", Value: value}, Fields: []string{"volumes", "archived"}, Limit: 200})
	if err != nil {
		return nil
	}
	out := []string{}
	for _, r := range res.Records {
		if archived(r) {
			continue
		}
		var id string
		_ = json.Unmarshal(r["_id"], &id)
		if id != "" {
			out = append(out, id)
		}
	}
	return out
}

// mayRead tells whether p holds a role in the space (forge 68s-2: the space
// role decides, viewer and up): a person as one of its owners, by a space role
// granted to them, or through one of its audiences; an agent when it reads
// the space by its own grants (a channel agent of one of its channels).
// Reading a public space does not count: a tenant member who is in no
// role there reads none of its Volumes.
func mayRead(ctx context.Context, d Deps, p features.Principal, space string) bool {
	if p.Kind == features.PrincipalAgent {
		return agentIn(ctx, d, p, space)
	}
	if p.Kind != features.PrincipalUser {
		return false
	}
	r, _, err := data.Get(features.ServiceArgs{Ctx: ctx, Principal: p}, d.Records, entitySpace, space)
	if err != nil || r == nil || archived(r) {
		return false
	}
	if spaceaccess.Read(ctx, d.Records, p, space).Name == spaceaccess.Owner { // before the app's grants reach them
		return true
	}
	for _, role := range []string{"spaceMember", "spaceModerator"} {
		if authz.HasRole(ctx, p, role, space) {
			return true
		}
	}
	var audiences []struct {
		Who string `json:"who"`
	}
	_ = json.Unmarshal(r["audiences"], &audiences)
	for _, a := range audiences {
		switch {
		case a.Who == "members" && authz.IsMember(p):
			return true
		case strings.HasPrefix(a.Who, "role:") && authz.HoldsRole(ctx, p, a.Who):
			return true
		}
	}
	return false
}

// agentIn tells whether an agent is a channel agent of one of the space's
// channels (agents read no space records themselves).
func agentIn(ctx context.Context, d Deps, p features.Principal, space string) bool {
	value, _ := json.Marshal(space)
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(p.TenantID, "nexus")}
	sp, _, err := data.Get(args, d.Records, entitySpace, space)
	if err != nil || sp == nil || archived(sp) {
		return false
	}
	res, err := data.Find(args, d.Records, data.Query{Entity: "nexusChannel", Where: map[string]json.RawMessage{"space": value}, Fields: []string{"space"}, Limit: 500})
	if err != nil {
		return false
	}
	for _, c := range res.Records {
		if id := str(c["_id"]); id != "" && authz.HasRole(ctx, p, "channelAgent", id) {
			return true
		}
	}
	return false
}

func str(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return strings.Trim(string(raw), `"`)
}

func archived(r data.Record) bool {
	var b bool
	_ = json.Unmarshal(r["archived"], &b)
	return b
}

// Attached are the Volume ids a space record attaches, in order.
func Attached(r data.Record) []string {
	var ids []string
	_ = json.Unmarshal(r["volumes"], &ids)
	return ids
}

// Titles are the titles the space gives its Volumes, by id.
func Titles(r data.Record) map[string]string {
	t := map[string]string{}
	_ = json.Unmarshal(r["volumeTitles"], &t)
	return t
}
