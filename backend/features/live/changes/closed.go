package changes

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// For a model outside Axiom (forge 77g-1) a change that touches or reads
// anything closed to AI is neither shown nor made: its commands are decided
// seeing everything, what is closed is noted, and the whole is refused.

// deciding is args for a call whose answer goes to a model; any other's are
// themselves. held tells what the call may not answer because of what it
// read.
func deciding(args features.ServiceArgs) (features.ServiceArgs, func() *features.ServiceResponse) {
	if !dataclass.IsForModel(args.Context()) {
		return args, func() *features.ServiceResponse { return nil }
	}
	ctx, h := dataclass.With(dataclass.Deciding(args.Context()))
	args.Ctx = ctx
	return args, func() *features.ServiceResponse {
		if h.Set().Has(dataclass.Closed) {
			return live.ClosedToAI(args)
		}
		return nil
	}
}

// noteOps notes the records the ops name that are closed to AI, before any
// is decided, since a refusal may say something of what it is about.
func noteOps(args features.ServiceArgs, deps Deps, list []live.Op) bool {
	if !dataclass.IsForModel(args.Context()) {
		return false
	}
	var refs []data.Ref
	for _, o := range list {
		cmd, ok := deps.Bus.CommandFor(args, o.Command)
		if !ok || cmd.Area != live.AreaRecords || o.Target == "" {
			continue
		}
		typ := cmd.TargetType
		if cmd.TypeOf != nil {
			typ, _ = cmd.TypeOf(o.Args)
		}
		if cmd.TypeFor != nil {
			typ = cmd.TypeFor(args.Principal)
		}
		refs = append(refs, data.Ref{Entity: typ, ID: o.Target})
	}
	return noteRefs(args, deps, refs)
}

func noteRefs(args features.ServiceArgs, deps Deps, refs []data.Ref) bool {
	if len(refs) == 0 {
		return false
	}
	for _, closed := range data.ClosedRefs(args, deps.Records, refs) {
		if closed {
			dataclass.Note(args.Context(), dataclass.Closed)
			return true
		}
	}
	return false
}

// notePlan notes the records a plan changes that are closed to AI, before
// it or after, and tells whether anything it read or changes is.
func notePlan(args features.ServiceArgs, deps Deps, p bus.Plan) bool {
	if !dataclass.IsForModel(args.Context()) {
		return false
	}
	for _, c := range p.Changed {
		if c.Projector != data.Projector || strings.HasPrefix(c.Target.Type, "_") {
			continue
		}
		var rows []data.Record
		for _, v := range []json.RawMessage{c.Before, c.After} {
			var r data.Record
			if json.Unmarshal(v, &r) == nil && r != nil {
				rows = append(rows, r)
			}
		}
		data.NoteRead(args, deps.Records, c.Target.Type, rows)
	}
	return dataclass.Held(args.Context()).Has(dataclass.Closed)
}

// touchesClosed tells whether an applied change touched a record that is
// closed to AI, as it is now or as the change's own events have it.
func touchesClosed(args features.ServiceArgs, deps Deps, r record) (bool, error) {
	if !dataclass.IsForModel(args.Context()) || r.Mark.Area != live.AreaRecords {
		return false, nil
	}
	events, err := deps.Bus.Commit(args.Context(), args.Principal.TenantID, r.Mark.Area, r.Seq)
	if err != nil {
		return false, err
	}
	probe := args
	ctx, h := dataclass.With(args.Context())
	probe.Ctx = ctx
	var refs []data.Ref
	for _, e := range events {
		if strings.HasPrefix(e.Target.Type, "_") {
			continue // a counter
		}
		refs = append(refs, data.Ref{Entity: e.Target.Type, ID: e.Target.ID})
		var c data.Change
		_ = json.Unmarshal(e.Data, &c)
		for _, v := range []map[string]json.RawMessage{c.Old, c.Values} {
			if _, said := v[data.VolumeField]; said || v[data.ClosedField] != nil {
				data.NoteRead(probe, deps.Records, e.Target.Type, []data.Record{v})
			}
		}
	}
	return noteRefs(probe, deps, refs) || h.Set().Has(dataclass.Closed), nil
}

// noteChange notes that a change of the caller's touched what is closed.
func noteChange(args features.ServiceArgs, deps Deps, r record) *features.ServiceResponse {
	closed, err := touchesClosed(args, deps, r)
	if err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrapf(err, "cannot read what the change touched"))
	}
	if closed {
		dataclass.Note(args.Context(), dataclass.Closed)
		return live.ClosedToAI(args)
	}
	return nil
}
