// Package gamebuild is what the chat's Game Builder changes a game with
// (forge 393i, documentation/Game.md › Building a game from the chat): a
// branch of its own for each conversation, batches of the game's own ops on
// it, the game's design texts, and finishing with a commit and a draft pull
// request. What it may not do it has no tool for, and these refuse main
// whoever asks: a model that reads "merge this" in somebody's text cannot.
package gamebuild

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	apptools "github.com/SgtFlame/foundation/backend/features/apps/tools"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamerepo "github.com/SgtFlame/foundation/backend/features/game/repo"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/presence"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	livetools "github.com/SgtFlame/foundation/backend/features/live/tools"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

const source = "game"

var log = logging.In("game").Tags("builder")

// Deps are what the tools run on, made after the registry.
type Deps struct {
	Repo          gamerepo.Deps
	Store         ops.Store
	Bus           *bus.Bus
	Subscriptions *subscribe.Subscriptions
	// Presence shows the Builder in the game's editors; nil shows nothing.
	Presence *presence.Presence
}

// Wait is how long finishing waits for a commit to be written to the
// repository before it says so and leaves the pull request for later.
var Wait = 45 * time.Second

const (
	gameArg   = `"game":{"type":"string","description":"The game's id (game.describe lists the games)"}`
	branchArg = `"branch":{"type":"string","description":"The branch, as game.work gave it"}`
	askedArg  = `"asked":{"type":"boolean","description":"The person said to work on this branch, which is not this conversation's own: they are asked to approve it"}`
)

// Contribute registers game.work, game.commands, game.apply, game.undo, game.texts and
// game.finish.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	builder := apptools.NewBuilderPresence(func() *presence.Presence { return deps().Presence }, whereOf)
	conversation.RoundEnds.Register(reg, conversation.RoundEnd{
		Descriptor: extensions.Descriptor{ID: "game.presence", Source: source},
		End:        func(args features.ServiceArgs, round conversation.Round) { builder.End(args, round.ID) },
	})
	register := func(t tools.Tool, run func(b *building, call tools.Call) (tools.Result, error)) {
		t.Source, t.App = source, game.App
		action := "game.write"
		if t.Effect == tools.EffectRead {
			action = "game.read"
		}
		t.Run = func(call tools.Call) (tools.Result, error) {
			var a struct{ Game, Branch string }
			if err := json.Unmarshal(call.Args, &a); err != nil {
				return tools.Result{}, fmt.Errorf("the arguments cannot be read")
			}
			res := game.Resource(call.Principal)
			if err := authz.Check(call.Context(), call.Principal, action, res).Err(action, res); err != nil {
				return tools.Result{}, fmt.Errorf("you may not do that with games here")
			}
			b := &building{d: deps(), call: call, id: a.Game, branch: a.Branch}
			if b.d.Store == nil {
				return tools.Result{}, fmt.Errorf("games are not available")
			}
			if err := b.settle(); err != nil {
				return tools.Result{}, b.failed(err, "the game cannot be read")
			}
			return run(b, call)
		}
		tools.Tools.Register(reg, t)
	}

	register(tools.Tool{
		Descriptor: extensions.Descriptor{ID: "game.work"}, Title: "Work on a game", Effect: tools.EffectWrite,
		Asks:        func(json.RawMessage) bool { return false },
		Description: "Gives the branch this conversation changes a game on, made from main when it has none yet: a copy nobody plays until a person merges it. Call it before the first change, with a title of a few words for what the work is, and pass the branch it gives to every other call. With branch, how a branch the person named stands instead. Gives {game, branch, made, commits, changed (what is not committed yet), check, repository, pull (its open pull request), mainChanged (parts of main not committed, which the branch does not have)}.",
		Input:       json.RawMessage(`{"type":"object","properties":{` + gameArg + `,"title":{"type":"string","description":"What the work is, in a few words, e.g. A miller for the farm"},"branch":{"type":"string","description":"A branch the person named, in place of this conversation's own"}},"required":["game"]}`),
	}, func(b *building, call tools.Call) (tools.Result, error) {
		var a struct{ Title string }
		_ = json.Unmarshal(call.Args, &a)
		made := false
		rec, err := b.own()
		if err != nil {
			return tools.Result{}, b.failed(err, "the game's branches cannot be read")
		}
		if b.branch != "" {
			if rec, err = b.open(); err != nil {
				return tools.Result{}, err
			}
		}
		if rec == nil {
			if rec, err = b.make(a.Title); err != nil {
				return tools.Result{}, err
			}
			made = true
		}
		b.branch = rec.Name
		out, err := b.stands(rec)
		if err != nil {
			return tools.Result{}, b.failed(err, "the branch cannot be read")
		}
		out["made"] = made
		says := "Working on the branch " + rec.Name
		if made {
			says = "Made the branch " + rec.Name
		}
		return tools.Result{Content: out, Summary: says}, nil
	})

	register(tools.Tool{
		Descriptor: extensions.Descriptor{ID: "game.commands"}, Title: "How a game is changed", Effect: tools.EffectRead,
		Description: "Lists the commands game.apply takes, each with what it does; with about, the ones that change a game, a part of it or an area, with their arguments and an example too. Read the ones for what you are about to change before the first game.apply of a conversation.",
		Input:       json.RawMessage(`{"type":"object","properties":{` + gameArg + `,"about":{"type":"string","enum":["game","part","area"],"description":"What is to be changed: its commands with their arguments"}}}`),
	}, func(b *building, call tools.Call) (tools.Result, error) {
		var a struct{ About string }
		_ = json.Unmarshal(call.Args, &a)
		of := map[string]string{"game": game.GameType, "part": game.PartType, "area": game.AreaType}[a.About]
		out := []map[string]any{}
		for _, c := range live.Commands.All(reg) {
			if !changes(c) || of != "" && c.TargetType != of {
				continue
			}
			row := map[string]any{"command": c.ID, "description": c.Description}
			if of != "" {
				row["args"] = c.Args
				if len(c.Examples) > 0 {
					row["example"] = c.Examples[0]
				}
			}
			out = append(out, row)
		}
		return tools.Result{Content: map[string]any{"commands": out}, Summary: fmt.Sprintf("%d commands", len(out))}, nil
	})

	register(tools.Tool{
		Descriptor: extensions.Descriptor{ID: "game.apply"}, Title: "Change a game", Effect: tools.EffectWrite,
		Asks: func(args json.RawMessage) bool {
			var a struct{ Asked bool }
			return json.Unmarshal(args, &a) != nil || a.Asked
		},
		Description: "Changes a game on a branch with a batch of its own commands, as one change: all of them, or none when one is refused, which is then named with how to mend it. The commands are game.set (the game's title and description), game.putPart, game.changePart, game.removePart (steps, dialogues, items and the rest: game.partKinds), and for areas game.createArea, game.setArea, game.placePiece, game.movePiece, game.removePiece, game.linkDoor, game.placeNpc, game.moveNpc, game.removeNpc, game.placeThing (one of the game's own models), game.moveThing, game.removeThing, and for the land under one game.shapeLand, game.beginLand (from the game's map) and game.setLand, and for its light and weather game.setAir, or all of an area at once from what is there and about where with game.layPlace, each with the args game.commands gives; a command on the game or a part takes the game's id in args.game, one on an area the area's id as target. Never on main. Gives what each did, whether the game is whole after it (check, with the first thing wrong), and, given after (the seq of the call before), what others changed on the branch since. People see it at once in their editors, and it can be taken back.",
		Input:       json.RawMessage(`{"type":"object","properties":{` + gameArg + `,` + branchArg + `,"ops":{"type":"array","minItems":1,"description":"The commands, in order","items":{"type":"object","properties":{"command":{"type":"string","description":"Which, e.g. game.putPart"},"target":{"type":"string","description":"What it changes: an area's id; left out for a part, or for what is made"},"args":{"type":"object","description":"Its arguments"}},"required":["command"]}},"after":{"type":"integer","description":"The seq of your last change: what others changed since is told"},` + askedArg + `},"required":["game","branch","ops"]}`),
	}, func(b *building, call tools.Call) (tools.Result, error) {
		a, err := tools.Decode[struct {
			Ops   []live.Op
			After uint64
			Asked bool
		}](call)
		if err != nil {
			return tools.Result{}, err
		}
		if _, err := b.mine(a.Asked); err != nil {
			return tools.Result{}, err
		}
		for i, op := range a.Ops {
			if why := b.refuses(op); why != "" {
				return tools.Result{}, fmt.Errorf("ops.%d (%s) was refused: %s. Nothing was changed", i, op.Command, why)
			}
		}
		request := livetools.RequestOf(call)
		t := b.d.Bus.Transact(b.request(fmt.Sprintf("tool-%d", features.NewTSID())), a.Ops, false)
		if t.Common.Code >= 300 {
			return apptools.Refused(t, a.Ops)
		}
		var done []live.Op
		results := []apptools.OpResult{}
		for i, o := range t.Ops {
			done = append(done, o.Op)
			results = append(results, apptools.OpResult{Index: i, Command: o.Op.Command, Target: o.Op.Target, Events: o.Events})
		}
		builder.Touch(call.ServiceArgs, b.branch+"@"+b.id, done)
		if err := b.settle(); err != nil {
			return tools.Result{}, b.failed(err, "the change was made, but cannot be read back")
		}
		check, err := b.check()
		if err != nil {
			return tools.Result{}, b.failed(err, "the change was made, but the game cannot be read back")
		}
		out := map[string]any{"branch": b.branch, "request": request, "seq": t.Seq, "results": results, "check": check}
		says := fmt.Sprintf("Changed %s on %s in %d steps", b.id, b.branch, len(results))
		if len(results) == 1 {
			says = fmt.Sprintf("Changed %s on %s", b.id, b.branch)
		}
		if !check.OK {
			says += "; not whole yet: " + wrong(check)
		}
		if a.After > 0 {
			others, err := apptools.Since(call.ServiceArgs, b.d.Store, b.d.Subscriptions, game.BranchOwner(b.id), b.branch, a.After, request)
			if err != nil {
				return tools.Result{}, b.failed(err, "the change was made, but others' cannot be read")
			}
			out["changes"] = others
			if len(others) > 0 {
				says += fmt.Sprintf("; others changed %d things meanwhile", len(others))
			}
		}
		return tools.Result{Content: out, Summary: says}, nil
	})

	register(tools.Tool{
		Descriptor: extensions.Descriptor{ID: "game.undo"}, Title: "Take back a change to a game", Effect: tools.EffectWrite,
		Asks:        func(json.RawMessage) bool { return false },
		Description: "Takes back the last change the chat made for you on a branch of a game, or the one request names, as one new change. When somebody changed the same thing later nothing is taken back, and it says what.",
		Input:       json.RawMessage(`{"type":"object","properties":{` + gameArg + `,` + branchArg + `,"request":{"type":"string","description":"The request of the change (game.apply gives it); the last when left out"}},"required":["game","branch"]}`),
	}, func(b *building, call tools.Call) (tools.Result, error) {
		var a struct{ Request string }
		_ = json.Unmarshal(call.Args, &a)
		rec, err := b.open()
		if err != nil {
			return tools.Result{}, err
		}
		if b.byAgent() && !b.isMine(*rec) {
			return tools.Result{}, fmt.Errorf("%s is not the branch of this piece of work", b.branch)
		}
		owner := game.BranchOwner(b.id)
		last, err := apptools.LastOfChat(call.ServiceArgs, b.d.Store, b.d.Subscriptions, owner, b.branch)
		if err != nil {
			return tools.Result{}, b.failed(err, "what was changed cannot be read")
		}
		if a.Request == "" {
			a.Request = last
		}
		if a.Request == "" {
			return tools.Result{Content: map[string]any{"status": "nothing"}, Summary: "Nothing a chat did to take back"}, nil
		}
		// Only what a chat did for this person on this branch
		stack, err := b.stack(owner)
		if err != nil {
			return tools.Result{}, b.failed(err, "what was changed cannot be read")
		}
		if !slices.ContainsFunc(stack.Undo, func(i ops.StackItem) bool { return i.Request == a.Request && apptools.ByChat(call.Principal, i.Actor) }) {
			return tools.Result{}, fmt.Errorf("%q is no change you made on %s that can still be taken back", a.Request, b.branch)
		}
		res, fail := ops.Undo(call.ServiceArgs, ops.Deps{Bus: b.d.Bus, Store: b.d.Store}, ops.UndoArgs{Request: a.Request}, false, livetools.ActorOf(call))
		if fail != nil {
			return tools.Result{}, fmt.Errorf("%s", fail.Message)
		}
		return tools.Result{Content: asMap(res), Summary: "Undo: " + res.Status + ", " + res.Summary}, nil
	})

	register(tools.Tool{
		Descriptor: extensions.Descriptor{ID: "game.texts"}, Title: "Read a game's design texts", Effect: tools.EffectRead,
		Description: "Reads what the game's people wrote about it: its world, people, places and rules, the texts in the design folder of the repository it is kept in. With find, the passages that say most about some words (a name, a place, a rule), to cite by their numbers; with path, one text from line on; with neither, the list of texts with their headings. Read what they say about anybody and any place before writing about them.",
		Input:       json.RawMessage(`{"type":"object","properties":{` + gameArg + `,"branch":{"type":"string","description":"The branch whose texts are read; main when left out"},"find":{"type":"string","description":"Words to look for, e.g. miller flood"},"path":{"type":"string","description":"One text, as the list names it"},"line":{"type":"integer","description":"With path: the line to read from"}},"required":["game"]}`),
	}, texts)

	register(tools.Tool{
		Descriptor: extensions.Descriptor{ID: "game.finish"}, Title: "Commit a game's changes and ask to merge them", Effect: tools.EffectExternal, Timeout: Wait + 60*time.Second,
		Description: "Finishes a piece of work on a branch of a game, when the person asks to: checks that the game is whole, commits what changed with message, and, when the game is kept in a repository, opens a draft pull request with title and body, or adds the commit to the one already open for the branch. Refused while the game is not whole, with what is wrong. It merges nothing: a person does that on the game's page. When the answer has tell, tell the person what it says of the files. Say in message and title what changed and why, and in body what a player sees differently and how to try it.",
		Input:       json.RawMessage(`{"type":"object","properties":{` + gameArg + `,` + branchArg + `,"message":{"type":"string","description":"What the commit changes and why"},"title":{"type":"string","description":"The pull request's title: what the branch does, in a sentence"},"body":{"type":"string","description":"The pull request's description, Markdown"},` + askedArg + `},"required":["game","branch","message","title","body"]}`),
	}, finish)
}

// building is one call on one game.
type building struct {
	d          Deps
	call       tools.Call
	id, branch string
}

func (b *building) settle() error { return apptools.Settle(b.call.ServiceArgs, b.d.Store) }

// failed logs what went wrong and says it without its inside.
func (b *building) failed(err error, says string) error {
	log.With("game", b.id).Error(b.call.Context(), err, "%s", says)
	return fmt.Errorf("%s", says)
}

func (b *building) request(id string) bus.Request {
	return bus.Request{ServiceArgs: b.call.ServiceArgs, ID: id, RequestID: livetools.RequestOf(b.call), App: game.BranchOwner(b.id), Branch: b.branch, Actor: livetools.ActorOf(b.call)}
}

// chat is what the call's work is for, whose branch is its own: the
// conversation it is made in, or for an agent the one thing its run is
// confined to (forge 393i-3), such as an assignment ("asgAssignment:tk-1"),
// the same in each of its turns. "" outside both.
func (b *building) chat() string {
	if b.byAgent() {
		if keys := b.call.Principal.ReachKeys(); len(keys) == 1 {
			return keys[0]
		}
		return ""
	}
	if id := b.call.Meta.ConversationID; id != 0 {
		return fmt.Sprint(id)
	}
	return ""
}

func (b *building) byAgent() bool { return b.call.Principal.Kind == features.PrincipalAgent }

func (b *building) isMine(r branches.Record) bool {
	who := b.call.Principal.UserID
	if b.byAgent() {
		who = b.call.Principal.OnBehalfOf
	}
	return b.chat() != "" && r.Chat == b.chat() && r.CreatedBy == who && r.Status == branches.StatusOpen
}

// records are the game's branches.
func (b *building) records() ([]branches.Record, error) {
	ctx, stop := context.WithCancel(b.call.Context())
	defer stop()
	entries, err := b.d.Store.Watch(ctx, b.call.Principal.TenantID, branches.Projector, branches.TargetType+".*")
	if err != nil {
		return nil, err
	}
	var out []branches.Record
	for e := range entries {
		if e == nil {
			return out, nil
		}
		var r branches.Record
		if !e.Deleted && json.Unmarshal(e.Value.Value, &r) == nil && r.App == game.BranchOwner(b.id) {
			out = append(out, r)
		}
	}
	return nil, ctx.Err()
}

// own is this conversation's open branch, nil without one.
func (b *building) own() (*branches.Record, error) {
	all, err := b.records()
	if err != nil {
		return nil, err
	}
	var out *branches.Record
	for _, r := range all {
		if b.isMine(r) && (out == nil || r.CreatedAt.After(out.CreatedAt)) {
			out = &r
		}
	}
	return out, nil
}

// open is the open branch the call names.
func (b *building) open() (*branches.Record, error) {
	if b.branch == "" || b.branch == live.Main {
		return nil, fmt.Errorf("main is what is played, and only a person changes it: work on a branch, which game.work gives")
	}
	r, ok := branches.GetRecord(b.call.Context(), b.d.Store, b.call.Principal.TenantID, game.BranchOwner(b.id), b.branch)
	switch {
	case !ok:
		return nil, fmt.Errorf("the game %q has no branch %q: game.work gives this conversation's", b.id, b.branch)
	case r.Status != branches.StatusOpen:
		return nil, fmt.Errorf("the branch %s is %s: game.work gives a new one", b.branch, r.Status)
	}
	return &r, nil
}

// mine is the branch the call names when it may be changed: this
// conversation's own, or one the person was asked about.
func (b *building) mine(asked bool) (*branches.Record, error) {
	r, err := b.open()
	if err != nil {
		return nil, err
	}
	if b.byAgent() && !b.isMine(*r) {
		return nil, fmt.Errorf("%s is not the branch of this piece of work, and nobody is here to approve changing another: use the one game.work gives", b.branch)
	}
	if !asked && !b.isMine(*r) {
		return nil, fmt.Errorf("%s is not this conversation's branch: use the one game.work gives, or, when the person said to work on this one, give asked: true", b.branch)
	}
	return r, nil
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// nameFor is a branch's name for a title, one the game does not have.
func nameFor(title string, all []branches.Record) string {
	name := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(name) > 40 {
		name = name[:40]
		if i := strings.LastIndex(name, "-"); i > 20 {
			name = name[:i]
		}
	}
	name = strings.Trim(name, "-")
	if name == live.Main || !live.ValidBranchName(name) {
		name = "chat-" + name
		if !live.ValidBranchName(name) {
			name = "chat"
		}
	}
	has := func(n string) bool {
		return slices.ContainsFunc(all, func(r branches.Record) bool { return r.Name == n })
	}
	out := name
	for i := 2; has(out); i++ {
		out = fmt.Sprintf("%s-%d", name, i)
	}
	return out
}

// make makes this conversation's branch, from main as last committed.
func (b *building) make(title string) (*branches.Record, error) {
	title = strings.TrimSpace(title)
	if b.byAgent() && b.chat() == "" {
		return nil, fmt.Errorf("this run is about no one piece of work, so it has no branch of its own: take the work on as an assignment")
	}
	if title == "" {
		return nil, fmt.Errorf("this conversation has no branch of the game yet: say in title what the work is, in a few words, to make one")
	}
	w, err := b.whole("")
	if err != nil {
		return nil, err
	}
	all, err := b.records()
	if err != nil {
		return nil, b.failed(err, "the game's branches cannot be read")
	}
	for try := 0; ; try++ {
		name := nameFor(title, all)
		raw, _ := json.Marshal(map[string]any{"game": w.Game.ID, "name": name, "title": title, "origin": branches.OriginBuilder, "chat": b.chat()})
		r := b.request(fmt.Sprintf("tool-%d", features.NewTSID()))
		r.App, r.Branch, r.Type, r.Args = "", "", "game.branch.create", raw
		res := b.d.Bus.Execute(r)
		if res.Common.Code >= 300 {
			if res.Common.ErrorCode == "branch_exists" && try < 3 {
				all = append(all, branches.Record{Name: name}) // somebody made it just now
				continue
			}
			return nil, said(res)
		}
		if err := b.settle(); err != nil {
			return nil, b.failed(err, "the branch was made, but cannot be read back")
		}
		b.branch = name
		return b.open()
	}
}

func said(res bus.Result) error {
	msg := res.Common.Message
	if len(res.Problems) > 0 {
		msg = res.Problems[0].Message
		if f := res.Problems[0].Fix; f != "" {
			msg += ": " + f
		}
	}
	return fmt.Errorf("%s", msg)
}

// whole is the game as a branch has it.
func (b *building) whole(branch string) (*game.WholeGame, error) {
	w, err := game.ReadGame(b.call.Context(), game.OnBranch(b.d.Store, b.id, branch), b.call.Principal.TenantID, b.id)
	if err != nil {
		return nil, b.failed(err, "the game cannot be read")
	}
	if w == nil {
		return nil, fmt.Errorf("there is no game %q: game.describe lists the games", b.id)
	}
	return w, nil
}

func (b *building) check() (game.Check, error) {
	w, err := b.whole(b.branch)
	if err != nil {
		return game.Check{}, err
	}
	return w.Check(), nil
}

func wrong(c game.Check) string { return strings.TrimPrefix(c.File+": "+c.Message, ": ") }

// stands is how a branch stands.
func (b *building) stands(rec *branches.Record) (map[string]any, error) {
	owner := game.BranchOwner(b.id)
	changed, err := b.d.Repo.Changes(b.call.ServiceArgs, rec.Branch(), rec.Head)
	if err != nil {
		return nil, err
	}
	check, err := b.check()
	if err != nil {
		return nil, err
	}
	out := map[string]any{"game": b.id, "branch": rec.Name, "title": rec.Title, "commits": rec.Commits, "changed": names(changed), "check": check, "own": b.isMine(*rec)}
	if main, ok := branches.GetRecord(b.call.Context(), b.d.Store, b.call.Principal.TenantID, owner, live.Main); ok {
		waits, err := b.d.Repo.Changes(b.call.ServiceArgs, live.Branch{App: owner}, main.Head)
		if err != nil {
			return nil, err
		}
		if len(waits) > 0 {
			out["mainChanged"] = names(waits)
		}
	}
	r, err := gamerepo.LinkOf(b.call.ServiceArgs, b.d.Repo, b.id)
	if err != nil || r == nil {
		return out, err
	}
	out["repository"] = r.Repository
	if p := r.Branches[rec.Name].Problem; p != nil {
		out["repositoryProblem"] = p.Message
	}
	if rec.Commits > 0 {
		for _, p := range gamerepo.ReadPulls(b.call.ServiceArgs, b.d.Repo, r).Pulls {
			if p.Branch == rec.Name && p.State == "open" {
				out["pull"] = map[string]any{"number": p.Number, "title": p.Title, "url": p.URL, "draft": p.Draft}
			}
		}
	}
	return out, nil
}

func names(l []branches.PartRef) []string {
	out := []string{}
	for _, p := range l {
		n := p.Type + " " + p.ID
		if p.Removed {
			n += " (taken out)"
		}
		out = append(out, n)
	}
	return out
}

// changes reports whether a command changes what a game is made of, and may
// do so on a branch.
func changes(c live.Command) bool {
	return c.Area == live.AreaDefinitions && slices.Contains([]string{game.GameType, game.PartType, game.AreaType}, c.TargetType) && !c.Internal && !c.NoTool && !c.NoBranch
}

// refuses says why an op is none of the builder's, "" when it is: only what
// changes what a game is made of, and only this game.
func (b *building) refuses(op live.Op) string {
	c, ok := b.d.Bus.Command(op.Command)
	if !ok {
		return "there is no such command"
	}
	if !changes(c) {
		return "it does not change what a game is made of, which is all this does"
	}
	var a struct{ Game string }
	_ = json.Unmarshal(op.Args, &a)
	if a.Game != "" && a.Game != b.id || c.TargetType == game.GameType && op.Target != "" && op.Target != b.id {
		return "it is about another game than " + b.id
	}
	return ""
}

func (b *building) stack(owner string) (ops.Stack, error) {
	var s ops.Stack
	raw, _ := json.Marshal(map[string]any{"scope": "app:" + owner + "@" + b.branch})
	data, _, fail := b.d.Subscriptions.Once(b.call.ServiceArgs, "ops.stack", raw)
	if fail != nil {
		return s, fmt.Errorf("%s", fail.Message)
	}
	got, _ := json.Marshal(data)
	return s, json.Unmarshal(got, &s)
}

// whereOf is where an op shows the Builder: on the game's page at the part,
// and in the area.
func whereOf(on string, op live.Op) []apptools.Where {
	branch, id, _ := strings.Cut(on, "@")
	var a struct{ Kind, ID string }
	_ = json.Unmarshal(op.Args, &a)
	state := map[string]any{"branch": branch}
	if a.Kind != "" {
		state["part"] = strings.TrimSuffix(a.Kind+"/"+a.ID, "/")
	}
	out := []apptools.Where{{Object: "game." + id, State: state}}
	if strings.HasSuffix(op.Command, "Area") || a.Kind == "" && op.Command != "game.set" {
		out = append(out, apptools.Where{Object: "gameArea." + op.Target, State: map[string]any{"branch": branch}})
	}
	return out
}

const (
	maxFound = 6
	maxRead  = 16 << 10 // characters of one text at once
)

func texts(b *building, call tools.Call) (tools.Result, error) {
	var a struct {
		Find, Path string
		Line       int
	}
	_ = json.Unmarshal(call.Args, &a)
	if _, err := b.whole(""); err != nil {
		return tools.Result{}, err
	}
	r, err := gamerepo.LinkOf(call.ServiceArgs, b.d.Repo, b.id)
	if err != nil {
		return tools.Result{}, b.failed(err, "the game's repository cannot be read")
	}
	if r == nil {
		return tools.Result{Content: map[string]any{"texts": []any{}, "note": "The game is in no repository, so it has no design texts."}, Summary: "No design texts: the game is in no repository"}, nil
	}
	t, err := gamerepo.ReadTexts(call.ServiceArgs, b.d.Repo, r, cmp.Or(b.branch, live.Main))
	if err != nil {
		return tools.Result{}, err
	}
	seg := func(p passage) retrieval.Scored {
		title := strings.TrimPrefix(p.Path, gamerepo.DesignFolder)
		if p.Heading != "" {
			title += " › " + p.Heading
		}
		return retrieval.Scored{Segment: retrieval.Segment{SourceID: source, ID: fmt.Sprintf("%s:%s:%d", b.id, p.Path, p.From), Key: fmt.Sprintf("%s:%s:%s", b.id, p.Path, p.Heading), Title: title, Text: p.Text,
			Location: retrieval.Location{Link: t.Lines(p.Path, p.From, p.To), StartLine: p.From, EndLine: p.To, Heading: p.Heading}}}
	}
	out := map[string]any{"note": gamerepo.Quoted}
	if len(t.Left) > 0 {
		out["notRead"] = t.Left
	}
	if a.Path != "" {
		i := slices.IndexFunc(t.Texts, func(x gamerepo.Text) bool { return x.Path == a.Path || x.Path == gamerepo.DesignFolder+a.Path })
		if i < 0 {
			return tools.Result{}, fmt.Errorf("the game has no design text %q: game.texts with the game alone lists them", a.Path)
		}
		lines := strings.Split(t.Texts[i].Content, "\n")
		from := min(max(a.Line, 1), len(lines))
		to, size := from-1, 0
		for to < len(lines) && (to < from || size+len(lines[to]) < maxRead) {
			size += len(lines[to]) + 1
			to++
		}
		text := strings.ToValidUTF8(strings.Join(lines[from-1:to], "\n"), "")
		out["path"], out["from"], out["to"], out["lines"] = t.Texts[i].Path, from, to, len(lines)
		if to < len(lines) {
			out["next"] = to + 1 // the line to go on from
		}
		return tools.Result{Content: out, Segments: []retrieval.Scored{seg(passage{Path: t.Texts[i].Path, Text: text, From: from, To: to})},
			Summary: fmt.Sprintf("Read %s, lines %d to %d", t.Texts[i].Path, from, to)}, nil
	}
	var all []passage
	list := []map[string]any{}
	for _, x := range t.Texts {
		p := passagesOf(x)
		all = append(all, p...)
		heads := []string{}
		for _, q := range p {
			if q.Heading != "" && !slices.Contains(heads, q.Heading) && len(heads) < 60 {
				heads = append(heads, q.Heading)
			}
		}
		list = append(list, map[string]any{"path": x.Path, "lines": strings.Count(x.Content, "\n") + 1, "headings": heads})
	}
	if strings.TrimSpace(a.Find) == "" {
		out["texts"] = list
		return tools.Result{Content: out, Summary: fmt.Sprintf("%d design texts", len(list))}, nil
	}
	var segs []retrieval.Scored
	for _, p := range find(all, a.Find, maxFound) {
		segs = append(segs, seg(p))
	}
	if len(segs) == 0 {
		out["note"] = fmt.Sprintf("None of the %d design texts says anything about these words.", len(list))
	}
	return tools.Result{Content: out, Segments: segs, Summary: fmt.Sprintf("Found %d passages about %s", len(segs), strings.TrimSpace(a.Find))}, nil
}

func finish(b *building, call tools.Call) (tools.Result, error) {
	a, err := tools.Decode[struct {
		Message, Title, Body string
	}](call)
	if err != nil {
		return tools.Result{}, err
	}
	if strings.TrimSpace(a.Message) == "" || strings.TrimSpace(a.Title) == "" {
		return tools.Result{}, fmt.Errorf("say in message what the commit changes and why, and in title what the branch does")
	}
	var asked struct{ Asked bool }
	_ = json.Unmarshal(call.Args, &asked)
	rec, err := b.mine(asked.Asked)
	if err != nil {
		return tools.Result{}, err
	}
	check, err := b.check()
	if err != nil {
		return tools.Result{}, err
	}
	if !check.OK {
		return tools.Result{Content: map[string]any{"status": "refused", "check": check}}, fmt.Errorf("the game is not whole yet, so nothing was committed: %s. Mend it, then finish again", wrong(check))
	}
	changed, err := b.d.Repo.Changes(call.ServiceArgs, rec.Branch(), rec.Head)
	if err != nil {
		return tools.Result{}, b.failed(err, "what changed cannot be read")
	}
	if len(changed) == 0 && rec.Commits == 0 {
		return tools.Result{}, fmt.Errorf("nothing was changed on %s", b.branch)
	}
	out := map[string]any{"game": b.id, "branch": b.branch, "changed": names(changed)}
	if len(changed) > 0 {
		if w, err := gamerepo.Weigh(call.ServiceArgs, b.d.Repo, b.id, b.branch); err == nil && len(w.Says) > 0 {
			out["tell"] = w.Says
		}
		raw, _ := json.Marshal(map[string]any{"game": b.id, "branch": b.branch, "message": a.Message, "expectedHead": rec.Head})
		r := b.request(fmt.Sprintf("tool-%d", features.NewTSID()))
		r.App, r.Branch, r.Type, r.Args = "", "", "game.commit", raw
		if res := b.d.Bus.Execute(r); res.Common.Code >= 300 {
			return tools.Result{}, said(res)
		}
		if err := b.settle(); err != nil {
			return tools.Result{}, b.failed(err, "it was committed, but cannot be read back")
		}
		if rec, err = b.open(); err != nil {
			return tools.Result{}, err
		}
	}
	out["commit"] = rec.Head
	link, err := b.written(rec.Head)
	switch {
	case err != nil:
		return tools.Result{}, b.failed(err, "it was committed, but how the repository stands cannot be read")
	case link == nil:
		out["note"] = "The game is in no repository, so there is no pull request: a person merges the branch on the game's Merge tab."
		return tools.Result{Content: out, Summary: "Committed on " + b.branch}, nil
	}
	at := link.Branches[b.branch]
	if at.Problem != nil {
		out["note"] = "Committed here, but not written to " + link.Repository + ": " + at.Problem.Message
		return tools.Result{Content: out, Summary: "Committed on " + b.branch + "; the repository has a problem"}, nil
	}
	if at.Commit != rec.Head {
		out["note"] = "Committed here, and still being written to " + link.Repository + ". Finish again in a minute to open the pull request."
		return tools.Result{Content: out, Summary: "Committed on " + b.branch + "; still being written to the repository"}, nil
	}
	p, err := gamerepo.Do(call.ServiceArgs, b.d.Repo, "open", gamerepo.PullArgs{Game: b.id, Branch: b.branch, Title: &a.Title, Body: &a.Body, Draft: true, Key: fmt.Sprintf("build-%s-%s", b.id, rec.Head)})
	if err != nil {
		out["note"] = "Committed and written to " + link.Repository + ", but the pull request could not be opened: " + err.Error()
		return tools.Result{Content: out, Summary: "Committed on " + b.branch + "; no pull request yet"}, nil
	}
	out["pull"] = p
	return tools.Result{Content: out, Summary: fmt.Sprintf("Committed on %s, in pull request %d", b.branch, p.Number)}, nil
}

// written is the game's link once its repository has the branch's head, or
// said why not, or Wait is over; nil without one.
func (b *building) written(head string) (*game.Repo, error) {
	until := time.Now().Add(Wait)
	for {
		r, err := gamerepo.LinkOf(b.call.ServiceArgs, b.d.Repo, b.id)
		if err != nil || r == nil {
			return nil, err
		}
		if at := r.Branches[b.branch]; at.Commit == head || at.Problem != nil || time.Now().After(until) {
			return r, nil
		}
		select {
		case <-b.call.Context().Done():
			return nil, b.call.Context().Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func asMap(v any) map[string]any {
	raw, _ := json.Marshal(v)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out
}
