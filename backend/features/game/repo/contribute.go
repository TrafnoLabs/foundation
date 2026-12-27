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
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: LinkCall, Source: source}, Title: "Keep a game in a repository",
		Description: linkSays + " {game?, connection, repository} ends with one result event {game, repository, found (empty, same, or made)}.",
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
		Descriptor: extensions.Descriptor{ID: SyncNode, Source: source, Order: 1200}, Title: "Write game commits", Category: "Games",
		Description: "Writes the commits of a game's branch that its git repository does not hold yet, each as one commit there, and says on the game's link how the branch stands: the work of the job a commit of a linked game enqueues. A repeat writes nothing twice. When something stops it, the branch's problem says what (status stopped); a repository that cannot be reached fails the run, to be tried again.",
		Example:     "Write game commits with the game and branch the job was given",
		Tags:        []string{"games", "git", "repository", "jobs"},
		Kinds:       []string{livenodes.KindAction}, External: true, Effects: true,
		Sample: cognition.Values{"status": SyncWritten},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("game", "Game", "string", "The game's id"),
				cognition.DataPin("branch", "Branch", "string", "The game's branch; main when empty")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Then"),
				cognition.DataPin("status", "Status", "string", "written, current (nothing was left to write), stopped or unlinked")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			id, _ := cognition.Get[string](in, "game")
			branch, _ := cognition.Get[string](in, "branch")
			status, err := Sync(x.ServiceArgs, deps(), id, branch)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"status": status}, cognition.Then, nil
		},
	})
	var g cognition.Graph
	if err := json.Unmarshal([]byte(`{"id":"`+game.RepoGraph+`","name":"Write a game's commits","kind":"`+livenodes.KindAction+`",
"description":"Writes what was committed on a branch of a game to the git repository the game is kept in: the job each commit of a linked game enqueues, run as whoever linked it.",
"nodes":[
 {"id":"event","type":"`+cognition.EventCall+`","position":{"x":0,"y":0},"config":{"outputs":[{"id":"game","type":"string"},{"id":"branch","type":"string"}]}},
 {"id":"run","type":"`+SyncNode+`","position":{"x":300,"y":0}}],
"edges":[
 {"from":{"node":"event","pin":"then"},"to":{"node":"run","pin":"then"}},
 {"from":{"node":"event","pin":"game"},"to":{"node":"run","pin":"game"}},
 {"from":{"node":"event","pin":"branch"},"to":{"node":"run","pin":"branch"}}]}`), &g); err != nil {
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
