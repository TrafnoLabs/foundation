package game

import (
	"encoding/json"
	"fmt"
	"math"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// The outpost (a thin 372 and the 350 candidates): a beacon
// at each moon's north pole with someone offering contracts. A
// contract is handed in with a ship parked at the beacon (the
// cmd-game-handIn blueprint), which emits handedIn on the ship: its fold
// takes what was handed over from the hold, and game.players folds the
// same event into the sender's progress, keyed <worldId>.<userId>, so one
// event changes both.

const (
	// PlayersProjector keeps each player's progress per world, keyed <worldId>.<userId>.
	PlayersProjector = "game.players"
	// EventHandedIn is a contract handed in with a ship: {world, contract, iron, skill, xp}.
	EventHandedIn = "handedIn"
	// XPPerLevel is the experience each skill level takes.
	XPPerLevel = 100
	// EventStood is where a player stands in a world, saved now and then and
	// when they stop: {x, y, z}, on the world's terrain target
	EventStood = "stood"
)

// Player is a player's progress in one world.
type Player struct {
	Done   map[string]bool    `json:"done"`   // contracts handed in
	XP     map[string]float64 `json:"xp"`     // experience per skill
	Levels map[string]int     `json:"levels"` // 1 + xp / XPPerLevel
	// the designs the contracts they did unlocked
	Unlocked map[string]bool `json:"unlocked,omitempty"`
	// where they last stood, and so whether they have landed yet
	At *[3]float64 `json:"at,omitempty"`
	// their body's needs when last saved, each 0 to 100
	Needs *Needs `json:"needs,omitempty"`
	// how many times they did each job of the job board
	Jobs map[string]int `json:"jobs,omitempty"`
	// the building whose bed they last slept in, where they wake after a blackout
	Home string `json:"home,omitempty"`
	// the tools they crafted (drill: a hand drill, which digs wider and faster)
	Tools map[string]bool `json:"tools,omitempty"`
	// the manuals they found in wrecks, which teach a bench recipe
	Manuals map[string]bool `json:"manuals,omitempty"`
	// what they learned of the world
	Knows *Knows `json:"knows,omitempty"`
}

// Needs are a player's body's needs: air in the suit, how well fed, health.
type Needs struct {
	Air    float64 `json:"air"`
	Fed    float64 `json:"fed"`
	Health float64 `json:"health"`
}

func foldPlayer(f live.Fold) (json.RawMessage, error) {
	p := Player{}
	if f.State != nil {
		if err := json.Unmarshal(f.State, &p); err != nil {
			return nil, err
		}
	}
	var d struct {
		Contract string   `json:"contract"`
		Skill    string   `json:"skill"`
		XP       float64  `json:"xp"`
		Unlock   string   `json:"unlock"`
		Job      bool     `json:"job"`
		X        float64  `json:"x"`
		Y        float64  `json:"y"`
		Z        float64  `json:"z"`
		Needs    *Needs   `json:"needs"`
		Knows    *Learned `json:"knows"`
	}
	if err := json.Unmarshal(f.Event.Data, &d); err != nil {
		return nil, err
	}
	if f.Event.Type == EventSlept {
		// a night in the bed heals, and the building is home
		p.Home = f.Event.Target.ID
		if p.Needs != nil {
			p.Needs.Health = 100
		}
		return json.Marshal(p)
	}
	if f.Event.Type == EventCrafted {
		// a tool made at a bench is theirs from then on
		var c struct {
			Item string `json:"item"`
		}
		if err := json.Unmarshal(f.Event.Data, &c); err != nil {
			return nil, err
		}
		if p.Tools == nil {
			p.Tools = map[string]bool{}
		}
		p.Tools[c.Item] = true
		return json.Marshal(p)
	}
	if f.Event.Type == EventSalvaged {
		// a wreck's manual is theirs once salvaged
		var m struct {
			Manual string `json:"manual"`
		}
		if err := json.Unmarshal(f.Event.Data, &m); err != nil {
			return nil, err
		}
		if m.Manual != "" {
			if p.Manuals == nil {
				p.Manuals = map[string]bool{}
			}
			p.Manuals[m.Manual] = true
		}
		return json.Marshal(p)
	}
	if f.Event.Type == EventStood {
		p.At = &[3]float64{d.X, d.Y, d.Z}
		if d.Needs != nil {
			p.Needs = d.Needs
		}
		p.Knows = p.Knows.with(d.Knows)
		return json.Marshal(p)
	}
	if p.Done == nil {
		p.Done = map[string]bool{}
	}
	if p.XP == nil {
		p.XP = map[string]float64{}
	}
	if d.Job {
		if p.Jobs == nil {
			p.Jobs = map[string]int{}
		}
		p.Jobs[d.Contract]++
	} else {
		p.Done[d.Contract] = true
	}
	if d.Unlock != "" {
		if p.Unlocked == nil {
			p.Unlocked = map[string]bool{}
		}
		p.Unlocked[d.Unlock] = true
	}
	p.XP[d.Skill] += d.XP
	p.Levels = map[string]int{}
	for k, v := range p.XP {
		p.Levels[k] = 1 + int(math.Floor(v/XPPerLevel))
	}
	return json.Marshal(p)
}

func contributeOutpost(reg *extensions.Registry, deps func() Deps) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: PlayersProjector, Source: source}, Title: "Players' progress",
		Description: "Each player's progress in each world, keyed <worldId>.<userId>: {done: {<contract>: true}, xp: {<skill>: n}, levels: {<skill>: n}, at: [x, y, z], needs: {air, fed, health}, home (the building they last slept in), tools: {drill: true} (the tools they crafted), manuals: {powerDrill: true} (manuals found in wrecks), knows (what they learned of the world)}, folded from the contracts they hand in and where they last stood",
		Area:        Area, Types: []string{ShipType, TerrainType},
		KeyOf: func(e live.Event) string {
			if e.UserID == 0 {
				return ""
			}
			if e.Type == EventStood && e.Target.Type == TerrainType {
				return PackKey(e.Target.ID, e.UserID)
			}
			if e.Type == EventSalvaged && e.Target.Type == TerrainType {
				var m struct {
					Manual string `json:"manual"`
				}
				if json.Unmarshal(e.Data, &m) != nil || m.Manual == "" {
					return ""
				}
				return PackKey(e.Target.ID, e.UserID)
			}
			if e.Type != EventHandedIn && e.Type != EventSlept && e.Type != EventCrafted {
				return ""
			}
			var d struct {
				World string `json:"world"`
			}
			if json.Unmarshal(e.Data, &d) != nil || !live.ValidToken(d.World) {
				return ""
			}
			return PackKey(d.World, e.UserID)
		},
		Fold: foldPlayer,
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.player", Source: source}, Title: "My progress",
		Description: fmt.Sprintf("The caller's progress in a world: {done: {<contract>: true}, xp: {<skill>: n}, levels: {<skill>: n} (a level each %d xp, from 1), unlocked: {<design>: true} (designs contracts opened), at: [x, y, z] (where they last stood; missing until they have landed), needs: {air, fed, health} (their body when last saved, each 0 to 100), home (the building whose bed they last slept in, where they wake after a blackout), tools: {<tool>: true} (the tools they crafted at a bench: drill, turret, powerDrill), manuals: {<recipe>: true} (manuals salvaged from wrecks, each teaching the bench a recipe), knows: {lore, read} (what they learned of the world, each {<id>: true}: the lore they may read of, and what of it they have looked at)}, then each change as they hand in contracts and move", XPPerLevel),
		Params:      json.RawMessage(`{"type":"object","properties":{"world":{"type":"string","description":"The world's id"}},"required":["world"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"world":"w123"}`)},
		Action:      "game.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return Resource(p) },
		Model:       live.ModelMay,
		Run: live.ValueOf(PlayersProjector, func(f live.Feed) (string, error) {
			var p struct {
				World string `json:"world"`
			}
			if err := json.Unmarshal(f.Params(), &p); err != nil || !live.ValidToken(p.World) {
				return "", fmt.Errorf("game.player needs a world's id")
			}
			return PackKey(p.World, f.Args().Principal.UserID), nil
		}, json.RawMessage(`{"done":{},"xp":{},"levels":{}}`)),
	})
	ofWorld(reg, deps, extensions.Descriptor{ID: "game.contracts", Source: source}, "Outpost contracts",
		"The outpost of a world and its contracts, in order: {giver: {name, title, line}, contracts: [{id, title, description, skill, xp, needs?, design?, unlocks?, job?, level?}]}, then again as its game changes. Hand one in with game.handIn.",
		func(p *story.Package) any { return ContractsOf(p) })
}

// Contracts are who speaks for an outpost and what they offer.
type Contracts struct {
	Giver struct {
		Name  string `json:"name"`
		Title string `json:"title"`
		Line  string `json:"line"`
	} `json:"giver"`
	Contracts []*story.Contract `json:"contracts"`
}

// ContractsOf are a game's contracts, in the order they are offered.
func ContractsOf(p *story.Package) Contracts {
	out := Contracts{Contracts: []*story.Contract{}}
	if p.World == nil || p.World.Outpost == nil {
		return out
	}
	o := p.World.Outpost
	out.Giver.Name, out.Giver.Title, out.Giver.Line = o.Name, o.Title, o.Line
	for _, id := range o.Contracts {
		if c := p.Contracts[id]; c != nil {
			out.Contracts = append(out.Contracts, c)
		}
	}
	return out
}
