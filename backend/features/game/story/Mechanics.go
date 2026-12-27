package story

import (
	"fmt"
	"slices"
)

// What a story's mechanics are made of. How a card is drawn, a body grows
// cold or a scent carries is the engine's; which cards there are, how cold
// and what it smells of is the game's.
//
//	rules.json                  the clock, the moons, the inner pool, the body, readings and senses
//	cards/<id>.json             the deck a day's card is drawn from
//	dishes/<id>.json            what can be cooked at a hearth
//	journal/notes/<id>.json     what the player writes down once a step is reached
//	journal/links/<id>.json     what two notes put together tell
//	wards/<id>.json             a ward to lay: when, where, and what is gathered for it
//	senses/<id>.json            a smell or a sound, and when it is there
//	finds/<id>.json             something to look at in an area a step is about
//	companions/<id>.json        who goes with the player, and how they fight
//	nights/<id>.json            a night of holding a house until dawn

// Rules are the numbers of a game's mechanics.
type Rules struct {
	Clock   ClockRules   `json:"clock"`
	Moons   MoonRules    `json:"moons"`
	Hum     HumRules     `json:"hum"`
	Body    Body         `json:"body"` // the body a story starts with
	Reading ReadingRules `json:"reading"`
	Senses  SenseRules   `json:"senses"`
}

// ClockRules are how a day runs. A night belongs to the evening it starts in.
type ClockRules struct {
	SecondsPerHour float64 `json:"secondsPerHour"` // real seconds to an hour of play
	FirstNight     int     `json:"firstNight"`     // the calendar night the story starts on
	StartHour      float64 `json:"startHour"`
	Dawn           float64 `json:"dawn"`
	Dusk           float64 `json:"dusk"`
	Wake           float64 `json:"wake"`
}

// MoonRules are the sky's two moons.
type MoonRules struct {
	Greater MoonRule `json:"greater"`
	Lesser  MoonRule `json:"lesser"`
	// None is how much of each may still be lit on a night with no moon
	None struct {
		Greater float64 `json:"greater"`
		Lesser  float64 `json:"lesser"`
	} `json:"none"`
}

// MoonRule is one moon: how many nights it takes, how many nights into its
// round the calendar starts, and below and above what share lit it counts
// as dark and as full.
type MoonRule struct {
	Period int     `json:"period"`
	Offset int     `json:"offset"`
	Dark   float64 `json:"dark"`
	Full   float64 `json:"full"`
}

// HumRules are the inner pool: how a breath fills it, what the sky lets it
// hold, and what spending it does to the body.
type HumRules struct {
	BreathIn         float64 `json:"breathIn"` // seconds
	BreathOut        float64 `json:"breathOut"`
	Chill            float64 `json:"chill"` // left by spending one
	Hunger           float64 `json:"hunger"`
	HungerMinutes    float64 `json:"hungerMinutes"` // from calm to famished
	ChillFadeMinutes float64 `json:"chillFadeMinutes"`
	Pool             Pool    `json:"pool"`
}

// Pool is how much the sky allows: Dark when the greater moon is dark, else
// Base, with up to Greater more as it fills and Lesser more when the lesser
// is full, Most at the most.
type Pool struct {
	Dark    int `json:"dark"`
	Base    int `json:"base"`
	Greater int `json:"greater"`
	Lesser  int `json:"lesser"`
	Most    int `json:"most"`
}

// Body is the state of a player's body.
type Body struct {
	Hum    float64 `json:"hum"`
	Chill  float64 `json:"chill"`
	Hunger float64 `json:"hunger"`
}

// ReadingRules are how clearly cards speak, 0 to 1: Plain, or Still for a
// reader who has learned stillness, and up to Moon more as the lesser moon
// fills. From Clear up a card shows its clear vision.
type ReadingRules struct {
	Plain float64 `json:"plain"`
	Still float64 `json:"still"`
	Moon  float64 `json:"moon"`
	Clear float64 `json:"clear"`
}

// SenseRules are how many cues show at once and how much further they
// carry while focusing.
type SenseRules struct {
	Focus float64 `json:"focus"`
	Most  int     `json:"most"`
}

// Effect is what a day's card or a held item changes. What is left out
// changes nothing.
type Effect struct {
	Speed  float64 `json:"speed,omitempty"`               // walking speed, times
	Chill  float64 `json:"chill,omitempty"`               // the chill a spent Hum leaves, times
	Cook   float64 `json:"cook,omitempty"`                // what hot food clears, times
	Hum    int     `json:"hum,omitempty"`                 // more in the pool
	Reveal bool    `json:"reveal,omitempty"`              // what is hidden nearby glows
	Ache   float64 `json:"ache,omitempty"`                // the chill does not fall below this
	When   string  `json:"when,omitempty" of:"condition"` // while this holds
	Line   string  `json:"line,omitempty"`                // the words for it
}

// Card is one of the deck a day's card is drawn from.
type Card struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Meaning string  `json:"meaning"`
	Order   int     `json:"order"` // its place in the deck, which decides who draws it
	Effect  *Effect `json:"effect,omitempty"`
}

// Dish is something cooked at a hearth.
type Dish struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Line    string   `json:"line"`
	Herb    string   `json:"herb" of:"item"`           // the item it is made of
	Also    []string `json:"also,omitempty" of:"item"` // the others it takes
	Chill   float64  `json:"chill,omitempty"`
	Hunger  float64  `json:"hunger,omitempty"`
	Clears  []string `json:"clears,omitempty" of:"item"`    // held items it ends
	Cleared string   `json:"cleared,omitempty"`             // said when it ended one
	Dream   string   `json:"dream,omitempty" of:"scene"`    // the pages the next sleep brings
	When    string   `json:"when,omitempty" of:"condition"` // when it is offered
	Order   int      `json:"order"`
}

// NoteKinds are what a note may be about.
var NoteKinds = []string{"person", "place", "evidence"}

// Note is written down once its step is reached.
type Note struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Text  string `json:"text"`
	Step  string `json:"step" of:"step"`
	Order int    `json:"order"`
}

// Link is what two notes put together tell.
type Link struct {
	ID   string   `json:"id"`
	Of   []string `json:"of" of:"note"`
	Text string   `json:"text"`                     // {day} is the day of the next night with no moon
	Step string   `json:"step,omitempty" of:"step"` // the step it reaches
}

// Ward is one to lay. Its id is the step laying it reaches, which says
// what it takes.
type Ward struct {
	ID      string       `json:"id"`
	At      string       `json:"at" of:"place"`       // the place it is laid at
	When    string       `json:"when" of:"condition"` // when it can be next
	Gathers []WardGather `json:"gathers,omitempty"`
	Lacks   []WardLack   `json:"lacks"`           // what is said without an item it takes, the first missing one's
	Heals   bool         `json:"heals,omitempty"` // a night slept in its area is dreamless and heals
	Order   int          `json:"order"`           // the first that can be next is
}

// WardGather waits to be taken while its ward is the next to lay and none
// of the item is held.
type WardGather struct {
	Item  string `json:"item" of:"item"`
	Place string `json:"place" of:"place"`
	Spot  string `json:"spot"` // what a saved game knows it by; each gives once
	Says  string `json:"says"`
	Model string `json:"model" of:"model"`
	Sense string `json:"sense,omitempty" of:"sense"`
}

// WardLack is what is said when an item is missing.
type WardLack struct {
	Item string `json:"item" of:"item"`
	Says string `json:"says"`
}

// Sense is a smell or a sound.
type Sense struct {
	ID    string  `json:"id"`
	Sense string  `json:"sense" in:"smell sound"` // smell or sound
	Text  string  `json:"text"`
	From  string  `json:"from"`                          // where it comes from, told while focusing
	Range float64 `json:"range"`                         // metres it carries
	Place string  `json:"place,omitempty" of:"place"`    // else where a ward's gathering names it
	Step  string  `json:"step,omitempty" of:"step"`      // there while this step can be reached
	When  string  `json:"when,omitempty" of:"condition"` // there while this holds
	Order int     `json:"order"`
}

// Find is something to look at. Looking at all of a step's reaches it.
type Find struct {
	ID    string `json:"id"`
	Step  string `json:"step" of:"step"`
	Place string `json:"place" of:"place"`
	Title string `json:"title"`
	Text  string `json:"text"`
	Model string `json:"model" of:"model"` // how it looks
	Order int    `json:"order"`
	Last  bool   `json:"last,omitempty"`  // it counts only once the others were seen,
	Early string `json:"early,omitempty"` // and this is said before that
	// where: metres from the place, or along a road from its start
	// (0) to its end (1) and metres to its side
	X     float64 `json:"x,omitempty"`
	Z     float64 `json:"z,omitempty"`
	Along float64 `json:"along,omitempty"`
	Side  float64 `json:"side,omitempty"`
	Sense struct {
		Sense string  `json:"sense" in:"smell sound"`
		Text  string  `json:"text"`
		From  string  `json:"from"`
		Range float64 `json:"range"`
	} `json:"sense"`
}

// Companion goes with the player from a step on.
type Companion struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Title    string  `json:"title"`
	Dialogue string  `json:"dialogue" of:"dialogue"` // how they come to join
	Step     string  `json:"step" of:"step"`         // with the player once it is reached
	Color    string  `json:"color"`
	Polearm  float64 `json:"polearm"` // skill, 0 to 5
	Aim      float64 `json:"aim"`     // the reach to the heart
	Reach    float64 `json:"reach"`   // metres
	Every    float64 `json:"every"`   // seconds between strikes
	Speed    float64 `json:"speed"`   // metres a second
	Kill     string  `json:"kill"`    // said of {foe} and {vital}
	Futile   string  `json:"futile"`
}

// Night is one of holding a house until dawn.
type Night struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Hour    float64 `json:"hour"`              // when it begins
	Length  float64 `json:"length,omitempty"`  // seconds to dawn; the engine's own when left out
	Raiders int     `json:"raiders,omitempty"` // how many come; the engine's own when left out
	// Step is reached by waiting for the night, and Holds by holding the
	// house until its dawn. The night can be waited for from when its first
	// step can be reached until it was held.
	Step  string `json:"step,omitempty" of:"step"`
	Holds string `json:"holds" of:"step"`
	// Here holds the night in the blessed place the player waits in, and on
	// its next night with no moon; else it is at the house the host opens,
	// on the first there is.
	Here   bool   `json:"here,omitempty"`
	Far    string `json:"far"`              // said away from a hearth to wait by
	Come   string `json:"come"`             // said when the night has come already
	Begins string `json:"begins,omitempty"` // as a night held here begins, over the watch; {day} is filled in
	Says   string `json:"says,omitempty"`   // and to the player
	Lost   string `json:"lost"`
}

// ReadingCard is one of the cards laid for somebody.
type ReadingCard struct {
	ID    string `json:"id"`
	Place string `json:"place"`
	Title string `json:"title"`
	Dim   string `json:"dim"`
	Clear string `json:"clear"`
}

// Tell is what the player may say of a reading. Its id is what told holds.
type Tell struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Answer string `json:"answer"`
}

// Passes is the time something takes.
type Passes struct {
	Days int     `json:"days"`
	Hour float64 `json:"hour"` // the hour it is then
}

// Skills are what a step may teach.
var Skills = []string{"blade", "polearm", "reading"}

func (r *Rules) check() error {
	c := r.Clock
	if c.SecondsPerHour <= 0 || !(0 < c.Dawn && c.Dawn < c.Dusk && c.Dusk < 24) || c.StartHour < 0 || c.StartHour >= 24 || c.Wake < c.Dawn || c.Wake >= c.Dusk {
		return fmt.Errorf("rules.json: a clock needs seconds to an hour, dawn before dusk, and waking between the two")
	}
	for name, m := range map[string]MoonRule{"greater": r.Moons.Greater, "lesser": r.Moons.Lesser} {
		if m.Period < 1 || m.Dark < 0 || m.Full > 1 || m.Dark >= m.Full {
			return fmt.Errorf("rules.json: the %s moon needs a period in nights, and a dark share lit below its full one", name)
		}
	}
	h := r.Hum
	if h.BreathIn <= 0 || h.BreathOut <= 0 || h.HungerMinutes <= 0 || h.ChillFadeMinutes <= 0 || h.Chill < 0 || h.Hunger < 0 || h.Pool.Most < 1 || h.Pool.Most > 10 {
		return fmt.Errorf("rules.json: the hum needs a breath in and out, the minutes hunger and chill take, and a pool of 1 to 10 at the most")
	}
	if r.Senses.Focus < 1 || r.Senses.Most < 1 {
		return fmt.Errorf("rules.json: senses need how much further focus carries, from 1, and how many show")
	}
	return nil
}

func (p *Package) effect(file string, e *Effect) error {
	if e == nil {
		return nil
	}
	if e.Speed < 0 || e.Chill < 0 || e.Cook < 0 || e.Ache < 0 || e.Ache > 100 {
		return fmt.Errorf("%s: an effect cannot be below nothing, nor an ache over 100", file)
	}
	return p.when(file, e.When)
}

// when checks a condition that may be left out.
func (p *Package) when(file, src string) error {
	if src == "" {
		return nil
	}
	_, err := p.condition(file, src)
	return err
}

func (p *Package) step(file, id string) error {
	if p.storyStep(id) == nil {
		return fmt.Errorf("%s: there is no step %q", file, id)
	}
	return nil
}

func (p *Package) item(file, id string) error {
	if p.Items[id] == nil {
		return fmt.Errorf("%s: there is no item %q", file, id)
	}
	return nil
}

func sensed(file, sense, text, from string, carries float64) error {
	if sense != "smell" && sense != "sound" {
		return fmt.Errorf("%s: %q is neither a smell nor a sound", file, sense)
	}
	if text == "" || from == "" || carries <= 0 {
		return fmt.Errorf("%s: what is sensed needs a text, where it is from and how far it carries", file)
	}
	return nil
}

// ordered refuses two things of a kind in one place of its order.
type ordered map[int]string

func (o ordered) add(file, id string, order int) error {
	if order < 1 {
		return fmt.Errorf("%s: it needs its order, from 1", file)
	}
	if other := o[order]; other != "" {
		return fmt.Errorf("%s: %q has the order %d already", file, other, order)
	}
	o[order] = id
	return nil
}

// checkMechanics reports the first thing wrong with what the mechanics are made of.
func (p *Package) checkMechanics() error {
	if err := p.Rules.check(); err != nil {
		return err
	}
	order := ordered{}
	for _, id := range sorted(p.Cards) {
		c, file := p.Cards[id], "cards/"+id+".json"
		if c.Title == "" || c.Meaning == "" {
			return fmt.Errorf("%s: a card needs a title and a meaning", file)
		}
		if err := order.add(file, id, c.Order); err != nil {
			return err
		}
		if err := p.effect(file, c.Effect); err != nil {
			return err
		}
	}
	order = ordered{}
	for _, id := range sorted(p.Dishes) {
		d, file := p.Dishes[id], "dishes/"+id+".json"
		if d.Title == "" || d.Line == "" || d.Chill < 0 || d.Hunger < 0 {
			return fmt.Errorf("%s: a dish needs a title and a line, and takes chill and hunger away", file)
		}
		for _, item := range slices.Concat([]string{d.Herb}, d.Also, d.Clears) {
			if err := p.item(file, item); err != nil {
				return err
			}
		}
		if d.Dream != "" && (p.Scenes[d.Dream] == nil || p.Scenes[d.Dream].Kind != Pages) {
			return fmt.Errorf("%s: there are no pages %q for it to bring", file, d.Dream)
		}
		if err := p.when(file, d.When); err != nil {
			return err
		}
		if err := order.add(file, id, d.Order); err != nil {
			return err
		}
	}
	order = ordered{}
	for _, id := range sorted(p.Notes) {
		n, file := p.Notes[id], "journal/notes/"+id+".json"
		if n.Title == "" || n.Text == "" || !slices.Contains(NoteKinds, n.Kind) {
			return fmt.Errorf("%s: a note needs a title, a text and a kind: person, place or evidence", file)
		}
		if err := p.step(file, n.Step); err != nil {
			return err
		}
		if err := order.add(file, id, n.Order); err != nil {
			return err
		}
	}
	for _, id := range sorted(p.Links) {
		l, file := p.Links[id], "journal/links/"+id+".json"
		if l.Text == "" || len(l.Of) != 2 || l.Of[0] == l.Of[1] {
			return fmt.Errorf("%s: a link needs a text and the two notes it is of", file)
		}
		for _, n := range l.Of {
			if p.Notes[n] == nil {
				return fmt.Errorf("%s: there is no note %q", file, n)
			}
		}
		if l.Step != "" {
			if err := p.step(file, l.Step); err != nil {
				return err
			}
		}
	}
	order = ordered{}
	spots := map[string]string{}
	for _, id := range sorted(p.Wards) {
		w, file := p.Wards[id], "wards/"+id+".json"
		if err := p.step(file, id); err != nil {
			return err
		}
		if err := p.place(file, w.At); err != nil {
			return err
		}
		if len(w.Lacks) == 0 {
			return fmt.Errorf("%s: a ward needs what is said without each thing it takes (lacks)", file)
		}
		for _, l := range w.Lacks {
			if err := p.item(file, l.Item); err != nil {
				return err
			}
			if l.Says == "" || p.Steps[id].Spends[l.Item] == 0 {
				return fmt.Errorf("%s: the step %q must spend %q for it to be missing, and something is said of it", file, id, l.Item)
			}
		}
		for _, g := range w.Gathers {
			if err := p.item(file, g.Item); err != nil {
				return err
			}
			if err := p.place(file, g.Place); err != nil {
				return err
			}
			if err := p.model(file, g.Model); err != nil {
				return err
			}
			if g.Spot == "" || g.Says == "" {
				return fmt.Errorf("%s: what is gathered for a ward needs the spot a saved game knows it by, and what is said", file)
			}
			if spots[g.Spot] != "" {
				return fmt.Errorf("%s: the spot %q is the ward %q's; each gives once", file, g.Spot, spots[g.Spot])
			}
			spots[g.Spot] = id
			if g.Sense != "" && p.Senses[g.Sense] == nil {
				return fmt.Errorf("%s: there is no sense %q", file, g.Sense)
			}
		}
		if err := p.when(file, w.When); err != nil {
			return err
		}
		if err := order.add(file, id, w.Order); err != nil {
			return err
		}
	}
	order = ordered{}
	for _, id := range sorted(p.Senses) {
		s, file := p.Senses[id], "senses/"+id+".json"
		if err := sensed(file, s.Sense, s.Text, s.From, s.Range); err != nil {
			return err
		}
		if s.Place != "" {
			if err := p.place(file, s.Place); err != nil {
				return err
			}
		}
		if s.Step != "" {
			if err := p.step(file, s.Step); err != nil {
				return err
			}
		}
		if err := p.when(file, s.When); err != nil {
			return err
		}
		if err := order.add(file, id, s.Order); err != nil {
			return err
		}
	}
	finds := map[string]ordered{}
	for _, id := range sorted(p.Finds) {
		f, file := p.Finds[id], "finds/"+id+".json"
		if f.Title == "" || f.Text == "" || f.Last != (f.Early != "") {
			return fmt.Errorf("%s: something to look at needs a title and a text, and the last of its step what is said too early", file)
		}
		if err := p.model(file, f.Model); err != nil {
			return err
		}
		if err := p.place(file, f.Place); err != nil {
			return err
		}
		if (f.Along != 0 || f.Side != 0) && p.Places[f.Place].At.To == nil {
			return fmt.Errorf("%s: the place %q has no road for it to lie along", file, f.Place)
		}
		if err := p.step(file, f.Step); err != nil {
			return err
		}
		if f.Along < 0 || f.Along > 1 {
			return fmt.Errorf("%s: along a road is from 0, its start, to 1, its end", file)
		}
		if err := sensed(file, f.Sense.Sense, f.Sense.Text, f.Sense.From, f.Sense.Range); err != nil {
			return err
		}
		if finds[f.Step] == nil {
			finds[f.Step] = ordered{}
		}
		if err := finds[f.Step].add(file, id, f.Order); err != nil {
			return err
		}
	}
	for _, id := range sorted(p.Companions) {
		c, file := p.Companions[id], "companions/"+id+".json"
		if c.Name == "" || c.Title == "" || c.Kill == "" || c.Futile == "" || !colorValue.MatchString(c.Color) {
			return fmt.Errorf("%s: a companion needs a name, a title, a color such as #6e5a3c and the lines of their strikes", file)
		}
		if c.Polearm < 0 || c.Polearm > 5 || c.Reach <= 0 || c.Every <= 0 || c.Speed <= 0 {
			return fmt.Errorf("%s: a companion needs a skill of 0 to 5, a reach, seconds between strikes and a speed", file)
		}
		if p.Dialogues[c.Dialogue] == nil {
			return fmt.Errorf("%s: there is no dialogue %q", file, c.Dialogue)
		}
		if err := p.step(file, c.Step); err != nil {
			return err
		}
	}
	for _, id := range sorted(p.Nights) {
		n, file := p.Nights[id], "nights/"+id+".json"
		if n.Title == "" || n.Hour < 0 || n.Hour >= 24 || n.Length < 0 || n.Raiders < 0 {
			return fmt.Errorf("%s: a night needs a title, an hour it begins at, and no less than nobody coming", file)
		}
		if n.Far == "" || n.Come == "" || n.Lost == "" || n.Here != (n.Begins != "" && n.Says != "") {
			return fmt.Errorf("%s: a night needs what is said far from a hearth, once it has come and when it is lost, and one held here (only that) how it begins", file)
		}
		if err := p.step(file, n.Holds); err != nil {
			return err
		}
		if n.Step != "" {
			if err := p.step(file, n.Step); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkReading refuses a reading without its parts.
func (p *Package) checkReading(file string, s *Scene) error {
	if s.Opening == "" || s.Kindly == "" || s.Thin == "" || s.Question == "" || len(s.Cards) == 0 || len(s.Tells) == 0 {
		return fmt.Errorf("%s: a reading needs its opening, the kindly and thin moon's words, cards, a question and what can be told", file)
	}
	if d := p.Dialogues[s.With]; d == nil {
		return fmt.Errorf("%s: there is no dialogue %q for the reading to take the place of (with)", file, s.With)
	}
	for _, c := range s.Cards {
		if c.ID == "" || c.Place == "" || c.Title == "" || c.Dim == "" || c.Clear == "" {
			return fmt.Errorf("%s: each card needs an id, a place, a title, and what it shows dimly and clearly", file)
		}
	}
	for _, t := range s.Tells {
		if !plainID.MatchString(t.ID) || t.Label == "" || t.Answer == "" {
			return fmt.Errorf("%s: each thing to tell needs an id, a label and the answer", file)
		}
	}
	return nil
}

// ToldIDs are what a player may have told somebody.
func (p *Package) ToldIDs() []string {
	var out []string
	for _, id := range sorted(p.Scenes) {
		for _, t := range p.Scenes[id].Tells {
			out = append(out, t.ID)
		}
	}
	return out
}
