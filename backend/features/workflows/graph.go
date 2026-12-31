package workflows

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// graph is a workflow's shape: which steps lead where (forge 50c-1).
type graph struct {
	nodes []Node
	at    map[string]Node
	out   map[string][]Connection
	in    map[string][]Connection
	reach map[string]map[string]bool
	order map[string]int // the order runs reach the steps, for a merge's inputs
}

func graphOf(s Snapshot) *graph {
	g := &graph{nodes: s.Nodes, at: map[string]Node{}, out: map[string][]Connection{}, in: map[string][]Connection{}, reach: map[string]map[string]bool{}, order: map[string]int{}}
	for _, n := range s.Nodes {
		g.at[n.ID] = n
	}
	cs := slices.Clone(s.Connections)
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].Output < cs[j].Output })
	for _, c := range cs {
		if _, ok := g.at[c.From]; !ok {
			continue
		}
		if _, ok := g.at[c.To]; !ok {
			continue
		}
		g.out[c.From] = append(g.out[c.From], c)
		g.in[c.To] = append(g.in[c.To], c)
	}
	var walk func(id string)
	walk = func(id string) {
		if _, ok := g.order[id]; ok {
			return
		}
		g.order[id] = len(g.order)
		for _, c := range g.out[id] {
			walk(c.To)
		}
	}
	for _, n := range s.Nodes {
		if n.Kind == "trigger" {
			walk(n.ID)
		}
	}
	for id := range g.in {
		sort.SliceStable(g.in[id], func(i, j int) bool {
			a, b := g.in[id][i], g.in[id][j]
			if g.place(a.From) != g.place(b.From) {
				return g.place(a.From) < g.place(b.From)
			}
			return a.Output < b.Output
		})
	}
	return g
}

// place is where runs reach a step, steps nothing leads to last.
func (g *graph) place(id string) int {
	if i, ok := g.order[id]; ok {
		return i
	}
	return len(g.nodes)
}

func (g *graph) from(id string, output int) []Connection {
	var out []Connection
	for _, c := range g.out[id] {
		if c.Output == output {
			out = append(out, c)
		}
	}
	return out
}

// inputOf is which of a step's inputs a connection is, from 0: they are
// numbered in the order runs reach the steps they come from.
func (g *graph) inputOf(c Connection) int {
	for i, x := range g.in[c.To] {
		if x.From == c.From && x.Output == c.Output {
			return i
		}
	}
	return len(g.in[c.To])
}

// after are the steps a step leads to, however far.
func (g *graph) after(id string) map[string]bool {
	if r, ok := g.reach[id]; ok {
		return r
	}
	r := g.follow(g.out[id])
	g.reach[id] = r
	return r
}

func (g *graph) follow(from []Connection) map[string]bool {
	r := map[string]bool{}
	todo := slices.Clone(from)
	for len(todo) > 0 {
		c := todo[0]
		todo = todo[1:]
		if !r[c.To] {
			r[c.To] = true
			todo = append(todo, g.out[c.To]...)
		}
	}
	return r
}

func (g *graph) reaches(from, to string) bool { return g.after(from)[to] }

// before are the steps that may have run when a step does.
func (g *graph) before(id string) []string {
	var out []string
	for _, n := range g.nodes {
		if n.ID != id && g.reaches(n.ID, id) {
			out = append(out, n.ID)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return g.place(out[i]) > g.place(out[j]) })
	return out
}

// dominators gives, for each step runs reach, the last step every way to
// it goes through: a merge's is the step its branches part at.
func (g *graph) dominators() map[string]string {
	ids := sortedKeys(g.order)
	sort.SliceStable(ids, func(i, j int) bool { return g.order[ids[i]] < g.order[ids[j]] })
	dom := map[string]map[string]bool{}
	for _, id := range ids {
		if g.at[id].Kind == "trigger" {
			dom[id] = map[string]bool{id: true}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, id := range ids {
			if g.at[id].Kind == "trigger" {
				continue
			}
			var all map[string]bool
			for _, c := range g.in[id] {
				d, ok := dom[c.From]
				if !ok {
					continue
				}
				if all == nil {
					all = map[string]bool{}
					for k := range d {
						all[k] = true
					}
					continue
				}
				for k := range all {
					if !d[k] {
						delete(all, k)
					}
				}
			}
			if all == nil {
				continue
			}
			all[id] = true
			if len(all) != len(dom[id]) {
				dom[id], changed = all, true
			}
		}
	}
	out := map[string]string{}
	for id, d := range dom {
		best := ""
		for k := range d {
			if k != id && (best == "" || len(dom[k]) > len(dom[best])) {
				best = k
			}
		}
		out[id] = best
	}
	return out
}

// StepProblem is what keeps a step, or the workflow (Node empty), from
// running.
type StepProblem struct {
	Node    string `json:"node"`
	Message string `json:"message"`
}

// Check gives everything wrong with a workflow's shape, for publishing and
// for the canvas to mark: a way round that never ends, a connection from
// an output its step does not have, a Switch without cases, and a loop
// whose steps lead out of it or are led into from outside.
func Check(s Snapshot) []StepProblem {
	g := graphOf(s)
	out := []StepProblem{}
	bad := func(id, format string, args ...any) {
		out = append(out, StepProblem{Node: id, Message: fmt.Sprintf(format, args...)})
	}
	name := func(id string) string { return nameOf(g.at[id]) }
	for _, n := range s.Nodes {
		if g.reaches(n.ID, n.ID) {
			bad(n.ID, "%s leads back to itself, so a run would never end: use Loop over items to repeat steps", name(n.ID))
			return out // the rest means nothing on a ring
		}
	}
	for _, n := range s.Nodes {
		outs := OutputsFor(n)
		for _, c := range g.out[n.ID] {
			if !slices.ContainsFunc(outs, func(o Output) bool { return o.Output == c.Output }) {
				if len(outs) == 0 {
					bad(n.ID, "nothing can follow %s", name(n.ID))
				} else {
					bad(n.ID, "%s follows an output %s no longer has: connect it again", name(c.To), name(n.ID))
				}
			}
		}
		switch n.Action {
		case StepSwitch:
			cases := CasesOf(n.Params)
			if len(cases) == 0 {
				bad(n.ID, "%s has no cases: add at least one", name(n.ID))
			}
			for _, c := range cases {
				if strings.TrimSpace(c.Is) == "" {
					bad(n.ID, "%s has a case that says nothing: say what it equals", name(n.ID))
				}
			}
		case StepCall:
			switch w := strings.TrimSpace(str(n.Params["workflow"])); {
			case w == "":
				bad(n.ID, "%s runs no workflow: choose one", name(n.ID))
			case strings.Contains(w, "{{"):
				bad(n.ID, "%s must name the workflow it runs, not work it out", name(n.ID))
			}
		case StepLoop:
			body := g.follow(g.from(n.ID, LoopEach))
			for _, id := range sortedKeys(body) {
				for _, c := range g.in[id] {
					if !body[c.From] && !(c.From == n.ID && c.Output == LoopEach) {
						if c.From == n.ID {
							bad(id, "%s is in the loop %s and also follows its end: steps for afterwards go on \"when all are done\" alone", name(id), name(n.ID))
						} else {
							bad(id, "%s is in the loop %s, but %s leads into it from outside", name(id), name(n.ID), name(c.From))
						}
					}
				}
			}
			if size, given := n.Params["size"]; given && size != nil {
				if f, ok := toFloat(size); !ok || f < 1 || f > 1000 {
					bad(n.ID, "%s takes 1 to 1000 items at a time", name(n.ID))
				}
			}
			if len(g.from(n.ID, LoopEach)) == 0 {
				bad(n.ID, "%s repeats nothing: add a step for each item", name(n.ID))
			}
		}
	}
	return out
}

func nameOf(n Node) string { return nameOr(chainNode{name: n.Name, kind: n.Kind, action: n.Action}) }

// MayConnect says why an output may not lead to a step, "" when it may.
func MayConnect(s Snapshot, from string, output int, to string) string {
	g := graphOf(s)
	a, okA := g.at[from]
	b, okB := g.at[to]
	switch {
	case !okA:
		return "there is no step " + from
	case !okB:
		return "there is no step " + to
	case from == to:
		return "a step cannot lead to itself"
	case b.Kind == "trigger":
		return "nothing leads into the trigger"
	case slices.ContainsFunc(g.from(from, output), func(c Connection) bool { return c.To == to }):
		return "that output already leads there"
	case g.reaches(to, from):
		return nameOf(b) + " already leads to " + nameOf(a) + ", so a run would go round and round: use Loop over items to repeat steps"
	}
	if !slices.ContainsFunc(OutputsFor(a), func(o Output) bool { return o.Output == output }) {
		return fmt.Sprintf("%s has no output %d", nameOf(a), output)
	}
	return ""
}
