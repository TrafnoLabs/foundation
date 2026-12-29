package story

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/game/ground"
)

// Where a story happens and what is seen there. An area is known by what is
// true of it and a place in it by the pieces that stand there, so an author
// lays the ground out as they like; how a place is found, and how a model
// is drawn, is the engine's.
//
//	areas/<id>.json     an area of the story: how it is known, and how it is laid out when it is made
//	places/<id>.json    a place in one: where, and what coming there does, says and gives
//	props/<id>.json     what stands at a place, and when
//	models/<id>.json    how something looks, of plain shapes

// Area is one of the story's areas. An area of the game is it when
// everything it says of itself holds.
type Area struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Start   bool    `json:"start,omitempty"`              // where the story begins
	Inside  bool    `json:"inside,omitempty"`             // the rooms of a house
	Empty   bool    `json:"empty,omitempty"`              // nobody stands in it
	With    string  `json:"with,omitempty" of:"dialogue"` // somebody with this dialogue stands in it
	Called  string  `json:"called,omitempty"`             // its name holds this, whatever the case
	Blessed bool    `json:"blessed,omitempty"`            // sleeping here brings a dream, and a ward's healing
	Layout  *Layout `json:"layout,omitempty"`
}

// Layout is how an area is laid out when it is made from the story.
type Layout struct {
	PieceSet string       `json:"pieceSet"`
	Width    int          `json:"width"` // cells
	Depth    int          `json:"depth"`
	Pieces   []LaidPiece  `json:"pieces"`
	People   []LaidPerson `json:"people,omitempty"`
	Things   []LaidThing  `json:"things,omitempty"` // the game's own models
	Land     *ground.Land `json:"land,omitempty"`   // flat without it
	Air      []Air        `json:"air,omitempty"`    // its light and weather, the first that holds
}

// LaidPiece is one piece of a layout. A door may lead to another area.
type LaidPiece struct {
	ID    string `json:"id,omitempty"`
	Piece string `json:"piece"`
	X     int    `json:"x"`
	Z     int    `json:"z"`
	Rot   int    `json:"rot,omitempty"`             // quarter turns
	Leads string `json:"leads,omitempty" of:"area"` // the area
}

// LaidPerson is somebody standing in a layout.
type LaidPerson struct {
	ID       string  `json:"id,omitempty"`
	Name     string  `json:"name"`
	X        float64 `json:"x"` // metres
	Z        float64 `json:"z"`
	Facing   float64 `json:"facing,omitempty"` // radians, 0 facing north
	Dialogue string  `json:"dialogue,omitempty" of:"dialogue"`
	Kind     string  `json:"kind,omitempty"`
}

// LaidThing is one of the game's models standing in a layout.
type LaidThing struct {
	ID      string  `json:"id,omitempty"`
	Model   string  `json:"model" of:"model"`
	X       float64 `json:"x"` // metres
	Z       float64 `json:"z"`
	Facing  float64 `json:"facing,omitempty"`          // radians, the way its front looks, 0 north
	Scale   float64 `json:"scale,omitempty"`           // 1 without it
	Through bool    `json:"through,omitempty"`         // the player walks through it
	Leads   string  `json:"leads,omitempty" of:"area"` // the area its door leads to
}

// Place is a place in an area.
type Place struct {
	ID     string     `json:"id"`
	Area   string     `json:"area" of:"area"`
	At     At         `json:"at"`
	Reach  float64    `json:"reach,omitempty"`               // metres
	When   string     `json:"when,omitempty" of:"condition"` // while there is anything here
	Does   []Deed     `json:"does,omitempty"`
	Says   []Saying   `json:"says,omitempty"`
	Gather *Gathering `json:"gather,omitempty"`
}

// At is how a place is found, one way of them: by a piece, by each piece
// of some kinds, by the hearth, by an edge or the middle, by free ground,
// or the whole area.
type At struct {
	Piece string      `json:"piece,omitempty"`
	Which string      `json:"which,omitempty"` // of several pieces, southeast; else the first
	Cell  *[2]float64 `json:"cell,omitempty"`  // from the piece's corner, in cells,
	By    *[2]float64 `json:"by,omitempty"`    // and metres from there
	Door  bool        `json:"door,omitempty"`  // before the piece's door

	Each   []string `json:"each,omitempty"`   // at each piece of these kinds,
	Shared bool     `json:"shared,omitempty"` // or what is gathered spread over them

	Hearth      bool `json:"hearth,omitempty"`      // before the hearth
	Hearthstone bool `json:"hearthstone,omitempty"` // on its stone

	Edge   string  `json:"edge,omitempty" in:"north south"` // the middle of the north or south edge,
	In     float64 `json:"in,omitempty"`                    // this many metres in
	Middle bool    `json:"middle,omitempty"`
	To     *Road   `json:"to,omitempty"` // a road from there

	Open int    `json:"open,omitempty"` // free cells each way
	Near string `json:"near,omitempty"` // nearest this piece

	All bool `json:"all,omitempty"`
}

// Road is where a road ends: this many metres in from the north edge.
type Road struct {
	Edge string  `json:"edge" in:"north south"`
	In   float64 `json:"in"`
}

// Deed is what coming to a place, or resting there, does once its step can
// be reached: it reaches a step or shows a scene that does.
type Deed struct {
	Step  string `json:"step,omitempty" of:"step"`
	Scene string `json:"scene,omitempty" of:"scene"`
	By    string `json:"by,omitempty"` // rest; else coming there
	When  string `json:"when,omitempty" of:"condition"`
	Waits string `json:"waits,omitempty"` // greaterDark: the days pass until the greater moon is dark
	Again bool   `json:"again,omitempty"` // though its step is reached
	Hint  string `json:"hint,omitempty"`
}

// Saying is what is said on coming to a place, or in its area when it
// begins to hold.
type Saying struct {
	On     string  `json:"on" in:"enter begins"` // enter or begins
	When   string  `json:"when,omitempty" of:"condition"`
	Text   string  `json:"text"`
	Nights *Nights `json:"nights,omitempty"`
}

// Nights are the words for how long it is until a moon is full, which take
// the place of {greater} and {lesser} in a text.
type Nights struct {
	Tonight  string `json:"tonight"`
	Tomorrow string `json:"tomorrow"`
	Later    string `json:"later"` // {nights} is how many
}

// Gathering is what taking the items gathered at a place says and does.
type Gathering struct {
	Step   string `json:"step" of:"step"` // reached when all are
	Says   string `json:"says"`           // of {herb} and its {note}
	Model  string `json:"model" of:"model"`
	Hidden bool   `json:"hidden,omitempty"`
	Spot   string `json:"spot,omitempty"` // a spot is known by this and the item; else by the piece it is at
}

// Prop is what stands at a place.
type Prop struct {
	ID     string      `json:"id"`
	Place  string      `json:"place" of:"place"`
	Model  string      `json:"model" of:"model"`
	When   string      `json:"when,omitempty" of:"condition"`
	Step   string      `json:"step,omitempty" of:"step"` // while this step can be reached
	Hidden bool        `json:"hidden,omitempty"`         // glows on a day that shows what is hidden
	Trail  *Trail      `json:"trail,omitempty"`          // one after another to another place
	Along  *[2]float64 `json:"along,omitempty"`          // drawn out between these shares of the place's road
}

// Trail is a prop repeated from its place to another.
type Trail struct {
	To     string  `json:"to" of:"place"`
	Every  float64 `json:"every"` // metres
	From   float64 `json:"from"`  // to the first
	Until  float64 `json:"until"` // from the last
	Sway   float64 `json:"sway,omitempty"`
	Wander float64 `json:"wander,omitempty"`
	Faces  bool    `json:"faces,omitempty"`
	Turn   float64 `json:"turn,omitempty"` // degrees
}

// Model is how something looks.
type Model struct {
	ID    string `json:"id"`
	Parts []Part `json:"parts"`
}

// Part is a shape or a group of parts. Lengths are metres, angles degrees,
// y up. Flat shapes lie on the ground until turned.
type Part struct {
	Shape   string      `json:"shape,omitempty"`
	Size    []float64   `json:"size,omitempty"`
	At      *[3]float64 `json:"at,omitempty"`
	Turn    *[3]float64 `json:"turn,omitempty"`
	Scale   *[3]float64 `json:"scale,omitempty"`
	Color   string      `json:"color,omitempty"` // or item, the color of what is gathered
	Glow    string      `json:"glow,omitempty"`
	Shine   float64     `json:"shine,omitempty"`
	Opacity *float64    `json:"opacity,omitempty"`
	Rough   *float64    `json:"rough,omitempty"`
	Flat    bool        `json:"flat,omitempty"` // not lit
	Parts   []Part      `json:"parts,omitempty"`
	Asset   string      `json:"asset,omitempty" of:"asset"`   // a glb, in place of a shape
	Picture string      `json:"picture,omitempty" of:"asset"` // on a shape
}

// The shapes, with how many numbers of their size are lengths; the rest
// count segments.
var shapes = map[string]struct{ least, lengths, most int }{
	"box": {3, 3, 3}, "ball": {1, 1, 3}, "cylinder": {3, 3, 4}, "cone": {2, 2, 3}, "ring": {2, 2, 3},
	"disc": {1, 1, 2}, "plane": {2, 2, 2}, "torus": {2, 2, 4}, "light": {2, 2, 2}, "ashes": {0, 0, 0},
}

// What one model may hold, so a file cannot stop a browser.
const (
	maxParts    = 400
	maxDeep     = 6
	maxSegments = 64
	maxLength   = 500.0
)

func (m *Model) check(file string) error {
	if len(m.Parts) == 0 {
		return fmt.Errorf("%s: a model needs parts", file)
	}
	count := 0
	return checkParts(file, m.Parts, 1, &count)
}

// ReadModel reads a model written by anybody or anything as the game's model
// id, and says what is wrong with it.
func ReadModel(id string, raw json.RawMessage) (*Model, error) {
	k, _ := KindOf("model")
	value, err := k.Read(id, raw)
	if err != nil {
		return nil, err
	}
	var m Model
	if err := json.Unmarshal(value, &m); err != nil {
		return nil, err
	}
	return &m, m.check(k.Path(id))
}

func checkParts(file string, parts []Part, deep int, count *int) error {
	if deep > maxDeep {
		return fmt.Errorf("%s: its parts are within parts %d deep; at most %d", file, deep, maxDeep)
	}
	for _, p := range parts {
		if *count++; *count > maxParts {
			return fmt.Errorf("%s: a model has at most %d parts", file, maxParts)
		}
		for _, v := range []*[3]float64{p.At, p.Turn, p.Scale} {
			if v != nil && slices.ContainsFunc(v[:], func(n float64) bool { return math.Abs(n) > maxLength }) {
				return fmt.Errorf("%s: a part's at, turn and scale are at most %g either way", file, maxLength)
			}
		}
		is := 0
		for _, one := range []bool{p.Shape != "", len(p.Parts) > 0, p.Asset != ""} {
			if one {
				is++
			}
		}
		if is != 1 {
			return fmt.Errorf("%s: a part is a shape, holds parts or shows a file (asset), one of the three", file)
		}
		if p.Shape == "" {
			if p.Size != nil || p.Color != "" || p.Glow != "" || p.Shine != 0 || p.Opacity != nil || p.Rough != nil || p.Flat || p.Picture != "" {
				return fmt.Errorf("%s: a part holding parts or showing a file has no size or look of its own", file)
			}
			if err := checkParts(file, p.Parts, deep+1, count); err != nil {
				return err
			}
			continue
		}
		s, ok := shapes[p.Shape]
		if !ok {
			return fmt.Errorf("%s: there is no shape %q: one of %s", file, p.Shape, strings.Join(sorted(shapes), ", "))
		}
		if len(p.Size) < s.least || len(p.Size) > s.most {
			return fmt.Errorf("%s: a %s has a size of %d to %d numbers, not %d", file, p.Shape, s.least, s.most, len(p.Size))
		}
		for i, n := range p.Size {
			if n < 0 || n > maxLength {
				return fmt.Errorf("%s: a %s's size is from 0 to %g", file, p.Shape, maxLength)
			}
			if i >= s.lengths && (n != math.Trunc(n) || n < 2 || n > maxSegments) {
				return fmt.Errorf("%s: a %s is cut into 2 to %d segments, not %g", file, p.Shape, maxSegments, n)
			}
		}
		for _, c := range []string{p.Color, p.Glow} {
			if c != "" && c != "item" && !colorValue.MatchString(c) {
				return fmt.Errorf("%s: %q is not a color such as #9b7fc4, nor item", file, c)
			}
		}
		for _, share := range []*float64{p.Opacity, p.Rough} {
			if share != nil && (*share < 0 || *share > 1) {
				return fmt.Errorf("%s: opacity and rough are from 0 to 1", file)
			}
		}
		if p.Shine < 0 || p.Shine > 20 {
			return fmt.Errorf("%s: shine is from 0 to 20", file)
		}
	}
	return nil
}

func (p *Package) place(file, id string) error {
	if p.Places[id] == nil {
		return fmt.Errorf("%s: there is no place %q", file, id)
	}
	return nil
}

func (p *Package) model(file, id string) error {
	if p.Models[id] == nil {
		return fmt.Errorf("%s: there is no model %q", file, id)
	}
	return nil
}

// checkPlaces reports the first thing wrong with where the story happens.
func (p *Package) checkPlaces() error {
	start := ""
	for _, id := range sorted(p.Areas) {
		a, file := p.Areas[id], "areas/"+id+".json"
		if a.Title == "" {
			return fmt.Errorf("%s: an area needs a title", file)
		}
		if a.Start {
			if start != "" {
				return fmt.Errorf("%s: the story begins in %q already", file, start)
			}
			start = id
		} else if !a.Inside && !a.Empty && a.With == "" && a.Called == "" {
			return fmt.Errorf("%s: it says nothing it is known by: start, inside, empty, with or called", file)
		}
		if a.With != "" && p.Dialogues[a.With] == nil {
			return fmt.Errorf("%s: there is no dialogue %q", file, a.With)
		}
		if a.With != "" && a.Empty {
			return fmt.Errorf("%s: an empty area has nobody with it", file)
		}
		if a.Called != strings.ToLower(a.Called) {
			return fmt.Errorf("%s: called is written in small letters", file)
		}
		if a.Layout != nil {
			if err := p.checkLayout(file, a.Layout); err != nil {
				return err
			}
		}
	}
	if len(p.Areas) > 0 && start == "" {
		return fmt.Errorf("areas: the story must begin in one of them (start)")
	}
	for _, id := range sorted(p.Models) {
		if err := p.Models[id].check("models/" + id + ".json"); err != nil {
			return err
		}
	}
	for _, id := range sorted(p.Places) {
		if err := p.checkPlace("places/"+id+".json", p.Places[id]); err != nil {
			return err
		}
	}
	for _, id := range sorted(p.Items) {
		if g := p.Items[id].Gathered; g != nil && (p.Places[g.At] == nil || p.Places[g.At].Gather == nil) {
			return fmt.Errorf("items/%s.json: there is no place %q where things are gathered", id, g.At)
		}
	}
	for _, id := range sorted(p.Props) {
		if err := p.checkProp("props/"+id+".json", p.Props[id]); err != nil {
			return err
		}
	}
	return nil
}

func (p *Package) checkLayout(file string, l *Layout) error {
	if l.PieceSet == "" || l.Width < 1 || l.Depth < 1 || len(l.Pieces)+len(l.Things)+len(l.Air) == 0 && l.Land == nil {
		return fmt.Errorf("%s: a layout needs a piece set, a width and depth in cells, and pieces or things", file)
	}
	if why := l.Land.Check(); why != "" {
		return fmt.Errorf("%s: %s", file, why)
	}
	if why := CheckAir(l.Air); why != "" {
		return fmt.Errorf("%s: %s", file, why)
	}
	for _, a := range l.Air {
		if a.When != "" {
			if _, err := p.condition(file, a.When); err != nil {
				return err
			}
		}
	}
	ids := map[string]bool{}
	for _, pc := range l.Pieces {
		if pc.Piece == "" || pc.X < 0 || pc.Z < 0 || pc.X >= l.Width || pc.Z >= l.Depth || pc.Rot < 0 || pc.Rot > 3 {
			return fmt.Errorf("%s: a piece %q at %d, %d turned %d is not in the layout", file, pc.Piece, pc.X, pc.Z, pc.Rot)
		}
		if pc.ID != "" && ids[pc.ID] {
			return fmt.Errorf("%s: two pieces have the id %q", file, pc.ID)
		}
		ids[pc.ID] = true
		if pc.Leads != "" && p.Areas[pc.Leads] == nil {
			return fmt.Errorf("%s: there is no area %q for a door to lead to", file, pc.Leads)
		}
	}
	for _, t := range l.Things {
		if t.ID != "" && ids[t.ID] {
			return fmt.Errorf("%s: two pieces or things have the id %q", file, t.ID)
		}
		ids[t.ID] = true
		if p.Models[t.Model] == nil {
			return fmt.Errorf("%s: there is no model %q to stand in it", file, t.Model)
		}
		if t.X < 0 || t.Z < 0 || t.Scale < 0 {
			return fmt.Errorf("%s: the model %q needs a place in the area and a size above 0", file, t.Model)
		}
		if t.Leads != "" && p.Areas[t.Leads] == nil {
			return fmt.Errorf("%s: there is no area %q for a door to lead to", file, t.Leads)
		}
	}
	people := map[string]bool{}
	for _, n := range l.People {
		if n.ID != "" && people[n.ID] {
			return fmt.Errorf("%s: two people have the id %q", file, n.ID)
		}
		people[n.ID] = true
		if n.Name == "" || n.X < 0 || n.Z < 0 {
			return fmt.Errorf("%s: somebody standing in it needs a name and a place in it", file)
		}
		if n.Dialogue != "" && p.Dialogues[n.Dialogue] == nil {
			return fmt.Errorf("%s: there is no dialogue %q", file, n.Dialogue)
		}
	}
	return nil
}

func (a At) check(file string) error {
	ways := 0
	for _, w := range []bool{a.Piece != "", len(a.Each) > 0, a.Hearth, a.Hearthstone, a.Edge != "", a.Middle, a.Open != 0, a.All} {
		if w {
			ways++
		}
	}
	if ways != 1 {
		return fmt.Errorf("%s: a place is found one way: piece, each, hearth, hearthstone, edge, middle, open or all", file)
	}
	switch {
	case a.Which != "" && (a.Which != "southeast" || a.Piece == ""),
		a.Door && (a.Piece == "" || a.Cell != nil),
		a.Cell != nil && a.Piece == "" && len(a.Each) == 0,
		a.Shared && len(a.Each) == 0,
		a.Edge != "" && a.Edge != "north" && a.Edge != "south",
		a.In < 0, a.In > 0 && a.Edge == "",
		a.To != nil && (a.To.Edge != "north" || a.To.In < 0 || (a.Edge == "" && !a.Middle)),
		a.Open < 0, (a.Open > 0) != (a.Near != ""):
		return fmt.Errorf("%s: how the place is found holds something that does not go with the rest", file)
	}
	return nil
}

// ends is the step a scene shown at a place reaches.
func (p *Package) ends(file, id string) error {
	if s := p.Scenes[id]; s == nil || (s.Kind != Captions && s.Kind != Pages) {
		return fmt.Errorf("%s: there are no captions or pages %q", file, id)
	}
	return nil
}

func (p *Package) checkPlace(file string, l *Place) error {
	if p.Areas[l.Area] == nil {
		return fmt.Errorf("%s: there is no area %q", file, l.Area)
	}
	if err := l.At.check(file); err != nil {
		return err
	}
	if err := p.when(file, l.When); err != nil {
		return err
	}
	if l.Reach < 0 || (l.Reach == 0 && !l.At.All && (len(l.Does) > 0 || l.Gather != nil)) {
		return fmt.Errorf("%s: a place where something happens needs its reach in metres", file)
	}
	for _, d := range l.Does {
		if (d.Step == "") == (d.Scene == "") {
			return fmt.Errorf("%s: what coming there does is a step or a scene, one of the two", file)
		}
		if d.Step != "" {
			if err := p.step(file, d.Step); err != nil {
				return err
			}
		} else if err := p.ends(file, d.Scene); err != nil {
			return err
		}
		if d.By != "" && d.By != "rest" {
			return fmt.Errorf("%s: by is rest, or left out for coming there; not %q", file, d.By)
		}
		if d.Waits != "" && d.Waits != "greaterDark" {
			return fmt.Errorf("%s: days pass until greaterDark, not %q", file, d.Waits)
		}
		if err := p.when(file, d.When); err != nil {
			return err
		}
	}
	for _, s := range l.Says {
		if s.Text == "" || (s.On != "enter" && s.On != "begins") {
			return fmt.Errorf("%s: a saying needs its text, and on: enter or begins", file)
		}
		moons := strings.Contains(s.Text, "{lesser}") || strings.Contains(s.Text, "{greater}")
		if n := s.Nights; moons != (n != nil) || (n != nil && (n.Tonight == "" || n.Tomorrow == "" || n.Later == "")) {
			return fmt.Errorf("%s: a text with {lesser} or {greater} needs the words for tonight, tomorrow and later (nights)", file)
		}
		if err := p.when(file, s.When); err != nil {
			return err
		}
	}
	if (l.Gather != nil) != (len(l.At.Each) > 0) {
		return fmt.Errorf("%s: things are gathered at each piece of some kinds (at.each with gather)", file)
	}
	if g := l.Gather; g != nil {
		if g.Says == "" {
			return fmt.Errorf("%s: gathering needs what is said", file)
		}
		if err := p.step(file, g.Step); err != nil {
			return err
		}
		return p.model(file, g.Model)
	}
	return nil
}

func (p *Package) checkProp(file string, v *Prop) error {
	if err := p.place(file, v.Place); err != nil {
		return err
	}
	if err := p.model(file, v.Model); err != nil {
		return err
	}
	if err := p.when(file, v.When); err != nil {
		return err
	}
	if v.Step != "" {
		if err := p.step(file, v.Step); err != nil {
			return err
		}
	}
	at := p.Places[v.Place]
	if at.At.All || len(at.At.Each) > 0 {
		return fmt.Errorf("%s: %q is not one spot for something to stand at", file, v.Place)
	}
	if a := v.Along; a != nil && (at.At.To == nil || v.Trail != nil || !(0 <= a[0] && a[0] < a[1] && a[1] <= 1)) {
		return fmt.Errorf("%s: along needs a place with a road, and two shares of it from 0 to 1", file)
	}
	if t := v.Trail; t != nil {
		if err := p.place(file, t.To); err != nil {
			return err
		}
		if p.Places[t.To].Area != at.Area {
			return fmt.Errorf("%s: a trail stays in its area; %q is in another", file, t.To)
		}
		if t.Every < 0.25 || t.From < 0 || t.Until < 0 {
			return fmt.Errorf("%s: a trail has something every 0.25 m or more, from and until no less than 0", file)
		}
	}
	return nil
}
