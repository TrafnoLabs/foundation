// Package identitynodes is identity's Cognition nodes (forge 66c-1): Add
// guest puts a person in the run's tenant as a guest, by email, as the
// run's principal, so an app can invite a client's reviewer without
// making them a member.
package identitynodes

import (
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

const source = "identity"

// AddGuestID is the Add guest node's type id.
const AddGuestID = "identity.addGuest"

var kinds = []string{livenodes.KindAction, livenodes.KindTrigger, uinodes.KindHandler, cognition.KindFunction, cognition.KindAgent}

// Contribute registers the nodes. tenants returns the tenant service when a
// node runs (late-bound: serve makes it after the registry).
func Contribute(reg *extensions.Registry, tenants func() tenantservice.Service) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: AddGuestID, Source: source, Order: 964}, Title: "Add guest", Category: "Access",
		Description: "Adds a person to the run's tenant as a guest, by email, as the run's principal, who needs tenant.addGuest (a Share holder: an Owner or Administrator). A guest never signs in to the tenant and holds no role until one is granted (Grant role, with an app role marked guests: true), so this is how an app lets an outsider, such as a client's reviewer, decide through a link. The user with that email is reused, else made with no password; adding a guest again gives the same user. Leaves by Failed with the reason when refused: a member cannot be added as a guest, and a tenant has a cap on guests.",
		Example:     "Add guest the client contact's email and name, then Grant role clientApprover to the user it gives",
		Examples:    cognition.ConfigExample(AddGuestID, `{}`),
		Tags:        []string{"guest", "invite", "identity", "rbac", "share"},
		Kinds:       kinds, Effects: true, External: true,
		Sample: cognition.Values{"user": "0", "member": false},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("email", "Email", "string", "The guest's email address"),
				{ID: "name", Name: "Name", Type: "string", Optional: true, Description: "The guest's name as people here see it; the email when empty"},
				{ID: "share", Name: "To share with", Type: "bool", Optional: true, Description: "True when something is being shared with them (forge 83d-1): they are a guest for as long as anything is, and a member of the tenant is no error but given by member"},
			},
			Out: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""), cognition.ExecPin("failed", "Failed"),
				cognition.DataPin("user", "User", "string", "The guest's user id, as text"),
				cognition.DataPin("member", "Member", "bool", "With To share with, whether they are a member of the tenant already, so that no guest was added"),
				cognition.DataPin("error", "Error", "string", "Why it was refused"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			email, _ := cognition.Get[string](in, "email")
			name, _ := cognition.Get[string](in, "name")
			share, _ := cognition.Get[bool](in, "share")
			if strings.TrimSpace(email) == "" {
				return cognition.Values{"error": "give the guest's email address"}, "failed", nil
			}
			svc := tenants()
			if svc == nil {
				return cognition.Values{"error": "guests cannot be added here"}, "failed", nil
			}
			args := features.ServiceArgs{Ctx: x.Context(), Principal: x.Principal}
			args.Meta = args.Meta.WithFeature("identity.addGuest")
			resp := svc.AddGuest(tenantservice.AddGuestArgs{ServiceArgs: args, TenantID: x.Principal.TenantID, Email: email, Name: name, Share: share})
			if resp.Common.Code >= 300 {
				msg := resp.Common.Message
				if msg == "" {
					msg = "the guest could not be added"
				}
				return cognition.Values{"error": msg}, "failed", nil
			}
			return cognition.Values{"user": strconv.FormatUint(resp.UserID, 10), "member": resp.Member}, cognition.Then, nil
		},
	})
}
