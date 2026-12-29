package tenantdto

import (
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// HelpRequest lets an account help a tenant for a while (forge 77b-4).
type HelpRequest struct {
	TenantID uint64   `json:"tenantId,string"`
	UserID   uint64   `json:"userId,string"`
	RoleIDs  []string `json:"roleIds"` // app roles beside Support
	Hours    int      `json:"hours"`   // three days when 0
	Note     string   `json:"note,omitempty"`
}

func (r HelpRequest) ToArgs(args features.ServiceArgs) tenantservice.HelpArgs {
	out := tenantservice.HelpArgs{ServiceArgs: args, TenantID: r.TenantID, UserID: r.UserID, For: time.Duration(r.Hours) * time.Hour, Note: r.Note}
	for _, id := range r.RoleIDs {
		n, _ := strconv.ParseUint(id, 10, 64) // 0 is no role, which the service refuses
		out.RoleIDs = append(out.RoleIDs, n)
	}
	return out
}

// Help is an account helping a tenant.
type Help struct {
	UserID uint64    `json:"userId,string"`
	Roles  []string  `json:"roles"` // app roles beside Support, "<app>: <role>"
	Since  time.Time `json:"since"`
	Until  time.Time `json:"until"`
}

func helpFrom(h identity.Help) Help {
	return Help{UserID: h.UserID, Roles: strings.FieldsFunc(h.Roles, func(r rune) bool { return r == '\n' }), Since: h.CreatedAt, Until: h.Until}
}

type HelpResponse struct {
	rest.Status
	Help  *Help `json:"help,omitempty"`
	Asked bool  `json:"asked,omitempty"` // a personal tenant: it begins with a yes
}

func HelpResponseFrom(resp tenantservice.HelpResponse) HelpResponse {
	out := HelpResponse{Status: rest.StatusFrom(resp.Common)}
	out.Asked = resp.Asked
	if resp.Common.Code < 300 && !resp.Asked {
		h := helpFrom(resp.Help)
		out.Help = &h
	}
	return out
}

func (r Member) ToEndHelpArgs(args features.ServiceArgs) tenantservice.EndHelpArgs {
	return tenantservice.EndHelpArgs{ServiceArgs: args, TenantID: r.TenantID, UserID: r.UserID}
}

func (r TenantID) ToHelpingArgs(args features.ServiceArgs) tenantservice.HelpingArgs {
	return tenantservice.HelpingArgs{ServiceArgs: args, TenantID: r.TenantID}
}

// HelpRole is an app role that may be given with help.
type HelpRole struct {
	ID          uint64 `json:"id,string"`
	App         string `json:"app"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type HelpingResponse struct {
	rest.Status
	Helps []Help     `json:"helps"`
	Roles []HelpRole `json:"roles"`
	// AskedUntil is there while whose personal tenant it is has not answered
	AskedUntil *time.Time `json:"askedUntil,omitempty"`
}

func HelpingResponseFrom(resp tenantservice.HelpingResponse) HelpingResponse {
	out := HelpingResponse{Status: rest.StatusFrom(resp.Common), Helps: make([]Help, len(resp.Helps)), Roles: make([]HelpRole, len(resp.Roles))}
	if len(resp.Asked) > 0 {
		out.AskedUntil = &resp.Asked[0].ExpiresAt
	}
	for i, h := range resp.Helps {
		out.Helps[i] = helpFrom(h)
	}
	for i, r := range resp.Roles {
		out.Roles[i] = HelpRole(r)
	}
	return out
}
