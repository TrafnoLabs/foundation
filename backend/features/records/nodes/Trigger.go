package recordsnodes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// OnChanged is On record changed, the records' trigger event (forge 07a).
const OnChanged = "records.onChanged"

type onChangedConfig struct {
	Entity string   `json:"entity"`
	Events []string `json:"events,omitempty"`
	// OwnChanges starts it on the app's own changes too (forge 07i)
	OwnChanges bool `json:"ownChanges,omitempty"`
	// InWorkspace runs it in the workspace its person was in (forge 16e-4)
	InWorkspace bool `json:"inWorkspace,omitempty"`
}

// changeEvents are the record events each change On record changed names
// starts on: a list-like field's items added or removed are an update.
// Conversions and recomputed values are the system's, not changes.
var changeEvents = map[string][]string{
	"created": {data.EventCreated},
	"updated": {data.EventUpdated, data.EventAdded, data.EventRemoved},
	"deleted": {data.EventDeleted},
}

// changeOf is the change a record event is.
func changeOf(event string) string {
	for change, events := range changeEvents {
		if slices.Contains(events, event) {
			return change
		}
	}
	return event
}

// contributeTrigger registers On record changed as a trigger event: a
// trigger starts on each create, update or delete of the entity type's
// records, and only on a type its app may read.
func contributeTrigger(reg *extensions.Registry, deps func() data.Deps) {
	livenodes.TriggerEvents.Register(reg, livenodes.TriggerEvent{
		Descriptor: extensions.Descriptor{ID: OnChanged, Source: source},
		Subjects: func(args features.ServiceArgs, _ string, config json.RawMessage) (live.Area, []string, error) {
			var c onChangedConfig
			if err := json.Unmarshal(config, &c); err != nil {
				return "", nil, fmt.Errorf("On record changed's config cannot be read: %v", err)
			}
			if !live.ValidToken(c.Entity) || c.Entity[0] == '_' {
				return "", nil, fmt.Errorf("On record changed needs an entity type, not %q", c.Entity)
			}
			resource := records.Resource(args.Principal, c.Entity)
			if err := authz.Check(args.Context(), args.Principal, "record.read", resource).Err("record.read", resource); err != nil {
				return "", nil, fmt.Errorf("the app may not read the records of %s, so a trigger cannot start on them", c.Entity)
			}
			changes := c.Events
			if len(changes) == 0 {
				changes = []string{"created", "updated", "deleted"}
			}
			var events []string
			for _, ch := range changes {
				evs, ok := changeEvents[ch]
				if !ok {
					return "", nil, fmt.Errorf("%q is not a change: created, updated or deleted", ch)
				}
				events = append(events, evs...)
			}
			return live.AreaRecords, livenodes.EventSubjects(args.Principal.TenantID, live.AreaRecords, c.Entity, events), nil
		},
		Own: func(config json.RawMessage) bool {
			var c onChangedConfig
			_ = json.Unmarshal(config, &c)
			return c.OwnChanges
		},
		InWorkspace: func(config json.RawMessage) bool {
			var c onChangedConfig
			_ = json.Unmarshal(config, &c)
			return c.InWorkspace
		},
		// The record as the job's principal reads it when the job runs, once
		// the projection holds the change:
		// nothing once deleted or when its read rule hides it, which then hides
		// what the change set and replaced too (forge 73a-1)
		Inputs: func(args features.ServiceArgs, config json.RawMessage, e live.Event) (cognition.Values, error) {
			var c onChangedConfig
			_ = json.Unmarshal(config, &c)
			var change struct {
				Old    json.RawMessage `json:"old"`
				Values json.RawMessage `json:"values"`
			}
			_ = json.Unmarshal(e.Data, &change)
			var old, values map[string]any
			if len(change.Old) > 0 {
				old, _ = exactRecord(change.Old)
			}
			if len(change.Values) > 0 {
				values, _ = exactRecord(change.Values)
			}
			by := ""
			if e.UserID != 0 {
				by = strconv.FormatUint(e.UserID, 10)
			}
			out := cognition.Values{"event": changeOf(e.Type), "old": old, "values": values, "by": by, "record": nil, "id": e.Target.ID, "seq": strconv.FormatUint(e.Seq, 10)}
			// What the change says is noted as the record's own is, whose
			// Volume the change need not name (forge 77g-1)
			for _, raw := range []json.RawMessage{change.Old, change.Values} {
				r := data.Record{}
				if json.Unmarshal(raw, &r) == nil && r != nil {
					r[data.MetaID], _ = json.Marshal(e.Target.ID)
					data.NoteRead(args, deps(), e.Target.Type, []data.Record{r})
				}
			}
			if e.Type == data.EventDeleted {
				if !mayKnow(args, deps(), e) {
					out["old"], out["values"] = nil, nil
				}
				return out, nil
			}
			// The job may start before the projector folds its event: settle
			// first, or the record read is older than the change (forge 07i)
			d := deps()
			if d.Projections != nil {
				if err := d.Projections.Settle(args.Context(), args.Principal.TenantID, data.Projector); err != nil {
					return nil, err
				}
			}
			r, _, err := data.Get(args, d, e.Target.Type, e.Target.ID)
			if err != nil {
				return nil, err
			}
			if r != nil {
				raw, _ := json.Marshal(r)
				out["record"], _ = exactRecord(raw)
			} else if !mayKnow(args, d, e) {
				out["old"], out["values"] = nil, nil
			}
			return out, nil
		},
	})
}

// mayKnow tells whether a trigger's app may be told what a change to a
// record it cannot read set and replaced (forge 73a-1): what the type's
// rules hide is not to be learned from its changes. A record that is gone
// is judged as it was when it was deleted.
func mayKnow(args features.ServiceArgs, d data.Deps, e live.Event) bool {
	if d.Projections == nil {
		return true
	}
	ctx, tenant := args.Context(), args.Principal.TenantID
	typ, problems := data.Entity(args, d.Projections, e.Target.Type)
	if problems != nil {
		return false
	}
	rule, _ := typ.RuleFor(ctx, args.Principal, "read")
	if rule == nil {
		return true
	}
	last := e
	if e.Type != data.EventDeleted {
		v, ok, err := d.Projections.Get(ctx, tenant, data.Projector, data.Key(e.Target.Type, e.Target.ID))
		if err != nil || ok && v.Value != nil {
			return false // it is there, and hidden
		}
		if err := d.Projections.History(ctx, tenant, e.Target, func(ev live.Event) bool { last = ev; return true }); err != nil {
			return false
		}
	}
	var change data.Change
	if last.Type != data.EventDeleted || json.Unmarshal(last.Data, &change) != nil {
		return false
	}
	return records.Allows(rule, change.Old, args.Principal)
}

// exactRecord decodes a record keeping whole numbers past 2^53 (user ids in
// _createdBy and _updatedBy) exact, as text, since a float64 would change
// their last digits and string(record._createdBy) would name someone else
// (forge 26k-1); other numbers are float64, as before.
func exactRecord(raw json.RawMessage) (map[string]any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var rec map[string]any
	if err := d.Decode(&rec); err != nil || rec == nil {
		return nil, err
	}
	return exactValue(rec).(map[string]any), nil
}

func exactValue(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil && (i > 1<<53 || i < -(1<<53)) {
			return t.String()
		}
		f, _ := t.Float64()
		return f
	case map[string]any:
		for k, x := range t {
			t[k] = exactValue(x)
		}
		return t
	case []any:
		for i, x := range t {
			t[i] = exactValue(x)
		}
		return t
	}
	return v
}
