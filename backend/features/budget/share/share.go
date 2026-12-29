// Package budgetshare is what lets somebody from outside into one budget
// (forge 83d-1): the mail that tells them of it, with the address of the
// guest page it opens at, and their leaving the tenant once nothing is
// shared with them any more. Who reads what is the budget app's own work,
// in its graphs.
package budgetshare

import (
	"context"
	"errors"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/logging"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

var log = logging.In("budget").Tags("share")

// AppID is the budget app's id.
const AppID = "budget"

// PlanEntity is what a budget is.
const PlanEntity = "budgetPlan"

// The nodes' ids.
const (
	MailID  = "budget.mailShared"
	LeaveID = "budget.leaveTenant"
)

// Mail is one message.
type Mail struct{ To, Subject, Body string }

// Plan is what a budget says of who may read it.
type Plan struct {
	Name      string   `json:"name"`
	Owner     string   `json:"owner"`
	Audience  []string `json:"audience"`
	Changers  []string `json:"changers"`
	TrashedAt string   `json:"trashedAt"`
}

// Deps are what the nodes use.
type Deps struct {
	// Plan is a budget as args' principal reads it, nil when they do not.
	Plan func(args features.ServiceArgs, id string) (*Plan, error)
	// GuestEmail is a guest's address, empty when they are no guest there.
	GuestEmail func(ctx context.Context, tenant, user uint64) string
	UserName   func(ctx context.Context, user uint64) string
	// Hosts are the guest hosts, the first the one links open at.
	Hosts func(ctx context.Context) []string
	Send  func(ctx context.Context, tenant uint64, m Mail) error
	// Leave takes a guest something was shared with, and nothing is any
	// more, out of the tenant; false when they stay.
	Leave func(ctx context.Context, tenant, user uint64) (bool, error)
}

// Link is where a guest opens a budget, or empty with no guest host.
func Link(hosts []string, tenant uint64, plan string) string {
	if len(hosts) == 0 || !live.ValidToken(plan) {
		return ""
	}
	return "https://" + hosts[0] + "/" + strconv.FormatUint(tenant, 10) + "/-/budget:" + plan
}

// message is what the guest is told. Its words are fixed but for the names.
func message(who, name, link string, changes bool) (subject, body string) {
	line := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	if who, name = line(who), line(name); who == "" {
		who = "Somebody"
	}
	may := "You can look at it."
	if changes {
		may = "You can look at it and change it."
	}
	return who + " shared the budget " + name + " with you",
		who + " shared the budget " + name + " with you. " + may +
			"\n\nOpen it here; we will email you a code to confirm it is you:\n" + link +
			"\n\nIf you did not expect this, you can ignore this email."
}

// Contribute registers the nodes.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: MailID, Source: "budget", Order: 500}, Title: "Mail a shared budget", Category: "Access",
		Description: "Tells a guest by mail that a budget was shared with them (forge 83d-1), with the address it opens at on the guest host, as the run's principal, who must be the budget's owner and have shared it with that person already. Its text is fixed, so no graph sends other mail through it; it goes out through the deployment's own sender. Gives the address too, for when no mail can be sent; a member, who has the app, is not mailed and has none. Leaves by Failed with the reason.",
		Example:     "Mail a shared budget to the user Add guest gave, after budget.plan.share",
		Examples:    cognition.ConfigExample(MailID, `{}`),
		Tags:        []string{"budget", "share", "mail", "guest", "invite"},
		Kinds:       []string{livenodes.KindAction, uinodes.KindHandler},
		Effects:     true, External: true,
		Sample: cognition.Values{"link": "https://chat.example.com/1/-/budget:p1", "error": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("plan", "Budget", "string", "The budget's id"),
				cognition.DataPin("user", "User", "string", "The guest's user id"),
			},
			Out: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""), cognition.ExecPin("failed", "Failed"),
				cognition.DataPin("link", "Address", "string", "Where the guest opens the budget; empty when no guest host is set, or for a member"),
				cognition.DataPin("error", "Error", "string", "Why no mail went out"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			plan, _ := cognition.Get[string](in, "plan")
			user, _ := cognition.Get[string](in, "user")
			link, err := tell(x.Context(), x.Principal, deps(), strings.TrimSpace(plan), strings.TrimSpace(user))
			if err != nil {
				return cognition.Values{"link": link, "error": err.Error()}, "failed", nil
			}
			return cognition.Values{"link": link, "error": ""}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: LeaveID, Source: "budget", Order: 501}, Title: "Leave when nothing is shared", Category: "Access",
		Description: "Takes a guest out of the run's tenant when they were let in only because something was shared with them and nothing is any more (forge 83d-1), as the Budget app only: they lose their sessions there. A member, a guest added for other work or one who joined a space, and one something of any app is still shared with, stay.",
		Example:     "Leave when nothing is shared, after the guest's role on the budget was taken away",
		Examples:    cognition.ConfigExample(LeaveID, `{}`),
		Tags:        []string{"budget", "guest", "leave", "share"},
		Kinds:       []string{livenodes.KindAction, livenodes.KindTrigger},
		Effects:     true, External: true,
		Sample: cognition.Values{"left": true},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("user", "User", "string", "The person's user id"),
			},
			Out: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("left", "Left", "bool", "Whether they were taken out"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			if p := x.Principal; p.Kind != features.PrincipalService && (p.Kind != features.PrincipalApp || p.App != AppID) {
				return nil, "", errors.New("only the Budget app does this")
			}
			s, _ := cognition.Get[string](in, "user")
			user, err := strconv.ParseUint(s, 10, 64)
			d := deps()
			if err != nil || d.Leave == nil {
				return cognition.Values{"left": false}, cognition.Then, nil
			}
			left, err := d.Leave(x.Context(), x.Principal.TenantID, user)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"left": left}, cognition.Then, nil
		},
	})
}

// tell mails user that p shared plan with them.
func tell(ctx context.Context, p features.Principal, d Deps, plan, user string) (string, error) {
	id, err := strconv.ParseUint(user, 10, 64)
	if err != nil || d.Plan == nil || d.GuestEmail == nil {
		return "", errors.New("nobody can be told of it here")
	}
	r, err := d.Plan(features.ServiceArgs{Ctx: ctx, Principal: p}, plan)
	if err != nil {
		return "", errors.New("the budget cannot be read")
	}
	if r == nil || p.Kind != features.PrincipalUser || r.Owner != strconv.FormatUint(p.UserID, 10) || r.TrashedAt != "" || !slices.Contains(r.Audience, user) {
		return "", errors.New("only its owner tells somebody of a budget, once it is shared with them")
	}
	to := d.GuestEmail(ctx, p.TenantID, id)
	if to == "" {
		return "", nil // a member finds it in the app
	}
	var hosts []string
	if d.Hosts != nil {
		hosts = d.Hosts(ctx)
	}
	link := Link(hosts, p.TenantID, plan)
	if link == "" {
		return "", errors.New("no address is set for guests on this server, so they have nowhere to open it")
	}
	subject, body := message(d.UserName(ctx, p.UserID), r.Name, link, slices.Contains(r.Changers, user))
	if err := d.Send(ctx, p.TenantID, Mail{To: to, Subject: subject, Body: body}); err != nil {
		if trial.Refused(err) {
			return link, err
		}
		log.Warn(ctx, "a guest could not be told of a shared budget: %v", err)
		return link, errors.New("the mail could not be sent")
	}
	return link, nil
}
