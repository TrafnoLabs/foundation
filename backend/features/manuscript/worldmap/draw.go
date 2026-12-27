package worldmap

import (
	"cmp"
	"fmt"
	"html"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// A map is drawn this many units wide.
const paper = 1600.0

// Label is a place as it is drawn: where its name goes beside it.
type Label struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Mark  string `json:"mark"` // dot, square, ring or none
	At    Point  `json:"at"`
	Text  Point  `json:"text"` // where the name is written
	Side  string `json:"side"` // start, middle or end: which part of the name is there
}

// Named is a place to draw.
type Named struct {
	ID, Title, Mark string
}

// ink is what a style draws with.
type ink struct {
	sea, land, edge, shore, river, hill, shade, tree, road, border, text, halo string
	lake                                                                       string // the sea's when empty
	waves                                                                      bool   // lines in the sea along the coast
	tint                                                                       []string
}

var inks = map[string]ink{
	StyleParchment: {sea: "#cfd8c8", land: "#f1e4c3", edge: "#6b4f2e", shore: "#8d9b8c", river: "#6f8f9c", hill: "#6b4f2e", shade: "#d9c397", tree: "#7d8a55", road: "#9a5b34", border: "#9c3d2e", text: "#3b2a17", halo: "#f1e4c3", waves: true, tint: []string{"#eadab3", "#e1cc9f"}},
	StyleInk:       {sea: "#ffffff", lake: "#e2e2e2", land: "#ffffff", edge: "#000000", shore: "#000000", river: "#000000", hill: "#000000", shade: "#ffffff", tree: "#000000", road: "#000000", border: "#000000", text: "#000000", halo: "#ffffff", waves: true},
	StylePlain:     {sea: "#dbe7ee", land: "#fbfaf5", edge: "#5b6b73", shore: "", river: "#7fa3b8", hill: "", shade: "", tree: "", road: "#8a8a8a", border: "#a0524a", text: "#22303a", halo: "#fbfaf5", tint: []string{"#efeadc", "#e2dac5", "#d3c7ab"}},
}

// Ink is the colours of a style that names are written in.
type Ink struct {
	Text string `json:"text"`
	Halo string `json:"halo"` // about the letters
	Road string `json:"road"`
}

// InkOf is a style's.
func InkOf(style string) Ink {
	c, is := inks[style]
	if !is {
		c = inks[StyleParchment]
	}
	return Ink{Text: c.text, Halo: c.halo, Road: c.road}
}

// Print is what the picture of a map has on it.
type Print struct {
	Title   string // none for a map that is only worked on
	Picture string // the address of the author's own, for a map that is one
	Places  []Named
	// Only the reader's: lines and regions that were not picked are left out,
	// as are the places by whoever gives them
	Reader bool
}

type pen struct{ strings.Builder }

func (b *pen) f(format string, args ...any) { fmt.Fprintf(b, format, args...) }

func u(v float64) string {
	return strings.TrimSuffix(fmt.Sprintf("%.1f", v*paper), ".0")
}

func xy(p Point) string { return u(p[0]) + " " + u(p[1]) }

// SVG draws a map as a picture that stands alone.
func (w *World) SVG(p Print) string {
	c := inks[cmp.Or(w.Style, StyleParchment)]
	var b pen
	b.f(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="%[1]g" height="%[2]g" viewBox="0 0 %[1]g %[2]g" font-family="Georgia, 'Times New Roman', serif">`, paper, paper*Tall)
	if p.Title != "" {
		b.f(`<title>%s</title>`, html.EscapeString(p.Title))
	}
	labels := w.Labels(p.Places)
	if w.Shape == ShapePicture {
		b.f(`<rect width="100%%" height="100%%" fill="%s"/>`, c.land)
		if p.Picture != "" {
			b.f(`<image href="%s" width="%g" height="%g" preserveAspectRatio="xMidYMid meet"/>`, html.EscapeString(p.Picture), paper, paper*Tall)
		}
	} else {
		w.drawLand(&b, c, labels)
	}
	shown := func(id string) bool { return !p.Reader || w.Reader[id] }
	for _, l := range w.Lines {
		if !shown(l.ID) {
			continue // though a river's bed is in the land, and is drawn there
		}
		if l.Line != LineRiver || w.Shape == ShapePicture {
			style := fmt.Sprintf(`stroke="%s" stroke-width="3" stroke-dasharray="9 6"`, c.road)
			switch l.Line {
			case LineBorder:
				style = fmt.Sprintf(`stroke="%s" stroke-width="3.5" stroke-dasharray="14 7 3 7"`, c.border)
			case LineRiver:
				style = fmt.Sprintf(`stroke="%s" stroke-width="4"`, c.river)
			}
			b.f(`<path d="%s" fill="none" stroke-linecap="round" stroke-linejoin="round" %s/>`, curve(l.Points, false), style)
		}
		if l.Name != "" {
			w.lineName(&b, c, l)
		}
	}
	for _, r := range w.Regions {
		if shown(r.ID) {
			n := max(1, float64(utf8.RuneCountInString(r.Name)))
			size := min(0.05, max(0.012, r.Size/(n*0.95)))
			b.f(`<text x="%s" y="%s" font-size="%s" letter-spacing="%s" text-anchor="middle" fill="%s" fill-opacity=".75" stroke="%s" stroke-width="5" stroke-opacity=".7" paint-order="stroke">%s</text>`,
				u(r.At[0]), u(r.At[1]), u(size), u(size*0.3), c.text, c.halo, html.EscapeString(strings.ToUpper(r.Name)))
		}
	}
	for _, l := range labels {
		b.WriteString(l.svg(c))
	}
	if p.Title != "" {
		w.drawFrame(&b, c, p.Title, labels)
	}
	b.WriteString(`</svg>`)
	return b.String()
}

func (l Label) svg(c ink) string {
	var b pen
	switch l.Mark {
	case "square":
		b.f(`<rect x="%s" y="%s" width="12" height="12" fill="%s" stroke="%s" stroke-width="2"/>`, u(l.At[0]-6/paper), u(l.At[1]-6/paper), c.halo, c.text)
	case "ring":
		b.f(`<circle cx="%s" cy="%s" r="8" fill="none" stroke="%s" stroke-width="2.5"/><circle cx="%[1]s" cy="%[2]s" r="3" fill="%[3]s"/>`, u(l.At[0]), u(l.At[1]), c.text)
	case "none":
	default:
		b.f(`<circle cx="%s" cy="%s" r="6" fill="%s" stroke="%s" stroke-width="2"/>`, u(l.At[0]), u(l.At[1]), c.text, c.halo)
	}
	style := ""
	if l.Mark == "none" {
		style = ` font-style="italic"`
	}
	b.f(`<text x="%s" y="%s" font-size="%g" text-anchor="%s"%s fill="%s" stroke="%s" stroke-width="5" stroke-linejoin="round" paint-order="stroke">%s</text>`,
		u(l.Text[0]), u(l.Text[1]), letters, l.Side, style, c.text, c.halo, html.EscapeString(l.Title))
	return b.String()
}

// letters is the size of a place's name.
const letters = 26.0

// Labels are the places on the map with where their names go: where they
// cover no other place's, or as little of it as there is.
func (w *World) Labels(places []Named) []Label {
	type box struct{ x0, y0, x1, y1 float64 }
	over := func(a, b box) float64 {
		return max(0, min(a.x1, b.x1)-max(a.x0, b.x0)) * max(0, min(a.y1, b.y1)-max(a.y0, b.y0))
	}
	var taken []box
	var out []Label
	for _, p := range places {
		if at, is := w.Places[p.ID]; is {
			out = append(out, Label{ID: p.ID, Title: p.Title, Mark: p.Mark, At: at})
			x, y := at[0]*paper, at[1]*paper
			taken = append(taken, box{x - 9, y - 9, x + 9, y + 9})
		}
	}
	for i := range out {
		l := &out[i]
		wide := 0.52 * letters * float64(utf8.RuneCountInString(l.Title))
		x, y := l.At[0]*paper, l.At[1]*paper
		type try struct {
			x, y float64
			side string
		}
		tries := []try{{x + 13, y + 8, "start"}, {x - 13, y + 8, "end"}, {x, y - 14, "middle"}, {x, y + 32, "middle"},
			{x + 11, y - 9, "start"}, {x + 11, y + 26, "start"}, {x - 11, y - 9, "end"}, {x - 11, y + 26, "end"}}
		least := math.Inf(1)
		var best box
		for n, t := range tries {
			b := box{t.x, t.y - letters*0.8, t.x + wide, t.y + letters*0.25}
			switch t.side {
			case "end":
				b.x0, b.x1 = t.x-wide, t.x
			case "middle":
				b.x0, b.x1 = t.x-wide/2, t.x+wide/2
			}
			bad := float64(n)
			for j, o := range taken {
				if j != i {
					bad += over(b, o)
				}
			}
			bad += 50 * (max(0, -b.x0) + max(0, b.x1-paper) + max(0, -b.y0) + max(0, b.y1-paper*Tall))
			if bad < least {
				least, best = bad, b
				l.Text, l.Side = Point{t.x / paper, t.y / paper}.round(), t.side
			}
		}
		taken = append(taken, best)
	}
	return out
}

func (w *World) lineName(b *pen, c ink, l Line) {
	path := along(l.Points, 0.01)
	if len(path) < 2 {
		return
	}
	i := len(path) / 2
	p, q, r := path[i], path[max(0, i-3)], path[min(len(path)-1, i+3)]
	turn := math.Atan2(r[1]-q[1], r[0]-q[0]) * 180 / math.Pi
	if turn > 90 {
		turn -= 180
	} else if turn < -90 {
		turn += 180
	}
	colour := c.text
	if l.Line == LineRiver && c.river != "#000000" {
		colour = c.river
	}
	b.f(`<text transform="translate(%s) rotate(%.0f)" dy="-8" font-size="22" font-style="italic" text-anchor="middle" fill="%s" stroke="%s" stroke-width="4" paint-order="stroke">%s</text>`,
		xy(p), turn, colour, c.halo, html.EscapeString(l.Name))
}

// curve is a smooth path through points.
func curve(points []Point, closed bool) string {
	var b strings.Builder
	n := len(points)
	if closed {
		b.WriteString("M" + xy(mid(points[n-1], points[0])))
		for i, p := range points {
			b.WriteString("Q" + xy(p) + " " + xy(mid(p, points[(i+1)%n])))
		}
		b.WriteString("Z")
		return b.String()
	}
	b.WriteString("M" + xy(points[0]))
	for i := 1; i < n-1; i++ {
		b.WriteString("Q" + xy(points[i]) + " " + xy(mid(points[i], points[i+1])))
	}
	b.WriteString("L" + xy(points[n-1]))
	return b.String()
}

func mid(a, b Point) Point { return Point{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2} }

func (w *World) drawLand(b *pen, c ink, labels []Label) {
	b.f(`<rect width="100%%" height="100%%" fill="%s"/>`, c.sea)
	coast := outline(w.height, 1e-9)
	if c.waves {
		// Three lines that follow the coast, each fainter
		far := w.measure().land
		for i, d := range []float64{0.008, 0.017, 0.028} {
			away := make([]float64, cells)
			for k, v := range far {
				away[k] = d - v
			}
			b.f(`<path d="%s" fill="none" stroke="%s" stroke-width="%.1f" stroke-opacity="%.2f"/>`, outline(away, 0), c.shore, 1.6-0.3*float64(i), 0.6-0.17*float64(i))
		}
	}
	b.f(`<path d="%s" fill="%s" fill-rule="evenodd" stroke="%s" stroke-width="3" stroke-linejoin="round"/>`, coast, c.land, c.edge)
	for i, t := range c.tint {
		b.f(`<path d="%s" fill="%s" fill-rule="evenodd"/>`, outline(w.height, 0.24+0.16*float64(i)), t)
	}
	lakes := make([]float64, cells)
	for i, is := range w.lake {
		if lakes[i] = -1; is {
			lakes[i] = 1
		}
	}
	if d := outline(lakes, 0); d != "" {
		b.f(`<path d="%s" fill="%s" fill-rule="evenodd" stroke="%s" stroke-width="2"/>`, d, cmp.Or(c.lake, c.sea), c.edge)
	}
	for _, r := range w.rivers {
		// In a few pieces, for a river widens as it goes
		points := make([]Point, len(r))
		for i, k := range r {
			points[i] = at(k)
		}
		points = soften(points)
		const piece = 12
		for i := 0; i < len(points)-1; i += piece {
			end := min(len(points), i+piece+1)
			wide := min(7, 1.4+0.055*math.Sqrt(w.flow[r[min(len(r)-2, i)]]))
			b.f(`<path d="%s" fill="none" stroke="%s" stroke-width="%.1f" stroke-linecap="round" stroke-linejoin="round"/>`, curve(points[i:end], false), c.river, wide)
		}
	}
	if c.hill == "" && c.tree == "" {
		return
	}
	near := make([]bool, cells) // where a hill would cover a river or a name
	mark := func(p Point, r int) {
		x, y := p.cell()%W, p.cell()/W
		for j := max(0, y-r); j <= min(H-1, y+r); j++ {
			for i := max(0, x-r); i <= min(W-1, x+r); i++ {
				near[j*W+i] = true
			}
		}
	}
	for _, r := range w.rivers {
		for _, k := range r {
			mark(at(k), 1)
		}
	}
	for _, l := range labels {
		mark(l.At, 2)
	}
	d := dice{s: 99}
	const every = 0.021
	for y := every / 2; y < Tall; y += every {
		for x := every / 2; x < 1; x += every {
			p := Point{x + every*0.8*(d.roll()-0.5), y + every*0.8*(d.roll()-0.5)}
			size, lean := 0.85+0.3*d.roll(), d.roll()
			k := p.cell()
			h := w.height[k]
			if near[k] || w.lake[k] || h <= 0.02 {
				continue
			}
			px, py := p[0]*paper, p[1]*paper
			switch {
			case h > 0.4:
				t, s := 20*size*(0.7+h), 13*size*(0.8+0.5*h)
				peak := px + (lean-0.5)*5
				b.f(`<path d="M%.1f %.1fL%.1f %.1fL%.1f %.1fZ" fill="%s"/>`, peak, py-t, px+s, py, px+s*0.2, py, c.shade)
				b.f(`<path d="M%.1f %.1fL%.1f %.1fL%.1f %.1fM%.1f %.1fl%.1f %.1f" fill="none" stroke="%s" stroke-width="1.8" stroke-linejoin="round"/>`, px-s, py, peak, py-t, px+s, py, peak+1, py-t*0.75, s*0.25, t*0.4, c.hill)
			case h > 0.25:
				s := 10 * size
				b.f(`<path d="M%.1f %.1fq%.1f %.1f %.1f 0" fill="none" stroke="%s" stroke-width="1.6" stroke-linecap="round"/>`, px-s, py, s, -s*1.5, 2*s, c.hill)
			case w.trees[k] > 0.62:
				s := 5.5 * size
				for _, o := range [][2]float64{{-9, 3}, {7, 7}, {0, -6}} {
					b.f(`<path d="M%.1f %.1fv%.1fm%.1f 0a%.1f %.1f 0 1 1 %.1f 0z" fill="%s" fill-opacity=".55" stroke="%s" stroke-width="1"/>`, px+o[0], py+o[1]+s, -s*0.6, -s*0.8, s*0.8, s*0.9, s*1.6, c.tree, c.tree)
				}
			}
		}
	}
}

// soften takes the corners off a line that follows the grid.
func soften(p []Point) []Point {
	out := slices.Clone(p)
	for i := 1; i < len(p)-1; i++ {
		for k := range 2 {
			out[i][k] = (p[i-1][k] + 2*p[i][k] + p[i+1][k]) / 4
		}
	}
	return out
}

// drawFrame is what makes the map a page of a book: its edge, title, scale
// and north, in the corners with least on them.
func (w *World) drawFrame(b *pen, c ink, title string, labels []Label) {
	tall := paper * Tall
	b.f(`<rect x="12" y="12" width="%g" height="%g" fill="none" stroke="%s" stroke-width="5"/><rect x="22" y="22" width="%g" height="%g" fill="none" stroke="%s" stroke-width="1.5"/>`, paper-24, tall-24, c.edge, paper-44, tall-44, c.edge)
	full := func(x0, y0, x1, y1 float64) float64 {
		sum := 0.0
		for k, h := range w.height {
			if p := at(k); p[0] >= x0 && p[0] <= x1 && p[1] >= y0 && p[1] <= y1 && h > 0 {
				sum++
			}
		}
		for _, l := range labels {
			if l.At[0] >= x0-0.1 && l.At[0] <= x1+0.1 && l.At[1] >= y0-0.03 && l.At[1] <= y1+0.03 {
				sum += 3000
			}
		}
		return sum
	}
	size := min(58, 620/max(1, 0.55*float64(utf8.RuneCountInString(title))))
	wide := 0.55 * size * float64(utf8.RuneCountInString(title)) / paper
	x, side := 0.04, "start"
	if full(1-0.06-wide, 0, 1, 0.12) < full(0, 0, 0.06+wide, 0.12) {
		x, side = 0.96, "end"
	}
	b.f(`<text x="%s" y="%g" font-size="%.0f" text-anchor="%s" fill="%s" stroke="%s" stroke-width="7" paint-order="stroke">%s</text>`, u(x), 50+size*0.8, size, side, c.text, c.halo, html.EscapeString(title))
	// The scale
	km := w.Width * 0.2
	step := math.Pow(10, math.Floor(math.Log10(km)))
	for _, m := range []float64{5, 2, 1} {
		if m*step <= km {
			km = m * step
			break
		}
	}
	long := km / w.Width
	x = 0.04
	if full(1-0.08-long, Tall-0.08, 1, Tall) < full(0, Tall-0.08, 0.08+long, Tall) {
		x = 0.96 - long
	}
	base := tall - 50
	b.f(`<path d="M%s %gv8h%sv-8" fill="none" stroke="%s" stroke-width="2.5"/><text x="%s" y="%g" font-size="22" text-anchor="middle" fill="%s" stroke="%s" stroke-width="5" paint-order="stroke">%s</text>`,
		u(x), base, u(long), c.text, u(x+long/2), base-8, c.text, c.halo, Length(km))
	// North is up, in the corner the scale is not in
	x = 0.93
	if x < 0.5+long || x < 0.96 && x > 0.96-long-0.05 && full(1-0.08-long, Tall-0.08, 1, Tall) < full(0, Tall-0.08, 0.08+long, Tall) {
		x = 0.07
	}
	px := x * paper
	b.f(`<path d="M%g %gl11 40l-11 -9l-11 9z" fill="%s" stroke="%s" stroke-width="2"/><text x="%g" y="%g" font-size="24" text-anchor="middle" fill="%s">N</text>`, px, base-32, c.text, c.halo, px, base-40, c.text)
}

// Length is a distance as people say it.
func Length(km float64) string {
	switch {
	case km < 1:
		return fmt.Sprintf("%.0f m", km*1000)
	case km < 10:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", km), ".0") + " km"
	}
	return fmt.Sprintf("%.0f km", km)
}

// outline is the line around every part of a grid above a level, as a path.
func outline(v []float64, level float64) string {
	const w2, h2 = W + 2, H + 2
	get := func(x, y int) float64 {
		// Just off the map there is nothing, so that every line closes there
		if x == 0 || y == 0 || x == w2-1 || y == h2-1 {
			return level - 1
		}
		return v[(y-1)*W+x-1]
	}
	type edge [3]int // x, y and whether it runs down
	next := map[edge]edge{}
	spot := func(e edge) Point {
		a := get(e[0], e[1])
		x2, y2 := e[0]+1-e[2], e[1]+e[2]
		b := get(x2, y2)
		t := 0.5
		if a != b {
			t = min(0.95, max(0.05, (level-a)/(b-a)))
		}
		if e[0] == 0 || e[1] == 0 || x2 == w2-1 || y2 == h2-1 {
			t = 0.5
		}
		x, y := float64(e[0])+t*float64(1-e[2]), float64(e[1])+t*float64(e[2])
		return Point{(x - 0.5) / W, (y - 0.5) / W}
	}
	var starts []edge
	for y := range h2 - 1 {
		for x := range w2 - 1 {
			n := 0
			for i, p := range [4][2]int{{x, y}, {x + 1, y}, {x + 1, y + 1}, {x, y + 1}} {
				if get(p[0], p[1]) > level {
					n |= 1 << i
				}
			}
			top, right, bottom, left := edge{x, y, 0}, edge{x + 1, y, 1}, edge{x, y + 1, 0}, edge{x, y, 1}
			join := func(a, b edge) {
				next[a] = b
				starts = append(starts, a)
			}
			switch n { // with what is above the level on the right
			case 1:
				join(top, left)
			case 2:
				join(right, top)
			case 3:
				join(right, left)
			case 4:
				join(bottom, right)
			case 5:
				join(top, left)
				join(bottom, right)
			case 6:
				join(bottom, top)
			case 7:
				join(bottom, left)
			case 8:
				join(left, bottom)
			case 9:
				join(top, bottom)
			case 10:
				join(right, top)
				join(left, bottom)
			case 11:
				join(right, bottom)
			case 12:
				join(left, right)
			case 13:
				join(top, right)
			case 14:
				join(left, top)
			}
		}
	}
	var b strings.Builder
	for _, s := range starts {
		if _, open := next[s]; !open {
			continue
		}
		var ring []Point
		for e := s; ; {
			to, is := next[e]
			if !is {
				break
			}
			delete(next, e)
			ring = append(ring, spot(e))
			e = to
		}
		if len(ring) >= 3 {
			b.WriteString(curve(ring, true))
		}
	}
	return b.String()
}

// Heights are the land as numbers, row by row from the north-west, a grid of
// W by H: for whatever else makes something of a map, such as a game's
// ground.
func (w *World) Heights() []float64 { return slices.Clone(w.height) }
