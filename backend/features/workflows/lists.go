package workflows

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// The steps that choose a way (Switch), bring ways together (Merge),
// repeat (Loop over items) and work on the whole list of items (Sort,
// Limit, Remove duplicates, Split out a list, Combine into one), forge
// 50c-1.

const (
	StepSwitch  = "wf.switch"
	StepMerge   = "wf.merge"
	StepLoop    = "wf.loop"
	StepSort    = "wf.sort"
	StepLimit   = "wf.limit"
	StepUnique  = "wf.unique"
	StepSplit   = "wf.split"
	StepCombine = "wf.combine"
)

// The Loop step's outputs.
const (
	LoopEach = 0
	LoopDone = 1
)

// Case is a way out of a Switch. Out is its output's number, which stays
// its own when cases before it are taken out; output 0 is Otherwise.
type Case struct {
	Out int    `json:"out"`
	Is  string `json:"is"`
}

// CasesOf are a Switch's cases. A case written as plain text (as a chat
// may write them) takes its place in the list as its output.
func CasesOf(params map[string]any) []Case {
	list, _ := params["cases"].([]any)
	out := []Case{}
	for i, v := range list {
		c := Case{Out: i + 1}
		if m, ok := v.(map[string]any); ok {
			if f, ok := toFloat(m["out"]); ok && f >= 1 {
				c.Out = int(f)
			}
			c.Is = text(m["is"])
		} else {
			c.Is = text(v)
		}
		out = append(out, c)
	}
	return out
}

// Output is a way out of a step: its number, as connections name it, its
// name, and how a page says what follows it.
type Output struct {
	Output int    `json:"output"`
	Name   string `json:"name"`
	Label  string `json:"label"`
}

// OutputsFor are a step's outputs, a Switch's as its cases say, in the
// order to draw them.
func OutputsFor(n Node) []Output {
	if n.Kind == "trigger" {
		return []Output{{Name: "main"}}
	}
	switch n.Action {
	case StepIf:
		return []Output{{0, "true", "If true"}, {1, "false", "If false"}}
	case StepLoop:
		return []Output{{LoopEach, "each", "For each"}, {LoopDone, "done", "When all are done"}}
	case StepSwitch:
		out := []Output{}
		for _, c := range CasesOf(n.Params) {
			name := strings.TrimSpace(c.Is)
			if m := whole.FindStringSubmatch(name); m != nil {
				name = strings.TrimSpace(m[1])
			}
			if name == "" {
				name = fmt.Sprintf("case %d", c.Out)
			}
			out = append(out, Output{c.Out, name, "When " + name})
		}
		return append(out, Output{0, "otherwise", "Otherwise"})
	}
	names := []string{"main"}
	if s, ok := Builtin(n.Action); ok {
		names = s.Outputs
	}
	out := []Output{}
	for i, name := range names {
		out = append(out, Output{Output: i, Name: name})
	}
	return out
}

// runLists runs the steps of this file over their calls; done is false for
// any other step.
func runLists(action string, calls []Call) (o Outcome, done bool) {
	first := map[string]any{}
	if len(calls) > 0 {
		first, _ = calls[0].Args.(map[string]any)
	}
	items := make([]any, len(calls))
	for i, c := range calls {
		items[i] = c.Item
	}
	switch action {
	case StepSwitch:
		top := 0
		for _, c := range calls {
			for _, k := range casesFilled(c.Args) {
				top = max(top, k.out)
			}
		}
		outs := make([][]any, top+1)
		for i := range outs {
			outs[i] = []any{}
		}
		for _, c := range calls {
			to, value := 0, arg(c.Args, "value")
			for _, k := range casesFilled(c.Args) {
				if caseHolds(value, k.is) {
					to = k.out
					break
				}
			}
			outs[to] = append(outs[to], c.Item)
		}
		return Outcome{Outputs: outs}, true
	case StepLoop:
		return Outcome{Outputs: [][]any{items, {}}}, true
	case StepMerge:
		return RunMerge(first, [][]any{items}), true
	case StepSort:
		at := make([]int, len(calls))
		for i := range at {
			at[i] = i
		}
		down := truthy(first["descending"])
		sort.SliceStable(at, func(i, j int) bool {
			a, b := arg(calls[at[i]].Args, "by"), arg(calls[at[j]].Args, "by")
			if a == nil || b == nil { // nothing to sort by goes last, either way round
				return a != nil && b == nil
			}
			if down {
				a, b = b, a
			}
			return less(a, b)
		})
		out := make([]any, len(at))
		for i, k := range at {
			out[i] = items[k]
		}
		return Outcome{Outputs: [][]any{out}}, true
	case StepLimit:
		n, ok := toFloat(first["count"])
		if !ok || n < 1 {
			return Outcome{Failed: fmt.Sprintf("Limit keeps 1 item or more, not %v", first["count"])}, true
		}
		k := min(int(n), len(items))
		if first["keep"] == "last" {
			return Outcome{Outputs: [][]any{items[len(items)-k:]}}, true
		}
		return Outcome{Outputs: [][]any{items[:k]}}, true
	case StepUnique:
		seen, out := map[string]bool{}, []any{}
		for _, c := range calls {
			by, given := c.Args.(map[string]any)["by"]
			if !given || by == "" {
				by = c.Item
			}
			raw, _ := json.Marshal(by)
			if !seen[string(raw)] {
				seen[string(raw)] = true
				out = append(out, c.Item)
			}
		}
		return Outcome{Outputs: [][]any{out}}, true
	case StepSplit:
		out := []any{}
		for _, c := range calls {
			v := arg(c.Args, "list")
			list, ok := v.([]any)
			if !ok {
				if v == nil || v == "" {
					continue
				}
				return Outcome{Failed: fmt.Sprintf("Split out a list needs a list, not %s", clip(text(v)))}, true
			}
			as, _ := arg(c.Args, "as").(string)
			for _, one := range list {
				item := map[string]any{}
				if truthy(arg(c.Args, "keep")) {
					if m, ok := c.Item.(map[string]any); ok {
						for k, x := range m {
							item[k] = x
						}
					}
				}
				if m, ok := one.(map[string]any); ok && as == "" {
					for k, x := range m {
						item[k] = x
					}
				} else if as == "" {
					item["value"] = one
				} else {
					item[as] = one
				}
				out = append(out, item)
			}
		}
		return Outcome{Outputs: [][]any{out}}, true
	case StepCombine:
		as, _ := first["as"].(string)
		if as == "" {
			as = "items"
		}
		list, total, numbers := []any{}, 0.0, 0
		var low, high float64
		for _, c := range calls {
			args, _ := c.Args.(map[string]any)
			if v, given := args["collect"]; given && v != "" {
				list = append(list, v)
			} else {
				list = append(list, c.Item)
			}
			v, given := args["add"]
			if !given || v == nil || v == "" {
				continue
			}
			f, ok := toFloat(v)
			if !ok {
				return Outcome{Failed: fmt.Sprintf("Combine into one adds up numbers, not %s", clip(text(v)))}, true
			}
			if numbers == 0 || f < low {
				low = f
			}
			if numbers == 0 || f > high {
				high = f
			}
			total, numbers = total+f, numbers+1
		}
		item := map[string]any{as: list, "count": float64(len(list))}
		if numbers > 0 {
			item["total"], item["average"], item["lowest"], item["highest"] = total, total/float64(numbers), low, high
		}
		return Outcome{Outputs: [][]any{{item}}}, true
	}
	return Outcome{}, false
}

// RunMerge brings a Merge's inputs together: one after another (append),
// the first of each with the first of the others (position), or items
// whose field is the same (match).
func RunMerge(args map[string]any, inputs [][]any) Outcome {
	mode, _ := args["mode"].(string)
	out := []any{}
	switch mode {
	case "", "append":
		for _, in := range inputs {
			out = append(out, in...)
		}
	case "position":
		most := 0
		for _, in := range inputs {
			most = max(most, len(in))
		}
		for i := range most {
			item := map[string]any{}
			for _, in := range inputs {
				if i < len(in) {
					item = joined(item, in[i])
				}
			}
			out = append(out, item)
		}
	case "match":
		field, _ := args["match"].(string)
		field = strings.TrimSpace(field)
		if field == "" {
			return Outcome{Failed: "Merge needs the field whose value matches"}
		}
		if len(inputs) == 0 {
			break
		}
		rest := slices.Concat(inputs[1:]...)
		used := make([]bool, len(rest))
		only := truthy(args["onlyMatched"])
		for _, one := range inputs[0] {
			key, has := fieldOf(one, field)
			found, item := false, one
			for i, r := range rest {
				if k, ok := fieldOf(r, field); has && ok && sameValue(k, key) {
					found, used[i], item = true, true, joined(asItem(item), r)
				}
			}
			if found || !only {
				out = append(out, item)
			}
		}
		for i, r := range rest {
			if !used[i] && !only {
				out = append(out, r)
			}
		}
	default:
		return Outcome{Failed: fmt.Sprintf("Merge brings items together by append, position or match, not %q", mode)}
	}
	return Outcome{Outputs: [][]any{out}}
}

func asItem(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{"value": v}
}

func joined(a map[string]any, b any) map[string]any {
	out := map[string]any{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range asItem(b) {
		out[k] = v
	}
	return out
}

// fieldOf reads a field, or one inside another (company.id).
func fieldOf(item any, path string) (any, bool) {
	for _, k := range strings.Split(path, ".") {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, false
		}
		if item, ok = m[k]; !ok || item == nil {
			return nil, false
		}
	}
	return item, true
}

type filledCase struct {
	out int
	is  any
}

// casesFilled are a Switch's cases with their expressions' values, whose
// types CasesOf would lose.
func casesFilled(args any) []filledCase {
	m, _ := args.(map[string]any)
	list, _ := m["cases"].([]any)
	out := []filledCase{}
	for i, v := range list {
		c := filledCase{out: i + 1, is: v}
		if m, ok := v.(map[string]any); ok {
			if f, ok := toFloat(m["out"]); ok && f >= 1 {
				c.out = int(f)
			}
			c.is = m["is"]
		}
		out = append(out, c)
	}
	return out
}

// caseHolds is whether a case takes a value: a condition that is true, or
// the same value (text without regard to case).
func caseHolds(value, is any) bool {
	if b, ok := is.(bool); ok {
		if v, ok := value.(bool); ok {
			return b == v
		}
		return b
	}
	return sameValue(value, is)
}

func sameValue(a, b any) bool {
	return strings.EqualFold(strings.TrimSpace(text(a)), strings.TrimSpace(text(b)))
}

// less orders numbers (and text that is one) by size, anything else as
// text without regard to case.
func less(a, b any) bool {
	x, okX := asNumber(a)
	y, okY := asNumber(b)
	if okX && okY {
		return x < y
	}
	return strings.ToLower(text(a)) < strings.ToLower(text(b))
}

func clip(s string) string {
	if r := []rune(s); len(r) > 60 {
		return string(r[:60]) + "…"
	}
	return s
}
