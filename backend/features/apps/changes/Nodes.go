package changes

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/replay"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// The nodes' types.
const (
	CaptureID  = "change.capture"
	RedoID     = "change.redo"
	LandID     = "change.land"
	TakeBackID = "change.takeBack"
	ByHandID   = "change.byHand"
)

var kinds = []string{"server.action", "app.trigger", "function"}

// read reads a json input into a value; empty when it is not given.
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
		return fmt.Errorf("%s is not what Capture change gives: %v", pin, err)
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

// Contribute registers the nodes that capture, land and take back a change
// to an app (forge 97c-2).
func Contribute(reg *extensions.Registry, deps func() Deps) {
	text := func(id, name, about string) cognition.Pin { return cognition.DataPin(id, name, "string", about) }
	app := text("app", "App", "The app's id")
	branch := text("branch", "Branch", "The app's branch the change was made on")
	change := cognition.DataPin("change", "Change", "json", "The change, as Capture change gave it")
	title := text("title", "Title", "What the change does, in a few words: the commit's message")
	why := text("error", "Error", "Why it failed, when it leaves by Failed")
	did := func(in cognition.Values) (Change, error) {
		var c Change
		c.App, _ = cognition.Get[string](in, "app")
		c.Branch, _ = cognition.Get[string](in, "branch")
		c.What, _ = cognition.Get[string](in, "title")
		if c.App == "" || c.Branch == "" {
			return c, fmt.Errorf("name the app and the branch the change was made on")
		}
		if c.What == "" {
			c.What = "A change"
		}
		return c, read(in, "change", &c.Did)
	}
	// A failure another try may put right fails the run, so that its job
	// tries again; any other leaves by Failed, for the person to read.
	failed := func(err error) (cognition.Values, string, error) {
		var r interface{ Retryable() bool }
		if errors.As(err, &r) && r.Retryable() {
			return nil, "", err
		}
		return cognition.Values{"error": err.Error()}, "failed", nil
	}
	// Only a person changes what everyone uses, whoever asked for it
	person := func(x *cognition.Exec) error {
		if x.Principal.Kind != features.PrincipalUser {
			return log.Code("person_only").Errorf("only a person may use a change or take one back")
		}
		return nil
	}

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CaptureID, Source: "apps", Order: 490}, Title: "Capture change", Category: "Apps", Kinds: kinds, Volatile: true,
		Description: "What was done on an app's branch since it was made, as a change that can be kept and done again on a newer version, with its size: how many parts and operations, whether it changes what data is kept, and whether it takes something away. Work taken back on the branch is left out.",
		Example:     "Capture change of the branch the builder worked on, kept in the change's record",
		Tags:        []string{"app", "branch", "change", "capture", "requirement"},
		Sample:      cognition.Values{"change": map[string]any{"app": "tasks", "ops": []any{}, "parts": []any{}}, "parts": 1, "ops": 1, "data": false, "removes": false, "unknown": false},
		Pins: cognition.Pins{In: []cognition.Pin{app, branch},
			Out: []cognition.Pin{change,
				cognition.DataPin("parts", "Parts", "number", "How many parts of the app it changes"),
				cognition.DataPin("ops", "Operations", "number", "How many operations it is made of; 0 when nothing was changed"),
				cognition.DataPin("data", "Changes data", "bool", "Whether it changes what is kept: an entity type or the sample records"),
				cognition.DataPin("removes", "Removes", "bool", "Whether it takes a page, a part, a field or another thing of the app away"),
				cognition.DataPin("unknown", "Unknown", "bool", "Whether some of it cannot be done again on another version")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			b := live.Branch{}
			b.App, _ = cognition.Get[string](in, "app")
			b.Name, _ = cognition.Get[string](in, "branch")
			c, fail := replay.Capture(x.ServiceArgs, deps().replay(), b)
			if fail != nil {
				return nil, "", log.Code(fail.ErrorCode).New(fail.Message)
			}
			w := Weigh(c)
			return cognition.Values{"change": plain(c), "parts": w.Parts, "ops": w.Ops, "data": w.Data, "removes": w.Removes, "unknown": w.Unknown}, "", nil
		},
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ByHandID, Source: "apps", Order: 489}, Title: "Changed by hand", Category: "Apps", Kinds: append([]string{"ui.handler", "data.query"}, kinds...), Volatile: true,
		Description: "What of an app somebody changed in an editor or by a tool, with no requirement that says so: everything in which the app differs from the version last taken, without what the changes given as Named did. Each thing is given once, with what differs in words, who changed it last and when, and the operations that made it. It is worked out from the app each time, as the run's person, and nothing is written. Given a change, Touched are those of them it would change too, for asking before a build writes over what somebody did by hand. Nothing is given, and May is false, for a person who may not read the app, for no app, and for an app that was made here and taken from nowhere, which has no version to tell it from.",
		Example:     "Changed by hand of Tasks, without its changes in use, listed on its requirement boards as not yet said there",
		Tags:        []string{"app", "change", "manual", "editor", "drift", "requirement", "customize"},
		Sample: cognition.Values{"hand": []any{map[string]any{"id": "h0123456789abcde", "type": "prefab", "part": "taskCard", "name": "Task card", "thing": "“estimate”",
			"lines": []any{"Text of “estimate”: “Hours”, was “Estimate”"}, "hash": "0011223344556677", "places": []any{map[string]any{"type": "prefab", "id": "taskCard", "path": "prefab:taskCard.tree.root/estimate.props.text"}},
			"pointed": "taskCard:root/estimate", "by": "1", "agent": "", "actor": "", "at": "2026-12-31T00:00:00Z", "data": false, "removes": false}}, "may": true, "touched": []any{}},
		Pins: cognition.Pins{In: []cognition.Pin{app,
			{ID: "named", Name: "Named", Type: "json", Optional: true, Description: "The changes in use that have their sentence, [{id, change}], change as Capture change gave it: what they did is left out"},
			{ID: "change", Name: "Change", Type: "json", Optional: true, Description: "A change as Capture change gave it, to learn which of the things changed by hand it would change too (Touched)"}},
			Out: []cognition.Pin{cognition.DataPin("hand", "By hand", "json", "Each thing changed by hand: [{id, type, part, name, thing, lines, hash, pointed, places: [{type, id, path}], changes, by, agent, actor, at, change, data, removes}]; id stays the same while the same thing differs, hash changes with what it holds, pointed is a page part's thing as pointing at it names it, and change is its operations as Capture change gives them"),
				cognition.DataPin("may", "May", "bool", "Whether the person may read the app"),
				cognition.DataPin("touched", "Touched", "json", "Those of them that Change changes too, as By hand gives them; empty without a change")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			id, _ := cognition.Get[string](in, "app")
			none := cognition.Values{"hand": []any{}, "may": false, "touched": []any{}}
			if id == "" {
				return none, "", nil
			}
			if authz.Check(x.Context(), x.Principal, "app.read", apps.Resource(x.Principal, id)).Err("app.read", id) != nil {
				return none, "", nil
			}
			var named []Named
			if err := read(in, "named", &named); err != nil {
				return nil, "", err
			}
			hand, err := ByHand(x.ServiceArgs, deps(), id, named)
			if err != nil {
				return nil, "", err
			}
			touched := []Hand{}
			if raw, ok := in["change"]; ok && raw != nil {
				var c replay.Change
				if err := read(in, "change", &c); err != nil {
					return nil, "", err
				}
				for _, h := range hand {
					if slices.ContainsFunc(h.Places, func(p Place) bool { return c.Touches(p.Type, p.ID, strings.TrimSuffix(p.Path, "#order")) }) {
						touched = append(touched, h)
					}
				}
			}
			return cognition.Values{"hand": list(hand), "may": true, "touched": list(touched)}, "", nil
		},
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: RedoID, Source: "apps", Order: 491}, Title: "Redo change", Category: "Apps", Kinds: kinds, Effects: true,
		Description: "Does a change again on a new branch of the app as it is now, so that it can be looked at over what others changed meanwhile. Nothing anyone uses changes. Continues by Done with the new branch, by Does not fit with the places where others changed the same thing, or by Failed with the reason. Run again, it does nothing twice.",
		Example:     "Redo change after somebody else's change was used, so its preview shows both",
		Tags:        []string{"app", "branch", "change", "replay", "rebase", "requirement"},
		Sample:      cognition.Values{"onto": "c1-o2", "misfits": []any{}},
		Pins: cognition.Pins{In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), app, branch, change, title,
			text("onto", "Onto", "The new branch's name")},
			Out: []cognition.Pin{cognition.ExecPin("done", "Done"), cognition.ExecPin("unfit", "Does not fit"), cognition.ExecPin("failed", "Failed"),
				text("onto", "Onto", "The branch it was done on"),
				cognition.DataPin("misfits", "Misfits", "json", "What does not fit, with where and why"), why}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			c, err := did(in)
			if err != nil {
				return nil, "", err
			}
			onto, _ := cognition.Get[string](in, "onto")
			if !live.ValidBranchName(onto) {
				return nil, "", fmt.Errorf("%q is no branch name", onto)
			}
			if bus.DryOf(x.Context()) != nil {
				return cognition.Values{"onto": onto, "misfits": []any{}}, "done", nil
			}
			name, r, err := Redo(x.ServiceArgs, deps(), c, onto)
			if err != nil {
				return failed(err)
			}
			out := cognition.Values{"onto": name, "misfits": list(r.Misfits)}
			if r.Status == replay.Misfits {
				return out, "unfit", nil
			}
			return out, "done", nil
		},
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: LandID, Source: "apps", Order: 492}, Title: "Use change", Category: "Apps", Kinds: kinds, Effects: true,
		Description: "Puts a change to an app into the version everyone uses: merges its branch into main, commits, publishes and installs it, as the run's person, who needs to be allowed each. When others' changes were used meanwhile it is done again over theirs first. Continues by Used with the commit that takes it back, by Does not fit, with nothing changed, or by Failed with the reason, such as work somebody left uncommitted on main, which is never published. Run again, it goes on where it stopped. An agent cannot run it.",
		Example:     "Use change when a person presses Use it on their change",
		Tags:        []string{"app", "branch", "change", "merge", "publish", "requirement"},
		Sample:      cognition.Values{"commit": "tasks-c1", "branch": "c1", "misfits": []any{}},
		Pins: cognition.Pins{In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), app, branch, change, title},
			Out: []cognition.Pin{cognition.ExecPin("used", "Used"), cognition.ExecPin("unfit", "Does not fit"), cognition.ExecPin("failed", "Failed"),
				text("commit", "Commit", "The app's commit of it, for Take change back; empty when others' changes did all of it already"),
				branch, cognition.DataPin("misfits", "Misfits", "json", "What does not fit, with where and why"), why}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			c, err := did(in)
			if err != nil {
				return nil, "", err
			}
			if err := person(x); err != nil {
				return nil, "", err
			}
			if bus.DryOf(x.Context()) != nil {
				return cognition.Values{"commit": "", "branch": c.Branch, "misfits": []any{}}, "used", nil
			}
			r, err := Land(x.ServiceArgs, deps(), c)
			if err != nil {
				return failed(err)
			}
			out := cognition.Values{"commit": r.Commit, "branch": r.Branch, "misfits": list(r.Misfits)}
			if r.Status == Misfits {
				return out, "unfit", nil
			}
			return out, "used", nil
		},
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: TakeBackID, Source: "apps", Order: 493}, Title: "Take change back", Category: "Apps", Kinds: kinds, Effects: true,
		Description: "Takes one commit of an app's main back, a change's or an update's, and publishes and installs the app without it, as the run's person. What came after it stays. Continues by Taken back, by Something stands on it, with nothing changed, naming the later changes and the places, or by Failed with the reason. An agent cannot run it.",
		Example:     "Take change back when a person presses Take back on a change that is used",
		Tags:        []string{"app", "change", "undo", "revert", "publish", "requirement"},
		Sample:      cognition.Values{"commit": "tasks-c2", "standing": []any{}, "places": []any{}},
		Pins: cognition.Pins{In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), app, text("commit", "Commit", "The commit Use change gave"), title,
			{ID: "later", Name: "Later", Type: "json", Optional: true, Description: "The changes used after it, [{id, change}], to name those that stand on it"}},
			Out: []cognition.Pin{cognition.ExecPin("taken", "Taken back"), cognition.ExecPin("stands", "Something stands on it"), cognition.ExecPin("failed", "Failed"),
				text("commit", "Commit", "The commit that took it back"),
				cognition.DataPin("standing", "Standing", "json", "The ids, of those given as Later, that stand on it"),
				cognition.DataPin("places", "Places", "json", "Where, in words"), why}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			app, _ := cognition.Get[string](in, "app")
			commit, _ := cognition.Get[string](in, "commit")
			what, _ := cognition.Get[string](in, "title")
			var later []Later
			if err := read(in, "later", &later); err != nil {
				return nil, "", err
			}
			if app == "" || commit == "" {
				return nil, "", fmt.Errorf("name the app and the commit to take back")
			}
			if err := person(x); err != nil {
				return nil, "", err
			}
			if what == "" {
				what = "Taken back"
			}
			if bus.DryOf(x.Context()) != nil {
				return cognition.Values{"commit": "", "standing": []any{}, "places": []any{}}, "taken", nil
			}
			r, err := TakeBack(x.ServiceArgs, deps(), app, commit, what, later)
			if err != nil {
				return failed(err)
			}
			return cognition.Values{"commit": r.Commit, "standing": list(r.Standing), "places": list(r.Places)}, r.Status, nil
		},
	})
}
