// Package story reads a story game's package: the files a game is made of,
// one thing to a file, from which both the server and the browser's engine
// play it. The engine holds no story of its own.
//
//	game.json                 the game's id, title and format
//	story/lines/<id>.json     a line of steps in order; one line is the main one
//	story/steps/<id>.json     a step: when it is ready, what it gives, spends and says
//	story/scenes/<id>.json    captions shown one after another, or the game's own words for a mechanic
//	play.json                 which steps the engine's own mechanics open and reach (Play.go)
//	items/<id>.json           what a player may hold, and where it is gathered
//	dialogues/<id>.json       what a person says
//
// with the files of its mechanics (Mechanics.go) and of where it happens
// (Places.go) beside them.
//
// Load checks the whole package and names the file of the first thing
// wrong with it. A file is JSON with its keys in order, indented by two
// spaces, so two people's changes to different things never meet.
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
	"sort"
	"strings"
)

// Format is the version of the files this server reads.
const Format = 1

// Package is a game's story, by id.
type Package struct {
	ID          string               `json:"id"`
	Title       string               `json:"title"`
	Description string               `json:"description,omitempty"`
	Format      int                  `json:"format"`
	Lines       map[string]*Line     `json:"lines"`
	Steps       map[string]*Step     `json:"steps"`
	Scenes      map[string]*Scene    `json:"scenes"`
	Items       map[string]*Item     `json:"items"`
	Dialogues   map[string]*Dialogue `json:"dialogues"`

	Play       *Play                 `json:"play"`
	Rules      *Rules                `json:"rules"`
	Creatures  map[string]*Creature  `json:"creatures"`
	Cards      map[string]*Card      `json:"cards"`
	Dishes     map[string]*Dish      `json:"dishes"`
	Notes      map[string]*Note      `json:"notes"`
	Links      map[string]*Link      `json:"links"`
	Wards      map[string]*Ward      `json:"wards"`
	Senses     map[string]*Sense     `json:"senses"`
	Finds      map[string]*Find      `json:"finds"`
	Companions map[string]*Companion `json:"companions"`
	Nights     map[string]*Night     `json:"nights"`

	Areas  map[string]*Area  `json:"areas"`
	Places map[string]*Place `json:"places"`
	Props  map[string]*Prop  `json:"props"`
	Models map[string]*Model `json:"models"`
}

// Line is steps in the order they are played.
type Line struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Main  bool     `json:"main,omitempty"`
	Steps []string `json:"steps"`
}

// Step is one thing the player does.
type Step struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	How   string `json:"how"` // what the player is told to do
	// Ready is when it can be reached; empty, once the step before it in
	// its line was.
	Ready string `json:"ready,omitempty"`
	// Gives and Spends change what the player holds, the first time only.
	// Spending never takes more than is held.
	Gives  map[string]int `json:"gives,omitempty"`
	Spends map[string]int `json:"spends,omitempty"`
	// Teaches raises skills by this much once it is reached.
	Teaches map[string]int `json:"teaches,omitempty"`
	Says    string         `json:"says,omitempty"` // said once it is reached; {name} is filled in
	Then    *Then          `json:"then,omitempty"` // what follows by itself
}

// The kinds of scene.
const (
	// Captions are lines shown one after another, which end by reaching a step.
	Captions = "captions"
	// Texts are the game's own words in place of the engine's (words.json),
	// by name.
	Texts = "texts"
	// Pages cover the view, a dream or something read, turned by the
	// player, and end by reaching a step.
	Pages = "pages"
	// Reading is cards laid for somebody, and the choice of what to tell them.
	Reading = "reading"
)

// Scene is something shown.
type Scene struct {
	ID    string            `json:"id"`
	Kind  string            `json:"kind"`
	Title string            `json:"title"`
	When  string            `json:"when,omitempty"` // when it can happen; empty, whenever the game asks
	Lines []string          `json:"lines,omitempty"`
	Every float64           `json:"every,omitempty"` // seconds from one line to the next
	Step  string            `json:"step,omitempty"`  // the step reached after the last line
	Texts map[string]string `json:"texts,omitempty"`
	// Asleep pages are a dream a night in a blessed place brings, once
	// their step can be reached.
	Asleep bool `json:"asleep,omitempty"`
	// Passes is the time captions take, once their step is reached.
	Passes *Passes `json:"passes,omitempty"`
	// A reading's own. With is the dialogue it takes the place of while its
	// step can be reached.
	With     string        `json:"with,omitempty"`
	Opening  string        `json:"opening,omitempty"`
	Kindly   string        `json:"kindly,omitempty"` // when the cards speak clearly
	Thin     string        `json:"thin,omitempty"`   // when they do not
	Question string        `json:"question,omitempty"`
	Cards    []ReadingCard `json:"cards,omitempty"`
	Tells    []Tell        `json:"tells,omitempty"`
}

// Item is something a player may hold.
type Item struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Note     string    `json:"note,omitempty"`
	Color    string    `json:"color,omitempty"` // #rrggbb
	Gathered *Gathered `json:"gathered,omitempty"`
	Effect   *Effect   `json:"effect,omitempty"` // while it is held
	// Mends ends it after a warm night, or one a ward heals.
	Mends bool `json:"mends,omitempty"`
}

// Gathered is where an item is taken by walking up to it. An item without
// it comes from a step, or is taken for a ward.
type Gathered struct {
	At    string `json:"at"`    // the place
	Order int    `json:"order"` // its place among those gathered there
}

// Dialogue is one conversation: nodes of the speaker's text, each with the
// player's answers, which lead to another node or end the talk.
type Dialogue struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Speaker     string `json:"speaker"`
	// For is the dialogue it takes the place of while When holds. Of
	// several that could, the first by id does.
	For     string                  `json:"for,omitempty"`
	When    string                  `json:"when,omitempty"`
	Reaches string                  `json:"reaches,omitempty"` // the step its end reaches
	Start   string                  `json:"start"`
	Nodes   map[string]DialogueNode `json:"nodes"`
}

// DialogueNode is one thing the speaker says and the player's answers.
type DialogueNode struct {
	Text    string           `json:"text"`
	Choices []DialogueChoice `json:"choices"`
}

// DialogueChoice is one answer: it leads to Next, or ends the talk.
type DialogueChoice struct {
	Text string `json:"text"`
	Next string `json:"next,omitempty"`
	End  bool   `json:"end,omitempty"`
}

// ids are names a condition can read
var (
	plainID    = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
	dashedID   = regexp.MustCompile(`^[a-z][A-Za-z0-9]*(-[A-Za-z0-9]+)*$`)
	colorValue = regexp.MustCompile(`^#[0-9a-f]{6}$`)
)

// Load reads a package from the folder holding its game.json and checks it.
func Load(files fs.FS) (*Package, error) {
	p := &Package{}
	if err := read(files, "game.json", p); err != nil {
		return nil, err
	}
	if !dashedID.MatchString(p.ID) || p.Title == "" {
		return nil, fmt.Errorf("game.json: a game needs an id and a title")
	}
	if p.Format != Format {
		return nil, fmt.Errorf("game.json: its format is %d; this server reads format %d", p.Format, Format)
	}
	if !reflect.DeepEqual(p, &Package{ID: p.ID, Title: p.Title, Description: p.Description, Format: p.Format}) {
		return nil, fmt.Errorf("game.json: what the game is made of goes in files of its own")
	}
	p.Rules = &Rules{}
	if err := read(files, "rules.json", p.Rules); err != nil {
		return nil, err
	}
	p.Play = &Play{}
	if err := read(files, "play.json", p.Play); err != nil {
		return nil, err
	}
	var err error
	if p.Creatures, err = folder(files, "creatures", dashedID, func(v *Creature) string { return v.ID }); err != nil {
		return nil, err
	}
	if p.Lines, err = folder(files, "story/lines", dashedID, func(l *Line) string { return l.ID }); err != nil {
		return nil, err
	}
	if p.Steps, err = folder(files, "story/steps", plainID, func(s *Step) string { return s.ID }); err != nil {
		return nil, err
	}
	if p.Scenes, err = folder(files, "story/scenes", dashedID, func(s *Scene) string { return s.ID }); err != nil {
		return nil, err
	}
	if p.Items, err = folder(files, "items", plainID, func(i *Item) string { return i.ID }); err != nil {
		return nil, err
	}
	if p.Dialogues, err = folder(files, "dialogues", dashedID, func(d *Dialogue) string { return d.ID }); err != nil {
		return nil, err
	}
	if p.Cards, err = folder(files, "cards", dashedID, func(v *Card) string { return v.ID }); err != nil {
		return nil, err
	}
	if p.Dishes, err = folder(files, "dishes", dashedID, func(v *Dish) string { return v.ID }); err != nil {
		return nil, err
	}
	if p.Notes, err = folder(files, "journal/notes", dashedID, func(v *Note) string { return v.ID }); err != nil {
		return nil, err
	}
	if p.Links, err = folder(files, "journal/links", dashedID, func(v *Link) string { return v.ID }); err != nil {
		return nil, err
	}
	if p.Wards, err = folder(files, "wards", plainID, func(v *Ward) string { return v.ID }); err != nil {
		return nil, err
	}
	if p.Senses, err = folder(files, "senses", dashedID, func(v *Sense) string { return v.ID }); err != nil {
		return nil, err
	}
	if p.Finds, err = folder(files, "finds", dashedID, func(v *Find) string { return v.ID }); err != nil {
		return nil, err
	}
	if p.Companions, err = folder(files, "companions", dashedID, func(v *Companion) string { return v.ID }); err != nil {
		return nil, err
	}
	if p.Nights, err = folder(files, "nights", dashedID, func(v *Night) string { return v.ID }); err != nil {
		return nil, err
	}
	if p.Areas, err = folder(files, "areas", dashedID, func(v *Area) string { return v.ID }); err != nil {
		return nil, err
	}
	if p.Places, err = folder(files, "places", dashedID, func(v *Place) string { return v.ID }); err != nil {
		return nil, err
	}
	if p.Props, err = folder(files, "props", dashedID, func(v *Prop) string { return v.ID }); err != nil {
		return nil, err
	}
	if p.Models, err = folder(files, "models", dashedID, func(v *Model) string { return v.ID }); err != nil {
		return nil, err
	}
	if err := p.check(); err != nil {
		return nil, err
	}
	return p, nil
}

// read decodes one file, refusing fields it does not know.
func read(files fs.FS, name string, v any) error {
	raw, err := fs.ReadFile(files, name)
	if err != nil {
		return fmt.Errorf("%s: the file is missing or cannot be read", name)
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if d.More() {
		return fmt.Errorf("%s: it holds more than one value", name)
	}
	return nil
}

func folder[T any](files fs.FS, dir string, id *regexp.Regexp, idOf func(*T) string) (map[string]*T, error) {
	out := map[string]*T{}
	entries, err := fs.ReadDir(files, dir)
	if err != nil {
		return out, nil // a game may have none of these yet
	}
	for _, e := range entries {
		name := path.Join(dir, e.Name())
		base, ok := strings.CutSuffix(e.Name(), ".json")
		if e.IsDir() || !ok {
			return nil, fmt.Errorf("%s: only .json files belong here", name)
		}
		v := new(T)
		if err := read(files, name, v); err != nil {
			return nil, err
		}
		if idOf(v) != base {
			return nil, fmt.Errorf("%s: its id is %q; it must be its file's name", name, idOf(v))
		}
		if !id.MatchString(base) {
			return nil, fmt.Errorf("%s: %q cannot be an id", name, base)
		}
		out[base] = v
	}
	return out, nil
}

func sorted[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// check reports the first thing wrong with the package.
func (p *Package) check() error {
	main := ""
	before := map[string]string{} // the step before each in its line
	in := map[string]string{}     // each step's line
	for _, id := range sorted(p.Lines) {
		l, file := p.Lines[id], "story/lines/"+id+".json"
		if l.Title == "" || len(l.Steps) == 0 {
			return fmt.Errorf("%s: a line needs a title and steps", file)
		}
		if l.Main {
			if main != "" {
				return fmt.Errorf("%s: the line %q is the main one already", file, main)
			}
			main = id
		}
		for i, s := range l.Steps {
			if p.Steps[s] == nil {
				return fmt.Errorf("%s: there is no step %q", file, s)
			}
			if in[s] != "" {
				return fmt.Errorf("%s: the step %q is in the line %q already", file, s, in[s])
			}
			in[s] = id
			if i > 0 {
				before[s] = l.Steps[i-1]
			}
		}
	}
	if main == "" {
		return fmt.Errorf("story/lines: one line must be the main one")
	}
	waits := map[string][]string{}
	for _, id := range sorted(p.Steps) {
		s, file := p.Steps[id], "story/steps/"+id+".json"
		if s.Title == "" || s.How == "" {
			return fmt.Errorf("%s: a step needs a title and how it is done", file)
		}
		if in[id] == "" {
			return fmt.Errorf("%s: the step is in no line", file)
		}
		for _, change := range []map[string]int{s.Gives, s.Spends} {
			for _, item := range sorted(change) {
				if p.Items[item] == nil {
					return fmt.Errorf("%s: there is no item %q", file, item)
				}
				if change[item] < 1 {
					return fmt.Errorf("%s: it gives or spends %d of %q; at least 1", file, change[item], item)
				}
			}
		}
		for _, skill := range sorted(s.Teaches) {
			if !slices.Contains(Skills, skill) || s.Teaches[skill] < 1 {
				return fmt.Errorf("%s: it can teach blade, polearm or reading, by 1 or more; not %q by %d", file, skill, s.Teaches[skill])
			}
		}
		if t := s.Then; t != nil {
			if p.Steps[t.Step] == nil || t.Step == id {
				return fmt.Errorf("%s: there is no other step %q to follow it", file, t.Step)
			}
			if t.After < 0 || (t.Sound != "" && !slices.Contains(Sounds, t.Sound)) {
				return fmt.Errorf("%s: what follows comes some seconds after it, with one of the engine's sounds (%s) or none", file, strings.Join(Sounds, ", "))
			}
		}
		if s.Ready == "" {
			if before[id] != "" {
				waits[id] = []string{before[id]}
			}
			continue
		}
		c, err := p.condition(file, s.Ready)
		if err != nil {
			return err
		}
		waits[id] = c.Steps
	}
	if err := circle(waits); err != nil {
		return err
	}
	for _, id := range sorted(p.Scenes) {
		s, file := p.Scenes[id], "story/scenes/"+id+".json"
		if s.Title == "" {
			return fmt.Errorf("%s: a scene needs a title", file)
		}
		if err := p.checkScene(file, s); err != nil {
			return err
		}
		if s.When != "" {
			if _, err := p.condition(file, s.When); err != nil {
				return err
			}
		}
	}
	for _, id := range sorted(p.Items) {
		i, file := p.Items[id], "items/"+id+".json"
		if i.Title == "" {
			return fmt.Errorf("%s: an item needs a title", file)
		}
		if i.Color != "" && !colorValue.MatchString(i.Color) {
			return fmt.Errorf("%s: %q is not a color such as #9b7fc4", file, i.Color)
		}
		if err := p.effect(file, i.Effect); err != nil {
			return err
		}
		if g := i.Gathered; g != nil && (g.At == "" || g.Order < 1) {
			return fmt.Errorf("%s: a gathered item needs where, and its order there from 1", file)
		}
	}
	for _, id := range sorted(p.Dialogues) {
		d, file := p.Dialogues[id], "dialogues/"+id+".json"
		if msg := d.Check(); msg != "" {
			return fmt.Errorf("%s: %s", file, msg)
		}
		if (d.For == "") != (d.When == "") {
			return fmt.Errorf("%s: for (the dialogue it takes the place of) and when go together", file)
		}
		if d.For != "" {
			if of := p.Dialogues[d.For]; of == nil || of.For != "" {
				return fmt.Errorf("%s: there is no dialogue %q for it to take the place of", file, d.For)
			}
			if _, err := p.condition(file, d.When); err != nil {
				return err
			}
		}
		if d.Reaches != "" && p.Steps[d.Reaches] == nil {
			return fmt.Errorf("%s: there is no step %q for its end to reach", file, d.Reaches)
		}
	}
	if err := p.checkPlaces(); err != nil {
		return err
	}
	if err := p.checkMechanics(); err != nil {
		return err
	}
	return p.checkPlay()
}

// checkScene refuses a scene without what its kind needs, or with what
// belongs to another kind.
func (p *Package) checkScene(file string, s *Scene) error {
	ends := func() error {
		if s.Step == "" || p.Steps[s.Step] == nil {
			return fmt.Errorf("%s: there is no step %q for it to end with", file, s.Step)
		}
		return nil
	}
	own := &Scene{ID: s.ID, Kind: s.Kind, Title: s.Title, When: s.When}
	switch s.Kind {
	case Captions:
		own.Lines, own.Every, own.Step, own.Passes = s.Lines, s.Every, s.Step, s.Passes
		if len(s.Lines) == 0 || s.Every <= 0 || (s.Passes != nil && (s.Passes.Days < 0 || s.Passes.Hour < 0 || s.Passes.Hour >= 24)) {
			return fmt.Errorf("%s: captions need lines, and every how many seconds one follows another", file)
		}
		if err := ends(); err != nil {
			return err
		}
	case Pages:
		own.Lines, own.Step, own.Asleep = s.Lines, s.Step, s.Asleep
		if len(s.Lines) == 0 {
			return fmt.Errorf("%s: pages need lines", file)
		}
		if err := ends(); err != nil {
			return err
		}
	case Texts:
		own.Texts = s.Texts
		if len(s.Texts) == 0 {
			return fmt.Errorf("%s: a scene of texts needs texts by name", file)
		}
		if err := checkWords(file, s); err != nil {
			return err
		}
	case Reading:
		own.Step, own.With, own.Opening, own.Kindly, own.Thin, own.Question, own.Cards, own.Tells = s.Step, s.With, s.Opening, s.Kindly, s.Thin, s.Question, s.Cards, s.Tells
		if err := p.checkReading(file, s); err != nil {
			return err
		}
		if err := ends(); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%s: there is no kind of scene %q", file, s.Kind)
	}
	if !reflect.DeepEqual(s, own) {
		return fmt.Errorf("%s: it holds something that does not belong to a scene of the kind %s", file, s.Kind)
	}
	return nil
}

// condition compiles a condition of a file, whose steps and items must exist.
func (p *Package) condition(file, src string) (*Condition, error) {
	c, err := Compile(src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	for _, s := range slices.Concat(c.Steps, c.not) {
		if p.Steps[s] == nil {
			return nil, fmt.Errorf("%s: %q reads a step %q that does not exist", file, src, s)
		}
	}
	for _, i := range c.Items {
		if p.Items[i] == nil {
			return nil, fmt.Errorf("%s: %q reads an item %q that does not exist", file, src, i)
		}
	}
	return c, nil
}

// circle refuses a step that waits, through others or not, for itself.
func circle(waits map[string][]string) error {
	const open, closed = 1, 2
	state := map[string]int{}
	var visit func(id string, trail []string) error
	visit = func(id string, trail []string) error {
		if state[id] == closed {
			return nil
		}
		trail = append(trail, id)
		if state[id] == open {
			at := slices.Index(trail, id)
			return fmt.Errorf("story/steps/%s.json: the step waits for itself (%s)", id, strings.Join(trail[at:], ", which waits for "))
		}
		state[id] = open
		for _, w := range waits[id] {
			if err := visit(w, trail); err != nil {
				return err
			}
		}
		state[id] = closed
		return nil
	}
	for _, id := range sorted(waits) {
		if err := visit(id, nil); err != nil {
			return err
		}
	}
	return nil
}

// StepIDs are the steps' ids, the main line's in order and then the others'.
func (p *Package) StepIDs() []string {
	lines := sorted(p.Lines)
	sort.SliceStable(lines, func(i, j int) bool { return p.Lines[lines[i]].Main && !p.Lines[lines[j]].Main })
	var out []string
	for _, l := range lines {
		out = append(out, p.Lines[l].Steps...)
	}
	return out
}

// GatheredItems are the ids of the items a player may gather.
func (p *Package) GatheredItems() []string {
	warded := map[string]bool{}
	for _, w := range p.Wards {
		for _, g := range w.Gathers {
			warded[g.Item] = true
		}
	}
	var out []string
	for _, id := range sorted(p.Items) {
		if p.Items[id].Gathered != nil || warded[id] {
			out = append(out, id)
		}
	}
	return out
}

// Check reports what is wrong with a dialogue: a start or next naming no
// node, or a node with no way on.
func (d *Dialogue) Check() string {
	if _, ok := d.Nodes[d.Start]; !ok {
		return fmt.Sprintf("its start %q is not a node", d.Start)
	}
	for _, id := range sorted(d.Nodes) {
		n := d.Nodes[id]
		if len(n.Choices) == 0 {
			return fmt.Sprintf("node %q has no choices", id)
		}
		for _, c := range n.Choices {
			if c.End {
				continue
			}
			if _, ok := d.Nodes[c.Next]; !ok {
				return fmt.Sprintf("node %q leads to %q, which is not a node", id, c.Next)
			}
		}
	}
	return ""
}
