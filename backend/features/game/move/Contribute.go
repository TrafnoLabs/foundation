package gamemove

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

const source = "gamemove"

// The query and the calls. None is a tool, and none is given to a model or
// a connected program: moving games away is a person's own press, and the
// names of a person's other tenants are nobody else's.
const (
	Query     = "gameMove.moves"
	CallLook  = "gameMove.look"
	CallStart = "gameMove.start"
	CallStop  = "gameMove.stop"
)

// maxGames is how many go in one move at most.
const maxGames = 50

// Watching is a process's one watch of the moves.
var Watching = &keywatch.Watch{}

// Shown is a move as its person sees it.
type Shown struct {
	ID     string  `json:"id"`
	Games  []Named `json:"games"`
	From   string  `json:"from"`
	To     string  `json:"to"`
	ToName string  `json:"toName"`
	// State is moving, back (being put back), moved, stopped or failed.
	State string `json:"state"`
	// Step is copy, finish or remove while it is moving.
	Step    string    `json:"step,omitempty"`
	Done    int       `json:"done"`
	Total   int       `json:"total"`
	CanStop bool      `json:"canStop,omitempty"`
	Problem string    `json:"problem,omitempty"`
	Ended   time.Time `json:"ended,omitzero"`
}

func (m Move) shown(names map[uint64]string) Shown {
	s := Shown{ID: m.ID, Games: m.Games, From: strconv.FormatUint(m.From, 10), To: strconv.FormatUint(m.To, 10), ToName: names[m.To],
		State: m.Outcome, Done: m.Done, Total: m.Total, CanStop: m.Stoppable(), Problem: m.Problem, Ended: m.Ended}
	switch {
	case m.Outcome != "":
	case m.Cancel || m.Phase == PhaseUndo:
		s.State = "back"
	case m.Phase == PhasePrepare || m.Phase == PhaseCopy:
		s.State, s.Step = "moving", "copy"
	case m.Phase == PhaseFinish:
		s.State, s.Step = "moving", "finish"
	default:
		s.State, s.Step = "moving", "remove"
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
	moves, err := all(ctx, d.JetStream, kv, strconv.FormatUint(p.UserID, 10)+"-")
	if err != nil || len(moves) == 0 {
		return out, err
	}
	names := map[uint64]string{}
	tenants, err := d.Tenants(ctx, p.UserID)
	if err != nil {
		return nil, log.Wrap(err)
	}
	for _, t := range tenants {
		names[t.ID] = t.Name
	}
	for _, m := range moves {
		if m.From == p.TenantID || m.To == p.TenantID {
			out = append(out, m.shown(names))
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
		Descriptor: extensions.Descriptor{ID: Query, Source: source}, Title: "Games being moved",
		Description: "The caller's own moves of games out of this tenant or into it, the newest first, each for a week after it ended: {moves: [{id, games: [{id, title}], from, to, toName, state (moving, back, moved, stopped, failed), step (copy, finish, remove), done, total, canStop, problem, ended}]}. Nobody else's are given.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelNever,
		Run:         func(f live.Feed) error { return follow(f, deps()) },
	})
	type given struct {
		Games []string `json:"games"`
		To    string   `json:"to"`
		ID    string   `json:"id"`
	}
	call := func(id, title, description, takes string, ok func(a given) bool, run func(c live.CallRun, a given) (any, error)) {
		live.Calls.Register(reg, live.Call{
			Descriptor: extensions.Descriptor{ID: id, Source: source}, Title: title, Description: description, Model: live.ModelNever,
			Run: func(c live.CallRun) *features.ServiceResponse {
				var a given
				if err := json.Unmarshal(c.Args, &a); err != nil || !ok(a) {
					return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("%s takes %s", id, takes))
				}
				res, err := run(c, a)
				if err != nil {
					return failed(c, err)
				}
				c.Emit("result", res)
				return nil
			},
		})
	}
	some := func(a given) bool { return len(a.Games) > 0 && len(a.Games) <= maxGames }
	call(CallLook, "Look at moving games", "Looks at whether the caller may move the games {games}, by id, to another of their tenants, and which. Ends with one result event: {games: [{id, title, repository}], problem (why they cannot be moved now), tenants: [{id, name, problem (why they cannot go there)}], with: [{id, title}] (other games whose repositories are reached through the same connection), connections: [{name, stays (what else uses it here, so this tenant keeps it)}], story (one is beside a story, which stays)}.",
		"{games}: the games' ids", some, func(c live.CallRun, a given) (any, error) {
			return Inspect(c.ServiceArgs, deps(), a.Games)
		})
	call(CallStart, "Move games", "Moves the games {games}, by id, with their branches, commits, files and players' places, and the connection to the repository each is kept in, to the caller's tenant {to}, by id. It goes on by itself: gameMove.moves tells how far it is. Ends with one result event, {id}.",
		"{games, to}: the games' ids and the tenant's", some, func(c live.CallRun, a given) (any, error) {
			to, _ := strconv.ParseUint(a.To, 10, 64)
			id, err := Start(c.ServiceArgs, deps(), a.Games, to)
			return map[string]string{"id": id}, err
		})
	call(CallStop, "Stop moving games", "Stops the caller's move {id} while it can still be stopped (canStop), and leaves everything as it was. Ends with one result event.",
		"{id}: the move's id", func(a given) bool { return live.ValidToken(a.ID) }, func(c live.CallRun, a given) (any, error) {
			return map[string]bool{"ok": true}, Stop(c.ServiceArgs, deps(), a.ID)
		})
}
