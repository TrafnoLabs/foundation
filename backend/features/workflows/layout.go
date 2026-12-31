package workflows

import (
	"math"
	"sort"
)

// The canvas (forge 50c-2) draws a workflow's steps where people put them.
// A step nobody has moved is laid out: from left to right by how many
// steps lead to it, a step's branches above and below one another, and
// the step they meet at level with the one they part at.

// Spacing of the canvas's laid out steps, from one step's corner to the
// next one's.
const (
	columnWidth = 300.0
	rowHeight   = 130.0
)

// Place is where a step is drawn.
type Place struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Layout places a workflow's steps, given where people put some of them:
// those stay, and a step nobody placed keeps its distance from the step
// before it.
func Layout(s Snapshot, put map[string]Place) map[string]Place {
	g := graphOf(s)
	dom := g.dominators()
	column := map[string]int{}
	ids := sortedKeys(g.order)
	sort.SliceStable(ids, func(i, j int) bool { return g.order[ids[i]] < g.order[ids[j]] })
	for range ids { // the longest way there; bounded, so a ring ends
		changed := false
		for _, id := range ids {
			for _, c := range g.out[id] {
				if n := column[id] + 1; n > column[c.To] && n <= len(ids) {
					column[c.To], changed = n, true
				}
			}
		}
		if !changed {
			break
		}
	}

	// each step's block: its branches stacked, and what follows them
	// together level with it. Heights first, then rows from the top.
	kids, level := map[string][]string{}, map[string][]string{}
	for _, id := range ids {
		if d := dom[id]; d != "" {
			if len(g.in[id]) > 1 {
				level[d] = append(level[d], id)
			}
		}
	}
	for _, id := range ids {
		for _, o := range OutputsFor(g.at[id]) {
			for _, c := range g.from(id, o.Output) {
				if len(g.in[c.To]) == 1 {
					kids[id] = append(kids[id], c.To)
				}
			}
		}
	}
	heights, open := map[string]float64{}, map[string]bool{}
	var height func(id string) float64
	height = func(id string) float64 {
		if h, ok := heights[id]; ok || open[id] {
			return max(h, 1)
		}
		open[id] = true
		h := 0.0
		for _, k := range kids[id] {
			h += height(k)
		}
		for _, k := range level[id] {
			h = max(h, height(k))
		}
		heights[id] = max(h, 1)
		return heights[id]
	}
	row, placed := map[string]float64{}, map[string]bool{}
	var place func(id string, top float64)
	place = func(id string, top float64) {
		if placed[id] {
			return
		}
		placed[id] = true
		h := height(id)
		mid := top + h/2
		row[id] = mid - 0.5
		stack := 0.0
		for _, k := range kids[id] {
			stack += height(k)
		}
		at := mid - stack/2
		for _, k := range kids[id] {
			place(k, at)
			at += height(k)
		}
		for _, k := range level[id] {
			place(k, mid-height(k)/2)
		}
	}
	bottom := 0.0
	for _, n := range s.Nodes {
		if n.Kind == "trigger" {
			place(n.ID, bottom)
			bottom += height(n.ID)
		}
	}
	// two steps never on top of each other
	columns := map[int][]string{}
	for _, id := range ids {
		columns[column[id]] = append(columns[column[id]], id)
	}
	for _, col := range columns {
		sort.SliceStable(col, func(i, j int) bool { return row[col[i]] < row[col[j]] })
		for i := 1; i < len(col); i++ {
			row[col[i]] = max(row[col[i]], row[col[i-1]]+1)
			bottom = max(bottom, row[col[i]]+1)
		}
	}
	auto := map[string]Place{}
	for _, id := range ids {
		auto[id] = Place{X: float64(column[id]) * columnWidth, Y: row[id] * rowHeight}
	}
	loose := 0
	for _, n := range s.Nodes { // what nothing leads to, in a row beneath
		if _, ok := auto[n.ID]; !ok {
			auto[n.ID] = Place{X: float64(loose) * columnWidth, Y: (bottom + 0.5) * rowHeight}
			loose++
		}
	}

	out := map[string]Place{}
	var settle func(id string, depth int) Place
	settle = func(id string, depth int) Place {
		if p, ok := out[id]; ok {
			return p
		}
		p, ok := put[id]
		if !ok {
			p = auto[id]
			if in := g.in[id]; len(in) > 0 && depth <= len(s.Nodes) {
				before := settle(in[0].From, depth+1)
				p.X += before.X - auto[in[0].From].X
				p.Y += before.Y - auto[in[0].From].Y
			}
		}
		out[id] = p
		return p
	}
	for _, n := range s.Nodes {
		settle(n.ID, 0)
	}
	// a step nobody placed gives way to those that are there
	kept := []Place{}
	for _, n := range s.Nodes {
		if _, ok := put[n.ID]; ok {
			kept = append(kept, out[n.ID])
		}
	}
	if len(kept) == 0 {
		return out
	}
	rest := append([]string{}, ids...)
	for _, n := range s.Nodes {
		if _, ok := g.order[n.ID]; !ok {
			rest = append(rest, n.ID)
		}
	}
	for _, id := range rest {
		if _, ok := put[id]; ok {
			continue
		}
		p := out[id]
		for i := 0; i < len(kept); i++ {
			if near(p, kept[i]) {
				p.Y, i = kept[i].Y+rowHeight, -1
			}
		}
		out[id] = p
		kept = append(kept, p)
	}
	return out
}

// near is whether two steps would be drawn over one another.
func near(a, b Place) bool {
	return math.Abs(a.X-b.X) < columnWidth*0.8 && math.Abs(a.Y-b.Y) < rowHeight*0.8
}
