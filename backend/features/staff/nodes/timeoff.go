package staffnodes

import (
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/staff"
)

// The nodes of time off (forge 65b-1).
const (
	DaysID     = "staff.days"
	BalancesID = "staff.balances"
)

func contributeTimeOff(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: DaysID, Source: source, Order: 521}, Title: "Days off work", Category: "Data",
		Description: "Counts the working days between two dates: those of a person's working week, Monday to Friday when they set none, that are no holiday. Half a day counts half. Says too from when to when they are away, as instants, and in words what is wrong with the dates. Reads and writes nothing.",
		Example:     "Days off work from Thursday to Tuesday with a holiday on Friday, which is three",
		Tags:        []string{"staff", "time off", "vacation", "leave", "holiday", "count", "days"},
		Sample:      cognition.Values{"dates": []any{"2027-01-14"}, "days": 1, "awayStart": "2027-01-14T06:00:00Z", "awayEnd": "2027-01-15T06:00:00Z", "problem": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.DataPin("start", "Start", "string", "The first day, 2026-12-31"),
				{ID: "end", Name: "End", Type: "string", Optional: true, Description: "The last day, counted too; the first when left out"},
				{ID: "part", Name: "Part", Type: "string", Optional: true, Description: "full, or morning or afternoon for half of one day"},
				{ID: "hours", Name: "Hours", Type: "json", Optional: true, Description: "Their working hours by weekday, as People keeps them: {mon: [{start, end}], …}"},
				{ID: "off", Name: "Off", Type: "json", Optional: true, Description: "Dates nobody works, such as Holidays gives"},
				{ID: "zone", Name: "Zone", Type: "string", Optional: true, Description: "Their time zone; UTC when left out"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("dates", "Dates", "json", "The working days in it, as dates"),
				cognition.DataPin("days", "Days", "number", "How many days it comes to"),
				cognition.DataPin("awayStart", "Away start", "string", "When they leave, an instant"),
				cognition.DataPin("awayEnd", "Away end", "string", "When they are back, an instant"),
				cognition.DataPin("problem", "Problem", "string", "What is wrong with the dates; empty when nothing is"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var hours map[string][]staff.Span
			var off []string
			if err := decode(in["hours"], &hours); err != nil {
				return nil, "", fmt.Errorf("hours: %w", err)
			}
			if err := decode(in["off"], &off); err != nil {
				return nil, "", fmt.Errorf("off: %w", err)
			}
			out, err := plain[cognition.Values](staff.Count(text(in, "start"), text(in, "end"), text(in, "part"), hours, off, text(in, "zone")))
			return out, "", err
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: BalancesID, Source: source, Order: 522}, Title: "Time off left", Category: "Data",
		Description: "Works out from the requests what each person has of each kind of time off in a year: the year's days, in proportion in the year they began, what carried over from the year before, days given or taken by hand, what was taken, is planned and waits for an answer, and what is left. Reads and writes nothing.",
		Example:     "Time off left for Ana in 2027, of Vacation and Sick leave",
		Tags:        []string{"staff", "time off", "vacation", "leave", "balance", "allowance"},
		Sample:      cognition.Values{"balances": []any{map[string]any{"person": "p1", "policy": "k1", "name": "Vacation", "paid": true, "archived": false, "year": 2027, "limited": true, "allowed": 15, "carried": 0, "adjusted": 0, "taken": 3, "planned": 0, "asked": 0, "left": 12, "yearEnd": 12}}},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.DataPin("people", "People", "json", "Whose: records of the staff directory, [{_id, starts}]"),
				cognition.DataPin("policies", "Policies", "json", "The kinds of time off, staffPolicy records"),
				cognition.DataPin("requests", "Requests", "json", "Their time off, staffTimeOff records"),
				{ID: "adjusts", Name: "Adjusts", Type: "json", Optional: true, Description: "Days given or taken by hand, staffAdjust records"},
				cognition.DataPin("today", "Today", "string", "Today's date"),
				{ID: "year", Name: "Year", Type: "number", Optional: true, Description: "The year; today's when left out"},
			},
			Out: []cognition.Pin{cognition.DataPin("balances", "Balances", "json", "[{person, policy, name, paid, archived, year, limited, allowed, carried, adjusted, taken, planned, asked, left, yearEnd}]; left is as of today, yearEnd once the whole year is earned, and neither says anything when limited is false")},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var people []struct {
				staff.Person
				Starts string `json:"starts"`
			}
			var policies []staff.Policy
			var requests []staff.Request
			var adjusts []staff.Adjust
			for pin, into := range map[string]any{"people": &people, "policies": &policies, "requests": &requests, "adjusts": &adjusts} {
				if err := decode(in[pin], into); err != nil {
					return nil, "", fmt.Errorf("%s: %w", pin, err)
				}
			}
			year, _ := cognition.Get[float64](in, "year")
			who, starts := make([]staff.Person, len(people)), map[string]string{}
			for i, p := range people {
				who[i], starts[p.ID] = p.Person, p.Starts
			}
			balances, err := plain[[]any](staff.Balances(who, starts, policies, requests, adjusts, text(in, "today"), int(year)))
			return cognition.Values{"balances": balances}, "", err
		},
	})
}
