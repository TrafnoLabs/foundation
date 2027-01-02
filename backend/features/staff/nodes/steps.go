package staffnodes

import (
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/staff"
)

// StepsID is the node that says who does a checklist's steps and when
// (forge 65f-1).
const StepsID = "staff.steps"

func contributeSteps(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: StepsID, Source: source, Order: 524}, Title: "Staff steps", Category: "Data",
		Description: "Works out who does each step of a checklist for somebody who joins, leaves or changes jobs, and by when. A step is for the person, their manager, somebody named or the staff administrators, who also get those of somebody without a sign-in. Its date is counted from the day, and one on a weekend or a holiday is the working day before. What was done stays with who did it. Reads and writes nothing.",
		Example:     "Staff steps of the checklist Joining for Ana, who starts on Monday, to make them",
		Tags:        []string{"staff", "onboarding", "offboarding", "checklist", "steps", "due"},
		Sample:      cognition.Values{"steps": []any{map[string]any{"id": "s1", "due": "2027-01-08", "doer": "42", "approver": "42", "waits": false, "changed": true}}},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.DataPin("steps", "Steps", "json", "[{_id, person, who (person, manager, admins or named), named, days, due, moved (its date was set by hand), state, doer, approver}], such as staffStep records"),
				cognition.DataPin("people", "People", "json", "Records of the staff directory"),
				cognition.DataPin("places", "Places", "json", "Everybody's place, as Staff tree gives it"),
				{ID: "day", Name: "Day", Type: "string", Optional: true, Description: "The day the dates count from, such as the first; empty to leave them as they are"},
				{ID: "off", Name: "Off", Type: "json", Optional: true, Description: "Dates nobody works, such as Holidays gives"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("steps", "Steps", "json", "One for each, in the same order: [{id, due, doer (the sign-in who does it; empty for the staff administrators), approver (the line manager), waits (who should do it has no sign-in yet), changed}]"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var (
				steps  []staff.Step
				people []staff.Person
				places []staff.Place
				off    []string
			)
			for pin, into := range map[string]any{"steps": &steps, "people": &people, "places": &places, "off": &off} {
				if err := decode(in[pin], into); err != nil {
					return nil, "", fmt.Errorf("%s: %w", pin, err)
				}
			}
			out, err := plain[[]any](staff.Steps(steps, people, places, text(in, "day"), off))
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"steps": out}, "", nil
		},
	})
}
