package game

import (
	"encoding/json"
	"fmt"
	"maps"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// The pack (forge 360 V2, a thin 362d and 363d): what a player walking a
// world carries of the ground they dug. Each edit the editTerrain
// blueprint decides for a player carries the pack's change as pack:
// {dust, rock} (m³, negative for what a fill spent); the game.packs
// projector folds them per world and player.

const (
	// PacksProjector keeps each player's pack per world, keyed <worldId>.<userId>.
	PacksProjector = "game.packs"
	// PackCapacity is what a pack holds in m³; the blueprint checks it.
	PackCapacity = 4.0
)

// Pack is what a player carries in one world: its materials (story.Material)
// under the names it always kept them by. Of what is measured, m³; of the
// rest, how many.
type Pack struct {
	// Amounts are what the ground, a forge and a fabricator gave, by name:
	// dust, rock, iron, and food, in rations. On the wire they are the
	// pack's own fields.
	Amounts  map[string]float64
	Minerals map[string]float64 // V29: veins dug, m³ by name
	Parts    map[string]float64 // V30: what blocks are made of, a count by name
	Blocks   map[string]float64 // V37: finished blocks, a count by type
}

// packGroups are what a pack keeps by name under a name of its own.
type packGroups struct {
	Minerals map[string]float64 `json:"minerals,omitempty"`
	Parts    map[string]float64 `json:"parts,omitempty"`
	Blocks   map[string]float64 `json:"blocks,omitempty"`
}

// UnmarshalJSON reads a pack, or a change to one.
func (p *Pack) UnmarshalJSON(data []byte) error {
	var g packGroups
	if err := json.Unmarshal(data, &g); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		return err
	}
	*p = Pack{Amounts: map[string]float64{}, Minerals: g.Minerals, Parts: g.Parts, Blocks: g.Blocks}
	for id, raw := range all {
		var n float64
		if id != "capacity" && json.Unmarshal(raw, &n) == nil {
			p.Amounts[id] = n
		}
	}
	return nil
}

// MarshalJSON writes a pack: its dust and rock always, the rest when there is any.
func (p Pack) MarshalJSON() ([]byte, error) {
	out := map[string]any{"dust": 0, "rock": 0, "capacity": PackCapacity}
	for id, n := range p.Amounts {
		if n != 0 {
			out[id] = n
		}
	}
	for name, group := range map[string]map[string]float64{"minerals": p.Minerals, "parts": p.Parts, "blocks": p.Blocks} {
		if len(group) > 0 {
			out[name] = group
		}
	}
	return json.Marshal(out)
}

// All is everything in the pack by name, a finished block as block:<type>.
func (p Pack) All() map[string]float64 {
	out := map[string]float64{}
	for _, group := range []map[string]float64{p.Amounts, p.Minerals, p.Parts} {
		maps.Copy(out, group)
	}
	for id, n := range p.Blocks {
		out[blockPrefix+id] = n
	}
	return out
}

// added is held with a change made to it, never below nothing.
func added(held, change map[string]float64) map[string]float64 {
	if held == nil {
		held = map[string]float64{}
	}
	for id, n := range change {
		if held[id] = round3(held[id] + n); held[id] == 0 {
			delete(held, id)
		}
	}
	return held
}

// PackKey is a player's pack's key in game.packs.
func PackKey(world string, user uint64) string { return world + "." + strconv.FormatUint(user, 10) }

func contributePacks(reg *extensions.Registry) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: PacksProjector, Source: source}, Title: "Players' packs",
		Description: "What each player carries in each world, keyed <worldId>.<userId>: {dust, rock, capacity} in m³, folded from the pack changes terrain edits carry, what loading a ship's hold took and what crafting at a bench spent (V14)",
		Area:        Area, Types: []string{TerrainType, ShipType},
		KeyOf: func(e live.Event) string {
			if e.UserID == 0 || !hasPack(e.Data) {
				return ""
			}
			switch {
			case (e.Type == EventEdited || e.Type == EventHarvested || e.Type == EventAte || e.Type == EventForaged || e.Type == EventSalvaged || e.Type == EventDowned) && e.Target.Type == TerrainType:
				return PackKey(e.Target.ID, e.UserID)
			case (e.Type == EventShipLoaded || e.Type == EventCrafted || e.Type == EventSmelting || e.Type == EventIngots || e.Type == EventFabricating || e.Type == EventFabricated || e.Type == EventKitFitted || e.Type == EventDriveFitted || e.Type == EventBlockPlaced || e.Type == EventHandedIn || e.Type == EventStored) && e.Target.Type == ShipType:
				// V4: loading a ship's hold empties the loader's pack
				var d struct {
					World string `json:"world"`
				}
				if json.Unmarshal(e.Data, &d) != nil || !live.ValidToken(d.World) {
					return ""
				}
				return PackKey(d.World, e.UserID)
			}
			return ""
		},
		Fold: func(f live.Fold) (json.RawMessage, error) {
			var p Pack
			if f.State != nil {
				if err := json.Unmarshal(f.State, &p); err != nil {
					return nil, err
				}
			}
			var d struct {
				Pack *Pack `json:"pack"`
			}
			if err := json.Unmarshal(f.Event.Data, &d); err != nil {
				return nil, err
			}
			if d.Pack == nil {
				return f.State, nil
			}
			p.Amounts, p.Minerals = added(p.Amounts, d.Pack.Amounts), added(p.Minerals, d.Pack.Minerals)
			p.Parts, p.Blocks = added(p.Parts, d.Pack.Parts), added(p.Blocks, d.Pack.Blocks)
			return json.Marshal(p)
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.pack", Source: source}, Title: "My pack",
		Description: fmt.Sprintf("What the caller carries in a world, by the ids of its game's materials: dust, rock and what else the ground and a forge gave (m³), what a fabricator made and food (counts), each a field of its own when there is any; minerals (m³ of the veins dug, by name), parts (what blocks are made of, counts by name), blocks (finished ones, by type) and capacity (an empty pack holds %g m³); then each change as they dig, fill and make", PackCapacity),
		Params:      json.RawMessage(`{"type":"object","properties":{"world":{"type":"string","description":"The world's id"}},"required":["world"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"world":"w123"}`)},
		Action:      "game.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return Resource(p) },
		Run: live.ValueOf(PacksProjector, func(f live.Feed) (string, error) {
			var p struct {
				World string `json:"world"`
			}
			if err := json.Unmarshal(f.Params(), &p); err != nil || !live.ValidToken(p.World) {
				return "", fmt.Errorf("game.pack needs a world's id")
			}
			return PackKey(p.World, f.Args().Principal.UserID), nil
		}, json.RawMessage(fmt.Sprintf(`{"dust":0,"rock":0,"capacity":%g}`, PackCapacity))),
	})
}

func hasPack(data json.RawMessage) bool {
	var d struct {
		Pack json.RawMessage `json:"pack"`
	}
	return json.Unmarshal(data, &d) == nil && len(d.Pack) > 0 && string(d.Pack) != "null"
}
