package game

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// bringBackArgs are game.bringBack's arguments: Parts none for the game
// whole.
type bringBackArgs struct {
	Commit string `json:"commit"`
	Parts  []struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	} `json:"parts"`
}

// contributeBringBack is game.bringBack (forge 393h-2): a game, or some of
// its parts and areas, put as an earlier commit has them. They are changes
// like any other, to look at, commit or undo, and no commit is taken away.
func contributeBringBack(reg *extensions.Registry, deps func() Deps) {
	states := branches.StatesOf(reg, func() branches.Deps {
		p, _ := deps().Store.(branches.Projections)
		return branches.Deps{Projections: p}
	})
	c := live.Command{
		Descriptor: extensions.Descriptor{ID: "game.bringBack", Source: source}, Title: "Bring an earlier version back",
		Description: "Puts a game, or only the parts and areas named, as an earlier commit has them (game.history lists the commits): what was changed since is as it was, what was taken out is there again and what was made since is taken out. They are changes not committed yet, undone as one; no commit is lost.",
		Area:        live.AreaDefinitions, TargetType: GameType, Projection: GamesProjector,
		Args:     json.RawMessage(`{"type":"object","properties":{"commit":{"type":"string","description":"The commit's id (game.history)"},"parts":{"type":"array","maxItems":500,"description":"Only these; the whole game when left out","items":{"type":"object","properties":{` + partTypes + `},"required":["type","id"]}}},"required":["commit"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"commit":"game_the-mill-c123","parts":[{"type":"gamePart","id":"the-mill_dialogue_miller"}]}`)},
		Events:   []string{EventChanged, EventPut, EventDeleted, EventRestored, EventLaid},
		Action:   "game.write",
		Resource: func(p features.Principal, _ live.Target) string { return Resource(p) },
		Report: func(args features.ServiceArgs, t live.Target, seq uint64) any {
			return reportOf(args, deps(), t.ID, t, seq)
		},
	}
	c.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
		var g Game
		if d.State == nil || json.Unmarshal(d.State, &g) != nil || g.Deleted || deps().Store == nil {
			return nil, noGame(d.Target.ID, "target")
		}
		var a bringBackArgs
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if !live.ValidToken(a.Commit) || branches.AppOfCommit(a.Commit) != BranchOwner(g.ID) {
			return nil, problem("commit_not_found", "args.commit", fmt.Sprintf("the game has no commit %q", a.Commit), "game.history lists them")
		}
		then, err := states(d.ServiceArgs, a.Commit)
		if err != nil {
			return nil, problem("commit_not_found", "args.commit", "the commit cannot be read: "+err.Error(), "game.history lists them")
		}
		store := live.StoreFor(d.Context(), deps().Store)
		w, err := ReadGame(d.Context(), store, d.Principal.TenantID, g.ID)
		if err != nil || w == nil {
			return nil, problem("", "", "the game cannot be read", "try again")
		}
		areas, err := standing(d.Context(), store, d.Principal.TenantID, g.ID)
		if err != nil {
			return nil, problem("", "", "the areas cannot be read: "+err.Error(), "try again")
		}

		// What is asked for: everything, or the parts named
		named := map[string]bool{}
		for _, p := range a.Parts {
			named[p.Type+"."+p.ID] = true
		}
		asked := func(typ, id string) bool { return len(named) == 0 || named[typ+"."+id] }
		files := map[string]json.RawMessage{}
		for _, p := range w.List() {
			if k, ok := story.KindOf(p.Kind); ok && asked(PartType, partTarget(g.ID, p.Kind, p.ID).ID) {
				files[k.Path(p.ID)] = json.RawMessage(`null`)
			}
		}
		old := map[string]GameArea{}
		for _, s := range then {
			if !asked(s.Type, s.ID) {
				continue
			}
			var err error
			switch s.Type {
			case GameType:
				var was Game
				if err = json.Unmarshal(s.Value, &was); err == nil {
					files[story.GameFile] = story.Paths(story.Game{ID: g.ID, Title: was.Title, Description: was.Description, Format: g.Format}, nil)[story.GameFile]
				}
			case PartType:
				var p Part
				if err = json.Unmarshal(s.Value, &p); err == nil && !p.Deleted {
					if k, ok := story.KindOf(p.Kind); ok {
						files[k.Path(p.ID)] = p.Value
					}
				}
			case AreaType:
				var was GameArea
				if err = json.Unmarshal(s.Value, &was); err == nil && !was.Deleted {
					old[s.ID] = was
				}
			}
			if err != nil {
				return nil, problem("", "args.commit", fmt.Sprintf("%s %s cannot be read as the commit has it", s.Type, s.ID), "")
			}
		}

		// The areas as they stood are taken from the commit itself, below,
		// so no file lays one out
		events, undo, ps := putFiles(d, g, w, nil, files)
		if ps != nil {
			return nil, ps
		}
		for _, id := range slices.Sorted(maps.Keys(areas)) {
			if _, there := old[id]; !there && asked(AreaType, id) {
				t := live.Target{Area: live.AreaDefinitions, Type: AreaType, ID: id}
				if _, err := d.Read(AreasProjector, t); err != nil {
					return nil, problem("", "", "the areas cannot be read", "try again")
				}
				events = append(events, live.NewEvent{Type: EventDeleted, Target: &t, Data: areaChange{}})
				undo = append(undo, live.OpOf("game.restoreArea", id, map[string]any{}))
			}
		}
		for _, id := range slices.Sorted(maps.Keys(old)) {
			was := old[id]
			t := live.Target{Area: live.AreaDefinitions, Type: AreaType, ID: id}
			raw, err := d.Read(AreasProjector, t)
			var now GameArea
			if err != nil || raw == nil || json.Unmarshal(raw, &now) != nil {
				return nil, problem("", "", "the areas cannot be read", "try again")
			}
			if now.Game != g.ID {
				continue // somebody took it out of the game
			}
			if !sameLay(now, was) {
				events = append(events, live.NewEvent{Type: EventLaid, Target: &t, Data: areaChange{Area: &was}})
				undo = append(undo, live.OpOf("game.layArea", id, layOf(now)))
			}
			if now.Name != was.Name {
				events = append(events, live.NewEvent{Type: EventChanged, Target: &t, Data: areaChange{Name: was.Name}})
				undo = append(undo, live.OpOf("game.setArea", id, map[string]any{"name": now.Name}))
			}
			if now.Deleted {
				events = append(events, live.NewEvent{Type: EventRestored, Target: &t, Data: areaChange{}})
				undo = append(undo, live.OpOf("game.deleteArea", id, map[string]any{}))
			}
		}
		if len(events) == 0 {
			return nil, problem("nothing_changed", "args", "all of it is as that commit has it", "")
		}
		d.Undo("", undo...)
		return events, nil
	}
	live.Commands.Register(reg, c)
}
