package worldmap

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// Kinds of an edit.
const (
	EditDraw    = "draw"    // new land from a seed, with the books' places on it
	EditBrush   = "brush"   // land changed by hand
	EditLine    = "line"    // a river, a road or a border
	EditRegion  = "region"  // a name over an area
	EditRemove  = "remove"  // takes a line or a region away
	EditPlace   = "place"   // puts a place, or moves it
	EditLift    = "lift"    // takes a place off
	EditReader  = "reader"  // whether the reader's map shows places, lines and regions
	EditBearing = "bearing" // where a place is, in the author's own words for it
	EditDrop    = "drop"    // a bearing that is not to be kept to, or is again
	EditSet     = "set"     // the scale, the speeds and the style
)

// Lines there are.
const (
	LineRiver  = "river"
	LineRoad   = "road"
	LineBorder = "border"
)

// Styles the map is drawn in.
const (
	StyleParchment = "parchment"
	StyleInk       = "ink" // black on white
	StylePlain     = "plain"
)

// Styles are all of them.
var Styles = []string{StyleParchment, StyleInk, StylePlain}

// Limits of one edit.
const (
	mostPoints = 600
	mostPlaces = 200
	mostText   = 80
)

// Circle is a part of a map.
type Circle struct {
	At     Point   `json:"at"`
	Radius float64 `json:"radius"`
}

// Edit is one change to a map. Which fields it has depends on its kind.
type Edit struct {
	ID   string `json:"id,omitempty"`
	Kind string `json:"kind"`

	// draw: the shape and seed, what is kept of the land before it, where
	// the places are put, and the strokes that bring the land to them
	Shape  string           `json:"shape,omitempty"`
	Seed   uint32           `json:"seed,omitempty"`
	Keep   []Circle         `json:"keep,omitempty"`
	Places map[string]Point `json:"places,omitempty"`
	Fit    []Stroke         `json:"fit,omitempty"`

	// brush, line and region
	Brush  string  `json:"brush,omitempty"`
	Line   string  `json:"line,omitempty"`
	Points []Point `json:"points,omitempty"`
	Radius float64 `json:"radius,omitempty"`
	Name   string  `json:"name,omitempty"`

	// remove, place, lift, reader and drop: what they are about. Of an edit
	// it is its id, of a place its entry's, of a bearing its key
	Of []string `json:"of,omitempty"`
	At *Point   `json:"at,omitempty"`
	On bool     `json:"on,omitempty"`

	Bearing *Bearing `json:"bearing,omitempty"`

	// set: what is not 0 or empty changes
	Width float64 `json:"width,omitempty"` // how many km across
	Foot  float64 `json:"foot,omitempty"`  // km in a day
	Horse float64 `json:"horse,omitempty"`
	Ship  float64 `json:"ship,omitempty"`
	Style string  `json:"style,omitempty"`
}

// Check says what is wrong with an edit, in plain words; empty for nothing.
func (e Edit) Check() string {
	on := func(points ...Point) bool {
		for _, p := range points {
			if !(p[0] >= 0 && p[0] <= 1 && p[1] >= 0 && p[1] <= Tall) {
				return false
			}
		}
		return true
	}
	stroke := func(s Stroke) string {
		switch {
		case !slices.Contains(Brushes, s.Brush):
			return fmt.Sprintf("there is no brush %q", s.Brush)
		case len(s.Points) == 0 || len(s.Points) > mostPoints || !on(s.Points...):
			return "a stroke needs between 1 and 600 points on the map"
		case !(s.Radius >= 0.004 && s.Radius <= 0.25):
			return "a brush is from 0.004 to 0.25 of the map wide"
		}
		return ""
	}
	of := func() string {
		if len(e.Of) == 0 || len(e.Of) > mostPlaces {
			return "say what it is about"
		}
		return ""
	}
	named := func() string {
		if utf8.RuneCountInString(e.Name) > mostText {
			return "that name is too long"
		}
		return ""
	}
	switch e.Kind {
	case EditDraw:
		if !slices.Contains(Shapes, e.Shape) {
			return fmt.Sprintf("there is no shape %q", e.Shape)
		}
		if len(e.Keep) > 20 || len(e.Places) > mostPlaces || len(e.Fit) > 4*mostPlaces {
			return "that is too much for one map"
		}
		for _, k := range e.Keep {
			if !on(k.At) || !(k.Radius > 0 && k.Radius <= 1) {
				return "a part to keep has a middle on the map and a size"
			}
		}
		for _, p := range e.Places {
			if !on(p) {
				return "a place is off the map"
			}
		}
		for _, s := range e.Fit {
			if why := stroke(s); why != "" {
				return why
			}
		}
	case EditBrush:
		return stroke(Stroke{e.Brush, e.Points, e.Radius})
	case EditLine:
		if !slices.Contains([]string{LineRiver, LineRoad, LineBorder}, e.Line) {
			return fmt.Sprintf("there is no line %q", e.Line)
		}
		if len(e.Points) < 2 || len(e.Points) > mostPoints || !on(e.Points...) {
			return "a line needs between 2 and 600 points on the map"
		}
		return named()
	case EditRegion:
		if strings.TrimSpace(e.Name) == "" {
			return "a region needs a name"
		}
		if e.At == nil || !on(*e.At) {
			return "say where on the map it is"
		}
		return named()
	case EditPlace:
		if len(e.Of) != 1 || e.At == nil || !on(*e.At) {
			return "say which place, and where on the map it is"
		}
	case EditRemove, EditLift, EditReader, EditDrop:
		return of()
	case EditBearing:
		if e.Bearing == nil {
			return "say where the place is"
		}
		return e.Bearing.check()
	case EditSet:
		for _, v := range []float64{e.Foot, e.Horse, e.Ship} {
			if v < 0 || v > 100_000 || math.IsNaN(v) {
				return "a speed is a number of kilometres in a day"
			}
		}
		if e.Width != 0 && !(e.Width >= 0.01 && e.Width <= 1_000_000) {
			return "a map is between ten metres and a million kilometres across"
		}
		if e.Style != "" && !slices.Contains(Styles, e.Style) {
			return fmt.Sprintf("there is no style %q", e.Style)
		}
	default:
		return fmt.Sprintf("there is no change %q to a map", e.Kind)
	}
	return ""
}

// Line is a river, road or border drawn by hand.
type Line struct {
	ID     string  `json:"id"`
	Line   string  `json:"line"`
	Name   string  `json:"name"`
	Points []Point `json:"points"`
}

// Region is a name over an area.
type Region struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	At   Point   `json:"at"`
	Size float64 `json:"size"` // how wide the name is written
}

// Speeds are how far a day takes somebody, in km.
type Speeds struct {
	Foot  float64 `json:"foot"`
	Horse float64 `json:"horse"`
	Ship  float64 `json:"ship"`
}

// World is what the edits of a map make.
type World struct {
	Shape    string
	Width    float64 // km
	Speeds   Speeds
	Style    string
	Lines    []Line
	Regions  []Region
	Places   map[string]Point
	Reader   map[string]bool // what the reader's map shows, by place, line or region
	Bearings []Bearing       // the author's own
	Dropped  map[string]bool // bearings not to be kept to, by key

	land
	water
	travelled struct { // what journeys were found with, kept for the next
		sync.Mutex
		kind []int
		slow []float64
		by   map[string]spread
	}
}

// Usual is what a map begins with.
const (
	UsualWidth = 400
	usualFoot  = 30
	usualHorse = 50
	usualShip  = 150
)

// Fold is the map a list of edits makes, in their order.
func Fold(edits []Edit) *World {
	w := &World{Shape: ShapeBlank, Width: UsualWidth, Speeds: Speeds{usualFoot, usualHorse, usualShip}, Style: StyleParchment,
		Lines: []Line{}, Regions: []Region{}, Places: map[string]Point{}, Reader: map[string]bool{}, Dropped: map[string]bool{}, land: grow(ShapeBlank, 0)}
	var springs []Line // rivers by hand, whose beds are in the land
	for _, e := range edits {
		if e.Check() != "" {
			continue
		}
		switch e.Kind {
		case EditDraw:
			drawn := grow(e.Shape, uint64(e.Seed))
			w.blend(drawn, e.Keep)
			w.Shape = e.Shape
			// What was drawn on land that is gone goes with it
			kept := func(p Point) bool {
				return slices.ContainsFunc(e.Keep, func(k Circle) bool { return k.At.far(p) <= k.Radius })
			}
			all := func(l Line) bool { return !slices.ContainsFunc(l.Points, func(p Point) bool { return !kept(p) }) }
			w.Lines = slices.DeleteFunc(w.Lines, func(l Line) bool { return !all(l) })
			springs = slices.DeleteFunc(springs, func(l Line) bool { return !all(l) })
			w.Regions = slices.DeleteFunc(w.Regions, func(r Region) bool { return !kept(r.At) })
			for _, s := range e.Fit {
				w.brush(s)
			}
			w.Places = map[string]Point{}
			for id, p := range e.Places {
				w.Places[id] = p
			}
		case EditBrush:
			w.brush(Stroke{e.Brush, e.Points, e.Radius})
		case EditLine:
			l := Line{ID: e.ID, Line: e.Line, Name: e.Name, Points: e.Points}
			if e.Line == LineRiver && w.Shape != ShapePicture {
				w.carve(e.Points)
				springs = append(springs, l)
			}
			w.Lines = append(w.Lines, l)
		case EditRegion:
			size := e.Radius
			if size == 0 {
				size = 0.12
			}
			w.Regions = append(w.Regions, Region{ID: e.ID, Name: strings.TrimSpace(e.Name), At: *e.At, Size: min(0.6, max(0.04, size))})
		case EditRemove:
			w.Lines = slices.DeleteFunc(w.Lines, func(l Line) bool { return slices.Contains(e.Of, l.ID) })
			springs = slices.DeleteFunc(springs, func(l Line) bool { return slices.Contains(e.Of, l.ID) })
			w.Regions = slices.DeleteFunc(w.Regions, func(r Region) bool { return slices.Contains(e.Of, r.ID) })
			w.Bearings = slices.DeleteFunc(w.Bearings, func(b Bearing) bool { return slices.Contains(e.Of, b.Key) })
		case EditPlace:
			w.Places[e.Of[0]] = *e.At
		case EditLift:
			for _, id := range e.Of {
				delete(w.Places, id)
			}
		case EditReader:
			for _, id := range e.Of {
				w.Reader[id] = e.On
			}
		case EditBearing:
			b := *e.Bearing
			b.Key, b.Own = e.ID, true
			w.Bearings = append(w.Bearings, b)
		case EditDrop:
			for _, k := range e.Of {
				w.Dropped[k] = e.On
			}
		case EditSet:
			w.Width = cmp.Or(e.Width, w.Width)
			w.Speeds = Speeds{cmp.Or(e.Foot, w.Speeds.Foot), cmp.Or(e.Horse, w.Speeds.Horse), cmp.Or(e.Ship, w.Speeds.Ship)}
			w.Style = cmp.Or(e.Style, w.Style)
		}
	}
	var from []Point
	for _, l := range springs {
		if p := l.Points[0]; w.height[p.cell()] > 0 {
			from = append(from, p)
		}
	}
	w.water = w.rain(from, w.Shape != ShapeBlank)
	return w
}
