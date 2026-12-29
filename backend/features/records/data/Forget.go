package data

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// Forgetting records (forge 88k-9b, documentation/Records.md › Changed in
// forge 88k-9): what was a person's own is deleted when their account is,
// whatever the type's rules say, and its events leave the stream. Apps'
// triggers do not start on it, so that nothing is taken away outside, such
// as from the person's own calendar at another service.

// ForgetCommand deletes a record that is being forgotten.
const ForgetCommand = live.ForgetCommand

// forgetSpec is record.forget.
func forgetSpec() spec {
	return spec{
		id: ForgetCommand, title: "Forget a record", action: "record.delete", internal: true, events: []string{EventDeleted},
		description: "Deletes a record that is being removed for good, whatever its type's rules, without starting an app's triggers. The server alone sends it, for somebody who deleted their account.",
		args:        `{"type":"object","properties":{` + entityArg + `},"required":["entity"]}`,
		example:     `{"entity":"peopleProfile"}`,
		decide: func(c *decision) ([]live.NewEvent, []live.Problem) {
			return []live.NewEvent{{Type: EventDeleted, Data: Change{Old: c.record.Values()}}}, nil
		},
	}
}

// follows is how long everything that follows the records is waited for
// before their events go.
const follows = 30 * time.Second

// Forget deletes records of a type for good: the records themselves, what
// the search and the large tables hold of them, and every event. Those
// deleted before go the same way. It may run again, in any process.
func Forget(ctx context.Context, d Deps, tenant uint64, entity string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
	body, _ := json.Marshal(map[string]string{"entity": entity})
	for _, id := range ids {
		v, there, err := d.Projections.Get(ctx, tenant, Projector, live.Target{Area: live.AreaRecords, Type: entity, ID: id}.Key())
		if err != nil {
			return err
		}
		if !there || v.Value == nil {
			continue
		}
		res := d.Bus.Execute(bus.Request{ServiceArgs: args, ID: "forget-" + strconv.FormatUint(features.NewTSID(), 10), Type: ForgetCommand, Target: id, Args: body, Actor: "removal"})
		if res.Common.Code >= 300 && len(res.Problems) == 0 {
			return log.Code("not_forgotten").Errorf("cannot delete %s %s: %s", entity, id, res.Common.Message)
		}
	}
	waited, cancel := context.WithTimeout(ctx, follows)
	defer cancel()
	if err := d.Projections.Passed(waited, tenant, live.AreaRecords); err != nil {
		return err
	}
	return d.Projections.EraseTargets(ctx, tenant, Projector, entity, ids, false)
}

// EveryRecord gives every record of a type in a tenant, and each deleted one
// whose events are still there, as it was.
func EveryRecord(ctx context.Context, d Deps, tenant uint64, entity string, fn func(id string, r Record) error) error {
	in, cancel := context.WithCancel(ctx)
	defer cancel()
	entries, err := d.Projections.Watch(in, tenant, Projector, entity+".*")
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	ended := false
	for e := range entries {
		if e == nil {
			ended = true
			break
		}
		var r Record
		if e.Deleted || json.Unmarshal(e.Value.Value, &r) != nil || r == nil {
			continue
		}
		var id string
		_ = json.Unmarshal(r[MetaID], &id)
		seen[id] = true
		if err := fn(id, r); err != nil {
			return err
		}
	}
	if !ended {
		return log.Code("records_cut_off").Errorf("the records of %s ended before the last", entity)
	}
	return d.Projections.Known(ctx, tenant, live.AreaRecords, entity, EventDeleted, func(id string, last live.Event) error {
		if seen[id] {
			return nil
		}
		var c Change
		if json.Unmarshal(last.Data, &c) != nil {
			return nil
		}
		r := Record(c.Old)
		if r == nil {
			r = Record{}
		}
		return fn(id, r)
	})
}
