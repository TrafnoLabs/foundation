package staffnodes

import (
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/staff"
)

// PapersID is the node that says who has confirmed which policy (forge 65e-1).
const PapersID = "staff.papers"

func contributePapers(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PapersID, Source: source, Order: 523}, Title: "Policies confirmed", Category: "Data",
		Description: "Works out who of the staff has confirmed which policy, who has still to and until when, and who is late. A policy asks the people of its teams, or everybody, with its latest version that asks again; a small change asks nobody. Somebody new is asked from their first day. Reads and writes nothing.",
		Example:     "Policies confirmed, of the handbook and everybody in the directory, to remind who is late",
		Tags:        []string{"staff", "policy", "handbook", "confirm", "acknowledge", "compliance"},
		Sample:      cognition.Values{"asked": []any{map[string]any{"paper": "handbook", "person": "p1", "user": "42", "state": "due", "since": "2027-01-02", "due": "2027-01-16", "edition": "handbook-1", "confirm": "", "number": 0, "at": "", "by": ""}}},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.DataPin("people", "People", "json", "Records of the staff directory: [{_id, user, team, starts, left}]"),
				cognition.DataPin("papers", "Policies", "json", "staffPaper records"),
				cognition.DataPin("editions", "Versions", "json", "Their staffEdition records"),
				cognition.DataPin("confirms", "Confirmed", "json", "staffConfirm records"),
				cognition.DataPin("today", "Today", "string", "Today's date"),
			},
			Out: []cognition.Pin{
				cognition.DataPin("asked", "Asked", "json", "One for each policy and person it is for: [{paper, person, user, state (confirmed, due, late, or soon before their first day), since, due, edition (the one that asks), confirm (the id of what they confirmed), number (the version they confirmed), at, by}]"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var (
				people   []staff.Reader
				papers   []staff.Paper
				editions []staff.Edition
				confirms []staff.Confirm
			)
			for pin, into := range map[string]any{"people": &people, "papers": &papers, "editions": &editions, "confirms": &confirms} {
				if err := decode(in[pin], into); err != nil {
					return nil, "", fmt.Errorf("%s: %w", pin, err)
				}
			}
			today := text(in, "today")
			if len(today) > 10 {
				today = today[:10]
			}
			asked, err := plain[[]any](staff.Papers(people, papers, editions, confirms, today))
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"asked": asked}, "", nil
		},
	})
}
