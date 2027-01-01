// Package gamemove moves games of the Game Builder, with their history, to
// another tenant of the person who moves them (forge 393m,
// documentation/GameMove.md): every event they are made of is copied as it
// was, with the files they name and the connection to the repository each is
// kept in. They go on here until a last look finds nothing new, appear there
// at the moment they are deleted here, and only then is anything taken away.
// Until that moment a move can be stopped, and leaves no trace in the other
// tenant.
//
// A move is an entry of the KV bucket game_moves. One process at a time
// works on moves; every step may run again, so another goes on where it
// stopped.
package gamemove

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/samber/oops"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/connectors/oauth"
	gamefiles "github.com/SgtFlame/foundation/backend/features/game/files"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

var log = logging.In("gamemove").Tags("game")

const bucketName = "game_moves"

// Deps are what a move needs, made after the registry.
type Deps struct {
	Projections *project.Projections
	Bus         *bus.Bus
	Connections connections.Deps
	Files       gamefiles.Store
	// Records are read for what else uses a connection.
	Records data.Deps
	// JetStream is the services account's, where the moves are.
	JetStream jetstream.JetStream
	// Tenants are the tenants a person is a member of, by name.
	Tenants func(ctx context.Context, user uint64) ([]Tenant, error)
	// Member tells whether a person is in a tenant.
	Member func(ctx context.Context, tenant, user uint64) bool
	// Installed tells whether a tenant has the Game Builder.
	Installed func(ctx context.Context, tenant uint64) bool
	// Forget deletes a tenant's traces that hold one of the ids; nil where
	// no traces are kept.
	Forget func(ctx context.Context, tenant uint64, ids []string) error
	// Held tells whether a restored server's work is held.
	Held func() bool
	// SameApp is oauth.SameApp.
	SameApp func(args features.ServiceArgs, cd connections.Deps, id string, to features.ServiceArgs) (bool, string, error)
	Watch   *keywatch.Watch // one a process
	// Drain is how long the work under way for the games may take to end
	// before they are switched over, two minutes when 0.
	Drain time.Duration
}

func (d Deps) held() bool { return d.Held != nil && d.Held() }

func (d Deps) drain() time.Duration {
	if d.Drain > 0 {
		return d.Drain
	}
	return 2 * time.Minute
}

func (d Deps) sameApp(args features.ServiceArgs, id string, to features.ServiceArgs) (bool, string, error) {
	if d.SameApp != nil {
		return d.SameApp(args, d.Connections, id, to)
	}
	return oauth.SameApp(args, d.Connections, id, to)
}

// Tenant is one of a person's tenants.
type Tenant struct {
	ID   uint64
	Name string
	// KeepsIn tells that its Owner lets nothing be taken out of it (forge
	// 79c-3).
	KeepsIn bool
	// Asks tells that it asks for a second step the person has not set up.
	Asks bool
}

// Phase is how far a move is.
type Phase string

// The phases, in order. Before PhaseSwitch it can be stopped, and PhaseUndo
// puts everything back; from PhaseSwitch on it only goes forward.
const (
	PhasePrepare Phase = "prepare" // the connections are made there
	PhaseCopy    Phase = "copy"    // what the games are made of, while they go on here
	PhaseFinish  Phase = "finish"  // work under way ends, and what changed meanwhile is copied
	PhaseSwitch  Phase = "switch"  // they are deleted here and appear there
	PhaseRemove  Phase = "remove"  // the links and connections go from here
	PhaseErase   Phase = "erase"   // and everything else of them
	PhaseUndo    Phase = "undo"    // what was made there is taken away
	PhaseDone    Phase = "done"
)

// The outcomes, set once the person has nothing left to wait for.
const (
	OutcomeMoved   = "moved"
	OutcomeStopped = "stopped" // the person stopped it
	OutcomeFailed  = "failed"  // it could not go on, and was put back
)

// Conn is a connection the games are kept in repositories through.
type Conn struct {
	ID     string `json:"id"`
	Paused bool   `json:"paused,omitempty"`
	// Stays tells that something else uses it here, so it is not removed.
	Stays bool `json:"stays,omitempty"`
	// There tells that the other tenant has it already, from an earlier
	// move: it is used as it is.
	There bool `json:"there,omitempty"`
}

// Named is a game and its title.
type Named struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Move is a move as it is kept.
type Move struct {
	ID      string  `json:"id"`
	Games   []Named `json:"games"`
	User    uint64  `json:"user,string"`
	From    uint64  `json:"from,string"`
	To      uint64  `json:"to,string"`
	Phase   Phase   `json:"phase"`
	Outcome string  `json:"outcome,omitempty"`
	Problem string  `json:"problem,omitempty"` // why it was put back, for the person
	Cancel  bool    `json:"cancel,omitempty"`
	Done    int     `json:"done"`
	Total   int     `json:"total"`
	Conns   []Conn  `json:"conns,omitempty"`
	// Areas and Worlds are the games', written down before any is copied:
	// once they are being erased nothing tells any more.
	Areas   []string  `json:"areas,omitempty"`
	Worlds  []string  `json:"worlds,omitempty"`
	Tries   int       `json:"tries,omitempty"` // of the phase that failed last
	Again   time.Time `json:"again,omitzero"`  // when to try it again
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"` // when it got its outcome
}

// keepFor is how long a move that is over is still shown.
const keepFor = 7 * 24 * time.Hour

func early(p Phase) bool { return p == PhasePrepare || p == PhaseCopy || p == PhaseFinish }

// Stoppable tells whether it can still be stopped.
func (m Move) Stoppable() bool { return !m.Cancel && early(m.Phase) }

func (m Move) has(game string) bool {
	return slices.ContainsFunc(m.Games, func(g Named) bool { return g.ID == game })
}

func key(user uint64, id string) string { return strconv.FormatUint(user, 10) + "-" + id }

func now() time.Time { return time.Now().UTC() }

func open(ctx context.Context, js jetstream.JetStream) (jetstream.KeyValue, error) {
	if js == nil {
		return nil, log.Code("moves_unavailable").Errorf("moves are not kept on this server")
	}
	kv, err := js.KeyValue(ctx, bucketName)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateOrUpdateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: bucketName, History: 1,
			Description: "Games on their way to another tenant: <user>-<move>"}))
	}
	if err != nil {
		return nil, log.Wrapf(err, "the moves cannot be read")
	}
	return kv, nil
}

func read(ctx context.Context, kv jetstream.KeyValue, k string) (m Move, rev uint64, err error) {
	e, err := kv.Get(ctx, k)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return m, 0, nil
	}
	if err != nil {
		return m, 0, log.Wrap(err)
	}
	return m, e.Revision(), log.Wrap(json.Unmarshal(e.Value(), &m))
}

// change is the one way a move changes: fn changes it as it is now, and
// runs again when somebody else changed it meanwhile.
func change(ctx context.Context, kv jetstream.KeyValue, k string, fn func(m *Move) error) (Move, error) {
	for {
		m, rev, err := read(ctx, kv, k)
		if err != nil {
			return m, err
		}
		if err := fn(&m); err != nil {
			return m, err
		}
		raw, err := json.Marshal(m)
		if err != nil {
			return m, log.Wrap(err)
		}
		if rev == 0 {
			_, err = kv.Create(ctx, k, raw)
		} else {
			_, err = kv.Update(ctx, k, raw, rev)
		}
		if err == nil {
			return m, nil
		}
		if !errors.Is(err, jetstream.ErrKeyExists) {
			return m, log.Wrap(err)
		}
	}
}

// all are the moves whose key begins with prefix ("" for every one), the
// newest first.
func all(ctx context.Context, js jetstream.JetStream, kv jetstream.KeyValue, prefix string) ([]Move, error) {
	l, err := natsd.Keys(ctx, js, bucketName)
	if err != nil {
		return nil, log.Wrap(err)
	}
	var out []Move
	for _, k := range l {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		m, rev, err := read(ctx, kv, k)
		if err != nil {
			return nil, err
		}
		if rev > 0 {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b Move) int {
		if c := b.Started.Compare(a.Started); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

// server is the server's own principal in a tenant.
func server(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenant, "gamemove")}
}

// person is the person in a tenant: their own rights there decide.
func person(ctx context.Context, tenant, user uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: tenant}}
}

// why is a refusal in words for the person; every other error is the
// server's.
func why(format string, a ...any) error {
	msg := fmt.Sprintf(format, a...)
	return log.Code("cannot_move").With("status", http.StatusConflict).Public(msg).New(msg)
}

func isWhy(err error) (string, bool) {
	o, ok := oops.AsOops(err)
	if !ok || o.Code() != any("cannot_move") {
		return "", false
	}
	return o.Public(), true
}
