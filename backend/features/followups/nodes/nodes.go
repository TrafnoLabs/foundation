// Package followupsnodes contributes the nodes of the Follow-ups app (forge
// 61a): Change follow-up steps, which every command that changes a template
// or a plan asks, and Keep follow-up plan, which works out what a plan does
// next. Both are pure.
package followupsnodes

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/SgtFlame/foundation/backend/features/calendar/when"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/followups"
)

const source = "followups"

// The nodes' ids.
const (
	StepsID = "followups.steps"
	KeepID  = "followups.keep"
)

// Contribute registers the nodes.
func Contribute(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: StepsID, Source: source, Order: 497}, Title: "Change follow-up steps", Category: "Data",
		Description: "One change to the steps of a follow-up template, or of a person's plan: copied from another, one added, changed, moved or removed, and in a plan skipped, passed because the work got there, set back to the template's, gone back to, or answered with how it went, and the plan paused, resumed or stopped. Gives the record's fields as they are then, or in words why it cannot be done, such as a step that is over. Reads and writes nothing.",
		Example:     "Change follow-up steps of the plan a command is sent to with {op: \"skip\", step}, and update the plan with the fields",
		Examples:    cognition.ConfigExample(StepsID, `{"of":"plan"}`),
		Tags:        []string{"follow-up", "plan", "template", "steps", "crm"},
		Sample:      cognition.Values{"set": map[string]any{"steps": []any{}}, "problem": ""},
		Config:      json.RawMessage(`{"type":"object","properties":{"of":{"type":"string","enum":["template","plan"],"title":"Of","description":"Whether the steps are a template's or a person's plan's"}},"required":["of"]}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "record", Name: "Record", Type: "json", Optional: true, Description: "The template or plan as it is; empty for a new one"},
				{ID: "change", Name: "Change", Type: "json", Description: "{op: copy, add, update, move, remove, skip, pass, reset, goBack, outcome, owner, pause, resume or stop; step (its id); set (the step's fields: kind, title, message, text, channel, who, after, unit, stage, always, from); after (the step to put it after, \"\" for first); steps (those to copy, or the template's for reset); why; outcome (happy, notYet, noAnswer); fields (of the plan that changed, for owner, watch when it follows other work); id (for a new step); now; by}"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("set", "Set", "json", "The record's fields as they are after the change: steps, and of a plan status, why, outcome, current, endedAt, dropped and ticked"),
				cognition.DataPin("problem", "Problem", "string", "Why it cannot be done; empty when it can"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Of string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			o, err := edit(in["record"], in["change"], c.Of == "plan")
			if err != nil {
				return cognition.Values{"set": map[string]any{}, "problem": err.Error()}, "", nil
			}
			set, err := plain[map[string]any](o.Fields(c.Of == "plan"))
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"set": set, "problem": ""}, "", nil
		},
	})
	in := func(id, name, description string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: "json", Optional: true, Description: description}
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: KeepID, Source: source, Order: 498}, Title: "Keep follow-up plan", Category: "Data",
		Description: "Works out what brings a person's follow-up plan in step with its follow-ups in the CRM and with the clock: a step whose follow-up is ticked off is done, the next one begins with a follow-up of its own, a wait that has passed is over, one for the work it follows is over once the work got there and reminds when that takes too long, a message the work has overtaken is skipped, and a follow-up no step wants any more is taken away. It goes by how things are, so asking twice changes nothing more. Reads and writes nothing itself.",
		Example:     "Keep follow-up plan with the plan, its follow-ups and the time, then write what it gives in one commit",
		Tags:        []string{"follow-up", "plan", "steps", "crm", "due"},
		Sample:      cognition.Values{"set": map[string]any{}, "writes": []any{}, "wake": "", "changed": false},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "plan", Name: "Plan", Type: "json", Description: "The plan's record, with its steps"},
				in("followUps", "Follow-ups", "The CRM activities its steps, dropped and ticked name, as they are now"),
				in("profiles", "Profiles", "The People app's profiles of whoever does its steps, for their zone and working hours"),
				in("away", "Away", "The times they are away: [{user, start, end}]"),
				in("holidays", "Holidays", "The holidays nobody works on"),
				in("work", "Work", "The task or ticket it follows as it is now: {entity: taskItem or supTicket, category (of the task's status: todo, doing or done), record (null when it was deleted)}; null when it follows none, or its app is not there"),
				in("values", "Values", "What fills the fields of its texts: {firstName, name, company, about, me}"),
				{ID: "now", Name: "Now", Type: "string", Description: "The time now"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("set", "Set", "json", "The plan's fields that change; empty when it is in step"),
				cognition.DataPin("writes", "Writes", "json", "The follow-ups to make, change and take away, as Write records takes them"),
				cognition.DataPin("wake", "Wake", "string", "When to look at it again; empty when only a person moves it on"),
				cognition.DataPin("changed", "Changed", "bool", "Whether there is anything to write"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var (
				p      followups.Plan
				a      followups.Around
				values map[string]any
				work   *followups.Watched
				now    string
			)
			for _, read := range []struct {
				pin  string
				into any
			}{{"plan", &p}, {"followUps", &a.FollowUps}, {"profiles", &a.Profiles}, {"away", &a.Away}, {"holidays", &a.Holidays}, {"work", &work}, {"values", &values}, {"now", &now}} {
				if err := decode(in[read.pin], read.into); err != nil {
					return nil, "", fmt.Errorf("%s: %w", read.pin, err)
				}
			}
			var err error
			if a.Now, err = when.ParseInstant(now); err != nil {
				return nil, "", err
			}
			a.Values = make(map[string]string, len(values))
			for k, v := range values {
				if v != nil {
					a.Values[k] = fmt.Sprint(v)
				}
			}
			if work != nil && work.Entity != "" {
				got := work.Work()
				a.Work = &got
			}
			k, err := followups.Keep(p, a)
			if err != nil {
				return nil, "", err
			}
			set, err := plain[map[string]any](k.Set)
			if err != nil {
				return nil, "", err
			}
			writes, err := plain[[]any](k.Writes)
			if err != nil {
				return nil, "", err
			}
			if writes == nil {
				writes = []any{}
			}
			wake := ""
			if !k.Wake.IsZero() {
				wake = k.Wake.UTC().Format(time.RFC3339)
			}
			return cognition.Values{"set": set, "writes": writes, "wake": wake, "changed": len(set)+len(writes) > 0}, "", nil
		},
	})
}

func edit(record, change any, plan bool) (followups.Of, error) {
	var (
		o followups.Of
		c followups.Change
	)
	if err := decode(record, &o); err != nil {
		return o, errors.New("its steps cannot be read")
	}
	if err := decode(change, &c); err != nil {
		return o, errors.New("a part of the change is not what it should be: a time is a whole number, and the rest is text")
	}
	return followups.Edit(o, c, plan)
}

func decode(v, into any) error {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

func plain[T any](v any) (T, error) {
	var out T
	raw, err := json.Marshal(v)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(raw, &out)
}
