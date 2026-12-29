package live

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/samber/oops"
)

// Query is one named read. Its Descriptor's ID is the query, e.g.
// "counter.value". Every query is a subscription: Run sends a snapshot,
// then changes, until the feed's context ends.
type Query struct {
	extensions.Descriptor
	Title       string
	Description string          // for a model: what it returns
	Params      json.RawMessage // the parameters' JSON Schema, an object; empty takes none
	Examples    []json.RawMessage
	// Action is the authz action it needs, e.g. "counter.read", checked on
	// Resource (the principal's tenant when nil) when the subscription
	// opens and again when grants change.
	Action   string
	Resource func(p features.Principal, params json.RawMessage) string
	// Guests may subscribe to it (forge 68d-1), as Command.Guests.
	Guests bool
	// Tenantless runs it for a guest with no tenant (forge 68d-2): a guest's
	// subscription that names no tenant runs as their guest session, which
	// only such a query accepts (guest.home, across their tenants).
	Tenantless bool
	// Model is whether a connected program's model may be given its answer
	// (forge 77g-1).
	Model ModelUse
	// Direct is a query only a person's own live connection opens (forge
	// 79c-1): never a page, a graph, a tool or another query, which run as
	// whoever uses them, so that an application's author could have a
	// visitor's answer kept. For what joins a person's tenants (myday.mine).
	Direct bool
	// Run feeds the subscription until f.Context() ends; it returns early
	// only on failure.
	Run func(f Feed) error
}

// Feed is one open subscription, as its query sees it.
type Feed interface {
	Args() features.ServiceArgs // the subscriber's, with the subscription's context
	Context() context.Context
	Params() json.RawMessage
	Store() Store
	// Snapshot sends the whole result at pos; it may be sent again
	// (after a gap, or when a query re-runs).
	Snapshot(data any, pos Position)
	// Change sends one change at pos.
	Change(delta Delta, pos Position)
}

// Delta is one change to a query's result. Op is "replace" (Value is the
// whole result), "upsert" (Value at Key) or "remove" (Key), or "reached"
// (nothing changed, but the subscription has reached the change's
// position, so a client waiting for its own write knows it is applied).
//
// With List, the change is to the ordered list at that key of the result,
// an object, and Key names the item: "insert" (Value at Index), "update"
// (Value at From), "move" (the item at From taken out, and Value put at
// Index) or "remove" (the item at From). The indexes are the list's as the
// changes before it left it.
type Delta struct {
	Op    string          `json:"op"`
	Key   string          `json:"key,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
	List  string          `json:"list,omitempty"`
	Index *int            `json:"index,omitempty"`
	From  *int            `json:"from,omitempty"`
}

// Reached is the change that changes nothing (Delta's "reached").
var Reached = Delta{Op: "reached"}

// ValueOf is a query's Run over one projected key: the value, or Empty
// while there is none, then its replacements.
func ValueOf(projector string, key func(f Feed) (string, error), empty json.RawMessage) func(Feed) error {
	return func(f Feed) error {
		k, err := key(f)
		if err != nil {
			return err
		}
		entries, err := f.Store().Watch(f.Context(), f.Args().Principal.TenantID, projector, k)
		if err != nil {
			return err
		}
		initial := true
		pos := Position{}
		var value json.RawMessage = empty
		for e := range entries {
			if e == nil {
				initial = false
				f.Snapshot(value, pos)
				continue
			}
			value = e.Value.Value
			if e.Deleted {
				value = empty
			}
			pos = pos.Merge(e.Value.Position())
			if !initial {
				f.Change(Delta{Op: "replace", Value: value}, pos)
			}
		}
		return nil
	}
}

// ListOf is a query's Run over the keys matching a pattern: a map from key
// to value, then upserts and removals.
func ListOf(projector string, pattern func(f Feed) (string, error)) func(Feed) error {
	return func(f Feed) error {
		p, err := pattern(f)
		if err != nil {
			return err
		}
		entries, err := f.Store().Watch(f.Context(), f.Args().Principal.TenantID, projector, p)
		if err != nil {
			return err
		}
		initial := map[string]json.RawMessage{}
		pos := Position{}
		started := false
		for e := range entries {
			if e == nil {
				started = true
				f.Snapshot(initial, pos)
				continue
			}
			pos = pos.Merge(e.Value.Position())
			switch {
			case !started && !e.Deleted:
				initial[e.Key] = e.Value.Value
			case !started:
				delete(initial, e.Key)
			case e.Deleted:
				f.Change(Delta{Op: "remove", Key: e.Key}, pos)
			default:
				f.Change(Delta{Op: "upsert", Key: e.Key, Value: e.Value.Value}, pos)
			}
		}
		return nil
	}
}

// Apply applies one change to a query's result held as decoded JSON (maps,
// slices and values), as a subscriber that keeps the result does, and
// returns the new result; data itself is left as it was.
func Apply(data any, d Delta) any {
	var value any
	if d.Value != nil {
		_ = json.Unmarshal(d.Value, &value)
	}
	if d.List != "" {
		m, _ := data.(map[string]any)
		if m == nil {
			return data
		}
		// Copied, never changed in place: a caller may hold the old data
		// (a UI session's rendered props share it)
		m = maps.Clone(m)
		list, _ := m[d.List].([]any)
		list = slices.Clone(list)
		at := func(p *int) int {
			if p == nil {
				return -1
			}
			return *p
		}
		from, to := at(d.From), at(d.Index)
		switch d.Op {
		case "insert":
			if to >= 0 && to <= len(list) {
				list = append(list[:to], append([]any{value}, list[to:]...)...)
			}
		case "update":
			if from >= 0 && from < len(list) {
				list[from] = value
			}
		case "move":
			if from >= 0 && from < len(list) {
				list = append(list[:from], list[from+1:]...)
				if to >= 0 && to <= len(list) {
					list = append(list[:to], append([]any{value}, list[to:]...)...)
				}
			}
		case "remove":
			if from >= 0 && from < len(list) {
				list = append(list[:from], list[from+1:]...)
			}
		}
		m[d.List] = list
		return m
	}
	switch d.Op {
	case "replace":
		return value
	case "upsert", "insert", "update":
		m, ok := data.(map[string]any)
		if !ok {
			m = map[string]any{}
		}
		m = maps.Clone(m)
		m[d.Key] = value
		return m
	case "remove":
		if m, ok := data.(map[string]any); ok {
			m = maps.Clone(m)
			delete(m, d.Key)
			return m
		}
	}
	return data
}

// StatusOf is the status a query that ended with err fails with: a
// refusal is an answer to whoever asked (403), so nobody is alerted as if
// the server had failed (forge 099-043), and so is a filter that cannot be
// (400); anything else is the server's (500).
func StatusOf(err error) uint16 {
	if o, ok := oops.AsOops(err); ok {
		switch o.Code() {
		case "access_denied", "forbidden", "not_for_guests", "not_a_guest":
			return http.StatusForbidden
		case "bad_filter": // the question is wrong, and its text says how
			return http.StatusBadRequest
		}
	}
	return http.StatusInternalServerError
}

// NotForGuests refuses a guest what is not marked for guests (forge
// 68d-1), before authz runs.
func NotForGuests(args features.ServiceArgs, what string) *features.ServiceResponse {
	return args.Fail(http.StatusForbidden, Log.Code("not_for_guests").Public("guests cannot use "+what).Errorf("%s is not marked for guests", what))
}

// ModelUse is whether a query's or call's answer may go to a model outside
// Axiom, such as a program's that a person connected (forge 77g-1). Every
// query says; one that says nothing is refused.
type ModelUse string

const (
	// ModelMay: what is closed to AI is left out of it, or noted by what
	// reads it (dataclass.Note), which refuses the whole answer. Reading
	// records through records/data and Volumes through volumeservice does
	// either; what reads by another way sees to it itself.
	ModelMay ModelUse = "may"
	// ModelNever: it is a person's alone, or cannot tell what is closed.
	ModelNever ModelUse = "never"
)

// CodeClosedToAI is the code of an answer refused since something in it is
// closed to AI.
const CodeClosedToAI = "closed_to_ai"

// NotForModels refuses a model what is not marked for models.
func NotForModels(args features.ServiceArgs, what string) *features.ServiceResponse {
	return args.Fail(http.StatusForbidden, Log.Code("not_for_models").Public("connected programs cannot use "+what).Errorf("%s is not marked for models", what))
}

// ClosedToAI refuses a model an answer with something closed to AI in it.
func ClosedToAI(args features.ServiceArgs) *features.ServiceResponse {
	return args.Fail(http.StatusForbidden, Log.Code(CodeClosedToAI).Errorf("%s", dataclass.ErrClosed.Error()))
}

// NeedsTenant refuses a guest's subscription that names no tenant to a
// query that is not Tenantless (forge 68d-2).
func NeedsTenant(args features.ServiceArgs, what string) *features.ServiceResponse {
	return args.Fail(http.StatusForbidden, Log.Code("not_a_guest").Public("name the tenant for "+what).Errorf("%s needs a tenant", what))
}
