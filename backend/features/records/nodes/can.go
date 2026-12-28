package recordsnodes

import (
	"strings"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// CanID tells whether the run's principal may read, change or delete one
// record (forge 099-017).
const CanID = "records.can"

// contributeCan registers May on record: May (authz.can) for one record,
// with the row rules a record command applies, so a page shows its
// editing controls only to those whose changes would be accepted (a
// dashboard's viewer holds the maker role's record.update on the type,
// but its row rule refuses another's dashboard).
func contributeCan(reg *extensions.Registry, deps func() data.Deps) {
	node(reg, 656, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CanID}, Title: "May on record", Category: "Access", Volatile: true,
		Description: "Whether the run's principal may read, update or delete one record, as the record commands decide it: record.<action> on its entity type, then the row rules (the type's own and those of the app roles giving it) on the record as it is now. For a page to show a control only to those who may use it, such as a dashboard's Add widget, hidden from its viewers. False when there is no such record or the principal may not read it. The server still checks every command; this only decides what to show.",
		Example:     "May update the dashboard at the page's id, into Set state mayEdit on mount",
		Tags:        []string{"rbac", "permission", "access", "can", "row rule"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.DataPin("action", "Action", "string", "read, update or delete (record.update is taken too)"),
				cognition.DataPin("entity", "Entity", "string", "The record's entity type"),
				cognition.DataPin("id", "ID", "string", "The record's id"),
				{ID: "field", Name: "Field", Type: "string", Optional: true, Description: "For update: the field that would be changed, when a role may change some fields and not others; left out, whether anything may be"},
			},
			Out: []cognition.Pin{cognition.DataPin("allowed", "Allowed", "bool", "Whether the principal may")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			action, _ := cognition.Get[string](in, "action")
			entity, _ := cognition.Get[string](in, "entity")
			id, _ := cognition.Get[string](in, "id")
			field, _ := cognition.Get[string](in, "field")
			verb := strings.TrimPrefix(strings.TrimSpace(action), "record.")
			no := cognition.Values{"allowed": false}
			if (verb != "read" && verb != "update" && verb != "delete") || entity == "" || id == "" {
				return no, "", nil
			}
			p := x.Principal
			if !authz.Check(x.Context(), p, "record."+verb, records.Resource(p, entity)).Allowed {
				return no, "", nil
			}
			d := deps().For(x.ServiceArgs)
			r, _, err := data.Get(x.ServiceArgs, d, entity, id)
			if err != nil || r == nil {
				return no, "", nil
			}
			e, problems := data.Entity(x.ServiceArgs, d.Projections, entity)
			if problems != nil {
				return no, "", nil
			}
			rule, _ := e.RuleFor(x.Context(), p, verb)
			var changed []string
			if verb == "update" && field != "" {
				changed = []string{field}
			}
			return cognition.Values{"allowed": records.Allows(rule, r, p, changed...)}, "", nil
		},
	})
}
