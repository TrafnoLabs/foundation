package gamerepo

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// SyncNode is the node of the job that writes a game's commits.
const SyncNode = "game.syncRepository"

// LinkCall links a game from its page.
const LinkCall = "game.repo.link"

const linkInput = `{"type":"object","properties":{
  "game":{"type":"string","description":"The game to keep there; left out, a new game is made of the one the repository holds"},
  "connection":{"type":"string","description":"The git connection (one that may use git.hosting)"},
  "repository":{"type":"string","description":"The repository, owner/name: a private one, empty or holding the game"}},"required":["connection","repository"]}`

const linkSays = "Keeps a game in a private git repository from now on: every commit of the game is written there too, as a commit of its files. An empty repository is filled with the game; one that holds the same game already is taken as it is; and with game left out, a new game is made of the one the repository holds. A public repository, one with another game or another version of it in it, or one that holds something else where a game's files would be is refused, and nothing is written over. Afterwards the game's main changes only through the repository's pull requests: commit on a branch."

// Contribute registers linking, as a call and a tool, and the job that
// writes commits.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	contributePlaces(reg, deps)
	contributePulls(reg, deps)
	contributeWeigh(reg, deps)
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: LinkCall, Source: source}, Title: "Keep a game in a repository",
		Description: linkSays + " {game?, connection, repository, or make {account, name, description?, key} for a new private repository} ends with one result event {game, repository, found (empty, same, or made)}.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a LinkArgs
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Wrap(err))
			}
			out, err := Link(c.ServiceArgs, deps(), a)
			if err != nil {
				return fail(c.ServiceArgs, err)
			}
			c.Emit("result", out)
			return nil
		},
	})
	tools.Tools.Register(reg, tools.Tool{
		Descriptor: extensions.Descriptor{ID: "game.linkRepository", Source: source}, Title: "Keep a game in a repository", Effect: tools.EffectExternal, App: game.App,
		Description: linkSays + " Find or make the repository with the connection's git hosting tools, and end the link with the command game.repo.unlink.",
		Input:       json.RawMessage(linkInput), Timeout: callTimeout,
		Run: func(call tools.Call) (tools.Result, error) {
			a, err := tools.Decode[LinkArgs](call)
			if err != nil {
				return tools.Result{}, err
			}
			out, err := Link(call.ServiceArgs, deps(), a)
			if err != nil {
				if _, ok := err.(*refusal); ok {
					return tools.Result{}, err
				}
				log.Error(call.Context(), err, "cannot link a game to a repository")
				return tools.Result{}, fmt.Errorf("the game could not be linked")
			}
			return tools.Result{Content: map[string]any{"game": out.Game, "repository": out.Repository, "found": out.Found}, Summary: fmt.Sprintf("%s is kept in %s", out.Game, out.Repository)}, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SyncNode, Source: source, Order: 1200}, Title: "Bring game and repository together", Category: "Games",
		Description: "Brings a branch of a game and the git repository the game is kept in together: what is new there is taken in as a commit and merged, the commits that wait here are written there, each as one, and the game's link says how the branch stands. It is the work of the job a commit of a linked game enqueues. A repeat does nothing twice. When something stops it, the branch's problem says what (status stopped); a repository that cannot be reached fails the run, to be tried again.",
		Example:     "Bring game and repository together with the game and branch the job was given",
		Tags:        []string{"games", "git", "repository", "jobs"},
		Kinds:       []string{livenodes.KindAction}, External: true, Effects: true,
		Sample: cognition.Values{"status": SyncWritten},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("game", "Game", "string", "The game's id"),
				cognition.DataPin("branch", "Branch", "string", "The game's branch; main when empty"),
				cognition.DataPin("keep", "Keep", "string", "Which side stays when the branch was rewritten or deleted there: here or there; empty asks a person")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Then"),
				cognition.DataPin("status", "Status", "string", "written, taken (what was new there is here), current (they were in step), stopped or unlinked")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			id, _ := cognition.Get[string](in, "game")
			branch, _ := cognition.Get[string](in, "branch")
			keep, _ := cognition.Get[string](in, "keep")
			status, err := Sync(x.ServiceArgs, deps(), id, branch, keep)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"status": status}, cognition.Then, nil
		},
	})
	var g cognition.Graph
	if err := json.Unmarshal([]byte(`{"id":"`+game.RepoGraph+`","name":"Bring a game and its repository together","kind":"`+livenodes.KindAction+`",
"description":"Takes in what is new on a branch in the git repository a game is kept in, and writes there what was committed here: the job each commit of a linked game (and each change found there) enqueues, run as whoever linked it.",
"nodes":[
 {"id":"event","type":"`+cognition.EventCall+`","position":{"x":0,"y":0},"config":{"outputs":[{"id":"game","type":"string"},{"id":"branch","type":"string"},{"id":"keep","type":"string"}]}},
 {"id":"run","type":"`+SyncNode+`","position":{"x":300,"y":0}}],
"edges":[
 {"from":{"node":"event","pin":"then"},"to":{"node":"run","pin":"then"}},
 {"from":{"node":"event","pin":"game"},"to":{"node":"run","pin":"game"}},
 {"from":{"node":"event","pin":"branch"},"to":{"node":"run","pin":"branch"}},
 {"from":{"node":"event","pin":"keep"},"to":{"node":"run","pin":"keep"}}]}`), &g); err != nil {
		panic(err)
	}
	cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: game.RepoGraph, Order: 720, Source: source}, Graph: g, Editable: true})
}

func fail(args features.ServiceArgs, err error) *features.ServiceResponse {
	if no, ok := err.(*refusal); ok {
		return args.Fail(no.Status, log.Code(no.Code).Errorf("%s", no.message))
	}
	return args.Fail(http.StatusInternalServerError, log.Wrap(err))
}
