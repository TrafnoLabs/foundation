package branches

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Owner is a kind of thing that has branches (forge 393c-4). An app is
// one; a feature whose definitions belong together, as a game's do, adds
// its own on the apps.branchOwner point. Its branches, commits and merges
// are kept, read and worked out as an app's are, under the name
// Prefix+id, which no app can have.
type Owner struct {
	extensions.Descriptor // ID is its noun (game): its argument in commands, and what their names begin with (game.commit)
	// Prefix begins the names its branches are kept under; it is one of
	// apps.KeptPrefixes.
	Prefix string
	// Type and Projector are its own definition's: an owner without one
	// there has no branches.
	Type, Projector string
	// Types are the branchable types its branches hold, no other owner's.
	Types []string
	// Owns reports whether target t, with value v, is one of id's; Makes
	// whether t, which is not there yet, would be.
	Owns  func(id string, t live.Target, v json.RawMessage) bool
	Makes func(id string, t live.Target) bool
	// Resource is what Read and Write, the actions, are checked on.
	Resource    func(p features.Principal, id string) string
	Read, Write string
	// Land is a part's state as a merge or a discard puts it on a branch
	// whose draft holds now: state, or gone when it is nil.
	Land func(typ string, state, now json.RawMessage) (json.RawMessage, error)
	// Wrong says why a part two branches changed cannot be as they are
	// merged, "" when it can.
	Wrong func(t live.Target, state json.RawMessage) string
	// Keeps, when set, is asked before a commit is made on a branch, and
	// before a merge into it is prepared or lands: it says why the branch
	// takes none (forge 393g). merge is the merge committed or landed, ""
	// for a person's own commit.
	Keeps func(d live.Decision, id, branch, merge string) []live.Problem
	// Committed, when set, hears of a commit as it is decided, to enqueue
	// what follows from it (forge 393g).
	Committed func(d live.Decision, id string, c Commit) []live.Problem
	// Cleared, when set, hears that what was not committed on a branch went
	// to a new one, so nothing of it waits there any more.
	Cleared func(d live.Decision, id, branch string) []live.Problem
	// Whole are the types whose states a comparison gives whole, both sides,
	// beside what changed (forge 393h-2): an area is drawn, not told.
	Whole []string
	// Commands and Queries are its own, by their names without the noun
	// (branch.create, history); one left out is not offered.
	Commands, Queries map[string]Text
}

// Text is a command's or a query's words.
type Text struct {
	Title, Description, Args, Example string
}

// Owners is the apps.branchOwner point.
var Owners = extensions.NewPoint[Owner]("apps.branchOwner", "What has branches beside apps: which definitions are its own, and how a merge puts them together (forge 393c-4)")

// appOwner is an app: it owns the branchable types nobody else does.
var appOwner = Owner{
	Descriptor: extensions.Descriptor{ID: "app", Source: "apps"}, Type: appType, Projector: appProjector,
	Resource: apps.Resource, Read: "app.read", Write: "app.write",
	Owns: func(id string, t live.Target, v json.RawMessage) bool {
		if t.Type == appType {
			return t.ID == id
		}
		// Asked of every part a server holds: most do not hold the name at all
		owner := apps.Owner(id)
		return bytes.Contains(v, []byte(strconv.Quote(owner))) && ownerOf(v) == owner
	},
	Makes: func(id string, t live.Target) bool { return t.Type != appType || t.ID == id },
}

func (o Owner) isApp() bool { return o.ID == appOwner.ID }

// id is the owner's own id, of the name its branches are kept under.
func (o Owner) id(name string) string { return strings.TrimPrefix(name, o.Prefix) }

// who is the owner in a sentence: the app tasks.
func (o Owner) who(name string) string { return o.ID + " " + o.id(name) }

// resource is what its actions are checked on.
func (o Owner) resource(p features.Principal, name string) string { return o.Resource(p, o.id(name)) }

// named are arguments with the name the owner's branches are kept under as
// app, from its own argument.
func (o Owner) named(raw json.RawMessage) json.RawMessage {
	if o.isApp() {
		return raw
	}
	var a map[string]json.RawMessage
	var id string
	if json.Unmarshal(raw, &a) != nil || a == nil {
		return raw
	}
	if json.Unmarshal(a[o.ID], &id) != nil || id == "" {
		delete(a, "app")
	} else {
		a["app"], _ = json.Marshal(o.Prefix + id)
	}
	out, _ := json.Marshal(a)
	return out
}

// ownerNamed is the kind of owner whose branches are kept under name.
func ownerNamed(reg *extensions.Registry, name string) Owner {
	for _, o := range Owners.All(reg) {
		if strings.HasPrefix(name, o.Prefix) {
			return o
		}
	}
	return appOwner
}

// has reports whether the branches kept under name are this kind's, so an
// app's commands never reach a game's.
func (o Owner) has(reg *extensions.Registry, name string) bool {
	return ownerNamed(reg, name).ID == o.ID
}

// parts are the branchable projectors and types its branches hold.
func (o Owner) parts(reg *extensions.Registry) [][2]string {
	var others []string
	for _, x := range Owners.All(reg) {
		others = append(others, x.Types...)
	}
	var out [][2]string
	for _, pr := range live.Projectors.All(reg) {
		if !pr.Branchable {
			continue
		}
		for _, t := range pr.Types {
			if o.isApp() && !slices.Contains(others, t) || slices.Contains(o.Types, t) {
				out = append(out, [2]string{pr.ID, t})
			}
		}
	}
	return out
}

// holds reports whether its branches hold parts of type typ.
func (o Owner) holds(reg *extensions.Registry, typ string) bool {
	return slices.ContainsFunc(o.parts(reg), func(p [2]string) bool { return p[1] == typ })
}
