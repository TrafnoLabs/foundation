package story

import (
	"fmt"
	"regexp"
)

// Style is how everything in the game is to look (forge 394f-1), for who
// makes its models and pictures: each is made from its own look and this. A
// player never gets it; what they see is made to it.
type Style struct {
	Summary string `json:"summary"` // in a sentence or two
	// Palette are the colours everything keeps to, those most used first.
	Palette     []Swatch `json:"palette,omitempty"`
	Proportions string   `json:"proportions,omitempty"` // of people and things, such as heads a little large
	Detail      string   `json:"detail,omitempty"`      // how much of it, and where it goes
	Materials   string   `json:"materials,omitempty"`   // how wood, stone, cloth and metal are drawn
	Light       string   `json:"light,omitempty"`
	Words       []string `json:"words,omitempty"` // to keep to
	Never       []string `json:"never,omitempty"` // what is never in it
}

// Swatch is a colour, and what it is for.
type Swatch struct {
	Color string `json:"color"` // #rrggbb
	For   string `json:"for,omitempty"`
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (p *Package) checkStyle() error {
	if p.Style == nil {
		return nil
	}
	if p.Style.Summary == "" {
		return fmt.Errorf("style.json: say in summary how the game looks, in a sentence or two")
	}
	for _, s := range p.Style.Palette {
		if !hexColor.MatchString(s.Color) {
			return fmt.Errorf("style.json: %q is not a colour such as #1f6f75", s.Color)
		}
	}
	return nil
}
