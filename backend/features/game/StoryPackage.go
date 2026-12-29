package game

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"maps"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// The story's package (features/game/story): its steps, dialogues,
// scenes, items, places and what its mechanics are made of as files, one
// folder to a game. The sample is built in, for areas of no game; the server reads what may be reached
// and gathered from it, and gives it to the browser, whose engine holds no
// text of its own for it.

//go:embed packages
var packageFiles embed.FS

// StoryPackageID is the Story package node.
const StoryPackageID = "game.storyPackage"

// storyPackage is what plays where there is no game: the sample's story in
// an area, and the small invented world in a world.
var storyPackage = func() *story.Package {
	p, w := *loadPackage("sample"), loadPackage("salt")
	p.World, p.Designs, p.Blocks, p.Contracts = w.World, w.Designs, w.Blocks, w.Contracts
	p.Materials, p.Recipes, p.Tools = w.Materials, w.Recipes, w.Tools
	// the world's goals and words; the story's play is its main line's
	p.Lines, p.Steps, p.Scenes = both(p.Lines, w.Lines), both(p.Steps, w.Steps), both(p.Scenes, w.Scenes)
	return &p
}()

// both is the parts of two packages, which may not use an id twice.
func both[T any](a, b map[string]T) map[string]T {
	out := maps.Clone(a)
	for id, v := range b {
		if _, ok := out[id]; ok {
			panic("game: two built-in packages have a part " + id)
		}
		out[id] = v
	}
	return out
}

// BuiltIn is the package that plays where there is no game.
func BuiltIn() *story.Package { return storyPackage }

func loadPackage(id string) *story.Package {
	files, err := fs.Sub(packageFiles, "packages/"+id)
	if err != nil {
		panic(err)
	}
	p, err := story.Load(files)
	if err != nil {
		panic("game: packages/" + id + "/" + err.Error())
	}
	return p
}

func contributePackage(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.package", Source: source}, Title: "A story's package",
		Description: "What a story game is made of, whole, as a player's browser plays it: a game made here when game names it (sent again when it changed and is whole, as game.check says; null until it is), else the built-in one. Each by id: {id, title, description, format, lines: {<id>: {title, main?, steps (in order)}}, steps: {<id>: {title, how, ready? (when it can be reached; else once the one before it was), gives?, spends? ({<item>: n}, the first time), says?, then? {step, after (seconds), sound?} (one that follows by itself)}}, scenes: {<id>: {kind: captions {lines, every (seconds), step (reached after the last)} or texts {texts: {<name>: text}} (words said in place of the engine's own, which are plain: the scene's id is opening, light, card, body, stillness, cooking, herbal, sleep, dream, reading, notes, almanac, fight, defence or hints for a story, and world, ships, buildings, making, wilds or outpost for a world) or pages {lines, step, asleep? (when it comes to a sleeper)} or reading {with (the dialogue it takes the place of), cards, tells: [{id, label, answer}], step}, when?}}, items: {<id>: {title, note?, color?, gathered?: {at, order}, effect?, mends? (sleep takes it away)}}, dialogues, rules: {clock, moons, hum, body, reading, senses} (the numbers of its mechanics), play (which mechanics it has and the step each opens from and reaches: {begins, road, fight, rest, sleep, card, body, stillness, cook, herbal, almanac, notes, focus, greets, raider}; one left out is not played), creatures: {<id>: {title, color, hp, vitalOnly?, speed, reach, clawEvery, claw, tell}} (the foes: a person of that kind is one), and what they are made of: cards, dishes, notes, links, wards, senses, finds, companions, nights ({title, hour, step? (reached when it comes), holds? (the step it waits for), here? (only in a blessed place), far, come, begins?, says?, lost}); and where it happens: areas (each known by start, inside, empty, with a dialogue or called a name, with a layout to make one from), places (in an area, found by its pieces: at; does, says, gather), props (what stands at a place and when) and models (their shapes); and lore ({<id>: {title, kind, text, known? (when the player may read it; from the start without)}}, only what a player may read, with what of the game it is: dialogues, companions, creatures, areas, places, items, models)}. An effect is {speed?, chill?, cook? (each times), hum? (more), reveal?, ache?, when?}. A world's goals are the line its world.goals names, whose steps have reached in place of ready: what says it is done, reading walked, flown, food, laid.<design>, built.<design>, handedIn.<contract>, pack.<material> and hold.<material>. ready and when read done.<step>, items.<item>, told, day, hour, night, dark, greater and lesser (how much of each moon is lit). A game with a world to build in has world ({goals? (a line's id), outpost: {name, title, line, contracts (in order)}, and how its worlds are made, each left out when there is none: planet {at, radius, hills, soil, air, color, sea?}, asteroids {least, most, from, to, ore, pull}, wrecks {design, count, near, far, work, gives, finds?: [{block, gives?, manual?, says}]}, crop {title, ripe, apart, food}, herd {title, groups, each, food, back}, fish {title, food}, surge {title, every, lasts, drones, hit, gives}, turret {range, every}, body {air, refill, fed, ration, choke, starve, recover}, jump {charge, height}, landing {height, seconds}}), blocks ({<id>: {title, mass, color, glow?, shape?, does?, cost?, assembled?}}), designs (ships and buildings: {<id>: {title, description, blockSize, blocks: [{type, at, push?}], static?, lift?, crew?, chip? (its blocks cost what they cost), needsBay?, launchesFrom?, ground?, opens?: {with?, skill?, level?, says}, can?: {bed, bench, forge, fabricator, store, assembler, arms, bay, pad or tower: {at?, alone?, power?}}}}) and contracts ({<id>: {title, description, skill, xp, needs?: {complete?, jump?, hold?, pack?}, design?, unlocks?, job?, level?}}), materials ({<id>: {title, many?, kind: ground, vein, bulk, part or thing, order, color?, found?, most?, how?, fuel?, fits?}}), recipes ({<id>: {title, at, order, takes, gives?, tool?, seconds?, load?, plain?, least?, manual?, after?, starts?, made?}}) and tools ({<id>: {title, line, digs?, air?, scans?, guards?}}); one of a world alone has no play and rules.",
		Params:      json.RawMessage(`{"type":"object","properties":{"game":{"type":"string","description":"A game's id (game.games); left out, the built-in story"},` + branchParam + `}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`), json.RawMessage(`{"game":"the-mill"}`)},
		Action:      "game.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p gameParams
			_ = json.Unmarshal(f.Params(), &p)
			if p.Game != "" {
				return followPackage(f, p)
			}
			f.Snapshot(storyPackage, live.Position{})
			<-f.Context().Done()
			return nil
		},
	})
	builtIn := playable(storyPackage)
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: StoryPackageID, Source: source, Order: 980}, Title: "Story package", Category: "Game",
		Description: "What a game is made of, for a command that decides by it: the steps a player may reach in its story, the items they may gather and what they may tell somebody of a reading, with what each step gives and spends; and of its world, the ships and buildings with what they can do, the blocks, the contracts, the materials, recipes and tools. From a game's parts as they are now when a game, or a world of one, is given; else the built-in story and world.",
		Example:     "Story package, its steps into the expression that refuses a step the story does not have",
		Tags:        []string{"game", "story", "steps", "items", "ships", "contracts"},
		Sample:      builtIn,
		Pins: cognition.Pins{In: []cognition.Pin{
			{ID: "game", Name: "Game", Type: "string", Optional: true, Description: "A game's id (an area's game); left out or empty, the built-in story"},
			{ID: "world", Name: "World", Type: "string", Optional: true, Description: "A world's id, in place of a game: the game it belongs to"},
			{ID: "branch", Name: "Branch", Type: "string", Optional: true, Description: "With game: one of its branches, as Played area gives it; empty, main"},
		}, Out: []cognition.Pin{
			cognition.DataPin("steps", "Steps", "json", "The steps' ids, the main line's in order and then the other lines'; none when there is no such game"),
			cognition.DataPin("items", "Items", "json", "The ids of the items that can be gathered"),
			cognition.DataPin("tells", "Tells", "json", "The ids of what may be told of a reading"),
			cognition.DataPin("lore", "Lore", "json", "The ids of what a player may learn of the world: its lore that has a text"),
			cognition.DataPin("areas", "Areas", "json", "The ids of the story's areas"),
			cognition.DataPin("gives", "Gives", "json", "What each step gives the first time, {<step>: {<item>: n}}, a step that gives nothing left out"),
			cognition.DataPin("spends", "Spends", "json", "What each step spends the first time, the same way"),
			cognition.DataPin("designs", "Designs", "json", "The ships and buildings, {<id>: {name, count (of its blocks), types (each one's), static, chip, needsBay, launchesFrom, ground, crew, lift, opens? ({with, skill, level, says}), seat (the block's index, -1 for none), holds and refines (the indices of the blocks that do), powered (it has a battery), can: {<use>: {at (the indices of the blocks it is done at), power (of those it needs one of), alone, and a forge's load, rate and fed}}}}"),
			cognition.DataPin("blocks", "Blocks", "json", "The types of block, {<id>: {title, cost: {<component>: n}, assembled}}"),
			cognition.DataPin("contracts", "Contracts", "json", "The outpost's contracts, {<id>: {title, skill, xp, needs: {complete, jump, hold: {<material>: m³}, pack: {<material>: n}}, design, unlocks, job, level}}"),
			cognition.DataPin("materials", "Materials", "json", "What is dug, refined or made, {<id>: {title, name (with its article), many, kind (ground, vein, bulk, part or thing), room (measured in m³), order, most (0 for any), how, fuel?: {takes, rate}, fits?: {thrust, most, jump}}}"),
			cognition.DataPin("recipes", "Recipes", "json", "What is made of what, {<id>: {id, title, name, at (bench, forge, fabricator or refinery), order, takes, gives ({<material>: n}), tool, seconds, load, plain, manual, after}}"),
			cognition.DataPin("tools", "Tools", "json", "What a bench makes, {<id>: {title, name, guards}}"),
			cognition.DataPin("land", "Land", "json", "How its worlds are made and what is in them, each left out when there is none: planet, asteroids, wrecks, crop, herd, fish, surge, turret, body, jump and landing, as world.json has them"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			id, _ := cognition.Get[string](in, "game")
			if world, _ := cognition.Get[string](in, "world"); id == "" && world != "" {
				var err error
				if id, err = gameOfWorld(x.Context(), deps().Store, x.Principal.TenantID, world); err != nil {
					return nil, "", err
				}
			}
			if id == "" {
				return maps.Clone(builtIn), "", nil
			}
			branch, _ := cognition.Get[string](in, "branch")
			if err := badBranch(branch); err != nil {
				return nil, "", err
			}
			w, err := ReadGame(x.Context(), onBranch(deps().Store, id, branch), x.Principal.TenantID, id)
			if err != nil {
				return nil, "", err
			}
			if w == nil {
				return playable(story.Assemble(story.Game{ID: id}, nil)), "", nil
			}
			return playable(w.assemble()), "", nil
		},
	})
}

// playable is what the Story package node gives of a package.
func playable(p *story.Package) cognition.Values {
	gives, spends := map[string]any{}, map[string]any{}
	for id, s := range p.Steps {
		if len(s.Gives) > 0 {
			gives[id] = plainCounts(s.Gives)
		}
		if len(s.Spends) > 0 {
			spends[id] = plainCounts(s.Spends)
		}
	}
	designs, blocks, contracts := map[string]any{}, map[string]any{}, map[string]any{}
	for id, d := range p.Designs {
		designs[id] = plainDesign(d, p.Blocks)
	}
	for id, b := range p.Blocks {
		blocks[id] = map[string]any{"title": b.Title, "cost": plainAmounts(b.Cost), "assembled": b.Assembled}
	}
	for id, c := range p.Contracts {
		needs := story.ContractNeeds{}
		if c.Needs != nil {
			needs = *c.Needs
		}
		contracts[id] = map[string]any{"title": c.Title, "skill": c.Skill, "xp": c.XP, "design": c.Design, "unlocks": c.Unlocks, "job": c.Job, "level": c.Level,
			"needs": map[string]any{"complete": needs.Complete, "jump": needs.Jump, "hold": plainAmounts(needs.Hold), "pack": plainAmounts(needs.Pack)}}
	}
	return cognition.Values{"steps": plainList(p.StepIDs()), "items": plainList(p.GatheredItems()), "tells": plainList(p.ToldIDs()), "lore": plainList(p.ToldLore()), "areas": plainList(p.AreaIDs()), "gives": gives, "spends": spends,
		"designs": designs, "blocks": blocks, "contracts": contracts, "materials": plainMaterials(p.Materials), "recipes": plainRecipes(p.Recipes), "tools": plainTools(p.Tools), "land": plainLand(p.World)}
}

// plainDesign is what a command asks of a ship or a building.
func plainDesign(d *story.Design, blocks map[string]*story.Block) map[string]any {
	types := make([]any, len(d.Blocks))
	for i, b := range d.Blocks {
		types[i] = b.Type
	}
	lift, seat := d.Lift, -1
	if lift == 0 {
		lift = 1
	}
	if seats := d.Doing("seat", blocks); len(seats) > 0 {
		seat = seats[0]
	}
	can := map[string]any{}
	for name, u := range d.Can.Uses() {
		use := map[string]any{"at": plainList(d.Of(u.At)), "power": plainList(d.Of(u.Power)), "alone": u.Alone}
		if name == "forge" {
			use["load"], use["rate"], use["fed"] = d.Can.Forge.Load, d.Can.Forge.Rate, d.Can.Forge.Fed
		}
		if len(u.Burns) > 0 {
			use["burns"] = plainAmounts(u.Burns)
		}
		can[name] = use
	}
	out := map[string]any{"name": strings.ToLower(d.Title), "count": len(d.Blocks), "types": types, "static": d.Static, "chip": d.Chip, "needsBay": d.NeedsBay, "launchesFrom": d.LaunchesFrom,
		"ground": d.Ground, "crew": d.Crew, "lift": lift, "seat": seat, "holds": plainList(d.Doing("hold", blocks)), "refines": plainList(d.Doing("refine", blocks)),
		"powered": len(d.Doing("store", blocks)) > 0, "can": can}
	if o := d.Opens; o != nil {
		out["opens"] = map[string]any{"with": plainList(o.With), "skill": o.Skill, "level": o.Level, "says": o.Says}
	}
	return out
}

// gameOfWorld is the game a world belongs to; "" for one of no game.
func gameOfWorld(ctx context.Context, store live.Store, tenant uint64, id string) (string, error) {
	if !live.ValidToken(id) {
		return "", nil
	}
	v, ok, err := store.Get(ctx, tenant, WorldsProjector, WorldType+"."+id)
	if err != nil || !ok {
		return "", err
	}
	var w World
	err = json.Unmarshal(v.Value, &w)
	return w.Game, err
}

// ofWorld is a query of something the game of a world has, whole or not.
func ofWorld(reg *extensions.Registry, deps func() Deps, d extensions.Descriptor, title, description string, of func(*story.Package) any) {
	live.Queries.Register(reg, live.Query{
		Descriptor: d, Title: title, Description: description,
		Params:   json.RawMessage(`{"type":"object","properties":{"world":{"type":"string","description":"The world's id; left out, what a world of no game has"}}}`),
		Examples: []json.RawMessage{json.RawMessage(`{}`), json.RawMessage(`{"world":"w123"}`)},
		Action:   "game.read",
		Resource: func(p features.Principal, _ json.RawMessage) string { return Resource(p) },
		Model:    live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct {
				World string `json:"world"`
			}
			_ = json.Unmarshal(f.Params(), &p)
			game, err := gameOfWorld(f.Context(), deps().Store, f.Args().Principal.TenantID, p.World)
			if err != nil {
				return err
			}
			if game != "" {
				return valueOfGame(f, gameParams{Game: game}, false, func(w *WholeGame) any { return of(w.assemble()) })
			}
			f.Snapshot(of(storyPackage), live.Position{})
			<-f.Context().Done()
			return nil
		},
	})
}
func plainCounts(counts map[string]int) map[string]any {
	out := map[string]any{}
	for item, n := range counts {
		out[item] = n
	}
	return out
}

func plainAmounts(counts map[string]float64) map[string]any {
	out := map[string]any{}
	for item, n := range counts {
		out[item] = n
	}
	return out
}

func plainList[T any](ids []T) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}
