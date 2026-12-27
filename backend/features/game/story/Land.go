package story

import (
	"fmt"
	"math"
)

// How a world is made beside its moon, which each world has of its own, and
// what there is in it. What is left out of world.json is not there: a world
// of no planet has no crops, sea or herd, and one of no body has a player
// who needs nothing.

// Planet is a planet with air, a flight from the moon.
type Planet struct {
	At     [3]float64 `json:"at"`     // its centre, in metres from the moon's
	Radius float64    `json:"radius"` // m, of its mean ground
	Hills  float64    `json:"hills"`  // m, how high they are
	Soil   float64    `json:"soil"`   // m, how deep
	Air    float64    `json:"air"`    // m, how high it reaches
	Color  string     `json:"color"`  // its ground from afar
	// Sea is how many metres below the mean ground its water stands; left
	// out, there is none.
	Sea float64 `json:"sea,omitempty"`
}

// Asteroids are how those a world asks for are made. The first is above the
// moon's pole, where a player begins, and the rest anywhere round it.
type Asteroids struct {
	Least float64 `json:"least"` // m, the smallest one's radius
	Most  float64 `json:"most"`  // m, the largest one's
	From  float64 `json:"from"`  // m above the moon's highest ground
	To    float64 `json:"to"`
	Ore   float64 `json:"ore"`  // the share of their rock that is ore
	Pull  float64 `json:"pull"` // m/s², at the least
}

// Wrecks lie half buried in the moon, k0, k1 and so on, spread round its
// pole. Everybody in a world finds them alike, and a block torn off one is
// gone for all.
type Wrecks struct {
	Design string             `json:"design" of:"design"` // what they were
	Count  int                `json:"count"`
	Near   float64            `json:"near"`                // degrees from the pole
	Far    float64            `json:"far"`                 // degrees from the pole
	Work   float64            `json:"work"`                // seconds to tear a block off by hand
	Gives  map[string]float64 `json:"gives" of:"material"` // each block
	Finds  []WreckFind        `json:"finds,omitempty"`
}

// WreckFind is what one block of every wreck holds beside.
type WreckFind struct {
	Block  int                `json:"block"` // its place in the design's blocks, from 0
	Gives  map[string]float64 `json:"gives,omitempty" of:"material"`
	Manual string             `json:"manual,omitempty"` // which a recipe needs
	Says   string             `json:"says"`
}

// Crop is what a player plants in the planet's soil.
type Crop struct {
	Title string  `json:"title"`
	Ripe  float64 `json:"ripe"`  // seconds after it was planted
	Apart float64 `json:"apart"` // m between two
	Food  int     `json:"food"`  // rations one gives
}

// Herd is the animals on the planet's land, g00, g01 and so on: the group
// and then the animal. They are hunted.
type Herd struct {
	Title  string  `json:"title"`
	Groups int     `json:"groups"`
	Each   int     `json:"each"` // in a group
	Food   int     `json:"food"` // rations one gives
	Back   float64 `json:"back"` // seconds until one taken is there again
}

// Fish are caught from the shore of the planet's sea.
type Fish struct {
	Title string `json:"title"`
	Food  int    `json:"food"`
}

// Surge is what comes down on the moon at set times, the same for all: the
// time since 1970 divided by Every is its number.
type Surge struct {
	Title  string             `json:"title"`
	Every  float64            `json:"every"` // seconds between two
	Lasts  float64            `json:"lasts"` // seconds
	Drones int                `json:"drones"`
	Hit    float64            `json:"hit"`                 // health one takes
	Gives  map[string]float64 `json:"gives" of:"material"` // each one shot down
}

// Turret is what the guard of a tool that guards does once it is set down.
type Turret struct {
	Range float64 `json:"range"` // m
	Every float64 `json:"every"` // seconds between shots
}

// Needs are what a player's body needs, each of air, food and health from 0 to 100.
type Needs struct {
	Air     float64 `json:"air"`     // seconds a full suit lasts, without a tool that holds more
	Refill  float64 `json:"refill"`  // air a second where there is some
	Fed     float64 `json:"fed"`     // minutes from full to empty
	Ration  float64 `json:"ration"`  // food in one
	Choke   float64 `json:"choke"`   // health a second without air
	Starve  float64 `json:"starve"`  // health a second without food
	Recover float64 `json:"recover"` // health a second when neither is short
}

// Jump is what a ship with a jump drive does between the moon and the planet.
type Jump struct {
	Charge float64 `json:"charge"` // the share of a battery it takes
	Height float64 `json:"height"` // m above the other's top, where it comes out
}

// Landing is how a player first comes down, in a pod; left out, they stand
// there already.
type Landing struct {
	Height  float64 `json:"height"` // m
	Seconds float64 `json:"seconds"`
}

// checkLand is what is wrong with how the world is made; "" is nothing.
func (p *Package) checkLand() string {
	w := p.World
	within := func(what string, v, least, most float64) string {
		if math.IsNaN(v) || v < least || v > most {
			return fmt.Sprintf("%s is from %g to %g", what, least, most)
		}
		return ""
	}
	first := func(why ...string) string {
		for _, s := range why {
			if s != "" {
				return s
			}
		}
		return ""
	}
	if o := w.Planet; o != nil {
		if why := first(within("planet.radius", o.Radius, 20, 400), within("planet.hills", o.Hills, 0, 40), within("planet.soil", o.Soil, 0, 20), within("planet.air", o.Air, 1, 400), within("planet.sea", o.Sea, 0, o.Hills)); why != "" {
			return why
		}
		if d := math.Hypot(math.Hypot(o.At[0], o.At[1]), o.At[2]); d < o.Radius+o.Air+700 || d > 10_000 {
			return "planet.at is too near the moon, which may be 400 m in radius, or more than 10 km from it"
		}
		if !colorValue.MatchString(o.Color) {
			return "planet.color is such as #4f6b3a"
		}
	} else if w.Crop != nil || w.Herd != nil || w.Fish != nil || w.Jump != nil {
		return "crop, herd, fish and jump need a planet"
	}
	if o := w.Asteroids; o != nil {
		if why := first(within("asteroids.least", o.Least, 4, 40), within("asteroids.most", o.Most, o.Least, 40), within("asteroids.from", o.From, 30, 300), within("asteroids.to", o.To, o.From, 300), within("asteroids.ore", o.Ore, 0, 1), within("asteroids.pull", o.Pull, 0, 5)); why != "" {
			return why
		}
	}
	if o := w.Wrecks; o != nil {
		d := p.Designs[o.Design]
		if d == nil {
			return fmt.Sprintf("wrecks: there is no design %q", o.Design)
		}
		if why := first(within("wrecks.count", float64(o.Count), 1, 9), within("wrecks.near", o.Near, 0, 180), within("wrecks.far", o.Far, o.Near, 180), within("wrecks.work", o.Work, 0.1, 60), p.amounts(o.Gives, "wrecks: a block gives")); why != "" {
			return why
		}
		at := map[int]bool{}
		for i, f := range o.Finds {
			switch {
			case f.Block < 0 || f.Block >= len(d.Blocks) || at[f.Block]:
				return fmt.Sprintf("wrecks.finds %d: %s has no block %d, or it holds something already", i, o.Design, f.Block)
			case f.Says == "" || (f.Manual == "") == (len(f.Gives) == 0):
				return fmt.Sprintf("wrecks.finds %d: it gives something or is a manual, and says so", i)
			case f.Manual != "" && !p.teaches(f.Manual):
				return fmt.Sprintf("wrecks.finds %d: no recipe needs the manual %q", i, f.Manual)
			}
			if why := p.amounts(f.Gives, fmt.Sprintf("wrecks.finds %d: it gives", i)); why != "" {
				return why
			}
			at[f.Block] = true
		}
	}
	if o := w.Crop; o != nil {
		if o.Title == "" {
			return "crop needs a title"
		}
		if why := first(within("crop.ripe", o.Ripe, 1, 86_400), within("crop.apart", o.Apart, 0.5, 20), within("crop.food", float64(o.Food), 1, 20)); why != "" {
			return why
		}
	}
	if o := w.Herd; o != nil {
		if o.Title == "" {
			return "herd needs a title"
		}
		if why := first(within("herd.groups", float64(o.Groups), 1, 10), within("herd.each", float64(o.Each), 1, 10), within("herd.food", float64(o.Food), 1, 20), within("herd.back", o.Back, 1, 86_400)); why != "" {
			return why
		}
	}
	if o := w.Fish; o != nil {
		if o.Title == "" || w.Planet.Sea == 0 {
			return "fish needs a title, and the planet a sea"
		}
		if why := within("fish.food", float64(o.Food), 1, 20); why != "" {
			return why
		}
	}
	if o := w.Surge; o != nil {
		if o.Title == "" {
			return "surge needs a title"
		}
		if why := first(within("surge.every", o.Every, 60, 86_400), within("surge.lasts", o.Lasts, 30, o.Every/2), within("surge.drones", float64(o.Drones), 1, 40), within("surge.hit", o.Hit, 0, 100), p.amounts(o.Gives, "surge: one gives")); why != "" {
			return why
		}
	}
	if o := w.Turret; o != nil {
		if why := first(within("turret.range", o.Range, 5, 100), within("turret.every", o.Every, 0.1, 60)); why != "" {
			return why
		}
	} else if p.guards() {
		return "a tool guards, so turret says how far and how often it shoots"
	}
	if o := w.Body; o != nil {
		if why := first(within("body.air", o.Air, 10, 86_400), within("body.refill", o.Refill, 0.1, 100), within("body.fed", o.Fed, 1, 1440), within("body.ration", o.Ration, 1, 100), within("body.choke", o.Choke, 0, 100), within("body.starve", o.Starve, 0, 100), within("body.recover", o.Recover, 0, 100)); why != "" {
			return why
		}
	}
	if o := w.Jump; o != nil {
		if why := first(within("jump.charge", o.Charge, 0, 1), within("jump.height", o.Height, 20, 200)); why != "" {
			return why
		}
	}
	if o := w.Landing; o != nil {
		return first(within("landing.height", o.Height, 10, 1000), within("landing.seconds", o.Seconds, 1, 60))
	}
	return ""
}

func (p *Package) teaches(manual string) bool {
	for _, r := range p.Recipes {
		if r.Manual == manual {
			return true
		}
	}
	return false
}

func (p *Package) guards() bool {
	for _, t := range p.Tools {
		if t.Guards {
			return true
		}
	}
	return false
}
