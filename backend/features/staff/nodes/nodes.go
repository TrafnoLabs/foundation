// Package staffnodes contributes the nodes of the Staff app (forge 65).
// They are pure: they read and write nothing.
package staffnodes

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/staff"
)

const source = "staff"

// TreeID is the Staff tree node.
const TreeID = "staff.tree"

// Contribute registers the nodes.
func Contribute(reg *extensions.Registry) {
	contributeTimeOff(reg)
	contributePapers(reg)
	contributeSteps(reg)
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: TreeID, Source: source, Order: 520}, Title: "Staff tree", Category: "Data",
		Description: "Works out from the staff directory who reports to whom: each person's nearest manager who still works there, the managers above, who reports to them, and who approves what they ask for, the nearest manager above who has a sign-in. Given a person and a manager for them, it says in words why that cannot be, such as a circle. Reads and writes nothing.",
		Example:     "Staff tree of the directory's people, to find who approves a person's time off",
		Tags:        []string{"staff", "people", "manager", "organisation", "chart", "approver", "team"},
		Sample:      cognition.Values{"places": []any{map[string]any{"id": "p1", "boss": "", "level": 0, "chain": []any{}, "reports": []any{}, "below": 0, "gone": false, "approver": map[string]any{"person": "", "user": "", "name": ""}}}, "problem": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "people", Name: "People", Type: "json", Description: "The directory's records: [{_id, name, user, manager, left}]"},
				{ID: "today", Name: "Today", Type: "string", Description: "Today's date; somebody whose last day was before it has left"},
				{ID: "person", Name: "Person", Type: "string", Optional: true, Description: "Whose manager is to change, by id"},
				{ID: "manager", Name: "Manager", Type: "string", Optional: true, Description: "The manager they are to have, by id"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("places", "Places", "json", "[{id, boss, level, chain, reports, below, gone, approver: {person, user, name}}], each person before those who report to them; an approver with no user is the staff administrators"),
				cognition.DataPin("problem", "Problem", "string", "Why the manager given cannot be the person's; empty when they can"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var people []staff.Person
			if err := decode(in["people"], &people); err != nil {
				return nil, "", fmt.Errorf("people: %w", err)
			}
			today, person, manager := text(in, "today"), text(in, "person"), text(in, "manager")
			if len(today) > 10 {
				today = today[:10]
			}
			places, err := plain[[]any](staff.Tree(people, today))
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"places": places, "problem": staff.Refuse(people, person, manager)}, "", nil
		},
	})
}

func text(in cognition.Values, pin string) string {
	s, _ := cognition.Get[string](in, pin)
	return s
}

// decode reads a pin's value as it would be written in JSON.
func decode(v, into any) error {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, into)
}

// plain is a value as a graph holds one.
func plain[T any](v any) (T, error) {
	var out T
	b, err := json.Marshal(v)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(b, &out)
}
