// Package authz decides what a principal may do (documentation/RBAC.md).
// Every service operation calls Check at its start with the principal from
// its ServiceArgs.
//
// A permission is "<resourceType>.<action>", declared by the owning feature
// on the authz.resourceType point. A role is a set of permissions, granted
// to a user on a resource path ("app", "tenant:1", "tenant:1/volume:42"),
// and applies to that resource and everything under it. Access is
// allow-only (RBAC question 2).
package authz

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
)

var log = logging.In("authz")

// Decision is the outcome of a Check, with the reason for it and, when a
// grant allowed it, which.
type Decision struct {
	Allowed bool
	Reason  string
	GrantID uint64
	RoleID  uint64
	// Held is why it is refused though the principal's roles allow it: the
	// app it changes is held (Holds) or they have no seat (Seats), as text
	// its people read
	Held string
	// Seat is set when it is held for want of a seat
	Seat bool
}

var installed atomic.Pointer[Policy]

// Install makes Check evaluate against pol; serve.go installs the policy
// once the registry is complete.
func Install(pol *Policy) { installed.Store(pol) }

// Installed is the policy Check evaluates against, nil before Install.
func Installed() *Policy { return installed.Load() }

// Check decides whether p may do action ("<resourceType>.<action>", e.g.
// "volume.write") on resource (a path such as "tenant:1/volume:42").
//
// An anonymous principal may only use session.*; a service principal may
// do anything; a user needs a grant whose role holds the action on the
// resource or an ancestor, unless the action is of the self class or the
// resource is theirs (a user-owned type under "user:<id>"). Before a policy
// is installed (tests of other features) every principal but an anonymous
// one is allowed. A context made WithAs decides what its role covers.
//
// What it allows is refused all the same when it would change something of
// an app that is held in the tenant (Holds), or is only for the named users
// of an app and they are none (Seats).
//
// Nothing is allowed in a deleted tenant, to its apps and agents either
// (tenancy.Closed, forge 88k-10), nor in a suspended one (forge 88k-5), nor
// to somebody who deleted their account or an agent acting for them (forge
// 88k-9).
func Check(ctx context.Context, p features.Principal, action, resource string) Decision {
	if tenancy.Closed(p.TenantID) {
		if tenancy.Suspended(p.TenantID) {
			return Decision{Reason: "the tenant is suspended"}
		}
		return Decision{Reason: "the tenant was deleted"}
	}
	if tenancy.PersonClosed(p.UserID, p.OnBehalfOf) {
		return Decision{Reason: "the person deleted their account"}
	}
	d := decided(ctx, p, action, resource)
	if d.Allowed {
		if why := heldBack(ctx, p, action, resource); why != "" {
			return Decision{Reason: "the app is held", Held: why}
		}
		if why := unseated(ctx, p, action, resource); why != "" {
			return Decision{Reason: "it needs a seat", Held: why, Seat: true}
		}
	}
	return d
}

func decided(ctx context.Context, p features.Principal, action, resource string) Decision {
	if p.Kind == features.PrincipalSubmitter {
		return submitter(p, action, resource)
	}
	if as, allowed := asFor(ctx, p, action, resource); as != nil {
		return Decision{Allowed: allowed, Reason: "as the role " + as.Name}
	}
	if pol := installed.Load(); pol != nil {
		d := pol.Decide(ctx, p, action, resource)
		if !d.Allowed {
			if reason, ok := vouched(ctx, p, action, resource); ok {
				return Decision{Allowed: true, Reason: reason}
			}
		}
		return d
	}
	if p.Kind == features.PrincipalAnonymous && !strings.HasPrefix(action, "session.") {
		return Decision{Reason: "not signed in"}
	}
	return Decision{Allowed: true, Reason: "access control is not installed"}
}

// Err is nil when the decision allows, and otherwise an access_denied error
// to Fail with Status.
func (d Decision) Err(action, resource string) error {
	if d.Allowed {
		return nil
	}
	if d.Seat {
		return log.Code(SeatCode).With("action", action, "resource", resource).Public(d.Held).Errorf("%s on %s refused: it needs a seat", action, resource)
	}
	if d.Held != "" {
		return log.Code(HeldCode).With("action", action, "resource", resource).Public(d.Held).Errorf("%s on %s refused: the app is held", action, resource)
	}
	return log.Code("access_denied").With("action", action, "resource", resource).
		Public(Refusal(action)).Errorf("%s on %s denied: %s", action, resource, d.Reason)
}

// Refusal is what a person reads when an action is refused: it names no
// resource, and an action on records as what it does rather than its id,
// since pages show it as it is. The error's own text, for the log, has both.
func Refusal(action string) string {
	switch action {
	case "record.read":
		return "You may not see this here"
	case "record.create", "record.update", "record.delete":
		return "You may not do that here"
	case "logs.read":
		return "You may not read the logs here"
	}
	return fmt.Sprintf("You may not %s here", action)
}

// Status is the HTTP status of a denied check.
const Status = http.StatusForbidden

// Resource joins path segments as "type:id", e.g. Resource("tenant", 1).
func Resource(kind string, id uint64) string {
	return fmt.Sprintf("%s:%d", kind, id)
}

// Tenant is the resource path of the principal's tenant.
func Tenant(p features.Principal) string {
	return Resource("tenant", p.TenantID)
}

// SubmitAction and SubmitResource are what a submitter principal (forge
// 45b) may do, and all it may do: send form.submit in its own tenant. The
// command itself refuses another form than the principal's.
const SubmitAction = "form.submit"

// SubmitResource is where form.submit is checked for p's tenant.
func SubmitResource(p features.Principal) string { return Tenant(p) + "/form:submit" }

func submitter(p features.Principal, action, resource string) Decision {
	if action == SubmitAction && resource == SubmitResource(p) && p.Form != "" {
		return Decision{Allowed: true, Reason: "a form's visitor may submit it"}
	}
	return Decision{Reason: "a form's visitor may only submit its form"}
}
