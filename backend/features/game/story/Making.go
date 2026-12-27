package story

import (
	"fmt"
	"slices"
	"strings"
)

// What a world gives and what is made of it: materials, the recipes that
// turn some into others or into a tool, and what having a tool changes.

// Material is what is dug, refined or made.
type Material struct {
	ID    string `json:"id"`
	Title string `json:"title"`          // one of it, or some: jump coil, iron
	Many  string `json:"many,omitempty"` // several of it: jump coils; else its title
	// Kind says how it is counted and kept. ground is what the engine's
	// ground is made of (dust above, rock below, ore in seams), vein runs
	// through the rock, bulk is made: these are m³ and take room in a pack.
	// A part, which blocks are made of and a store keeps, and a thing are
	// counted and take none.
	Kind string `json:"kind" in:"ground vein bulk part thing"`
	// Order is its place in a list; of a vein, also which of the ground's
	// patterns it runs by, so changing it moves the vein.
	Order int                `json:"order"`
	Color string             `json:"color,omitempty"` // of a vein, in the ground
	Found map[string]float64 `json:"found,omitempty"` // of a vein: its share of the rock of a moon, an asteroid or a planet
	Most  float64            `json:"most,omitempty"`  // how many can be carried; else any
	How   string             `json:"how,omitempty"`   // how to come by it, told to who has none
	Fuel  *Fuel              `json:"fuel,omitempty"`
	Fits  *Fits              `json:"fits,omitempty"`
}

// Fuel is what burns under a forge's load.
type Fuel struct {
	Takes float64 `json:"takes"` // m³ a load
	Rate  float64 `json:"rate"`  // times as fast
}

// Fits is what one does fitted to a ship.
type Fits struct {
	Thrust float64 `json:"thrust,omitempty"` // added to its thrust, a share of it
	Most   float64 `json:"most,omitempty"`   // the thrust all of them may add
	Jump   bool    `json:"jump,omitempty"`   // it can jump
}

// Recipe is what is made of what, and where.
type Recipe struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	At    string `json:"at" in:"bench forge fabricator refinery"` // refinery: a ship's, out of its hold
	Order int    `json:"order"`                                   // its place among those made there
	// Takes and Gives are for one; at a forge and a refinery, for a m³.
	Takes map[string]float64 `json:"takes" of:"material"`
	Gives map[string]float64 `json:"gives,omitempty" of:"material"`
	Tool  string             `json:"tool,omitempty" of:"tool"` // what a bench makes
	// Seconds are how long one takes, at a forge a m³.
	Seconds float64 `json:"seconds,omitempty"`
	Load    string  `json:"load,omitempty" of:"material"` // what is put in a forge for it, one of what it takes
	Plain   bool    `json:"plain,omitempty"`              // what a forge makes when it is not said
	Least   float64 `json:"least,omitempty"`              // m³ worth putting in a forge
	Manual  string  `json:"manual,omitempty"`             // the manual that teaches it
	After   string  `json:"after,omitempty" of:"tool"`    // the tool it is made from
	// Starts and Made are what the player is told; {load} and {gives} are
	// the amounts, and {<material>} what it takes of another.
	Starts string `json:"starts,omitempty"`
	Made   string `json:"made,omitempty"`
}

// Tool is what having one changes.
type Tool struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Line   string  `json:"line"`             // what it does, after "it"
	Digs   *Digs   `json:"digs,omitempty"`   // the strongest one held digs
	Air    float64 `json:"air,omitempty"`    // seconds of air a suit holds with it
	Scans  *Scans  `json:"scans,omitempty"`  // shows what the rock holds
	Guards bool    `json:"guards,omitempty"` // set down, it shoots what comes
}

// Digs is how a tool digs.
type Digs struct {
	Bite  float64 `json:"bite"`  // m, the widest
	Every float64 `json:"every"` // seconds between bites
	Power float64 `json:"power"` // times bare hands
}

// Scans is how far a pulse reaches.
type Scans struct {
	Range float64 `json:"range"` // m
}

// Room is whether it is measured in m³ and takes room.
func (m *Material) Room() bool { return m.Kind == "ground" || m.Kind == "vein" || m.Kind == "bulk" }

// Several is what more than one is called.
func (m *Material) Several() string {
	if m.Many != "" {
		return m.Many
	}
	return m.Title
}

// Grounds are the materials the engine's ground is made of.
var Grounds = []string{"dust", "rock", "ore"}

// bodies are what a vein may run through.
var bodies = []string{"moon", "asteroid", "planet"}

// kept are names a pack holds other things under.
var kept = []string{"minerals", "parts", "blocks", "capacity", "food"}

func (p *Package) checkMaking() error {
	for _, id := range sorted(p.Materials) {
		if why := p.Materials[id].check(); why != "" {
			return fmt.Errorf("materials/%s.json: %s", id, why)
		}
	}
	veins := map[int]string{}
	for _, id := range sorted(p.Materials) {
		if m := p.Materials[id]; m.Kind == "vein" {
			if other := veins[m.Order]; other != "" {
				return fmt.Errorf("materials/%s.json: its order is that of %s; two veins cannot run alike", id, other)
			}
			veins[m.Order] = id
		}
	}
	for _, id := range sorted(p.Tools) {
		t := p.Tools[id]
		switch {
		case t.Title == "" || t.Line == "":
			return fmt.Errorf("tools/%s.json: a tool needs a title and a line saying what it does", id)
		case t.Digs != nil && (t.Digs.Bite <= 0 || t.Digs.Every <= 0 || t.Digs.Power <= 0), t.Scans != nil && t.Scans.Range <= 0, t.Air < 0:
			return fmt.Errorf("tools/%s.json: its numbers are above 0", id)
		}
	}
	loads, plain, made := map[string]string{}, "", map[string]int{}
	for _, id := range sorted(p.Recipes) {
		r := p.Recipes[id]
		if why := p.checkRecipe(r); why != "" {
			return fmt.Errorf("recipes/%s.json: %s", id, why)
		}
		made[r.At]++
		if r.At != "forge" {
			continue
		}
		if other := loads[r.Load]; other != "" {
			return fmt.Errorf("recipes/%s.json: %s is made of a load of %s already", id, other, r.Load)
		}
		loads[r.Load] = id
		if r.Plain && plain != "" {
			return fmt.Errorf("recipes/%s.json: %s is the plain one already", id, plain)
		}
		if r.Plain {
			plain = id
		}
	}
	if made["forge"] > 0 && plain == "" {
		return fmt.Errorf("recipes: one of those made at a forge is plain, made when nothing is said")
	}
	if made["fabricator"] > 3 {
		return fmt.Errorf("recipes: a fabricator makes three things at most, as many as it has keys")
	}
	if made["refinery"] > 1 {
		return fmt.Errorf("recipes: a ship's refinery makes one thing")
	}
	return nil
}

func (m *Material) check() string {
	switch {
	case m.Title == "":
		return "a material needs a title"
	case slices.Contains(kept, m.ID):
		return "a pack keeps something else under that name"
	case !slices.Contains(valuesOf(*m, "Kind"), m.Kind):
		return "its kind is one of " + strings.Join(valuesOf(*m, "Kind"), ", ")
	case (m.Kind == "ground") != slices.Contains(Grounds, m.ID):
		return "the ground is made of " + strings.Join(Grounds, ", ") + ", and of nothing else"
	case m.Kind == "vein" && (!colorValue.MatchString(m.Color) || len(m.Found) == 0 || m.Order < 1):
		return "a vein needs a color such as #9b7fc4, where it is found and an order from 1"
	case m.Kind != "vein" && (m.Color != "" || len(m.Found) > 0):
		return "only a vein has a color and is found in the ground"
	case m.Most < 0:
		return "the most that can be carried is above 0"
	case m.Fuel != nil && (!m.Room() || m.Fuel.Takes <= 0 || m.Fuel.Rate <= 0):
		return "fuel is measured in m³, and what it takes and its rate are above 0"
	case m.Fits != nil && (m.Kind != "thing" || m.Fits.Thrust < 0 || m.Fits.Most < m.Fits.Thrust || (m.Fits.Thrust > 0) == m.Fits.Jump):
		return "what fits a ship is a thing; it adds thrust, up to the most, or lets it jump"
	}
	for _, body := range sorted(m.Found) {
		if s := m.Found[body]; !slices.Contains(bodies, body) || s <= 0 || s > 0.5 {
			return "it is found in a moon, an asteroid or a planet, as a share of its rock above 0 and at most 0.5"
		}
	}
	return ""
}

func (p *Package) checkRecipe(r *Recipe) string {
	if r.Title == "" || !slices.Contains(valuesOf(*r, "At"), r.At) {
		return "a recipe needs a title and where it is made: " + strings.Join(valuesOf(*r, "At"), ", ")
	}
	if len(r.Takes) == 0 {
		return "it takes something"
	}
	if why := p.amounts(r.Takes, "it takes"); why != "" {
		return why
	}
	if why := p.amounts(r.Gives, "it gives"); why != "" {
		return why
	}
	if r.Seconds < 0 || r.Least < 0 {
		return "its seconds, and the least of a load, are above 0"
	}
	if r.At == "bench" {
		if p.Tools[r.Tool] == nil || len(r.Gives) > 0 {
			return fmt.Sprintf("a bench makes a tool; there is no %q, or it gives something as well", r.Tool)
		}
		if r.After != "" && p.Tools[r.After] == nil {
			return fmt.Sprintf("there is no tool %q to make it from", r.After)
		}
		return ""
	}
	if r.Tool != "" || r.Manual != "" || r.After != "" {
		return "only a bench makes tools, from manuals and other tools"
	}
	if len(r.Gives) == 0 {
		return "it gives something"
	}
	switch r.At {
	case "forge":
		if m := p.Materials[r.Load]; m == nil || !m.Room() || r.Takes[r.Load] != 1 {
			return "load is what is put in the forge, measured in m³, and it takes 1 of it"
		}
		if len(r.Gives) != 1 {
			return "a forge makes one thing of a load"
		}
	case "refinery":
		for _, of := range []map[string]float64{r.Takes, r.Gives} {
			for id := range of {
				if !p.Materials[id].Room() {
					return "a ship's hold carries only what is measured in m³"
				}
			}
		}
	}
	if (r.Load != "" || r.Plain || r.Least > 0) && r.At != "forge" {
		return "only a forge has a load, and a plain one"
	}
	return ""
}

// amounts refuses an amount that is not above 0, or of no material.
func (p *Package) amounts(of map[string]float64, what string) string {
	for _, id := range sorted(of) {
		if p.Materials[id] == nil {
			return fmt.Sprintf("%s %q; there is no such material", what, id)
		}
	}
	return above(of, what)
}
