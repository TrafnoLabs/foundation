// Package gamerepo keeps games in git repositories (forge 393g,
// documentation/Game.md › A game in its repository): it links a game to a
// repository through git.hosting@1, and writes the game's commits there
// through git.repo@1, and takes in what is changed there. What a branch still has to write is worked out from
// the last of its commits the repository holds, so a repeat writes nothing
// twice and an unreachable repository only makes commits wait.
package gamerepo

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

const source = "game"

var log = logging.In("game").Tags("repository")

// Deps are what linking and writing need, made after the registry.
type Deps struct {
	// Store reads the games, their branches and links.
	Store branches.Projections
	// Call calls a connector as whoever asks (the dispatcher).
	Call func(args features.ServiceArgs, c connectors.Call) (json.RawMessage, *connectors.Error)
	// Send sends a command (the bus).
	Send func(r bus.Request) bus.Result
	// States are a commit's parts (branches.StatesOf).
	States func(args features.ServiceArgs, commit string) ([]branches.Draft, error)
	// Changes are the parts a branch changed since a commit
	// (branches.ChangesOf).
	Changes func(args features.ServiceArgs, b live.Branch, head string) ([]branches.PartRef, error)
	// MayUse is whether somebody may use a connection themselves.
	MayUse func(args features.ServiceArgs, connection string) bool
	// Name is a person's name, as commits made for them give it.
	Name func(args features.ServiceArgs, user uint64) string
}

// Problems a branch may have with its repository.
const (
	ProblemPublic      = "public"             // anyone can read it
	ProblemGone        = "gone"               // it is not there, or the connection does not reach it
	ProblemBranchGone  = "branch_gone"        // the branch was deleted there: a person says which side stays
	ProblemRewritten   = "rewritten"          // commits both sides had are gone there: a person says which side stays
	ProblemUncommitted = game.RepoUncommitted // there is something new, taken in once what is changed here is committed
	ProblemConflict    = "conflict"           // both sides changed one thing: a person settles the merge
	ProblemWrong       = "wrong"              // what is new there is no whole game
	ProblemTaken       = "taken"              // another branch has the name there
	ProblemMoved       = "moved"              // somebody committed there at the same moment
	ProblemAccess      = "access"             // the connection may not
	ProblemUnreachable = "unreachable"        // it does not answer
	ProblemBefore      = "before_link"        // the branch began before the link
	ProblemRefused     = "refused"            // it would not take the commit
)

// stop is what ends a sync: why, for whoever commits.
type stop struct {
	game.RepoProblem
	seen  string // where the branch was there, when that is what stopped it
	cause error  // a retry may mend it
}

func (s *stop) Error() string { return s.Message }

// at says where the branch was there: until it moves, there is nothing to
// look at again.
func (s *stop) at(git string) *stop {
	s.seen = git
	return s
}

func stopped(code, format string, a ...any) *stop {
	return &stop{RepoProblem: game.RepoProblem{Code: code, Message: fmt.Sprintf(format, a...)}}
}

// call calls an operation of the repository's connection.
func call[T any](args features.ServiceArgs, d Deps, contract, connection, repository, op string, a map[string]any) (T, *connectors.Error) {
	var out T
	if a == nil {
		a = map[string]any{}
	}
	if repository != "" {
		a["repository"] = repository
	}
	raw, _ := json.Marshal(a)
	res, e := d.Call(args, connectors.Call{Contract: contract, Operation: op, Connection: connection, Args: raw})
	if e != nil {
		return out, e
	}
	if err := json.Unmarshal(res, &out); err != nil {
		return out, connectors.Errorf(connectors.CodeUnavailable, "the answer cannot be read: %v", err)
	}
	return out, nil
}

// send sends a command and gives its refusal as an error.
func send(d Deps, r bus.Request, a any) (bus.Result, error) {
	r.Args, _ = json.Marshal(a)
	if r.ID == "" {
		r.ID = fmt.Sprintf("game-repo-%d", features.NewTSID())
	}
	res := d.Send(r)
	if res.Common.Code < 300 {
		return res, nil
	}
	msg := res.Common.Message
	if len(res.Problems) > 0 {
		msg = res.Problems[0].Message
		if fix := res.Problems[0].Fix; fix != "" {
			msg += ": " + fix
		}
	}
	return res, &refusal{Code: res.Common.ErrorCode, Status: res.Common.Code, message: msg}
}

type refusal struct {
	Code    string
	Status  uint16
	message string
}

func (r *refusal) Error() string   { return r.message }
func (r *refusal) Retryable() bool { return r.Status >= 500 || r.Status == 409 }

// asService is the tenant's service: what the job says of a link is
// nobody's gesture.
func asService(args features.ServiceArgs) features.ServiceArgs {
	args.Principal = features.Principal{Kind: features.PrincipalService, TenantID: args.Principal.TenantID}
	return args
}

// linkOf is a game's link, nil without one.
func linkOf(args features.ServiceArgs, d Deps, id string) (*game.Repo, error) {
	ctx, tenant := args.Context(), args.Principal.TenantID
	if err := d.Store.Settle(ctx, tenant, game.RepoProjector); err != nil {
		return nil, err
	}
	v, ok, err := d.Store.Get(ctx, tenant, game.RepoProjector, game.RepoType+"."+id)
	if err != nil || !ok {
		return nil, err
	}
	var r game.Repo
	if err := json.Unmarshal(v.Value, &r); err != nil || r.Unlinked {
		return nil, err
	}
	return &r, nil
}

func filesAt(args features.ServiceArgs, d Deps, commit string) (map[string]json.RawMessage, error) {
	states, err := d.States(args, commit)
	if err != nil {
		return nil, err
	}
	return game.FilesOf(states)
}

// changesOf are what makes a repository's files at have those at want: each
// file as a game's folder holds it, so a diff there reads well.
func changesOf(have, want map[string]json.RawMessage) ([]git.ChangeArg, error) {
	changed := story.Changes(have, want)
	out := make([]git.ChangeArg, 0, len(changed))
	for _, path := range slices.Sorted(maps.Keys(changed)) {
		raw := changed[path]
		if string(raw) == "null" {
			out = append(out, git.ChangeArg{Path: path, Delete: true})
			continue
		}
		b, err := story.Write(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		text := string(b)
		out = append(out, git.ChangeArg{Path: path, Content: &text})
	}
	return out, nil
}

// maxCommit bounds what one call carries of files, in bytes: a message on
// the connector bus holds 8 MB.
const maxCommit = 4 << 20

// parted are changes in as many commits as they need.
func parted(changes []git.ChangeArg) [][]git.ChangeArg {
	out, size := [][]git.ChangeArg{{}}, 0
	for _, c := range changes {
		n := len(c.Path) + 64
		if c.Content != nil {
			n += len(*c.Content)
		}
		if last := len(out) - 1; size+n > maxCommit && len(out[last]) > 0 {
			out, size = append(out, nil), 0
		}
		last := len(out) - 1
		out[last], size = append(out[last], c), size+n
	}
	return out
}

// messageOf is a commit's message there: what it says here, and who made
// it when that is not who the repository sees.
func messageOf(args features.ServiceArgs, d Deps, r *game.Repo, c branches.Commit) string {
	msg := strings.TrimSpace(c.Message)
	if name := whose(args, d, r, c.Author, c.Agent); name != "" {
		msg += "\n\nMade by " + name + "."
	}
	return msg
}

// whose is who did something the repository sees whoever linked the game
// do: "" for that person themselves, and an agent with whom it works for.
func whose(args features.ServiceArgs, d Deps, r *game.Repo, user, agent uint64) string {
	name := ""
	if d.Name != nil && (user != r.LinkedBy || agent != 0) {
		name = strings.TrimSpace(d.Name(args, user))
	}
	if agent == 0 {
		return name
	}
	by := "an agent"
	if a, ok, err := authz.FindAgent(args.Context(), args.Principal.TenantID, agent); err == nil && ok && strings.TrimSpace(a.Name) != "" {
		by = "the agent " + strings.TrimSpace(a.Name)
	}
	if name == "" {
		return by
	}
	return by + ", for " + name
}

const callTimeout = 10 * time.Minute
