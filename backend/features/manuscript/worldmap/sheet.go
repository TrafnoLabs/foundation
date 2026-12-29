package worldmap

import (
	"encoding/base64"
	"math"
)

// A Sheet is the map as its readers get it, in few numbers, for a game to
// keep (forge 394g-1): the land half as fine as it is drawn, which is as
// fine as journeys are found, and of the lines and the regions only those
// the author shows. Its fields are those of a game's map part.
const (
	SheetW, SheetH = tw, th
	// SheetSea is the height of the water's edge in Land: what is higher is
	// land, up to 255, about the highest mountain's.
	SheetSea = 64
)

type Sheet struct {
	Width  float64 `json:"width"` // km
	Speeds Speeds  `json:"speeds"`
	Style  string  `json:"style"`
	// Land is a byte for each cell, row by row from the north west, in
	// base64; empty when the map is a picture. Lakes and Woods are a bit for
	// each, the first cell the highest of the first byte, empty for none.
	Land    string        `json:"land,omitempty"`
	Lakes   string        `json:"lakes,omitempty"`
	Woods   string        `json:"woods,omitempty"`
	Lines   []SheetLine   `json:"lines,omitempty"`
	Regions []SheetRegion `json:"regions,omitempty"`
}

type SheetLine struct {
	Line   string  `json:"line"`
	Name   string  `json:"name,omitempty"`
	Points []Point `json:"points"`
}

type SheetRegion struct {
	Name string  `json:"name"`
	At   Point   `json:"at"`
	Size float64 `json:"size"`
}

// Sheet is the map as its readers get it.
func (w *World) Sheet() Sheet {
	s := Sheet{Width: w.Width, Speeds: w.Speeds, Style: w.Style}
	if s.Style == "" {
		s.Style = StyleParchment
	}
	rounded := func(points []Point) []Point {
		out := make([]Point, len(points))
		for i, p := range points {
			out[i] = p.round()
		}
		return out
	}
	if w.Shape != ShapePicture {
		land := make([]byte, tw*th)
		lakes, woods := make([]byte, tw*th/8), make([]byte, tw*th/8)
		for y := range th {
			for x := range tw {
				t, wet, lake, sum, wood := y*tw+x, 0, 0, 0.0, 0.0
				for _, c := range []int{2*y*W + 2*x, 2*y*W + 2*x + 1, (2*y+1)*W + 2*x, (2*y+1)*W + 2*x + 1} {
					if w.lake[c] {
						lake++
					} else if w.height[c] <= 0 {
						wet++
					}
					sum += w.height[c] / 4
					wood = max(wood, w.trees[c])
				}
				if wet+lake >= 3 && lake > wet { // as journeys have it
					lakes[t/8] |= 0x80 >> (t % 8)
				}
				if sum <= 0 || wet >= 3 || wet+lake >= 3 && lake <= wet {
					land[t] = byte(SheetSea + math.Round(max(-1, min(0, sum))*SheetSea))
				} else {
					land[t] = byte(SheetSea + 1 + math.Round(min(1, sum)*(254-SheetSea)))
				}
				if wood > 0.6 {
					woods[t/8] |= 0x80 >> (t % 8)
				}
			}
		}
		s.Land, s.Lakes, s.Woods = base64.StdEncoding.EncodeToString(land), bits(lakes), bits(woods)
		// The land's own rivers, which a reader sees without a name
		for _, r := range w.rivers {
			var points []Point
			for i, c := range r {
				if i%3 == 0 || i == len(r)-1 {
					points = append(points, at(c))
				}
			}
			s.Lines = append(s.Lines, SheetLine{Line: LineRiver, Points: rounded(points)})
		}
	}
	for _, l := range w.Lines {
		if w.Reader[l.ID] {
			s.Lines = append(s.Lines, SheetLine{Line: l.Line, Name: l.Name, Points: rounded(l.Points)})
		}
	}
	for _, r := range w.Regions {
		if w.Reader[r.ID] {
			s.Regions = append(s.Regions, SheetRegion{Name: r.Name, At: r.At.round(), Size: math.Round(r.Size*1000) / 1000})
		}
	}
	return s
}

func bits(b []byte) string {
	for _, x := range b {
		if x != 0 {
			return base64.StdEncoding.EncodeToString(b)
		}
	}
	return ""
}
