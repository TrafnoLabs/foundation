package records

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/vm"
)

// Row rules (Records.md › Built in slice 21) are expr-lang expressions over
// record and principal that give a bool:
//   - record is the record's values by field id, and its own data (_id,
//     _createdBy, _updatedBy and the rest). A user is named by their id as
//     text, as a relation to user holds it, so _createdBy is text too.
//   - principal is {user, tenant, kind, app, agent, onBehalfOf}: ids as
//     text, kind "user", "service", "app" or "agent", and hasRole(role,
//     record), whether the principal holds the app role (its id in the
//     manifest) on that record or above it (forge 07j), the record given
//     as an id or a relation's value: principal.hasRole('mailSender',
//     record.account). In an app's own rule a role the app has is meant,
//     and another app's is named with it, billing:owner; and owner, whether the principal holds the
//     tenant's Owner role on the tenant (or is the Super Administrator,
//     forge 07o); holdsRole(roleId), whether they hold that tenant role
//     on the tenant, and member, whether they are a member and not a
//     guest (forge 68a-2); and may(action, id), whether they hold an
//     action on one resource, such as space.invite on a Nexus space
//     (forge 68x-1); and secondStep(), whether they sign in with a second
//     step (forge 83b-1).
//   - record._changed is the ids of the fields the command changes,
//     computed ones left out (forge 099-094): all(record._changed ?? [],
//     # in ['status', 'rank']) allows changing those alone, asked of the
//     record as it was and as it will be. It is empty when a record is
//     read, and when a page only asks whether a person may change one.
//
// A new name goes under record or principal, never beside them: an older
// release refuses a whole app whose rule has a top-level name it does not
// know, so a server could not go back to it (forge 099-097), while a name
// it does not know under these two is nil there, which a rule says what to
// make of (?? []), since a rule that fails hides the record too.
//
// An empty rule allows every record. A rule that fails to run, or gives
// something other than a bool (record values are not typed, so Check
// cannot always tell), allows none.

// ruleEnv is the shape every rule is compiled against.
var ruleEnv = map[string]any{"record": map[string]any{}, "principal": map[string]any{
	"hasRole": func(role string, record any) bool { return false }, "owner": false,
	"hasRoleOf": func(app, role string, record any) bool { return false },
	"holdsRole": func(role string) bool { return false }, "member": false,
	"may": func(action string, id any) bool { return false }, "secondStep": func() bool { return false },
}}

var rules sync.Map // source → *vm.Program

// CompileRule checks a row rule; nil for an empty one.
func CompileRule(src string) (*vm.Program, error) {
	if src == "" {
		return nil, nil
	}
	if p, ok := rules.Load(src); ok {
		return p.(*vm.Program), nil
	}
	p, err := expr.Compile(src, expr.Env(ruleEnv), expr.AsBool())
	if err != nil {
		return nil, err
	}
	rules.Store(src, p)
	return p, nil
}

// RuleEnv is what a rule sees of a record, a principal and the fields a
// command changes.
func RuleEnv(record map[string]json.RawMessage, p features.Principal, changed ...string) map[string]any {
	r := make(map[string]any, len(record))
	for k, raw := range record {
		var v any
		if json.Unmarshal(raw, &v) == nil {
			r[k] = v
		}
	}
	for _, k := range []string{"_createdBy", "_updatedBy"} {
		if n, ok := r[k].(float64); ok {
			r[k] = strconv.FormatUint(uint64(n), 10)
		}
	}
	kind := "user"
	switch p.Kind {
	case features.PrincipalService:
		kind = "service"
	case features.PrincipalApp:
		kind = "app" // an installed app's own principal (forge 07a)
	case features.PrincipalAgent:
		kind = "agent" // forge 07j
	}
	if changed == nil {
		changed = []string{}
	}
	r["_changed"] = changed
	return map[string]any{"record": r, "principal": map[string]any{
		"user": strconv.FormatUint(p.UserID, 10), "tenant": strconv.FormatUint(p.TenantID, 10), "kind": kind, "app": p.App,
		"agent": strconv.FormatUint(p.AgentID, 10), "onBehalfOf": strconv.FormatUint(p.OnBehalfOf, 10), "guest": p.Guest,
		"hasRole": func(role string, record any) bool { return authz.HasRole(context.Background(), p, role, record) },
		// what authz.RuleOf makes of hasRole in an app's rule (forge 099-144)
		"hasRoleOf": func(app, role string, record any) bool {
			return authz.HasRoleOf(context.Background(), p, app, role, record)
		},
		"owner": authz.IsOwner(context.Background(), p),
		// forge 68a-2: a tenant role by id ("role:<id>" too) and whether the
		// person is a member of the tenant, not a guest, for audiences
		"holdsRole": func(role string) bool { return authz.HoldsRole(context.Background(), p, role) },
		"member":    authz.IsMember(p),
		// forge 68x-1: an action on one resource, principal.may('space.invite',
		// record.space), as authz.Check decides it
		"may": func(action string, id any) bool {
			s, _ := id.(string)
			return authz.May(context.Background(), p, action, s)
		},
		// forge 83b-1: whether a person signs in with a second step, for
		// what only those who do may read; true for every other principal
		"secondStep": func() bool { return authz.HasSecondStep(context.Background(), p) },
	}}
}

// Allows runs a compiled rule over a record for a principal, who changes
// the fields named. Service principals skip row rules.
func Allows(rule *vm.Program, record map[string]json.RawMessage, p features.Principal, changed ...string) bool {
	if rule == nil || p.Kind == features.PrincipalService {
		return true
	}
	out, err := expr.Run(rule, RuleEnv(record, p, changed...))
	ok, _ := out.(bool)
	return err == nil && ok
}

// RuleFor is the rule a principal is held to for an action on the type's
// records: the type's own rule, and the row rules of the app roles that
// give the principal the action (forge 05c question 4), any of which
// allows a record. It returns the rule's source too, for messages.
func (e EntityType) RuleFor(ctx context.Context, p features.Principal, action string) (*vm.Program, string) {
	src := e.ruleSource(action)
	roles, restricted := authz.RowRules(ctx, p, "record."+action, Resource(p, e.ID), e.ID)
	if restricted {
		either := "(" + strings.Join(roles, ") || (") + ")"
		if src == "" {
			src = either
		} else {
			src = "(" + src + ") && (" + either + ")"
		}
	}
	prog, err := CompileRule(src)
	if err != nil {
		prog, _ = CompileRule("false")
	}
	return prog, authz.AsWritten(src)
}

// app is the app the type belongs to, empty for a type of the tenant's.
func (e EntityType) app() string {
	if app, ok := strings.CutPrefix(e.Owner, "app:"); ok {
		return app
	}
	return ""
}

// ruleSource is the type's rule for an action as its app means it.
func (e EntityType) ruleSource(action string) string {
	return authz.RuleOf(e.app(), ruleSource(e.Access, action))
}

func ruleSource(a Access, action string) string {
	return map[string]string{"read": a.Read, "create": a.Create, "update": a.Update, "delete": a.Delete}[action]
}

// Rule is the entity type's rule for an action (read, create, update or
// delete); nil when it has none. A rule that does not compile, which
// Check refuses, allows nothing.
func (e EntityType) Rule(action string) *vm.Program {
	p, err := CompileRule(e.ruleSource(action))
	if err != nil {
		p, _ = CompileRule("false")
	}
	return p
}

// checkAccess is every problem with the row rules.
func checkAccess(a Access) map[string]string {
	out := map[string]string{}
	for action, src := range map[string]string{"read": a.Read, "create": a.Create, "update": a.Update, "delete": a.Delete} {
		if _, err := CompileRule(src); err != nil {
			out["access."+action] = fmt.Sprintf("the %s rule is not a bool expression over record and principal: %v", action, err)
		}
	}
	return out
}
