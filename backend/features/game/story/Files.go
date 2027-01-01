package story

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

// Kind is one kind of thing a game is made of, each in a file of its own.
type Kind struct {
	ID          string // step, dialogue, ...
	Title       string
	Folder      string // where its files are; "" for a Single one
	Description string // what it is, for a person or a model writing one (Fields says what its file holds)
	// Single kinds have one file, named after them: rules, play, world
	// and style. A story has the first two, a game with a world to build in the
	// third.
	Single bool

	ids *regexp.Regexp
	has func(p *Package) []string
	put func(p *Package, id, name string, raw []byte) error
	new func() (value any, id func() string)
}

// Path is one of the kind's files.
func (k Kind) Path(id string) string {
	if k.Single {
		return k.ID + ".json"
	}
	return path.Join(k.Folder, id+".json")
}

// Kinds are the kinds of thing a game is made of, in the order they are read.
var Kinds = []Kind{
	single("rules", "Rules", "The numbers of its mechanics: how a day runs, its moons, the body, the inner pool, readings and senses.",
		func(p *Package) **Rules { return &p.Rules }),
	single("play", "Mechanics", "Which mechanics the game has, and the step each opens from and reaches. One left out is not played.",
		func(p *Package) **Play { return &p.Play }),
	many("creature", "Creature", "creatures", dashedID, "A foe. A person of that kind in an area is one.",
		func(p *Package) *map[string]*Creature { return &p.Creatures }, func(v *Creature) string { return v.ID }),
	many("line", "Line of steps", "story/lines", dashedID, "Steps in the order they are played. A story has one main line. The line world.json names as its goals is what a player of the world is led through.",
		func(p *Package) *map[string]*Line { return &p.Lines }, func(v *Line) string { return v.ID }),
	many("step", "Step", "story/steps", plainID, "One thing the player does. how is what they are told to do; ready is a condition, else it is ready once the step before it in its line was reached; what it gives and spends counts the first time; then is one that follows by itself, after some seconds. A condition reads done.<step>, items.<item>, told, day, hour, night, dark, greater and lesser. A step of a world's goals has only a title, how and reached: what says it is done, reading walked, flown, laid.<design>, built.<design>, handedIn.<contract>, pack.<material>, hold.<material> and food; an id with dashes is written handedIn['first-job'].",
		func(p *Package) *map[string]*Step { return &p.Steps }, func(v *Step) string { return v.ID }),
	many("scene", "Scene", "story/scenes", dashedID, "Something shown, by its kind: captions {lines, every (seconds), step, passes?}, texts {texts: {<name>: text}} (words in place of the engine's own; in these and every other text {key.herbal} is the key the player has for it, so never write a key by its letter), pages {lines, step, asleep?} or reading {with, opening, kindly, thin, question, cards, tells, step}.",
		func(p *Package) *map[string]*Scene { return &p.Scenes }, func(v *Scene) string { return v.ID }),
	many("item", "Item", "items", plainID, "What a player may hold, where it is gathered and what holding it changes. A color is #rrggbb.",
		func(p *Package) *map[string]*Item { return &p.Items }, func(v *Item) string { return v.ID }),
	many("dialogue", "Dialogue", "dialogues", dashedID, "What a person says: nodes of their text, each with the player's choices, which lead to a next node or end the talk. for and when go together: the dialogue it takes the place of while the condition holds. reaches is the step its end reaches.",
		func(p *Package) *map[string]*Dialogue { return &p.Dialogues }, func(v *Dialogue) string { return v.ID }),
	many("card", "Card", "cards", dashedID, "A card of the deck a day's card is drawn from.",
		func(p *Package) *map[string]*Card { return &p.Cards }, func(v *Card) string { return v.ID }),
	many("dish", "Dish", "dishes", dashedID, "Something cooked at a hearth, made of an item (herb).",
		func(p *Package) *map[string]*Dish { return &p.Dishes }, func(v *Dish) string { return v.ID }),
	many("note", "Note", "journal/notes", dashedID, "What the journal keeps once a step is reached.",
		func(p *Package) *map[string]*Note { return &p.Notes }, func(v *Note) string { return v.ID }),
	many("link", "Link between notes", "journal/links", dashedID, "What two notes put together tell, and the step that reaches.",
		func(p *Package) *map[string]*Link { return &p.Links }, func(v *Link) string { return v.ID }),
	many("lore", "Lore", "lore", dashedID, "Somebody, something or a truth of the game's world: what it is, what the player may read of it (text) and when (known, a condition, in which done.<goal> is a goal of the game's world; from the start without one, and for good once it held), and which of the game's parts it is. Without a text the player is told nothing. differs says how it is otherwise here than in the books it comes from, for who makes the game alone. entry and seen join it to a story bible (game.lore gives both); leave them out for what only the game has.",
		func(p *Package) *map[string]*Lore { return &p.Lore }, func(v *Lore) string { return v.ID }),
	many("map", "Map", "maps", dashedID, "A map of the game's world, or of one place in it (of, by its lore), which the player unfolds with L: how wide it is in km, its style, and pins, where the places are that lore tells of: a point [x, y] in widths of the map from its north west corner, y at most 0.75. A place appears once its lore is known, and the areas its lore names are there. With journeys, going from area to area takes the time the map has it take, on foot or on horseback for who holds the item horse; speeds are km a day. The land (land, lakes and woods, a grid of 96 by 72 in base64), its lines and regions come from a map of Story Desk, which a person takes in the game's Lore tab: never write or change land, lakes, woods, lines, regions, entry or seen, and change a map with game.changePart, so that they stay.",
		func(p *Package) *map[string]*Map { return &p.Maps }, func(v *Map) string { return v.ID }),
	single("style", "Style", "How everything in the game is to look, for who makes its models and pictures: in a sentence or two (summary), the palette with what each colour is for (#rrggbb, those most used first), the proportions of people and things, how much detail and where it goes, how materials are drawn, the light, words to keep to and what is never in it. Each is made from its own look and this. A player gets nothing of it.",
		func(p *Package) **Style { return &p.Style }),
	many("ward", "Ward", "wards", plainID, "A ward to lay at a place. Its id is the step laying it reaches, which says what it takes.",
		func(p *Package) *map[string]*Ward { return &p.Wards }, func(v *Ward) string { return v.ID }),
	many("sense", "Sense", "senses", dashedID, "A smell or a sound, noticed near its place.",
		func(p *Package) *map[string]*Sense { return &p.Senses }, func(v *Sense) string { return v.ID }),
	many("find", "Find", "finds", dashedID, "Something to look at. Looking at all of a step's reaches it.",
		func(p *Package) *map[string]*Find { return &p.Finds }, func(v *Find) string { return v.ID }),
	many("companion", "Companion", "companions", dashedID, "Somebody who comes along once a step is reached, joined by a dialogue.",
		func(p *Package) *map[string]*Companion { return &p.Companions }, func(v *Companion) string { return v.ID }),
	many("night", "Night", "nights", dashedID, "A night when something comes: the step waiting for it reaches, and the step holding the house until dawn does.",
		func(p *Package) *map[string]*Night { return &p.Nights }, func(v *Night) string { return v.ID }),
	many("area", "Area", "areas", dashedID, "An area of the story: how it is known (start, inside, empty, with a dialogue or called a name) and how it is laid out, in cells, people in metres.",
		func(p *Package) *map[string]*Area { return &p.Areas }, func(v *Area) string { return v.ID }),
	many("place", "Place", "places", dashedID, "A place in an area, found by the pieces that stand there (at, one way of them), and what coming there does, says and gives.",
		func(p *Package) *map[string]*Place { return &p.Places }, func(v *Place) string { return v.ID }),
	many("prop", "Prop", "props", dashedID, "What stands at a place, and when.",
		func(p *Package) *map[string]*Prop { return &p.Props }, func(v *Prop) string { return v.ID }),
	many("model", "Model", "models", dashedID, "How something looks, made of plain shapes and of models kept as files (asset).",
		func(p *Package) *map[string]*Model { return &p.Models }, func(v *Model) string { return v.ID }),
	many("asset", "File", "assets", dashedID, "A model, a picture or a sound made elsewhere, beside what is written here: assets/<id>.json says what it is (type), who made it (credit) and where it is kept, and assets/<id>.<type> is the file itself. sha256 and size are the file's own, filled in when it is put in; without them the file is not here yet. A glb is a model a part of a model shows (asset); a png, jpg or webp a picture on a shape (picture).",
		func(p *Package) *map[string]*Asset { return &p.Assets }, func(v *Asset) string { return v.ID }),
	single("world", "World", "How the game's worlds are made and what there is in them: its goals (the line of steps a player is led through); its outpost with the contracts it offers, in order; the planet with air, the asteroids and the wrecks; what is planted, hunted and fished; what comes down on the moon and the turret against it; what a body needs; the jump and the first landing. What is left out is not there. Distances are metres and times seconds, but how long a full stomach lasts (minutes).",
		func(p *Package) **WorldRules { return &p.World }),
	many("block", "Block", "blocks", plainID, "A type of block that ships and buildings are made of: its mass in kg, how it looks, what it does in a ship (seat, thrust, turn, store, power, hold or refine) and what it costs of each component.",
		func(p *Package) *map[string]*Block { return &p.Blocks }, func(v *Block) string { return v.ID }),
	many("design", "Ship or building", "designs", plainID, "A ship or a building as a player lays it out: its blocks in its own grid (x right, y up, -z forward), when it opens, and what it can do: a bed, bench, forge, fabricator, store, assembler, arms, bay, pad or tower, each at a block of it. A chip design's blocks cost what they cost.",
		func(p *Package) *map[string]*Design { return &p.Designs }, func(v *Design) string { return v.ID }),
	many("contract", "Contract", "contracts", dashedID, "What the outpost asks for, handed in with a ship beside it, the skill it teaches and the design it opens. A job is done again and again.",
		func(p *Package) *map[string]*Contract { return &p.Contracts }, func(v *Contract) string { return v.ID }),
	many("material", "Material", "materials", plainID, "What is dug, refined or made. Its kind is ground (dust, rock and ore, which the engine's ground is made of), vein (through the rock, with a color and where it is found: moon, asteroid or planet, as a share of the rock), bulk (made, in m³ as those are), part (counted; blocks are made of them) or thing (counted, only carried). It may fuel a forge, or fit a ship.",
		func(p *Package) *map[string]*Material { return &p.Materials }, func(v *Material) string { return v.ID }),
	many("recipe", "Recipe", "recipes", plainID, "What is made of what, and where: a tool at a bench, a load at a forge (its amounts are for a m³ of the load), something finer at a fabricator, or what a ship's refinery makes of its hold.",
		func(p *Package) *map[string]*Recipe { return &p.Recipes }, func(v *Recipe) string { return v.ID }),
	many("tool", "Tool", "tools", plainID, "What having it changes: how the player digs, the air their suit holds, a pulse that shows what the rock holds, or a guard to set down.",
		func(p *Package) *map[string]*Tool { return &p.Tools }, func(v *Tool) string { return v.ID }),
}

// KindOf is a kind by its id.
func KindOf(id string) (Kind, bool) {
	i := slices.IndexFunc(Kinds, func(k Kind) bool { return k.ID == id })
	if i < 0 {
		return Kind{}, false
	}
	return Kinds[i], true
}

// Fields is what the kind's file holds, as {name: type}, a ? marking what
// may be left out.
func (k Kind) Fields() string {
	v, _ := k.new()
	return fields(reflect.TypeOf(v), nil)
}

// fields describes a type; one inside itself is named, not told again.
func fields(t reflect.Type, in []reflect.Type) string {
	switch t.Kind() {
	case reflect.Pointer:
		return fields(t.Elem(), in)
	case reflect.Struct:
		if slices.Contains(in, t) {
			return "another " + strings.ToLower(t.Name())
		}
		var out []string
		for _, f := range reflect.VisibleFields(t) { // those of an embedded one too
			name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "" || name == "-" {
				continue
			}
			if options == "omitempty" {
				name += "?"
			}
			out = append(out, name+": "+fields(f.Type, append(in, t)))
		}
		return "{" + strings.Join(out, ", ") + "}"
	case reflect.Map:
		return "{<id>: " + fields(t.Elem(), in) + "}"
	case reflect.Slice:
		return "[" + fields(t.Elem(), in) + "]"
	case reflect.Array:
		return "[" + strings.Join(slices.Repeat([]string{fields(t.Elem(), in)}, t.Len()), ", ") + "]"
	case reflect.Float64:
		return "number"
	case reflect.Int:
		return "integer"
	case reflect.Bool:
		return "true"
	}
	return t.Kind().String()
}

func many[T any](id, title, folder string, ids *regexp.Regexp, description string, field func(*Package) *map[string]*T, idOf func(*T) string) Kind {
	return Kind{ID: id, Title: title, Folder: folder, Description: description, ids: ids,
		has: func(p *Package) []string { return sorted(*field(p)) },
		put: func(p *Package, id, name string, raw []byte) error {
			v := new(T)
			if err := decode(name, raw, v); err != nil {
				return err
			}
			(*field(p))[id] = v
			return nil
		},
		new: func() (any, func() string) {
			v := new(T)
			return v, func() string { return idOf(v) }
		}}
}

func single[T any](id, title, description string, field func(*Package) **T) Kind {
	return Kind{ID: id, Title: title, Description: description, Single: true,
		has: func(p *Package) []string {
			if *field(p) == nil {
				return nil
			}
			return []string{""}
		},
		put: func(p *Package, _, name string, raw []byte) error {
			v := new(T)
			*field(p) = v
			return decode(name, raw, v)
		},
		new: func() (any, func() string) { return new(T), func() string { return "" } }}
}

// Read reads one file of the kind by itself and gives it as it is kept:
// JSON with its keys in order and nothing that says nothing. What it names
// of the rest of the game is Load's to check.
func (k Kind) Read(id string, raw []byte) (json.RawMessage, error) {
	name := k.Path(id)
	if !k.Single && !k.ids.MatchString(id) {
		return nil, fmt.Errorf("%s: %q cannot be an id; begin it with a small letter and use letters and digits%s", name, id, map[bool]string{true: ", with dashes between words"}[k.ids == dashedID])
	}
	v, idOf := k.new()
	if err := decode(name, raw, v); err != nil {
		return nil, err
	}
	if own := idOf(); !k.Single && own != id {
		return nil, fmt.Errorf("%s: its id is %q; it must be its file's name", name, own)
	}
	whole, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if err := checkKeys(name, whole); err != nil {
		return nil, err
	}
	return inOrder(whole)
}

func (k Kind) add(p *Package, id string, raw []byte) error {
	if _, err := k.Read(id, raw); err != nil {
		return err
	}
	return k.put(p, id, k.Path(id), raw)
}

// inOrder is a JSON object with its keys in order.
func inOrder(raw []byte) (json.RawMessage, error) {
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(b.Bytes()), nil
}

// Write is a file's bytes: the value with its keys in order, indented by
// two spaces, and a line end. The same value always gives the same bytes.
func Write(value json.RawMessage) ([]byte, error) {
	one, err := inOrder(value)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := json.Indent(&b, one, "", "  "); err != nil {
		return nil, err
	}
	b.WriteByte('\n')
	return heightsInRows(b.Bytes()), nil
}

// heights is the land under an area as Indent writes it, a line a number.
var heights = regexp.MustCompile(`"heights": \[(\s*\[[-\d,\s]*\],?)+\s*\]`)

// heightsInRows puts each row of an area's heights on a line of its own, so
// that the file reads as the land lies and a hill changes few lines of it.
func heightsInRows(b []byte) []byte {
	if !bytes.Contains(b, []byte(`"heights": [`)) {
		return b
	}
	return heights.ReplaceAllFunc(b, func(m []byte) []byte {
		head, rest, _ := bytes.Cut(m, []byte("["))
		out := append(slices.Clone(head), '[')
		for {
			from, to := bytes.IndexByte(rest, '['), bytes.IndexByte(rest, ']')
			if from < 0 {
				return append(out, rest...)
			}
			out = append(append(out, rest[:from]...), bytes.Join(bytes.Fields(rest[from:to+1]), nil)...)
			rest = rest[to+1:]
		}
	})
}

// File is one file of a game as it is kept: its kind, its id ("" for a
// Single kind) and what it holds.
type File struct {
	Kind  string          `json:"kind"`
	ID    string          `json:"id,omitempty"`
	Value json.RawMessage `json:"value"`
}

// Files are a package's files, in the order of Kinds and then of their ids.
func Files(files fs.FS) (Game, []File, error) {
	var g Game
	raw, err := file(files, "game.json")
	if err != nil {
		return g, nil, err
	}
	if err := decode("game.json", raw, &g); err != nil {
		return g, nil, err
	}
	p, err := Load(files)
	if err != nil {
		return g, nil, err
	}
	var out []File
	for _, k := range Kinds {
		for _, id := range k.has(p) {
			raw, err := file(files, k.Path(id))
			if err != nil {
				return g, nil, err
			}
			value, err := k.Read(id, raw)
			if err != nil {
				return g, nil, err
			}
			out = append(out, File{Kind: k.ID, ID: id, Value: value})
		}
	}
	return g, out, nil
}

// Assemble puts together what there is of a game, whole or not: for what
// asks only which steps and items it has. Parts it cannot read are left out.
func Assemble(g Game, parts []File) *Package {
	p := empty()
	p.ID, p.Title, p.Description, p.Format = g.ID, g.Title, g.Description, g.Format
	for _, part := range parts {
		if k, ok := KindOf(part.Kind); ok {
			_ = k.add(p, part.ID, part.Value)
		}
	}
	return p
}

// Build puts a game together from its parts and checks it as Load does,
// naming the file of the first thing wrong.
func Build(g Game, parts []File) (*Package, error) {
	p := empty()
	p.ID, p.Title, p.Description, p.Format = g.ID, g.Title, g.Description, g.Format
	if err := p.named(); err != nil {
		return nil, err
	}
	for _, part := range parts {
		k, ok := KindOf(part.Kind)
		if !ok {
			return nil, fmt.Errorf("%s: this server knows no such kind", part.Kind)
		}
		if err := k.add(p, part.ID, part.Value); err != nil {
			return nil, err
		}
	}
	if err := p.check(); err != nil {
		return nil, err
	}
	return p, nil
}

// empty is a package holding nothing: no map is nil, so it is given to a
// browser whole.
func empty() *Package {
	return &Package{
		Lines: map[string]*Line{}, Steps: map[string]*Step{}, Scenes: map[string]*Scene{}, Items: map[string]*Item{}, Dialogues: map[string]*Dialogue{},
		Creatures: map[string]*Creature{}, Cards: map[string]*Card{}, Dishes: map[string]*Dish{}, Notes: map[string]*Note{}, Links: map[string]*Link{},
		Wards: map[string]*Ward{}, Senses: map[string]*Sense{}, Finds: map[string]*Find{}, Companions: map[string]*Companion{}, Nights: map[string]*Night{},
		Areas: map[string]*Area{}, Places: map[string]*Place{}, Props: map[string]*Prop{}, Models: map[string]*Model{}, Assets: map[string]*Asset{},
		Designs: map[string]*Design{}, Blocks: map[string]*Block{}, Contracts: map[string]*Contract{},
		Materials: map[string]*Material{}, Recipes: map[string]*Recipe{}, Tools: map[string]*Tool{}, Lore: map[string]*Lore{}, Maps: map[string]*Map{},
	}
}

func (p *Package) named() error {
	if !dashedID.MatchString(p.ID) || p.Title == "" {
		return fmt.Errorf("game.json: a game needs an id and a title")
	}
	if p.Format != Format {
		return fmt.Errorf("game.json: its format is %d; this server reads format %d", p.Format, Format)
	}
	return nil
}
