package recordsnodes

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// maxWrites is the most records one Write records makes, and the most ranks
// one Rank between gives.
const maxWrites = 500

// deciding is the command a write node runs in, and the decision its writes
// are part of; an error elsewhere than in a command graph.
func deciding(x *cognition.Exec, title, command string) (*livenodes.CommandHost, live.Decision, error) {
	h, ok := x.Host.(*livenodes.CommandHost)
	if !ok {
		return nil, live.Decision{}, fmt.Errorf("%s runs only in a command graph; elsewhere, send %s with Send command", title, command)
	}
	if h.Decision != nil {
		return h, *h.Decision, nil
	}
	return h, live.Decision{ServiceArgs: x.ServiceArgs}, nil
}

// contributeWriteMany registers Write records, for a command that changes
// more records than a loop of single writes may (a command graph runs at
// most 200 nodes).
func contributeWriteMany(reg *extensions.Registry, deps func() data.Deps) {
	node(reg, 646, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "records.writeMany"}, Title: "Write records", Kinds: []string{livenodes.KindCommand},
		Description: "Creates, changes and deletes many records of one entity type in one node, in the order given, where a loop of Create record would run too many nodes. Each is checked as record.create, record.update or record.delete is; the first one refused refuses the command. With Existing set to skip, a create whose id already has a record is passed over, so a list sent twice, or one that overlaps another, makes each record once. Their events commit with the command's. A write worked out from a record a query gave, such as a count one less than it was, says so with expect, that record's _seq: if it changed since, the command is refused with record_changed and may be sent again.",
		Example:     "Write records ideaPlace with a create for each idea sorted onto a shelf",
		Examples:    cognition.ConfigExample("records.writeMany", `{"entity":"task"}`),
		Tags:        []string{"bulk", "batch", "many", "create", "update", "delete"},
		Config:      json.RawMessage(`{"type":"object","properties":{` + entityConfig + `,"existing":{"type":"string","enum":["refuse","skip"],"title":"Existing","description":"What to do with a create whose record exists: refuse the command, or skip that create"}},"required":["entity"]}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				{ID: "writes", Name: "Writes", Type: cognition.Any, Description: "The writes, a list of at most 500: {id?, values} creates a record, {id, set, expect?} changes one, {id, place, expect?} changes one as set does and may give its position too, a rank from Rank between, to put many in another column in one commit, {id, delete: true, expect?} deletes one"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("ids", "IDs", "json", "The records' ids, in the same order"), cognition.DataPin("made", "Made", "json", "The ids of the records created, without those skipped")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Entity, Existing string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			h, d, err := deciding(x, "Write records", "record.create")
			if err != nil {
				return nil, "", err
			}
			var writes []struct {
				ID     string
				Values map[string]any
				Set    map[string]any
				Place  map[string]any
				Delete bool
				Expect uint64
			}
			raw, _ := json.Marshal(in["writes"])
			if err := json.Unmarshal(raw, &writes); err != nil {
				return nil, "", fmt.Errorf("the writes are not a list of {id?, values}, {id, set}, {id, place} or {id, delete: true}: %v", err)
			}
			if len(writes) > maxWrites {
				return nil, "", fmt.Errorf("at most %d records are written at a time, not %d", maxWrites, len(writes))
			}
			dd, ids, made := deps().For(x.ServiceArgs), make([]any, 0, len(writes)), []any{}
			for i, w := range writes {
				command, args := "", map[string]any{"entity": c.Entity}
				given := 0
				for _, there := range []bool{w.Values != nil, w.Set != nil, w.Place != nil, w.Delete} {
					if there {
						given++
					}
				}
				switch {
				case given != 1:
					return nil, "", fmt.Errorf("write %d needs one of values, set, place and delete", i+1)
				case w.Values != nil:
					command, args["values"] = "record.create", w.Values
					if c.Existing == "skip" && w.ID != "" {
						there, err := data.GetFor(d, dd, c.Entity, w.ID)
						if err != nil {
							return nil, "", err
						}
						if there != nil {
							ids = append(ids, w.ID)
							continue
						}
					}
				case w.Set != nil:
					command, args["set"] = "record.update", w.Set
				case w.Place != nil:
					command, args["set"] = data.Place, w.Place
				default:
					command = "record.delete"
				}
				if w.Expect != 0 && command != "record.create" {
					args["expect"] = w.Expect
				}
				raw, _ := json.Marshal(args)
				events, id, problems := data.Write(d, dd, command, w.ID, raw)
				if problems != nil {
					h.Problems = append(h.Problems, problems...)
					return nil, "", nil
				}
				h.Events = append(h.Events, events...)
				ids = append(ids, id)
				if command == "record.create" {
					made = append(made, id)
				}
			}
			return cognition.Values{"ids": ids, "made": made}, cognition.Then, nil
		},
	})
}
