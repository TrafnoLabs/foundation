package story

import (
	"encoding/base64"
	"fmt"
	"math"
)

// The grid a map's land is written down on, from the north west, and the
// height of the water's edge on it: Story Desk's (manuscript/worldmap's
// Sheet), for a map is mostly taken from there.
const (
	MapW, MapH = 96, 72
	MapSea     = 64
)

// Map is a map of the game's world, or of one place in it (forge 394g-1),
// which the player unfolds. Points on it are [x, y] in widths of the map
// from its north west corner, so y goes to MapH/MapW.
type Map struct {
	ID    string  `json:"id"`
	Title string  `json:"title"`
	Of    string  `json:"of,omitempty" of:"lore"` // the place it is a map of; the world when left out
	Width float64 `json:"width"`                  // km from west to east
	Style string  `json:"style" in:"parchment ink plain"`
	// Picture is shown in place of the land when there is one.
	Picture string `json:"picture,omitempty" of:"asset"`

	// Pins are where the places are that lore tells of, by it. The player
	// sees one once that lore is known; the areas it names are there.
	Pins map[string]*Pin `json:"pins,omitempty" of:"lore"`

	// Journeys says that going from one area to another takes the time the
	// map has it take on foot, or on horseback for who holds Horse.
	Journeys bool   `json:"journeys,omitempty"`
	Horse    string `json:"horse,omitempty" of:"item"`
	Speeds   Speeds `json:"speeds"`

	// Stretch is how many times as high as it is wide the land under an area
	// is drawn when it is begun from this map; 2 when left out.
	Stretch float64 `json:"stretch,omitempty"`

	// The land: a byte for each cell in base64, higher than MapSea above the
	// water; and a bit for each that is a lake, and that is wooded.
	Land    string      `json:"land,omitempty"`
	Lakes   string      `json:"lakes,omitempty"`
	Woods   string      `json:"woods,omitempty"`
	Lines   []MapLine   `json:"lines,omitempty"`
	Regions []MapRegion `json:"regions,omitempty"`

	// Entry is the entry of the story bible of the map it was taken from,
	// and Seen the mark that map had then, as Lore's are.
	Entry string `json:"entry,omitempty"`
	Seen  string `json:"seen,omitempty"`
}

// Pin is where a place is.
type Pin struct {
	At [2]float64 `json:"at"`
}

// Speeds are how many km a day takes somebody.
type Speeds struct {
	Foot  float64 `json:"foot"`
	Horse float64 `json:"horse"`
	Ship  float64 `json:"ship,omitempty"`
}

// MapLine is a river, a road or a border.
type MapLine struct {
	Line   string       `json:"line" in:"river road border"`
	Name   string       `json:"name,omitempty"`
	Points [][2]float64 `json:"points"`
}

// MapRegion is a name written over a part of the map.
type MapRegion struct {
	Name string     `json:"name"`
	At   [2]float64 `json:"at"`
	Size float64    `json:"size"` // how wide it is written, in widths of the map
}

const (
	mostMapPoints = 20000
	mostPins      = 500
)

func onMap(p [2]float64) bool {
	const past = 1e-6
	return p[0] >= -past && p[0] <= 1+past && p[1] >= -past && p[1] <= float64(MapH)/MapW+past
}

// checkMaps reports the first thing wrong with the maps.
func (p *Package) checkMaps() error {
	entries, of := map[string]string{}, map[string]string{}
	for _, id := range sorted(p.Maps) {
		m, file := p.Maps[id], "maps/"+id+".json"
		k, _ := KindOf("map")
		switch {
		case m.Title == "" || !oneOfField(k, "style", m.Style):
			return fmt.Errorf("%s: it needs a title and a style: parchment, ink or plain", file)
		case !(m.Width > 0) || m.Width > 1e6:
			return fmt.Errorf("%s: width is how many km across it is", file)
		case !(m.Speeds.Foot > 0) || !(m.Speeds.Horse > 0):
			return fmt.Errorf("%s: speeds says how many km a day takes somebody on foot and on horseback", file)
		case m.Of != "" && p.Lore[m.Of] == nil:
			return fmt.Errorf("%s: there is no lore %q", file, m.Of)
		case m.Picture != "" && p.Assets[m.Picture] == nil:
			return fmt.Errorf("%s: there is no asset %q", file, m.Picture)
		case m.Horse != "" && p.Items[m.Horse] == nil:
			return fmt.Errorf("%s: there is no item %q", file, m.Horse)
		case !(m.Stretch >= 0) || m.Stretch > 10:
			return fmt.Errorf("%s: stretch is how many times as high as it is wide land is drawn, up to 10", file)
		case len(m.Pins) > mostPins:
			return fmt.Errorf("%s: at most %d pins", file, mostPins)
		}
		if other, is := of[m.Of]; is {
			return fmt.Errorf("%s: %s is a map of the same", file, other)
		}
		of[m.Of] = file
		if other := entries[m.Entry]; m.Entry != "" && other != "" {
			return fmt.Errorf("%s: %s is the same map of the story", file, other)
		}
		entries[m.Entry] = file
		for _, g := range []struct {
			name, value string
			size        int
		}{{"land", m.Land, MapW * MapH}, {"lakes", m.Lakes, MapW * MapH / 8}, {"woods", m.Woods, MapW * MapH / 8}} {
			if g.value == "" {
				continue
			}
			if raw, err := base64.StdEncoding.DecodeString(g.value); err != nil || len(raw) != g.size {
				return fmt.Errorf("%s: %s is %d bytes in base64, of a grid of %d by %d; take the map again, or leave it out", file, g.name, g.size, MapW, MapH)
			}
		}
		for _, lore := range sorted(m.Pins) {
			if p.Lore[lore] == nil {
				return fmt.Errorf("%s: there is no lore %q to pin", file, lore)
			}
			if !onMap(m.Pins[lore].At) {
				return fmt.Errorf("%s: the pin of %q is off the map", file, lore)
			}
		}
		points := 0
		for _, l := range m.Lines {
			points += len(l.Points)
			if l.Line != "river" && l.Line != "road" && l.Line != "border" || len(l.Points) < 2 || points > mostMapPoints {
				return fmt.Errorf("%s: a line is a river, a road or a border of two points or more, %d points in all at most", file, mostMapPoints)
			}
			for _, at := range l.Points {
				if !onMap(at) {
					return fmt.Errorf("%s: a %s runs off the map", file, l.Line)
				}
			}
		}
		for _, r := range m.Regions {
			if r.Name == "" || !onMap(r.At) || !(r.Size > 0) || math.IsInf(r.Size, 0) {
				return fmt.Errorf("%s: a region needs a name, a point on the map and how wide it is written", file)
			}
		}
	}
	return nil
}

// playedMaps are the maps as a player gets them: nothing of the pins of
// what they can never read, nor of where a map is from.
func (p *Package) playedMaps() map[string]*Map {
	out := map[string]*Map{}
	told := func(lore string) bool { l := p.Lore[lore]; return l != nil && l.Text != "" }
	for id, m := range p.Maps {
		if m.Of != "" && !told(m.Of) {
			continue
		}
		c := *m
		c.Entry, c.Seen, c.Pins = "", "", map[string]*Pin{}
		for lore, pin := range m.Pins {
			if told(lore) {
				c.Pins[lore] = pin
			}
		}
		out[id] = &c
	}
	return out
}
