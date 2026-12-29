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
//	lore/<id>.json            who and what is in its world (Lore.go)
//	maps/<id>.json            maps of it (Map.go)
//
// with the files of its mechanics (Mechanics.go), of where it happens
// (Places.go) and of a world to build in (World.go) beside them.
//
// Load checks the whole package and names the file of the first thing
// wrong with it. A file is JSON with its keys in order, indented by two
// spaces, so two people's changes to different things never meet.
package story

import (
	"bytes"
	"encoding/json"
	"errors"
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
	Assets map[string]*Asset `json:"assets"`
	Lore   map[string]*Lore  `json:"lore"`
	Maps   map[string]*Map   `json:"maps"`
	Style  *Style            `json:"style,omitempty"`

	World     *WorldRules          `json:"world,omitempty"`
	Designs   map[string]*Design   `json:"designs"`
	Blocks    map[string]*Block    `json:"blocks"`
	Contracts map[string]*Contract `json:"contracts"`
	Materials map[string]*Material `json:"materials"`
	Recipes   map[string]*Recipe   `json:"recipes"`
	Tools     map[string]*Tool     `json:"tools"`
}

// Game is game.json: what the game is called, and the version of its files.
type Game struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Format      int    `json:"format"`
}

// Line is steps in the order they are played.
type Line struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Main  bool     `json:"main,omitempty"`
	Steps []string `json:"steps" of:"step"`
}

// Step is one thing the player does.
type Step struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	How   string `json:"how"` // what the player is told to do
	// Ready is when it can be reached; empty, once the step before it in
	// its line was.
	Ready string `json:"ready,omitempty" of:"condition"`
	// Reached is what says a goal of the world is done (CompileGoal). Every
	// step of the line world.json names as its goals has it, and no other.
	Reached string `json:"reached,omitempty" of:"goal"`
	// Gives and Spends change what the player holds, the first time only.
	// Spending never takes more than is held.
	Gives  map[string]int `json:"gives,omitempty" of:"item"`
	Spends map[string]int `json:"spends,omitempty" of:"item"`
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
	Kind  string            `json:"kind" in:"captions texts pages reading"`
	Title string            `json:"title"`
	When  string            `json:"when,omitempty" of:"condition"` // when it can happen; empty, whenever the game asks
	Lines []string          `json:"lines,omitempty"`
	Every float64           `json:"every,omitempty"`          // seconds from one line to the next
	Step  string            `json:"step,omitempty" of:"step"` // the step reached after the last line
	Texts map[string]string `json:"texts,omitempty"`
	// Asleep pages are a dream a night in a blessed place brings, once
	// their step can be reached.
	Asleep bool `json:"asleep,omitempty"`
	// Passes is the time captions take, once their step is reached.
	Passes *Passes `json:"passes,omitempty"`
	// A reading's own. With is the dialogue it takes the place of while its
	// step can be reached.
	With     string        `json:"with,omitempty" of:"dialogue"`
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
	At    string `json:"at" of:"place"` // the place
	Order int    `json:"order"`         // its place among those gathered there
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
	For     string                  `json:"for,omitempty" of:"dialogue"`
	When    string                  `json:"when,omitempty" of:"condition"`
	Reaches string                  `json:"reaches,omitempty" of:"step"` // the step its end reaches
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
	p := empty()
	raw, err := file(files, "game.json")
	if err != nil {
		return nil, err
	}
	var g Game
	if err := decode("game.json", raw, &g); err != nil {
		return nil, err
	}
	p.ID, p.Title, p.Description, p.Format = g.ID, g.Title, g.Description, g.Format
	if err := p.named(); err != nil {
		return nil, err
	}
	for _, k := range Kinds {
		if k.Single {
			raw, err := file(files, k.Path(""))
			if errors.Is(err, fs.ErrNotExist) {
				continue // whether the game needs it is check's to say
			}
			if err != nil {
				return nil, err
			}
			if err := k.add(p, "", raw); err != nil {
				return nil, err
			}
			continue
		}
		entries, err := fs.ReadDir(files, k.Folder)
		if err != nil {
			continue // a game may have none of these yet
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue // .gitkeep and the like are nobody's file
			}
			name := path.Join(k.Folder, e.Name())
			id, ok := strings.CutSuffix(e.Name(), ".json")
			if !ok && k.ID == "asset" {
				continue // the files themselves, and what else is kept with them
			}
			if e.IsDir() || !ok {
				return nil, fmt.Errorf("%s: only .json files belong here", name)
			}
			raw, err := file(files, name)
			if err != nil {
				return nil, err
			}
			if err := k.add(p, id, raw); err != nil {
				return nil, err
			}
		}
	}
	if err := p.check(); err != nil {
		return nil, err
	}
	return p, nil
}

// missingFile is a file that is not there, or cannot be read.
type missingFile struct {
	name string
	why  error
}

func (m missingFile) Error() string { return m.name + ": the file is missing or cannot be read" }
func (m missingFile) Unwrap() error { return m.why }

func file(files fs.FS, name string) ([]byte, error) {
	raw, err := fs.ReadFile(files, name)
	if err != nil {
		return nil, missingFile{name, err}
	}
	return raw, nil
}

// decode reads one file, refusing fields it does not know.
func decode(name string, raw []byte, v any) error {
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
	if err := p.checkLines(); err != nil {
		return err
	}
	if err := p.checkScenes(); err != nil {
		return err
	}
	if err := p.checkAssets(); err != nil {
		return err
	}
	if err := p.checkLore(); err != nil {
		return err
	}
	if err := p.checkStyle(); err != nil {
		return err
	}
	if err := p.checkMaps(); err != nil {
		return err
	}
	if p.hasStory() {
		if err := p.checkStory(); err != nil {
			return err
		}
	}
	if p.hasWorld() {
		return p.checkWorld()
	}
	return nil
}

// checkLines refuses lines without steps, steps in no line or in two, and
// steps that say nothing.
func (p *Package) checkLines() error {
	in := map[string]string{} // each step's line
	for _, id := range sorted(p.Lines) {
		l, file := p.Lines[id], "story/lines/"+id+".json"
		if l.Title == "" || len(l.Steps) == 0 {
			return fmt.Errorf("%s: a line needs a title and steps", file)
		}
		for _, s := range l.Steps {
			if p.Steps[s] == nil {
				return fmt.Errorf("%s: there is no step %q", file, s)
			}
			if in[s] != "" {
				return fmt.Errorf("%s: the step %q is in the line %q already", file, s, in[s])
			}
			in[s] = id
		}
	}
	for _, id := range sorted(p.Steps) {
		s, file := p.Steps[id], "story/steps/"+id+".json"
		if s.Title == "" || s.How == "" {
			return fmt.Errorf("%s: a step needs a title and how it is done", file)
		}
		if in[id] == "" {
			return fmt.Errorf("%s: the step is in no line", file)
		}
		if goal := p.goals() == in[id]; goal != (s.Reached != "") {
			if goal {
				return fmt.Errorf("%s: a world's goals show it, so it needs reached: what says it is done", file)
			}
			return fmt.Errorf("%s: only a step of the line that world.json names as its goals has reached; a story reaches this one", file)
		}
	}
	return nil
}

func (p *Package) checkStory() error {
	if p.Rules == nil {
		return missingFile{name: "rules.json"}
	}
	if p.Play == nil {
		return missingFile{name: "play.json"}
	}
	main := ""
	before := map[string]string{} // the step before each in its line
	for _, id := range sorted(p.Lines) {
		l := p.Lines[id]
		if l.Main {
			if main != "" {
				return fmt.Errorf("story/lines/%s.json: the line %q is the main one already", id, main)
			}
			main = id
		}
		for i := 1; i < len(l.Steps); i++ {
			before[l.Steps[i]] = l.Steps[i-1]
		}
	}
	if main == "" {
		return fmt.Errorf("story/lines: one line must be the main one")
	}
	waits := map[string][]string{}
	for _, id := range sorted(p.Steps) {
		s, file := p.Steps[id], "story/steps/"+id+".json"
		if s.Reached != "" {
			continue // a world's goal, which checkGoals looks at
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
			if p.storyStep(t.Step) == nil || t.Step == id {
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
		if d.Reaches != "" && p.storyStep(d.Reaches) == nil {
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

func (p *Package) checkScenes() error {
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
	return nil
}

// checkScene refuses a scene without what its kind needs, or with what
// belongs to another kind.
func (p *Package) checkScene(file string, s *Scene) error {
	ends := func() error {
		if s.Step == "" || p.storyStep(s.Step) == nil {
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
	return c, p.reads(file, src, c, func(id string) bool { return p.storyStep(id) != nil })
}

// reads reports a step or an item a condition reads that does not exist.
func (p *Package) reads(file, src string, c *Condition, step func(string) bool) error {
	for _, s := range slices.Concat(c.Steps, c.not) {
		if !step(s) {
			return fmt.Errorf("%s: %q reads a step %q that does not exist", file, src, s)
		}
	}
	for _, i := range c.Items {
		if p.Items[i] == nil {
			return fmt.Errorf("%s: %q reads an item %q that does not exist", file, src, i)
		}
	}
	return nil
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

// storyStep is a step a story can reach: not a world's goal, which is only
// looked at.
func (p *Package) storyStep(id string) *Step {
	if s := p.Steps[id]; s != nil && s.Reached == "" {
		return s
	}
	return nil
}

// StepIDs are the story's steps' ids, the main line's in order and then the
// others'.
func (p *Package) StepIDs() []string {
	lines := sorted(p.Lines)
	sort.SliceStable(lines, func(i, j int) bool { return p.Lines[lines[i]].Main && !p.Lines[lines[j]].Main })
	var out []string
	for _, l := range lines {
		if l != p.goals() {
			out = append(out, p.Lines[l].Steps...)
		}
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
