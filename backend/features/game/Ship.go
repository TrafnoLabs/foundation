package game

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Ships: a ship is a grid of 1 m
// blocks laid out from a premade design. A player starts one where they
// stand (game.startShip), its outline showing every block still to place,
// places the blocks one by one (game.placeBlock), sits in its cockpit and
// flies it (game.flyShip, which also carries who is piloting). All three
// are play on the game area, decided by built-in blueprints
// (graphs/cmd-game-*.json); the game.ships projector folds them.

const (
	ShipType       = "gameShip"
	ShipsProjector = "game.ships"
	// WorldShipsProjector keeps the same ships keyed <worldId>.<shipId>, for game.worldShips
	WorldShipsProjector = "game.worldShips"
	EventShipStarted    = "started"     // {world, design, x, y, z, q, blocks}
	EventBlockPlaced    = "placed"      // {world, index}
	EventShipFlown      = "flown"       // {world, x, y, z, q, v, pilot, charge?}
	EventShipLoaded     = "loaded"      // {world, cargo: {dust, rock}, pack: {dust, rock}} (the pack's change, negative)
	EventShipRefined    = "refined"     // {world, rock, iron, charge} (the changes)
	EventShipDamaged    = "damaged"     // {world, blocks} (the indices a crash broke)
	EventShipCrewed     = "crewed"      // {world, user, aboard} (who boards or leaves the crew seat)
	EventSlept          = "slept"       // {world} (the sender slept in this building's bed: their home)
	EventCrafted        = "crafted"     // {world, item, pack} (the sender crafted a tool at this building's bench from their pack)
	EventSmelting       = "smelting"    // {world, ore, at, kind, pack} (ore from the sender's pack put in this building's forge at Unix ms at; kind a mineral or rock to refine)
	EventIngots         = "ingots"      // {world, iron, parts, pack} (what the forge made taken into the sender's pack, m³ or counts; the forge is empty again)
	EventFabricating    = "fabricating" // {world, item, at, pack} (what the recipe takes from the sender's pack put in this building's fabricator at Unix ms at)
	EventFabricated     = "fabricated"  // {world, item, pack} (the fabricator's work taken into the sender's pack)
	EventKitFitted      = "kitFitted"   // {world, boost, pack} (a fitting that adds thrust from the sender's pack fitted to this ship)
	EventDriveFitted    = "driveFitted" // {world, pack} (a jump drive from the sender's pack fitted to this ship)
	EventAssembled      = "assembled"   // {world, block, count} (the building assembled finished blocks into a storage building)
	EventStored         = "stored"      // {world, stock, pack?} (what a storage building gained or gave, by name, and the sender's pack's change)
	EventArmsWorked     = "armsWorked"  // {world, ship, count} (a building's arms placed a ship's blocks)
	EventPortOpened     = "portOpened"  // {world, pads} (the tower opened a port over two landing pads)
	EventArmPlaced      = "armPlaced"   // {world, indices} (blocks of this ship placed by a building's arms, from finished blocks in storage)
	EventDocked         = "docked"      // {world, ship} (a ship was started on this bay floor, which now holds it)
	EventLaunched       = "launched"    // {world, tower?} (this ship's docking clamp let it go; one whose design says so through an open port's tower)
	EventUndocked       = "undocked"    // {world, ship} (the ship this bay floor held was launched; the bay is empty again)
	EventParked         = "parked"      // {world, bay} (the ship was flown back onto a free bay floor, whose clamp holds it again; its pilot stands up)
)

// Ship is a ship as game.ships keeps it.
type Ship struct {
	ID     string     `json:"id"`
	World  string     `json:"world"`
	Design string     `json:"design"`
	Blocks int        `json:"blocks"`
	Placed []int      `json:"placed"`
	X      float64    `json:"x"`
	Y      float64    `json:"y"`
	Z      float64    `json:"z"`
	Q      [4]float64 `json:"q"` // orientation quaternion x, y, z, w
	V      [3]float64 `json:"v"` // velocity m/s, for others to carry it on between updates
	Pilot  string     `json:"pilot"`
	// the users riding as its crew
	Crew []string `json:"crew"`
	// what its hold carries (m³) and its battery's charge (0 to 1);
	// a design without power blocks has no charge to keep
	Cargo  map[string]float64 `json:"cargo"` // what its hold carries, m³ by material
	Charge float64            `json:"charge"`
	// a building's forge: the ore smelting in it and since when (Unix ms)
	Forge *Forge `json:"forge,omitempty"`
	// a building's fabricator: what it is making and since when (Unix ms)
	Fab *Fab `json:"fab,omitempty"`
	// what fittings that add thrust add to its thrust (0.25 each, at most 0.5)
	Boost float64 `json:"boost,omitempty"`
	// a jump drive is fitted: it jumps between the moon and the planet
	Jump bool `json:"jump,omitempty"`
	// a chip design's block types by index, so placing one knows its cost
	Types []string `json:"types,omitempty"`
	// an open tower's landing pads
	Port []string `json:"port,omitempty"`
	// the bay floor whose docking clamp holds this ship, until it is launched
	Bay string `json:"bay,omitempty"`
	// the ship a bay floor holds; a new ship starts only on an empty bay
	Holds string `json:"holds,omitempty"`
	// what a storage building holds, by name: components (a count),
	// minerals, ore, rock and iron (m³)
	Stock     map[string]float64 `json:"stock,omitempty"`
	Seq       uint64             `json:"seq"`
	UpdatedAt time.Time          `json:"updatedAt"`
}

// Fab is the work in a building's fabricator: the recipe it makes,
// and since when.
type Fab struct {
	Item string `json:"item"`
	At   int64  `json:"at"`
}

// Forge is a load working in a building's forge.
type Forge struct {
	Ore float64 `json:"ore"` // m³ of it, whatever it is
	At  int64   `json:"at"`
	// what the load is: a recipe's load; empty for the plain one's
	Kind string `json:"kind,omitempty"`
	// how many times as fast it is done, by its fuel and its forge
	Rate float64 `json:"rate,omitempty"`
}

// CargoPerHold is what one cargo block holds, in m³; the loadShip blueprint checks it.
const CargoPerHold = 6.0

func foldShip(f live.Fold) (json.RawMessage, error) {
	var s Ship
	if f.State != nil {
		if err := json.Unmarshal(f.State, &s); err != nil {
			return nil, err
		}
	}
	var d struct {
		World   string             `json:"world"`
		Design  string             `json:"design"`
		Blocks  int                `json:"blocks"`
		Index   *int               `json:"index"`
		Indices []int              `json:"indices"`
		Pads    []string           `json:"pads"`
		Bay     string             `json:"bay"`
		Ship    string             `json:"ship"`
		X       float64            `json:"x"`
		Y       float64            `json:"y"`
		Z       float64            `json:"z"`
		Q       [4]float64         `json:"q"`
		V       [3]float64         `json:"v"`
		Pilot   string             `json:"pilot"`
		Charge  *float64           `json:"charge"`
		Cargo   map[string]float64 `json:"cargo"`
		// what a handedIn or refined event of before forge 393l-3 changed in the hold
		Rock   float64            `json:"rock"`
		Iron   float64            `json:"iron"`
		Ore    float64            `json:"ore"`
		User   string             `json:"user"`
		Aboard bool               `json:"aboard"`
		At     int64              `json:"at"`
		Item   string             `json:"item"`
		Kind   string             `json:"kind"`
		Rate   float64            `json:"rate"`
		Types  []string           `json:"types"`
		Boost  float64            `json:"boost"`
		Stock  map[string]float64 `json:"stock"`
	}
	// a damaged event's blocks are indices, read on their own below
	if err := json.Unmarshal(f.Event.Data, &d); err != nil && f.Event.Type != EventShipDamaged {
		return nil, err
	}
	switch f.Event.Type {
	case EventShipStarted:
		s = Ship{ID: f.Event.Target.ID, World: d.World, Design: d.Design, Blocks: d.Blocks, Placed: []int{}, Crew: []string{}, X: d.X, Y: d.Y, Z: d.Z, Q: d.Q, Charge: 1, Cargo: map[string]float64{}, Types: d.Types, Bay: d.Bay}
	case EventBlockPlaced:
		if d.Index != nil {
			i := sort.SearchInts(s.Placed, *d.Index)
			if i == len(s.Placed) || s.Placed[i] != *d.Index {
				s.Placed = append(s.Placed[:i], append([]int{*d.Index}, s.Placed[i:]...)...)
			}
			if *d.Index >= s.Blocks { // a building started before its design grew by a block
				s.Blocks = *d.Index + 1
			}
		}
	case EventPortOpened:
		s.Port = d.Pads
	case EventDocked:
		s.Holds = d.Ship
	case EventLaunched:
		s.Bay = ""
	case EventParked:
		s.Bay, s.Pilot, s.V = d.Bay, "", [3]float64{}
	case EventUndocked:
		if s.Holds == d.Ship {
			s.Holds = ""
		}
	case EventArmPlaced:
		for _, x := range d.Indices {
			i := sort.SearchInts(s.Placed, x)
			if i == len(s.Placed) || s.Placed[i] != x {
				s.Placed = append(s.Placed[:i], append([]int{x}, s.Placed[i:]...)...)
			}
		}
	case EventShipFlown:
		s.X, s.Y, s.Z, s.Q, s.V, s.Pilot = d.X, d.Y, d.Z, d.Q, d.V, d.Pilot
		// whoever takes the pilot's seat leaves the crew seat
		s.Crew = without(s.Crew, d.Pilot)
		if d.Charge != nil {
			s.Charge = clamp01(*d.Charge)
		}
	case EventShipLoaded:
		s.Cargo = added(s.Cargo, d.Cargo)
	case EventShipDamaged:
		// Broken blocks go back to the outline; a broken cockpit seats nobody
		var b struct {
			Blocks []int `json:"blocks"`
		}
		if err := json.Unmarshal(f.Event.Data, &b); err != nil {
			return nil, err
		}
		gone := map[int]bool{}
		for _, i := range b.Blocks {
			gone[i] = true
		}
		kept := []int{}
		for _, i := range s.Placed {
			if !gone[i] {
				kept = append(kept, i)
			}
		}
		s.Placed = kept
		if gone[0] {
			s.Pilot = ""
		}
	case EventSmelting:
		s.Forge = &Forge{Ore: d.Ore, At: d.At, Kind: d.Kind, Rate: d.Rate}
	case EventIngots:
		s.Forge = nil
	case EventStored:
		for k, v := range d.Stock {
			if s.Stock == nil {
				s.Stock = map[string]float64{}
			}
			if s.Stock[k] = math.Max(0, math.Round((s.Stock[k]+v)*1000)/1000); s.Stock[k] == 0 {
				delete(s.Stock, k)
			}
		}
	case EventFabricating:
		s.Fab = &Fab{Item: d.Item, At: d.At}
	case EventFabricated:
		s.Fab = nil
	case EventDriveFitted:
		s.Jump = true
	case EventKitFitted:
		s.Boost = math.Min(0.5, math.Round((s.Boost+d.Boost)*1000)/1000)
	case EventShipCrewed:
		s.Crew = without(s.Crew, d.User)
		if d.Aboard && d.User != "" {
			s.Crew = append(s.Crew, d.User)
		}
	case EventHandedIn:
		s.Cargo = added(added(s.Cargo, d.Cargo), map[string]float64{"rock": d.Rock, "iron": d.Iron, "ore": d.Ore})
	case EventShipRefined:
		s.Cargo = added(added(s.Cargo, d.Cargo), map[string]float64{"rock": d.Rock, "iron": d.Iron})
		if d.Charge != nil {
			s.Charge = clamp01(s.Charge + *d.Charge)
		}
	default:
		return f.State, nil
	}
	s.Seq, s.UpdatedAt = f.Event.Seq, f.Event.Time
	return json.Marshal(s)
}

const shipFields = "{id, world, design, blocks (how many the design has), placed (the indices of the design's blocks placed), x, y, z (metres from the moon's centre), q (orientation [x, y, z, w]), v (velocity), pilot (the user flying it, or empty), crew (the users riding as its crew), cargo {<material>: m³} (what its hold carries), charge (its battery, 0 to 1), forge {ore, at, kind} (a building's forge smelting ore since Unix ms at; kind, when set, the mineral or rock it refines into components), fab {item, at} (a building's fabricator making a recipe's thing since Unix ms at), boost (what fittings that add thrust add to its thrust), jump (a jump drive is fitted), types (a chip design's block types by index), port (an open tower's pads), bay (the bay floor clamping it until launched; or parked on again), holds (the ship a bay floor holds), seq, updatedAt}"

func without(list []string, v string) []string {
	out := []string{}
	for _, x := range list {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}

func round3(v float64) float64 { return math.Max(0, math.Round(v*1000)/1000) }

func clamp01(v float64) float64 { return math.Min(1, math.Max(0, math.Round(v*10000)/10000)) }

func contributeShips(reg *extensions.Registry, deps func() Deps) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: ShipsProjector, Source: source}, Title: "Ships",
		Description: "Each ship in the worlds, keyed gameShip.<shipId>: " + shipFields,
		Area:        Area, Types: []string{ShipType}, Fold: foldShip,
	})
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: WorldShipsProjector, Source: source}, Title: "Ships by world",
		Description: "The same ships keyed <worldId>.<shipId>, for game.worldShips",
		Area:        Area, Types: []string{ShipType},
		KeyOf: func(e live.Event) string {
			var d struct {
				World string `json:"world"`
			}
			if json.Unmarshal(e.Data, &d) != nil || !live.ValidToken(d.World) {
				return ""
			}
			return d.World + "." + e.Target.ID
		},
		Fold: foldShip,
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "game.worldShips", Source: source}, Title: "A world's ships",
		Description: "The ships in a world, as a map from <worldId>.<shipId> to " + shipFields + ", then each ship's new state as blocks are placed and it flies",
		Params:      json.RawMessage(`{"type":"object","properties":{"world":{"type":"string","description":"The world's id"}},"required":["world"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"world":"w123"}`)},
		Action:      "game.read",
		Resource:    func(p features.Principal, _ json.RawMessage) string { return Resource(p) },
		Model:       live.ModelMay,
		Run: live.ListOf(WorldShipsProjector, func(f live.Feed) (string, error) {
			var p struct {
				World string `json:"world"`
			}
			if err := json.Unmarshal(f.Params(), &p); err != nil || !live.ValidToken(p.World) {
				return "", fmt.Errorf("game.worldShips needs a world's id")
			}
			return p.World + ".*", nil
		}),
	})
	ofWorld(reg, deps, extensions.Descriptor{ID: "game.shipDesigns", Source: source}, "Ship designs",
		"The ships and buildings a world has to lay out, by id: {id, title, description, blockSize, blocks: [{type, at: [x, y, z] in the design's grid (x right, y up, -z forward), push? (a thruster's)}], static? (a building), chip? (each block costs components), needsBay?, launchesFrom?, crew?, lift?, opens? ({with, skill, level, says}, when it can be laid out), can? (what it does: bed, bench, forge, fabricator, store, assembler, arms, bay, pad or tower)}, then again as its game changes",
		func(p *story.Package) any { return p.Designs })
}
