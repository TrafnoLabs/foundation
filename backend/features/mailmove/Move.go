// Package mailmove moves a mail account of the Mail app, with everything in
// it, to another tenant of the person who moves it (forge 7t,
// documentation/MailMove.md). The records, files, mailbox and connections
// are made there under the same ids, a last look finds nothing new, the
// account appears there and starts to fetch, and only then is anything
// taken away here. Until that moment it can be stopped, and leaves no
// trace in the other tenant.
//
// A move is an entry of the KV bucket mail_moves. One process at a time
// works on moves; every step may run again, so another goes on where it
// stopped.
package mailmove

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/connectors/oauth"
	"github.com/SgtFlame/foundation/backend/features/live/keywatch"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/mailstore"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

var log = logging.In("mailmove").Tags("mail")

const bucketName = "mail_moves"

// The Mail app's names this package knows; everything else of it is read
// from its entity types.
const (
	App           = "mail"
	accountType   = "mailAccount"
	messageType   = "mailMessage"
	threadType    = "mailThread"
	stateType     = "mailThreadState"
	labelType     = "mailLabel"
	folderType    = "mailFolder"
	draftType     = "mailDraft"
	letterType    = "mailLetter"
	letterToType  = "mailLetterTo"
	runType       = "mailAgentRun"
	accountField  = "account"
	axiomMailType = "mail.axiom"
)

// connectionFields are the account's connections, the ones it fetches
// from first.
var connectionFields = []string{"imap", "pop3", "outbound"}

// Deps are what a move needs, made after the registry.
type Deps struct {
	Records     data.Deps
	Connections connections.Deps
	Store       *mailstore.Store // the mailboxes Axiom keeps itself
	// JetStream is the services account's, where the moves are.
	JetStream jetstream.JetStream
	// Tenants are the tenants a person is a member of, by name.
	Tenants func(ctx context.Context, user uint64) ([]Tenant, error)
	// Forget deletes a tenant's traces that hold one of the ids; nil where
	// no traces are kept.
	Forget func(ctx context.Context, tenant uint64, ids []string) error
	// Held tells whether a restored server's work is held.
	Held func() bool
	// SameApp is oauth.SameApp.
	SameApp func(args features.ServiceArgs, cd connections.Deps, id string, to features.ServiceArgs) (bool, string, error)
	Watch   *keywatch.Watch // one a process
	// Drain is how long the work under way for the account may take to end
	// before its connections are switched off, two minutes when 0.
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

// The phases, in order. Before PhaseSwitch it can be stopped, and
// PhaseUndo and PhaseForget put everything back; from PhaseSwitch on it
// only goes forward.
const (
	PhasePrepare Phase = "prepare" // the connections are made there, paused
	PhaseCopy    Phase = "copy"    // everything in it, while it goes on here
	PhaseFinish  Phase = "finish"  // it stops here, and what changed meanwhile is copied
	PhaseSwitch  Phase = "switch"  // it appears there and starts to fetch
	PhaseRemove  Phase = "remove"  // it is deleted here
	PhaseErase   Phase = "erase"   // what the deletion leaves behind goes too
	PhaseUndo    Phase = "undo"    // it goes on here, and what was made there is deleted
	PhaseForget  Phase = "forget"  // and what that leaves behind
	PhaseDone    Phase = "done"
	// PhaseStop is a removal's first (forge 7t-5): it stops fetching and
	// waits for what is under way, and is deleted next.
	PhaseStop Phase = "stop"
)

// The outcomes, set once the person has nothing left to wait for.
const (
	OutcomeMoved   = "moved"
	OutcomeRemoved = "removed"
	OutcomeStopped = "stopped" // the person stopped it
	OutcomeFailed  = "failed"  // it could not go on, and was put back
)

// Conn is one of the account's connections and how it was.
type Conn struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Paused bool   `json:"paused,omitempty"`
	Off    bool   `json:"off,omitempty"`
}

// Move is a move as it is kept.
type Move struct {
	Account string    `json:"account"`
	Address string    `json:"address"`
	User    uint64    `json:"user,string"`
	From    uint64    `json:"from,string"`
	To      uint64    `json:"to,string"` // 0 when it is only removed (forge 7t-5)
	Phase   Phase     `json:"phase"`
	Outcome string    `json:"outcome,omitempty"`
	Problem string    `json:"problem,omitempty"` // why it was put back, for the person
	Cancel  bool      `json:"cancel,omitempty"`
	Done    int       `json:"done"`
	Total   int       `json:"total"`
	Conns   []Conn    `json:"conns,omitempty"`
	Labels  []string  `json:"labels,omitempty"` // made there for it
	Clean   time.Time `json:"clean,omitzero"`   // when the last look that found nothing new began
	Tries   int       `json:"tries,omitempty"`  // of the phase that failed last
	Again   time.Time `json:"again,omitzero"`   // when to try it again
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"` // when it got its outcome
}

// keepFor is how long a move that is over is still shown.
const keepFor = 7 * 24 * time.Hour

// Stoppable tells whether it can still be stopped.
func (m Move) Stoppable() bool {
	return !m.Cancel && (m.Phase == PhasePrepare || m.Phase == PhaseCopy || m.Phase == PhaseFinish || m.Phase == PhaseStop)
}

func key(user uint64, account string) string {
	return strconv.FormatUint(user, 10) + "-" + account
}

func open(ctx context.Context, js jetstream.JetStream) (jetstream.KeyValue, error) {
	if js == nil {
		return nil, log.Code("moves_unavailable").Errorf("moves are not kept on this server")
	}
	kv, err := js.KeyValue(ctx, bucketName)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateOrUpdateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: bucketName, History: 1,
			Description: "Mail accounts on their way to another tenant: <user>-<account>"}))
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
func all(ctx context.Context, js jetstream.JetStream, kv jetstream.KeyValue, prefix string) (map[string]Move, []string, error) {
	l, err := natsd.Keys(ctx, js, bucketName)
	if err != nil {
		return nil, nil, log.Wrap(err)
	}
	out, keys := map[string]Move{}, []string{}
	for _, k := range l {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		m, rev, err := read(ctx, kv, k)
		if err != nil {
			return nil, nil, err
		}
		if rev > 0 {
			out[k], keys = m, append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b string) int {
		if c := out[b].Started.Compare(out[a].Started); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	return out, keys, nil
}

// server is the server's own principal in a tenant, which makes and
// deletes the records.
func server(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenant, "mailmove")}
}

// person is the person in a tenant: their own rights there decide.
func person(ctx context.Context, tenant, user uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: tenant}}
}
