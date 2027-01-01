package mailmove

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/samber/oops"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
)

const source = "mailmove"

// The query and the calls. None is a tool, and none is given to a model or
// a connected program: moving mail away is a person's own press, and the
// names of a person's other tenants are nobody else's.
const (
	Query     = "mailMove.moves"
	CallLook  = "mailMove.look"
	CallStart = "mailMove.start"
	CallStop  = "mailMove.stop"
	// CallRemove takes an account out of Axiom (forge 7t-5)
	CallRemove = "mailMove.remove"
)

// Watching is a process's one watch of the moves.
var Watching = &keywatch.Watch{}

// Shown is a move as its person sees it.
type Shown struct {
	Account string `json:"account"`
	Address string `json:"address"`
	From    string `json:"from"`
	To      string `json:"to,omitempty"` // empty for a removal
	ToName  string `json:"toName"`
	// State is moving, removing, back (being put back), moved, removed,
	// stopped or failed.
	State string `json:"state"`
	// Step is copy, finish or remove while it is moving.
	Step    string    `json:"step,omitempty"`
	Done    int       `json:"done"`
	Total   int       `json:"total"`
	CanStop bool      `json:"canStop,omitempty"`
	Problem string    `json:"problem,omitempty"`
	Ended   time.Time `json:"ended,omitzero"`
}

func (d Deps) shown(ctx context.Context, m Move, names map[uint64]string) Shown {
	s := Shown{Account: m.Account, Address: m.Address, From: strconv.FormatUint(m.From, 10), ToName: names[m.To],
		State: m.Outcome, Done: m.Done, Total: m.Total, CanStop: m.Stoppable(), Problem: m.Problem, Ended: m.Ended}
	if m.To != 0 {
		s.To = strconv.FormatUint(m.To, 10)
	}
	if m.Outcome != "" {
		return s
	}
	switch m.Phase {
	case PhaseUndo:
		s.State = "back"
	case PhasePrepare, PhaseCopy:
		s.State, s.Step = "moving", "copy"
	case PhaseFinish:
		s.State, s.Step = "moving", "finish"
	default:
		s.State, s.Step = "moving", "remove"
	}
	if m.To == 0 && s.State == "moving" {
		s.State, s.Step = "removing", ""
	}
	if m.Cancel {
		s.State, s.Step = "back", ""
	}
	return s
}

// Mine are a person's moves out of and into the tenant they are in.
func Mine(args features.ServiceArgs, d Deps) ([]Shown, error) {
	out := []Shown{}
	ctx, p := args.Context(), args.Principal
	if p.Kind != features.PrincipalUser || p.UserID == 0 || p.Guest || p.WithinTenant || d.JetStream == nil {
		return out, nil
	}
	kv, err := open(ctx, d.JetStream)
	if err != nil {
		return nil, err
	}
	moves, keys, err := all(ctx, d.JetStream, kv, strconv.FormatUint(p.UserID, 10)+"-")
	if err != nil {
		return nil, err
	}
	names := map[uint64]string{}
	if len(keys) > 0 {
		tenants, err := d.Tenants(ctx, p.UserID)
		if err != nil {
			return nil, log.Wrap(err)
		}
		for _, t := range tenants {
			names[t.ID] = t.Name
		}
	}
	for _, k := range keys {
		if m := moves[k]; m.From == p.TenantID || m.To == p.TenantID {
			out = append(out, d.shown(ctx, m, names))
		}
	}
	return out, nil
}

// follow sends a person's moves, and again when one changed, at most twice
// a second.
func follow(f live.Feed, d Deps) error {
	ctx := f.Context()
	var changed <-chan string
	if d.JetStream != nil {
		var err error
		if changed, err = d.Watch.Follow(ctx, func(ctx context.Context) (jetstream.KeyValue, error) { return open(ctx, d.JetStream) }); err != nil {
			return err
		}
	}
	last := ""
	for {
		moves, err := Mine(f.Args(), d)
		if err != nil {
			return err
		}
		v := map[string]any{"moves": moves}
		if raw, _ := json.Marshal(v); string(raw) != last {
			last = string(raw)
			f.Snapshot(v, nil)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// failed is an error as a call's answer, with the status it names.
func failed(c live.CallRun, err error) *features.ServiceResponse {
	if identity.NeedsStep(err) {
		return c.Fail(identity.SecretsStatus(err), err)
	}
	status := http.StatusInternalServerError
	if o, ok := oops.AsOops(err); ok {
		if s, ok := o.Context()["status"].(int); ok {
			status = s
		}
	}
	return c.Fail(uint16(status), err)
}

// Contribute registers the query and the calls.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: Query, Source: source}, Title: "Mail accounts being moved",
		Description: "The caller's own moves of a mail account out of this tenant or into it, the newest first, each for a week after it ended: {moves: [{account, address, from, to, toName, state (moving, removing, back, moved, removed, stopped, failed), step (copy, finish, remove), done, total, canStop, problem, ended}]}. Nobody else's are given.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelNever,
		Run:         func(f live.Feed) error { return follow(f, deps()) },
	})
	call := func(id, title, description string, run func(c live.CallRun, account, to, address string) (any, error)) {
		live.Calls.Register(reg, live.Call{
			Descriptor: extensions.Descriptor{ID: id, Source: source}, Title: title, Description: description, Model: live.ModelNever,
			Run: func(c live.CallRun) *features.ServiceResponse {
				var a struct{ Account, To, Address string }
				if err := json.Unmarshal(c.Args, &a); err != nil || !live.ValidToken(a.Account) {
					return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("%s takes {account}: the mail account's id", id))
				}
				res, err := run(c, a.Account, a.To, a.Address)
				if err != nil {
					return failed(c, err)
				}
				c.Emit("result", res)
				return nil
			},
		})
	}
	ok := map[string]bool{"ok": true}
	call(CallLook, "Look at moving a mail account", "Looks at whether the caller may move the mail account {account} to another of their tenants, and which. Ends with one result event: {address, problem (why it cannot be moved now), tenants: [{id, name, problem (why it cannot go there)}], messages, others (how many other people use it and lose it), alone (Axiom may hold the only copy of its mail), stays (why it cannot be removed now)}.",
		func(c live.CallRun, account, _, _ string) (any, error) {
			return Inspect(c.ServiceArgs, deps(), account)
		})
	call(CallStart, "Move a mail account", "Moves the mail account {account} with everything in it to the caller's tenant {to}, by id, where it is theirs alone; {address} is its address, typed to confirm. It goes on by itself: mailMove.moves tells how far it is. Ends with one result event.",
		func(c live.CallRun, account, to, address string) (any, error) {
			n, _ := strconv.ParseUint(to, 10, 64)
			return ok, Start(c.ServiceArgs, deps(), account, n, address)
		})
	call(CallRemove, "Remove a mail account", "Takes the mail account {account} out of Axiom for good with everything in it, and its connections; the mailbox at the mail service stays as it is. {address} is its address, typed to confirm. mailMove.moves tells how far it is. Ends with one result event.",
		func(c live.CallRun, account, _, address string) (any, error) {
			return ok, Remove(c.ServiceArgs, deps(), account, address)
		})
	call(CallStop, "Stop moving a mail account", "Stops the caller's move of the mail account {account} while it can still be stopped (canStop), and puts everything back. Ends with one result event.",
		func(c live.CallRun, account, _, _ string) (any, error) {
			return ok, Stop(c.ServiceArgs, deps(), account)
		})
}
