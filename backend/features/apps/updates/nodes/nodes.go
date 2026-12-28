// Package nodes are the nodes that look at an update of a packaged
// application and take it, change by change (forge 97d-1,
// documentation/Apps.md › Built in forge 97d-1).
package nodes

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appcatalogservice"
	"github.com/SgtFlame/foundation/backend/features/apps/updates"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

var log = apps.Log.Tags("updates")

// The nodes' types.
const (
	ReviewID = "update.review"
	TakeID   = "update.take"
)

var kinds = []string{"server.action", "app.trigger", "function"}

func read(in cognition.Values, pin string, into any) error {
	v := in[pin]
	if v == nil || v == "" {
		return nil
	}
	raw, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(raw, into)
	}
	if err != nil {
		return fmt.Errorf("%s is not what it should be: %v", pin, err)
	}
	return nil
}

func plain(v any) any {
	raw, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}

func list[T any](v []T) any {
	if len(v) == 0 {
		return []any{}
	}
	return plain(v)
}

// asked is what both nodes are given.
type asked struct {
	app    string
	choice updates.Choice
	picks  []updates.Pick
}

func askedOf(in cognition.Values) (a asked, err error) {
	a.app, _ = cognition.Get[string](in, "app")
	if a.app == "" {
		return a, fmt.Errorf("name the application")
	}
	a.choice.Decided, _ = cognition.Get[bool](in, "decided")
	a.choice.Back, _ = cognition.Get[bool](in, "back")
	if err = read(in, "changes", &a.choice.Changes); err != nil {
		return a, err
	}
	if err = read(in, "declined", &a.choice.Declined); err != nil {
		return a, err
	}
	err = read(in, "picks", &a.picks)
	for i := range a.picks {
		if a.picks[i].App == "" {
			a.picks[i].App = a.app
		}
	}
	return a, err
}

// Contribute registers the nodes.
func Contribute(reg *extensions.Registry, service func() appcatalogservice.Service) {
	opt := func(id, name, typ, about string) cognition.Pin {
		return cognition.Pin{ID: id, Name: name, Type: typ, Optional: true, Description: about}
	}
	shared := []cognition.Pin{
		cognition.DataPin("app", "App", "string", "The application's id"),
		opt("changes", "Changes", "json", "The update as changes a person takes or leaves, [{id, places: [{type, id, path}]}], places as Review update gives them"),
		opt("declined", "Declined", "json", "The ids of the changes left out"),
		opt("decided", "Decided", "bool", "Whether a person chose: then all but Declined is taken; else what was left of the last update stays left while it is the same"),
		opt("picks", "Picks", "json", "Where both changed one thing, which stays, [{type, id, path, yours}]"),
		opt("back", "Take back", "bool", "Take the last update back, keeping what was changed here since"),
	}
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ReviewID, Source: "apps", Order: 494}, Title: "Review update", Category: "Apps", Kinds: kinds,
		Description: "What updating an installed application to the version this server has would do, as the run's person, who needs app.install: the places it changes, what is new in words, what was changed here and is kept, and where both changed one thing. Given the update's Changes and those Declined it is worked out without them, naming in Along the others that cannot stand without one that is left out. Nothing anyone uses changes; with Show on, the application as it would be is put on a branch of its own for a preview.",
		Example:     "Review update of Tasks each time a person accepts or declines one of its changes, shown beside the page as it is",
		Tags:        []string{"app", "update", "upgrade", "review", "decline", "merge", "requirement"},
		Sample: cognition.Values{"update": true, "digest": "0011223344556677", "places": []any{map[string]any{"type": "prefab", "id": "taskCard", "path": "prefab:taskCard.template.children[estimate]"}},
			"new": []any{}, "yours": []any{}, "clashes": []any{}, "along": []any{}, "why": []any{}, "always": []any{}, "libraries": []any{}},
		Pins: cognition.Pins{In: append(append([]cognition.Pin{}, shared...),
			opt("mine", "Mine", "json", "The changes made here that are in use, [{id, change}], to name in the clashes; what they changed is left out of Yours"),
			opt("stage", "Show on", "string", "A branch of the application, whose name begins with update-, to show the result on"),
			opt("work", "To change", "bool", "Show on is a new branch that a change is made on over the update; one that is there stays as it is")),
			Out: []cognition.Pin{
				cognition.DataPin("update", "Update", "bool", "Whether this server has a newer version than was last taken"),
				cognition.DataPin("digest", "Digest", "string", "The version's digest"),
				cognition.DataPin("places", "Places", "json", "Everywhere it differs from what was last taken, whatever is declined: [{type, id, path}]"),
				cognition.DataPin("new", "New", "json", "What it brings, in words: [{type, id, part, lines, more}]"),
				cognition.DataPin("yours", "Yours", "json", "What was changed here and stays, as New"),
				cognition.DataPin("clashes", "Clashes", "json", "Where both changed one thing and none was picked: [{type, id, path, part, what, before, yours, theirs, change, changes}], changes being those given as Mine that go together there and change the last of them"),
				cognition.DataPin("along", "Along", "json", "The ids of the other changes that are left out with those declined, since they need them"),
				cognition.DataPin("why", "Why", "json", "What would be wrong even so; empty when it can be taken"),
				cognition.DataPin("always", "Always", "json", "What it changes outside every one of Changes, as New"),
				cognition.DataPin("libraries", "Libraries", "json", "The same for each library under it that was changed here: [{app, name, new, yours, clashes}]"),
			}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			a, err := askedOf(in)
			if err != nil {
				return nil, "", err
			}
			args := appcatalogservice.ReviewUpdateArgs{ServiceArgs: x.ServiceArgs, App: a.app, TenantID: x.Principal.TenantID, Picks: a.picks, Choice: a.choice}
			if err := read(in, "mine", &args.Mine); err != nil {
				return nil, "", err
			}
			args.Stage, _ = cognition.Get[string](in, "stage")
			args.Work, _ = cognition.Get[bool](in, "work")
			if args.Stage != "" && !strings.HasPrefix(args.Stage, branches.StagePrefix) {
				return nil, "", fmt.Errorf("the branch to show it on begins with %s", branches.StagePrefix)
			}
			if bus.DryOf(x.Context()) != nil {
				args.Stage = ""
			}
			resp := service().ReviewUpdate(args)
			if resp.Common.Code >= 300 {
				return nil, "", log.Code(resp.Common.ErrorCode).New(resp.Common.Message)
			}
			out := cognition.Values{"update": resp.Update, "digest": "", "places": []any{}, "new": []any{}, "yours": []any{}, "clashes": []any{}, "along": []any{}, "why": []any{}, "always": []any{}, "libraries": []any{}}
			var under []updates.Review
			for _, r := range resp.Apps {
				if r.App != a.app {
					under = append(under, r)
					continue
				}
				out["digest"], out["places"], out["new"], out["yours"], out["clashes"] = r.Digest, list(r.Places), list(r.New), list(r.Yours), list(r.Clashes)
				out["along"], out["why"], out["always"] = list(r.Along), list(r.Why), list(r.Always)
			}
			out["libraries"] = list(under)
			return out, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: TakeID, Source: "apps", Order: 495}, Title: "Take update", Category: "Apps", Kinds: kinds, Effects: true,
		Description: "Takes an installed application to the version this server has, as Review update worked it out, or the last update back: what was changed here stays, what was Declined is left out and offered again with the next version, and the libraries under it are updated with it. Continues by Taken, by Clashes, with nothing changed, where both changed one thing and none was picked, or by Failed with the reason. Run again it does nothing twice. Only a person who has app.install takes one.",
		Example:     "Take update of Tasks when an approver presses Update",
		Tags:        []string{"app", "update", "upgrade", "decline", "undo", "publish", "requirement"},
		Sample:      cognition.Values{"error": ""},
		Pins: cognition.Pins{In: append([]cognition.Pin{cognition.ExecPin(cognition.Then, "")}, shared...),
			Out: []cognition.Pin{cognition.ExecPin("taken", "Taken"), cognition.ExecPin("clashes", "Clashes"), cognition.ExecPin("failed", "Failed"),
				cognition.DataPin("error", "Error", "string", "Why not, when it leaves by Clashes or Failed")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			a, err := askedOf(in)
			if err != nil {
				return nil, "", err
			}
			if x.Principal.Kind != features.PrincipalUser {
				return nil, "", log.Code("person_only").Errorf("only a person takes an update or takes one back")
			}
			if bus.DryOf(x.Context()) != nil {
				return cognition.Values{"error": ""}, "taken", nil
			}
			resp := service().Install(appcatalogservice.InstallArgs{ServiceArgs: x.ServiceArgs, App: a.app, TenantID: x.Principal.TenantID, Update: true, Picks: a.picks, Choice: a.choice})
			switch {
			case resp.Common.Code < 300:
				return cognition.Values{"error": ""}, "taken", nil
			case resp.Common.Code >= 500:
				return nil, "", log.Code(resp.Common.ErrorCode).New(resp.Common.Message)
			case resp.Common.ErrorCode == "update_clashes":
				return cognition.Values{"error": resp.Common.Message}, "clashes", nil
			}
			return cognition.Values{"error": resp.Common.Message}, "failed", nil
		},
	})
}
