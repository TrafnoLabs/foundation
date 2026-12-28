package apptools

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/SgtFlame/foundation/backend/features/ui"
)

// Example is one thing a sentence of an app's requirements says, small
// enough to look at (forge 97d-2): a prefab with the props given shows some
// words and does not show others. Code decides whether it holds, so what a
// model built is never judged by a model.
type Example struct {
	Title   string         `json:"title"`
	Prefab  string         `json:"prefab"`
	Variant string         `json:"variant,omitempty"`
	Props   map[string]any `json:"props,omitempty"`
	Shows   []string       `json:"shows,omitempty"`
	Hides   []string       `json:"hides,omitempty"`
}

// Tried is an example with how it went: Why is empty when it holds.
type Tried struct {
	Example
	Holds bool   `json:"holds"`
	Why   string `json:"why,omitempty"`
}

// maxExamples is how many examples are tried at once.
const maxExamples = 20

// Try draws the example's prefab as the app's branch has it, every prefab
// in its draft, and looks for the words. Its queries are read once, and
// nothing is changed.
func (x Example) Try(call tools.Call, reg *extensions.Registry, d ForgeDeps, b live.Branch) Tried {
	out := Tried{Example: x}
	if x.Prefab == "" || len(x.Shows)+len(x.Hides) == 0 {
		out.Why = "it names no prefab, or no words to look for"
		return out
	}
	args := call.ServiceArgs
	args.Ctx = live.WithBranch(args.Context(), b)
	page := ui.PrefabPage(x.Prefab, x.Variant, x.Props)
	page.Descriptor, page.Title, page.Drafts = extensions.Descriptor{ID: "example/" + x.Prefab}, x.Prefab, true
	if !b.IsMain() {
		page.Branch = b
	}
	var tree *ui.Node
	o := ui.Options{Catalog: ui.Catalog(reg), Subs: d.Subscriptions, Send: func(f any) {
		if t, ok := f.(ui.TreeFrame); ok {
			tree = t.Tree
		}
	}}
	s, fail := ui.Open(args, fmt.Sprintf("example-%d", features.NewTSID()), page, nil, nil, o)
	if fail != nil {
		out.Why = "it cannot be drawn: " + fail.Message
		return out
	}
	s.Close(false)
	if problems := ui.TreeProblems(tree); len(problems) > 0 {
		out.Why = "it cannot be drawn: " + problems[0].Message
		return out
	}
	said := Words(tree)
	has := func(w string) bool {
		w = strings.ToLower(strings.TrimSpace(w))
		return slices.ContainsFunc(said, func(t string) bool { return strings.Contains(strings.ToLower(t), w) })
	}
	for _, w := range x.Shows {
		if !has(w) {
			out.Why = fmt.Sprintf("it does not show “%s”", w)
			return out
		}
	}
	for _, w := range x.Hides {
		if strings.TrimSpace(w) != "" && has(w) {
			out.Why = fmt.Sprintf("it shows “%s”", w)
			return out
		}
	}
	out.Holds = true
	return out
}

// worded are the props whose text a person reads.
var worded = map[string]bool{"text": true, "label": true, "title": true, "subtitle": true, "subheader": true, "primary": true, "secondary": true, "message": true,
	"placeholder": true, "helperText": true, "tooltip": true, "value": true, "content": true, "markdown": true, "name": true, "items": true, "rows": true, "options": true, "columns": true}

// decoded is a value as JSON has it.
func decoded(v any) (out any) {
	raw, _ := json.Marshal(v)
	_ = json.Unmarshal(raw, &out)
	return out
}

// Words are the texts of an evaluated tree that a person reads.
func Words(n *ui.Node) []string {
	var out []string
	var values func(v any)
	values = func(v any) {
		switch v := v.(type) {
		case string:
			if v != "" {
				out = append(out, v)
			}
		case float64, int, int64, uint64, json.Number:
			out = append(out, fmt.Sprint(v))
		case []any:
			for _, x := range v {
				values(x)
			}
		case map[string]any:
			for k, x := range v {
				if !strings.HasPrefix(k, "_") && k != "id" {
					values(x)
				}
			}
		}
	}
	var walk func(n *ui.Node)
	walk = func(n *ui.Node) {
		if n == nil {
			return
		}
		for k, v := range n.Props {
			if worded[k] {
				values(decoded(v))
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
		for _, s := range n.Slots {
			for _, c := range s {
				walk(c)
			}
		}
	}
	walk(n)
	return out
}

func contributeExamples(reg *extensions.Registry, deps func() ForgeDeps) {
	tools.Tools.Register(reg, tools.Tool{
		Descriptor: extensions.Descriptor{ID: "forge.example", Source: "apps"}, Title: "Try examples", Effect: tools.EffectRead,
		Description: "Tries examples of what an app's requirements say on the app's draft, or on a branch's: each draws one prefab with the props given and looks for words it must show and words it must not (a card given a task with no priority hides the word Priority). Tells for each whether it holds and why not. Upper and lower case are the same, and nothing is changed.",
		Input: json.RawMessage(`{"type":"object","properties":{"appId":{"type":"string"},"branch":{"type":"string","description":"The app's branch; main when left out"},"examples":{"type":"array","description":"At most 20",
"items":{"type":"object","properties":{"title":{"type":"string","description":"The example in plain words: given what, what is seen"},"prefab":{"type":"string","description":"The prefab's id"},"variant":{"type":"string"},"props":{"type":"object","description":"Its props, a record among them as {\"task\":{\"title\":\"Call Ada\"}}"},"shows":{"type":"array","items":{"type":"string"},"description":"Words that must be seen"},"hides":{"type":"array","items":{"type":"string"},"description":"Words that must not be seen"}},"required":["title","prefab"]}}},"required":["appId","examples"]}`),
		Run: func(call tools.Call) (tools.Result, error) {
			a, err := tools.Decode[struct {
				AppID, Branch string
				Examples      []Example
			}](call)
			if err != nil {
				return tools.Result{}, err
			}
			if len(a.Examples) > maxExamples {
				return tools.Result{}, fmt.Errorf("at most %d examples at once", maxExamples)
			}
			res := apps.Resource(call.Principal, a.AppID)
			if err := authz.Check(call.Context(), call.Principal, "app.write", res).Err("app.write", res); err != nil {
				return tools.Result{}, err
			}
			if err := Settle(call.ServiceArgs, deps().Store); err != nil {
				return tools.Result{}, err
			}
			results, hold := make([]Tried, len(a.Examples)), 0
			for i, x := range a.Examples {
				results[i] = x.Try(call, reg, deps(), live.Branch{App: a.AppID, Name: branchName(a.Branch)})
				if results[i].Holds {
					hold++
				}
			}
			return tools.Result{Content: map[string]any{"results": decoded(results), "hold": hold == len(results)}, Summary: fmt.Sprintf("%d of %d examples hold", hold, len(results))}, nil
		},
	})
}
