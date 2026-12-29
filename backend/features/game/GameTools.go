package game

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	chronicletools "github.com/SgtFlame/foundation/backend/features/chronicle/tools"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// PartKind is what game.partKinds tells of a kind of part.
type PartKind struct {
	Kind        string          `json:"kind"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Fields      string          `json:"fields,omitempty"` // {name: type}, a ? after what may be left out
	Schema      *story.Schema   `json:"schema,omitempty"` // the same for a form
	Folder      string          `json:"folder,omitempty"` // where its files are in the game's folder
	One         bool            `json:"one,omitempty"`    // a game has one, with no id
	Example     json.RawMessage `json:"example,omitempty"`
}

// SampleFiles is the sample game's folder, for what tests games as files.
func SampleFiles() fs.FS {
	files, _ := fs.Sub(packageFiles, "packages/sample")
	return files
}

// PartKinds are the kinds of part, each with an example from the sample.
func PartKinds() []PartKind {
	examples := map[string]json.RawMessage{}
	_, parts, _ := story.Files(SampleFiles())
	for _, p := range parts {
		if examples[p.Kind] == nil || len(p.Value) < len(examples[p.Kind]) {
			examples[p.Kind] = p.Value
		}
	}
	out := make([]PartKind, len(story.Kinds))
	for i, k := range story.Kinds {
		out[i] = PartKind{Kind: k.ID, Title: k.Title, Description: k.Description, Fields: k.Fields(), Schema: k.Schema(), Folder: k.Folder, One: k.Single, Example: examples[k.ID]}
	}
	return out
}

func contributeGameTools(reg *extensions.Registry, deps func() Deps) {
	mayRead := func(call tools.Call) (live.Store, error) {
		res := Resource(call.Principal)
		if err := authz.Check(call.Context(), call.Principal, "game.read", res).Err("game.read", res); err != nil {
			return nil, fmt.Errorf("you may not see games here")
		}
		if store := deps().Store; store != nil {
			return store, nil
		}
		return nil, fmt.Errorf("games are not available")
	}
	content := func(v any) map[string]any {
		raw, _ := json.Marshal(v)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return out
	}
	tools.Tools.Register(reg, tools.Tool{
		Descriptor: extensions.Descriptor{ID: "game.describe", Source: source}, Title: "Describe a game", Effect: tools.EffectRead, App: App,
		Description: "Describes a story game: its title, the ids of its parts by kind (its steps, dialogues, items, places), its areas (read one with game.describeArea), the order its steps are played in, and whether it is whole, with the first thing wrong when it is not. Without a game, lists the games. Read a part with game.readPart, and change the game with game.putPart, game.changePart and game.removePart.",
		Input:       json.RawMessage(`{"type":"object","properties":{"game":{"type":"string","description":"The game's id; leave it out to list the games"},` + branchParam + `}}`),
		Run: func(call tools.Call) (tools.Result, error) {
			a, err := tools.Decode[gameParams](call)
			if err != nil {
				return tools.Result{}, err
			}
			store, err := mayRead(call)
			if err != nil {
				return tools.Result{}, err
			}
			if a.Game == "" {
				games, err := listGames(call, store)
				if err != nil {
					log.Error(call.Context(), err, "cannot list the games")
					return tools.Result{}, fmt.Errorf("the games cannot be read")
				}
				return tools.Result{Content: content(map[string]any{"games": games}), Summary: fmt.Sprintf("%d games", len(games))}, nil
			}
			if err := badBranch(a.Branch); err != nil {
				return tools.Result{}, err
			}
			on := onBranch(store, a.Game, a.Branch)
			w, err := ReadGame(call.Context(), on, call.Principal.TenantID, a.Game)
			if err != nil {
				log.Error(call.Context(), err, "cannot read game %s", a.Game)
				return tools.Result{}, fmt.Errorf("the game cannot be read")
			}
			if w == nil {
				return tools.Result{}, fmt.Errorf("there is no game %q", a.Game)
			}
			off, err := switchedOff(call.ServiceArgs)
			if err != nil {
				return tools.Result{}, err
			}
			ids, lines, left := map[string][]string{}, []story.Line{}, 0
			for _, p := range w.List() {
				if off(p) {
					left++
					continue
				}
				if p.ID != "" {
					ids[p.Kind] = append(ids[p.Kind], p.ID)
				}
				if p.Kind == "line" {
					var l story.Line
					_ = json.Unmarshal(p.Value, &l)
					lines = append(lines, l)
				}
			}
			areas, err := areasOf(call, on, a.Game)
			if err != nil {
				log.Error(call.Context(), err, "cannot read the areas of game %s", a.Game)
				return tools.Result{}, fmt.Errorf("the game's areas cannot be read")
			}
			check := w.Check()
			state := "whole"
			if !check.OK {
				state = "not whole: " + strings.TrimPrefix(check.File+": "+check.Message, ": ")
			}
			told := map[string]any{"game": w.Game, "parts": ids, "areas": areas, "lines": lines, "check": check}
			if left > 0 {
				told["leftOut"] = fmt.Sprintf("%d lore or map parts, whose Chronicles are switched off in this workspace; the person can switch them on in the Context view", left)
			}
			return tools.Result{Content: content(told),
				Summary: fmt.Sprintf("**%s**: %d parts, %s", w.Game.Title, len(w.Parts), state)}, nil
		},
	})
	tools.Tools.Register(reg, tools.Tool{
		Descriptor: extensions.Descriptor{ID: "game.readPart", Source: source}, Title: "Read a part of a game", Effect: tools.EffectRead, App: App,
		Description: "Reads one part of a story game whole: a step, a dialogue, an item, a place, or its rules.",
		Input:       json.RawMessage(`{"type":"object","properties":{` + partSchema + `,` + branchParam + `},"required":["game","kind"]}`),
		Run: func(call tools.Call) (tools.Result, error) {
			a, err := tools.Decode[partArgs](call)
			if err != nil {
				return tools.Result{}, err
			}
			store, err := mayRead(call)
			if err != nil {
				return tools.Result{}, err
			}
			k, ok := story.KindOf(a.Kind)
			if !ok || k.Single != (a.ID == "") || !live.ValidToken(PartID(a.Game, a.Kind, a.ID)) {
				return tools.Result{}, fmt.Errorf("give the game, the kind (game.partKinds lists them) and the part's id, which rules and play do not have")
			}
			if err := badBranch(a.Branch); err != nil {
				return tools.Result{}, err
			}
			store = onBranch(store, a.Game, a.Branch)
			g, ok, err := store.Get(call.Context(), call.Principal.TenantID, GamesProjector, GameType+"."+a.Game)
			w := &WholeGame{Parts: map[string]Part{}}
			if err == nil && ok {
				w.take(a.Game, &live.Entry{Value: g}, false)
			}
			if err == nil && w.Game.ID == "" {
				return tools.Result{}, fmt.Errorf("there is no game %q", a.Game)
			}
			v, ok, err := store.Get(call.Context(), call.Principal.TenantID, PartsProjector, partTarget(a.Game, a.Kind, a.ID).Key())
			if err != nil {
				log.Error(call.Context(), err, "cannot read a part of game %s", a.Game)
				return tools.Result{}, fmt.Errorf("the part cannot be read")
			}
			var p Part
			if !ok || json.Unmarshal(v.Value, &p) != nil || p.Deleted {
				return tools.Result{}, fmt.Errorf("the game has no %s %q", a.Kind, a.ID)
			}
			off, err := switchedOff(call.ServiceArgs)
			if err != nil {
				return tools.Result{}, err
			}
			if off(p) {
				return tools.Result{}, chronicletools.ErrSwitchedOff
			}
			if p.Kind == "map" {
				whole, err := ReadGame(call.Context(), store, call.Principal.TenantID, a.Game)
				if err != nil || whole == nil {
					log.Error(call.Context(), err, "cannot read game %s", a.Game)
					return tools.Result{}, fmt.Errorf("the game cannot be read")
				}
				p.Value = mapForModel(p.Value, func(lore string) bool { return off(whole.Parts["lore/"+lore]) })
			}
			return tools.Result{Content: content(p), Summary: "Read " + k.Path(a.ID)}, nil
		},
	})
	tools.Tools.Register(reg, tools.Tool{
		Descriptor: extensions.Descriptor{ID: "game.partKinds", Source: source}, Title: "The kinds of part of a game", Effect: tools.EffectNone, App: App,
		Description: "Lists the kinds of thing a story game is made of (step, scene, dialogue, item, place, creature, card and more) and what each is; for one kind, also the fields it holds and an example. Read it before writing a part with game.putPart.",
		Input:       json.RawMessage(`{"type":"object","properties":{"kind":{"type":"string","description":"One kind, with its fields and an example"}}}`),
		Run: func(call tools.Call) (tools.Result, error) {
			a, err := tools.Decode[gameParams](call)
			if err != nil {
				return tools.Result{}, err
			}
			kinds := PartKinds()
			for i := range kinds {
				kinds[i].Schema = nil // fields says it shorter
			}
			if a.Kind != "" {
				i := slices.IndexFunc(kinds, func(k PartKind) bool { return k.Kind == a.Kind })
				if i < 0 {
					return tools.Result{}, fmt.Errorf("a game has no parts of the kind %q", a.Kind)
				}
				return tools.Result{Content: content(kinds[i]), Summary: kinds[i].Title}, nil
			}
			for i := range kinds {
				kinds[i].Fields, kinds[i].Example = "", nil
			}
			return tools.Result{Content: content(map[string]any{"kinds": kinds}), Summary: fmt.Sprintf("%d kinds", len(kinds))}, nil
		},
	})
}

// switchedOff tells of a part whether it is the game's side of an entry of a
// story bible that is switched off in the workspace the call was asked for
// in, which no model is given there (forge 394b-3).
func switchedOff(args features.ServiceArgs) (func(Part) bool, error) {
	off, err := chronicle.SwitchedOff(args)
	if err != nil {
		log.Error(args.Context(), err, "cannot tell which Chronicles are switched off")
		return nil, fmt.Errorf("which Chronicles are switched on here cannot be told now, so the game's lore cannot be read")
	}
	return func(p Part) bool {
		var l struct{ Entry string }
		if len(off) == 0 || p.Kind != "lore" && p.Kind != "map" || json.Unmarshal(p.Value, &l) != nil {
			return false
		}
		n, _ := strconv.ParseUint(l.Entry, 10, 64)
		return n != 0 && off[n]
	}, nil
}

// forReader is a game as f's reader is given its parts: whole, but for a
// connected program without what is switched off, and with maps as a tool
// gives them (forge 77g).
func forReader(f live.Feed, w *WholeGame) (*WholeGame, error) {
	if !dataclass.IsForModel(f.Context()) {
		return w, nil
	}
	off, err := switchedOff(f.Args())
	if err != nil {
		return nil, err
	}
	out := *w
	out.Parts = maps.Clone(w.Parts)
	maps.DeleteFunc(out.Parts, func(_ string, p Part) bool { return off(p) })
	for key, p := range out.Parts {
		if p.Kind == "map" {
			p.Value = mapForModel(p.Value, func(lore string) bool { return off(w.Parts["lore/"+lore]) })
			out.Parts[key] = p
		}
	}
	return &out, nil
}

// mapForModel is a map without its land, which is thousands of numbers and
// nothing to read, and without the pins of what is left out.
func mapForModel(value json.RawMessage, left func(lore string) bool) json.RawMessage {
	var m story.Map
	if json.Unmarshal(value, &m) != nil {
		return value
	}
	for _, grid := range []*string{&m.Land, &m.Lakes, &m.Woods} {
		if *grid != "" {
			*grid = "(kept, and not shown here)"
		}
	}
	m.Lines = slices.DeleteFunc(m.Lines, func(l story.MapLine) bool { return l.Name == "" })
	for i := range m.Lines { // where it begins and ends says enough
		if p := m.Lines[i].Points; len(p) > 2 {
			m.Lines[i].Points = [][2]float64{p[0], p[len(p)-1]}
		}
	}
	for lore := range m.Pins {
		if left(lore) {
			delete(m.Pins, lore)
		}
	}
	if left(m.Of) {
		m.Of = ""
	}
	out, err := json.Marshal(m)
	if err != nil {
		return value
	}
	return out
}

func listGames(call tools.Call, store live.Store) ([]Game, error) {
	ctx, stop := context.WithCancel(call.Context())
	defer stop()
	w, err := store.Watch(ctx, call.Principal.TenantID, GamesProjector, GameType+".*")
	if err != nil {
		return nil, err
	}
	out := []Game{}
	for e := range w {
		if e == nil {
			return out, nil
		}
		var g Game
		if !e.Deleted && json.Unmarshal(e.Value.Value, &g) == nil && !g.Deleted {
			out = append(out, g)
		}
	}
	return nil, ctx.Err()
}

// AreaName is an area of a game in brief.
type AreaName struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	PieceSet string `json:"pieceSet"`
	Part     string `json:"part,omitempty"` // the part of the game it is
}

func areasOf(call tools.Call, store live.Store, game string) ([]AreaName, error) {
	ctx, stop := context.WithCancel(call.Context())
	defer stop()
	w, err := store.Watch(ctx, call.Principal.TenantID, AreasProjector, AreaType+".*")
	if err != nil {
		return nil, err
	}
	out := []AreaName{}
	for e := range w {
		if e == nil {
			slices.SortFunc(out, func(a, b AreaName) int { return strings.Compare(a.ID, b.ID) })
			return out, nil
		}
		var a GameArea
		if !e.Deleted && json.Unmarshal(e.Value.Value, &a) == nil && !a.Deleted && a.Game == game {
			out = append(out, AreaName{ID: a.ID, Name: a.Name, PieceSet: a.PieceSet, Part: a.Part})
		}
	}
	return nil, ctx.Err()
}
