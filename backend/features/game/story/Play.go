package story

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Play ties the engine's own mechanics to a story (play.json): which step
// each reaches, and from which step it can be used. A mechanic left out is
// not in the game.
type Play struct {
	// Begins is reached as play begins; until its Until step is, the
	// opening's words are said on coming back.
	Begins *Moment `json:"begins,omitempty"`
	// Road is reached by taking the road at a signpost.
	Road *Moment `json:"road,omitempty"`
	// Fight is reached by winning the fight in the story's first area,
	// where its foes wait unseen until From.
	Fight *Moment `json:"fight,omitempty"`
	// Rest is reached by the first rest by a hearth, and Sleep by a night
	// slept by one.
	Rest  *Moment `json:"rest,omitempty"`
	Sleep *Moment `json:"sleep,omitempty"`
	// Card is reached on the first morning, when a day's card is first drawn.
	Card *Moment `json:"card,omitempty"`
	// Body shows the pool, the chill and hunger from From.
	Body *Moment `json:"body,omitempty"`
	// Stillness is reached by the first breath by a hearth.
	Stillness *Moment `json:"stillness,omitempty"`
	// Cook, Herbal (reading what was gathered) and Almanac (reading the
	// coming nights) may reach a step or none.
	Cook *Moment `json:"cook,omitempty"`
	// Herbal is offered from From.
	Herbal  *Herbal `json:"herbal,omitempty"`
	Almanac *Moment `json:"almanac,omitempty"`
	Notes   *Moment `json:"notes,omitempty"`
	// Focus offers holding still to sense further, from From.
	Focus *Moment `json:"focus,omitempty"`
	// Greets is said once on coming by the road.
	Greets *Greets `json:"greets,omitempty"`
	// Raider is the creature that comes in the night to a house.
	Raider string `json:"raider,omitempty" of:"creature"`
}

// Moment is where a mechanic stands in the story.
type Moment struct {
	Step  string `json:"step,omitempty" of:"step"`  // what it reaches
	From  string `json:"from,omitempty" of:"step"`  // the step it can be used from; empty, always
	Until string `json:"until,omitempty" of:"step"` // begins only
}

// Herbal is the page of what is gathered: the items of each list's place.
type Herbal struct {
	Moment
	Lists []HerbalList `json:"lists"`
}

// HerbalList is what is gathered at a place, listed while When holds.
type HerbalList struct {
	At   string `json:"at" of:"place"`
	When string `json:"when,omitempty" of:"condition"`
}

// Greets is a welcome.
type Greets struct {
	When string `json:"when,omitempty" of:"condition"`
	Says string `json:"says"`
}

// Then is a step that follows another by itself.
type Then struct {
	Step  string  `json:"step" of:"step"`
	After float64 `json:"after,omitempty"` // seconds
	Sound string  `json:"sound,omitempty"` // heard as it comes
}

// Sounds are those the engine makes.
var Sounds = []string{"howl"}

// Creature is a kind of foe a person of an area may be.
type Creature struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Color     string  `json:"color"`
	HP        int     `json:"hp"`        // for one harmed anywhere
	VitalOnly bool    `json:"vitalOnly"` // only the neck or the heart ends it
	Speed     float64 `json:"speed"`     // metres a second
	Reach     float64 `json:"reach"`     // metres
	ClawEvery float64 `json:"clawEvery"` // seconds
	Claw      float64 `json:"claw"`      // what one takes
	Tell      float64 `json:"tell"`      // seconds it shows before it lands
}

// reaching is whether a mechanic reaches a step.
type reaching int

const (
	must reaching = iota
	may
	never
)

func (p *Package) checkPlay() error {
	const file = "play.json"
	d := p.Play
	moments := []struct {
		name string
		m    *Moment
		step reaching
	}{
		{"begins", d.Begins, must}, {"road", d.Road, must}, {"fight", d.Fight, must}, {"rest", d.Rest, must}, {"sleep", d.Sleep, must},
		{"card", d.Card, must}, {"body", d.Body, never}, {"stillness", d.Stillness, must}, {"cook", d.Cook, may},
		{"almanac", d.Almanac, may}, {"notes", d.Notes, never}, {"focus", d.Focus, never},
	}
	if h := d.Herbal; h != nil {
		moments = append(moments, struct {
			name string
			m    *Moment
			step reaching
		}{"herbal", &h.Moment, may})
		if len(h.Lists) == 0 {
			return fmt.Errorf("%s: the herbal needs the places whose items it lists", file)
		}
		for _, l := range h.Lists {
			if !slices.ContainsFunc(sorted(p.Items), func(id string) bool { g := p.Items[id].Gathered; return g != nil && g.At == l.At }) {
				return fmt.Errorf("%s: nothing is gathered at %q for the herbal to list", file, l.At)
			}
			if err := p.when(file, l.When); err != nil {
				return err
			}
		}
	}
	for _, x := range moments {
		if x.m == nil {
			continue
		}
		if x.step == must && x.m.Step == "" {
			return fmt.Errorf("%s: %s needs the step it reaches", file, x.name)
		}
		if x.step == never && x.m.Step != "" {
			return fmt.Errorf("%s: %s reaches no step", file, x.name)
		}
		if x.m.Until != "" && x.name != "begins" {
			return fmt.Errorf("%s: only begins has an until", file)
		}
		for _, id := range []string{x.m.Step, x.m.From, x.m.Until} {
			if id == "" {
				continue
			}
			if err := p.step(file, id); err != nil {
				return err
			}
		}
	}
	if d.Greets != nil {
		if d.Greets.Says == "" {
			return fmt.Errorf("%s: a welcome needs its words", file)
		}
		if err := p.when(file, d.Greets.When); err != nil {
			return err
		}
	}
	if (d.Card != nil || d.Sleep != nil || d.Rest != nil) && len(p.Cards) == 0 {
		return fmt.Errorf("%s: resting draws a day's card, and there are none (cards)", file)
	}
	for _, id := range sorted(p.Creatures) {
		c, file := p.Creatures[id], "creatures/"+id+".json"
		if c.Title == "" || !colorValue.MatchString(c.Color) || c.HP < 1 || c.Speed <= 0 || c.Reach <= 0 || c.ClawEvery <= 0 || c.Claw < 0 || c.Tell < 0 {
			return fmt.Errorf("%s: a creature needs a title, a color such as #6e5a3c, health from 1, a speed, a reach and how often it claws", file)
		}
	}
	if d.Raider != "" && p.Creatures[d.Raider] == nil {
		return fmt.Errorf("%s: there is no creature %q", file, d.Raider)
	}
	if len(p.Nights) > 0 && d.Raider == "" {
		return fmt.Errorf("%s: the game has nights to hold, and no raider that comes in them", file)
	}
	return nil
}

// Words are the engine's own, by scene and name: what it says when a game
// has no words of its own for it. The engine's copy (frontend/engine/src/
// story/Words.ts) is held to this one by its test.
var Words = readWords()

//go:embed words.json
var wordsFile []byte

func readWords() map[string]map[string]string {
	var w map[string]map[string]string
	if err := json.Unmarshal(wordsFile, &w); err != nil {
		panic("story: words.json: " + err.Error())
	}
	return w
}

var filled = regexp.MustCompile(`\{([a-zA-Z]+)\}`)

// checkWords refuses words nothing asks for, and a {name} that would not
// be filled in.
func checkWords(file string, s *Scene) error {
	own := Words[s.ID]
	if own == nil {
		return fmt.Errorf("%s: the engine asks for no texts called %q; it asks for those of %s", file, s.ID, strings.Join(sorted(Words), ", "))
	}
	for _, name := range sorted(s.Texts) {
		have, ok := own[name]
		if !ok {
			return fmt.Errorf("%s: the engine asks for no text %q here; it asks for %s", file, name, strings.Join(sorted(own), ", "))
		}
		for _, m := range filled.FindAllString(s.Texts[name], -1) {
			if !strings.Contains(have, m) {
				return fmt.Errorf("%s: the text %q cannot say %s; the engine's own is %q", file, name, m, have)
			}
		}
	}
	return nil
}
