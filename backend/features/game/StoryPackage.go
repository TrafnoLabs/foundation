package game

import (
	"embed"
	"encoding/json"
	"io/fs"
	"maps"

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

var storyPackage = loadPackage("sample")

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
		Description: "What a story game is made of, whole, as a player's browser plays it: a game made here when game names it (sent again when it changed and is whole, as game.check says; null until it is), else the built-in one. Each by id: {id, title, description, format, lines: {<id>: {title, main?, steps (in order)}}, steps: {<id>: {title, how, ready? (when it can be reached; else once the one before it was), gives?, spends? ({<item>: n}, the first time), says?, then? {step, after (seconds), sound?} (one that follows by itself)}}, scenes: {<id>: {kind: captions {lines, every (seconds), step (reached after the last)} or texts {texts: {<name>: text}} (words said in place of the engine's own, which are plain: the scene's id is opening, light, card, body, stillness, cooking, herbal, sleep, dream, reading, notes, almanac, fight, defence or hints) or pages {lines, step, asleep? (when it comes to a sleeper)} or reading {with (the dialogue it takes the place of), cards, tells: [{id, label, answer}], step}, when?}}, items: {<id>: {title, note?, color?, gathered?: {at, order}, effect?, mends? (sleep takes it away)}}, dialogues, rules: {clock, moons, hum, body, reading, senses} (the numbers of its mechanics), play (which mechanics it has and the step each opens from and reaches: {begins, road, fight, rest, sleep, card, body, stillness, cook, herbal, almanac, notes, focus, greets, raider}; one left out is not played), creatures: {<id>: {title, color, hp, vitalOnly?, speed, reach, clawEvery, claw, tell}} (the foes: a person of that kind is one), and what they are made of: cards, dishes, notes, links, wards, senses, finds, companions, nights ({title, hour, step? (reached when it comes), holds? (the step it waits for), here? (only in a blessed place), far, come, begins?, says?, lost}); and where it happens: areas (each known by start, inside, empty, with a dialogue or called a name, with a layout to make one from), places (in an area, found by its pieces: at; does, says, gather), props (what stands at a place and when) and models (their shapes)}. An effect is {speed?, chill?, cook? (each times), hum? (more), reveal?, ache?, when?}. ready and when read done.<step>, items.<item>, told, day, hour, night, dark, greater and lesser (how much of each moon is lit).",
		Params:      json.RawMessage(`{"type":"object","properties":{"game":{"type":"string","description":"A game's id (game.games); left out, the built-in story"},` + branchParam + `}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`), json.RawMessage(`{"game":"the-mill"}`)},
		Action:      "game.read",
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
		Description: "The steps a player may reach in the story, the items they may gather and what they may tell somebody of a reading, with what each step gives and spends: from a game's parts as they are now when a game is given, else from the built-in story. For a command that takes only those, such as saving a player's place.",
		Example:     "Story package, its steps into the expression that refuses a step the story does not have",
		Tags:        []string{"game", "story", "steps", "items"},
		Sample:      builtIn,
		Pins: cognition.Pins{In: []cognition.Pin{
			{ID: "game", Name: "Game", Type: "string", Optional: true, Description: "A game's id (an area's game); left out or empty, the built-in story"},
		}, Out: []cognition.Pin{
			cognition.DataPin("steps", "Steps", "json", "The steps' ids, the main line's in order and then the other lines'; none when there is no such game"),
			cognition.DataPin("items", "Items", "json", "The ids of the items that can be gathered"),
			cognition.DataPin("tells", "Tells", "json", "The ids of what may be told of a reading"),
			cognition.DataPin("gives", "Gives", "json", "What each step gives the first time, {<step>: {<item>: n}}, a step that gives nothing left out"),
			cognition.DataPin("spends", "Spends", "json", "What each step spends the first time, the same way"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			id, _ := cognition.Get[string](in, "game")
			if id == "" {
				return maps.Clone(builtIn), "", nil
			}
			w, err := ReadGame(x.Context(), deps().Store, x.Principal.TenantID, id)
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
	return cognition.Values{"steps": plainList(p.StepIDs()), "items": plainList(p.GatheredItems()), "tells": plainList(p.ToldIDs()), "gives": gives, "spends": spends}
}

func plainCounts(counts map[string]int) map[string]any {
	out := map[string]any{}
	for item, n := range counts {
		out[item] = n
	}
	return out
}

func plainList(ids []string) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}
