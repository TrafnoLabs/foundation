package data

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// Taking back what a request did to a record (forge 77b-2,
// documentation/Records.md › Changed in forge 77b-2): the request's events
// keep the values they replaced, so WalkBack works out the record as it
// was before them, leaving what others changed since, and record.putBack
// commits that.

// PutBackCommand is the command that puts a record back.
const PutBackCommand = "record.putBack"

// PutBack is record.putBack's args.
type PutBack struct {
	Entity string `json:"entity"`
	// Expect is the _seq of the record it was worked out from, 0 for none.
	Expect uint64 `json:"expect,omitempty"`
	// Values are the record's values as they are to be; without Exists
	// there is to be no record.
	Exists bool                       `json:"exists,omitempty"`
	Values map[string]json.RawMessage `json:"values,omitempty"`
	// Made is a deleted record's first making.
	Made *Made `json:"made,omitempty"`
}

// Since is why a request's change to a record cannot be taken back: what
// it did was changed again after it.
type Since struct {
	Field string      // the field, "" for the record as a whole
	Gone  bool        // the record was deleted since
	Event *live.Event // the last event that did it, when it is known
}

// IsSomeone reports whether an event is a person's or an agent's, rather
// than an app's or Axiom's own.
func IsSomeone(e live.Event) bool { return e.UserID != 0 || e.AgentID != 0 }

// WalkBack is a record as it was before a request's events on it, oldest
// first, given how it is now (nil for none) and the events on it since.
// What an app did by itself to a record the request made goes with the
// record; what a person did since refuses, as does any change since to a
// field the request set.
func WalkBack(now Record, events, later []live.Event) (Record, *Since, error) {
	last := func(touches func(live.Event, Change) bool) *live.Event {
		for i := len(later) - 1; i >= 0; i-- {
			var c Change
			_ = json.Unmarshal(later[i].Data, &c)
			if touches(later[i], c) {
				return &later[i]
			}
		}
		return nil
	}
	deleted := func() *Since {
		return &Since{Gone: true, Event: last(func(e live.Event, _ Change) bool { return e.Type == EventDeleted })}
	}
	r := maps.Clone(now)
	for i := len(events) - 1; i >= 0; i-- {
		var c Change
		if err := json.Unmarshal(events[i].Data, &c); err != nil {
			return nil, nil, log.Wrap(err)
		}
		switch events[i].Type {
		case EventCreated:
			if r == nil {
				continue // it is gone already
			}
			if by := last(func(e live.Event, _ Change) bool { return IsSomeone(e) && e.Type != EventRecomputed }); by != nil {
				return nil, &Since{Event: by}, nil
			}
			r = nil
		case EventDeleted:
			if r != nil {
				return nil, &Since{Event: last(func(e live.Event, _ Change) bool { return e.Type == EventCreated })}, nil
			}
			r = Record{}
			for k, v := range c.Old {
				if !records.IsNull(v) {
					r[k] = v
				}
			}
		case EventUpdated, EventConverted:
			if r == nil {
				return nil, deleted(), nil
			}
			for _, f := range slices.Sorted(maps.Keys(c.Values)) {
				if !same(r[f], c.Values[f]) {
					return nil, &Since{Field: f, Event: last(func(_ live.Event, x Change) bool {
						_, set := x.Values[f]
						return set || x.Field == f
					})}, nil
				}
				if records.IsNull(c.Old[f]) {
					delete(r, f)
				} else {
					r[f] = c.Old[f]
				}
			}
		case EventAdded, EventRemoved:
			if r == nil {
				return nil, deleted(), nil
			}
			back := events[i]
			back.Type = map[string]string{EventAdded: EventRemoved, EventRemoved: EventAdded}[back.Type]
			var err error
			seq := r[MetaSeq]
			if r, err = Apply(r, back); err != nil {
				return nil, nil, err
			}
			r[MetaSeq] = seq
		}
	}
	return r, nil, nil
}

// putBackSpec is record.putBack.
func putBackSpec() spec {
	return spec{
		id: PutBackCommand, title: "Put a record back", action: "record.update", internal: true, back: true,
		events:      []string{EventCreated, EventUpdated, EventDeleted},
		description: "Puts a record back as it was before a request: deletes one the request made, makes a deleted one again under its id, or sets the values it changed. Sent when a person takes a request back, and held to what they may do.",
		args: `{"type":"object","properties":{` + entityArg + `,"expect":{"type":"integer","description":"The record's _seq it was worked out from; left out when there is no record"},` +
			`"exists":{"type":"boolean","description":"Whether there is to be a record"},"values":{"type":"object","description":"Field id → the value it is to have"},` +
			`"made":{"type":"object","description":"Who first made a deleted record, and when: {at, by}"}},"required":["entity"]}`,
		example: `{"entity":"task","expect":42,"exists":true,"values":{"title":"Write the plan"}}`,
		decide: func(c *decision) ([]live.NewEvent, []live.Problem) {
			a, problems := decode[PutBack](c.Args)
			if problems != nil {
				return nil, problems
			}
			if a.Expect != c.record.Seq() {
				return nil, []live.Problem{{Code: "record_changed", Path: "target", Message: fmt.Sprintf("the %s changed while this was worked out", c.entity.Name), Fix: "work it out again"}}
			}
			if !a.Exists {
				if c.record == nil {
					return nil, nil
				}
				return []live.NewEvent{{Type: EventDeleted, Data: Change{Old: c.record.Values()}}}, nil
			}
			values, old := map[string]json.RawMessage{}, map[string]json.RawMessage{}
			for _, f := range c.entity.Fields {
				v := a.Values[f.ID]
				if records.IsComputed(f) {
					// A number once given stays the record's
					if f.Type == "autoNumber" && c.record == nil && !records.IsNull(v) {
						values[f.ID] = v
					}
					continue
				}
				if same(v, c.record[f.ID]) {
					if c.record != nil || !f.Required || f.Hidden {
						continue
					}
				}
				if !f.Hidden { // a hidden field keeps what it held
					out, ps := c.value(f.ID, orNull(v), "values."+f.ID)
					if ps != nil {
						problems = append(problems, ps...)
						continue
					}
					v = out
				}
				values[f.ID], old[f.ID] = orNull(v), orNull(c.record[f.ID])
			}
			switch {
			case problems != nil:
				return nil, problems
			case c.record == nil:
				return []live.NewEvent{{Type: EventCreated, Data: Change{Values: values, Made: a.Made}}}, nil
			case len(values) == 0:
				return nil, nil
			}
			return []live.NewEvent{{Type: EventUpdated, Data: Change{Values: values, Old: old}}}, nil
		},
	}
}

// backRules hold a putting back to the permission and the row rule of what
// it does: making, changing or deleting. The files and connections it sets
// are those the record held.
func (c *decision) backRules(events []live.NewEvent) []live.Problem {
	action := "record.update"
	for _, e := range events {
		switch e.Type {
		case EventCreated:
			action = "record.create"
		case EventDeleted:
			action = "record.delete"
		}
	}
	if may := authz.Check(c.Context(), c.Principal, action, records.Resource(c.Principal, c.Target.Type)); !may.Allowed {
		if may.Held != "" {
			return []live.Problem{{Code: authz.HeldCode, Path: "target", Message: may.Held}}
		}
		return []live.Problem{{Code: "forbidden", Path: "target", Message: authz.Refusal(action),
			Fix: fmt.Sprintf("it needs a role holding %s on %s records", action, c.entity.Name)}}
	}
	return c.rules(action, events)
}
