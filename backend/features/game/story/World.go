package story

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// A game may have a world to dig, build and fly in: ships and buildings
// made of blocks, and contracts an outpost offers. What a design can do is
// said by its Can, never by its name, so a game may have a forge in
// anything it likes.

// WorldRules is world.json: how the game's worlds are made and what there is
// in them (Land.go).
type WorldRules struct {
	// Goals is the line whose steps a player is led through there.
	Goals     string     `json:"goals,omitempty" of:"line"`
	Outpost   *Outpost   `json:"outpost,omitempty"`
	Planet    *Planet    `json:"planet,omitempty"`
	Asteroids *Asteroids `json:"asteroids,omitempty"`
	Wrecks    *Wrecks    `json:"wrecks,omitempty"`
	Crop      *Crop      `json:"crop,omitempty"`
	Herd      *Herd      `json:"herd,omitempty"`
	Fish      *Fish      `json:"fish,omitempty"`
	Surge     *Surge     `json:"surge,omitempty"`
	Turret    *Turret    `json:"turret,omitempty"`
	Body      *Needs     `json:"body,omitempty"`
	Jump      *Jump      `json:"jump,omitempty"`
	Landing   *Landing   `json:"landing,omitempty"`
}

// Outpost is who offers the contracts, in order.
type Outpost struct {
	Name      string   `json:"name"`
	Title     string   `json:"title"`
	Line      string   `json:"line"` // what they say to whoever comes
	Contracts []string `json:"contracts" of:"contract"`
}

// Block is a type of block a design is made of.
type Block struct {
	ID    string  `json:"id"`
	Title string  `json:"title"`
	Mass  float64 `json:"mass"` // kg
	Color string  `json:"color"`
	Glow  string  `json:"glow,omitempty"`                                               // the light it gives off itself, #rrggbb
	Shape string  `json:"shape,omitempty" in:"slab glass frame bed bench furnace desk"` // else a box
	// Does is what the block does in a ship. A thruster's block in a design
	// says which way it pushes.
	Does string `json:"does,omitempty" in:"seat thrust turn store power hold refine"`
	// Cost is what one takes of each component, in a design that is paid for.
	Cost map[string]float64 `json:"cost,omitempty" of:"material"`
	// Assembled blocks can be made whole by an assembler.
	Assembled bool `json:"assembled,omitempty"`
}

// Design is a ship or a building: its blocks in its own grid, x right, y up
// and -z forward, the way its seat faces.
type Design struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	BlockSize   float64       `json:"blockSize"`
	Blocks      []DesignBlock `json:"blocks"`
	// Static is a building: it never moves and has no seat.
	Static bool `json:"static,omitempty"`
	// Lift is the share of its holds its thrusters lift; thruster kits add
	// to it, up to a full hold. Left out, a full one.
	Lift float64 `json:"lift,omitempty"`
	// Crew is how many may ride beside the pilot.
	Crew int `json:"crew,omitempty"`
	// Chip is a design whose every block costs its Cost, from the pack.
	Chip bool `json:"chip,omitempty"`
	// NeedsBay is laid out only on a finished bay, which then holds it.
	NeedsBay bool `json:"needsBay,omitempty"`
	// LaunchesFrom is what a bay lets it go through; else anywhere.
	LaunchesFrom string `json:"launchesFrom,omitempty" in:"tower"`
	// Ground is where it can stand; else on anything solid.
	Ground string `json:"ground,omitempty" in:"air"`
	Opens  *Opens `json:"opens,omitempty"` // when it can be laid out; else from the start
	Can    *Can   `json:"can,omitempty"`
}

// Opens is when a player may lay a design out: once a contract has opened
// it or one of those in With, or a skill of theirs has reached a level.
type Opens struct {
	With  []string `json:"with,omitempty" of:"design"`
	Skill string   `json:"skill,omitempty"`
	Level int      `json:"level,omitempty"`
	Says  string   `json:"says"` // why not yet
}

// DesignBlock is one block of a design.
type DesignBlock struct {
	Type string `json:"type" of:"block"`
	At   [3]int `json:"at"`
	Push string `json:"push,omitempty" in:"up down forward back left right"` // the way a thruster pushes the ship
}

// Can is what a design can do once it is built.
type Can struct {
	Bed        *Use   `json:"bed,omitempty"`        // slept in
	Bench      *Use   `json:"bench,omitempty"`      // makes tools
	Forge      *Forge `json:"forge,omitempty"`      // smelts and refines
	Fabricator *Use   `json:"fabricator,omitempty"` // makes finer things
	Store      *Use   `json:"store,omitempty"`      // holds stock
	Assembler  *Use   `json:"assembler,omitempty"`  // makes whole blocks
	Arms       *Use   `json:"arms,omitempty"`       // build a ship on a bay from whole blocks
	Bay        *Use   `json:"bay,omitempty"`        // holds a ship
	Pad        *Use   `json:"pad,omitempty"`        // charges a ship resting on it
	Tower      *Use   `json:"tower,omitempty"`      // opens a port over pads
}

// Use is where a player does it.
type Use struct {
	At string `json:"at,omitempty" of:"block"` // the block they stand at; else the whole of it
	// Alone works as soon as its blocks are placed; else once the whole
	// building is finished.
	Alone bool   `json:"alone,omitempty"`
	Power string `json:"power,omitempty" of:"block"` // a block it does not work without
	// Burns is what doing it takes from a store near it.
	Burns map[string]float64 `json:"burns,omitempty" of:"material"`
}

// Forge is how much a forge takes at once and how fast it works.
type Forge struct {
	Use
	Load float64 `json:"load"`          // m³
	Rate float64 `json:"rate"`          // times as fast
	Fed  bool    `json:"fed,omitempty"` // from a store near it, and into it
}

// Contract is what an outpost asks for, pays and opens.
type Contract struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Skill       string         `json:"skill"`
	XP          float64        `json:"xp"`
	Needs       *ContractNeeds `json:"needs,omitempty"`
	Design      string         `json:"design,omitempty" of:"design"`  // the ship it must be done with
	Unlocks     string         `json:"unlocks,omitempty" of:"design"` // the design it opens
	// Job is done again and again; Level is the level of its skill it needs.
	Job   bool `json:"job,omitempty"`
	Level int  `json:"level,omitempty"`
}

// ContractNeeds is what is handed over, or what the ship that brings it is.
type ContractNeeds struct {
	Complete bool               `json:"complete,omitempty"`           // every block placed
	Jump     bool               `json:"jump,omitempty"`               // a jump drive fitted
	Hold     map[string]float64 `json:"hold,omitempty" of:"material"` // m³ from its hold
	Pack     map[string]float64 `json:"pack,omitempty" of:"material"` // from the pack
}

// Uses are what a design can do, by name.
func (c *Can) Uses() map[string]*Use {
	out := map[string]*Use{}
	if c == nil {
		return out
	}
	v := reflect.ValueOf(*c)
	for i := range v.NumField() {
		name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ",")
		switch u := v.Field(i).Interface().(type) {
		case *Use:
			if u != nil {
				out[name] = u
			}
		case *Forge:
			if u != nil {
				out[name] = &u.Use
			}
		}
	}
	return out
}

// Of are the indices of a design's blocks of a type.
func (d *Design) Of(block string) []int {
	out := []int{}
	for i, b := range d.Blocks {
		if b.Type == block {
			out = append(out, i)
		}
	}
	return out
}

// Doing are the indices of a design's blocks that do something, by their
// types in blocks.
func (d *Design) Doing(does string, blocks map[string]*Block) []int {
	out := []int{}
	for i, b := range d.Blocks {
		if t := blocks[b.Type]; t != nil && t.Does == does {
			out = append(out, i)
		}
	}
	return out
}

// hasWorld is whether the game has anything of a world.
func (p *Package) hasWorld() bool {
	return p.World != nil || len(p.Designs)+len(p.Blocks)+len(p.Contracts)+len(p.Materials)+len(p.Recipes)+len(p.Tools) > 0
}

// goals is the line of the world's goals, or none.
func (p *Package) goals() string {
	if p.World == nil {
		return ""
	}
	return p.World.Goals
}

// hasStory is whether it has anything of a story; a game of a world alone
// has none. A world may have lines of steps, its goals, and texts too.
func (p *Package) hasStory() bool {
	if !p.hasWorld() {
		return true // it must begin with one of them, and always was a story
	}
	for _, s := range p.Scenes {
		if s.Kind != Texts {
			return true
		}
	}
	return p.Rules != nil || p.Play != nil ||
		len(p.Items)+len(p.Dialogues)+len(p.Creatures)+len(p.Cards)+len(p.Dishes)+len(p.Notes)+len(p.Links)+
			len(p.Wards)+len(p.Senses)+len(p.Finds)+len(p.Companions)+len(p.Nights)+len(p.Areas)+len(p.Places)+len(p.Props)+len(p.Models) > 0
}

func (p *Package) checkWorld() error {
	if p.World == nil {
		return fmt.Errorf("world.json: the file is missing or cannot be read")
	}
	if err := p.checkMaking(); err != nil {
		return err
	}
	for _, id := range sorted(p.Blocks) {
		if why := p.Blocks[id].check(); why != "" {
			return fmt.Errorf("blocks/%s.json: %s", id, why)
		}
		if why := p.amounts(p.Blocks[id].Cost, "it costs"); why != "" {
			return fmt.Errorf("blocks/%s.json: %s", id, why)
		}
	}
	for _, id := range sorted(p.Designs) {
		if why := p.checkDesign(p.Designs[id]); why != "" {
			return fmt.Errorf("designs/%s.json: %s", id, why)
		}
	}
	for _, id := range sorted(p.Contracts) {
		if why := p.checkContract(p.Contracts[id]); why != "" {
			return fmt.Errorf("contracts/%s.json: %s", id, why)
		}
	}
	if err := p.checkGoals(); err != nil {
		return err
	}
	if why := p.checkLand(); why != "" {
		return fmt.Errorf("world.json: %s", why)
	}
	offered := map[string]bool{}
	if o := p.World.Outpost; o != nil {
		if o.Name == "" || o.Title == "" {
			return fmt.Errorf("world.json: an outpost needs a name and a title")
		}
		for _, id := range o.Contracts {
			if p.Contracts[id] == nil || offered[id] {
				return fmt.Errorf("world.json: there is no contract %q, or it is offered twice", id)
			}
			offered[id] = true
		}
	}
	for _, id := range sorted(p.Contracts) {
		if !offered[id] {
			return fmt.Errorf("contracts/%s.json: the outpost in world.json does not offer it", id)
		}
	}
	return nil
}

// checkGoals refuses goals that are not there or read something the game has
// not got.
func (p *Package) checkGoals() error {
	if !p.hasStory() {
		for _, id := range sorted(p.Lines) {
			if id != p.World.Goals {
				return fmt.Errorf("story/lines/%s.json: nothing shows it; goals in world.json names the line a world shows", id)
			}
		}
	}
	if p.World.Goals == "" {
		return nil
	}
	l := p.Lines[p.World.Goals]
	if l == nil {
		return fmt.Errorf("world.json: there is no line %q for its goals", p.World.Goals)
	}
	if l.Main {
		return fmt.Errorf("story/lines/%s.json: the world's goals cannot be a story's main line", l.ID)
	}
	for _, id := range l.Steps {
		s, file := p.Steps[id], "story/steps/"+id+".json"
		if s.Ready != "" || len(s.Gives)+len(s.Spends)+len(s.Teaches) > 0 || s.Says != "" || s.Then != nil {
			return fmt.Errorf("%s: a goal of a world is only looked at: it has a title, how and reached, and nothing else", file)
		}
		g, err := CompileGoal(s.Reached)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		for _, of := range sorted(g.Reads) {
			for _, read := range g.Reads[of] {
				var kind string
				var there bool
				switch of {
				case "laid", "built":
					kind, there = "design", p.Designs[read] != nil
				case "handedIn":
					kind, there = "contract", p.Contracts[read] != nil
				default:
					kind, there = "material", p.Materials[read] != nil
				}
				if !there {
					return fmt.Errorf("%s: %q reads a %s %q that does not exist", file, s.Reached, kind, read)
				}
			}
		}
	}
	return nil
}

func (b *Block) check() string {
	switch {
	case b.Title == "" || b.Mass <= 0:
		return "a block needs a title and a mass above 0"
	case !colorValue.MatchString(b.Color) || (b.Glow != "" && !colorValue.MatchString(b.Glow)):
		return "a block's color, and its glow, are such as #9b7fc4"
	case b.Shape != "" && !slices.Contains(valuesOf(*b, "Shape"), b.Shape):
		return fmt.Sprintf("there is no shape %q; left out, it is a box", b.Shape)
	case b.Does != "" && !slices.Contains(valuesOf(*b, "Does"), b.Does):
		return fmt.Sprintf("a block does not %q; it does one of %s, or nothing", b.Does, strings.Join(valuesOf(*b, "Does"), ", "))
	}
	return ""
}

// above refuses a number of something that is not above 0.
func above(counts map[string]float64, what string) string {
	for _, id := range sorted(counts) {
		if counts[id] <= 0 {
			return fmt.Sprintf("%s %v of %q; it must be above 0", what, counts[id], id)
		}
	}
	return ""
}

// valuesOf are the values a field's tag allows.
func valuesOf(v any, field string) []string {
	f, _ := reflect.TypeOf(v).FieldByName(field)
	return strings.Fields(f.Tag.Get("in"))
}

func (p *Package) checkDesign(d *Design) string {
	if d.Title == "" || d.BlockSize <= 0 || len(d.Blocks) == 0 {
		return "a design needs a title, a blockSize above 0 and blocks"
	}
	seen := map[[3]int]bool{}
	seats := 0
	for i, b := range d.Blocks {
		t := p.Blocks[b.Type]
		switch {
		case t == nil:
			return fmt.Sprintf("blocks %d: there is no block %q", i, b.Type)
		case seen[b.At]:
			return fmt.Sprintf("blocks %d: two blocks at %v", i, b.At)
		case t.Does == "thrust" && !slices.Contains(valuesOf(b, "Push"), b.Push):
			return fmt.Sprintf("blocks %d: a thruster pushes up, down, forward, back, left or right", i)
		case t.Does != "thrust" && b.Push != "":
			return fmt.Sprintf("blocks %d: only a thruster pushes", i)
		case t.Does == "seat":
			seats++
		}
		seen[b.At] = true
	}
	switch {
	case d.Static && seats != 0:
		return "a building has no seat"
	case !d.Static && seats != 1:
		return "a ship has one block that is its seat"
	case d.Lift < 0 || d.Lift > 1:
		return "lift is a share of its holds, above 0 and at most 1"
	case d.Crew < 0:
		return "crew is how many ride beside the pilot"
	case d.LaunchesFrom != "" && (!d.NeedsBay || !slices.Contains(valuesOf(*d, "LaunchesFrom"), d.LaunchesFrom)):
		return "launchesFrom is tower, for a ship that needs a bay"
	case d.Ground != "" && !slices.Contains(valuesOf(*d, "Ground"), d.Ground):
		return "ground is air, or left out"
	case d.NeedsBay && d.Static:
		return "a building is not laid out on a bay"
	}
	if o := d.Opens; o != nil {
		if o.Says == "" || (o.Skill == "") != (o.Level == 0) || o.Level < 0 {
			return "opens needs what it says until then, and a skill and its level together"
		}
		for _, id := range o.With {
			if p.Designs[id] == nil {
				return fmt.Sprintf("there is no design %q for it to open with", id)
			}
		}
	}
	uses := d.Can.Uses()
	for _, name := range sorted(uses) {
		u := uses[name]
		for _, block := range []string{u.At, u.Power} {
			if block != "" && len(d.Of(block)) == 0 {
				return fmt.Sprintf("can.%s: the design has no block %q", name, block)
			}
		}
		if why := p.amounts(u.Burns, "it burns"); why != "" {
			return fmt.Sprintf("can.%s: %s", name, why)
		}
		if len(u.Burns) > 0 && name != "tower" {
			return fmt.Sprintf("can.%s: only a tower burns anything", name)
		}
		if u.Alone && u.At == "" {
			return fmt.Sprintf("can.%s: what works alone needs the block it is at", name)
		}
	}
	if d.Can != nil && d.Can.Forge != nil && (d.Can.Forge.Load <= 0 || d.Can.Forge.Rate <= 0) {
		return "can.forge: its load and rate are above 0"
	}
	return ""
}

func (p *Package) checkContract(c *Contract) string {
	if c.Title == "" || c.Skill == "" || c.XP <= 0 {
		return "a contract needs a title, the skill it teaches and its xp, above 0"
	}
	if c.Design != "" && p.Designs[c.Design] == nil {
		return fmt.Sprintf("there is no design %q", c.Design)
	}
	if c.Unlocks != "" && (p.Designs[c.Unlocks] == nil || p.Designs[c.Unlocks].Opens == nil) {
		return fmt.Sprintf("there is no design %q that waits to be opened", c.Unlocks)
	}
	if n := c.Needs; n != nil {
		for id := range n.Hold {
			if m := p.Materials[id]; m != nil && (!m.Room() || m.Kind == "vein") { // only what the ground is made of, and what is refined of it, is loaded
				return fmt.Sprintf("a ship's hold carries no %s; ask for it from the pack", m.Several())
			}
		}
		if why := p.amounts(n.Hold, "it needs"); why != "" {
			return why
		}
		return p.amounts(n.Pack, "it needs")
	}
	return ""
}
