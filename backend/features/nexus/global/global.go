// Package global is the global tenant's spaces for members (forge 68e-1):
// the nexus.global.join call, by which a member of any tenant opens a
// global space open to every Axiom member and becomes a guest of the
// global tenant with no email to answer, and Reach, which tells a member's
// live connection whether they act in the global tenant as its guest or
// as a Global spaces administrator.
package global

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

var log = logging.In("nexus").Tags("global")

// JoinCall is the call's id.
const JoinCall = "nexus.global.join"

const (
	appID       = "nexus"
	entitySpace = "nexusSpace"
	entityMembr = "nexusSpaceMember"
	joinCommand = "nexus.space.joinEveryone"
)

// Deps are what joining needs.
type Deps struct {
	Records data.Deps
	// User gives a user's email address and name (identity).
	User func(ctx context.Context, user uint64) (email, name string)
	// AddGuest adds a guest to a tenant (tenantservice.Service.AddGuest).
	AddGuest func(tenantservice.AddGuestArgs) tenantservice.AddGuestResponse
	// LeaveTenant takes a guest who joined by a space out of a tenant, as
	// leaving a last space does.
	LeaveTenant func(ctx context.Context, tenant, user uint64) (bool, error)
}

// Contribute registers nexus.global.join.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	live.Calls.Register(reg, live.Call{
		Descriptor:  extensions.Descriptor{ID: JoinCall, Source: "nexus"},
		Title:       "Join a global space",
		Description: "Joins the caller, a member of a tenant, to a global space open to every Axiom member: {space}. They become a guest of the global tenant, with no email to answer since their session proved it, and join with the role the space's members audience gives (viewer or writer). Ends with one joined event {space, tenant, role}.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var req struct {
				Space string `json:"space"`
			}
			if err := json.Unmarshal(c.Args, &req); err != nil || strings.TrimSpace(req.Space) == "" {
				return c.Fail(http.StatusBadRequest, log.Code("bad_space").Public("name the space").New("no space named"))
			}
			role, f := Join(c.ServiceArgs, deps(), strings.TrimSpace(req.Space))
			if f != nil {
				return f
			}
			c.Emit("joined", map[string]string{"space": req.Space, "tenant": strconv.FormatUint(features.GlobalTenantID, 10), "role": role})
			return nil
		},
	})
}

// Join makes args' member a guest of the global tenant and joins them to
// the global space, as the Nexus app there; it gives the role they hold.
// Joining again changes nothing.
func Join(args features.ServiceArgs, d Deps, space string) (string, *features.ServiceResponse) {
	p := args.Principal
	ctx := args.Context()
	if p.Kind != features.PrincipalUser || p.Guest || p.UserID == 0 || p.TenantID == 0 || p.TenantID == features.GlobalTenantID {
		return "", args.Fail(http.StatusForbidden, log.Code("members_only").Public("only a member of a tenant joins global spaces this way").Errorf("principal %+v may not join a global space", p))
	}
	if d.Records.Bus == nil || d.AddGuest == nil || d.User == nil {
		return "", args.Fail(http.StatusServiceUnavailable, log.Code("unavailable").Public("try again in a minute").New("global spaces are not wired"))
	}
	svc := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(features.GlobalTenantID), Meta: args.Meta}
	rec, _, err := data.Get(svc, d.Records, entitySpace, space)
	if err != nil || rec == nil || !Open(rec) {
		return "", args.Fail(http.StatusNotFound, log.Code("no_space").Public("there is no such space open to every Axiom member").Errorf("global space %q is not open to members", space))
	}
	email, name := d.User(ctx, p.UserID)
	if strings.TrimSpace(email) == "" {
		return "", args.Fail(http.StatusConflict, log.Code("no_email").Public("set an email address on your account first").Errorf("user %d has no email", p.UserID))
	}
	added := d.AddGuest(tenantservice.AddGuestArgs{ServiceArgs: svc, TenantID: features.GlobalTenantID, Email: email, Name: name, Space: true})
	if added.Common.Code >= 300 {
		return "", &added.Common
	}
	if added.UserID != p.UserID {
		// the address belongs to another account: never join someone else
		return "", args.Fail(http.StatusConflict, log.Code("email_taken").Public("your email address belongs to another account").Errorf("user %d's email is user %d's", p.UserID, added.UserID))
	}
	raw, _ := json.Marshal(map[string]string{"user": strconv.FormatUint(p.UserID, 10)})
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(features.GlobalTenantID, appID), Meta: args.Meta},
		ID: fmt.Sprintf("global-join-%s-%d", space, p.UserID), Type: joinCommand, Target: space, Args: raw})
	if res.Common.Code >= 300 {
		d.leaveIfNowhere(ctx, p.UserID)
		msg := res.Common.Message
		for _, pr := range res.Problems {
			msg = pr.Message
		}
		return "", args.Fail(http.StatusForbidden, log.Code("join_refused").Public(msg).Errorf("cannot join global space %q: %s", space, msg))
	}
	// the role the members audience gives, as the command wrote it (reading
	// the membership back may race the projection)
	return Role(rec), nil
}

// Role is the space role a members audience gives on a space record:
// viewer or writer (a moderator audience joins as a writer).
func Role(rec data.Record) string {
	var auds []struct {
		Who  string `json:"who"`
		Role string `json:"role"`
	}
	_ = json.Unmarshal(rec["audiences"], &auds)
	for _, a := range auds {
		if a.Who == "members" {
			if a.Role == "viewer" {
				return "viewer"
			}
			return "writer"
		}
	}
	return ""
}

// Open tells whether a space record takes every Axiom member: not
// archived, with a members audience.
func Open(rec data.Record) bool {
	var archived bool
	_ = json.Unmarshal(rec["archived"], &archived)
	var auds []struct {
		Who string `json:"who"`
	}
	_ = json.Unmarshal(rec["audiences"], &auds)
	return !archived && slices.ContainsFunc(auds, func(a struct {
		Who string `json:"who"`
	}) bool {
		return a.Who == "members"
	})
}

// leaveIfNowhere takes a guest just added back out when the join was
// refused and they are in no space of the global tenant.
func (d Deps) leaveIfNowhere(ctx context.Context, user uint64) {
	if d.LeaveTenant == nil {
		return
	}
	raw, _ := json.Marshal(strconv.FormatUint(user, 10))
	svc := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(features.GlobalTenantID)}
	res, err := data.Find(svc, d.Records, data.Query{Entity: entityMembr, Where: map[string]json.RawMessage{"user": raw}, Limit: 1})
	if err != nil || len(res.Records) > 0 {
		return
	}
	if _, err := d.LeaveTenant(ctx, features.GlobalTenantID, user); err != nil {
		log.Error(ctx, log.Wrap(err), "cannot take a refused joiner out of the global tenant")
	}
}

// Reach answers how a member's live connection reaches the global tenant
// (liveservice.Global): as its guest, or as a holder of the Global spaces
// administrator role there.
type Reach struct {
	// Guest tells whether a user is a guest of a tenant (identity).
	Guest func(ctx context.Context, tenant, user uint64) bool
}

// Reach implements liveservice.Global.
func (r Reach) Reach(ctx context.Context, user uint64) (guest, admin bool) {
	if pol := authz.Installed(); pol != nil {
		if grants, err := pol.GrantsOf(user); err == nil {
			admin = slices.ContainsFunc(grants, func(g authz.RoleGrant) bool {
				return g.RoleID == authz.RoleGlobalSpacesAdmin && g.Resource == authz.Resource("tenant", features.GlobalTenantID)
			})
		}
	}
	if r.Guest != nil {
		guest = r.Guest(ctx, features.GlobalTenantID, user)
	}
	return guest, admin
}
