package workflows

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"time"
)

// How a run with branches that come back together and loops keeps track of
// itself (forge 50c-1). A run's Flow, on its wfExecution record, holds the
// steps still to settle, the merges waiting for branches and the loops
// going round. SettleStep moves it on when a step settles, inside the
// command that settles it, so two branches ending at once are decided one
// after the other. Items are never in the Flow: a merge's and a loop's
// wait in wfHold records, which the step that needs them reads by Ref.

// Flow is where a run is.
type Flow struct {
	// Live are the steps enqueued and not settled, by their id in the run
	Live map[string]Token `json:"live"`
	// Waits are the merges some branch has reached, by the id their step will take
	Waits map[string]Wait `json:"waits,omitempty"`
	// Loops are the loops going round, by their Loop step's id in the run
	Loops map[string]Loop `json:"loops,omitempty"`
	// Last is each step's last settled id in the run, by its name, for $node
	Last map[string]string `json:"last,omitempty"`
	// Seq numbers what is held, so it is read back in order
	Seq int `json:"seq,omitempty"`
	// Tally is how each step went so far, by its node, for the run's canvas
	// (forge 50c-3)
	Tally map[string]Count `json:"tally,omitempty"`
	// Result is whether a step of another workflow waits for what this run
	// gives, which is then held (forge 50c-4)
	Result bool `json:"result,omitempty"`
}

// Count is how one step of the workflow went in a run: how often it ran,
// how many items each of its outputs gave in all, and its last step's id.
type Count struct {
	Ran    int         `json:"ran"`
	Failed int         `json:"failed,omitempty"`
	Gave   map[int]int `json:"gave,omitempty"`
	Step   string      `json:"step"`
}

// Token is a step under way: its node and the loop it is in ("" for none).
type Token struct {
	Node string `json:"node"`
	In   string `json:"in,omitempty"`
	// Until is when it runs, for a step after a Delay
	Until string `json:"until,omitempty"`
}

// Wait is a merge waiting for the branches that may still reach it.
type Wait struct {
	Node string `json:"node"`
	In   string `json:"in,omitempty"`
	Refs []Ref  `json:"refs"`
	// Until is the latest time a Delay on one of its branches asked for
	Until string `json:"until,omitempty"`
}

// Loop is a loop going round: Count items, Size at a time, At the round it
// is in (from 0).
type Loop struct {
	Node  string `json:"node"`
	In    string `json:"in,omitempty"`
	Count int    `json:"count"`
	Size  int    `json:"size"`
	At    int    `json:"at"`
	// To is the key what the rounds give is held under, "" when nothing
	// reads it; Kept is how many are held
	To    string `json:"to,omitempty"`
	Kept  int    `json:"kept,omitempty"`
	Gave  int    `json:"gave,omitempty"` // how many items they are
	Until string `json:"until,omitempty"`
}

// Ref is items held in wfHold records: those under Key, in order, or Count
// of them from From. Parts is how many records there are, so a reader
// knows it has them all.
type Ref struct {
	Key   string `json:"key"`
	From  int    `json:"from,omitempty"`
	Count int    `json:"count,omitempty"`
	Parts int    `json:"parts"`
	Input int    `json:"input,omitempty"` // which of a merge's inputs, from 0
}

// Hold is items put aside, a wfHold record to make.
type Hold struct {
	ID    string `json:"id"`
	Key   string `json:"key"`
	Order int    `json:"order"`
	Items []any  `json:"items"`
}

// Settled is what a step's settling leads to.
type Settled struct {
	Next  []Next `json:"next"`
	Holds []Hold `json:"holds"`
	Flow  Flow   `json:"flow"`
	Open  int    `json:"open"`
}

// StartFlow is a run's Flow as it starts, at one step.
func StartFlow(step, node string) Flow {
	return Flow{Live: map[string]Token{step: {Node: node}}}
}

type settling struct {
	s     Snapshot
	g     *graph
	run   string
	f     Flow
	until string // when the step settling was a Delay, the time it asked for
	now   time.Time
	out   Settled
}

// SettleStep moves a run on from a step that succeeded with outputs (items
// per output) and asked for a delay: the steps to run next, what to hold
// for a merge or a loop, and the Flow after it.
func SettleStep(s Snapshot, run string, f Flow, step string, node string, outputs [][]any, delayMinutes float64, now time.Time) Settled {
	x := &settling{s: s, g: graphOf(s), run: run, f: f, now: now, out: Settled{Next: []Next{}, Holds: []Hold{}}}
	if x.f.Live == nil {
		x.f.Live = map[string]Token{}
	}
	if x.f.Waits == nil {
		x.f.Waits = map[string]Wait{}
	}
	if x.f.Loops == nil {
		x.f.Loops = map[string]Loop{}
	}
	if x.f.Last == nil {
		x.f.Last = map[string]string{}
	}
	if delayMinutes >= 1 {
		x.until = now.Add(time.Duration(delayMinutes * float64(time.Minute))).UTC().Format(time.RFC3339)
	}
	t, ok := x.f.Live[step]
	if !ok {
		t = Token{Node: node}
	}
	delete(x.f.Live, step)
	n, _ := s.Find(node)
	if n.Name != "" {
		x.f.Last[n.Name] = step
	}
	x.f.Tally = tallied(x.f.Tally, node, step, false)
	for i, items := range outputs {
		x.gave(node, i, len(items))
	}

	if n.Action == StepLoop {
		x.startLoop(step, n, t.In, outputs)
	} else {
		x.route(step, node, t.In, outputs)
	}
	for x.advance() {
	}
	x.out.Flow, x.out.Open = x.f, len(x.f.Live)
	return x.out
}

// FailStep is a run's Flow after a step failed, which ends the run.
func FailStep(f Flow, step, node string) Flow {
	live := map[string]Token{}
	for id, t := range f.Live {
		if id != step {
			live[id] = t
		}
	}
	f.Live = live
	f.Tally = tallied(f.Tally, node, step, true)
	return f
}

// tallied is a tally with one more run of a step.
func tallied(t map[string]Count, node, step string, failed bool) map[string]Count {
	out := maps.Clone(t)
	if out == nil {
		out = map[string]Count{}
	}
	c := out[node]
	c.Ran++
	c.Step = step
	if failed {
		c.Failed++
	}
	out[node] = c
	return out
}

// gave notes items a step's output gave.
func (x *settling) gave(node string, output, items int) {
	if items == 0 {
		return
	}
	c := x.f.Tally[node]
	c.Gave = maps.Clone(c.Gave)
	if c.Gave == nil {
		c.Gave = map[int]int{}
	}
	c.Gave[output] += items
	x.f.Tally[node] = c
}

// route sends a step's outputs along its connections; what a round's last
// steps give is kept for the loop's done output.
func (x *settling) route(step, node, in string, outputs [][]any) {
	edges := x.g.out[node]
	for _, c := range edges {
		if c.Output < 0 || c.Output >= len(outputs) || len(outputs[c.Output]) == 0 {
			continue
		}
		items := outputs[c.Output]
		if x.isMerge(c.To) {
			key := StepID(x.run, step+"/"+c.To+"/"+fmt.Sprint(c.Output))
			x.hold(key, items)
			x.arrive(c, in, Ref{Key: key, Parts: 1}, x.until)
			continue
		}
		x.enqueue(Next{ID: StepID(x.run, step+"/"+c.To+"/"+fmt.Sprint(c.Output)), Node: c.To, Items: items}, in, x.until)
	}
	if in == "" {
		if len(edges) == 0 && x.f.Result {
			if all := slices.Concat(outputs...); len(all) > 0 {
				x.hold(HeldResult, all)
			}
		}
		return
	}
	l := x.f.Loops[in]
	if x.until > l.Until {
		l.Until = x.until
	}
	if len(edges) == 0 && l.To != "" {
		var all []any
		for _, items := range outputs {
			all = append(all, items...)
		}
		if len(all) > 0 {
			x.hold(l.To, all)
			l.Kept++
			l.Gave += len(all)
		}
	}
	x.f.Loops[in] = l
}

func (x *settling) startLoop(step string, n Node, in string, outputs [][]any) {
	items := []any{}
	if len(outputs) > 0 {
		items = outputs[0]
	}
	size := 1
	if f, ok := toFloat(n.Params["size"]); ok && f >= 1 {
		size = int(math.Min(f, 1000))
	}
	x.hold(step, items)
	l := Loop{Node: n.ID, In: in, Count: len(items), Size: size, At: -1}
	switch {
	case len(x.g.from(n.ID, LoopDone)) > 0:
		l.To = step + "-c"
	case in != "":
		l.To = x.f.Loops[in].To // what an inner loop gives is what its round gives
	case x.f.Result:
		l.To = HeldResult
	}
	x.f.Loops[step] = l
}

// advance lets one merge or one loop go on that has nothing left to wait
// for, and says whether there was one.
func (x *settling) advance() bool {
	for _, id := range sortedKeys(x.f.Waits) {
		w := x.f.Waits[id]
		if x.mayStillReach(id, w) {
			continue
		}
		delete(x.f.Waits, id)
		sort.SliceStable(w.Refs, func(i, j int) bool { return w.Refs[i].Input < w.Refs[j].Input })
		x.enqueue(Next{ID: id, Node: w.Node, Refs: w.Refs}, w.In, w.Until)
		return true
	}
	for _, id := range sortedKeys(x.f.Loops) {
		if x.busy(id) {
			continue
		}
		l := x.f.Loops[id]
		l.At++
		until := l.Until
		l.Until = ""
		each := x.g.from(l.Node, LoopEach)
		if len(each) > 0 && l.At*l.Size < l.Count {
			x.f.Loops[id] = l
			ref := Ref{Key: id, From: l.At * l.Size, Count: min(l.Size, l.Count-l.At*l.Size), Parts: 1}
			for _, c := range each {
				from := fmt.Sprintf("%s/%d/%s", id, l.At, c.To)
				if x.isMerge(c.To) {
					x.arrive(c, id, ref, until)
					continue
				}
				x.enqueue(Next{ID: StepID(x.run, from), Node: c.To, Refs: []Ref{ref}}, id, until)
			}
			return true
		}
		delete(x.f.Loops, id)
		ref := Ref{Key: l.To, Parts: l.Kept}
		if len(each) == 0 { // an empty loop passes its items on
			ref = Ref{Key: id, Parts: 1}
			l.Gave = l.Count
		}
		x.gave(l.Node, LoopDone, l.Gave)
		for _, c := range x.g.from(l.Node, LoopDone) {
			if x.isMerge(c.To) {
				x.arrive(c, l.In, ref, until)
				continue
			}
			x.enqueue(Next{ID: StepID(x.run, id+"/done/"+c.To), Node: c.To, Refs: []Ref{ref}}, l.In, until)
		}
		if l.In != "" { // the round it is in ends no sooner than it does, and gives what it gave
			o := x.f.Loops[l.In]
			if until > o.Until {
				o.Until = until
			}
			if l.To != "" && l.To == o.To {
				o.Kept += l.Kept
				o.Gave += l.Gave
			}
			x.f.Loops[l.In] = o
		}
		return true
	}
	return false
}

func (x *settling) enqueue(n Next, in, until string) {
	if t, err := time.Parse(time.RFC3339, until); err == nil && t.After(x.now) {
		n.DelayMinutes = math.Ceil(t.Sub(x.now).Minutes())
	} else {
		until = ""
	}
	x.f.Live[n.ID] = Token{Node: n.Node, In: in, Until: until}
	x.out.Next = append(x.out.Next, n)
}

func (x *settling) hold(key string, items []any) {
	x.f.Seq++
	x.out.Holds = append(x.out.Holds, Hold{ID: fmt.Sprintf("%s-h%d", x.run, x.f.Seq), Key: key, Order: x.f.Seq, Items: items})
}

// arrive notes a branch reaching a merge. A merge in a loop is another one
// each round.
func (x *settling) arrive(c Connection, in string, ref Ref, until string) {
	from := "merge/" + c.To + "/" + in
	if in != "" {
		from += fmt.Sprintf("/%d", x.f.Loops[in].At)
	}
	id := StepID(x.run, from)
	w := x.f.Waits[id]
	w.Node, w.In = c.To, in
	ref.Input = x.g.inputOf(c)
	w.Refs = append(w.Refs, ref)
	if until > w.Until {
		w.Until = until
	}
	x.f.Waits[id] = w
}

// mayStillReach is whether anything under way in the merge's loop, or in a
// loop within it, can still lead to it.
func (x *settling) mayStillReach(id string, w Wait) bool {
	leads := func(t Token) bool {
		at, ok := x.within(t, w.In)
		return ok && x.g.reaches(at, w.Node)
	}
	for _, t := range x.f.Live {
		if leads(t) {
			return true
		}
	}
	for _, l := range x.f.Loops {
		if leads(Token{Node: l.Node, In: l.In}) {
			return true
		}
	}
	for other, o := range x.f.Waits {
		if other != id && leads(Token{Node: o.Node, In: o.In}) {
			return true
		}
	}
	return false
}

// within is where t stands as the loop in sees it: its own node, or the
// Loop step it is somewhere inside of.
func (x *settling) within(t Token, in string) (string, bool) {
	for range len(x.f.Loops) + 1 {
		if t.In == in {
			return t.Node, true
		}
		l, ok := x.f.Loops[t.In]
		if !ok {
			return "", false
		}
		t = Token{Node: l.Node, In: l.In}
	}
	return "", false
}

// busy is whether anything is under way in a loop's round.
func (x *settling) busy(loop string) bool {
	for _, t := range x.f.Live {
		if t.In == loop {
			return true
		}
	}
	for _, w := range x.f.Waits {
		if w.In == loop {
			return true
		}
	}
	for _, l := range x.f.Loops {
		if l.In == loop {
			return true
		}
	}
	return false
}

func (x *settling) isMerge(node string) bool {
	n, _ := x.s.Find(node)
	return n.Action == StepMerge
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// HeldKeys are the keys refs read.
func HeldKeys(refs []Ref) []string {
	out := []string{}
	for _, r := range refs {
		if r.Key != "" && !slices.Contains(out, r.Key) {
			out = append(out, r.Key)
		}
	}
	return out
}

// ReadHeld gives the items refs name from the held records ({key, order,
// items}): a list per merge input, in order; ok is false while a record
// they name is not there yet.
func ReadHeld(refs []Ref, held []Hold) (inputs [][]any, ok bool) {
	held = slices.Clone(held)
	sort.SliceStable(held, func(i, j int) bool { return held[i].Order < held[j].Order })
	at := -1
	for _, r := range refs {
		items, parts := []any{}, 0
		for _, h := range held {
			if h.Key == r.Key {
				items, parts = append(items, h.Items...), parts+1
			}
		}
		if parts < r.Parts {
			return nil, false
		}
		if r.Count > 0 {
			from := min(r.From, len(items))
			items = items[from:min(from+r.Count, len(items))]
		}
		if len(inputs) > 0 && r.Input == at {
			inputs[len(inputs)-1] = append(inputs[len(inputs)-1], items...)
		} else {
			inputs, at = append(inputs, items), r.Input
		}
	}
	return inputs, true
}

// StepsRead are the ids, in the run, of the earlier steps a step's
// parameters read by name; all of them when a name is worked out.
func StepsRead(n Node, last map[string]string) []string {
	out := []string{}
	add := func(id string) {
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for _, src := range expressionsIn(any(n.Params)) {
		named := nodeRef.FindAllStringSubmatch(src, -1)
		if len(named) < len(nodeWord.FindAllString(src, -1)) {
			for _, k := range sortedKeys(last) {
				add(last[k])
			}
			return out
		}
		for _, m := range named {
			add(last[m[1]])
		}
	}
	return out
}
